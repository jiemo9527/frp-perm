package client

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// The existing local key and pinned CA are the only sources of trust. Accept
// one canonical PEM leaf, never arbitrary extra data or a replacement key.
func (ctl *Control) renewManaged(cert string) (string, bool) {
	if cert == "" {
		return "", false
	}
	common := ctl.sessionCtx.Common
	cfg := common.Transport.TLS
	if !isManaged(common) || cfg.Enable == nil || !*cfg.Enable || len(cert) > 16384 {
		return "", true
	}
	block, _ := pem.Decode([]byte(cert))
	if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 || string(pem.EncodeToMemory(block)) != cert {
		return "", true
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil || leaf.IsCA || leaf.Subject.CommonName != common.User {
		return "", true
	}
	ca, err := os.ReadFile(cfg.TrustedCaFile)
	roots := x509.NewCertPool()
	if err != nil || !roots.AppendCertsFromPEM(ca) {
		return "", true
	}
	if _, err = leaf.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		return "", true
	}
	key, err := os.ReadFile(cfg.KeyFile)
	if err != nil {
		return "", true
	}
	if _, err = tls.X509KeyPair([]byte(cert), key); err != nil {
		return "", true
	}
	current, err := tls.LoadX509KeyPair(cfg.CertFile, cfg.KeyFile)
	if err != nil {
		return "", true
	}
	old, err := x509.ParseCertificate(current.Certificate[0])
	if err != nil || old.Subject.CommonName != common.User {
		return "", true
	}
	if !old.Equal(leaf) {
		if !leaf.NotAfter.After(old.NotAfter) || replaceLeaf(cfg.CertFile, []byte(cert)) != nil {
			return "", true
		}
		// Non-multiplexed work connections must not keep presenting the old pin.
		if mc, ok := ctl.sessionCtx.Connector.(*messageConnector); ok {
			if c, ok := mc.connector.(*defaultConnectorImpl); ok {
				c.tlsMu.Lock()
				c.cachedTLSConfig = nil
				c.tlsMu.Unlock()
			}
		}
	}
	// Sync the directory entry before ACK, including retries after a failed
	// sync. Windows does not support syncing an open directory this way.
	if runtime.GOOS != "windows" {
		dir, err := os.Open(filepath.Dir(cfg.CertFile))
		if err != nil {
			return "", true
		}
		err = dir.Sync()
		_ = dir.Close()
		if err != nil {
			return "", true
		}
	}
	if runtime.GOOS == "android" && os.Getenv("FRP_WADB_PARENT") == "1" && !vaultConfirmed(cfg.CertFile, cert) {
		return "", true
	}
	return leaf.SerialNumber.Text(16), false
}

func replaceLeaf(path string, data []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".renew-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

// Android's session files are disposable. The parent mirrors the public leaf
// to this receipt only after reading back the encrypted profile. Stdin is
// reserved for parent-death detection. A delayed receipt is safe to retry.
func vaultConfirmed(path, cert string) bool {
	fmt.Println("managed certificate: persist")
	for range 30 {
		if b, err := os.ReadFile(path + ".saved"); err == nil && bytes.Equal(b, []byte(cert)) {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}
