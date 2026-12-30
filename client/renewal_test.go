package client

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/pkg/msg"
	"github.com/stretchr/testify/require"
)

func TestManagedRenewal(t *testing.T) {
	dir := t.TempDir()
	common := &v1.ClientCommonConfig{User: "phone", Metadatas: map[string]string{msg.MetaManaged: "1"}}
	opts := &common.Transport.TLS
	opts.Enable = new(true)
	opts.CertFile = filepath.Join(dir, "client.crt")
	opts.KeyFile = filepath.Join(dir, "client.key")
	opts.TrustedCaFile = filepath.Join(dir, "ca.crt")
	key := func() *ecdsa.PrivateKey {
		k, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		require.NoError(t, e)
		return k
	}
	ca, k := key(), key()
	now := time.Now()
	root := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "ca"}, NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(2, 0, 0), BasicConstraintsValid: true, IsCA: true, KeyUsage: x509.KeyUsageCertSign}
	sign := func(c *x509.Certificate, pub, issuer *ecdsa.PrivateKey) string {
		der, e := x509.CreateCertificate(rand.Reader, c, root, &pub.PublicKey, issuer)
		require.NoError(t, e)
		return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	}
	write := func(path, s string) { require.NoError(t, os.WriteFile(path, []byte(s), 0600)) }
	write(opts.TrustedCaFile, sign(root, ca, ca))
	raw, e := x509.MarshalPKCS8PrivateKey(k)
	require.NoError(t, e)
	write(opts.KeyFile, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw})))
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "phone"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	old := sign(leaf, k, ca)
	write(opts.CertFile, old)
	leaf.SerialNumber = big.NewInt(171)
	leaf.NotAfter = now.AddDate(1, 0, 0)
	next := sign(leaf, k, ca)
	c := &defaultConnectorImpl{cfg: common}
	ctl := &Control{sessionCtx: &SessionContext{Common: common, Connector: newMessageConnector(c, "", 0)}}
	_, e = c.tlsConfig()
	require.NoError(t, e)
	leaf.Subject.CommonName = "other"
	other := sign(leaf, k, ca)
	leaf.Subject.CommonName = "phone"
	for _, bad := range []string{"bad", next + old, sign(leaf, key(), ca), sign(leaf, k, key()), other} {
		serial, failed := ctl.renewManaged(bad)
		require.True(t, failed)
		require.Empty(t, serial)
	}
	check := func(expected string) {
		b, e := os.ReadFile(opts.CertFile)
		require.NoError(t, e)
		require.Equal(t, expected, string(b))
	}
	check(old)
	for range 2 {
		serial, failed := ctl.renewManaged(next)
		require.False(t, failed)
		require.Equal(t, "ab", serial)
		check(next)
	}
	cached, e := c.tlsConfig()
	require.NoError(t, e)
	require.Equal(t, "ab", cached.Certificates[0].Leaf.SerialNumber.Text(16))
	_, failed := ctl.renewManaged(old)
	require.True(t, failed)
	check(next)
}
func TestRenewalCapability(t *testing.T) {
	cfg := &v1.ClientCommonConfig{Metadatas: map[string]string{msg.MetaManaged: "1"}}
	advertised := loginCommon(cfg)
	require.Equal(t, "1", advertised.Metadatas["perm_report"])
	require.NotContains(t, cfg.Metadatas, "perm_report")
	delete(cfg.Metadatas, msg.MetaManaged)
	require.Same(t, cfg, loginCommon(cfg))
}
