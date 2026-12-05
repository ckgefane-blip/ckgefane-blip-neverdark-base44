//go:build linux

// nexus-lab-gateway runs one authorized lab session over a dedicated TUN.
package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"flag"
	"log"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"

	"github.com/apernet/quic-go/http3"
	"github.com/otsi/neverdark/transport-manager/nexus/connectip"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:4433", "QUIC listen address")
	name := flag.String("tun", "nexus-lab", "dedicated Linux TUN interface")
	certPath := flag.String("cert", "", "gateway certificate PEM")
	keyPath := flag.String("key", "", "gateway private key PEM")
	caPath := flag.String("device-ca", "", "device trust CA PEM")
	fingerprint := flag.String("device-sha256", "", "authorized device certificate SHA-256 fingerprint")
	addresses := flag.String("device-addresses", "", "comma-separated device addresses, each /32 or /128")
	flag.Parse()
	match, err := hex.DecodeString(*fingerprint)
	if err != nil || len(match) != sha256.Size || *addresses == "" {
		log.Fatal("device certificate fingerprint and addresses are required")
	}
	var prefixes []netip.Prefix
	for _, val := range strings.Split(*addresses, ",") {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(val))
		if err != nil || prefix.Addr().Is4In6() || prefix.Bits() != prefix.Addr().BitLen() {
			log.Fatal("device addresses must use /32 or /128")
		}
		prefixes = append(prefixes, prefix)
	}
	certificate, err := tls.LoadX509KeyPair(*certPath, *keyPath)
	if err != nil {
		log.Fatal(err)
	}
	ca, err := os.ReadFile(*caPath)
	if err != nil {
		log.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		log.Fatal("invalid device trust CA")
	}
	dev, err := connectip.OpenTUN(*name)
	if err != nil {
		log.Fatal(err)
	}
	defer dev.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	var occupied atomic.Bool
	server := &http3.Server{
		Addr:            *listen,
		EnableDatagrams: true,
		TLSConfig:       connectip.TLSConfig(&tls.Config{Certificates: []tls.Certificate{certificate}, ClientCAs: roots, ClientAuth: tls.RequireAndVerifyClientCert}),
		Handler: connectip.Handler(func(req *http.Request) bool {
			got := sha256.Sum256(req.TLS.PeerCertificates[0].Raw)
			return got == [sha256.Size]byte(match) && occupied.CompareAndSwap(false, true)
		}, func(req context.Context, tunnel *connectip.Tunnel) {
			defer occupied.Store(false)
			session, stop := context.WithCancel(req)
			defer stop()
			shutdown := context.AfterFunc(ctx, stop)
			defer shutdown()
			if err := connectip.Bridge(session, tunnel, dev, prefixes, true); err != nil && !errors.Is(err, context.Canceled) {
				log.Printf("NEXUS lab session ended: %v", err)
			}
		}),
	}
	go func() { <-ctx.Done(); _ = server.Close() }()
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
