package lan

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func trafficGate(t *testing.T) *Gate {
	t.Helper()
	g := &Gate{dir: t.TempDir(), st: State{Devices: map[string]Device{
		"a": {LAN: true, Cert: "visitor-cert"}, "b": {Cert: "server-cert", Services: map[string]Service{"ssh": {Port: 22}}},
	}}}
	g.initTrafficLocked()
	return g
}

func TestTrafficPersistence(t *testing.T) {
	g := trafficGate(t)
	d := g.st.Devices["a"]
	d.Token = "visitor-secret"
	g.st.Devices["a"] = d
	l, r := net.Pipe()
	defer r.Close()
	c := g.Track(l, Rule{"a", "b.ssh"})
	defer c.Close()
	go func() { _, _ = r.Write([]byte("hello")) }()
	if n, err := c.Read(make([]byte, 8)); err != nil || n != 5 {
		t.Fatal(n, err)
	}
	g.flushTrafficLocked()
	raw, err := os.ReadFile(filepath.Join(g.dir, "traffic.json"))
	if err != nil || bytes.Contains(raw, []byte(d.Token)) {
		t.Fatal("invalid traffic file", err)
	}
	d.Cert = "renewed"
	g.st.Devices["a"] = d
	next := &Gate{dir: g.dir, st: g.st}
	next.initTrafficLocked()
	if v := next.trafficInfoLocked("a"); v.TotalUp != 5 || v.TodayUp != 5 || v.Active != 0 || v.UpRate != 0 {
		t.Fatal(v)
	}
	d.Token = "replacement"
	g.st.Devices["a"] = d
	if v := g.trafficInfoLocked("a"); v.TotalUp != 0 || v.Active != 0 {
		t.Fatal(v)
	}
	next.initTrafficLocked()
	if v := next.trafficInfoLocked("a"); v.TotalUp != 0 {
		t.Fatal(v)
	}
	delete(next.st.Devices, "b")
	next.flushTrafficLocked()
	raw, err = os.ReadFile(filepath.Join(g.dir, "traffic.json"))
	if err != nil || bytes.Contains(raw, []byte(`"b"`)) {
		t.Fatal("deleted identity retained", err)
	}
}

func TestTrafficDayBoundary(t *testing.T) {
	midnight := time.Date(2026, 12, 30, 16, 0, 0, 0, time.UTC)
	var counter trafficCounter
	counter.update(trafficDay(midnight.Add(-time.Nanosecond)), 10, 20)
	r := counter.update(trafficDay(midnight), 3, 4)
	if r.TodayUp != 3 || r.TodayDown != 4 || r.TotalUp != 13 || r.TotalDown != 24 {
		t.Fatal(r)
	}
}

func TestTrafficSaveInterval(t *testing.T) {
	g := trafficGate(t)
	start := g.trafficSaved
	l, r := net.Pipe()
	defer r.Close()
	c := g.Track(l, Rule{"a", "b.ssh"})
	defer c.Close()
	c.(*stream).stats.add(1, 2)
	g.sampleTrafficLocked(start.Add(2 * time.Second))
	path := filepath.Join(g.dir, "traffic.json")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("early save", err)
	}
	g.sampleTrafficLocked(start.Add(30 * time.Second))
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	delete(g.st.Devices, "b")
	g.sampleTrafficLocked(start.Add(32 * time.Second))
	raw, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(raw, []byte(`"b"`)) {
		t.Fatal("unthrottled save", err)
	}
	g.sampleTrafficLocked(start.Add(60 * time.Second))
	raw, err = os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte(`"b"`)) {
		t.Fatal("stale data", err)
	}
}

func TestTrafficConcurrentClose(t *testing.T) {
	g := trafficGate(t)
	var wg sync.WaitGroup
	for range 8 {
		l, r := net.Pipe()
		c := g.Track(l, Rule{"a", "b.ssh"})
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer r.Close()
			defer c.Close()
			for range 500 {
				c.(*stream).stats.add(2, 3)
			}
		}()
	}
	for range 100 {
		g.mu.Lock()
		g.sampleTrafficLocked(time.Now())
		g.trafficInfoLocked("b")
		g.mu.Unlock()
	}
	wg.Wait()
	if v := g.trafficInfoLocked("b"); v.TotalUp != 8*500*3 || v.TotalDown != 8*500*2 || v.Active != 0 {
		t.Fatal(v)
	}
}

func TestTrafficDirections(t *testing.T) {
	g := trafficGate(t)
	l, r := net.Pipe()
	defer r.Close()
	c := g.Track(l, Rule{"a", "b.ssh"})
	defer c.Close()
	start := time.Now()
	g.sampleTrafficLocked(start)
	go func() { _, _ = r.Write([]byte("abcd")); _, _ = r.Read(make([]byte, 8)) }()
	if n, err := c.Read(make([]byte, 8)); err != nil || n != 4 {
		t.Fatal(n, err)
	}
	if n, err := c.Write([]byte("xy")); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	for id, want := range map[string][2]uint64{"a": {4, 2}, "b": {2, 4}} {
		v := g.trafficInfoLocked(id)
		if v.Active != 1 || len(v.Connections) != 1 || v.TotalUp != want[0] || v.TotalDown != want[1] || v.TodayUp != want[0] || v.TodayDown != want[1] {
			t.Fatalf("%s: %+v", id, v)
		}
		s := v.Connections[0]
		if s.From != "a" || s.Target != "b.ssh" || s.Since <= 0 || s.Up != want[0] || s.Down != want[1] {
			t.Fatal(s)
		}
	}
	_ = c.Close()
	g.sampleTrafficLocked(start.Add(2 * time.Second))
	if v := g.trafficInfoLocked("a"); v.UpRate != 2 || v.DownRate != 1 || v.Active != 0 || v.TotalUp != 4 {
		t.Fatal(v)
	}
	g.sampleTrafficLocked(start.Add(4 * time.Second))
	if v := g.trafficInfoLocked("b"); v.UpRate != 0 || v.DownRate != 0 || v.Active != 0 || v.TotalDown != 4 {
		t.Fatal(v)
	}
}
