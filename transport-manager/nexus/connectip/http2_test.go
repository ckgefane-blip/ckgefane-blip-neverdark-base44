package connectip

import (
	"bytes"
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/apernet/quic-go/http3"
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
	dialCtx, stopDial := context.WithTimeout(ctx, 2*time.Second)
	client, err := DialLadder(dialCtx, server.Listener.Addr().String(), device, 50*time.Millisecond)
	stopDial()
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

func TestLadderPrefersHTTP3WhenBothListen(t *testing.T) {
	gateway, device := testTLS(t)
	echo := func(ctx context.Context, tunnel *Tunnel) {
		p, err := tunnel.ReceivePacket(ctx)
		if err == nil {
			_ = tunnel.SendPacket(p)
		}
	}

	udpConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer udpConn.Close()
	port := udpConn.LocalAddr().(*net.UDPAddr).Port

	h3Srv := &http3.Server{
		EnableDatagrams: true,
		TLSConfig:       TLSConfig(gateway),
		Handler:         Handler(func(*http.Request) bool { return true }, echo),
	}
	go func() { _ = h3Srv.Serve(udpConn) }()
	defer h3Srv.Close()

	tcpLn, err := tls.Listen("tcp", udpConn.LocalAddr().String(), HTTP2TLSConfig(gateway))
	if err != nil {
		t.Fatal(err)
	}
	defer tcpLn.Close()
	h2Srv := &http.Server{Handler: HTTP2Handler(func(*http.Request) bool { return true }, echo)}
	go func() { _ = h2Srv.Serve(tcpLn) }()
	defer h2Srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := DialLadder(ctx, net.JoinHostPort("127.0.0.1", itoa(port)), device, 150*time.Millisecond)
	if err != nil {
		t.Fatalf("DialLadder: %v", err)
	}
	defer conn.Close()
	if conn.Carrier != "h3" {
		t.Fatalf("expected h3 when UDP+TCP both listen, got %q", conn.Carrier)
	}
	p := []byte{0x45, 0, 0, 20, 0, 0, 0, 0, 64, 59, 0, 0, 192, 0, 2, 1, 192, 0, 2, 2}
	if err := conn.SendPacket(p); err != nil {
		t.Fatal(err)
	}
	got, err := conn.ReceivePacket(ctx)
	if err != nil || !bytes.Equal(got, p) {
		t.Fatalf("packet = %x, %v", got, err)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
