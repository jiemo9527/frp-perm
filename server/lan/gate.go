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
	return s.appendChannels(nil, name)
}

func (s Service) appendChannels(dst []channelSpec, name string) []channelSpec {
	if s.Paused {
		return dst
	}
	kind := s.tunnel()
	if kind == "stcp+sudp" {
		return append(dst, channelSpec{name, "stcp", s.Key}, channelSpec{name + udpSuffix, "sudp", s.UDPKey})
	}
	return append(dst, channelSpec{name, kind, s.Key})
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
	return s.allowedAt(from, target, -1)
}

// A nonnegative hint identifies a candidate in this snapshot, never an
// authorization decision. Always verify the exact source and target.
func (s State) allowedAt(from, target string, hint int) bool {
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
	if src.LAN {
		return true
	}
	rule := Rule{from, target}
	if hint >= 0 && hint < len(s.Rules) && s.Rules[hint] == rule {
		return true
	}
	return slices.Contains(s.Rules, rule)
}
