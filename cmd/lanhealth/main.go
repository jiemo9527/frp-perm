// Container liveness: require a verified LAN certificate and the unauthenticated API denial.
package main

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"os"
	"time"
)

func main() {
	if len(os.Args) != 2 {
		os.Exit(2)
	}
	b, err := os.ReadFile("/data/ca.crt")
	p := x509.NewCertPool()
	if err != nil || !p.AppendCertsFromPEM(b) {
		os.Exit(2)
	}
	c := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: p, MinVersion: tls.VersionTLS12}}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := c.Get("https://" + os.Args[1] + "/api/state")
	if err != nil {
		os.Exit(1)
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusUnauthorized {
		os.Exit(1)
	}
}
