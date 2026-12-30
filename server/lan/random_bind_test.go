package lan

import (
	"fmt"
	"testing"
)

func TestRandomVisitorPort(t *testing.T) {
	dir := t.TempDir()
	g, err := Open(dir, "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []Edit{{Op: "add", ID: "pc"}, {Op: "add", ID: "home", LAN: true}, {Op: "service", ID: "pc", Service: "manual", Port: 21001, Bind: 21002}} {
		if err = g.Apply(e); err != nil {
			t.Fatal(err)
		}
	}
	e := Edit{Op: "service", ID: "pc", Service: "both", Port: 6000, Protocol: "tcp+udp"}
	if err = g.Apply(e); err != nil {
		t.Fatal(err)
	}
	svc := g.st.Devices["pc"].Services["both"]
	if svc.Bind < 20000 || svc.Bind > 29999 || svc.Bind == 21001 || svc.Bind == 21002 || svc.Port != 6000 {
		t.Fatal("automatic bind")
	}
	g, err = Open(dir, "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if v := g.st.delivery("home").Visit; len(v) != 3 || v[0].Bind != svc.Bind || v[1].Bind != svc.Bind {
			t.Fatal("unstable dual visitor port")
		}
	}
	e.Op = "update"
	e.Previous = "both"
	if err = g.Apply(e); err != nil {
		t.Fatal(err)
	}
	next := g.st.Devices["pc"].Services["both"]
	if next.Bind == svc.Bind || next.Key != svc.Key || next.UDPKey != svc.UDPKey || !g.st.Allowed("home", "pc.both") {
		t.Fatal("reroll must preserve grants and keys")
	}
	t.Logf("target :6000, dual bind %d then %d; preserved grant and secrets", svc.Bind, next.Bind)
	delete(g.st.Devices["pc"].Services, "both")
	g.st.Rules = nil
	for i := 20000; i <= 29999; i++ {
		if i != 23912 {
			g.st.Devices["pc"].Services[fmt.Sprint(i)] = Service{Bind: i, Port: 6000}
		}
	}
	e = Edit{Op: "service", ID: "pc", Service: "last", Protocol: "udp", Port: 6000}
	if err = g.Apply(e); err != nil || g.st.Devices["pc"].Services["last"].Bind != 23912 {
		t.Fatal("must find one remaining port", err)
	}
	e.Service = "overflow"
	if g.Apply(e) == nil {
		t.Fatal("exhaustion must fail")
	}
	if _, ok := g.st.Devices["pc"].Services["overflow"]; ok {
		t.Fatal("partial save")
	}
}
