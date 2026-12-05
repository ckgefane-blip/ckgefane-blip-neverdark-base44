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
	tunnel, err := connectip.Dial(dialCtx, *gateway, &tls.Config{Certificates: []tls.Certificate{device}, RootCAs: roots})
	stop()
	if err != nil {
		log.Fatal(err)
	}
	defer tunnel.Close()
	dev, err := connectip.OpenTUN(*name)
	if err != nil {
		log.Fatal(err)
	}
	defer dev.Close()
	if err := connectip.Bridge(ctx, tunnel.Tunnel, dev, prefixes, false); err != nil && !errors.Is(err, context.Canceled) {
		log.Fatal(err)
	}
}
