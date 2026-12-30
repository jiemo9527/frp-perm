package lan

import (
	"encoding/json"
	"net"
	"testing"
)

func TestDualService(t *testing.T) {
	const proto = "tcp+udp"
	g, err := Open(t.TempDir(), "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []Edit{{Op: "add", ID: "pc"}, {Op: "add", ID: "visitor"}, {Op: "add", ID: "other"}, {Op: "service", ID: "pc", Service: "rdp", Port: 3389, Bind: 1001, Protocol: proto}} {
		if err := g.Apply(e); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"tcp", "udp", "tcp+udp", "https"} {
		if g.Apply(Edit{Op: "service", ID: "other", Service: "conflict", Port: 80, Bind: 1001, Protocol: p}) == nil {
			t.Fatalf("overlap %s", p)
		}
	}
	if g.Apply(Edit{Op: "grant", From: "visitor", Target: "pc.rdp.udp"}) == nil {
		t.Fatal("internal subchannel authorized directly")
	}
	var snapshot struct {
		Devices []struct{ Services []struct{ Tunnel string } }
	}
	if err := json.Unmarshal(g.snapshot(), &snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Devices) != 3 || len(snapshot.Devices[1].Services) != 1 || snapshot.Devices[1].Services[0].Tunnel != "stcp+sudp" || len(g.st.Devices["pc"].Services) != 1 {
		t.Fatal("partial service")
	}
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	udp := Rule{"visitor", "pc.rdp.udp"}
	if g.Track(a, udp) != nil {
		t.Fatal("default open")
	}
	if err := g.Apply(Edit{Op: "grant", From: "visitor", Target: "pc.rdp"}); err != nil {
		t.Fatal(err)
	}
	g, err = Open(g.dir, "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	if len(g.st.Rules) != 1 || g.Track(a, udp) == nil || g.Track(b, Rule{"visitor", "pc.rdp"}) == nil {
		t.Fatal("one rule must cover both transports")
	}
	if err := g.Apply(Edit{Op: "revoke", From: "visitor", Target: "pc.rdp"}); err != nil || len(g.streams) != 0 {
		t.Fatal("both streams must close")
	}
}
func TestDualCollisionDoesNotCreateHalfService(t *testing.T) {
	for _, proto := range []string{"tcp", "udp"} {
		g, err := Open(t.TempDir(), "10.85.40.0/24")
		if err != nil {
			t.Fatal(err)
		}
		if err = g.Apply(Edit{Op: "add", ID: "pc"}); err != nil {
			t.Fatal(err)
		}
		if err = g.Apply(Edit{Op: "service", ID: "pc", Service: "first", Port: 80, Bind: 1001, Protocol: proto}); err != nil {
			t.Fatal(err)
		}
		if g.Apply(Edit{Op: "service", ID: "pc", Service: "both", Port: 80, Bind: 1001, Protocol: "tcp+udp"}) == nil || len(g.st.Devices["pc"].Services) != 1 {
			t.Fatal("not atomic")
		}
	}
}
