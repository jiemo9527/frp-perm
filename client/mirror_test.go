package client

import (
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/msg"
	"testing"
)

func TestMirror(t *testing.T) {
	c := &msg.ManagedConfig{Visit: []msg.ManagedVisit{{Owner: "phone", Name: "调试", Type: "stcp", Loopback: "127.20.2.1", Bind: 24567, LocalPort: 24567, Secret: "private"}}}
	_, v, err := managedConfigs(&v1.ClientCommonConfig{}, c)
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]string{"phone.调试": "listening"}
	if got := mirrorList(v, states, nil); got != "phone.调试@127.20.2.1:24567" {
		t.Fatal("missing listener", got)
	}
	c.Visit[0].Label = "客厅 手机"
	if got := mirrorList(v, states, mirrorHints(c.Visit)); got != "phone.调试@127.20.2.1:24567#5a6i5Y6FIOaJi-acug" {
		t.Fatal("bad metadata")
	}
	c.Visit[0].RDP = true
	if mirrorList(v, states, mirrorHints(c.Visit)) != "" {
		t.Fatal("RDP in mirror picker")
	}
	if mirrorList(v, nil, nil) != "" {
		t.Fatal("failed bind")
	}
	v[0].GetBaseConfig().Type = "sudp"
	if mirrorList(v, states, nil) != "" {
		t.Fatal("udp")
	}
	c.Visit[0].LocalPort++
	if _, _, err = managedConfigs(&v1.ClientCommonConfig{}, c); err == nil {
		t.Fatal("Bind mismatch")
	}
}
