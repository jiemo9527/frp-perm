package lan

import (
	"io"
	"net"
	"testing"
	"time"
)

func policyGate(t *testing.T, dir string) *Gate {
	t.Helper()
	g, err := Open(dir, "10.80.0.0/24")
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func applyPolicy(t *testing.T, g *Gate, edits ...Edit) {
	t.Helper()
	for _, e := range edits {
		if err := g.Apply(e); err != nil {
			t.Fatalf("%s: %v", e.Op, err)
		}
	}
}

func TestPauseSelective(t *testing.T) {
	dir := t.TempDir()
	g := policyGate(t, dir)
	applyPolicy(t, g,
		Edit{Op: "add", ID: "home", LAN: true},
		Edit{Op: "add", ID: "pc"},
		Edit{Op: "add", ID: "other"},
		Edit{Op: "service", ID: "pc", Service: "desk", Port: 3389, Protocol: "tcp+udp"},
		Edit{Op: "service", ID: "pc", Service: "shell", Port: 22},
		Edit{Op: "grant", From: "other", Target: "pc.desk"},
	)
	svc := g.st.Devices["pc"].Services["desk"]
	var paused []net.Conn
	for _, name := range []string{"pc.desk", "pc.desk.udp", "pc.shell"} {
		a, b := net.Pipe()
		defer b.Close()
		c := g.Track(a, Rule{"home", name})
		if c == nil {
			t.Fatal(name)
		}
		defer c.Close()
		if name != "pc.shell" {
			paused = append(paused, b)
		}
	}
	wake := make(chan struct{}, 1)
	g.peers = map[string]*peer{"run": {wake: wake}}
	applyPolicy(t, g, Edit{Op: "pause", ID: "pc", Service: "desk"})
	if len(wake) != 1 || len(g.streams) != 1 || len(g.st.Rules) != 1 {
		t.Fatal("notification, streams or grants")
	}
	for _, c := range paused {
		_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
		if _, err := c.Read(make([]byte, 1)); err != io.EOF {
			t.Fatalf("paused stream not closed: %v", err)
		}
	}
	for _, r := range g.streams {
		if r.Target != "pc.shell" {
			t.Fatal(r)
		}
	}
	g = policyGate(t, dir)
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	if g.st.Allowed("home", "pc.desk") ||
		g.st.Allowed("other", "pc.desk") ||
		g.Publish("pc", "pc.desk", "stcp", svc.Key) ||
		g.Publish("pc", "pc.desk.udp", "sudp", svc.UDPKey) ||
		g.Track(a, Rule{"other", "pc.desk.udp"}) != nil ||
		len(g.st.delivery("pc").Publish) != 1 {
		t.Fatal("paused service still accessible")
	}
	applyPolicy(t, g,
		Edit{Op: "update", ID: "pc", Previous: "desk", Service: "desk", Port: 3389, Bind: svc.Bind, Protocol: "tcp+udp"},
	)
	if g.st.Allowed("other", "pc.desk") {
		t.Fatal("edit resumed service")
	}
	applyPolicy(t, g, Edit{Op: "resume", ID: "pc", Service: "desk"})
	if !g.st.Allowed("other", "pc.desk") || g.st.Devices["pc"].Services["desk"] != svc {
		t.Fatal("resume lost rule or service")
	}
}

func TestPoolAndAddress(t *testing.T) {
	dir := t.TempDir()
	g := policyGate(t, dir)
	applyPolicy(t, g, Edit{Op: "add", ID: "pc"}, Edit{Op: "service", ID: "pc", Service: "shell", Port: 22})
	old := g.st.Devices["pc"]
	applyPolicy(t, g, Edit{Op: "pool", Pool: "127.20.80.0/24", MinPort: 31000, MaxPort: 31000})
	if g.st.Devices["pc"].Loopback != old.Loopback {
		t.Fatal("pool changed existing IP")
	}
	applyPolicy(t, g,
		Edit{Op: "address", ID: "pc", Loopback: "127.20.80.99"},
		Edit{Op: "add", ID: "other"},
		Edit{Op: "service", ID: "other", Service: "desk", Port: 3389},
	)
	ip := g.st.Devices["other"].Loopback
	if ip != "127.20.80.1" || g.st.Devices["other"].Services["desk"].Bind != 31000 {
		t.Fatal("pool not used")
	}
	for _, e := range []Edit{
		{Op: "pool", Pool: "127.20.1.1/24"},
		{Op: "pool", Pool: "127.20.0.0/15"},
		{Op: "pool", Pool: "127.21.0.0/16"},
		{Op: "pool", Pool: "127.20.0.0/16", MinPort: 3, MaxPort: 2},
		{Op: "address", ID: "pc", Loopback: ip},
		{Op: "address", ID: "pc", Loopback: "127.20.81.1"},
		{Op: "service", ID: "pc", Service: "extra", Port: 80},
	} {
		if g.Apply(e) == nil {
			t.Fatal("accepted", e.Op)
		}
	}
	applyPolicy(t, g, Edit{Op: "remove", ID: "other"}, Edit{Op: "address", ID: "pc"}, Edit{Op: "pool", Pool: "127.20.0.0/16"})
	g = policyGate(t, dir)
	pc := g.st.Devices["pc"]
	if pc.Loopback != "127.20.80.2" ||
		pc.Services["shell"] != old.Services["shell"] ||
		g.st.MinPort != 20000 ||
		g.st.MaxPort != 29999 {
		t.Fatal("reroll or default ports")
	}
	for _, retired := range []string{ip, old.Loopback, "127.20.80.99"} {
		if g.Apply(Edit{Op: "address", ID: "pc", Loopback: retired}) == nil {
			t.Fatal("reused", retired)
		}
	}
}

func TestOrganizePersistence(t *testing.T) {
	dir := t.TempDir()
	g := policyGate(t, dir)
	applyPolicy(t, g,
		Edit{Op: "add", ID: "home", LAN: true},
		Edit{Op: "organize", ID: "home", Group: "  管理组  ", Favorite: true},
	)
	g = policyGate(t, dir)
	d := g.st.Devices["home"]
	if !d.Favorite || d.Group != "管理组" {
		t.Fatal("missing metadata")
	}
	applyPolicy(t, g, Edit{Op: "organize", ID: "home"})
	if d = g.st.Devices["home"]; d.Group != "" || d.Favorite || !d.LAN {
		t.Fatal("metadata not cleared")
	}
}

func TestLegacyLoopbackWatermark(t *testing.T) {
	dir := t.TempDir()
	g := policyGate(t, dir)
	g.st.LastLoopback = 8
	applyPolicy(t, g, Edit{Op: "add", ID: "pc"})
	if g.st.Devices["pc"].Loopback != "127.20.0.9" || g.Apply(Edit{Op: "address", ID: "pc", Loopback: "127.20.0.5"}) == nil {
		t.Fatal("legacy IP reuse")
	}
	applyPolicy(t, g, Edit{Op: "pool", Pool: "127.20.0.9/32"})
	if g.Apply(Edit{Op: "address", ID: "pc"}) == nil || policyGate(t, dir).st.Devices["pc"].Loopback != "127.20.0.9" {
		t.Fatal("exhaustion not atomic")
	}
}
