package lan

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fatedier/frp/pkg/msg"
)

func roleGate(t *testing.T) *Gate {
	t.Helper()
	g, err := Open(t.TempDir(), "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []Edit{
		{Op: "add", ID: "home", LAN: true}, {Op: "add", ID: "pc"}, {Op: "add", ID: "peer"},
		{Op: "service", ID: "pc", Service: "rdp", Port: 3389, Bind: 23001}, {Op: "service", ID: "peer", Service: "app", Port: 80, Bind: 23002},
		{Op: "grant", From: "pc", Target: "peer.app"}, {Op: "grant", From: "peer", Target: "pc.rdp"},
	} {
		if err := g.Apply(e); err != nil {
			t.Fatal(e.Op, err)
		}
	}
	return g
}

func reserve(t *testing.T, g *Gate, id, ip string) {
	t.Helper()
	if err := g.Reserve(&msg.Login{User: id, RunID: "run-" + id, Metas: map[string]string{"perm_loopback": "2"}}, ip+":4000", g.Token(id)); err != nil {
		t.Fatal(err)
	}
	if !g.StartReserved("run-"+id, id, true, func(*msg.ManagedConfig) error { return nil }) {
		t.Fatal("start", id)
	}
	t.Cleanup(func() { g.Offline("run-"+id, "test end") })
}

// Changing roles must not cost a device its services, addresses, identity or live connections.
func TestRoleChangeKeepsServicesAndConnections(t *testing.T) {
	g := roleGate(t)
	reserve(t, g, "pc", "10.85.40.7")
	before := g.st.Devices["pc"]
	in, far := net.Pipe()
	defer far.Close()
	if g.Track(in, Rule{"home", "pc.rdp"}) == nil {
		t.Fatal("track")
	}
	if err := g.Apply(Edit{Op: "promote", ID: "pc"}); err != nil {
		t.Fatal(err)
	}
	d := g.st.Devices["pc"]
	if !d.LAN || d.Loopback != before.Loopback || d.Services["rdp"] != before.Services["rdp"] || d.Cert != before.Cert || d.Token != before.Token {
		t.Fatal("promotion changed more than the role")
	}
	if len(g.streams) != 1 || g.owners["pc"] == "" {
		t.Fatal("promotion dropped live connections")
	}
	if !g.st.Allowed("pc", "peer.app") || !g.st.Allowed("home", "pc.rdp") || !g.st.Allowed("peer", "pc.rdp") || g.st.Allowed("pc", "pc.rdp") {
		t.Fatal("manager access")
	}
	if len(g.st.Rules) != 1 || g.st.Rules[0].From != "peer" {
		t.Fatal("only the redundant outbound rule should go", g.st.Rules)
	}
	if !g.Publish("pc", "pc.rdp", "stcp", d.Services["rdp"].Key) {
		t.Fatal("manager cannot publish")
	}
	if c := g.st.delivery("pc"); len(c.Publish) != 1 || len(c.Visit) != 1 || c.Visit[0].Owner != "peer" {
		t.Fatal("delivery", c)
	}
	out, far2 := net.Pipe()
	defer far2.Close()
	if g.Track(out, Rule{"pc", "peer.app"}) == nil {
		t.Fatal("manager stream")
	}
	if err := g.Apply(Edit{Op: "demote", ID: "pc"}); err != nil {
		t.Fatal(err)
	}
	if d = g.st.Devices["pc"]; d.LAN || d.Loopback != before.Loopback || d.Services["rdp"] != before.Services["rdp"] {
		t.Fatal("demotion changed more than the role")
	}
	if g.st.Allowed("pc", "peer.app") || !g.st.Allowed("home", "pc.rdp") || g.owners["pc"] == "" {
		t.Fatal("former manager kept access, or lost its own services")
	}
	for _, r := range g.streams {
		if r.From == "pc" {
			t.Fatal("former manager kept a live connection")
		}
	}
	if len(g.streams) != 1 {
		t.Fatal("demotion dropped connections to its services")
	}
	for _, e := range []Edit{{Op: "demote", ID: "pc"}, {Op: "promote", ID: "home"}, {Op: "promote", ID: "none"}} {
		if g.Apply(e) == nil {
			t.Fatal("accepted", e.Op, e.ID)
		}
	}
}

func TestRemotePromotionAndDemotion(t *testing.T) {
	g := roleGate(t)
	reserve(t, g, "pc", "198.51.100.9")
	if err := g.Apply(Edit{Op: "promote", ID: "pc"}); err != nil {
		t.Fatal(err)
	}
	if !g.st.Devices["pc"].LAN || g.owners["pc"] != "run-pc" || len(g.st.Rules) != 1 || !g.st.Allowed("pc", "peer.app") {
		t.Fatal("remote promotion lost the session or permissions")
	}
	if err := g.Apply(Edit{Op: "demote", ID: "pc"}); err != nil || g.st.Allowed("pc", "peer.app") || !g.st.Allowed("peer", "pc.rdp") {
		t.Fatal("demotion must revoke access and retain inbound grants", err)
	}
}

func TestChineseServiceNames(t *testing.T) {
	g := roleGate(t)
	long := strings.Repeat("券", 31)
	for i, name := range []string{"http-卡券", "卡券", "网页_2", long} {
		if err := g.Apply(Edit{Op: "service", ID: "pc", Service: name, Protocol: "tcp+udp", Port: 8000 + i}); err != nil {
			t.Fatal(name, err)
		}
	}
	for _, name := range []string{"", long + "券", "-卡券", "1卡券", "卡 券", "卡.券", "卡=券", "卡券.udp", "卡，券", "卡\n券", "Http", "卡\u200b券"} {
		if g.Apply(Edit{Op: "service", ID: "pc", Service: name, Port: 9000}) == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	if g.Apply(Edit{Op: "add", ID: "设备"}) == nil {
		t.Fatal("device IDs go into certificates and stay ASCII")
	}
	if err := g.Apply(Edit{Op: "grant", From: "peer", Target: "pc.http-卡券"}); err != nil {
		t.Fatal(err)
	}
	if err := g.Apply(Edit{Op: "update", ID: "pc", Previous: "http-卡券", Service: "优惠券", Protocol: "tcp+udp", Port: 8000}); err != nil {
		t.Fatal(err)
	}
	if !g.st.Allowed("peer", "pc.优惠券") || g.st.Allowed("peer", "pc.http-卡券") {
		t.Fatal("rule must follow the rename")
	}
	if target, ch, ok := g.st.resolve("pc.优惠券.udp"); !ok || target != "pc.优惠券" || ch.kind != "sudp" {
		t.Fatal("channel", target, ok)
	}
}

func TestManagerServiceGetsAddress(t *testing.T) {
	g := roleGate(t)
	if g.st.Devices["home"].Loopback != "" || g.Apply(Edit{Op: "address", ID: "home"}) == nil {
		t.Fatal("a manager without services needs no address")
	}
	if err := g.Apply(Edit{Op: "service", ID: "home", Service: "files", Port: 445}); err != nil {
		t.Fatal(err)
	}
	ip := g.st.Devices["home"].Loopback
	if !msg.ValidLoopback(ip) || g.st.Allowed("peer", "home.files") {
		t.Fatal("address or isolation", ip)
	}
	for _, op := range []string{"pause", "resume"} {
		if err := g.Apply(Edit{Op: op, ID: "home", Service: "files"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.Apply(Edit{Op: "grant", From: "peer", Target: "home.files"}); err != nil || !g.st.Allowed("peer", "home.files") {
		t.Fatal("grant to a manager's service", err)
	}
}

// An outdated client hides nothing about the services it does report.
func TestOutdatedAccessKeepsServiceStatus(t *testing.T) {
	h := deviceInfo{Sync: "unsupported", services: map[string]string{"rdp": "ok"}}
	if s, _ := serviceInfo(h, "rdp", Service{Port: 3389}, false); s != "ok" {
		t.Fatal(s)
	}
	h.services = nil
	if s, _ := serviceInfo(h, "rdp", Service{Port: 3389}, false); s != "unknown" {
		t.Fatal(s)
	}
}

func TestEmptyConnectionsAreCounted(t *testing.T) {
	g := trafficGate(t)
	open := func() *stream {
		l, r := net.Pipe()
		t.Cleanup(func() { r.Close() })
		return g.Track(l, Rule{"a", "b.ssh"}).(*stream)
	}
	for range 5 {
		open().Close()
	}
	used := open()
	used.stats.add(3, 4)
	used.Close()
	rows := g.historyView().([]event)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	total := 0
	for _, e := range rows {
		total += max(1, e.Count)
	}
	if total != 6 {
		t.Fatal("lost connections", rows)
	}
	if again := g.historyView().([]event); len(again) != 2 {
		t.Fatal("written twice", again)
	}
}

// A client retrying against a dead port must not push out the audit trail.
func TestRetriesDoNotEvictHistory(t *testing.T) {
	g := trafficGate(t)
	start := time.Now().Add(-48 * time.Hour)
	appendEvent(g.dir, event{At: start.Unix(), Kind: "edit", Source: "10.85.40.2", Target: "b", Detail: "停用设备"})
	appendEvent(g.dir, event{At: start.Unix(), Kind: "connection", Source: "a", Target: "b.ssh", Duration: 60, Up: 9})
	tries := 0
	for at := start; at.Before(start.Add(47 * time.Hour)); at = at.Add(30 * time.Second) {
		g.recordConnection(event{At: at.Unix(), Kind: "connection", Source: "a", Target: "b.ssh"})
		tries++
		if tries%10 == 0 {
			g.collectHistory(at)
		}
	}
	rows, total := g.collectHistory(start.Add(47*time.Hour)), 0
	for _, e := range rows {
		total += e.Count
	}
	if len(rows) > 52 || total != tries {
		t.Fatal(len(rows), total, tries)
	}
	for i := range historyLimit {
		appendEvent(g.dir, event{Kind: "connection", Source: "a", Target: "b.ssh", Up: uint64(i + 1)})
	}
	rows = g.collectHistory(time.Now())
	if len(rows) != historyLimit || rows[len(rows)-1].Kind != "edit" {
		t.Fatal("audit record evicted", len(rows))
	}
	for _, e := range rows {
		if e.Count > 0 {
			t.Fatal("empty connections must go first")
		}
	}
}

// A device with a flapping link must not cost the connection history.
func TestFlappingDeviceKeepsConnections(t *testing.T) {
	g := trafficGate(t)
	appendEvent(g.dir, event{Kind: "connection", Source: "a", Target: "b.ssh", Duration: 60, Up: 9})
	for i := range historyLimit {
		appendEvent(g.dir, event{Kind: []string{"online", "offline"}[i%2], Target: "b"})
	}
	rows := g.collectHistory(time.Now())
	if len(rows) != historyLimit || rows[len(rows)-1].Kind != "connection" {
		t.Fatal("connection evicted", len(rows))
	}
}

func TestShutdownWritesPendingEmptyConnections(t *testing.T) {
	g := trafficGate(t)
	now := time.Now().Unix()
	for i := range int64(3) {
		g.recordConnection(event{At: now - 20 + i*10, Kind: "connection", Source: "a", Target: "b.ssh"})
	}
	g.mu.Lock()
	g.closeHistoryLocked()
	g.mu.Unlock()
	rows := (&Gate{dir: g.dir}).collectHistory(time.Now())
	if len(rows) != 1 || rows[0].Count != 3 || rows[0].At != now || rows[0].Duration != 20 {
		t.Fatal(rows)
	}
}

type brokenPipe struct {
	*httptest.ResponseRecorder
	left int
}

func (w *brokenPipe) Write(p []byte) (int, error) {
	if w.left -= len(p); w.left < 0 {
		return 0, io.ErrClosedPipe
	}
	return w.ResponseRecorder.Write(p)
}

// The key is sent before the large programs, so an aborted export still counts.
func TestAbortedExportIsRecorded(t *testing.T) {
	g := roleGate(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(filepath.Dir(exe), "frpc-all.zip")
	if _, err := os.Stat(path); err == nil {
		t.Skip("a real payload is present")
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	noise := make([]byte, 64<<10)
	rand.Read(noise)
	for _, n := range []string{"Windows/frpc.exe", "macOS/x64/frpc", "macOS/arm64/frpc", "Linux/x64/frpc", "Linux/arm64/frpc", "Linux/armv7/frpc", "Android/FRP-WADB.apk", "Android/Shizuku-Next.apk", "Android/Shizuku-Next-LICENSE.txt", "macOS/启动.command", "Linux/start.sh", "Windows/启动.cmd", "Windows/停止.cmd", "使用说明.txt", "iOS/导入说明.txt", "LICENSE.txt"} {
		f, _ := z.Create(n)
		f.Write(noise)
	}
	f, _ := z.Create("SHA256SUMS.txt")
	f.Write([]byte("00  LICENSE.txt\n"))
	z.Close()
	if err := os.WriteFile(path, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	key, host := randomSecret(), "10.85.40.10:7500"
	r := httptest.NewRequest("POST", "https://"+host+"/api/bundle", strings.NewReader(`{"ID":"pc","Platforms":["Linux"]}`))
	r.RemoteAddr = "10.85.40.11:4567"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+key)
	w := &brokenPipe{httptest.NewRecorder(), 20 << 10}
	func() {
		defer func() {
			if recover() != http.ErrAbortHandler {
				t.Error("download was not aborted")
			}
		}()
		g.Handler(host, key, "10.85.40.10", 6000).ServeHTTP(w, r)
	}()
	if !strings.Contains(w.Body.String(), "client.key") {
		t.Fatal("aborted too early to prove anything")
	}
	if rows := g.historyView().([]event); len(rows) == 0 || rows[0].Kind != "export" || rows[0].Target != "pc" {
		t.Fatal("not recorded", rows)
	}
}

func TestNoResendDuringProbe(t *testing.T) {
	g := roleGate(t)
	g.mu.Lock()
	defer g.mu.Unlock()
	p := &peer{id: "home", run: "r", reports: true, aliases: true}
	now := time.Now()
	first := g.nextLocked(p, now)
	p.probe = &probeJob{}
	if first == nil || g.nextLocked(p, now.Add(31*time.Second)) != nil {
		t.Fatal("same revision sent during a probe")
	}
	p.probe = nil
	if next := g.nextLocked(p, now.Add(31*time.Second)); next == nil || next.Revision != first.Revision {
		t.Fatal("retry lost")
	}
}

func TestShutdownRecordsWhatWasOpen(t *testing.T) {
	g := roleGate(t)
	reserve(t, g, "pc", "10.85.40.7")
	l, r := net.Pipe()
	defer r.Close()
	c := g.Track(l, Rule{"home", "pc.rdp"}).(*stream)
	c.stats.since -= 60
	c.stats.add(10, 20)
	g.mu.Lock()
	g.closeHistoryLocked()
	g.mu.Unlock()
	c.Close()
	g.Offline("run-pc", "late")
	kinds := map[string]int{}
	for _, e := range g.historyView().([]event) {
		kinds[e.Kind]++
		if e.Kind == "connection" && (e.Duration < 60 || e.Up != 10) || e.Kind == "offline" && e.Detail != "服务端重启" {
			t.Fatal(e)
		}
	}
	if kinds["connection"] != 1 || kinds["offline"] != 1 {
		t.Fatal(kinds)
	}
}
