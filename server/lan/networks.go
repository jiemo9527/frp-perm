package lan

import (
	"errors"
	"net/netip"
	"strings"
)

// The command-line LAN constrains listener startup. The persisted list is the
// entire source allowlist, not additions to a hidden default network.
func parseNetworks(values []string) ([]netip.Prefix, error) {
	if len(values) == 0 || len(values) > 32 {
		return nil, errors.New("请保留 1 至 32 个管理网段")
	}
	out := make([]netip.Prefix, 0, len(values))
	for _, s := range values {
		p, err := netip.ParsePrefix(strings.TrimSpace(s))
		if err != nil || !p.Addr().Is4() || !p.Addr().IsPrivate() || p.Bits() < 16 || p != p.Masked() {
			return nil, errors.New("请使用私有 IPv4 网络地址，前缀 /16 至 /32，例如 10.85.40.0/24")
		}
		for _, v := range out {
			if v.Overlaps(p) {
				return nil, errors.New("网段重复或重叠：" + p.String() + " 和 " + v.String())
			}
		}
		out = append(out, p)
	}
	return out, nil
}
func allowedSource(remote string, nets []netip.Prefix) bool {
	a, err := netip.ParseAddrPort(remote)
	if err != nil {
		return false
	}
	ip := a.Addr().Unmap()
	if ip.IsLoopback() {
		return true
	}
	if !ip.Is4() || !ip.IsPrivate() {
		return false
	}
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}
func (g *Gate) CanBind(addr string) bool { return allowedSource(addr, []netip.Prefix{g.LAN}) }
func (g *Gate) localLocked(addr string) bool {
	if g.networks == nil {
		return g.CanBind(addr)
	}
	return allowedSource(addr, g.networks)
}
func (g *Gate) Local(remote string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.localLocked(remote)
}
func (g *Gate) networksLocked() []string {
	if len(g.st.Networks) == 0 {
		return []string{g.LAN.String()}
	}
	return g.st.Networks
}
func (g *Gate) restrictManagersLocked() {
	for id := range g.owners {
		if g.st.Devices[id].LAN && !g.localLocked(netipAddr(g.historyLocked(id).IP)) {
			g.dropLocked(id, "来源不在管理网段")
		}
	}
	for c, id := range g.sessions {
		if g.st.Devices[id].LAN && !g.localLocked(c.RemoteAddr().String()) {
			delete(g.sessions, c)
			go c.Close()
		}
	}
}
func netipAddr(ip string) string {
	a, e := netip.ParseAddr(ip)
	if e != nil {
		return ""
	}
	return netip.AddrPortFrom(a, 0).String()
}
