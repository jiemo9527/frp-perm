package lan

import (
	"testing"
	"time"
)

func TestLoopbackAssignments(t *testing.T) {
	dir := t.TempDir()
	g, err := Open(dir, "10.80.0.0/24")
	if err != nil {
		t.Fatal(err)
	}
	edit := func(e Edit) {
		t.Helper()
		if err := g.Apply(e); err != nil {
			t.Fatal(err)
		}
	}
	edit(Edit{Op: "add", ID: "home", LAN: true})
	for _, id := range []string{"pc", "other"} {
		edit(Edit{Op: "add", ID: id})
		edit(Edit{Op: "service", ID: id, Service: "desk", Protocol: "tcp+udp", Port: 3389})
	}
	got := func() *peer { return &peer{id: "home", reports: true, aliases: true} }
	v := g.nextLocked(got(), time.Now()).Visit
	if len(v) != 4 || v[0].Loopback == v[2].Loopback || v[0].Loopback != v[1].Loopback || v[0].LocalPort == v[2].LocalPort {
		t.Fatal("distinct device addresses and allocated ports expected")
	}
	for _, visit := range v {
		if visit.LocalPort != visit.Bind || visit.Bind < 20000 || visit.Bind > 29999 {
			t.Fatalf("independent and legacy addresses must share the allocated port: got %d, want %d", visit.LocalPort, visit.Bind)
		}
	}
	if len(g.st.delivery("other").Visit) != 0 || len(g.nextLocked(&peer{id: "home"}, time.Now()).Visit) != 0 {
		t.Fatal("legacy or isolation")
	}
	edit(Edit{Op: "grant", From: "pc", Target: "other.desk"})
	if c := g.nextLocked(&peer{id: "pc", reports: true, aliases: true}, time.Now()); len(c.Visit) != 2 || c.Visit[0].Loopback != g.st.Devices["other"].Loopback {
		t.Fatal("authorized peer needs the same independent address")
	}
	if c := g.nextLocked(&peer{id: "pc"}, time.Now()); len(c.Visit) != 0 || len(c.Publish) != 2 {
		t.Fatal("old publisher must not receive legacy listeners")
	}
	edit(Edit{Op: "rename", ID: "pc", Label: "new"})
	edit(Edit{Op: "service", ID: "pc", Service: "extra", Protocol: "tcp", Port: 3389})
	g, err = Open(dir, "10.80.0.0/24")
	if err != nil {
		t.Fatal(err)
	}
	v2 := g.nextLocked(got(), time.Now()).Visit
	if v2[2].Loopback != v[2].Loopback || v2[2].LocalPort == v2[4].LocalPort {
		t.Fatal("persistence or colliding port")
	}
	edit(Edit{Op: "remove", ID: "pc"})
	edit(Edit{Op: "add", ID: "newpc"})
	if g.st.Devices["newpc"].Loopback == v[2].Loopback {
		t.Fatal("address reuse risks cross-device saved credentials")
	}
}
