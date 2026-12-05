//go:build nexus_http2_lab && http2legacy

package connectip

import (
	"bytes"
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHTTP2FallbackCarriesPacket(t *testing.T) {
	gateway, device := testTLS(t)
	server := httptest.NewUnstartedServer(HTTP2Handler(func(*http.Request) bool { return true }, func(ctx context.Context, tunnel *Tunnel) {
		p, err := tunnel.ReceivePacket(ctx)
		if err == nil {
			_ = tunnel.SendPacket(p)
		}
	}))
	server.EnableHTTP2 = true
	server.TLS = HTTP2TLSConfig(gateway)
	server.StartTLS()
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := DialLabLadder(ctx, server.Listener.Addr().String(), device, 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if client.Carrier != "h2" {
		t.Fatal("TCP-only gateway did not select fallback")
	}
	p := []byte{0x45, 0, 0, 20, 0, 0, 0, 0, 64, 59, 0, 0, 192, 0, 2, 1, 192, 0, 2, 2}
	if err := client.SendPacket(p); err != nil {
		t.Fatal(err)
	}
	got, err := client.ReceivePacket(ctx)
	if err != nil || !bytes.Equal(got, p) {
		t.Fatalf("packet = %x, %v", got, err)
	}
}

func TestHTTP2ConfigDisallowsClassicalFallback(t *testing.T) {
	c := HTTP2TLSConfig(&tls.Config{CurvePreferences: []tls.CurveID{tls.X25519}})
	if len(c.CurvePreferences) != 1 || c.CurvePreferences[0] != tls.X25519MLKEM768 || c.MinVersion != tls.VersionTLS13 {
		t.Fatal("fallback changed the TLS profile")
	}
}
