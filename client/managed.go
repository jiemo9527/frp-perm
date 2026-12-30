package client

import (
	"fmt"
	"strings"

	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/config/v1/validation"
	"github.com/fatedier/frp/pkg/msg"
)

func isManaged(c *v1.ClientCommonConfig) bool { return c.Metadatas[msg.MetaManaged] == "1" }

// managedConfigs only builds private tunnels on loopback. The server picks ports, never addresses.
func managedConfigs(common *v1.ClientCommonConfig, m *msg.ManagedConfig) ([]v1.ProxyConfigurer, []v1.VisitorConfigurer, error) {
	proxies := make([]v1.ProxyConfigurer, 0, len(m.Publish))
	for _, p := range m.Publish {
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
	for _, p := range m.Visit {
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
		b.BindAddr, b.BindPort = "127.0.0.1", p.Bind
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

// Runs on the dispatcher's read loop, so successive lists apply in order. Unchanged tunnels
// keep running, including their active connections.
func (ctl *Control) handleManagedConfig(m msg.Message) {
	if !isManaged(ctl.sessionCtx.Common) {
		return
	}
	in := m.(*msg.ManagedConfig)
	proxies, visitors, err := managedConfigs(ctl.sessionCtx.Common, in)
	if err != nil {
		ctl.xl.Errorf("managed config rejected: %v", err)
		return
	}
	// The Android app reads these two lines.
	list := []string{}
	for _, p := range in.Publish {
		list = append(list, fmt.Sprintf("%s=127.0.0.1:%d", p.Name, p.Port))
	}
	if len(list) == 0 {
		list = append(list, "none")
	}
	ctl.xl.Infof("managed publish: %s", strings.Join(list, " "))
	for _, v := range in.Visit {
		ctl.xl.Infof("managed visit: 127.0.0.1:%d -> %s.%s", v.Bind, v.Owner, v.Name)
	}
	_ = ctl.UpdateAllConfigurer(proxies, visitors)
}
