package lan

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBase45(t *testing.T) {
	// Vectors from RFC 9285.
	for in, want := range map[string]string{"AB": "BB8", "Hello!!": "%69 VD92EX0", "base-45": "UJCLQE7W581"} {
		if got := encode45([]byte(in)); got != want {
			t.Fatal(in, got)
		}
	}
}

func decode45(t *testing.T, s string) []byte {
	var out []byte
	for ; len(s) > 0; s = s[min(3, len(s)):] {
		n, mul := 0, 1
		for _, c := range s[:min(3, len(s))] {
			i := strings.IndexRune(base45, c)
			if i < 0 {
				t.Fatal("character outside the QR alphanumeric set")
			}
			n += i * mul
			mul *= 45
		}
		if len(s) > 2 {
			out = append(out, byte(n>>8))
		}
		out = append(out, byte(n))
	}
	return out
}

func TestIdentityCode(t *testing.T) {
	g, err := Open(t.TempDir(), "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []Edit{{Op: "add", ID: "phone"}, {Op: "add", ID: "off"}, {Op: "disable", ID: "off"}, {Op: "settings", Endpoint: "edge.example.org", Port: 10443}} {
		if err := g.Apply(e); err != nil {
			t.Fatal(e.Op, err)
		}
	}
	rt := runtimeInfo{DefaultHost: "10.85.40.10", DefaultPort: 6000}
	code, err := g.identityCode("phone", rt)
	if err != nil || !strings.HasPrefix(code, qrPrefix) || len(code) > 1500 {
		t.Fatal(len(code), err)
	}
	parts, joined := identityParts(code), ""
	for i, p := range parts {
		if len(p) > partSize+10 || p[:7] != fmt.Sprintf("FRP2:%d%d", i+1, len(parts)) || p[7:10] != parts[0][7:10] {
			t.Fatal("part", i, len(p))
		}
		joined += p[10:]
	}
	if len(parts) < 2 || len(parts) > 9 || qrPrefix+joined != code {
		t.Fatal("parts do not add up", len(parts))
	}
	raw, err := io.ReadAll(flate.NewReader(bytes.NewReader(decode45(t, code[len(qrPrefix):]))))
	if err != nil {
		t.Fatal(err)
	}
	d := g.st.Devices["phone"]
	der := func(s string) string { b, _ := pem.Decode([]byte(s)); return string(b.Bytes) }
	token, _ := hex.DecodeString(d.Token)
	for _, want := range []string{"phone", "edge.example.org", "10443", string(token), der(g.st.CA), der(d.Cert), der(d.Private)} {
		n := int(binary.BigEndian.Uint16(raw))
		if string(raw[2:2+n]) != want {
			t.Fatal("field mismatch")
		}
		raw = raw[2+n:]
	}
	if len(raw) != 0 {
		t.Fatal("trailing data")
	}
	for _, id := range []string{"off", "none"} {
		if _, err := g.identityCode(id, rt); err == nil {
			t.Fatal(id)
		}
	}
}

func TestQREndpoint(t *testing.T) {
	g, err := Open(t.TempDir(), "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	if err = g.Apply(Edit{Op: "add", ID: "phone"}); err != nil {
		t.Fatal(err)
	}
	key, host := randomSecret(), "10.85.40.10:7500"
	post := func(path, auth string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "https://"+host+path, strings.NewReader(`{"ID":"phone"}`))
		r.RemoteAddr = "10.85.40.11:4567"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+auth)
		w := httptest.NewRecorder()
		g.Handler(host, key, "10.85.40.10", 6000).ServeHTTP(w, r)
		return w
	}
	if post("/api/qr", "").Code != 401 || post("/api/redeem", "").Code != 401 || post("/api/redeem", key).Code != 404 {
		t.Fatal("identity reachable without the admin key")
	}
	if w := post("/api/qr", key); w.Code != 200 || !strings.Contains(w.Body.String(), "data:image/png;base64,") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(w.Code)
	}
	raw, err := os.ReadFile(filepath.Join(g.dir, "history.jsonl"))
	if err != nil || !strings.Contains(string(raw), "显示配置二维码") || strings.Contains(string(raw), qrPrefix) {
		t.Fatal("history", err)
	}
}
