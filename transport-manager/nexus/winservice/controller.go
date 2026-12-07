// Package winservice implements the NEVERDARK NEXUS Windows service controller,
// local authenticated IPC, feature-flag gating, and route/kill-switch policy.
package winservice

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"github.com/otsi/neverdark/transport-manager/nexus/connectip"
)

// SessionState matches specs/nexus/02-session-state-machine.md.
type SessionState string

const (
	StateDisconnected SessionState = "Disconnected"
	StatePreparing    SessionState = "Preparing"
	StateAuth         SessionState = "Authenticating"
	StateVerifying    SessionState = "Verifying"
	StateConnected    SessionState = "Connected"
	StateRecovering   SessionState = "Recovering"
	StateBlocked      SessionState = "Blocked"
)

// ConnectRequest carries the parameters for starting a NEXUS Windows tunnel.
type ConnectRequest struct {
	Gateway        string `json:"gateway"`
	GatewayCAPEM   string `json:"gatewayCaPem"`
	DeviceCertPEM  string `json:"deviceCertPem"`
	DeviceKeyPEM   string `json:"deviceKeyPem"`
	AssignedIP     string `json:"assignedIp"`
	DNSServer      string `json:"dnsServer,omitempty"`
	KillSwitch     bool   `json:"killSwitch"`
	ExpectedEgress string `json:"expectedEgress,omitempty"`
}

// StatusSnapshot is returned to the Windows desktop UI over local IPC.
type StatusSnapshot struct {
	Enabled        bool         `json:"enabled"`
	State          SessionState `json:"state"`
	Carrier        string       `json:"carrier,omitempty"`
	AssignedIP     string       `json:"assignedIp,omitempty"`
	VerifiedEgress string       `json:"verifiedEgress,omitempty"`
	KillSwitch     bool         `json:"killSwitch"`
	LastError      string       `json:"lastError,omitempty"`
	ConnectedSince string       `json:"connectedSince,omitempty"`
}

// TunnelBackend abstracts Wintun + routing/kill-switch setup for testability.
type TunnelBackend interface {
	OpenAdapter(name string, mtu int) (PacketReadWriteCloser, error)
	ApplyPolicy(ifName string, assignedIP netip.Addr, gatewayIP netip.Addr, dnsServer string, killSwitch bool) (rollback func() error, err error)
	VerifyEgress(ctx context.Context, expectedIP string) (string, error)
}

// PacketReadWriteCloser combines connectip.PacketDevice and io.Closer.
type PacketReadWriteCloser interface {
	connectip.PacketDevice
	io.Closer
}

// Controller owns the Windows NEXUS engine lifecycle behind a feature flag.
type Controller struct {
	mu      sync.Mutex
	enabled bool
	token   string
	backend TunnelBackend

	state          SessionState
	carrier        string
	assignedIP     string
	verifiedEgress string
	killSwitch     bool
	lastError      string
	connectedSince time.Time

	cancel   context.CancelFunc
	rollback func() error
}

// NewController constructs a Windows service controller. enabled defaults to false.
func NewController(enabled bool, ipcToken string, backend TunnelBackend) *Controller {
	return &Controller{
		enabled: enabled,
		token:   ipcToken,
		backend: backend,
		state:   StateDisconnected,
	}
}

// Connect starts the NEXUS tunnel if enabled, transitions through Preparing ->
// Authenticating -> Verifying -> Connected only after egress verification passes.
func (c *Controller) Connect(ctx context.Context, req ConnectRequest) error {
	c.mu.Lock()
	if !c.enabled {
		c.mu.Unlock()
		return errors.New("NEXUS Windows service is disabled by feature flag")
	}
	c.stopLocked()
	c.state = StatePreparing
	c.lastError = ""
	c.verifiedEgress = ""
	c.killSwitch = req.KillSwitch
	c.mu.Unlock()

	addr, err := netip.ParseAddr(req.AssignedIP)
	if err != nil || !addr.Is4() {
		return c.fail(StateBlocked, fmt.Errorf("invalid assignedIp %q", req.AssignedIP))
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(req.GatewayCAPEM)) {
		return c.fail(StateBlocked, errors.New("invalid gateway CA PEM"))
	}
	cert, err := tls.X509KeyPair([]byte(req.DeviceCertPEM), []byte(req.DeviceKeyPEM))
	if err != nil {
		return c.fail(StateBlocked, fmt.Errorf("invalid device keypair: %w", err))
	}
	if cert.Leaf == nil {
		if leaf, perr := x509.ParseCertificate(cert.Certificate[0]); perr == nil {
			cert.Leaf = leaf
		}
	}
	if cert.Leaf != nil && time.Now().After(cert.Leaf.NotAfter) {
		return c.fail(StateBlocked, errors.New("device certificate expired"))
	}

	c.setState(StateAuth)
	dialCtx, dialCancel := context.WithTimeout(ctx, 10*time.Second)
	conn, err := connectip.DialLadder(dialCtx, req.Gateway, &tls.Config{
		RootCAs:      roots,
		Certificates: []tls.Certificate{cert},
	}, 250*time.Millisecond)
	dialCancel()
	if err != nil {
		return c.fail(StateDisconnected, fmt.Errorf("dial gateway: %w", err))
	}

	dev, err := c.backend.OpenAdapter("NEVERDARK-NEXUS", 1280)
	if err != nil {
		_ = conn.Close()
		return c.fail(StateDisconnected, fmt.Errorf("open Wintun: %w", err))
	}

	gwAddrPort, err := netip.ParseAddrPort(req.Gateway)
	if err != nil {
		_ = dev.Close()
		_ = conn.Close()
		return c.fail(StateBlocked, fmt.Errorf("gateway must be ip:port: %w", err))
	}

	dns := req.DNSServer
	if dns == "" {
		dns = "1.1.1.1"
	}
	rb, err := c.backend.ApplyPolicy("NEVERDARK-NEXUS", addr, gwAddrPort.Addr(), dns, req.KillSwitch)
	if err != nil {
		_ = dev.Close()
		_ = conn.Close()
		return c.fail(StateDisconnected, fmt.Errorf("apply network policy: %w", err))
	}

	sessCtx, sessCancel := context.WithCancel(context.Background())
	c.mu.Lock()
	c.cancel = sessCancel
	c.rollback = rb
	c.carrier = conn.Carrier
	c.assignedIP = addr.String()
	c.state = StateVerifying
	c.mu.Unlock()

	prefixes := []netip.Prefix{netip.PrefixFrom(addr, 32)}
	go func() {
		err := connectip.Bridge(sessCtx, conn.Tunnel, dev, prefixes, false)
		_ = dev.Close()
		_ = conn.Close()
		if err != nil && !errors.Is(err, context.Canceled) {
			_ = c.fail(StateRecovering, err)
		}
	}()

	verifyCtx, verifyCancel := context.WithTimeout(ctx, 10*time.Second)
	egress, err := c.backend.VerifyEgress(verifyCtx, req.ExpectedEgress)
	verifyCancel()
	if err != nil {
		c.Disconnect()
		return c.fail(StateDisconnected, fmt.Errorf("egress verification failed: %w", err))
	}

	c.mu.Lock()
	c.state = StateConnected
	c.verifiedEgress = egress
	c.connectedSince = time.Now().UTC()
	c.mu.Unlock()
	return nil
}

// Disconnect tears down the tunnel and rolls back routes and firewall rules.
func (c *Controller) Disconnect() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopLocked()
	c.state = StateDisconnected
	c.carrier = ""
	c.verifiedEgress = ""
}

// Status returns the current service snapshot.
func (c *Controller) Status() StatusSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	since := ""
	if !c.connectedSince.IsZero() && c.state == StateConnected {
		since = c.connectedSince.Format(time.RFC3339)
	}
	return StatusSnapshot{
		Enabled:        c.enabled,
		State:          c.state,
		Carrier:        c.carrier,
		AssignedIP:     c.assignedIP,
		VerifiedEgress: c.verifiedEgress,
		KillSwitch:     c.killSwitch,
		LastError:      c.lastError,
		ConnectedSince: since,
	}
}

// Handler exposes the authenticated loopback IPC HTTP API for the desktop UI.
func (c *Controller) Handler() http.Handler {
	mux := http.NewServeMux()
	auth := func(w http.ResponseWriter, r *http.Request) bool {
		if c.token != "" && r.Header.Get("X-Nexus-Token") != c.token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return false
		}
		return true
	}
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(c.Status())
	})
	mux.HandleFunc("/connect", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) || r.Method != http.MethodPost {
			return
		}
		var req ConnectRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := c.Connect(r.Context(), req); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error(), "status": c.Status()})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "status": c.Status()})
	})
	mux.HandleFunc("/disconnect", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) || r.Method != http.MethodPost {
			return
		}
		c.Disconnect()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "status": c.Status()})
	})
	return mux
}

func (c *Controller) stopLocked() {
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
	if c.rollback != nil {
		_ = c.rollback()
		c.rollback = nil
	}
}

func (c *Controller) setState(s SessionState) {
	c.mu.Lock()
	c.state = s
	c.mu.Unlock()
}

func (c *Controller) fail(s SessionState, err error) error {
	c.mu.Lock()
	c.state = s
	if err != nil {
		c.lastError = err.Error()
	}
	c.mu.Unlock()
	return err
}
