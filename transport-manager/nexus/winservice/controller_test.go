package winservice

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/apernet/quic-go/http3"
	"github.com/otsi/neverdark/transport-manager/nexus/connectip"
)

type fakeAdapter struct {
	done chan struct{}
}

func (f *fakeAdapter) ReadPacket(ctx context.Context, _ []byte) (int, error) {
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-f.done:
		return 0, errors.New("closed")
	}
}
func (f *fakeAdapter) WritePacket(context.Context, []byte) error { return nil }
func (f *fakeAdapter) Close() error {
	select {
	case <-f.done:
	default:
		close(f.done)
	}
	return nil
}

type fakeBackend struct {
	egressErr   error
	rolledBack  bool
	appliedKill bool
}

func (b *fakeBackend) OpenAdapter(string, int) (PacketReadWriteCloser, error) {
	return &fakeAdapter{done: make(chan struct{})}, nil
}

func (b *fakeBackend) ApplyPolicy(_ string, _, _ netip.Addr, _ string, kill bool) (func() error, error) {
	b.appliedKill = kill
	return func() error { b.rolledBack = true; return nil }, nil
}

func (b *fakeBackend) VerifyEgress(_ context.Context, expected string) (string, error) {
	if b.egressErr != nil {
		return "", b.egressErr
	}
	if expected != "" {
		return expected, nil
	}
	return "178.128.41.48", nil
}

func makeWinTestCerts(t *testing.T) (caPEM, srvCertPEM, srvKeyPEM, devCertPEM, devKeyPEM string) {
	t.Helper()
	caPub, caPriv, _ := ed25519.GenerateKey(rand.Reader)
	caTmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "ca"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, _ := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, caPub, caPriv)
	caCert, _ := x509.ParseCertificate(caDER)

	mk := func(cn string, ip net.IP, eku x509.ExtKeyUsage) (string, string) {
		pub, priv, _ := ed25519.GenerateKey(rand.Reader)
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: cn}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{eku}}
		if ip != nil {
			tmpl.IPAddresses = []net.IP{ip}
		}
		der, _ := x509.CreateCertificate(rand.Reader, tmpl, caCert, pub, caPriv)
		kd, _ := x509.MarshalPKCS8PrivateKey(priv)
		return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kd}))
	}
	sc, sk := mk("127.0.0.1", net.ParseIP("127.0.0.1"), x509.ExtKeyUsageServerAuth)
	dc, dk := mk("dev", nil, x509.ExtKeyUsageClientAuth)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})), sc, sk, dc, dk
}

func TestControllerFeatureFlagVerifyAndRollback(t *testing.T) {
	// 1. Disabled by default -> refuses Connect.
	disabled := NewController(false, "tok", &fakeBackend{})
	if err := disabled.Connect(context.Background(), ConnectRequest{}); err == nil {
		t.Fatal("expected disabled controller to reject Connect")
	}

	caPEM, sc, sk, dc, dk := makeWinTestCerts(t)
	srvCert, _ := tls.X509KeyPair([]byte(sc), []byte(sk))
	caBlk, _ := pem.Decode([]byte(caPEM))
	caCert, _ := x509.ParseCertificate(caBlk.Bytes)
	roots := x509.NewCertPool()
	roots.AddCert(caCert)

	udpConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer udpConn.Close()
	srv := &http3.Server{
		EnableDatagrams: true,
		TLSConfig:       connectip.TLSConfig(&tls.Config{Certificates: []tls.Certificate{srvCert}, ClientCAs: roots, ClientAuth: tls.RequireAndVerifyClientCert}),
		Handler:         connectip.Handler(func(*http.Request) bool { return true }, func(ctx context.Context, _ *connectip.Tunnel) { <-ctx.Done() }),
	}
	go func() { _ = srv.Serve(udpConn) }()
	defer srv.Close()

	// 2. Egress verification failure must rollback and NOT reach Connected.
	fbFail := &fakeBackend{egressErr: errors.New("timeout")}
	cFail := NewController(true, "tok", fbFail)
	req := ConnectRequest{
		Gateway:        udpConn.LocalAddr().String(),
		GatewayCAPEM:   caPEM,
		DeviceCertPEM:  dc,
		DeviceKeyPEM:   dk,
		AssignedIP:     "198.51.100.2",
		KillSwitch:     true,
		ExpectedEgress: "178.128.41.48",
	}
	if err := cFail.Connect(context.Background(), req); err == nil {
		t.Fatal("expected Connect to fail when VerifyEgress fails")
	}
	if !fbFail.rolledBack || cFail.Status().State == StateConnected {
		t.Fatalf("expected rollback and non-Connected state, got %+v", cFail.Status())
	}

	// 3. Valid IPC auth + verified egress -> Connected, then Disconnect rolls back.
	fbOK := &fakeBackend{}
	cOK := NewController(true, "tok", fbOK)
	h := cOK.Handler()

	unauthReq := httptest.NewRequest(http.MethodGet, "/status", nil)
	unauthRec := httptest.NewRecorder()
	h.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", unauthRec.Code)
	}

	body, _ := json.Marshal(req)
	connReq := httptest.NewRequest(http.MethodPost, "/connect", bytes.NewReader(body))
	connReq.Header.Set("X-Nexus-Token", "tok")
	connRec := httptest.NewRecorder()
	h.ServeHTTP(connRec, connReq)
	if connRec.Code != http.StatusOK || cOK.Status().State != StateConnected || !fbOK.appliedKill {
		t.Fatalf("expected Connected with killSwitch, code=%d status=%+v", connRec.Code, cOK.Status())
	}

	discReq := httptest.NewRequest(http.MethodPost, "/disconnect", nil)
	discReq.Header.Set("X-Nexus-Token", "tok")
	discRec := httptest.NewRecorder()
	h.ServeHTTP(discRec, discReq)
	if !fbOK.rolledBack || cOK.Status().State != StateDisconnected {
		t.Fatalf("expected rollback on disconnect, status=%+v", cOK.Status())
	}
}
