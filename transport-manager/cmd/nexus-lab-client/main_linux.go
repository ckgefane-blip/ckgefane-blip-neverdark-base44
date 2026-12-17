//go:build linux

// nexus-lab-client connects an isolated Linux TUN to an authorized lab gateway.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"log"
	"net/netip"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/otsi/neverdark/transport-manager/nexus/connectip"
)

func main() {
	gateway := flag.String("gateway", "", "gateway host and port")
	name := flag.String("tun", "nexus-lab", "dedicated Linux TUN interface")
	certPath := flag.String("cert", "", "device certificate PEM")
	keyPath := flag.String("key", "", "device private key PEM")
	caPath := flag.String("gateway-ca", "", "gateway trust CA PEM")
	addresses := flag.String("addresses", "", "comma-separated local device addresses, each /32 or /128")
	ladder := flag.Bool("ladder", false, "try HTTP/3 first, fall back to HTTP/2 over TCP")
	flag.Parse()
	var prefixes []netip.Prefix
	for _, value := range strings.Split(*addresses, ",") {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(value))
		if err != nil || prefix.Addr().Is4In6() || prefix.Bits() != prefix.Addr().BitLen() {
			log.Fatal("device addresses must use /32 or /128")
		}
		prefixes = append(prefixes, prefix)
	}
	device, err := tls.LoadX509KeyPair(*certPath, *keyPath)
	if err != nil {
		log.Fatal(err)
	}
	ca, err := os.ReadFile(*caPath)
	if err != nil {
		log.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		log.Fatal("invalid gateway trust CA")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	dialCtx, stop := context.WithTimeout(ctx, 10*time.Second)
	started := time.Now()
	var conn *connectip.Connection
	tlsCfg := &tls.Config{Certificates: []tls.Certificate{device}, RootCAs: roots}
	if *ladder {
		conn, err = connectip.DialLadder(dialCtx, *gateway, tlsCfg, 250*time.Millisecond)
	} else {
		var c *connectip.Client
		c, err = connectip.Dial(dialCtx, *gateway, tlsCfg)
		if err == nil {
			conn = connectip.NewConnection(c.Tunnel, "h3", c)
		}
	}
	stop()
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("CARRIER=%s CONNECT_MS=%d", conn.Carrier, time.Since(started).Milliseconds())
	defer conn.Close()
	dev, err := connectip.OpenTUN(*name)
	if err != nil {
		log.Fatal(err)
	}
	defer dev.Close()
	if err := connectip.Bridge(ctx, conn.Tunnel, dev, prefixes, false); err != nil && !errors.Is(err, context.Canceled) {
		log.Fatal(err)
	}
}
