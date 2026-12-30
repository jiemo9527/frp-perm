// lanfrps runs an independent, default-deny instance. Does not read an existing frps.toml.
package main

import (
	"context"
	"crypto/tls"
	"flag"
	v1 "github.com/fatedier/frp/pkg/config/v1"
	"github.com/fatedier/frp/server"
	"github.com/fatedier/frp/server/lan"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	admin := flag.String("admin", "127.0.0.1:7601", "management IPv4:port (HTTPS outside loopback)")
	network := flag.String("lan", "10.85.40.0/24", "trusted IPv4 LAN")
	dir := flag.String("data", "./lan-data", "private persistent directory")
	addr := flag.String("bind", "127.0.0.1", "FRP listening IPv4")
	endpoint := flag.String("endpoint", "", "FRP hostname to include in profiles")
	port := flag.Int("port", 6001, "FRP TCP port")
	flag.Parse()
	a, err := netip.ParseAddrPort(*admin)
	if err != nil || !a.Addr().Is4() || a.Port() == 0 {
		log.Fatal("invalid admin IPv4:port")
	}
	g, err := lan.Open(*dir, *network)
	if err != nil {
		log.Fatal(err)
	}
	if !g.CanBind(*admin) {
		log.Fatal("admin must be loopback or in LAN")
	}
	ip, err := netip.ParseAddr(*addr)
	if err != nil || !ip.Is4() || !g.CanBind(net.JoinHostPort(*addr, "1")) || *port < 1 || *port > 65535 {
		log.Fatal("bind a specific local IPv4 and valid port")
	}
	if *endpoint == "" {
		*endpoint = *addr
	}
	listener, err := net.Listen("tcp4", *admin)
	if err != nil {
		log.Fatal(err)
	}
	defer listener.Close()
	key, err := g.AdminKey()
	if err != nil {
		log.Fatal(err)
	}
	cert, priv, ca, err := g.ServerKeys(a.Addr().String())
	if err != nil {
		log.Fatal(err)
	}
	cfg := &v1.ServerConfig{BindAddr: *addr, BindPort: *port}
	cfg.Transport.TLS.CertFile = cert
	cfg.Transport.TLS.KeyFile = priv
	cfg.Transport.TLS.TrustedCaFile = ca
	if err = cfg.Complete(); err != nil {
		log.Fatal(err)
	}
	hub, err := server.NewLANService(cfg, g)
	if err != nil {
		log.Fatal(err)
	}
	h := http.Server{Handler: g.Handler(*admin, key, *endpoint, *port), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 120 * time.Second, IdleTimeout: 45 * time.Second, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); g.Monitor(ctx) }()
	go hub.Run(ctx)
	go func() { <-ctx.Done(); _ = h.Close() }()
	if a.Addr().IsLoopback() {
		log.Printf("Admin: http://%s", *admin)
		err = h.Serve(listener)
	} else {
		log.Printf("Admin: https://%s", *admin)
		err = h.ServeTLS(listener, cert, priv)
	}
	cancel()
	<-done
	if err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
