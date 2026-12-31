package lan

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestConfigDocument(t *testing.T) {
	dir := t.TempDir()
	g, err := Open(dir, "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []Edit{{Op: "add", ID: "pc"}, {Op: "add", ID: "home", LAN: true}, {Op: "service", ID: "pc", Service: "echo", Protocol: "tcp+udp", Port: 6000, Bind: 16001}} {
		if err = g.Apply(e); err != nil {
			t.Fatal(err)
		}
	}
	key := randomSecret()
	host := "10.85.40.101:7500"
	req := func(path string, b any, want int) []byte {
		raw, _ := json.Marshal(b)
		r := httptest.NewRequest("POST", "https://"+host+"/api/"+path, bytes.NewReader(raw))
		r.RemoteAddr = "10.85.40.2:1234"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		g.Handler(host, key, "10.85.40.101", 6000).ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d want %d", path, w.Code, want)
		}
		return w.Body.Bytes()
	}
	doc := func(id string) map[string]string {
		raw := req("config", map[string]string{"ID": id}, 200)
		var v map[string]string
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatal(err)
		}
		d := g.st.Devices[id]
		if bytes.Contains(raw, []byte(d.Token)) || bytes.Contains(raw, []byte(g.st.Devices["pc"].Services["echo"].Key)) || strings.Contains(string(raw), "PRIVATE KEY") {
			t.Fatal("secret leak")
		}
		return v
	}
	v := doc("pc")
	if !strings.Contains(v["Managed"], `metadatas.managed = "1"`) || strings.Contains(v["Managed"], "[[") {
		t.Fatal("missing managed")
	}
	good := strings.Replace(v["Text"], "10.85.40.101", "edge.example.org", 1)
	good = strings.Replace(good, "6000", "443", 1)
	good = strings.Replace(good, "info", "warn", 1)
	save := map[string]string{"Op": "config", "ID": "pc", "Revision": v["Revision"]}
	for _, bad := range []string{`[`, good + "\ntransport.tls.enable = false", good + "\n[[proxies]]", good + "\nwebServer.port = 8888", strings.Replace(good, "443", "99999", 1), strings.Replace(good, "edge.example.org", "{{ .Envs.USER }}", 1), good + "\nlog.to = 'file'"} {
		save["Text"] = bad
		req("edit", save, 400)
	}
	save["Text"] = good
	req("edit", save, 204)
	req("edit", save, 400)
	g, err = Open(dir, "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	v = doc("pc")
	if v["Text"] != good || strings.Contains(doc("home")["Text"], "edge.example.org") {
		t.Fatal("override persistence")
	}
	raw := req("profile", map[string]string{"ID": "pc"}, 200)
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	f, _ := z.Open("frpc.toml")
	defer f.Close()
	b, _ := io.ReadAll(f)
	if !bytes.Contains(b, []byte(good)) || !bytes.Contains(b, []byte(g.st.Devices["pc"].Token)) || bytes.Contains(b, []byte("[[")) {
		t.Fatal("bad export")
	}
	req("edit", map[string]string{"ID": "pc", "Op": "resetconfig", "Revision": v["Revision"]}, 204)
	if strings.Contains(doc("pc")["Text"], "edge.example.org") {
		t.Fatal("reset lost")
	}
}

func testEdit(t *testing.T, g *Gate, raw string) error {
	t.Helper()
	var e Edit
	if err := json.Unmarshal([]byte(raw), &e); err != nil {
		t.Fatal(err)
	}
	return g.Apply(e)
}
func TestEditExisting(t *testing.T) {
	g, err := Open(t.TempDir(), "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []Edit{{Op: "add", ID: "pc"}, {Op: "add", ID: "home", LAN: true}, {Op: "add", ID: "peer"}, {Op: "service", ID: "pc", Service: "old", Protocol: "tcp", Port: 6000, Bind: 16001}, {Op: "service", ID: "peer", Service: "app", Port: 6000, Bind: 16002}, {Op: "grant", From: "peer", Target: "pc.old"}} {
		if err = g.Apply(e); err != nil {
			t.Fatal(err)
		}
	}
	old := g.st.Devices["pc"]
	if err = testEdit(t, g, `{"Op":"device","ID":"pc","Label":"电脑"}`); err != nil {
		t.Fatal(err)
	}
	if g.st.Devices["pc"].Label != "电脑" || g.st.Devices["pc"].Cert != old.Cert || len(g.st.Rules) != 1 {
		t.Fatal("rename changed identity or grants")
	}
	if err = testEdit(t, g, `{"Op":"device","ID":"pc","Label":"电脑","LAN":true}`); err != nil || g.st.Devices["pc"].LAN {
		t.Fatal("a label edit must not change the role")
	}
	raw := `{"Op":"update","ID":"pc","Previous":"old","Service":"old","Protocol":"tcp","Port":6000,"Bind":16002}`
	if testEdit(t, g, raw) == nil || len(g.st.Rules) != 1 {
		t.Fatal("conflict not atomic")
	}
	raw = strings.Replace(raw, "16002", "16003", 1)
	if err = testEdit(t, g, raw); err != nil {
		t.Fatal(err)
	}
	x := g.st.Devices["pc"].Services["old"]
	if x.Bind != 16003 || x.Key != old.Services["old"].Key || !g.st.Allowed("home", "pc.old") || !g.st.Allowed("peer", "pc.old") {
		t.Fatal("bind edit")
	}
	a, b := net.Pipe()
	defer b.Close()
	if g.Track(a, Rule{"home", "pc.old"}) == nil {
		t.Fatal("track")
	}
	if err = testEdit(t, g, `{"Op":"update","ID":"pc","Previous":"old","Service":"new","Port":6001,"Bind":16003,"Protocol":"tcp+udp"}`); err != nil {
		t.Fatal(err)
	}
	y := g.st.Devices["pc"].Services["new"]
	if y.Key == x.Key || y.UDPKey == "" || !g.st.Allowed("peer", "pc.new") || g.st.Allowed("peer", "pc.old") || len(g.streams) != 0 || len(g.st.Devices["pc"].Services) != 1 {
		t.Fatal("rule must follow the service, old connections must close")
	}
	if testEdit(t, g, raw) == nil {
		t.Fatal("stale edit")
	}
	if err = testEdit(t, g, `{"Op":"demote","ID":"home"}`); err != nil || g.st.Devices["home"].LAN {
		t.Fatal("switch to publisher")
	}
	if err = testEdit(t, g, `{"Op":"promote","ID":"home"}`); err != nil || !g.st.Devices["home"].LAN {
		t.Fatal("switch to manager")
	}
}
