package transportmanager

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/xjasonlyu/tun2socks/v2/engine"
	"github.com/xjasonlyu/tun2socks/v2/tunnel/statistic"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf/serial"
	_ "github.com/xtls/xray-core/main/distro/all"
	"github.com/xtls/xray-core/transport/internet"
)

// SocketProtector is implemented by Android VpnService.protect(fd)
// so outbound tunnel sockets bypass the VPN TUN interface.
type SocketProtector interface {
	Protect(fd int32) bool
}

// ConnectionSnapshot is the gomobile-safe state exported to Kotlin/Flutter.
type ConnectionSnapshot struct {
	State         string
	Protocol      string
	Rung          string
	EndpointLabel string
	Protected     bool
	RxBytes       int64
	TxBytes       int64
	LatencyMs     int64
	ErrorCode     string
	LastError     string
}

var (
	// mu serialises engine operations (start, stop, handoff). They can take
	// several seconds while routes are tried, so Status() does not use it.
	mu             sync.Mutex
	xrayInstance   *core.Instance
	tunRunning     bool
	activeRouteKey string

	// stateMu guards the reported state only; it is never held across I/O.
	stateMu          sync.Mutex
	currentState     = "DISCONNECTED"
	currentProtocol  = ""
	currentLabel     = ""
	currentProtected = false
	currentLastError = ""
	currentLatencyMs int64

	dialerHookOnce  sync.Once
	activeProtector atomic.Pointer[SocketProtector]
)

// setState updates the reported state in one step.
func setState(state string, protected bool, latencyMs int64, lastError string) {
	stateMu.Lock()
	defer stateMu.Unlock()
	currentState = state
	currentProtected = protected
	currentLatencyMs = latencyMs
	currentLastError = lastError
}

func setRoute(protocol, label string) {
	stateMu.Lock()
	defer stateMu.Unlock()
	currentProtocol = protocol
	currentLabel = label
}

func setActiveProtector(p SocketProtector) {
	if p == nil {
		activeProtector.Store(nil)
		return
	}
	activeProtector.Store(&p)
}

func clearActiveProtector() {
	activeProtector.Store(nil)
}

func protectRawFd(fd uintptr) error {
	ptr := activeProtector.Load()
	if ptr == nil || *ptr == nil {
		return errors.New("dialer aborted: SocketProtector is nil (service stopped or uninitialized)")
	}
	if !(*ptr).Protect(int32(fd)) {
		return errors.New("dialer aborted: Android VpnService.protect() returned false")
	}
	return nil
}

func ensureDialerHook() {
	dialerHookOnce.Do(func() {
		_ = internet.RegisterDialerController(func(network, address string, c syscall.RawConn) error {
			var protectErr error
			var fdVal uintptr
			err := c.Control(func(fd uintptr) {
				fdVal = fd
				protectErr = protectRawFd(fd)
			})
			log.Printf("dialer protect: net=%s addr=%s fd=%d ctrlErr=%v protectErr=%v", network, address, fdVal, err, protectErr)
			if err != nil {
				return err
			}
			return protectErr
		})
	})
}

// ValidateConfig checks one or more newline-separated vless://, trojan://, ss:// URIs or Xray JSON.
func ValidateConfig(rawConfig string) (string, error) {
	list, err := ParseCandidateList(rawConfig)
	if err != nil {
		return "", err
	}
	if len(list) == 1 {
		return list[0].Label, nil
	}
	return fmt.Sprintf("%s (+%d fallback)", list[0].Label, len(list)-1), nil
}

// RecommendedBackoffMs returns the battery-aware retry delay in milliseconds for Android.
func RecommendedBackoffMs(consecutiveFailures int32, survivalMode string) int64 {
	return BlackoutBackoff(int(consecutiveFailures), survivalMode).Milliseconds()
}

// maxRoutesPerStart caps how many routes one StartTunnel tries end to end.
const maxRoutesPerStart = 4

// routeVerifyTimeout bounds one end-to-end check through the running tunnel.
const routeVerifyTimeout = 15 * time.Second

const (
	defaultTunnelMTU      = 1400
	minVerifyPayloadBytes = 65536
	socks5ListenAddr      = "127.0.0.1:10808"
)

// StartTunnel ranks the routes in rawConfig, then brings them up best first and
// keeps the first one that carries a real HTTPS request end to end. A route that
// only looks reachable from outside (DPI can fake that) is dropped and the next
// one is tried.
func StartTunnel(tunFd int32, mtu int32, rawConfig string, protector SocketProtector) error {
	mu.Lock()
	defer mu.Unlock()

	stopLocked()

	tunFdOwned := tunFd > 0
	defer func() {
		if tunFdOwned {
			closeTunFD(tunFd)
		}
	}()

	if tunFd <= 0 {
		setState("ERROR", false, 0, "invalid TUN file descriptor")
		return errors.New("invalid TUN file descriptor")
	}
	if mtu <= 0 {
		mtu = defaultTunnelMTU
	}

	candidates, err := ParseCandidateList(rawConfig)
	if err != nil {
		setState("CONFIG_REQUIRED", false, 0, err.Error())
		return err
	}

	if protector == nil {
		setState("ERROR", false, 0, "SocketProtector is required")
		return errors.New("SocketProtector is required")
	}
	setActiveProtector(protector)
	ensureDialerHook()

	setState("HUNTING", false, 0, "")
	// Fast path: if we already have a proven route with no recent tunnel failures,
	// try it first immediately (<0.5s) and only probe all routes if it fails.
	var order []*ParsedEndpoint
	var fastWinner *ParsedEndpoint
	now := time.Now()
	defaultHunter.mu.Lock()
	for _, ep := range candidates {
		if st, ok := defaultHunter.health[endpointKey(ep)]; ok &&
			st.Successes > 0 && st.Failures == 0 && st.TunnelFailures == 0 &&
			!now.Before(st.CooldownUntil) && !now.Before(st.TunnelCooldownUntil) {
			if fastWinner == nil || st.EwmaLatencyMs < defaultHunter.health[endpointKey(fastWinner)].EwmaLatencyMs {
				fastWinner = ep
			}
		}
	}
	defaultHunter.mu.Unlock()
	if fastWinner != nil {
		order = append(order, fastWinner)
		for _, ep := range candidates {
			if ep != fastWinner {
				order = append(order, ep)
			}
		}
	} else {
		order = defaultHunter.TryOrder(candidates, protector, nil)
	}
	if len(order) > maxRoutesPerStart {
		order = order[:maxRoutesPerStart]
	}

	// Defer tun2socks startup until Route Hunter finishes probing so background
	// app traffic does not flood 127.0.0.1:10808 during route verification.
	startTun := func() {
		engine.Insert(&engine.Key{
			Device:   fmt.Sprintf("fd://%d", tunFd),
			Proxy:    "socks5://127.0.0.1:10808",
			MTU:      int(mtu),
			LogLevel: "error",
		})
		engine.Start()
		tunRunning = true
		tunFdOwned = false
	}

	var lastErr error
	for i, ep := range order {
		last := i == len(order)-1
		setRoute(ep.Protocol, ep.Label)
		setState("CONNECTING", false, 0, "")

		if r := rungOf(ep.Label); r == "R1" || r == "R4" {
			log.Printf("Xray config (%s): %s", ep.Label, redactUUIDs(ep.XrayJSON))
		}
		inst, err := startXray(ep)
		if err != nil {
			lastErr = err
			defaultHunter.recordFailure(endpointKey(ep), err, time.Now())
			if last {
				setState("ERROR", false, 0, err.Error())
				return err
			}
			continue
		}
		xrayInstance = inst

		setState("VERIFYING", false, 0, "")
		latency, verifyErr := probeSocks5PayloadLadder(socks5ListenAddr, minVerifyPayloadBytes, 12*time.Second)
		log.Printf("Route Hunter candidate %s (%s): latency=%dms err=%v", ep.Label, ep.Protocol, latency, verifyErr)
		if verifyErr == nil {
			activeRouteKey = endpointKey(ep)
			defaultHunter.recordTunnelSuccess(activeRouteKey, latency)
			startTun()
			setState("CONNECTED", true, latency, "")
			return nil
		}
		lastErr = verifyErr
		// Cool this route down so the next hunt tries the others first.
		defaultHunter.recordTunnelFailure(endpointKey(ep), time.Now())
		_ = inst.Close()
		xrayInstance = nil
	}

	// Nothing carried traffic: do NOT start tun2socks on a dead route;
	// defer closes tunFd cleanly and return error directly so no watchdog runs on 10808.
	errMsg := fmt.Sprintf("route verification failed on %d route(s): %v", len(order), lastErr)
	setState("DEGRADED", false, 0, errMsg)
	return errors.New(errMsg)
}

func redactUUIDs(s string) string {
	// Mask standard 36-char UUIDs in logs.
	out := []byte(s)
	for i := 0; i+36 <= len(out); i++ {
		if out[i+8] == '-' && out[i+13] == '-' && out[i+18] == '-' && out[i+23] == '-' {
			copy(out[i:i+36], "XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX")
			i += 35
		}
	}
	return string(out)
}

func startXray(ep *ParsedEndpoint) (*core.Instance, error) {
	cfg, err := serial.LoadJSONConfig(strings.NewReader(ep.XrayJSON))
	if err != nil {
		return nil, fmt.Errorf("xray config error: %v", err)
	}
	inst, err := core.New(cfg)
	if err != nil {
		return nil, fmt.Errorf("xray init error: %v", err)
	}
	if err := inst.Start(); err != nil {
		_ = inst.Close()
		return nil, fmt.Errorf("xray start error: %v", err)
	}
	return inst, nil
}

// StopTunnel tears down tun2socks and Xray-core cleanly.
func StopTunnel() {
	mu.Lock()
	defer mu.Unlock()
	stopLocked()
	clearActiveProtector()
}

func stopLocked() {
	if tunRunning {
		engine.Stop()
		tunRunning = false
	}
	if xrayInstance != nil {
		_ = xrayInstance.Close()
		xrayInstance = nil
	}
	setState("DISCONNECTED", false, 0, "")
}

// MarkCurrentRouteBroken penalizes the active route so the next hunt skips it.
func MarkCurrentRouteBroken() {
	if activeRouteKey != "" {
		defaultHunter.recordTunnelFailure(activeRouteKey, time.Now())
	}
}

// NotifyNetworkChange re-verifies the tunnel route after a Wi-Fi <-> Cellular handoff.
func NotifyNetworkChange() string {
	mu.Lock()
	defer mu.Unlock()

	if !tunRunning || xrayInstance == nil {
		stateMu.Lock()
		defer stateMu.Unlock()
		return currentState
	}

	setState("RECONNECTING", false, 0, "")
	latency, err := probeSocks5PayloadLadder(socks5ListenAddr, minVerifyPayloadBytes, 5*time.Second)
	if err != nil {
		setState("DEGRADED", false, 0, fmt.Sprintf("handoff probe failed: %v", err))
		return "DEGRADED"
	}
	setState("CONNECTED", true, latency, "")
	return "CONNECTED"
}

// Status returns the current truthful ConnectionSnapshot with live byte counters.
// It never waits for a start or handoff in progress.
func Status() *ConnectionSnapshot {
	var rx, tx int64
	if statistic.DefaultManager != nil {
		snap := statistic.DefaultManager.Snapshot()
		rx = snap.DownloadTotal
		tx = snap.UploadTotal
	}

	stateMu.Lock()
	defer stateMu.Unlock()

	rung := rungOf(currentLabel)
	errCode := ""
	if currentLastError != "" {
		low := strings.ToLower(currentLastError)
		switch {
		case strings.Contains(low, "timeout"):
			errCode = "E200"
		case strings.Contains(low, "permission"):
			errCode = "E600"
		default:
			errCode = "E400"
		}
	}

	return &ConnectionSnapshot{
		State:         currentState,
		Protocol:      currentProtocol,
		Rung:          rung,
		EndpointLabel: currentLabel,
		Protected:     currentProtected,
		RxBytes:       rx,
		TxBytes:       tx,
		LatencyMs:     currentLatencyMs,
		ErrorCode:     errCode,
		LastError:     currentLastError,
	}
}

// probeSocks5Route checks that the tunnel really carries traffic: SOCKS5
// CONNECT to targetAddr through proxyAddr, then a TLS handshake and a small
// HTTPS request that must be answered.
//
// The SOCKS reply alone proves nothing: Xray's SOCKS inbound says "succeeded"
// before its outbound has reached the exit server, so a dead route used to
// pass this check.
func probeSocks5Route(proxyAddr, targetAddr string, timeout time.Duration) (int64, error) {
	start := time.Now()
	conn, err := net.DialTimeout("tcp", proxyAddr, timeout)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	// SOCKS5 greeting: version 5, 1 auth method, no auth (0x00)
	if _, err := conn.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		return 0, err
	}
	resp := make([]byte, 2)
	if _, err := io.ReadFull(conn, resp); err != nil {
		return 0, err
	}
	if resp[0] != 0x05 || resp[1] != 0x00 {
		return 0, fmt.Errorf("socks5 auth rejected: %v", resp)
	}

	host, portStr, err := net.SplitHostPort(targetAddr)
	if err != nil {
		return 0, err
	}
	ip := net.ParseIP(host).To4()
	if ip == nil {
		return 0, errors.New("probe requires IPv4 target")
	}
	var portNum uint16
	_, _ = fmt.Sscanf(portStr, "%d", &portNum)

	req := []byte{
		0x05, 0x01, 0x00, 0x01,
		ip[0], ip[1], ip[2], ip[3],
		byte(portNum >> 8), byte(portNum & 0xff),
	}
	if _, err := conn.Write(req); err != nil {
		return 0, err
	}

	reply := make([]byte, 10)
	if _, err := io.ReadFull(conn, reply); err != nil {
		return 0, err
	}
	if reply[0] != 0x05 || reply[1] != 0x00 {
		return 0, fmt.Errorf("exit route unreachable (socks5 reply code %d)", reply[1])
	}

	// End to end: TLS to the target through the tunnel, then one request.
	tlsConn := tls.Client(conn, &tls.Config{
		ServerName:         probeServerName(host),
		NextProtos:         []string{"http/1.1"},
		InsecureSkipVerify: true, // reachability only; nothing secret is sent
	})
	if err := tlsConn.Handshake(); err != nil {
		return 0, fmt.Errorf("no traffic through tunnel (tls): %w", err)
	}
	if _, err := fmt.Fprintf(tlsConn, "GET /cdn-cgi/trace HTTP/1.1\r\nHost: %s\r\nUser-Agent: neverdark-probe\r\nConnection: close\r\n\r\n", probeServerName(host)); err != nil {
		return 0, fmt.Errorf("no traffic through tunnel (send): %w", err)
	}
	buf := make([]byte, 256)
	n, err := io.ReadAtLeast(tlsConn, buf, 12)
	if err != nil {
		return 0, fmt.Errorf("no traffic through tunnel (reply): %w", err)
	}
	if !strings.HasPrefix(string(buf[:n]), "HTTP/") {
		return 0, errors.New("no traffic through tunnel (bad reply)")
	}

	lat := time.Since(start).Milliseconds()
	if lat < 1 {
		lat = 1
	}
	return lat, nil
}

type payloadProbeTarget struct {
	url      string
	useRange bool
	minBytes int64
}

var defaultPayloadTargets = []payloadProbeTarget{
	{
		url:      "https://1.1.1.1/cdn-cgi/trace",
		useRange: false,
		minBytes: 64,
	},
	{
		url:      "https://www.youtube.com/",
		useRange: false,
		minBytes: 4096,
	},
	{
		url:      "https://dl.google.com/dl/android/studio/ide-zips/2024.1.1.11/android-studio-2024.1.1.11-linux.tar.gz",
		useRange: true,
		minBytes: 65536,
	},
}

func probeSocks5PayloadLadder(proxyAddr string, minBytes int64, perTargetTimeout time.Duration) (int64, error) {
	var lastErr error
	for _, target := range defaultPayloadTargets {
		need := minBytes
		if target.minBytes > 0 && (need <= 0 || target.minBytes < need) {
			need = target.minBytes
		}
		lat, err := probeSocks5PayloadWithRange(proxyAddr, target.url, need, perTargetTimeout, target.useRange)
		if err == nil {
			return lat, nil
		}
		lastErr = err
		log.Printf("probeSocks5PayloadLadder target=%s failed: %v", target.url, err)
	}
	if lastErr == nil {
		lastErr = errors.New("no payload probe targets configured")
	}
	return 0, lastErr
}

func probeSocks5Payload(proxyAddr, targetURL string, minBytes int64, timeout time.Duration) (int64, error) {
	return probeSocks5PayloadWithRange(proxyAddr, targetURL, minBytes, timeout, false)
}

func probeSocks5PayloadWithRange(proxyAddr, targetURL string, minBytes int64, timeout time.Duration, useRange bool) (int64, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	dialer := &net.Dialer{Timeout: timeout}
	transport := &http.Transport{
		DialTLSContext: func(dialCtx context.Context, network, addr string) (net.Conn, error) {
			conn, err := dialer.DialContext(dialCtx, "tcp", proxyAddr)
			if err != nil {
				return nil, fmt.Errorf("stage=socks5_dial elapsed_ms=%d: %w", time.Since(start).Milliseconds(), err)
			}
			if deadline, ok := dialCtx.Deadline(); ok {
				_ = conn.SetDeadline(deadline)
			}
			if err := socks5ConnectDomain(conn, addr); err != nil {
				_ = conn.Close()
				return nil, fmt.Errorf("stage=socks5_dial elapsed_ms=%d: %w", time.Since(start).Milliseconds(), err)
			}
			host, _, _ := net.SplitHostPort(addr)
			tlsConn := tls.Client(conn, &tls.Config{
				ServerName: host,
				MinVersion: tls.VersionTLS12,
				NextProtos: []string{"h2", "http/1.1"},
			})
			if err := tlsConn.HandshakeContext(dialCtx); err != nil {
				_ = conn.Close()
				return nil, fmt.Errorf("stage=tls_handshake elapsed_ms=%d: %w", time.Since(start).Milliseconds(), err)
			}
			return tlsConn, nil
		},
		ForceAttemptHTTP2:     true,
		DisableKeepAlives:     true,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
	}
	defer transport.CloseIdleConnections()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return 0, fmt.Errorf("stage=http_headers elapsed_ms=%d: %w", time.Since(start).Milliseconds(), err)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	if useRange && minBytes > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", minBytes-1))
	}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return 0, fmt.Errorf("stage=http_headers elapsed_ms=%d: %w", time.Since(start).Milliseconds(), err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("stage=http_headers elapsed_ms=%d: unexpected HTTP status %d from %s", time.Since(start).Milliseconds(), resp.StatusCode, targetURL)
	}

	var buf bytes.Buffer
	buf.Grow(int(minBytes))
	n, readErr := io.Copy(&buf, io.LimitReader(resp.Body, minBytes))
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return 0, fmt.Errorf("stage=body_64kb elapsed_ms=%d bytes_read=%d: %w", time.Since(start).Milliseconds(), n, readErr)
	}
	if n < minBytes {
		return 0, fmt.Errorf("stage=body_64kb elapsed_ms=%d bytes_read=%d expected=%d", time.Since(start).Milliseconds(), n, minBytes)
	}
	lat := time.Since(start).Milliseconds()
	if lat < 1 {
		lat = 1
	}
	log.Printf("probeSocks5Payload stage=ok target=%s bytes=%d latency=%dms", targetURL, n, lat)
	return lat, nil
}

func socks5ConnectDomain(conn net.Conn, hostPort string) error {
	host, portStr, err := net.SplitHostPort(hostPort)
	if err != nil {
		return err
	}
	var portNum int
	if _, err := fmt.Sscanf(portStr, "%d", &portNum); err != nil || portNum <= 0 || portNum > 65535 {
		return fmt.Errorf("invalid target port %q", portStr)
	}
	if _, err := conn.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		return err
	}
	authResp := make([]byte, 2)
	if _, err := io.ReadFull(conn, authResp); err != nil {
		return err
	}
	if authResp[0] != 0x05 || authResp[1] != 0x00 {
		return fmt.Errorf("socks5 auth rejected: %x", authResp)
	}
	if len(host) > 255 {
		return errors.New("socks5 target host too long")
	}
	reqBuf := make([]byte, 0, 4+1+len(host)+2)
	reqBuf = append(reqBuf, 0x05, 0x01, 0x00, 0x03, byte(len(host)))
	reqBuf = append(reqBuf, host...)
	reqBuf = append(reqBuf, byte(portNum>>8), byte(portNum&0xff))
	if _, err := conn.Write(reqBuf); err != nil {
		return err
	}
	repHead := make([]byte, 4)
	if _, err := io.ReadFull(conn, repHead); err != nil {
		return err
	}
	if repHead[0] != 0x05 || repHead[1] != 0x00 {
		return fmt.Errorf("socks5 CONNECT failed with code 0x%02x", repHead[1])
	}
	switch repHead[3] {
	case 0x01:
		_, err = io.ReadFull(conn, make([]byte, 6))
	case 0x04:
		_, err = io.ReadFull(conn, make([]byte, 18))
	case 0x03:
		lenBuf := make([]byte, 1)
		if _, err = io.ReadFull(conn, lenBuf); err != nil {
			return err
		}
		_, err = io.ReadFull(conn, make([]byte, int(lenBuf[0])+2))
	default:
		return fmt.Errorf("unsupported socks5 ATYP 0x%02x", repHead[3])
	}
	return err
}

// probeServerName maps the probe target to the name its certificate serves.
func probeServerName(host string) string {
	switch host {
	case "1.1.1.1", "1.0.0.1":
		return "one.one.one.one"
	}
	return host
}

// rungOf names the route for the screen. A label ending in "-R<n>" (the share
// link's name, e.g. "NEVERDARK-SG-R4") wins; otherwise guess from the transport.
func rungOf(label string) string {
	if i := strings.LastIndex(label, "-R"); i >= 0 && i+3 == len(label) && label[i+2] >= '0' && label[i+2] <= '9' {
		return label[i+1:]
	}
	switch {
	case strings.Contains(label, "xhttp"):
		return "R3"
	case strings.Contains(label, "ws"):
		return "R4"
	}
	return "R1"
}
