package lan

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestShared6000AndExport(t *testing.T) {
	dir := t.TempDir()
	g, err := Open(dir, "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []Edit{{Op: "add", ID: "home", LAN: true}, {Op: "add", ID: "pc"}, {Op: "add", ID: "phone"}, {Op: "service", ID: "pc", Service: "app", Protocol: "tcp+udp", Port: 6000, Bind: 16001}, {Op: "service", ID: "phone", Service: "app", Protocol: "tcp+udp", Port: 6000, Bind: 16002}} {
		if err := g.Apply(e); err != nil {
			t.Fatal(err)
		}
	}
	config := func(id string) string {
		b, err := g.profile(id, "10.85.40.101", 6000)
		if err != nil {
			t.Fatal(err)
		}
		z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			t.Fatal(err)
		}
		f, err := z.Open("frpc.toml")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		raw, err := io.ReadAll(f)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	for _, id := range []string{"pc", "phone"} {
		if p := g.st.delivery(id).Publish; len(p) != 2 || p[0].Port != 6000 || p[1].Port != 6000 || !strings.Contains(config(id), "serverPort = 6000") {
			t.Fatal("shared port failed")
		}
	}
	home := config("home")
	if v := g.st.delivery("home").Visit; len(v) != 4 || v[0].Bind != 16001 || v[3].Bind != 16002 {
		t.Fatal("manager visitors")
	}
	apply := func(addr string, p int) error {
		var e Edit
		b, _ := json.Marshal(map[string]any{"Op": "settings", "Endpoint": addr, "Port": p})
		if err := json.Unmarshal(b, &e); err != nil {
			t.Fatal(err)
		}
		return g.Apply(e)
	}
	if err := apply("edge.example.org", 443); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"https://example.org", "test:90", "host\n", "bad name", "-.bad", "999.0.0.1", ""} {
		if apply(s, 6000) == nil {
			t.Fatal("bad endpoint accepted", s)
		}
	}
	if apply("edge.example.org", 65536) == nil {
		t.Fatal("bad port")
	}
	g, err = Open(dir, "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"home", "pc"} {
		if !strings.Contains(config(id), `serverAddr = "edge.example.org"`) || !strings.Contains(config(id), "serverPort = 443") {
			t.Fatal("configured endpoint missing after reload", id)
		}
	}
	if err := apply("", 0); err != nil || config("home") != home || !strings.Contains(config("pc"), "serverPort = 6000") {
		t.Fatal("reset failed")
	}
}
