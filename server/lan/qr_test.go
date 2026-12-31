package lan

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha1"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	for _, e := range []Edit{{Op: "add", ID: "phone"}, {Op: "add", ID: "my_phone"}, {Op: "add", ID: "off"}, {Op: "disable", ID: "off"}, {Op: "settings", Endpoint: "edge.example.org", Port: 10443}} {
		if err := g.Apply(e); err != nil {
			t.Fatal(e.Op, err)
		}
	}
	rt := runtimeInfo{DefaultHost: "10.85.40.10", DefaultPort: 6000}
	code, err := g.identityCode("phone", rt)
	if err != nil || !strings.HasPrefix(code, qrPrefix) || len(code) > 520 {
		t.Fatal(len(code), err)
	}
	raw := decode45(t, code[len(qrPrefix):])
	token, _ := hex.DecodeString(g.st.Devices["phone"].Token)
	want := append([]byte("\x05phone\x10edge.example.org\x28\xcb"), token...)
	if !bytes.HasPrefix(raw, want) || len(raw) != len(want)+32+33+2*(16+8+64)+1+33 {
		t.Fatal("layout", len(raw))
	}
	// Serials and signatures vary in length. identityCode compares every rebuild.
	for range 200 {
		if err := g.Apply(Edit{Op: "resetidentity", ID: "my_phone"}); err != nil {
			t.Fatal(err)
		}
		if _, err := g.identityCode("my_phone", rt); err != nil {
			t.Fatal(err)
		}
	}
	d := g.st.Devices["phone"]
	d.Cert = g.st.Devices["my_phone"].Cert
	g.st.Devices["phone"] = d
	for _, id := range []string{"phone", "off", "none"} {
		if _, err := g.identityCode(id, rt); err == nil {
			t.Fatal(id)
		}
	}
}

// Hubs set up with an older Go have a CA whose key ID is a SHA-1.
func TestIdentityCodeOlderCA(t *testing.T) {
	dir := t.TempDir()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	point, err := k.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	id := sha1.Sum(point)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(77), Subject: pkix.Name{CommonName: "FRP device CA"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(5, 0, 0), BasicConstraintsValid: true, IsCA: true, MaxPathLenZero: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, SubjectKeyId: id[:]}
	cert, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	key, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	text := func(kind string, b []byte) string {
		return string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: b}))
	}
	raw, _ := json.Marshal(map[string]any{"Devices": map[string]any{}, "CA": text("CERTIFICATE", cert), "CAKey": text("PRIVATE KEY", key)})
	if err := os.WriteFile(filepath.Join(dir, "policy.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	g, err := Open(dir, "10.85.40.0/24")
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Apply(Edit{Op: "add", ID: "phone"}); err != nil {
		t.Fatal(err)
	}
	code, err := g.identityCode("phone", runtimeInfo{DefaultHost: "10.85.40.10", DefaultPort: 6000})
	if err != nil {
		t.Fatal(err)
	}
	if b := decode45(t, code[len(qrPrefix):]); b[len(b)-34] != 1 {
		t.Fatal("key ID kind")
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
