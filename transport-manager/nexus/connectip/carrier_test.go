package connectip

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"net/http"
	"testing"
	"time"

	quic "github.com/apernet/quic-go"
	"github.com/apernet/quic-go/http3"
)

func TestHTTP3ConnectIPCarriesIPv4AndIPv6(t *testing.T) {
	gateway, device := testTLS(t)
	listener, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	server := &http3.Server{
		TLSConfig:       TLSConfig(gateway),
		EnableDatagrams: true,
		Handler: Handler(func(r *http.Request) bool {
			return r.TLS.PeerCertificates[0].Subject.CommonName == "nexus-device"
		}, func(ctx context.Context, tunnel *Tunnel) {
			for range 2 {
				packet, err := tunnel.ReceivePacket(ctx)
				if err != nil {
					return
				}
				if err := tunnel.SendPacket(packet); err != nil {
					return
				}
			}
		}),
	}
	defer server.Close()
	tr := &quic.Transport{Conn: listener, ConnectionIDLength: 8}
	defer tr.Close()
	ql, err := tr.Listen(TLSConfig(gateway), &quic.Config{EnableDatagrams: true})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.ServeListener(ql) }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	socket, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	client, err := DialOnSocket(ctx, listener.LocalAddr().String(), device, socket, listener.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if got := client.conn.ConnectionState().TLS.CurveID; got != tls.X25519MLKEM768 {
		t.Fatalf("negotiated key exchange = %v", got)
	}
	ipv4 := []byte{0x45, 0, 0, 20, 0, 0, 0, 0, 64, 59, 0x2a, 0x79, 192, 0, 2, 1, 192, 0, 2, 2}
	ipv6 := make([]byte, 40)
	ipv6[0], ipv6[6], ipv6[7] = 0x60, 59, 64
	copy(ipv6[8:24], net.ParseIP("2001:db8::1").To16())
	copy(ipv6[24:], net.ParseIP("2001:db8::2").To16())
	second, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	for i, packet := range [][]byte{ipv4, ipv6} {
		if i == 1 {
			standby, err := client.PreparePath(ctx, second)
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() { _ = client.Close(); _ = standby.Close() })
			if err := standby.Switch(); err != nil {
				t.Fatal(err)
			}
		}
		if err := client.SendPacket(packet); err != nil {
			t.Fatal(err)
		}
		received, err := client.ReceivePacket(ctx)
		if err != nil || !bytes.Equal(received, packet) {
			t.Fatalf("packet mismatch: %x, %v", received, err)
		}
	}
	if err := client.SendPacket([]byte{0x45, 0, 0, 2}); err != ErrPacket {
		t.Fatalf("truncated packet: %v", err)
	}
	deny := &http3.Server{TLSConfig: TLSConfig(gateway), EnableDatagrams: true, Handler: Handler(func(*http.Request) bool { return false }, nil)}
	blocked, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer blocked.Close()
	defer deny.Close()
	go func() { _ = deny.Serve(blocked) }()
	if c, err := Dial(ctx, blocked.LocalAddr().String(), device); err == nil {
		c.Close()
		t.Fatal("gateway admitted an unauthorized device")
	}
}

func testTLS(t *testing.T) (*tls.Config, *tls.Config) {
	t.Helper()
	now := time.Now()
	caPublic, caKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "nexus-test-ca"}, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	signedCA, err := x509.CreateCertificate(rand.Reader, ca, ca, caPublic, caKey)
	if err != nil {
		t.Fatal(err)
	}
	root, err := x509.ParseCertificate(signedCA)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(root)
	leaf := func(serial int64, name string, usage x509.ExtKeyUsage) tls.Certificate {
		t.Helper()
		public, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		template := &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: name}, NotBefore: ca.NotBefore, NotAfter: ca.NotAfter, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{usage}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}}
		signed, err := x509.CreateCertificate(rand.Reader, template, root, public, caKey)
		if err != nil {
			t.Fatal(err)
		}
		return tls.Certificate{Certificate: [][]byte{signed}, PrivateKey: key}
	}
	gateway := &tls.Config{Certificates: []tls.Certificate{leaf(2, "nexus-gateway", x509.ExtKeyUsageServerAuth)}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: roots}
	device := &tls.Config{Certificates: []tls.Certificate{leaf(3, "nexus-device", x509.ExtKeyUsageClientAuth)}, RootCAs: roots}
	return gateway, device
}
