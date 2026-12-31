package lan

import (
	"context"
	"github.com/fatedier/frp/pkg/msg"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestProbePaused(t *testing.T) {
	s := State{Devices: map[string]Device{"mgr": {LAN: true}, "pc": {Services: map[string]Service{"a": {Paused: true}, "b": {}}}}}
	status, _ := serviceInfo(deviceInfo{}, "a", s.Devices["pc"].Services["a"], false)
	require.Equal(t, "paused", status)
	if c := s.delivery("pc"); len(c.Publish) != 1 || c.Publish[0].Name != "b" {
		t.Fatal("paused publication")
	}
	if c := s.delivery("mgr"); len(c.Visit) != 1 || c.Visit[0].Name != "b" {
		t.Fatal("paused visit")
	}
}
func TestProbeSession(t *testing.T) {
	g, err := Open(t.TempDir(), "10.85.40.0/24")
	require.NoError(t, err)
	for _, e := range []Edit{{Op: "add", ID: "mgr", LAN: true}, {Op: "add", ID: "pc"}, {Op: "service", ID: "pc", Service: "app", Protocol: "tcp+udp", Port: 5001, Bind: 18033}} {
		require.NoError(t, g.Apply(e))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err = g.Probe(ctx, "mgr", "pc", "app.udp")
	require.Error(t, err)
	_, err = g.Probe(ctx, "pc", "pc", "app")
	require.Error(t, err)
	watch := func(id string, meta map[string]string) chan *msg.ManagedConfig {
		ch := make(chan *msg.ManagedConfig, 5)
		require.NoError(t, g.Reserve(&msg.Login{User: id, RunID: id, Metas: meta}, "127.0.0.1:42", g.Token(id)))
		require.True(t, g.StartReserved(id, id, true, func(c *msg.ManagedConfig) error { ch <- c; return nil }))
		t.Cleanup(func() { g.Offline(id, "end") })
		return ch
	}
	recv := func(ch chan *msg.ManagedConfig) *msg.ManagedConfig {
		select {
		case c := <-ch:
			return c
		case <-ctx.Done():
			t.Fatal("missing command")
			return nil
		}
	}
	pc := watch("pc", nil)
	pub := recv(pc)
	health := func(state string) {
		g.Report("pc", &msg.ManagedReport{Revision: pub.Revision, Services: map[string]string{"app": state, "app.udp": "registered"}})
	}
	health("ok")
	legacy := watch("mgr", map[string]string{"perm_loopback": "2"})
	recv(legacy)
	unsupported, err := g.Probe(ctx, "mgr", "pc", "app")
	require.NoError(t, err)
	require.Equal(t, "unsupported", unsupported.TCP)
	g.Offline("mgr", "legacy")
	mgr := watch("mgr", map[string]string{"perm_loopback": "2", "perm_probe": "1"})
	cfg := recv(mgr)
	g.Report("mgr", &msg.ManagedReport{Revision: cfg.Revision, Visits: map[string]string{"pc.app": "listening"}})
	got := make(chan ProbeResult, 1)
	go func() { v, _ := g.Probe(ctx, "mgr", "pc", "app"); got <- v }()
	cmd := recv(mgr)
	require.NotNil(t, cmd.Probe)
	require.Equal(t, "pc.app", cmd.Probe.Target)
	require.Empty(t, cmd.Visit)
	require.Equal(t, pub, recv(pc))
	health("pending")
	health("ok")
	ack := &msg.ManagedReport{Revision: cfg.Revision, ProbeID: cmd.Probe.ID, ProbeState: "open"}
	g.Report("pc", ack)
	ack.Revision = "stale"
	g.Report("mgr", ack)
	ack.Revision = cfg.Revision
	g.Report("mgr", ack)
	select {
	case v := <-got:
		require.Equal(t, ProbeResult{TCP: "ok", UDP: "registered"}, v)
	case <-ctx.Done():
		t.Fatal("timeout")
	}
	g.mu.Lock()
	listening := g.history["mgr"].Visits["pc.app"]
	g.peers["mgr"].lastProbe = time.Time{}
	g.peers["pc"].lastProbe = time.Time{}
	g.mu.Unlock()
	require.Equal(t, "listening", listening)
	go func() { v, _ := g.Probe(ctx, "mgr", "pc", "app"); got <- v }()
	second := recv(mgr)
	recv(pc)
	busy, _ := g.Probe(ctx, "mgr", "pc", "app")
	require.Equal(t, "failed", busy.TCP)
	ack.ProbeID = second.Probe.ID
	g.Report("mgr", ack)
	health("pending")
	health("unreachable")
	select {
	case v := <-got:
		require.Equal(t, "failed", v.TCP)
		require.Contains(t, v.Error, "发布端")
	case <-ctx.Done():
		t.Fatal("timeout")
	}

}
