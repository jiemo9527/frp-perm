package client

import (
	"errors"
	"net"
	"time"

	"github.com/fatedier/frp/pkg/msg"
	"github.com/fatedier/frp/pkg/util/util"
)

// Never dial a user-supplied address, or treat acceptance on the local
// listener as success. Resolve the STCP secret from the applied snapshot.
func (ctl *Control) handleManagedProbe(in *msg.ManagedConfig) {
	q := *in.Probe
	if len(q.ID) == 0 || len(q.ID) > 64 {
		return
	}
	ack := &msg.ManagedReport{Revision: in.Revision, ProbeID: q.ID, ProbeState: "failed"}
	ctl.managed.mu.Lock()
	s := ctl.managed.current
	var secret string
	if !ctl.managed.probing && s != nil && in.Revision != "" && s.base.Revision == in.Revision {
		for _, v := range s.visitors {
			b := v.GetBaseConfig()
			if b.Name == q.Target && b.Type == "stcp" && msg.ValidLoopback(b.BindAddr) && ctl.vm.IsRunning(b.Name) {
				secret = b.SecretKey
				break
			}
		}
	}
	if secret == "" {
		ctl.managed.mu.Unlock()
		_ = ctl.msgDispatcher.Send(ack)
		return
	}
	ctl.managed.probing = true
	ctl.managed.mu.Unlock()
	go func() {
		deadline := time.Now().Add(5 * time.Second)
		conn, err := ctl.connectServer()
		if err == nil {
			if managedSTCP(conn, ctl.sessionCtx.RunID, q.Target, secret, deadline) {
				ack.ProbeState = "open"
			}
			conn.Close()
		}
		ctl.managed.mu.Lock()
		ctl.managed.probing = false
		if ctl.managed.current != s {
			ack.ProbeState = "failed"
		}
		ctl.managed.mu.Unlock()
		_ = ctl.msgDispatcher.Send(ack)
	}()
}

// Only the normal visitor handshake goes on the wire. An immediate EOF
// (e.g. refused publisher dial) fails. Silence is not proof of a final dial:
// the server additionally requires a new publisher health report.
func managedSTCP(conn *msg.Conn, run, target, secret string, deadline time.Time) bool {
	if time.Until(deadline) <= 0 || conn.SetDeadline(deadline) != nil {
		return false
	}
	now := time.Now().Unix()
	if err := conn.WriteMsg(&msg.NewVisitorConn{RunID: run, ProxyName: target, Timestamp: now, SignKey: util.GetAuthKey(secret, now)}); err != nil {
		return false
	}
	var reply msg.NewVisitorConnResp
	if conn.ReadMsgInto(&reply) != nil || reply.Error != "" || reply.ProxyName != target {
		return false
	}
	until := time.Now().Add(1500 * time.Millisecond)
	if until.After(deadline) || conn.SetReadDeadline(until) != nil {
		return false
	}
	var buf [1]byte
	n, err := conn.Read(buf[:])
	var timeout net.Error
	return n > 0 || (errors.As(err, &timeout) && timeout.Timeout() && !time.Now().Before(until))
}
