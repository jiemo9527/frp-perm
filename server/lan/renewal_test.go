package lan

import (
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"testing"
	"time"

	"github.com/fatedier/frp/pkg/msg"
)

func TestRenewalDurableOffer(t *testing.T) {
	dir := t.TempDir()
	open := func() *Gate {
		g, err := Open(dir, "192.168.1.0/24")
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	g := open()
	if err := g.Apply(Edit{Op: "add", ID: "phone"}); err != nil {
		t.Fatal(err)
	}
	offer := func() string { var c msg.ManagedConfig; g.offerRenewalLocked("phone", &c); return c.RenewCert }
	if offer() != "" {
		t.Fatal("early renewal")
	}
	d := g.st.Devices["phone"]
	leaf := deviceLeaf(d.Cert)
	ca := deviceLeaf(g.st.CA)
	leaf.NotAfter = time.Now().Add(30 * 24 * time.Hour).Truncate(time.Second)
	der, err := x509.CreateCertificate(rand.Reader, leaf, ca, leaf.PublicKey, g.ca.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	d.Cert = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	g.st.Devices["phone"] = d
	if certificateExpiry(d.Cert) != leaf.NotAfter.Unix() || certificateExpiry("invalid") != 0 {
		t.Fatal("expiry")
	}
	g.dir = dir + "/missing"
	if offer() != "" || g.st.Devices["phone"].PendingCert != "" || g.renewErrors["phone"] == "" {
		t.Fatal("published before persistence")
	}
	g.dir = dir
	next := offer()
	if next == "" || next == d.Cert {
		t.Fatal("no renewal")
	}
	if _, err := tls.X509KeyPair([]byte(next), []byte(d.Private)); err != nil {
		t.Fatal(err)
	}
	g = open()
	if offer() != next || g.st.Devices["phone"].Cert != d.Cert {
		t.Fatal("lost pending renewal")
	}
	checkPin := func(cert string, want string) {
		t.Helper()
		sc, sk, err := issue(&g.ca, "127.0.0.1", true)
		if err != nil {
			t.Fatal(err)
		}
		server, err := tls.X509KeyPair([]byte(sc), []byte(sk))
		if err != nil {
			t.Fatal(err)
		}
		client, err := tls.X509KeyPair([]byte(cert), []byte(d.Private))
		if err != nil {
			t.Fatal(err)
		}
		pool := x509.NewCertPool()
		pool.AddCert(ca)
		a, b := net.Pipe()
		defer a.Close()
		defer b.Close()
		tc := tls.Server(a, &tls.Config{Certificates: []tls.Certificate{server}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool})
		cc := tls.Client(b, &tls.Config{Certificates: []tls.Certificate{client}, RootCAs: pool, ServerName: "hub.frp.internal"})
		done := make(chan error, 1)
		go func() { done <- cc.Handshake() }()
		got := g.Attach(tc)
		g.Detach(tc)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("attached %q, want %q", got, want)
		}
	}
	checkPin(d.Cert, "phone")
	checkPin(next, "phone")
	g.confirmRenewalLocked("phone", &msg.ManagedReport{RenewError: true})
	if g.renewErrors["phone"] == "" {
		t.Fatal("lost failure")
	}
	g.confirmRenewalLocked("phone", &msg.ManagedReport{Renewed: "wrong"})
	if offer() != next {
		t.Fatal("bad ack accepted")
	}
	ack := &msg.ManagedReport{Renewed: deviceLeaf(next).SerialNumber.Text(16)}
	g.dir = dir + "/missing"
	g.confirmRenewalLocked("phone", ack)
	if g.st.Devices["phone"].Cert != d.Cert {
		t.Fatal("failed commit")
	}
	g.dir = dir
	g.confirmRenewalLocked("phone", ack)
	if g.renewErrors["phone"] != "" {
		t.Fatal("stale error")
	}
	g = open()
	checkPin(d.Cert, "")
	checkPin(next, "phone")
	after := g.st.Devices["phone"]
	if after.PendingCert != "" || after.Cert != next || after.Token != d.Token || after.Private != d.Private || offer() != "" {
		t.Fatal("bad promotion")
	}
}
