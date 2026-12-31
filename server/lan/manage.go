package lan

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	portRand "math/rand/v2"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/fatedier/frp/pkg/msg"
)

var validName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,30}$`)

// Service names may also use Chinese characters. Dots, spaces and "=" stay out:
// they separate owner, name and channel in targets, and entries in client logs.
var validService = regexp.MustCompile(`^[a-z\p{Han}][a-z0-9_\p{Han}-]{0,30}$`)

func randomSecret() string { b := make([]byte, 32); rand.Read(b); return hex.EncodeToString(b) }

type Gate struct {
	networks     []netip.Prefix
	ca           tls.Certificate
	mu           sync.Mutex
	st           State
	dir          string
	LAN          netip.Prefix
	streams      map[*stream]Rule
	sessions     map[net.Conn]string
	peers        map[string]*peer
	traffic      map[string]*trafficCounter
	trafficSaved time.Time
	renewErrors  map[string]string
	history      map[string]*deviceInfo
	empty        map[Rule]*event // Guarded by historyMu.
	owners       map[string]string
}
type Edit struct {
	Pool, Loopback, Group                          string
	MinPort, MaxPort                               int
	Favorite                                       bool
	Networks                                       []string
	source                                         string
	Text, Revision                                 string
	runtime                                        runtimeInfo
	Previous                                       string
	Endpoint                                       string
	Op, ID, Label, Service, From, Target, Protocol string
	Port, Bind                                     int
	LAN                                            bool
}

var dnsPart = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

func validEndpoint(s string) bool {
	if ip, err := netip.ParseAddr(s); err == nil {
		return ip.Zone() == "" && !ip.IsUnspecified() && !ip.IsMulticast()
	}
	if len(s) > 253 || strings.Trim(s, "0123456789.") == "" {
		return false
	}
	for _, p := range strings.Split(s, ".") {
		if !dnsPart.MatchString(p) {
			return false
		}
	}
	return true
}

// Select while holding the policy lock. The visitor host itself may have unrelated listeners.
func (s State) visitorPort(target int) (int, error) {
	low, span := s.MinPort, s.MaxPort-s.MinPort+1
	taken := map[int]bool{target: true}
	for _, d := range s.Devices {
		for _, v := range d.Services {
			taken[v.Bind] = true
			taken[v.Port] = true
		}
	}
	start := portRand.IntN(span)
	for i := range span {
		p := low + (start+i)%span
		if !taken[p] {
			return p, nil
		}
	}
	return 0, errors.New("自动分配范围内无可用端口，请手动填写访问端口")
}
func (g *Gate) Apply(e Edit) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	// Work on a private copy. Never publish a change before its file replacement succeeds.
	raw, err := json.Marshal(g.st)
	if err != nil {
		return err
	}
	var next State
	if err = json.Unmarshal(raw, &next); err != nil {
		return err
	}
	next.allocationDefaults()
	reconnect := false
	replaced := "" // Service whose active connections still lead to the old target.
	r := Rule{e.From, e.Target}
	idx := slices.Index(next.Rules, r)
	switch e.Op {
	case "pool":
		next.Pool = strings.TrimSpace(e.Pool)
		next.MinPort, next.MaxPort = e.MinPort, e.MaxPort
		if e.MinPort == 0 && e.MaxPort == 0 {
			next.MinPort, next.MaxPort = defaultMinPort, defaultMaxPort
		}
	case "networks":
		nets, err := parseNetworks(e.Networks)
		if err != nil {
			return err
		}
		if !g.localLocked(e.source) || !allowedSource(e.source, nets) {
			return errors.New("请保留当前访问 IP 所在的管理网段，避免将自己锁在面板外")
		}
		if e.Revision != "" && e.Revision != strings.Join(g.networksLocked(), ",") {
			return errors.New("管理网段已被修改，请刷新后再试")
		}
		next.Networks = make([]string, len(nets))
		for i, n := range nets {
			next.Networks[i] = n.String()
		}
	case "settings":
		if (e.Endpoint != "" || e.Port != 0) && (!validEndpoint(e.Endpoint) || e.Port < 1 || e.Port > 65535) {
			return errors.New("请填写域名或 IP（不含协议和端口），端口范围 1–65535")
		}
		next.Endpoint = e.Endpoint
		next.EndpointPort = e.Port
	case "add":
		if e.ID == "" {
			for {
				e.ID = "dev-" + randomSecret()[:12]
				if _, exists := next.Devices[e.ID]; !exists {
					break
				}
			}
		}
		e.Label = strings.TrimSpace(e.Label)
		if !validName.MatchString(e.ID) || len(e.Label) > 96 {
			return errors.New("标识用小写字母开头，最多 31 位")
		}
		if _, ok := next.Devices[e.ID]; ok {
			return errors.New("设备已存在")
		}
		c, k, err := issue(&g.ca, e.ID, false)
		if err != nil {
			return err
		}
		next.Devices[e.ID] = Device{Cert: c, Private: k, Token: randomSecret(), Label: e.Label, LAN: e.LAN, Services: map[string]Service{}}
	case "grant":
		if idx >= 0 {
			return errors.New("该规则已存在")
		}
		if next.Devices[r.From].LAN {
			return errors.New("管理端自动可以访问全部服务，不需要规则")
		}
		next.Rules = append(next.Rules, r)
		if !next.Allowed(r.From, r.Target) {
			return errors.New("请选择不同且已启用的设备与有效服务")
		}
	case "revoke":
		if idx < 0 {
			return errors.New("规则不存在，请刷新")
		}
		next.Rules = slices.Delete(next.Rules, idx, idx+1)
	case "organize", "address", "pause", "resume", "kick", "resetidentity", "config", "resetconfig", "device", "update", "promote", "demote", "service", "drop", "disable", "enable", "remove", "rename":
		d, ok := next.Devices[e.ID]
		if !ok {
			return errors.New("找不到设备")
		}
		switch e.Op {
		case "organize":
			d.Group = strings.TrimSpace(e.Group)
			if len(d.Group) > 96 || strings.IndexFunc(d.Group, unicode.IsControl) >= 0 {
				return errors.New("分组名过长或含控制字符")
			}
			d.Favorite = e.Favorite
		case "address":
			if d.Loopback == "" {
				return errors.New("还没有独立 IP，添加服务后会自动分配")
			}
			ip := strings.TrimSpace(e.Loopback)
			if ip == d.Loopback {
				break
			}
			if ip != "" {
				pool, err := next.allocationPool()
				if err != nil {
					return err
				}
				addr, err := netip.ParseAddr(ip)
				if err != nil || !pool.Contains(addr) || !msg.ValidLoopback(ip) {
					return errors.New("请选择地址池内有效的独立 IP，末段不能为 0 或 255")
				}
				if next.reserved(addr) {
					return errors.New("该独立 IP 已分配、保留或退役")
				}
			}
			next.retire(d.Loopback)
			d.Loopback = ip
		case "config", "resetconfig":
			if d.Disabled || e.Revision != next.document(e.ID, e.runtime).Revision {
				return errors.New("配置已变更或设备停用，请重新打开编辑器")
			}
			d.Custom = nil
			if e.Op == "config" {
				cfg, err := parseClient(e.Text)
				if err != nil {
					return err
				}
				d.Custom = &cfg
			}
		case "device":
			d.Label = strings.TrimSpace(e.Label)
			if len(d.Label) > 96 {
				return errors.New("备注过长")
			}
		case "promote":
			if d.LAN || d.Disabled {
				return errors.New("请选择启用的被控设备")
			}
			// Managers are only admitted from the management networks. Promoting a
			// device that connects from elsewhere would lock it out until demoted.
			if ip := g.historyLocked(e.ID).IP; ip != "" && !g.localLocked(netipAddr(ip)) {
				return errors.New("这台设备从 " + ip + " 接入，不在管理网段内。管理端只能从管理网段接入，设为管理端后它会断开，改回被控端才能再连上。")
			}
			d.LAN = true
			// Its outbound rules are redundant now. Rules towards its services stay.
			next.Rules = slices.DeleteFunc(next.Rules, func(r Rule) bool { return r.From == e.ID })
		case "demote":
			if !d.LAN {
				return errors.New("这台设备不是管理端")
			}
			// Access to other devices ends here; the stream check below closes what is open.
			d.LAN = false
		case "service", "update":
			if !validService.MatchString(e.Service) {
				return errors.New("服务名以小写字母或汉字开头，可含汉字、小写字母、数字、下划线和短横线，最多 31 个字")
			}
			if d.Disabled || e.Port < 1 || e.Port > 65535 || e.Bind < 0 || e.Bind > 65535 {
				return errors.New("设备已停用或端口不合法")
			}
			if e.Bind == 0 {
				e.Bind, err = next.visitorPort(e.Port)
				if err != nil {
					return err
				}
			}
			old, exists := d.Services[e.Previous]
			if e.Op == "update" {
				if !exists {
					return errors.New("原服务不存在，请刷新")
				}
				delete(d.Services, e.Previous)
			}
			if _, ok := d.Services[e.Service]; ok {
				return errors.New("已存在同名服务")
			}
			svc := Service{Port: e.Port, Bind: e.Bind, Key: randomSecret(), Protocol: e.Protocol}
			if svc.tunnel() == "stcp+sudp" {
				svc.UDPKey = randomSecret()
			}
			for _, dev := range next.Devices {
				for _, v := range dev.Services {
					if v.overlaps(svc) {
						return errors.New("访问端本地端口已被同协议服务占用，请换一个。被控设备的服务端口可以相同。")
					}
				}
			}
			if d.Services == nil {
				d.Services = make(map[string]Service)
			}
			if svc.tunnel() == "" {
				return errors.New("不支持的服务协议")
			}
			if e.Op == "update" {
				svc.Paused = old.Paused
				changed := e.Previous != e.Service || old.Port != svc.Port || old.protocol() != svc.protocol()
				if changed {
					replaced = e.ID + "." + e.Previous
				} else {
					svc.Key, svc.UDPKey = old.Key, old.UDPKey
				}
				for i := range next.Rules {
					if next.Rules[i].Target == e.ID+"."+e.Previous {
						next.Rules[i].Target = e.ID + "." + e.Service
					}
				}
			}
			d.Services[e.Service] = svc
		case "pause", "resume":
			svc, ok := d.Services[e.Service]
			if !ok {
				return errors.New("未知服务")
			}
			svc.Paused = e.Op == "pause"
			d.Services[e.Service] = svc
		case "drop":
			if _, ok := d.Services[e.Service]; !ok {
				return errors.New("未知服务")
			}
			delete(d.Services, e.Service)
			next.Rules = slices.DeleteFunc(next.Rules, func(r Rule) bool { return r.Target == e.ID+"."+e.Service })
		case "rename":
			e.Label = strings.TrimSpace(e.Label)
			if len(e.Label) > 96 {
				return errors.New("备注不合法")
			}
			d.Label = e.Label
		case "kick":
			reconnect = true
		case "resetidentity":
			cert, key, err := issue(&g.ca, e.ID, false)
			if err != nil {
				return err
			}
			d.Cert, d.Private, d.Token, d.PendingCert = cert, key, randomSecret(), ""
			for n, s := range d.Services {
				s.Key = randomSecret()
				if s.UDPKey != "" {
					s.UDPKey = randomSecret()
				}
				d.Services[n] = s
			}
			reconnect = true
		case "disable":
			d.Disabled = true
		case "remove":
			next.Rules = slices.DeleteFunc(next.Rules, func(r Rule) bool { return r.From == e.ID || strings.HasPrefix(r.Target, e.ID+".") })
		case "enable":
			d.Disabled = false
		}
		if e.Op == "remove" {
			next.retire(d.Loopback)
			delete(next.Devices, e.ID)
		} else {
			next.Devices[e.ID] = d
		}
	default:
		return errors.New("unknown action")
	}
	if _, err = next.assignLoopbacks(); err != nil {
		return err
	}
	raw, err = json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(g.dir, "policy.json")
	if err = atomicSave(path, raw); err != nil {
		return err
	}
	g.st = next
	if e.Op == "networks" {
		g.networks, _ = parseNetworks(next.Networks)
		g.restrictManagersLocked()
	}
	disconnect := reconnect || e.Op == "disable" || e.Op == "remove"
	if disconnect {
		reasons := map[string]string{"kick": "管理员断开", "disable": "设备停用", "resetidentity": "凭据已重置", "remove": "设备已删除"}
		g.dropLocked(e.ID, reasons[e.Op])
	}
	if e.Op == "resetidentity" || e.Op == "remove" {
		delete(g.renewErrors, e.ID)
	}
	if e.Op == "remove" {
		delete(g.history, e.ID)
	}
	for c, rule := range g.streams {
		if !next.Allowed(rule.From, rule.Target) || rule.Target == replaced || (disconnect && (rule.From == e.ID || strings.HasPrefix(rule.Target, e.ID+"."))) {
			g.closeTrafficLocked(c)
			delete(g.streams, c)
			// Wake both directions, including readers on half-closed multiplexed streams.
			_ = c.Conn.SetDeadline(time.Now())
			go c.Conn.Close()
		}
	}
	for c, id := range g.sessions {
		if d, ok := next.Devices[id]; !ok || d.Disabled || (reconnect && id == e.ID) {
			delete(g.sessions, c)
			go c.Close()
		}
	}
	g.notify()
	log.Printf("policy op=%q device=%q service=%q source=%q destination=%q", e.Op, e.ID, e.Service, e.From, e.Target)
	return nil
}
func atomicSave(path string, raw []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".pending-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	ce := f.Close()
	if err != nil {
		return err
	}
	if ce != nil {
		return ce
	}
	return os.Rename(f.Name(), path)
}

type stream struct {
	net.Conn
	gate  *Gate
	stats streamStats
}

func (c *stream) Close() error {
	c.gate.mu.Lock()
	if _, ok := c.gate.streams[c]; ok {
		c.gate.closeTrafficLocked(c)
		delete(c.gate.streams, c)
	}
	c.gate.mu.Unlock()
	return c.Conn.Close()
}
func (g *Gate) Track(c net.Conn, r Rule) net.Conn {
	g.mu.Lock()
	defer g.mu.Unlock()
	target, _, found := g.st.resolve(r.Target)
	if !found {
		return nil
	}
	r.Target = target
	if !g.st.Allowed(r.From, r.Target) {
		return nil
	}
	if g.streams == nil {
		g.streams = make(map[*stream]Rule)
	}
	w := &stream{Conn: c, gate: g}
	g.openTrafficLocked(w, r)
	g.streams[w] = r
	return w
}
