package client

import (
	"github.com/fatedier/frp/pkg/msg"
	"github.com/fatedier/frp/pkg/util/util"
	"github.com/stretchr/testify/require"
	"net"
	"testing"
	"time"
)

func TestManagedProbeNoReconfigure(t *testing.T) {
	_, b := managedPipe(t)
	require.NoError(t, msg.WriteMsg(b, &msg.ManagedConfig{Revision: "v"}))
	readStatus(t, b)
	require.NoError(t, msg.WriteMsg(b, &msg.ManagedConfig{Revision: "v", Probe: &msg.ManagedProbe{ID: "nonce", Target: "unknown"}}))
	a := readStatus(t, b)
	require.Equal(t, "nonce", a.ProbeID)
	require.Equal(t, "failed", a.ProbeState)
}
func TestManagedProbeHandshake(t *testing.T) {
	for _, state := range []string{"reject", "close", "quiet", "banner"} {
		t.Run(state, func(t *testing.T) {
			a, b := net.Pipe()
			defer b.Close()
			defer a.Close()
			require.NoError(t, b.SetDeadline(time.Now().Add(3*time.Second)))
			done := make(chan bool, 1)
			go func() {
				defer a.Close()
				done <- managedSTCP(msg.NewConn(a, msg.NewV1ReadWriter(a)), "run", "pc.app", "secret", time.Now().Add(2500*time.Millisecond))
			}()
			var m msg.NewVisitorConn
			require.NoError(t, msg.ReadMsgInto(b, &m))
			require.Equal(t, "run", m.RunID)
			require.Equal(t, "pc.app", m.ProxyName)
			require.Equal(t, util.GetAuthKey("secret", m.Timestamp), m.SignKey)
			resp := &msg.NewVisitorConnResp{ProxyName: m.ProxyName}
			if state == "reject" {
				resp.Error = "denied"
			}
			require.NoError(t, msg.WriteMsg(b, resp))
			if state == "close" {
				b.Close()
			} else {
				if state == "banner" {
					_, err := b.Write([]byte{1})
					require.NoError(t, err)
				}
				n, err := b.Read(make([]byte, 1))
				require.Zero(t, n)
				require.Error(t, err)
			}
			require.Equal(t, state == "quiet" || state == "banner", <-done)
		})
	}
}
