package lan

import (
	"slices"
	"strings"
)

type State struct {
	Pool             string
	MinPort, MaxPort int
	RetiredLoopbacks map[string]bool `json:",omitempty"`
	LastLoopback     uint32          `json:",omitempty"`
	Networks         []string        `json:",omitempty"`
	Endpoint         string          `json:",omitempty"`
	EndpointPort     int             `json:",omitempty"`
	CA, CAKey        string
	Devices          map[string]Device
	Rules            []Rule
}
type Device struct {
	Group                string
	Favorite             bool
	Loopback             string         `json:",omitempty"`
	PendingCert          string         `json:",omitempty"`
	Custom               *ClientOptions `json:",omitempty"`
	Disabled, LAN        bool
	Services             map[string]Service
	Cert, Private, Token string
	Label                string
}
type Service struct {
	Paused     bool
	Port, Bind int
	Key        string
	UDPKey     string `json:",omitempty"`
	Protocol   string
}

// Existing records predate Protocol and represent private TCP streams.
func (s Service) protocol() string {
	if s.Protocol == "" {
		return "tcp"
	}
	return s.Protocol
}
func (s Service) tunnel() string {
	switch s.protocol() {
	case "tcp+udp":
		return "stcp+sudp"
	case "udp", "rdp-udp", "dns", "quic":
		return "sudp"
	case "tcp", "http", "https", "rdp", "ssh", "adb", "ws", "wss", "vnc", "smb", "mqtt":
		return "stcp"
	default:
		return ""
	}
}

const udpSuffix = ".udp" // Dots are invalid in public service IDs.

type channelSpec struct{ name, kind, secret string }

func (s Service) channels(name string) []channelSpec {
	if s.Paused {
		return nil
	}
	if s.tunnel() == "stcp+sudp" {
		return []channelSpec{{name, "stcp", s.Key}, {name + udpSuffix, "sudp", s.UDPKey}}
	}
	return []channelSpec{{name, s.tunnel(), s.Key}}
}
func (s Service) overlaps(other Service) bool {
	return s.Bind == other.Bind && (s.tunnel() == other.tunnel() || s.tunnel() == "stcp+sudp" || other.tunnel() == "stcp+sudp")
}

// Only a configured pair may translate its private UDP name to the shared ACL target.
func (s State) resolve(target string) (string, channelSpec, bool) {
	owner, wire, ok := strings.Cut(target, ".")
	if !ok {
		return "", channelSpec{}, false
	}
	name := strings.TrimSuffix(wire, udpSuffix)
	svc, ok := s.Devices[owner].Services[name]
	if !ok {
		return "", channelSpec{}, false
	}
	for _, ch := range svc.channels(name) {
		if ch.name == wire && ch.kind != "" {
			return owner + "." + name, ch, true
		}
	}
	return "", channelSpec{}, false
}

type Rule struct{ From, Target string }

// Allowed is the whole policy: managers reach every service, other devices need a rule.
// A manager may publish services too; its role only widens what it can reach. Disabled devices neither reach nor offer anything.
func (s State) Allowed(from, target string) bool {
	owner, name, ok := strings.Cut(target, ".")
	if !ok || owner == from {
		return false
	}
	src, registered := s.Devices[from]
	dst := s.Devices[owner]
	svc, published := dst.Services[name]
	if !registered || !published || svc.Paused || src.Disabled || dst.Disabled {
		return false
	}
	return src.LAN || slices.Contains(s.Rules, Rule{from, target})
}
