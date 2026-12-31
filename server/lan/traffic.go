package lan

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type TrafficInfo struct {
	Active                                                   int
	UpRate, DownRate, TodayUp, TodayDown, TotalUp, TotalDown uint64
	Connections                                              []ConnectionInfo
}
type ConnectionInfo struct {
	From, Target string
	Since        int64
	Up, Down     uint64
}

// Only these fields survive a restart. Token fingerprints survive certificate
// renewal, but never associate a recycled device name with its previous owner.
type trafficRecord struct {
	Identity                               string
	Day                                    int64
	TodayUp, TodayDown, TotalUp, TotalDown uint64
}

func trafficIdentity(d Device) string {
	key := d.Token
	if key == "" {
		key = d.Cert
	}
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}
func trafficDay(now time.Time) int64 { return (now.Unix() + 8*3600) / 86400 }

type trafficCounter struct {
	// I/O never acquires Gate.mu. Only record requires its own lock; Gate.mu
	// protects membership, rate baselines and the last durable snapshot.
	mu                                 sync.Mutex
	record                             trafficRecord
	saved                              trafficRecord
	sampled                            time.Time
	lastUp, lastDown, upRate, downRate uint64
	active                             map[*stream]Rule
}

func (t *trafficCounter) update(day int64, up, down uint64) trafficRecord {
	t.mu.Lock()
	defer t.mu.Unlock()
	r := &t.record
	if day > r.Day {
		r.Day, r.TodayUp, r.TodayDown = day, 0, 0
	}
	if day == r.Day {
		r.TodayUp += up
		r.TodayDown += down
	}
	r.TotalUp += up
	r.TotalDown += down
	return *r
}

type streamStats struct {
	visitor, owner *trafficCounter
	since          int64
	up, down       atomic.Uint64
}

func (c *stream) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.stats.add(uint64(n), 0)
	}
	return n, err
}
func (c *stream) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 {
		c.stats.add(0, uint64(n))
	}
	return n, err
}
func (s *streamStats) add(up, down uint64) {
	day := trafficDay(time.Now())
	s.visitor.update(day, up, down)
	s.owner.update(day, down, up)
	s.up.Add(up)
	s.down.Add(down)
}

func (g *Gate) initTrafficLocked() {
	g.traffic = make(map[string]*trafficCounter)
	now := time.Now()
	g.trafficSaved = now
	raw, err := os.ReadFile(filepath.Join(g.dir, "traffic.json"))
	if os.IsNotExist(err) {
		return
	}
	var records map[string]trafficRecord
	if err != nil || json.Unmarshal(raw, &records) != nil {
		log.Print("lan: cannot load traffic counters")
		return
	}
	for id, r := range records {
		t := &trafficCounter{record: r, saved: r, sampled: now, lastUp: r.TotalUp, lastDown: r.TotalDown}
		g.traffic[id] = t
	}
}

func (g *Gate) checkTrafficLocked(id string) *trafficCounter {
	t := g.traffic[id]
	if t != nil {
		if d, ok := g.st.Devices[id]; !ok || t.record.Identity != trafficIdentity(d) {
			// Keep the old entry only as a tombstone until the next
			// checkpoint. Reopening the ID replaces it with a fresh counter.
			return nil
		}
	}
	return t
}
func (g *Gate) openTrafficLocked(c *stream, r Rule) {
	if g.traffic == nil {
		g.traffic = make(map[string]*trafficCounter)
	}
	now := time.Now()
	attach := func(id string) *trafficCounter {
		t := g.checkTrafficLocked(id)
		if t == nil {
			t = &trafficCounter{record: trafficRecord{Identity: trafficIdentity(g.st.Devices[id]), Day: trafficDay(now)}, sampled: now}
			g.traffic[id] = t
		}
		if t.active == nil {
			t.active = make(map[*stream]Rule)
		}
		t.active[c] = r
		return t
	}
	owner, _, _ := strings.Cut(r.Target, ".")
	c.stats.visitor, c.stats.owner, c.stats.since = attach(r.From), attach(owner), now.Unix()
}
func (g *Gate) closeTrafficLocked(c *stream) {
	s := &c.stats
	r, ok := s.visitor.active[c]
	if !ok {
		return
	}
	now := time.Now().Unix()
	g.recordConnection(event{At: now, Kind: "connection", Source: r.From, Target: r.Target, Duration: max(0, now-s.since), Up: s.up.Load(), Down: s.down.Load()})
	delete(c.stats.visitor.active, c)
	delete(c.stats.owner.active, c)
}
func (g *Gate) trafficInfoLocked(id string) TrafficInfo {
	t := g.checkTrafficLocked(id)
	if t == nil {
		return TrafficInfo{}
	}
	rec := t.update(trafficDay(time.Now()), 0, 0)
	info := TrafficInfo{Active: len(t.active), UpRate: t.upRate, DownRate: t.downRate, TodayUp: rec.TodayUp, TodayDown: rec.TodayDown, TotalUp: rec.TotalUp, TotalDown: rec.TotalDown}
	for c, r := range t.active {
		s := &c.stats
		up, down := s.up.Load(), s.down.Load()
		if t == s.owner {
			up, down = down, up
		}
		info.Connections = append(info.Connections, ConnectionInfo{r.From, r.Target, s.since, up, down})
	}
	sort.Slice(info.Connections, func(i, j int) bool { return info.Connections[i].Since > info.Connections[j].Since })
	return info
}
func (g *Gate) sampleTrafficLocked(now time.Time) {
	for id := range g.traffic {
		t := g.checkTrafficLocked(id)
		if t == nil {
			continue
		}
		r := t.update(trafficDay(now), 0, 0)
		if seconds := now.Sub(t.sampled).Seconds(); seconds > 0 {
			t.upRate = uint64(float64(r.TotalUp-t.lastUp) / seconds)
			t.downRate = uint64(float64(r.TotalDown-t.lastDown) / seconds)
			t.sampled, t.lastUp, t.lastDown = now, r.TotalUp, r.TotalDown
		}
	}
	if now.Sub(g.trafficSaved) >= 30*time.Second {
		g.saveTrafficLocked(now)
		g.collectHistory(now)
	}
}
func (g *Gate) flushTrafficLocked() { g.saveTrafficLocked(time.Now()) }
func (g *Gate) saveTrafficLocked(now time.Time) {
	if g.dir == "" {
		return
	}
	records := make(map[string]trafficRecord, len(g.traffic))
	dirty := false
	for id := range g.traffic {
		if t := g.checkTrafficLocked(id); t != nil {
			r := t.update(trafficDay(now), 0, 0)
			records[id] = r
			dirty = dirty || r != t.saved
		} else {
			dirty = true
		}
	}
	// Throttle attempts even after an I/O failure; saved stays unchanged for retry.
	g.trafficSaved = now
	if !dirty {
		return
	}
	raw, err := json.Marshal(records)
	if err != nil || atomicSave(filepath.Join(g.dir, "traffic.json"), raw) != nil {
		log.Print("lan: cannot save traffic counters")
		return
	}
	for id, t := range g.traffic {
		if r, ok := records[id]; ok {
			t.saved = r
		} else {
			delete(g.traffic, id)
		}
	}
}
