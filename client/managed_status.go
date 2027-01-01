package client

import (
	"context"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/fatedier/frp/client/proxy"
	"github.com/fatedier/frp/internal/adbport"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/msg"
)

// A fresh pointer per push also distinguishes retries and A -> B -> A changes.
type managedSnapshot struct {
	hints    map[string]mirrorHint
	base     msg.ManagedReport
	proxies  []v1.ProxyConfigurer
	visitors []v1.VisitorConfigurer
}

type managedState struct {
	probing bool
	mu      sync.Mutex
	current *managedSnapshot
	wake    chan struct{}
}

// Caller holds managed.mu. Never infer publication from a successful local dial.
func (ctl *Control) managedReport(s *managedSnapshot, health map[string]string) *msg.ManagedReport {
	out := s.base
	defer func() { mirrorSnapshot(s.visitors, out.Visits, s.hints) }()
	if out.Error != "" {
		return &out
	}
	out.Visits = make(map[string]string, len(s.visitors))
	out.Services = make(map[string]string, len(s.proxies))
	for _, cfg := range s.visitors {
		name := cfg.GetBaseConfig().Name
		if ctl.vm.IsRunning(name) {
			out.Visits[name] = "listening"
		} else {
			out.Visits[name] = "bind_failed"
			out.Error = "apply_failed"
		}
	}
	for _, cfg := range s.proxies {
		b := cfg.GetBaseConfig()
		status, ok := ctl.pm.GetProxyStatus(b.Name)
		state := "pending"
		switch {
		case !ok || status.Phase == proxy.ProxyPhaseStartErr || status.Phase == proxy.ProxyPhaseClosed || status.Phase == proxy.ProxyPhaseCheckFailed:
			state = "publish_failed"
			out.Error = "apply_failed"
		case status.Phase == proxy.ProxyPhaseRunning:
			if b.Type == "sudp" {
				state = "registered"
			} else if result := health[b.Name]; result != "" {
				state = result
			}
		}
		if state == "pending" && out.Error == "" {
			out.Error = "pending"
		}
		out.Services[b.Name] = state
	}
	return &out
}

func (ctl *Control) requestManagedReport() {
	select {
	case ctl.managed.wake <- struct{}{}:
	default:
	}
}

func (ctl *Control) managedReporter() {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctl.doneCh:
			return
		case <-ticker.C:
		case <-ctl.managed.wake:
			// Coalesce bursts of NewProxyResp before probing the entire list.
			select {
			case <-ctl.doneCh:
				return
			case <-time.After(100 * time.Millisecond):
			}
			select {
			case <-ctl.managed.wake:
			default:
			}
		}
		ctl.refreshManaged()
	}
}

func (ctl *Control) refreshManaged() {
	ctl.managed.mu.Lock()
	s := ctl.managed.current
	ctl.managed.mu.Unlock()
	if s == nil {
		return
	}
	health := probeManaged(ctl.ctx, s)
	ctl.managed.mu.Lock()
	defer ctl.managed.mu.Unlock()
	if ctl.managed.current == s {
		_ = ctl.msgDispatcher.Send(ctl.managedReport(s, health))
	}
}

// Probe loopback outside the dispatcher and manager locks. Share a bounded
// budget across the batch and never substitute a UDP dial for a health check.
func probeManaged(parent context.Context, s *managedSnapshot) map[string]string {
	ports := make(map[adbport.Endpoint]string)
	actual := make(map[string]adbport.Endpoint)
	for _, cfg := range s.proxies {
		b := cfg.GetBaseConfig()
		if b.Type == "stcp" {
			p := adbport.Local.Resolve(b.Name, b.Type, b.LocalIP, b.LocalPort)
			actual[b.Name] = p
			ports[p] = ""
		}
	}
	if len(ports) == 0 {
		return nil
	}
	jobs := make(chan adbport.Endpoint, len(ports))
	for p := range ports {
		if p.Port == 0 {
			ports[p] = "unreachable"
			continue
		}
		jobs <- p
	}
	close(jobs)
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	var mu sync.Mutex
	for range min(16, len(ports)) {
		wg.Go(func() {
			d := net.Dialer{Timeout: 750 * time.Millisecond}
			for p := range jobs {
				if ctx.Err() != nil {
					return
				}
				conn, err := d.DialContext(ctx, "tcp4", "127.0.0.1:"+strconv.Itoa(p.Port))
				state := "unreachable"
				if err == nil {
					if !p.Auto() || (adbport.Local.Current(p) && adbport.Probe(ctx, conn)) {
						state = "ok"
					}
					conn.Close()
				} else if ctx.Err() != nil {
					return
				}
				mu.Lock()
				ports[p] = state
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	result := make(map[string]string, len(actual))
	for name, p := range actual {
		result[name] = ports[p]
		if !adbport.Local.Current(p) {
			result[name] = "unreachable"
		}
	}
	return result
}
