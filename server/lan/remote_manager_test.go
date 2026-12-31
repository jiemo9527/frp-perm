package lan

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"github.com/fatedier/frp/pkg/msg"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestManagerEndpointAcrossRoles(t *testing.T) {
	g := roleGate(t)
	rt := runtimeInfo{DefaultHost: "10.85.40.10", DefaultPort: 6000}
	apply := func(e Edit) {
		t.Helper()
		if err := g.Apply(e); err != nil {
			t.Fatal(e.Op, err)
		}
	}
	check := func(host string, port int) {
		t.Helper()
		doc := g.st.document("home", rt)
		opts, err := parseClient(doc.Text)
		if err != nil || opts.Host != host || opts.Port != port {
			t.Fatal("editor endpoint mismatch")
		}
		code, err := g.identityCode("home", rt)
		if err != nil {
			t.Fatal(err)
		}
		raw := decode45(t, strings.TrimPrefix(code, qrPrefix))
		want := append([]byte{4, 'h', 'o', 'm', 'e', byte(len(host))}, host...)
		if !bytes.HasPrefix(raw, binary.BigEndian.AppendUint16(want, uint16(port))) {
			t.Fatal("QR endpoint mismatch")
		}
	}
	check(rt.DefaultHost, rt.DefaultPort)
	apply(Edit{Op: "settings", Endpoint: "edge.example.org", Port: 10443})
	check("edge.example.org", 10443)
	doc := g.st.document("home", rt)
	apply(Edit{Op: "config", ID: "home", Revision: doc.Revision, Text: strings.Replace(doc.Text, "edge.example.org", "special.example.org", 1), runtime: rt})
	apply(Edit{Op: "settings", Endpoint: "hub.example.org", Port: 6001})
	check("special.example.org", 10443)
	apply(Edit{Op: "demote", ID: "home"})
	check("special.example.org", 10443)
	apply(Edit{Op: "promote", ID: "home"})
	check("special.example.org", 10443)
	apply(Edit{Op: "resetconfig", ID: "home", Revision: g.st.document("home", rt).Revision, runtime: rt})
	check("hub.example.org", 6001)
}

// Simulate a WAN peer address while retaining a real, verified mTLS handshake.
func TestRemoteManagerIdentity(t *testing.T) {
	g := roleGate(t)
	const remote = "203.0.113.11"
	d := g.st.Devices["home"]
	sc, sk, err := issue(&g.ca, "127.0.0.1", true)
	if err != nil {
		t.Fatal(err)
	}
	server, err := tls.X509KeyPair([]byte(sc), []byte(sk))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(g.st.CA)) {
		t.Fatal("root")
	}
	attach := func(want string) {
		t.Helper()
		client, err := tls.X509KeyPair([]byte(d.Cert), []byte(d.Private))
		if err != nil {
			t.Fatal(err)
		}
		a, b := net.Pipe()
		defer a.Close()
		defer b.Close()
		s := tls.Server(&lanConn{a, remote}, &tls.Config{Certificates: []tls.Certificate{server}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool})
		c := tls.Client(b, &tls.Config{Certificates: []tls.Certificate{client}, RootCAs: pool, ServerName: "hub.frp.internal"})
		done := make(chan error, 1)
		go func() { done <- c.Handshake() }()
		got := g.Attach(s)
		defer g.Detach(s)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("mTLS identity: got %q, want %q", got, want)
		}
	}
	attach("home")
	login := &msg.Login{User: "home", RunID: "manager"}
	if g.Reserve(login, remote+":6000", g.Token("peer")) == nil {
		t.Fatal("accepted another device's token")
	}
	if err := g.Reserve(login, remote+":6000", d.Token); err != nil {
		t.Error("correct remote manager token rejected", err)
	}
	if err := g.Apply(Edit{Op: "disable", ID: "home"}); err != nil {
		t.Fatal(err)
	}
	attach("")
	if g.Reserve(login, remote+":6000", d.Token) == nil {
		t.Fatal("disabled manager")
	}
	if err := g.Apply(Edit{Op: "enable", ID: "home"}); err != nil {
		t.Fatal(err)
	}
	if err := g.Apply(Edit{Op: "resetidentity", ID: "home"}); err != nil {
		t.Fatal(err)
	}
	attach("")
	if g.Reserve(login, remote+":6000", d.Token) == nil {
		t.Fatal("revoked manager")
	}
}

func TestRemotePanelDeniedEvenWithAdminKey(t *testing.T) {
	g := roleGate(t)
	const host = "10.85.40.10:7500"
	key := randomSecret()
	h := g.Handler(host, key, "10.85.40.10", 6000)
	for _, path := range []string{"/", "/api/state", "/api/login", "/api/config", "/api/qr", "/api/profile", "/api/bundle", "/api/edit"} {
		method := "POST"
		if path == "/" || path == "/api/state" {
			method = "GET"
		}
		req := httptest.NewRequest(method, "https://"+host+path, nil)
		req.RemoteAddr = "203.0.113.11:40000"
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("X-Forwarded-For", "10.85.40.2")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
}
