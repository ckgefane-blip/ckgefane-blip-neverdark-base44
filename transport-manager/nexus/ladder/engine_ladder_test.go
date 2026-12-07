package ladder

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/otsi/neverdark/transport-manager/nexus/connectip"
)

func makeLadderTestTLS(t *testing.T) (gwCfg, devCfg *tls.Config) {
	t.Helper()
	caPub, caPriv, _ := ed25519.GenerateKey(rand.Reader)
	caTmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "ca"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, _ := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, caPub, caPriv)
	caCert, _ := x509.ParseCertificate(caDER)
	pool := x509.NewCertPool()
	pool.AddCert(caCert)

	mk := func(cn string, eku x509.ExtKeyUsage) tls.Certificate {
		pub, priv, _ := ed25519.GenerateKey(rand.Reader)
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: cn}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{eku}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, DNSNames: []string{"localhost"}}
		der, _ := x509.CreateCertificate(rand.Reader, tmpl, caCert, pub, caPriv)
		return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}
	}
	return &tls.Config{Certificates: []tls.Certificate{mk("localhost", x509.ExtKeyUsageServerAuth)}, ClientCAs: pool, ClientAuth: tls.RequireAndVerifyClientCert},
		&tls.Config{Certificates: []tls.Certificate{mk("dev", x509.ExtKeyUsageClientAuth)}, RootCAs: pool, ServerName: "localhost"}
}

type stubXrayEngine struct {
	called int
}

func (s *stubXrayEngine) ID() EngineID { return EngineXray }
func (s *stubXrayEngine) Dial(context.Context, string, *tls.Config) (EngineSession, error) {
	s.called++
	return &nexusSession{id: EngineXray, carrier: "xray", closer: ioNopCloser{}}, nil
}

type ioNopCloser struct{}

func (ioNopCloser) Close() error { return nil }

func TestEngineLadderMemoryAndFallback(t *testing.T) {
	gwTLS, devTLS := makeLadderTestTLS(t)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", connectip.HTTP2TLSConfig(gwTLS))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	srv := &http.Server{Handler: connectip.HTTP2Handler(func(*http.Request) bool { return true }, func(ctx context.Context, _ *connectip.Tunnel) { <-ctx.Done() })}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	memPath := filepath.Join(t.TempDir(), "mem.json")
	mem := NewLocalMemory(memPath)
	xrayStub := &stubXrayEngine{}
	lad := NewEngineLadder(mem, nil, xrayStub)
	defer lad.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	// 1. First connect on hotel-wifi: H3 fails (TCP-only), H2 wins and is remembered.
	sess, err := lad.Connect(ctx, "wifi:hotel", ln.Addr().String(), devTLS, []EngineID{EngineNexusH3, EngineNexusH2, EngineXray})
	if err != nil {
		t.Fatalf("Connect 1 failed: %v", err)
	}
	if sess.Engine() != EngineNexusH2 || !sess.ReducedResilience() {
		t.Fatalf("expected nexus_h2 with reduced resilience, got %s reduced=%v", sess.Engine(), sess.ReducedResilience())
	}

	// Reload memory from disk and verify H2 is now ordered first.
	mem2 := NewLocalMemory(memPath)
	order := mem2.OrderFor("wifi:hotel", []EngineID{EngineNexusH3, EngineNexusH2, EngineXray})
	if order[0] != EngineNexusH2 {
		t.Fatalf("expected persisted order[0]=nexus_h2, got %v", order)
	}

	// 2. Network X-ray classifies this TCP-only server as udp_blocked.
	rep := RunNetworkXRay(ctx, ln.Addr().String(), devTLS)
	if !rep.TCP443Reachable || rep.UDPReachable || rep.Classification != "udp_blocked" {
		t.Fatalf("unexpected X-ray report: %+v", rep)
	}
}

func TestSwitchGuardHysteresisAndDwell(t *testing.T) {
	now := time.Unix(1000, 0)
	g := NewSwitchGuard(30*time.Second, 0.20, 2)
	g.nowFn = func() time.Time { return now }
	g.SetActive("gw-lon")

	// Before dwell elapsed -> denied.
	now = now.Add(10 * time.Second)
	if d := g.Evaluate("gw-fra", 100, 40); d.Allowed || d.Reason != "dwell_time_not_elapsed" {
		t.Fatalf("expected dwell rejection, got %+v", d)
	}

	// Past dwell, but improvement < 20% -> denied.
	now = now.Add(25 * time.Second)
	if d := g.Evaluate("gw-fra", 100, 85); d.Allowed || d.Reason != "below_improvement_threshold" {
		t.Fatalf("expected threshold rejection, got %+v", d)
	}

	// 1st probe with >= 20% improvement -> awaiting_sustained_improvement.
	if d := g.Evaluate("gw-fra", 100, 50); d.Allowed || d.Reason != "awaiting_sustained_improvement" {
		t.Fatalf("expected 1st probe wait, got %+v", d)
	}

	// 2nd consecutive probe -> allowed!
	if d := g.Evaluate("gw-fra", 100, 50); !d.Allowed {
		t.Fatalf("expected switch allowed on 2nd consecutive probe, got %+v", d)
	}
}
