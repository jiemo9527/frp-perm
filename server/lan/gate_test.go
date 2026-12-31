package lan

import (
	"encoding/json"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDirectionalIsolation(t *testing.T) {
	d := Device{Services: map[string]Service{"rdp": {}, "files": {}}}
	s := State{Devices: map[string]Device{"pc": d, "phone": d, "third": d, "home": {LAN: true}}}
	if s.Allowed("phone", "pc.rdp") {
		t.Fatal("not isolated")
	}
	s.Rules = []Rule{{"phone", "pc.rdp"}}
	if !s.Allowed("phone", "pc.rdp") {
		t.Fatal("explicit permission should work")
	}
	for _, r := range []Rule{{"pc", "phone.rdp"}, {"phone", "pc.files"}, {"third", "pc.rdp"}, {"phone", "home.rdp"}, {"phone", "pc"}, {"ghost", "pc.rdp"}, {"home", "pc.none"}} {
		if s.Allowed(r.From, r.Target) {
			t.Fatal(r)
		}
	}
	if !s.Allowed("home", "pc.rdp") || !s.Allowed("home", "phone.files") {
		t.Fatal("manager must reach every service without rules")
	}
	for _, id := range []string{"phone", "pc"} {
		off := d
		off.Disabled = true
		s.Devices[id] = off
		if s.Allowed("phone", "pc.rdp") {
			t.Fatal("disabled", id)
		}
		s.Devices[id] = d
	}
}
func TestRevokeClosesActiveStreamAndPersists(t *testing.T) {
	g := &Gate{dir: t.TempDir(), st: State{Devices: map[string]Device{"pc": {Services: map[string]Service{"rdp": {Port: 3389, Bind: 33001}}}, "phone": {}}}}
	r := Rule{"phone", "pc.rdp"}
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	if g.Track(a, r) != nil {
		t.Fatal("unexpected grant")
	}
	e := Edit{Op: "grant", From: r.From, Target: r.Target}
	if err := g.Apply(e); err != nil {
		t.Fatal(err)
	}
	c := g.Track(a, r)
	if c == nil {
		t.Fatal("denied")
	}
	defer c.Close()
	e.Op = "revoke"
	if err := g.Apply(e); err != nil {
		t.Fatal(err)
	}
	b.SetReadDeadline(time.Now().Add(time.Second))
	_, err := b.Read(make([]byte, 1))
	if err == nil || os.IsTimeout(err) {
		t.Fatal("still open")
	}
	data, err := os.ReadFile(filepath.Join(g.dir, "policy.json"))
	var s State
	if err != nil || json.Unmarshal(data, &s) != nil || len(s.Rules) > 0 || len(s.Devices) != 2 {
		t.Fatal("not saved")
	}
	if g.Track(a, r) != nil {
		t.Fatal("reused old config")
	}
}
func TestLAN(t *testing.T) {
	g := Gate{LAN: netip.MustParsePrefix("10.85.40.0/24")}
	for _, s := range []string{"10.85.40.150:1234", "127.0.0.1:1234"} {
		if !g.Local(s) {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"10.0.0.2:234", "10.85.41.10:2", "[2001:db8::123]:80", "garbage"} {
		if g.Local(s) {
			t.Fatal(s)
		}
	}
}

func TestServiceAndBlockedTarget(t *testing.T) {
	g := &Gate{dir: t.TempDir(), st: State{Devices: map[string]Device{"pc": {}, "home": {LAN: true}, "phone": {}}}}
	svc := Edit{Op: "service", ID: "pc", Service: "rdp", Port: 3389, Bind: 23389}
	if err := g.Apply(svc); err != nil {
		t.Fatal(err)
	}
	if len(g.st.Devices["pc"].Services["rdp"].Key) < 32 {
		t.Fatal("no key")
	}
	svc.ID = "home"
	svc.Bind++
	if err := g.Apply(svc); err != nil || g.st.Allowed("phone", "home.rdp") {
		t.Fatal("a manager may publish, isolated by default", err)
	}
	svc.ID = "phone"
	svc.Bind--
	if g.Apply(svc) == nil {
		t.Fatal("port reused")
	}
	if g.Apply(Edit{Op: "grant", From: "home", Target: "pc.rdp"}) == nil {
		t.Fatal("managers need no rule")
	}
	for _, step := range []struct {
		e  Edit
		on bool
	}{{Edit{Op: "grant", From: "phone", Target: "pc.rdp"}, true}, {Edit{Op: "disable", ID: "pc"}, false}, {Edit{Op: "enable", ID: "pc"}, true}} {
		if err := g.Apply(step.e); err != nil {
			t.Fatal(err)
		}
		if g.st.Allowed("phone", "pc.rdp") != step.on || g.st.Allowed("home", "pc.rdp") != step.on {
			t.Fatal(step.e.Op)
		}
	}
}
func TestWriteFailure(t *testing.T) {
	g := &Gate{dir: filepath.Join(t.TempDir(), "missing"), st: State{Devices: map[string]Device{"pc": {Services: map[string]Service{"rdp": {}}}, "x": {}}}}
	if g.Apply(Edit{Op: "grant", From: "x", Target: "pc.rdp"}) == nil || len(g.st.Rules) > 0 {
		t.Fatal("write failure must not grant")
	}
}

func TestRegister(t *testing.T) {
	g, err := Open(t.TempDir(), "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	e := Edit{Op: "add", ID: "phone"}
	if err = g.Apply(e); err != nil {
		t.Fatal(err)
	}
	if g.Apply(e) == nil {
		t.Fatal("duplicate")
	}
	e.ID = "bad.value"
	if g.Apply(e) == nil {
		t.Fatal("malformed ID")
	}
	d := g.st.Devices["phone"]
	if d.Private == "" || d.Cert == "" {
		t.Fatal("no device credential")
	}
	other, err := Open(g.dir, "10.85.40.0/24")
	if err != nil || other.st.Devices["phone"].Cert != d.Cert {
		t.Fatal("restart lost identity")
	}
}
