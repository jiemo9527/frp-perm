package lan

import (
	"fmt"
	"reflect"
	"testing"
)

func TestDeliveryRuleHints(t *testing.T) {
	s := State{Devices: map[string]Device{"source": {}, "other": {}, "dest": {Services: map[string]Service{"a": {}, "ab": {}}}}, Rules: []Rule{{"other", "dest.a"}, {"source", "dest.ab"}}}
	for _, hint := range []int{-2, -1, 0, 1, 2, 500} {
		if s.allowedAt("source", "dest.a", hint) || !s.allowedAt("source", "dest.ab", hint) {
			t.Fatalf("incorrect membership with hint %d", hint)
		}
	}
	s.Rules[1].From = "other"
	if s.allowedAt("source", "dest.ab", 1) {
		t.Fatal("stale rule hint accepted")
	}
}

func TestDeliveryAllProtocolsAndRuleChanges(t *testing.T) {
	s := State{Devices: map[string]Device{"viewer": {}, "viewer2": {}}}
	for i := 0; i < 135; i++ {
		id := fmt.Sprintf("node%d", i)
		d := Device{Label: id, Disabled: i%11 == 0, Services: map[string]Service{}}
		for j, p := range []string{"", "tcp", "udp", "tcp+udp", "http", "https", "rdp", "rdp-udp", "ssh", "adb", "ws", "wss", "vnc", "smb", "mqtt", "dns", "quic"} {
			name := fmt.Sprintf("服务%d", j)
			d.Services[name] = Service{Protocol: p, Paused: j == 0 && i%3 == 1, Port: 3388 + j, Bind: 12000 + i*20 + j, Key: "primary", UDPKey: "secondary"}
			s.Rules = append(s.Rules, Rule{"viewer", id + "." + name})
		}
		s.Devices[id] = d
	}
	s.Rules = append(s.Rules, s.Rules[25], Rule{"viewer", "node1.服务3.udp"}, Rule{"viewer", "missing"}, Rule{"viewer", "gone.service"})
	regular := s.delivery("viewer")
	if len(regular.Visit) == 0 || s.delivery("viewer2").Visit != nil {
		t.Fatal("unexpected initial access")
	}
	s.Rules = nil
	if s.delivery("viewer").Visit != nil {
		t.Fatal("access after revocation")
	}
	s.Devices["viewer"] = Device{LAN: true}
	if !reflect.DeepEqual(regular, s.delivery("viewer")) {
		t.Fatal("manager differs from fully authorized viewer")
	}
}
