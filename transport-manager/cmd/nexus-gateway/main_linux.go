//go:build linux

// Command nexus-gateway runs the multi-session NEVERDARK NEXUS CONNECT-IP gateway.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/apernet/quic-go/http3"
	"github.com/otsi/neverdark/transport-manager/nexus/connectip"
	"github.com/otsi/neverdark/transport-manager/nexus/gateway"
)

func main() {
	listen := flag.String("listen", ":443", "UDP listen address for HTTP/3 QUIC")
	tcpListen := flag.String("tcp-listen", ":443", "TCP listen address for HTTP/2 fallback (empty disables)")
	tunName := flag.String("tun", "nexus0", "TUN interface name")
	poolCIDR := flag.String("pool", "198.51.100.0/24", "Client tunnel IPv4 CIDR pool")
	certPath := flag.String("cert", "", "Gateway TLS certificate PEM path")
	keyPath := flag.String("key", "", "Gateway TLS private key PEM path")
	deviceCAPath := flag.String("device-ca", "", "Device CA PEM path")
	revocationsURL := flag.String("revocations-url", "", "Control-plane revocation poll URL")
	revocationPoll := flag.Duration("revocation-poll", 15*time.Second, "Revocation poll interval")
	queueDepth := flag.Int("queue-depth", 256, "Per-session bounded downlink queue depth")
	drainGrace := flag.Duration("drain-grace", 5*time.Second, "Graceful drain timeout on shutdown")
	statusAddr := flag.String("status-addr", "127.0.0.1:9484", "Loopback status JSON listen address (empty disables)")
	flag.Parse()

	if *certPath == "" || *keyPath == "" || *deviceCAPath == "" {
		log.Fatal("nexus-gateway requires -cert, -key, and -device-ca")
	}

	prefix, err := netip.ParsePrefix(*poolCIDR)
	if err != nil {
		log.Fatalf("invalid -pool CIDR: %v", err)
	}
	pool, err := gateway.NewIPPool(prefix)
	if err != nil {
		log.Fatalf("init IP pool: %v", err)
	}

	certificate, err := tls.LoadX509KeyPair(*certPath, *keyPath)
	if err != nil {
		log.Fatalf("load gateway keypair: %v", err)
	}
	caPEM, err := os.ReadFile(*deviceCAPath)
	if err != nil {
		log.Fatalf("read device CA: %v", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		log.Fatal("device CA PEM contained no valid certificates")
	}

	dev, err := connectip.OpenTUN(*tunName)
	if err != nil {
		log.Fatalf("open TUN %s: %v", *tunName, err)
	}
	defer dev.Close()

	revList := gateway.NewRevocationList(60*time.Second, nil)
	router, err := gateway.NewRouter(gateway.Config{
		Device:     dev,
		Pool:       pool,
		Revocation: revList,
		QueueDepth: *queueDepth,
	})
	if err != nil {
		log.Fatalf("init gateway router: %v", err)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	if *revocationsURL != "" {
		go gateway.PollHTTP(ctx, *revocationsURL, *revocationPoll, nil, revList)
	}

	go func() {
		if err := router.RunTUNReader(ctx); err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("TUN reader stopped: %v", err)
			cancel()
		}
	}()

	var statusSrv *http.Server
	if *statusAddr != "" {
		mux := http.NewServeMux()
		mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
			snap := router.Snapshot()
			w.Header().Set("Content-Type", "application/json")
			if snap.Draining {
				w.WriteHeader(http.StatusServiceUnavailable)
			}
			_ = json.NewEncoder(w).Encode(snap)
		})
		statusSrv = &http.Server{Addr: *statusAddr, Handler: mux}
		go func() {
			if err := statusSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Printf("status server error: %v", err)
			}
		}()
	}

	server := &http3.Server{
		Addr:            *listen,
		EnableDatagrams: true,
		TLSConfig: connectip.TLSConfig(&tls.Config{
			Certificates: []tls.Certificate{certificate},
			ClientCAs:    roots,
			ClientAuth:   tls.RequireAndVerifyClientCert,
		}),
		Handler: connectip.HandlerWithContext(router.AuthorizeRequest, router.ServeTunnel),
	}

	var h2Server *http.Server
	if *tcpListen != "" {
		h2Server = &http.Server{
			Addr: *tcpListen,
			TLSConfig: connectip.HTTP2TLSConfig(&tls.Config{
				Certificates: []tls.Certificate{certificate},
				ClientCAs:    roots,
				ClientAuth:   tls.RequireAndVerifyClientCert,
			}),
			Handler: connectip.HTTP2HandlerWithContext(router.AuthorizeRequest, router.ServeTunnel),
		}
		go func() {
			log.Printf("nexus-gateway HTTP/2 fallback listening on tcp %s", *tcpListen)
			if err := h2Server.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Printf("HTTP/2 fallback server error: %v", err)
			}
		}()
	}

	go func() {
		<-ctx.Done()
		router.Drain(context.Background(), "shutdown", *drainGrace)
		_ = server.Close()
		if h2Server != nil {
			_ = h2Server.Close()
		}
		if statusSrv != nil {
			_ = statusSrv.Close()
		}
	}()

	log.Printf("nexus-gateway listening on %s (tun=%s pool=%s gw=%s cap=%d)",
		*listen, *tunName, prefix.String(), pool.GatewayAddr().String(), pool.Capacity())
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
