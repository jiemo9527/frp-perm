package lan

import (
	"encoding/json"
	"github.com/fatedier/frp/pkg/msg"
	"strings"
	"testing"
	"time"
)

func TestConnectionLeaseAndReport(t *testing.T) {
	g, err := Open(t.TempDir(), "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []Edit{{Op: "add", ID: "pc"}, {Op: "service", ID: "pc", Service: "tcp", Protocol: "tcp", Port: 5001, Bind: 18033}} {
		if err := g.Apply(e); err != nil {
			t.Fatal(err)
		}
	}
	old := g.st.Devices["pc"]
	login := &msg.Login{User: "pc", RunID: "first", Version: "test", Os: "windows", Metas: map[string]string{"perm_report": "1"}}
	if err := g.Reserve(login, "10.85.40.5:42", old.Token); err != nil {
		t.Fatal(err)
	}
	ch := make(chan *msg.ManagedConfig, 8)
	g.StartReserved("first", "pc", true, func(c *msg.ManagedConfig) error { ch <- c; return nil })
	defer g.Offline("first", "test end")
	var cfg *msg.ManagedConfig
	select {
	case cfg = <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("missing push")
	}
	if cfg.Revision == "" {
		t.Fatal("empty version")
	}
	login.RunID = "second"
	if g.Reserve(login, "10.85.40.6:44", old.Token) == nil {
		t.Fatal("duplicate accepted")
	}
	state := func() string { return string(g.snapshot()) }
	if strings.Contains(state(), "10.85.40.6") {
		t.Fatal("flagged before the first session proved alive")
	}
	r := &msg.ManagedReport{Revision: "stale", Services: map[string]string{"tcp": "ok"}}
	g.Report("first", r)
	if strings.Contains(state(), `"Sync":"synced"`) {
		t.Fatal("accepted stale report")
	}
	r.Revision = cfg.Revision
	r.Services["tcp"] = "unreachable"
	g.Report("first", r)
	if strings.Contains(state(), "10.85.40.6") {
		t.Fatal("flagged by a report that may have been in flight")
	}
	g.history["pc"].refusedAt -= duplicateAfter
	g.Report("first", r)
	if !strings.Contains(state(), "10.85.40.6") {
		t.Fatal("missing duplicate")
	}
	if !strings.Contains(state(), `"Sync":"synced"`) || !strings.Contains(state(), `"Status":"unreachable"`) {
		t.Fatal("report missing")
	}
	r.Error = old.Token
	g.Report("first", r)
	if strings.Contains(state(), old.Token) || !strings.Contains(state(), `"Sync":"failed"`) {
		t.Fatal("error handling")
	}
	if err := g.Apply(Edit{Op: "resetidentity", ID: "pc"}); err != nil {
		t.Fatal(err)
	}
	d := g.st.Devices["pc"]
	if d.Cert == old.Cert || d.Private == old.Private || d.Token == old.Token || d.Services["tcp"].Bind != 18033 || d.Services["tcp"].Key == old.Services["tcp"].Key {
		t.Fatal("reset failed")
	}
	if g.Reserve(login, "10.85.40.6:44", old.Token) == nil {
		t.Fatal("revoked credential")
	}
	if g.Reserve(login, "10.85.40.6:44", d.Token) != nil {
		t.Fatal("new login refused")
	}
	g.Offline("first", "late close")
	if g.owners["pc"] != "second" {
		t.Fatal("late cleanup")
	}
	g.Offline("second", "test end")
	if !json.Valid(g.snapshot()) {
		t.Fatal("invalid state")
	}
}

// A phone that changes networks logs in again before the server notices that
// the old link is dead. That is not a second machine.
func TestReconnectIsNotDuplicate(t *testing.T) {
	g := roleGate(t)
	login := func(run string) error {
		return g.Reserve(&msg.Login{User: "pc", RunID: run, Metas: map[string]string{"perm_loopback": "2"}}, "10.85.40.7:4000", g.Token("pc"))
	}
	start := func(run string) *msg.ManagedConfig {
		ch := make(chan *msg.ManagedConfig, 8)
		if !g.StartReserved(run, "pc", true, func(c *msg.ManagedConfig) error { ch <- c; return nil }) {
			t.Fatal("start", run)
		}
		select {
		case c := <-ch:
			return c
		case <-time.After(2 * time.Second):
			t.Fatal("missing push")
			return nil
		}
	}
	if err := login("old"); err != nil {
		t.Fatal(err)
	}
	start("old")
	for range 3 {
		if login("new") == nil {
			t.Fatal("displaced a session")
		}
	}
	g.history["pc"].refusedAt -= 25
	g.Offline("old", "控制连接已关闭")
	if err := login("new"); err != nil {
		t.Fatal(err)
	}
	defer g.Offline("new", "test end")
	g.Report("new", &msg.ManagedReport{Revision: start("new").Revision})
	if h := g.history["pc"]; h.DuplicateAt != 0 || h.LastSeen == 0 {
		t.Fatal("reconnect reported as a duplicate login")
	}
}
