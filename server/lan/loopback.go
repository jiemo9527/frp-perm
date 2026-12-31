package lan

import (
	"errors"
	"maps"
	"net/netip"
	"slices"

	"github.com/fatedier/frp/pkg/msg"
)

const defaultPool = "127.20.0.0/16"
const defaultMinPort, defaultMaxPort = 20000, 29999

// Policies created before configurable pools lack all three fields.
func (s *State) allocationDefaults() {
	if s.Pool == "" {
		s.Pool = defaultPool
	}
	if s.MinPort == 0 && s.MaxPort == 0 {
		s.MinPort, s.MaxPort = defaultMinPort, defaultMaxPort
	}
}

func (s State) allocationPool() (netip.Prefix, error) {
	p, err := netip.ParsePrefix(s.Pool)
	if err != nil || p != p.Masked() || p.Bits() < 16 || !netip.MustParsePrefix(defaultPool).Contains(p.Addr()) {
		return netip.Prefix{}, errors.New("地址池须为 127.20.0.0/16 或其子网，请填写规范的 IPv4 CIDR")
	}
	if s.MinPort < 1 || s.MinPort > s.MaxPort || s.MaxPort > 65535 {
		return netip.Prefix{}, errors.New("自动端口范围须在 1–65535 内，起始端口不能大于结束端口")
	}
	return p, nil
}

// Old policies only recorded a high-water mark. Freeze it: moving to a
// different subnet must not burn all intervening addresses.
func (s State) reserved(ip netip.Addr) bool {
	a := ip.As4()
	n := uint32(a[2])<<8 | uint32(a[3])
	return n < 2 || n <= s.LastLoopback || s.RetiredLoopbacks[ip.String()]
}

// mstsc can retain credentials after a device is removed or readdressed.
func (s *State) retire(ip string) {
	if ip == "" {
		return
	}
	if s.RetiredLoopbacks == nil {
		s.RetiredLoopbacks = make(map[string]bool)
	}
	s.RetiredLoopbacks[ip] = true
}

func (s *State) assignLoopbacks() (bool, error) {
	pool, err := s.allocationPool()
	if err != nil {
		return false, err
	}
	used := map[string]bool{}
	for _, d := range s.Devices {
		if ip := d.Loopback; ip != "" {
			if !msg.ValidLoopback(ip) || used[ip] || s.RetiredLoopbacks[ip] {
				return false, errors.New("独立 IP 无效、已占用或已退役")
			}
			used[ip] = true
		}
	}
	changed := false
	ip := pool.Addr()
	for _, id := range slices.Sorted(maps.Keys(s.Devices)) {
		d := s.Devices[id]
		if d.Loopback != "" || (d.LAN && len(d.Services) == 0) {
			continue
		}
		for pool.Contains(ip) && (!msg.ValidLoopback(ip.String()) || s.reserved(ip) || used[ip.String()]) {
			ip = ip.Next()
		}
		if !pool.Contains(ip) {
			return false, errors.New("地址池已无可用独立 IP，请更换或扩大地址池")
		}
		d.Loopback = ip.String()
		s.Devices[id] = d
		ip = ip.Next()
		changed = true
	}
	return changed, nil
}
