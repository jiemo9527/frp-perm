package client

import (
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/fatedier/frp/client/proxy"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/config/v1/validation"
	"github.com/fatedier/frp/pkg/msg"
)

func isManaged(c *v1.ClientCommonConfig) bool { return c.Metadatas[msg.MetaManaged] == "1" }

// managedConfigs only builds private tunnels on loopback. Each visitor has one dedicated loopback address.
func managedConfigs(common *v1.ClientCommonConfig, m *msg.ManagedConfig) ([]v1.ProxyConfigurer, []v1.VisitorConfigurer, error) {
	proxies := make([]v1.ProxyConfigurer, 0, len(m.Publish))
	seen := make(map[string]bool)
	for _, p := range m.Publish {
		if p.Name == "" || seen[p.Name] {
			return nil, nil, fmt.Errorf("empty or duplicate service name")
		}
		seen[p.Name] = true
		var c v1.ProxyConfigurer
		switch p.Type {
		case "stcp":
			c = &v1.STCPProxyConfig{Secretkey: p.Secret}
		case "sudp":
			c = &v1.SUDPProxyConfig{Secretkey: p.Secret}
		default:
			return nil, nil, fmt.Errorf("unsupported tunnel type %q", p.Type)
		}
		b := c.GetBaseConfig()
		b.Name, b.Type, b.LocalIP, b.LocalPort = p.Name, p.Type, "127.0.0.1", p.Port
		c.Complete()
		if p.Secret == "" || p.Port < 1 || p.Port > 65535 {
			return nil, nil, fmt.Errorf("incomplete tunnel %q", p.Name)
		}
		if err := validation.ValidateProxyConfigurerForClient(c); err != nil {
			return nil, nil, err
		}
		proxies = append(proxies, c)
	}
	visitors := make([]v1.VisitorConfigurer, 0, len(m.Visit))
	clear(seen)
	for _, p := range m.Visit {
		key := p.Owner + "." + p.Name
		if p.Name == "" || seen[key] {
			return nil, nil, fmt.Errorf("empty or duplicate visitor name")
		}
		seen[key] = true
		var c v1.VisitorConfigurer
		switch p.Type {
		case "stcp":
			c = &v1.STCPVisitorConfig{}
		case "sudp":
			c = &v1.SUDPVisitorConfig{}
		default:
			return nil, nil, fmt.Errorf("unsupported tunnel type %q", p.Type)
		}
		b := c.GetBaseConfig()
		b.Name, b.Type = p.Owner+"."+p.Name, p.Type
		b.ServerUser, b.ServerName, b.SecretKey = p.Owner, p.Name, p.Secret
		if !msg.ValidLoopback(p.Loopback) || p.LocalPort != p.Bind {
			return nil, nil, fmt.Errorf("invalid independent service address")
		}
		b.BindAddr, b.BindPort = p.Loopback, p.Bind
		c.Complete()
		if p.Owner == "" || p.Secret == "" || p.Bind < 1 || p.Bind > 65535 {
			return nil, nil, fmt.Errorf("incomplete visitor %q", p.Name)
		}
		if err := validation.ValidateVisitorConfigurer(c); err != nil {
			return nil, nil, err
		}
		visitors = append(visitors, c)

	}
	return proxies, visitors, nil
}

// A re-push keeps unchanged wrappers (and their registration outcomes). The
// dispatcher handles NewProxyResp synchronously, so these phases precede any
// subsequent start result in the log. Never include proxy secrets or errors.
func androidRegistrations(services []*proxy.WorkingStatus) string {
	if len(services) == 0 {
		return "none"
	}
	items := make([]string, 0, len(services))
	for _, s := range services {
		state := "pending"
		// WaitStart retains the last error during a retry until registration succeeds.
		switch {
		case s.Err != "" || s.Phase == proxy.ProxyPhaseStartErr || s.Phase == proxy.ProxyPhaseClosed || s.Phase == proxy.ProxyPhaseCheckFailed:
			state = "failed"
		case s.Phase == proxy.ProxyPhaseRunning:
			state = "running"
		}
		items = append(items, s.Type+":"+s.Name+"="+state)
	}
	return strings.Join(items, " ")
}

// Runs on the dispatcher's read loop, so successive lists apply in order. Unchanged tunnels
// keep running, including their active connections.
func (ctl *Control) handleManagedConfig(m msg.Message) {
	if !isManaged(ctl.sessionCtx.Common) {
		return
	}
	in := m.(*msg.ManagedConfig)
	if in.Probe != nil {
		ctl.handleManagedProbe(in)
		return
	}
	ctl.managed.mu.Lock()
	defer ctl.managed.mu.Unlock()
	s := &managedSnapshot{base: msg.ManagedReport{Revision: in.Revision}}
	ctl.managed.current = s
	s.base.Renewed, s.base.RenewError = ctl.renewManaged(in.RenewCert)
	proxies, visitors, err := managedConfigs(ctl.sessionCtx.Common, in)
	if err != nil {
		mirrorSnapshot(nil, nil, nil)
		ctl.xl.Errorf("managed config rejected: %v", err)
		s.base.Error = "invalid"
		_ = ctl.msgDispatcher.Send(&s.base)
		return
	}
	// Keep the legacy publication log for fixed mode and other clients.
	list := []string{}
	for _, p := range in.Publish {
		list = append(list, fmt.Sprintf("%s=127.0.0.1:%d", p.Name, p.Port))
	}
	if len(list) == 0 {
		list = append(list, "none")
	}
	ctl.xl.Infof("managed publish: %s", strings.Join(list, " "))
	for _, cfg := range visitors {
		v := cfg.GetBaseConfig()
		ctl.xl.Infof("managed visit: %s:%d -> %s.%s", v.BindAddr, v.BindPort, v.ServerUser, v.ServerName)
	}
	ctl.vm.UpdateAll(visitors)
	ctl.pm.UpdateAll(proxies)
	if runtime.GOOS == "android" && os.Getenv("FRP_WADB_PARENT") == "1" && os.Getenv("FRP_WADB_AUTO_SERVICE") != "" {
		fmt.Println("managed registrations:", androidRegistrations(ctl.pm.GetAllProxyStatus()))
	}
	s.proxies, s.visitors = proxies, visitors
	s.hints = mirrorHints(in.Visit)
	ack := ctl.managedReport(s, nil)
	_ = ctl.msgDispatcher.Send(ack)
	if len(proxies) > 0 {
		ctl.requestManagedReport()
	}
}
