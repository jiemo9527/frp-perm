package lan

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/fatedier/frp/pkg/msg"
)

// TCP ok combines authenticated STCP admission (without an immediate close)
// and a fresh publisher-side loopback connect. STCP does not acknowledge the
// final dial on that particular stream; this is not an application handshake.
type ProbeResult struct{ TCP, UDP, Error string }

type probeJob struct {
	src, dst                        *peer
	visit, publish                  *msg.ManagedConfig
	request                         msg.ManagedProbe
	name                            string
	service                         Service
	visitor, health                 chan string
	visitSent, refreshSent, pending bool
	ctx                             context.Context
}

func (g *Gate) currentProbeLocked(j *probeJob) bool {
	return j.ctx.Err() == nil && g.peers[j.src.run] == j.src && g.peers[j.dst.run] == j.dst && j.src.want == j.visit && j.dst.want == j.publish && g.st.Allowed(j.src.id, j.request.Target) && g.st.Devices[j.dst.id].Services[j.name] == j.service
}

func (g *Gate) probeCommandLocked(p *peer) *msg.ManagedConfig {
	j := p.probe
	if j == nil || !g.currentProbeLocked(j) {
		return nil
	}
	if p == j.src && !j.visitSent {
		j.visitSent = true
		return &msg.ManagedConfig{Revision: j.visit.Revision, Probe: &j.request}
	}
	if p == j.dst && !j.refreshSent {
		j.refreshSent = true
		// Old publishers understand only full snapshots. Reapply the identical
		// revision to trigger health reporting without replacing any tunnels.
		return j.publish
	}
	return nil
}

func (g *Gate) Probe(parent context.Context, from, id, service string) (ProbeResult, error) {
	ctx, cancel := context.WithTimeout(parent, 7*time.Second)
	defer cancel()
	g.mu.Lock()
	defer g.mu.Unlock()
	var result ProbeResult
	target := id + "." + service
	d := g.st.Devices[id]
	svc, ok := d.Services[service]
	if !ok || !g.st.Allowed(from, target) || svc.tunnel() == "" {
		return result, errors.New("服务不存在、已暂停或无访问权限")
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	src, dst := g.peers[g.owners[from]], g.peers[g.owners[id]]
	for _, ch := range svc.channels(service) {
		if ch.kind == "sudp" {
			result.UDP = "unknown"
			if dst != nil && dst.want != nil && time.Since(dst.reported) < 35*time.Second && g.historyLocked(id).services[ch.name] == "registered" && slices.Contains(dst.want.Publish, msg.ManagedPublish{Name: ch.name, Type: ch.kind, Secret: ch.secret, Port: svc.Port}) {
				result.UDP = "registered"
			}
		}
	}
	if svc.tunnel() == "sudp" {
		return result, nil
	}
	result.TCP = "failed"
	fail := func(reason string) (ProbeResult, error) { result.Error = reason; return result, nil }
	if src == nil || dst == nil {
		return fail("访问端或发布端离线")
	}
	if !src.aliases || !src.reports || !g.historyLocked(from).ProbeSupport || !dst.reports {
		result.TCP = "unsupported"
		return fail("需更新访问端或使用支持状态回执的发布端")
	}
	visit := msg.ManagedVisit{Owner: id, Name: service, Type: "stcp", Secret: svc.Key, Bind: svc.Bind, Loopback: d.Loopback, LocalPort: svc.Bind}
	pub := msg.ManagedPublish{Name: service, Type: "stcp", Secret: svc.Key, Port: svc.Port}
	if src.want == nil || dst.want == nil || !slices.Contains(src.want.Visit, visit) || !slices.Contains(dst.want.Publish, pub) || g.historyLocked(from).Visits[target] != "listening" {
		return fail("配置尚未同步或访问端未监听")
	}
	now := time.Now()
	if src.probe != nil || dst.probe != nil || now.Sub(src.lastProbe) < time.Second || now.Sub(dst.lastProbe) < time.Second {
		return fail("探测繁忙，请稍后重试")
	}
	j := &probeJob{ctx: ctx, src: src, dst: dst, visit: src.want, publish: dst.want, name: service, service: svc, request: msg.ManagedProbe{ID: randomSecret()[:24], Target: target}, visitor: make(chan string, 1), health: make(chan string, 1)}
	for _, p := range []*peer{src, dst} {
		p.probe = j
		p.lastProbe = now
		select {
		case p.wake <- struct{}{}:
		default:
		}
	}
	g.mu.Unlock()
	reason := j.wait()
	g.mu.Lock()
	src.probe, dst.probe = nil, nil
	if reason != "" {
		return fail(reason)
	}
	if !g.currentProbeLocked(j) || g.historyLocked(from).Visits[target] != "listening" || g.historyLocked(id).services[service] != "ok" {
		return fail("配置、状态或会话已变化，请重试")
	}
	result.TCP = "ok"
	return result, nil
}

func (j *probeJob) wait() string {
	visitor, health := j.visitor, j.health
	for visitor != nil || health != nil {
		select {
		case <-j.ctx.Done():
			return "探测超时或取消"
		case <-j.src.done:
			return "访问端断开"
		case <-j.dst.done:
			return "发布端断开"
		case state := <-visitor:
			if state != "open" {
				return "STCP 鉴权失败、连接中断或访问端不可用"
			}
			visitor = nil
		case state := <-health:
			if state != "ok" {
				return "发布端本机 TCP 连接或服务注册失败"
			}
			health = nil
		}
	}
	return ""
}
