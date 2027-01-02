package lan

import (
	"github.com/fatedier/frp/pkg/msg"
	"reflect"
	"slices"
	"strings"
	"time"
)

type peer struct {
	probe          *probeJob
	lastProbe      time.Time
	id, run        string
	wake           chan struct{}
	done           chan struct{}
	reports        bool
	aliases        bool
	want           *msg.ManagedConfig
	sent, reported time.Time
	attempts       int
}

// StartReserved binds the dispatcher only when the authenticated lease is still current.
func (g *Gate) StartReserved(run, id string, reports bool, push func(*msg.ManagedConfig) error) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.owners[id] != run || run == "" || push == nil || g.peers[run] != nil {
		return false
	}
	if g.peers == nil {
		g.peers = make(map[string]*peer)
	}
	p := &peer{id: id, run: run, reports: reports, wake: make(chan struct{}, 1), done: make(chan struct{})}
	g.peers[run] = p
	h := g.historyLocked(id)
	p.aliases = h.LoopbackSupport
	h.Since = time.Now().Unix()
	h.LastSeen = h.Since
	h.Heartbeat = h.Since
	h.Sync = "pending"
	h.Ack = ""
	h.Error = ""
	h.Revision = ""
	h.Visits = nil
	h.services = nil
	if !reports {
		h.Sync = "unsupported"
	}
	p.wake <- struct{}{}
	g.recordEvent("online", h.IP, id, "设备上线")
	go g.feed(p, push)
	return true
}
func (g *Gate) Offline(run, reason string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for id, owner := range g.owners {
		if owner == run {
			g.dropLocked(id, reason)
			return
		}
	}
}
func (g *Gate) dropLocked(id, reason string) {
	run, ok := g.owners[id]
	if !ok {
		return
	}
	delete(g.owners, id)
	if p := g.peers[run]; p != nil {
		g.recordEvent("offline", g.historyLocked(id).IP, id, reason)
		close(p.done)
		delete(g.peers, run)
	}
	h := g.historyLocked(id)
	h.Disconnected = time.Now().Unix()
	h.refusedAt = 0
	h.Reason = reason
	h.Sync = "offline"
	h.services = nil
	h.Visits = nil
}
func (g *Gate) feed(p *peer, push func(*msg.ManagedConfig) error) {
	timer := time.NewTicker(10 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-p.done:
			return
		case <-p.wake:
		case <-timer.C:
		}
		g.mu.Lock()
		if g.peers[p.run] != p {
			g.mu.Unlock()
			return
		}
		cfg := g.nextLocked(p, time.Now())
		command := g.probeCommandLocked(p)
		g.mu.Unlock()
		if command != nil && (cfg == nil || command.Probe != nil) {
			// Keep commands serialized with configuration pushes. A normal publisher
			// retry already triggers the same health refresh.
			if err := push(command); err != nil {
				continue
			}
		}
		if cfg == nil {
			continue
		}
		err := push(cfg)
		if err != nil {
			g.mu.Lock()
			if g.peers[p.run] == p {
				h := g.historyLocked(p.id)
				h.Sync = "failed"
				h.Error = "下发失败，等待重试"
				p.sent = time.Time{}
			}
			g.mu.Unlock()
		}
	}
}

// A revision belongs to one immutable snapshot of one authenticated session.
func (g *Gate) nextLocked(p *peer, now time.Time) *msg.ManagedConfig {
	h := g.historyLocked(p.id)
	next := g.st.delivery(p.id)
	// Legacy clients would silently listen on 127.0.0.1. They may still publish.
	if !p.aliases {
		next.Visit = nil
	}
	if p.reports {
		g.offerRenewalLocked(p.id, next)
	}
	if p.want != nil {
		next.Revision = p.want.Revision
	}
	if !reflect.DeepEqual(next, p.want) {
		next.Revision = randomSecret()[:24]
		p.want = next
		p.attempts = 0
		p.reported = time.Time{}
		h.Revision = next.Revision
		h.Error = ""
		h.services = nil
		h.Visits = nil
		if p.reports {
			h.Sync = "pending"
		} else {
			h.Sync = "unsupported"
		}
	} else if !p.sent.IsZero() {
		if !p.reports {
			return nil
		}
		if !p.reported.IsZero() && now.Sub(p.reported) > 35*time.Second {
			h.Sync = "failed"
			h.Error = "状态回报超时"
			h.services = nil
			h.Visits = nil
		}
		if h.Sync == "synced" || now.Sub(p.sent) < 10*time.Second {
			return nil
		}
		if p.attempts >= 3 && h.Sync == "pending" {
			h.Sync = "failed"
			h.Error = "等待客户端确认超时"
		}
		if p.attempts >= 4 && now.Sub(p.sent) < 30*time.Second {
			return nil
		}
		// Resending replaces the client's snapshot, which fails a running probe.
		if p.probe != nil {
			return nil
		}
	}
	p.attempts++
	p.sent = now
	return p.want
}
func (g *Gate) notify() {
	for _, p := range g.peers {
		select {
		case p.wake <- struct{}{}:
		default:
		}
	}
}

func (s State) delivery(id string) *msg.ManagedConfig {
	out := &msg.ManagedConfig{}
	d, ok := s.Devices[id]
	if !ok || d.Disabled {
		return out
	}
	var keys [16]string
	var buf [2]channelSpec
	names := serviceNames(keys[:0], d.Services)
	for _, name := range names {
		svc := d.Services[name]
		for _, ch := range svc.appendChannels(buf[:0], name) {
			if out.Publish == nil {
				out.Publish = make([]msg.ManagedPublish, 0, 2*len(names))
			}
			out.Publish = append(out.Publish, msg.ManagedPublish{Name: ch.name, Type: ch.kind, Secret: ch.secret, Port: svc.Port})
		}
	}
	visit := func(hint int, owner, name, target string, capacity int) {
		if !s.allowedAt(id, target, hint) {
			return
		}
		dst := s.Devices[owner]
		svc := dst.Services[name]
		if out.Visit == nil {
			out.Visit = make([]msg.ManagedVisit, 0, capacity)
		}
		for _, ch := range svc.appendChannels(buf[:0], name) {
			out.Visit = append(out.Visit, msg.ManagedVisit{Owner: owner, Label: dst.Label, Name: ch.name, Type: ch.kind, RDP: svc.protocol() == "rdp" || svc.Port == 3389, Secret: ch.secret, Bind: svc.Bind, Loopback: dst.Loopback, LocalPort: svc.Bind})
		}
	}
	if d.LAN {
		var local [128]string
		owners := local[:0]
		count := 0
		for owner, dst := range s.Devices {
			if owner == id || dst.Disabled || len(dst.Services) == 0 {
				continue
			}
			owners = append(owners, owner)
			for _, svc := range dst.Services {
				if !svc.Paused {
					count++
					if svc.tunnel() == "stcp+sudp" {
						count++
					}
				}
			}
		}
		slices.Sort(owners)
		for _, owner := range owners {
			names = serviceNames(names[:0], s.Devices[owner].Services)
			for _, name := range names {
				visit(-1, owner, name, owner+"."+name, count)
			}
		}
		return out
	}
	// Index just this source for the current snapshot. Keep the original rule
	// so allowedAt verifies membership without another full scan per target.
	type grant struct {
		owner, name string
		index       int
	}
	var local [8]grant
	grants := local[:0]
	for i, r := range s.Rules {
		if r.From != id {
			continue
		}
		owner, name, ok := strings.Cut(r.Target, ".")
		if ok {
			grants = append(grants, grant{owner, name, i})
		}
	}
	slices.SortFunc(grants, func(a, b grant) int {
		if a.owner != b.owner {
			return strings.Compare(a.owner, b.owner)
		}
		return strings.Compare(a.name, b.name)
	})
	for i, g := range grants {
		if i > 0 && s.Rules[grants[i-1].index].Target == s.Rules[g.index].Target {
			continue
		}
		visit(g.index, g.owner, g.name, s.Rules[g.index].Target, len(grants)*2)
	}
	return out
}
func serviceNames(names []string, services map[string]Service) []string {
	for name, svc := range services {
		if !svc.Paused {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}
