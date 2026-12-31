package lan

import (
	"context"
	"errors"
	"github.com/fatedier/frp/pkg/msg"
	"net"
	"strings"
	"time"
)

type deviceInfo struct {
	LoopbackSupport bool
	ProbeSupport    bool
	TrafficInfo
	IP, OS, Arch, Version                                          string
	Since, Heartbeat, LastSeen, Disconnected, DuplicateAt, Expires int64
	Reason, DuplicateIP, RenewError, Sync, Revision, Ack, Error    string
	Visits                                                         map[string]string
	services                                                       map[string]string
	refusedAt                                                      int64 // First login refused since the last verdict.
	refusedIP                                                      string
}

// Clients report every 10 seconds. A session that still reports this long after
// a login was refused is alive, so the other login came from a second machine.
const duplicateAfter = 10

func (g *Gate) historyLocked(id string) *deviceInfo {
	if g.history == nil {
		g.history = make(map[string]*deviceInfo)
	}
	if g.history[id] == nil {
		g.history[id] = &deviceInfo{Sync: "offline"}
	}
	return g.history[id]
}
func metadata(s string) string {
	if len(s) > 80 {
		return ""
	}
	return strings.Map(func(r rune) rune {
		if r < 32 || r > 126 {
			return -1
		}
		return r
	}, s)
}

// Reserve only after token verification. Do not displace the existing owner.
func (g *Gate) Reserve(login *msg.Login, remote, token string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	id := login.User
	d, ok := g.st.Devices[id]
	if !ok || d.Disabled || token == "" || d.Token != token || login.RunID == "" || (d.LAN && !g.localLocked(remote)) {
		return errors.New("inactive device")
	}
	ip, _, _ := net.SplitHostPort(remote)
	h := g.historyLocked(id)
	if g.owners == nil {
		g.owners = make(map[string]string)
	}
	if g.owners[id] != "" {
		// Usually the same device returning before its broken link timed out here.
		// Report decides, see duplicateAfter.
		if h.refusedAt == 0 {
			h.refusedAt = time.Now().Unix()
		}
		h.refusedIP = ip
		return errors.New("device already connected")
	}
	g.owners[id] = login.RunID
	h.IP = ip
	h.LoopbackSupport = login.Metas["perm_loopback"] == "2"
	h.ProbeSupport = login.Metas["perm_probe"] == "1"
	h.OS = metadata(login.Os)
	h.Arch = metadata(login.Arch)
	h.Version = metadata(login.Version)
	return nil
}
func (g *Gate) Heartbeat(run string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if p := g.peers[run]; p != nil {
		h := g.historyLocked(p.id)
		h.Heartbeat = time.Now().Unix()
		h.LastSeen = h.Heartbeat
	}
}
func (g *Gate) Report(run string, r *msg.ManagedReport) {
	g.mu.Lock()
	defer g.mu.Unlock()
	p := g.peers[run]
	if p == nil || !p.reports || p.want == nil || r.Revision != p.want.Revision {
		return
	}
	if r.ProbeID != "" || r.ProbeState != "" {
		if j := p.probe; j != nil && j.src == p && j.request.ID == r.ProbeID && j.visit == p.want {
			select {
			case j.visitor <- r.ProbeState:
			default:
			}
		}
		return
	}
	now := time.Now()
	p.reported = now
	h := g.historyLocked(p.id)
	if h.refusedAt != 0 && now.Unix()-h.refusedAt >= duplicateAfter {
		h.DuplicateAt, h.DuplicateIP = h.refusedAt, h.refusedIP
		h.refusedAt = 0
	}
	h.LastSeen = now.Unix()
	h.Heartbeat = h.LastSeen
	h.Ack = r.Revision
	h.Error = ""
	h.Sync = "synced"
	h.services = map[string]string{}
	h.Visits = map[string]string{}
	for _, s := range p.want.Publish {
		v := r.Services[s.Name]
		switch {
		case v == "publish_failed":
			h.Error = "服务注册失败"
		case v == "ok" && s.Type == "stcp", v == "unreachable" && s.Type == "stcp", v == "registered" && s.Type == "sudp":
		default:
			v = "pending"
			h.Sync = "pending"
		}
		h.services[s.Name] = v
	}
	if j := p.probe; j != nil && p == j.dst && j.publish == p.want && j.refreshSent {
		// perm.2 sends a pending ACK before its fresh local connect result.
		switch state := h.services[j.name]; state {
		case "pending":
			j.pending = true
		case "ok", "unreachable", "publish_failed":
			if j.pending || state == "publish_failed" {
				select {
				case j.health <- state:
				default:
				}
			}
		}
	}
	for _, s := range p.want.Visit {
		k := s.Owner + "." + s.Name
		v := r.Visits[k]
		switch v {
		case "listening":
		case "bind_failed":
			h.Error = "访问端口监听失败：" + k
		default:
			v = "pending"
			h.Sync = "pending"
		}
		h.Visits[k] = v

	}
	if h.Error == "" {
		switch r.Error {
		case "":
		case "pending":
			h.Sync = "pending"
		case "invalid":
			h.Error = "客户端拒绝配置"
		default:
			h.Error = "客户端未能应用配置"
		}
	}
	if h.Error != "" {
		h.Sync = "failed"
	}
	if p.want.RenewCert != "" {
		g.confirmRenewalLocked(p.id, r)
		if r.RenewError || g.renewErrors[p.id] != "" {
			h.Sync = "failed"
			h.Error = "证书续期失败"
		} else if g.st.Devices[p.id].PendingCert != "" {
			h.Sync = "pending"
		}
	}
	if h.Sync == "synced" {
		p.attempts = 0
	}
}
func (g *Gate) infoLocked(id string, d Device, live bool) deviceInfo {
	h := *g.historyLocked(id)
	h.TrafficInfo = g.trafficInfoLocked(id)
	h.Expires = certificateExpiry(d.Cert)
	h.RenewError = g.renewErrors[id]
	if live && !h.LoopbackSupport && (d.LAN || len(g.st.delivery(id).Visit) > 0) {
		h.Sync = "unsupported"
		h.Error = "需要更新访问端以使用独立回环地址"
	}
	if !live {
		h.Sync = "offline"
		h.Visits = nil
		h.services = nil
		h.Since = 0
	}
	return h
}
func serviceInfo(h deviceInfo, name string, s Service, disabled bool) (string, map[string]string) {
	channels := map[string]string{}
	overall := "registered"
	if disabled {
		return "disabled", channels
	}
	if s.Paused {
		return "paused", channels
	}
	if h.Sync == "offline" {
		return "offline", channels
	}
	if h.Sync == "unsupported" && h.services == nil {
		return "unknown", channels
	}
	rank := map[string]int{"registered": 0, "ok": 1, "pending": 2, "unreachable": 3, "publish_failed": 4}
	for _, ch := range s.channels(name) {
		status := h.services[ch.name]
		if status == "" {
			status = "pending"
		}
		channels[ch.name] = status
		if rank[status] > rank[overall] {
			overall = status
		}
	}
	return overall, channels
}
func (g *Gate) Monitor(ctx context.Context) {
	g.recordEvent("start", "", "", "服务端启动")
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case now := <-tick.C:
			g.mu.Lock()
			g.sampleTrafficLocked(now)
			g.mu.Unlock()
		case <-ctx.Done():
			g.mu.Lock()
			g.sampleTrafficLocked(time.Now())
			g.closeHistoryLocked()
			g.flushTrafficLocked()
			g.mu.Unlock()
			return
		}
	}
}
