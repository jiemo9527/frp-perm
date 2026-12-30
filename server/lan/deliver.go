package lan

import (
	"maps"
	"reflect"
	"slices"

	"github.com/fatedier/frp/pkg/msg"
)

// peer is one logged-in client.
type peer struct {
	id   string
	wake chan struct{}
}

// Online tracks a control connection. An empty id removes it.
func (g *Gate) Online(run, id string, push func(*msg.ManagedConfig) error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.peers == nil {
		g.peers = make(map[string]*peer)
	}
	if old := g.peers[run]; old != nil {
		close(old.wake)
		delete(g.peers, run)
	}
	if id == "" {
		return
	}
	p := &peer{id: id, wake: make(chan struct{}, 1)}
	g.peers[run] = p
	p.wake <- struct{}{}
	go g.feed(p, push)
}

// feed always sends the latest state, so a slow client neither blocks edits nor sees stale lists.
func (g *Gate) feed(p *peer, push func(*msg.ManagedConfig) error) {
	var last *msg.ManagedConfig
	for range p.wake {
		g.mu.Lock()
		cfg := g.st.delivery(p.id)
		g.mu.Unlock()
		if last != nil && reflect.DeepEqual(last, cfg) {
			continue
		}
		if push(cfg) != nil {
			return
		}
		last = cfg
	}
}

// notify must be called with the lock held.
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
	if !d.LAN {
		for _, name := range slices.Sorted(maps.Keys(d.Services)) {
			svc := d.Services[name]
			for _, ch := range svc.channels(name) {
				out.Publish = append(out.Publish, msg.ManagedPublish{Name: ch.name, Type: ch.kind, Secret: ch.secret, Port: svc.Port})
			}
		}
	}
	for _, owner := range slices.Sorted(maps.Keys(s.Devices)) {
		for _, name := range slices.Sorted(maps.Keys(s.Devices[owner].Services)) {
			if !s.Allowed(id, owner+"."+name) {
				continue
			}
			svc := s.Devices[owner].Services[name]
			for _, ch := range svc.channels(name) {
				out.Visit = append(out.Visit, msg.ManagedVisit{Owner: owner, Name: ch.name, Type: ch.kind, Secret: ch.secret, Bind: svc.Bind})
			}
		}
	}
	return out
}
