package client

import (
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fatedier/frp/pkg/msg"
)

func managedPipe(t *testing.T) (*Control, net.Conn) {
	t.Helper()
	a, b := net.Pipe()
	ctl, _ := newTestControlForGracefulClose(t, a)
	ctl.sessionCtx.Common.Metadatas = map[string]string{msg.MetaManaged: "1"}
	ctl.sessionCtx.Common.User = "home"
	ctl.Run(nil, nil)
	t.Cleanup(func() { b.Close(); ctl.Close() })
	require.NoError(t, b.SetDeadline(time.Now().Add(5*time.Second)))
	return ctl, b
}

func readStatus(t *testing.T, b net.Conn) *msg.ManagedReport {
	t.Helper()
	m, err := msg.ReadMsg(b)
	require.NoError(t, err)
	require.IsType(t, &msg.ManagedReport{}, m)
	return m.(*msg.ManagedReport)
}

func TestManagedStatusVisitor(t *testing.T) {
	_, b := managedPipe(t)
	l, err := net.Listen("tcp4", "127.20.0.2:0")
	require.NoError(t, err)
	defer l.Close()
	cfg := &msg.ManagedConfig{Revision: "a", Visit: []msg.ManagedVisit{{Owner: "pc", Name: "rdp", Type: "stcp", Secret: "s", Loopback: "127.20.0.2", LocalPort: l.Addr().(*net.TCPAddr).Port, Bind: l.Addr().(*net.TCPAddr).Port}}}
	require.NoError(t, msg.WriteMsg(b, cfg))
	report := readStatus(t, b)
	require.Equal(t, "a", report.Revision)
	require.Equal(t, "apply_failed", report.Error)
	require.Equal(t, "bind_failed", report.Visits["pc.rdp"])
	require.NoError(t, l.Close())
	require.NoError(t, msg.WriteMsg(b, cfg))
	report = readStatus(t, b)
	require.Empty(t, report.Error)
	require.Equal(t, "listening", report.Visits["pc.rdp"])
	cfg.Revision = "b"
	cfg.Visit = append(cfg.Visit, cfg.Visit[0])
	require.NoError(t, msg.WriteMsg(b, cfg))
	report = readStatus(t, b)
	require.Equal(t, "b", report.Revision)
	require.Equal(t, "invalid", report.Error)
	require.Empty(t, report.Visits)
}
func TestManagedStatusRenewError(t *testing.T) {
	_, b := managedPipe(t)
	require.NoError(t, msg.WriteMsg(b, &msg.ManagedConfig{Revision: "rev", RenewCert: "invalid"}))
	report := readStatus(t, b)
	require.True(t, report.RenewError)
	require.Empty(t, report.Error)
}

func waitManagedPublish(t *testing.T, b net.Conn, rev string) string {
	t.Helper()
	var wire string
	var ack bool
	for !ack || wire == "" {
		m, err := msg.ReadMsg(b)
		require.NoError(t, err)
		switch m := m.(type) {
		case *msg.ManagedReport:
			if m.Revision == rev {
				require.Equal(t, "pending", m.Error)
				ack = true
			}
		case *msg.NewProxy:
			wire = m.ProxyName
		case *msg.CloseProxy:
		default:
			t.Fatalf("unexpected %T", m)
		}
	}
	return wire
}

func TestManagedStatusLatePublish(t *testing.T) {
	_, b := managedPipe(t)
	cfg := &msg.ManagedConfig{Revision: "a", Publish: []msg.ManagedPublish{{Name: "rdp.udp", Type: "sudp", Secret: "s", Port: 3389}}}
	require.NoError(t, msg.WriteMsg(b, cfg))
	wire := waitManagedPublish(t, b, "a")
	cfg.Revision = "b"
	cfg.Publish[0].Port++
	require.NoError(t, msg.WriteMsg(b, cfg))
	require.Equal(t, wire, waitManagedPublish(t, b, "b"))
	require.NoError(t, msg.WriteMsg(b, &msg.NewProxyResp{ProxyName: wire}))
	require.NoError(t, msg.WriteMsg(b, &msg.NewProxyResp{ProxyName: wire, Error: "denied"}))
	for {
		report := readStatus(t, b)
		require.Equal(t, "b", report.Revision)
		if report.Error == "pending" {
			continue
		}
		require.Equal(t, "apply_failed", report.Error)
		require.Equal(t, "publish_failed", report.Services["rdp.udp"])
		return
	}
}
func TestManagedStatusPeriodicHealth(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the periodic status tick")
	}
	_, b := managedPipe(t)
	require.NoError(t, b.SetDeadline(time.Now().Add(16*time.Second)))
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port
	cfg := &msg.ManagedConfig{Revision: "health", Publish: []msg.ManagedPublish{
		{Name: "rdp", Type: "stcp", Secret: "s", Port: port},
		{Name: "rdp.udp", Type: "sudp", Secret: "s", Port: port},
	}}
	require.NoError(t, msg.WriteMsg(b, cfg))
	seen := make(map[string]bool)
	for {
		m, err := msg.ReadMsg(b)
		require.NoError(t, err)
		switch v := m.(type) {
		case *msg.NewProxy:
			require.False(t, seen[v.ProxyName])
			seen[v.ProxyName] = true
			require.NoError(t, msg.WriteMsg(b, &msg.NewProxyResp{ProxyName: v.ProxyName}))
		case *msg.ManagedReport:
			require.Equal(t, "health", v.Revision)
			require.Len(t, v.Services, 2)
			if v.Error == "pending" {
				continue
			}
			require.Empty(t, v.Error)
			require.Equal(t, "registered", v.Services["rdp.udp"])
			require.Equal(t, "ok", v.Services["rdp"])
			require.NoError(t, l.Close())
			for {
				next := readStatus(t, b)
				require.Empty(t, next.Error)
				require.Equal(t, "registered", next.Services["rdp.udp"])
				if next.Services["rdp"] == "unreachable" {
					return
				}
			}
		default:
			t.Fatalf("unexpected %T", m)
		}
	}
}
