package client

import (
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/msg"
	"testing"
)

func TestLoopbackVisitors(t *testing.T) {
	m := &msg.ManagedConfig{Visit: []msg.ManagedVisit{{Owner: "pc", Name: "rdp", Bind: 21789, Type: "stcp", Secret: "key", Loopback: "127.20.0.2", LocalPort: 21789}}}
	_, v, err := managedConfigs(&v1.ClientCommonConfig{User: "home"}, m)
	if err != nil || len(v) != 1 || v[0].GetBaseConfig().BindPort != 21789 || v[0].GetBaseConfig().BindAddr != "127.20.0.2" || v[0].GetBaseConfig().ServerName != "rdp" {
		t.Fatal("alias config", err)
	}
	for _, ip := range []string{"", "0.0.0.0", "127.0.0.1", "10.0.0.1", "localhost", "::", "127.20.0.2:22"} {
		m.Visit[0].Loopback = ip
		if _, _, err = managedConfigs(&v1.ClientCommonConfig{}, m); err == nil {
			t.Fatal("accepted unsafe address")
		}
	}
}
