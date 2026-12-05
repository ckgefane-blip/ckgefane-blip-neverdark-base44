package transportmanager

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func endpointFor(t *testing.T, addr, security string) *ParsedEndpoint {
	t.Helper()
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(portStr)
	return &ParsedEndpoint{Host: host, Port: port, Network: "tcp", Security: security, SNI: "www.example.com"}
}

func TestBuildProbeRequestPassesSixteenKB(t *testing.T) {
	req := buildProbeRequest("www.example.com", probePadBytes)
	if len(req) <= 16*1024 {
		t.Fatalf("probe request only %d bytes; must exceed 16 KB", len(req))
	}
	if !strings.HasSuffix(string(req), "\r\n\r\n") || !strings.Contains(string(req), "Host: www.example.com\r\n") {
		t.Fatal("probe request is not a well-formed HTTP/1.1 request")
	}
}

func TestRouteProbeRealTLSRoundTripSucceeds(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()
	ep := endpointFor(t, srv.Listener.Addr().String(), "reality")

	lat, err := defaultRouteProbe(context.Background(), ep, nil)
	if err != nil {
		t.Fatalf("working route reported down: %v", err)
	}
	if lat < 1 {
		t.Fatalf("latency %d", lat)
	}
}

// A middlebox that completes the TCP handshake but never speaks TLS must not
// count as a working route (the 1–2 ms fake answer seen on DPI networks).
func TestRouteProbeRejectsFakeTCPAnswer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(io.Discard, c) }() // swallow, never answer
		}
	}()
	ep := endpointFor(t, ln.Addr().String(), "reality")

	// The plain TCP probe is fooled by this…
	if _, err := defaultTCPProbe(context.Background(), ep, nil); err != nil {
		t.Fatalf("setup: tcp probe should connect: %v", err)
	}
	// …the real probe is not.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := defaultRouteProbe(ctx, ep, nil); err == nil {
		t.Fatal("fake TCP answer was accepted as a working route")
	}
}

// A path that lets the handshake through but freezes the flow after a few KB
// (the "16 KB" DPI pattern) must fail.
func TestRouteProbeRejectsFlowThatFreezes(t *testing.T) {
	ref := httptest.NewTLSServer(http.NotFoundHandler())
	defer ref.Close()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", ref.TLS)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				// Read a little, then hang: no reply, no more reading.
				buf := make([]byte, 4096)
				_, _ = c.Read(buf)
				time.Sleep(5 * time.Second)
				c.Close()
			}()
		}
	}()
	ep := endpointFor(t, ln.Addr().String(), "tls")

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := defaultRouteProbe(ctx, ep, nil); err == nil {
		t.Fatal("frozen flow was accepted as a working route")
	}
}

func TestRouteProbeFallsBackToTCPForPlainRoutes(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err == nil {
			c.Close()
		}
	}()
	ep := endpointFor(t, ln.Addr().String(), "none")
	if _, err := defaultRouteProbe(context.Background(), ep, nil); err != nil {
		t.Fatalf("plain route: %v", err)
	}
}

func TestParserRecordsSNI(t *testing.T) {
	ep, err := ParseConfigToXrayJSON("vless://11111111-2222-3333-4444-555555555555@203.0.113.5:443?security=reality&sni=www.example.org&fp=chrome&pbk=AAAA&sid=01&type=tcp&flow=xtls-rprx-vision#R1")
	if err != nil {
		t.Fatal(err)
	}
	if ep.SNI != "www.example.org" {
		t.Fatalf("SNI %q", ep.SNI)
	}
}

// fakeSocks answers the SOCKS5 greeting and CONNECT with "succeeded" (as
// Xray's inbound does before its outbound is up). If relayTo is empty it then
// black-holes the connection; otherwise it relays to relayTo.
func fakeSocks(t *testing.T, relayTo string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 64)
				if _, err := io.ReadFull(c, buf[:3]); err != nil {
					return
				}
				c.Write([]byte{0x05, 0x00})
				if _, err := io.ReadFull(c, buf[:10]); err != nil {
					return
				}
				c.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
				if relayTo == "" {
					_, _ = io.Copy(io.Discard, c) // dead route: nothing comes back
					return
				}
				up, err := net.Dial("tcp", relayTo)
				if err != nil {
					return
				}
				defer up.Close()
				go io.Copy(up, c)
				io.Copy(c, up)
			}(c)
		}
	}()
	return ln.Addr().String()
}

func TestTunnelCheckRejectsSocksSuccessWithoutTraffic(t *testing.T) {
	proxy := fakeSocks(t, "")
	if _, err := probeSocks5Route(proxy, "1.1.1.1:443", 2*time.Second); err == nil {
		t.Fatal("a SOCKS 'succeeded' with no traffic behind it was accepted")
	}
}

func TestTunnelCheckAcceptsWorkingTunnel(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ip=203.0.113.9\n"))
	}))
	defer srv.Close()
	proxy := fakeSocks(t, srv.Listener.Addr().String())
	lat, err := probeSocks5Route(proxy, "1.1.1.1:443", 3*time.Second)
	if err != nil || lat < 1 {
		t.Fatalf("working tunnel rejected: lat=%d err=%v", lat, err)
	}
}

func TestTryOrderPassedFirstThenFailed(t *testing.T) {
	h := &Hunter{health: make(map[string]*CandidateHealth)}
	r1 := &ParsedEndpoint{Host: "203.0.113.1", Port: 443, Network: "tcp", Label: "R1"}
	r3 := &ParsedEndpoint{Host: "203.0.113.1", Port: 8443, Network: "xhttp", Label: "R3"}
	probe := func(ctx context.Context, ep *ParsedEndpoint, p SocketProtector) (int64, error) {
		if ep.Port == 443 {
			return 0, io.ErrUnexpectedEOF
		}
		return 200, nil
	}
	order := h.TryOrder([]*ParsedEndpoint{r1, r3}, nil, probe)
	if len(order) != 2 || order[0] != r3 || order[1] != r1 {
		t.Fatalf("order = %v, want R3 then R1", labels(order))
	}
}

// R1 passing the outside probe must not undo a failure seen inside the tunnel.
func TestTunnelFailureOutlastsOutsideSuccess(t *testing.T) {
	h := &Hunter{health: make(map[string]*CandidateHealth)}
	r1 := &ParsedEndpoint{Host: "203.0.113.1", Port: 443, Network: "tcp", Label: "R1"}
	r3 := &ParsedEndpoint{Host: "203.0.113.1", Port: 8443, Network: "xhttp", Label: "R3"}
	allPass := func(ctx context.Context, ep *ParsedEndpoint, p SocketProtector) (int64, error) { return 150, nil }

	if order := h.TryOrder([]*ParsedEndpoint{r1, r3}, nil, allPass); order[0] != r1 {
		t.Fatalf("with no history R1 should lead, got %v", labels(order))
	}
	h.recordTunnelFailure(endpointKey(r1), time.Now())
	if order := h.TryOrder([]*ParsedEndpoint{r1, r3}, nil, allPass); order[0] != r3 {
		t.Fatalf("after R1 failed in the tunnel R3 should lead, got %v", labels(order))
	}
	h.recordTunnelSuccess(endpointKey(r1), 150)
	if order := h.TryOrder([]*ParsedEndpoint{r1, r3}, nil, allPass); order[0] != r1 {
		t.Fatalf("after a real R1 success it should lead again, got %v", labels(order))
	}
}

// R5 (Cloudflare Worker) is a backup: it goes after every main route that
// passed, even when it answers faster, and after failed main routes too.
func TestBackupRouteGoesLast(t *testing.T) {
	h := &Hunter{health: make(map[string]*CandidateHealth)}
	r1 := &ParsedEndpoint{Host: "203.0.113.1", Port: 443, Network: "tcp", Label: "NEVERDARK-SG-R1"}
	r4 := &ParsedEndpoint{Host: "edge.example.com", Port: 443, Network: "xhttp", Label: "NEVERDARK-SG-R4"}
	r5 := &ParsedEndpoint{Host: "w.example.workers.dev", Port: 443, Network: "ws", Label: "NEVERDARK-CF-R5"}
	fast5 := func(ctx context.Context, ep *ParsedEndpoint, p SocketProtector) (int64, error) {
		if ep == r5 {
			return 20, nil
		}
		return 300, nil
	}
	if order := h.TryOrder([]*ParsedEndpoint{r5, r1, r4}, nil, fast5); order[2] != r5 {
		t.Fatalf("R5 must be last when main routes pass, got %v", labels(order))
	}
	onlyR5 := func(ctx context.Context, ep *ParsedEndpoint, p SocketProtector) (int64, error) {
		if ep == r5 {
			return 20, nil
		}
		return 0, io.ErrUnexpectedEOF
	}
	h2 := &Hunter{health: make(map[string]*CandidateHealth)}
	if order := h2.TryOrder([]*ParsedEndpoint{r1, r4, r5}, nil, onlyR5); order[0] != r5 {
		t.Fatalf("R5 must lead when it is the only route that passed, got %v", labels(order))
	}
	allFail := func(ctx context.Context, ep *ParsedEndpoint, p SocketProtector) (int64, error) {
		return 0, io.ErrUnexpectedEOF
	}
	h3 := &Hunter{health: make(map[string]*CandidateHealth)}
	if order := h3.TryOrder([]*ParsedEndpoint{r5, r1, r4}, nil, allFail); order[2] != r5 {
		t.Fatalf("R5 must be last when all fail, got %v", labels(order))
	}
}

func labels(list []*ParsedEndpoint) []string {
	out := make([]string, len(list))
	for i, ep := range list {
		out[i] = ep.Label
	}
	return out
}

func TestRungOfUsesRouteName(t *testing.T) {
	cases := map[string]string{
		"NEVERDARK-SG-R1": "R1",
		"NEVERDARK-SG-R3": "R3",
		"NEVERDARK-SG-R4": "R4",
		"VLESS xhttp (x)": "R3",
		"VLESS ws (x)":    "R4",
		"VLESS (1.2.3.4)": "R1",
	}
	for label, want := range cases {
		if got := rungOf(label); got != want {
			t.Fatalf("rungOf(%q) = %s, want %s", label, got, want)
		}
	}
}
