package client

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fatedier/frp/client/proxy"
	"github.com/fatedier/frp/pkg/msg"
)

func TestAndroidRegistrations(t *testing.T) {
	// A UDP-only service has no suffix; a dual service has two wrappers.
	services := []*proxy.WorkingStatus{
		{Name: "wadb", Type: "sudp", Phase: proxy.ProxyPhaseRunning},
		{Name: "手机", Type: "stcp", Phase: proxy.ProxyPhaseWaitStart},
		{Name: "手机.udp", Type: "sudp", Phase: proxy.ProxyPhaseStartErr, Err: "private reason"},
	}
	require.Equal(t, "sudp:wadb=running stcp:手机=pending sudp:手机.udp=failed", androidRegistrations(services))
	// An unchanged running service won't get another NewProxyResp on a re-push.
	services[1].Phase = proxy.ProxyPhaseRunning
	require.Equal(t, "stcp:手机=running", androidRegistrations(services[1:2]))
	require.Equal(t, "none", androidRegistrations(nil))
	// During a timed retry the wrapper retains its last failure until success.
	retrying := &proxy.WorkingStatus{Name: "web", Type: "stcp", Phase: proxy.ProxyPhaseWaitStart, Err: "denied"}
	require.Equal(t, "stcp:web=failed", androidRegistrations([]*proxy.WorkingStatus{retrying}))
}

func TestAndroidRegistrationRepush(t *testing.T) {
	ctl, conn := managedPipe(t)
	cfg := &msg.ManagedConfig{Revision: "udp", Publish: []msg.ManagedPublish{{Name: "wadb", Type: "sudp", Secret: "s", Port: 5001}}}
	require.NoError(t, msg.WriteMsg(conn, cfg))
	wire := waitManagedPublish(t, conn, cfg.Revision)
	check := func(reason, want string) {
		t.Helper()
		require.NoError(t, msg.WriteMsg(conn, &msg.NewProxyResp{ProxyName: wire, Error: reason}))
		cfg.Revision += "-again"
		require.NoError(t, msg.WriteMsg(conn, cfg))
		for readStatus(t, conn).Revision != cfg.Revision {
		}
		require.Equal(t, want, androidRegistrations(ctl.pm.GetAllProxyStatus()))
	}
	check("", "sudp:wadb=running")
	cfg.Revision = "tcp"
	cfg.Publish[0].Type = "stcp"
	require.NoError(t, msg.WriteMsg(conn, cfg))
	require.Equal(t, wire, waitManagedPublish(t, conn, cfg.Revision))
	require.Equal(t, "stcp:wadb=pending", androidRegistrations(ctl.pm.GetAllProxyStatus()))
	check("denied", "stcp:wadb=failed")
}
