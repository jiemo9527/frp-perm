package lan

import (
	"encoding/json"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestHistoryPersistence(t *testing.T) {
	g := trafficGate(t)
	before := time.Now().Unix()
	g.mu.Lock()
	g.recordEvent("edit", "admin", "a", "add")
	g.mu.Unlock()
	g.recordEvent("online", "a", "", "")
	next := &Gate{dir: g.dir}
	rows := next.historyView().([]event)
	if len(rows) != 2 || rows[0].Kind != "online" || rows[1].At < before || rows[1].At > time.Now().Unix() || rows[1].Source != "admin" || rows[1].Target != "a" || rows[1].Detail != "add" {
		t.Fatal(rows)
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() { defer wg.Done(); g.recordEvent("edit", "admin", "b", "add"); next.historyView() }()
	}
	wg.Wait()
	if n := len(g.historyView().([]event)); n != 18 {
		t.Fatal(n)
	}
}
func TestHistoryRetention(t *testing.T) {
	g := trafficGate(t)
	path := filepath.Join(g.dir, "history.jsonl")
	var b strings.Builder
	enc := json.NewEncoder(&b)
	now := time.Now().Unix()
	for i := range historyLimit + 1 {
		enc.Encode(event{Kind: "connection", At: now, Up: uint64(i)})
	}
	enc.Encode(event{Kind: "expired", At: now - 31*86400})
	b.WriteString(`{"partial":`)
	if err := os.WriteFile(path, []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}
	g.recordEvent("online", "b", "", "")
	rows := g.historyView().([]event)
	if len(rows) != historyLimit || rows[0].Kind != "online" || rows[1].Up != historyLimit || rows[historyLimit-1].Up != 2 {
		t.Fatal(len(rows))
	}
	raw, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(raw), "expired") || strings.Contains(string(raw), "partial") {
		t.Fatal("not compacted", err)
	}
}

func TestHistoryConnection(t *testing.T) {
	g := trafficGate(t)
	l, r := net.Pipe()
	defer r.Close()
	c := g.Track(l, Rule{"a", "b.ssh"}).(*stream)
	c.stats.since -= 5
	c.stats.add(7, 11)
	c.Close()
	c.Close()
	rows := g.historyView().([]event)
	if len(rows) != 1 || rows[0].Kind != "connection" || rows[0].Source != "a" || rows[0].Target != "b.ssh" || rows[0].Duration < 5 || rows[0].Up != 7 || rows[0].Down != 11 {
		t.Fatal(rows)
	}
}

func TestHistorySession(t *testing.T) {
	g := trafficGate(t)
	key := randomSecret()
	s := newSessionStore(g.dir)
	request := func(path, token string, status int) string {
		r := httptest.NewRequest("POST", "/api/"+path, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.authorize(w, r, key)
		if w.Code != status {
			t.Fatal(w.Code)
		}
		return w.Body.String()
	}
	request("login", "invalid", 401)
	var response struct{ Session string }
	if json.Unmarshal([]byte(request("login", key, 200)), &response) != nil || response.Session == "" {
		t.Fatal("login")
	}
	request("logout", response.Session, 204)
	rows := g.historyView().([]event)
	if len(rows) != 2 || rows[0].Kind != "logout" || rows[1].Kind != "login" || rows[1].Source != "192.0.2.1" {
		t.Fatal("session events")
	}
	raw, err := os.ReadFile(filepath.Join(g.dir, "history.jsonl"))
	if err != nil || strings.Contains(string(raw), key) || strings.Contains(string(raw), response.Session) || strings.Contains(string(raw), sessionID(key, response.Session)) {
		t.Fatal("unsafe history", err)
	}
}
func TestHistoryRedactionAndIdleExpiry(t *testing.T) {
	g := trafficGate(t)
	secret := randomSecret()
	g.recordEvent("edit", secret, "a", "token="+secret)
	g.recordEvent("edit", "admin", "b", "-----BEGIN PRIVATE KEY-----")
	path := filepath.Join(g.dir, "history.jsonl")
	raw, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(raw), secret) || strings.Contains(string(raw), "PRIVATE KEY") {
		t.Fatal("secret persisted", err)
	}
	if len(g.historyView().([]event)) != 2 {
		t.Fatal("missing events")
	}
	g.sampleTrafficLocked(time.Now().Add(31 * 24 * time.Hour))
	if raw, err = os.ReadFile(path); err != nil || len(raw) != 0 {
		t.Fatal("idle retention", err)
	}
}
