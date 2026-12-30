package lan

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"maps"
	"path/filepath"
	"time"

	"github.com/fatedier/frp/pkg/msg"
)

func deviceLeaf(cert string) *x509.Certificate {
	b, _ := pem.Decode([]byte(cert))
	if b == nil || b.Type != "CERTIFICATE" {
		return nil
	}
	leaf, _ := x509.ParseCertificate(b.Bytes)
	return leaf
}

func certificateExpiry(cert string) int64 {
	if leaf := deviceLeaf(cert); leaf != nil {
		return leaf.NotAfter.Unix()
	}
	return 0
}

// Persist both pins before sending the new leaf. After a lost ACK either
// certificate can reconnect, even if the hub has restarted in the meantime.
func (g *Gate) saveRenewalLocked(id string, d Device) bool {
	next := g.st
	next.Devices = maps.Clone(next.Devices)
	next.Devices[id] = d
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil || atomicSave(filepath.Join(g.dir, "policy.json"), raw) != nil {
		g.renewErrors[id] = "服务端保存证书失败，将重试"
		return false
	}
	g.st = next
	delete(g.renewErrors, id)
	return true
}

func (g *Gate) offerRenewalLocked(id string, cfg *msg.ManagedConfig) {
	d, ok := g.st.Devices[id]
	if !ok || d.Disabled {
		return
	}
	if d.PendingCert != "" {
		cfg.RenewCert = d.PendingCert
		return
	}
	leaf := deviceLeaf(d.Cert)
	if leaf == nil || leaf.Subject.CommonName != id {
		g.renewErrors[id] = "设备证书无效"
		return
	}
	if time.Until(leaf.NotAfter) > 30*24*time.Hour {
		return
	}
	cert, err := signIdentity(&g.ca, id, false, leaf.PublicKey, nil)
	if err != nil {
		g.renewErrors[id] = "签发证书失败，将重试"
		return
	}
	d.PendingCert = cert
	if g.saveRenewalLocked(id, d) {
		cfg.RenewCert = cert
	}
}

func (g *Gate) confirmRenewalLocked(id string, r *msg.ManagedReport) {
	d := g.st.Devices[id]
	if d.Disabled || d.PendingCert == "" {
		return
	}
	if r.RenewError {
		g.renewErrors[id] = "客户端更新证书失败，将重试"
		return
	}
	leaf := deviceLeaf(d.PendingCert)
	if leaf == nil || leaf.SerialNumber.Text(16) != r.Renewed {
		return
	}
	d.Cert, d.PendingCert = d.PendingCert, ""
	g.saveRenewalLocked(id, d)
}
