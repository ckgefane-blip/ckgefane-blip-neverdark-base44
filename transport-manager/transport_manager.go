package transportmanager

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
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
	mu           sync.Mutex
	xrayInstance *core.Instance
	tunRunning   bool

	// stateMu guards the reported state only; it is never held across I/O.
	stateMu          sync.Mutex
	currentState     = "DISCONNECTED"
	currentProtocol  = ""
	currentLabel     = ""
	currentProtected = false
	currentLastError = ""
	currentLatencyMs int64

	dialerHookOnce  sync.Once
	activeProtector atomic.Value // stores SocketProtector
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

type noopProtector struct{}

func (noopProtector) Protect(int32) bool { return true }

func ensureDialerHook() {
	dialerHookOnce.Do(func() {
		_ = internet.RegisterDialerController(func(network, address string, c syscall.RawConn) error {
			val := activeProtector.Load()
			if val == nil {
				return nil
			}
			protector, ok := val.(SocketProtector)
			if !ok || protector == nil {
				return nil
			}
			var protectErr error
			err := c.Control(func(fd uintptr) {
				if !protector.Protect(int32(fd)) {
					protectErr = errors.New("VpnService.protect() returned false")
				}
			})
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
const routeVerifyTimeout = 10 * time.Second

// StartTunnel ranks the routes in rawConfig, then brings them up best first and
// keeps the first one that carries a real HTTPS request end to end. A route that
// only looks reachable from outside (DPI can fake that) is dropped and the next
// one is tried.
func StartTunnel(tunFd int32, mtu int32, rawConfig string, protector SocketProtector) error {
	mu.Lock()
	defer mu.Unlock()

	stopLocked()

	if tunFd <= 0 {
		setState("ERROR", false, 0, "invalid TUN file descriptor")
		return errors.New("invalid TUN file descriptor")
	}
	if mtu <= 0 {
		mtu = 1400
	}

	candidates, err := ParseCandidateList(rawConfig)
	if err != nil {
		setState("CONFIG_REQUIRED", false, 0, err.Error())
		return err
	}

	if protector != nil {
		activeProtector.Store(protector)
	} else {
		activeProtector.Store(noopProtector{})
	}
	ensureDialerHook()

	setState("HUNTING", false, 0, "")
	order := defaultHunter.TryOrder(candidates, protector, nil)
	if len(order) > maxRoutesPerStart {
		order = order[:maxRoutesPerStart]
	}

	// tun2socks always points at the local Xray SOCKS port; the Xray instance
	// behind it is swapped while routes are tried.
	engine.Insert(&engine.Key{
		Device:   fmt.Sprintf("fd://%d", tunFd),
		Proxy:    "socks5://127.0.0.1:10808",
		MTU:      int(mtu),
		LogLevel: "error",
	})
	engine.Start()
	tunRunning = true

	var lastErr error
	for i, ep := range order {
		last := i == len(order)-1
		setRoute(ep.Protocol, ep.Label)
		setState("CONNECTING", false, 0, "")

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
		latency, verifyErr := probeSocks5Route("127.0.0.1:10808", "1.1.1.1:443", routeVerifyTimeout)
		if verifyErr == nil {
			defaultHunter.recordTunnelSuccess(endpointKey(ep), latency)
			setState("CONNECTED", true, latency, "")
			return nil
		}
		lastErr = verifyErr
		// Cool this route down so the next hunt tries the others first.
		defaultHunter.recordTunnelFailure(endpointKey(ep), time.Now())
		if !last {
			_ = inst.Close()
			xrayInstance = nil
		}
	}

	// Nothing carried traffic. Keep the last route running so the watchdog can
	// re-check it, and report the truth.
	setState("DEGRADED", false, 0, fmt.Sprintf("route verification failed on %d route(s): %v", len(order), lastErr))
	return nil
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
	latency, err := probeSocks5Route("127.0.0.1:10808", "1.1.1.1:443", routeVerifyTimeout)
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
