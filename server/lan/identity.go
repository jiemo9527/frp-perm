package lan

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func issue(parent *tls.Certificate, id string, server bool) (string, string, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", err
	}
	cert, err := signIdentity(parent, id, server, &k.PublicKey, k)
	if err != nil {
		return "", "", err
	}
	key, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		return "", "", err
	}
	return cert, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key})), nil
}

func signIdentity(parent *tls.Certificate, id string, server bool, pub any, self *ecdsa.PrivateKey) (string, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return "", err
	}
	t := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: id}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(1, 0, 0), BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature}
	issuer := t
	var signer any = self
	if parent == nil {
		t.IsCA = true
		t.MaxPathLenZero = true
		t.KeyUsage |= x509.KeyUsageCertSign
		t.NotAfter = time.Now().AddDate(5, 0, 0)
	} else {
		issuer, err = x509.ParseCertificate(parent.Certificate[0])
		if err != nil {
			return "", err
		}
		signer = parent.PrivateKey
		if server {
			t.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
			t.DNSNames = []string{"hub.frp.internal"}
			if ip := net.ParseIP(id); ip != nil {
				t.IPAddresses = []net.IP{ip}
			}
		} else {
			t.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, t, issuer, pub, signer)
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), nil
}

func Open(dir, cidr string) (*Gate, error) {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil || !prefix.Addr().Is4() || !prefix.Addr().IsPrivate() || prefix != prefix.Masked() || prefix.Bits() < 16 {
		return nil, errors.New("use a private IPv4 LAN /16 or narrower")
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	g := &Gate{LAN: prefix, dir: dir, sessions: map[net.Conn]string{}}
	g.st.allocationDefaults()
	db := filepath.Join(dir, "policy.json")
	raw, err := os.ReadFile(db)
	if os.IsNotExist(err) {
		cert, key, e := issue(nil, "FRP device CA", false)
		if e != nil {
			return nil, e
		}
		g.st.Devices = map[string]Device{}
		g.st.CA, g.st.CAKey = cert, key
		raw, e = json.Marshal(g.st)
		if e != nil {
			return nil, e
		}
		if e = atomicSave(db, raw); e != nil {
			return nil, e
		}
	} else if err != nil {
		return nil, err
	} else if err = json.Unmarshal(raw, &g.st); err != nil {
		return nil, err
	}
	if g.st.Devices == nil {
		return nil, errors.New("invalid state")
	}
	// Managers no longer need rules. Keeping theirs would only mislead.
	g.st.Rules = slices.DeleteFunc(g.st.Rules, func(r Rule) bool { return g.st.Devices[r.From].LAN })
	if g.st.Networks != nil {
		g.networks, err = parseNetworks(g.st.Networks)
		if err != nil {
			return nil, err
		}
	}
	g.ca, err = tls.X509KeyPair([]byte(g.st.CA), []byte(g.st.CAKey))
	if err != nil {
		return nil, err
	}
	g.renewErrors = make(map[string]string)
	changed, err := g.st.assignLoopbacks()
	if err != nil {
		return nil, err
	}
	if changed {
		data, err := json.MarshalIndent(g.st, "", "  ")
		if err != nil {
			return nil, err
		}
		if err = atomicSave(db, data); err != nil {
			return nil, err
		}
	}
	g.initTrafficLocked()
	return g, nil
}
func (g *Gate) ServerKeys(adminIP string) (string, string, string, error) {
	c, k, err := issue(&g.ca, adminIP, true)
	if err != nil {
		return "", "", "", err
	}
	cert, key, ca := filepath.Join(g.dir, "server.crt"), filepath.Join(g.dir, "server.key"), filepath.Join(g.dir, "ca.crt")
	for file, s := range map[string]string{cert: c, key: k, ca: g.st.CA} {
		if err = atomicSave(file, []byte(s)); err != nil {
			return "", "", "", err
		}
	}
	return cert, key, ca, nil
}

// Check the peer before demultiplexing. Bind each stream to the same verified leaf.
func (g *Gate) Attach(c net.Conn) string {
	tc, ok := c.(*tls.Conn)
	if !ok {
		return ""
	}
	tc.SetDeadline(time.Now().Add(8 * time.Second))
	if tc.Handshake() != nil {
		return ""
	}
	tc.SetDeadline(time.Time{})
	cs := tc.ConnectionState()
	if len(cs.VerifiedChains) == 0 {
		return ""
	}
	leaf := cs.PeerCertificates[0]
	id := leaf.Subject.CommonName
	g.mu.Lock()
	defer g.mu.Unlock()
	d, found := g.st.Devices[id]
	cert := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw}))
	if !found || d.Disabled || (d.LAN && !g.localLocked(c.RemoteAddr().String())) || (cert != d.Cert && cert != d.PendingCert) {
		return ""
	}
	g.sessions[c] = id
	return id
}
func (g *Gate) Detach(c net.Conn) { g.mu.Lock(); delete(g.sessions, c); g.mu.Unlock() }
func (g *Gate) Token(id string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	d := g.st.Devices[id]
	if d.Disabled {
		return ""
	}
	return d.Token
}
func (g *Gate) Publish(id, name, kind, key string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	d, found := g.st.Devices[id]
	owner, _, _ := strings.Cut(name, ".")
	_, ch, ok := g.st.resolve(name)
	return found && !d.Disabled && ok && kind == ch.kind && owner == id && key != "" && ch.secret == key
}
