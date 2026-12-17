package gateway

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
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

type memPacketDevice struct {
	inbound  chan []byte
	outbound chan []byte
}

func newMemPacketDevice() *memPacketDevice {
	return &memPacketDevice{
		inbound:  make(chan []byte, 128),
		outbound: make(chan []byte, 128),
	}
}

func (d *memPacketDevice) ReadPacket(ctx context.Context, buf []byte) (int, error) {
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case pkt := <-d.inbound:
		n := copy(buf, pkt)
		return n, nil
	}
}

func (d *memPacketDevice) WritePacket(ctx context.Context, pkt []byte) error {
	cp := append([]byte(nil), pkt...)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case d.outbound <- cp:
		return nil
	}
}

func buildIPv4UDP(src, dst netip.Addr, payload []byte) []byte {
	total := 28 + len(payload)
	pkt := make([]byte, total)
	pkt[0] = 0x45
	binary.BigEndian.PutUint16(pkt[2:4], uint16(total))
	pkt[8] = 64
	pkt[9] = 17
	s4 := src.As4()
	d4 := dst.As4()
	copy(pkt[12:16], s4[:])
	copy(pkt[16:20], d4[:])
	binary.BigEndian.PutUint16(pkt[20:22], 5000)
	binary.BigEndian.PutUint16(pkt[22:24], 53)
	binary.BigEndian.PutUint16(pkt[24:26], uint16(8+len(payload)))
	copy(pkt[28:], payload)
	return pkt
}

type testPKI struct {
	caCert *x509.Certificate
	caKey  ed25519.PrivateKey
	caPool *x509.CertPool
	srvTLS tls.Certificate
}

func newTestPKI(t *testing.T) *testPKI {
	t.Helper()
	caPub, caPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "NEXUS Test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, caPub, caPriv)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(caCert)

	srvPub, srvPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	srvTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "nexus-gw.test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
	}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTmpl, caCert, srvPub, caPriv)
	if err != nil {
		t.Fatal(err)
	}
	return &testPKI{
		caCert: caCert,
		caKey:  caPriv,
		caPool: pool,
		srvTLS: tls.Certificate{Certificate: [][]byte{srvDER}, PrivateKey: srvPriv},
	}
}

func (p *testPKI) issueDevice(t *testing.T, serial int64, notBefore, notAfter time.Time) (tls.Certificate, [32]byte) {
	return p.issueDeviceIP(t, serial, notBefore, notAfter, nil)
}

func (p *testPKI) issueDeviceIP(t *testing.T, serial int64, notBefore, notAfter time.Time, ips []net.IP) (tls.Certificate, [32]byte) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		Subject:      pkix.Name{CommonName: "nexus-device"},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		IPAddresses:  ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, p.caCert, pub, p.caKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv, Leaf: leaf}, sha256.Sum256(der)
}

func startTestGateway(t *testing.T, qd int) (*Router, *memPacketDevice, *testPKI, string, func()) {
	t.Helper()
	pki := newTestPKI(t)
	pool, err := NewIPPool(netip.MustParsePrefix("198.51.100.0/24"))
	if err != nil {
		t.Fatal(err)
	}
	dev := newMemPacketDevice()
	router, err := NewRouter(Config{Device: dev, Pool: pool, QueueDepth: qd})
	if err != nil {
		t.Fatal(err)
	}

	udpConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = router.RunTUNReader(ctx) }()

	srv := &http3.Server{
		EnableDatagrams: true,
		TLSConfig: connectip.TLSConfig(&tls.Config{
			Certificates: []tls.Certificate{pki.srvTLS},
			ClientCAs:    pki.caPool,
			ClientAuth:   tls.RequireAndVerifyClientCert,
		}),
		Handler: connectip.HandlerWithContext(router.AuthorizeRequest, router.ServeTunnel),
	}
	go func() { _ = srv.Serve(udpConn) }()

	cleanup := func() {
		cancel()
		_ = srv.Close()
		_ = udpConn.Close()
	}
	return router, dev, pki, udpConn.LocalAddr().String(), cleanup
}

func TestMultiSessionRoutingAndAntiSpoof(t *testing.T) {
	router, dev, pki, addr, cleanup := startTestGateway(t, 16)
	defer cleanup()

	certA, _ := pki.issueDevice(t, 10, time.Now().Add(-time.Minute), time.Now().Add(time.Hour))
	certB, _ := pki.issueDevice(t, 11, time.Now().Add(-time.Minute), time.Now().Add(time.Hour))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	clientA, err := connectip.Dial(ctx, addr, &tls.Config{
		RootCAs:      pki.caPool,
		Certificates: []tls.Certificate{certA},
		ServerName:   "localhost",
	})
	if err != nil {
		t.Fatalf("dial A: %v", err)
	}
	defer clientA.Close()

	clientB, err := connectip.Dial(ctx, addr, &tls.Config{
		RootCAs:      pki.caPool,
		Certificates: []tls.Certificate{certB},
		ServerName:   "localhost",
	})
	if err != nil {
		t.Fatalf("dial B: %v", err)
	}
	defer clientB.Close()

	snap := router.Snapshot()
	if snap.ActiveSessions != 2 {
		t.Fatalf("expected 2 active sessions, got %d", snap.ActiveSessions)
	}
	ipA := netip.MustParseAddr(snap.Sessions[0].AssignedIP)
	ipB := netip.MustParseAddr(snap.Sessions[1].AssignedIP)
	if snap.Sessions[0].DevicePrefix == snap.Sessions[1].DevicePrefix {
		t.Fatal("expected distinct device prefixes")
	}
	// Map exact assigned IP per device via router.byIP.
	router.mu.RLock()
	for _, s := range router.byID {
		if s.DeviceSHA256 == sha256.Sum256(certA.Certificate[0]) {
			ipA = s.AssignedIP
		} else {
			ipB = s.AssignedIP
		}
	}
	router.mu.RUnlock()
	if ipA == ipB {
		t.Fatalf("devices collided on IP %s", ipA)
	}

	// Uplink: A sends valid packet, B sends valid packet, A sends spoofed packet claiming ipB.
	dst := netip.MustParseAddr("1.1.1.1")
	if err := clientA.SendPacket(buildIPv4UDP(ipA, dst, []byte("from-A"))); err != nil {
		t.Fatal(err)
	}
	if err := clientA.SendPacket(buildIPv4UDP(ipB, dst, []byte("spoofed"))); err != nil {
		t.Fatal(err)
	}
	if err := clientB.SendPacket(buildIPv4UDP(ipB, dst, []byte("from-B"))); err != nil {
		t.Fatal(err)
	}

	seen := map[string]bool{}
	for len(seen) < 2 {
		select {
		case pkt := <-dev.outbound:
			src, _, ok := connectip.PacketAddrs(pkt)
			if !ok {
				t.Fatal("invalid outbound packet")
			}
			payload := string(pkt[28:])
			if payload == "spoofed" {
				t.Fatal("spoofed packet leaked to TUN device")
			}
			seen[src.String()+":"+payload] = true
		case <-ctx.Done():
			t.Fatalf("timed out waiting for uplink packets, seen=%v", seen)
		}
	}

	// Downlink: send packet to ipA and ipB via TUN inbound.
	dev.inbound <- buildIPv4UDP(dst, ipA, []byte("to-A"))
	dev.inbound <- buildIPv4UDP(dst, ipB, []byte("to-B"))

	pktA, err := clientA.ReceivePacket(ctx)
	if err != nil || string(pktA[28:]) != "to-A" {
		t.Fatalf("clientA downlink mismatch: pkt=%v err=%v", pktA, err)
	}
	pktB, err := clientB.ReceivePacket(ctx)
	if err != nil || string(pktB[28:]) != "to-B" {
		t.Fatalf("clientB downlink mismatch: pkt=%v err=%v", pktB, err)
	}

	snap = router.Snapshot()
	var totalSpoofed uint64
	for _, s := range snap.Sessions {
		totalSpoofed += s.DroppedSpoofed
		if s.RxBytes == 0 || s.TxBytes == 0 {
			t.Fatalf("expected non-zero byte counters on session %s", s.ID)
		}
	}
	if totalSpoofed != 1 {
		t.Fatalf("expected 1 dropped spoofed packet, got %d", totalSpoofed)
	}
}

func TestBoundedQueueBackpressure(t *testing.T) {
	router, dev, pki, addr, cleanup := startTestGateway(t, 2)
	defer cleanup()

	certA, fpA := pki.issueDevice(t, 20, time.Now().Add(-time.Minute), time.Now().Add(time.Hour))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	clientA, err := connectip.Dial(ctx, addr, &tls.Config{
		RootCAs:      pki.caPool,
		Certificates: []tls.Certificate{certA},
		ServerName:   "localhost",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer clientA.Close()

	router.mu.RLock()
	sessA := router.byDevice[fpA]
	router.mu.RUnlock()
	if sessA == nil {
		t.Fatal("missing session A")
	}

	// Flood 50 packets into TUN inbound for A without draining clientA.
	src := netip.MustParseAddr("1.1.1.1")
	for i := 0; i < 50; i++ {
		dev.inbound <- buildIPv4UDP(src, sessA.AssignedIP, []byte("flood"))
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if sessA.DroppedBackpressure.Load() > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("expected DroppedBackpressure > 0 with queueDepth=2")
}

func TestRevocationExpiredCertAndDrain(t *testing.T) {
	router, _, pki, addr, cleanup := startTestGateway(t, 8)
	defer cleanup()

	// 1. Expired certificate must always be refused, even if control plane is stale.
	router.revocation.ReplaceSet(nil, time.Now().Add(-5*time.Minute))
	if !router.revocation.ControlPlaneStale(time.Now()) {
		t.Fatal("expected control plane to report stale")
	}
	expiredCert, _ := pki.issueDevice(t, 30, time.Now().Add(-2*time.Hour), time.Now().Add(-time.Minute))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := connectip.Dial(ctx, addr, &tls.Config{
		RootCAs:      pki.caPool,
		Certificates: []tls.Certificate{expiredCert},
		ServerName:   "localhost",
	}); err == nil {
		t.Fatal("expected expired certificate to be rejected")
	}

	// 2. Active session terminated within <1s when control plane revokes fingerprint.
	certValid, fpValid := pki.issueDevice(t, 31, time.Now().Add(-time.Minute), time.Now().Add(time.Hour))
	client, err := connectip.Dial(ctx, addr, &tls.Config{
		RootCAs:      pki.caPool,
		Certificates: []tls.Certificate{certValid},
		ServerName:   "localhost",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	revSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"revoked_sha256": []string{hex.EncodeToString(fpValid[:])},
		})
	}))
	defer revSrv.Close()

	pollCtx, pollCancel := context.WithCancel(ctx)
	defer pollCancel()
	go PollHTTP(pollCtx, revSrv.URL, 50*time.Millisecond, revSrv.Client(), router.revocation)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if router.Snapshot().ActiveSessions == 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if router.Snapshot().ActiveSessions != 0 {
		t.Fatalf("expected revoked session to terminate, still active=%d", router.Snapshot().ActiveSessions)
	}

	// 3. Drain rejects new connections.
	router.Drain(ctx, "maintenance", 50*time.Millisecond)
	certNew, _ := pki.issueDevice(t, 32, time.Now().Add(-time.Minute), time.Now().Add(time.Hour))
	if _, err := connectip.Dial(ctx, addr, &tls.Config{
		RootCAs:      pki.caPool,
		Certificates: []tls.Certificate{certNew},
		ServerName:   "localhost",
	}); err == nil {
		t.Fatal("expected draining gateway to reject new session")
	}
}

func TestCertificateAddressIsHonouredAndValidated(t *testing.T) {
	router, _, pki, addr, cleanup := startTestGateway(t, 8)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	valid := time.Now().Add(time.Hour)

	good, fpGood := pki.issueDeviceIP(t, 40, time.Now().Add(-time.Minute), valid, []net.IP{net.ParseIP("198.51.100.77")})
	client, err := connectip.Dial(ctx, addr, &tls.Config{RootCAs: pki.caPool, Certificates: []tls.Certificate{good}, ServerName: "localhost"})
	if err != nil {
		t.Fatalf("dial with in-pool SAN: %v", err)
	}
	defer client.Close()
	router.mu.RLock()
	sess := router.byDevice[fpGood]
	router.mu.RUnlock()
	if sess == nil || sess.AssignedIP.String() != "198.51.100.77" {
		t.Fatalf("session did not use certificate address: %+v", sess)
	}

	for _, bad := range []string{"203.0.113.9", "198.51.100.1", "198.51.100.255", "198.51.100.77"} {
		cert, _ := pki.issueDeviceIP(t, 41, time.Now().Add(-time.Minute), valid, []net.IP{net.ParseIP(bad)})
		if c, err := connectip.Dial(ctx, addr, &tls.Config{RootCAs: pki.caPool, Certificates: []tls.Certificate{cert}, ServerName: "localhost"}); err == nil {
			c.Close()
			t.Fatalf("address %s should be rejected (outside pool, gateway, broadcast, or held by another device)", bad)
		}
	}
}
