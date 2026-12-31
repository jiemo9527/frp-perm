package lan

import (
	"bytes"
	"cmp"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"
)

type event struct {
	At                           int64
	Kind, Source, Target, Detail string
	Duration                     int64
	Up, Down                     uint64
	Count                        int `json:",omitempty"` // Connections in this entry; 0 means one.
}

// Gate and sessionStore share the same directory. Never acquire either
// caller's lock here: policy changes and stream teardown can already hold it.
var historyMu sync.Mutex

// Defense in depth for a mistakenly supplied token, PEM or credential field.
var historyCredential = regexp.MustCompile(`(?i)[0-9a-f]{64}|-----BEGIN |bearer\s+|(?:token|secret|password|private|key|session|authorization)["']?\s*[:=]`)

func historyField(s string) string {
	if len(s) > 512 || historyCredential.MatchString(s) {
		return "[redacted]"
	}
	return s
}

// Pass public IDs, IPs and operation names only, never request bodies,
// credentials, arbitrary labels or errors.
func (g *Gate) recordEvent(kind, source, target, detail string) {
	appendEvent(g.dir, event{Kind: kind, Source: source, Target: target, Detail: detail})
}

// Clients that retry against a dead port open many connections that carry
// nothing. Count those per route so they cannot push real records out.
func (g *Gate) recordConnection(e event) {
	if e.Up+e.Down > 0 || e.Duration >= 3 {
		appendEvent(g.dir, e)
		return
	}
	historyMu.Lock()
	defer historyMu.Unlock()
	k := Rule{e.Source, e.Target}
	if p := g.empty[k]; p != nil {
		p.Duration += e.At - p.At // Spans from the first attempt to the latest.
		p.At = e.At
		p.Count++
		return
	}
	if g.empty == nil {
		g.empty = make(map[Rule]*event)
	}
	e.Count = 1
	g.empty[k] = &e
}

// On shutdown, record what is still open. Later closes of the same streams and
// sessions find nothing left to record.
func (g *Gate) closeHistoryLocked() {
	for c := range g.streams {
		g.closeTrafficLocked(c)
	}
	for id := range g.owners {
		g.dropLocked(id, "服务端重启")
	}
	historyMu.Lock()
	defer historyMu.Unlock()
	g.flushEmpty(time.Now().Add(emptyFlush))
}

// Called under historyMu. Entries stay in memory for up to an hour, so a client
// that never stops retrying adds 24 lines a day rather than thousands.
func (g *Gate) flushEmpty(now time.Time) {
	if g.dir == "" {
		return
	}
	for k, e := range g.empty {
		if now.Unix()-(e.At-e.Duration) >= int64(emptyFlush/time.Second) {
			writeEvent(g.dir, *e)
			delete(g.empty, k)
		}
	}
}

func appendEvent(dir string, e event) {
	if dir == "" {
		return
	}
	historyMu.Lock()
	defer historyMu.Unlock()
	writeEvent(dir, e)
}

// Called under historyMu.
func writeEvent(dir string, e event) {
	if e.At == 0 {
		e.At = time.Now().Unix()
	}
	path := filepath.Join(dir, "history.jsonl")
	e.Kind, e.Source = historyField(e.Kind), historyField(e.Source)
	e.Target, e.Detail = historyField(e.Target), historyField(e.Detail)
	b, err := json.Marshal(e)
	if err != nil || len(b) > 2048 {
		log.Print("lan: invalid history event")
		return
	}
	if err = appendHistoryLine(path, b); err != nil {
		log.Print("lan: cannot append history")
	}
}

const historyLimit = 3000
const emptyFlush = time.Hour
const historyRetention = 30 * 24 * time.Hour

// Append rather than rewriting the entire journal on each stream close.
// Bound disk usage even if the panel is never opened or Monitor isn't running.
func appendHistoryLine(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	if info.Size() > 0 {
		var last [1]byte
		if _, err = f.ReadAt(last[:], info.Size()-1); err != nil {
			f.Close()
			return err
		}
		// A torn write must not swallow the next event.
		if last[0] != '\n' {
			b = append([]byte{'\n'}, b...)
		}
	}
	_, err = f.Write(append(b, '\n'))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if info.Size() >= 3<<20 {
		readHistory(path, time.Now())
	}
	return err
}

func (g *Gate) historyView() any {
	return g.collectHistory(time.Now())
}

func (g *Gate) collectHistory(now time.Time) []event {
	if g.dir == "" {
		return []event{}
	}
	historyMu.Lock()
	defer historyMu.Unlock()
	g.flushEmpty(now)
	rows := readHistory(filepath.Join(g.dir, "history.jsonl"), now)
	if len(g.empty) > 0 {
		for _, e := range g.empty {
			rows = append(rows, *e)
		}
		slices.SortStableFunc(rows, func(a, b event) int { return cmp.Compare(b.At, a.At) })
	}
	return rows
}

// Called under historyMu. Keep arrival order for events in the same second.
func readHistory(path string, now time.Time) []event {
	rows := []event{}
	raw, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Print("lan: cannot read history")
		}
		return rows
	}
	cutoff := now.Add(-historyRetention).Unix()
	dirty := false
	for _, line := range bytes.Split(raw, []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var e event
		if len(line) > 2048 || json.Unmarshal(line, &e) != nil || e.At < cutoff || e.Kind == "" {
			dirty = true
			continue
		}
		rows = append(rows, e)
	}
	// Over the limit, give up empty connections first, the audit trail last. In
	// between, trim whichever is larger of connections and devices coming and
	// going, so that neither a busy route nor a flapping link erases the other.
	if excess := len(rows) - historyLimit; excess > 0 {
		trim := func(n int, match func(event) bool) {
			rows = slices.DeleteFunc(rows, func(e event) bool {
				drop := n > 0 && match(e)
				if drop {
					n--
					excess--
				}
				return drop
			})
		}
		isLink := func(e event) bool { return e.Kind == "online" || e.Kind == "offline" }
		isConn := func(e event) bool { return e.Kind == "connection" }
		trim(excess, func(e event) bool { return e.Count > 0 })
		links, conns := 0, 0
		for _, e := range rows {
			if isLink(e) {
				links++
			} else if isConn(e) {
				conns++
			}
		}
		dropLinks, dropConns := 0, 0
		for n := min(excess, links+conns); n > 0; n-- {
			if links-dropLinks > conns-dropConns {
				dropLinks++
			} else {
				dropConns++
			}
		}
		trim(dropLinks, isLink)
		trim(dropConns, isConn)
		trim(excess, func(event) bool { return true })
		dirty = true
	}
	if dirty {
		var out bytes.Buffer
		enc := json.NewEncoder(&out)
		for _, e := range rows {
			_ = enc.Encode(e)
		}
		if atomicSave(path, out.Bytes()) != nil {
			log.Print("lan: cannot compact history")
		}
	}
	slices.Reverse(rows)
	return rows
}
