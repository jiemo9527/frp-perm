package client

import (
	"testing"

	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/msg"
)

func TestManagedConfigs(t *testing.T) {
	common := &v1.ClientCommonConfig{User: "home"}
	p, v, err := managedConfigs(common, &msg.ManagedConfig{
		Publish: []msg.ManagedPublish{{Name: "rdp", Type: "stcp", Secret: "s", Port: 3389}},
		Visit:   []msg.ManagedVisit{{Owner: "pc", Name: "rdp.udp", Type: "sudp", Secret: "s", Bind: 23389, Loopback: "127.20.0.2", LocalPort: 23389}},
	})
	if err != nil || len(p) != 1 || len(v) != 1 {
		t.Fatal(err)
	}
	if b := p[0].GetBaseConfig(); b.Name != "rdp" || b.LocalIP != "127.0.0.1" || b.LocalPort != 3389 {
		t.Fatal(b)
	}
	if b := v[0].GetBaseConfig(); b.ServerName != "rdp.udp" || b.ServerUser != "pc" || b.BindAddr != "127.20.0.2" || b.BindPort != 23389 {
		t.Fatal(b)
	}
	for _, bad := range []*msg.ManagedConfig{
		{Publish: []msg.ManagedPublish{{Name: "x", Type: "tcp", Secret: "s", Port: 80}}},
		{Publish: []msg.ManagedPublish{{Name: "x", Type: "stcp", Port: 80}}},
		{Visit: []msg.ManagedVisit{{Owner: "pc", Name: "x", Type: "stcp", Secret: "s", Bind: 70000}}},
		{Visit: []msg.ManagedVisit{{Owner: "pc", Name: "x", Type: "xtcp", Secret: "s", Bind: 80}}},
	} {
		if _, _, err := managedConfigs(common, bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}
