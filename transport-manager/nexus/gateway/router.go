package gateway

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/otsi/neverdark/transport-manager/nexus/connectip"
)

const defaultQueueDepth = 256

type sessionCtxKey struct{}

// Session represents one authenticated device tunnel on the multi-session gateway.
// No destination IPs or hostnames are ever recorded.
type Session struct {
	ID                  string
	DeviceSHA256        [32]byte
	AssignedIP          netip.Addr
	CertNotAfter        time.Time
	ConnectedAt         time.Time
	RxBytes             atomic.Uint64
	TxBytes             atomic.Uint64
	RxPackets           atomic.Uint64
	TxPackets           atomic.Uint64
	DroppedSpoofed      atomic.Uint64
	DroppedMalformed    atomic.Uint64
	DroppedBackpressure atomic.Uint64

	sendQ  chan []byte
	cancel context.CancelFunc
}

// SessionSnapshot is a privacy-safe view of an active session (no destinations).
type SessionSnapshot struct {
	ID                  string `json:"id"`
	DevicePrefix        string `json:"device_prefix"`
	AssignedIP          string `json:"assigned_ip"`
	ConnectedAt         string `json:"connected_at"`
	RxBytes             uint64 `json:"rx_bytes"`
	TxBytes             uint64 `json:"tx_bytes"`
	RxPackets           uint64 `json:"rx_packets"`
	TxPackets           uint64 `json:"tx_packets"`
	DroppedSpoofed      uint64 `json:"dropped_spoofed"`
	DroppedMalformed    uint64 `json:"dropped_malformed"`
	DroppedBackpressure uint64 `json:"dropped_backpressure"`
}

// GatewaySnapshot is returned by Router.Snapshot for health/metrics inspection.
type GatewaySnapshot struct {
	Draining          bool              `json:"draining"`
	DrainReason       string            `json:"drain_reason,omitempty"`
	ActiveSessions    int               `json:"active_sessions"`
	PoolCapacity      int               `json:"pool_capacity"`
	ControlPlaneStale bool              `json:"control_plane_stale"`
	TotalRxBytes      uint64            `json:"total_rx_bytes"`
	TotalTxBytes      uint64            `json:"total_tx_bytes"`
	Sessions          []SessionSnapshot `json:"sessions"`
}

// Router manages multi-session CONNECT-IP tunnels over a single gateway PacketDevice.
type Router struct {
	dev        connectip.PacketDevice
	pool       *IPPool
	revocation *RevocationList
	queueDepth int
	nowFn      func() time.Time

	mu          sync.RWMutex
	byIP        map[netip.Addr]*Session
	byDevice    map[[32]byte]*Session
	byID        map[string]*Session
	draining    bool
	drainReason string
	seq         atomic.Uint64

	totalRxBytes atomic.Uint64
	totalTxBytes atomic.Uint64
}

// Config configures a multi-session Router.
type Config struct {
	Device     connectip.PacketDevice
	Pool       *IPPool
	Revocation *RevocationList
	QueueDepth int
	Now        func() time.Time
}

// NewRouter constructs a multi-session gateway Router.
func NewRouter(cfg Config) (*Router, error) {
	if cfg.Device == nil || cfg.Pool == nil {
		return nil, errors.New("gateway router requires a PacketDevice and IPPool")
	}
	qd := cfg.QueueDepth
	if qd <= 0 {
		qd = defaultQueueDepth
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	r := &Router{
		dev:        cfg.Device,
		pool:       cfg.Pool,
		revocation: cfg.Revocation,
		queueDepth: qd,
		nowFn:      nowFn,
		byIP:       make(map[netip.Addr]*Session),
		byDevice:   make(map[[32]byte]*Session),
		byID:       make(map[string]*Session),
	}
	if r.revocation == nil {
		r.revocation = NewRevocationList(60*time.Second, r.RevokeDevice)
	} else if r.revocation.onRevoke == nil {
		r.revocation.mu.Lock()
		r.revocation.onRevoke = r.RevokeDevice
		r.revocation.mu.Unlock()
	}
	return r, nil
}

// AuthorizeRequest authenticates the client certificate, checks revocation and
// drain state, allocates a tunnel IP, and registers the session in the context.
func (r *Router) AuthorizeRequest(req *http.Request) (context.Context, bool) {
	if req == nil || req.TLS == nil || len(req.TLS.PeerCertificates) == 0 {
		return nil, false
	}
	cert := req.TLS.PeerCertificates[0]
	now := r.nowFn()
	if ok, _ := r.revocation.IsAuthorized(cert, now); !ok {
		return nil, false
	}

	fp := sha256.Sum256(cert.Raw)

	r.mu.Lock()
	if r.draining {
		r.mu.Unlock()
		return nil, false
	}
	// Replace any stale session for the same device cleanly.
	if existing, ok := r.byDevice[fp]; ok {
		r.removeSessionLocked(existing)
		if existing.cancel != nil {
			existing.cancel()
		}
		r.pool.Release(existing.AssignedIP, fp)
	}
	ip, err := r.assignAddress(cert, fp)
	if err != nil {
		r.mu.Unlock()
		return nil, false
	}
	id := fmt.Sprintf("nx-%d", r.seq.Add(1))
	sess := &Session{
		ID:           id,
		DeviceSHA256: fp,
		AssignedIP:   ip,
		CertNotAfter: cert.NotAfter,
		ConnectedAt:  now,
		sendQ:        make(chan []byte, r.queueDepth),
	}
	r.byIP[ip] = sess
	r.byDevice[fp] = sess
	r.byID[id] = sess
	r.mu.Unlock()

	return context.WithValue(req.Context(), sessionCtxKey{}, sess), true
}

// assignAddress uses the tunnel address the control plane embedded in the device
// certificate (one IPv4 SAN). Certificates without one fall back to the pool.
func (r *Router) assignAddress(cert *x509.Certificate, fp [32]byte) (netip.Addr, error) {
	switch len(cert.IPAddresses) {
	case 0:
		return r.pool.Allocate(fp)
	case 1:
		addr, ok := netip.AddrFromSlice(cert.IPAddresses[0])
		if !ok {
			return netip.Addr{}, errors.New("invalid certificate address")
		}
		addr = addr.Unmap()
		if err := r.pool.Reserve(addr, fp); err != nil {
			return netip.Addr{}, err
		}
		return addr, nil
	default:
		return netip.Addr{}, errors.New("certificate carries more than one tunnel address")
	}
}

// ServeTunnel bridges packets for a single authenticated session until closed,
// revoked, expired, or drained.
func (r *Router) ServeTunnel(ctx context.Context, tunnel *connectip.Tunnel) {
	sess, ok := ctx.Value(sessionCtxKey{}).(*Session)
	if !ok || sess == nil || tunnel == nil {
		return
	}

	sessCtx, cancel := context.WithCancel(ctx)
	r.mu.Lock()
	sess.cancel = cancel
	r.mu.Unlock()

	defer func() {
		cancel()
		r.mu.Lock()
		r.removeSessionLocked(sess)
		r.mu.Unlock()
		r.pool.Release(sess.AssignedIP, sess.DeviceSHA256)
	}()

	errCh := make(chan error, 2)

	// Downlink: bounded sendQ -> CONNECT-IP tunnel.
	go func() {
		for {
			select {
			case <-sessCtx.Done():
				errCh <- sessCtx.Err()
				return
			case pkt := <-sess.sendQ:
				if err := tunnel.SendPacket(pkt); err != nil {
					errCh <- err
					return
				}
				n := uint64(len(pkt))
				sess.TxBytes.Add(n)
				sess.TxPackets.Add(1)
				r.totalTxBytes.Add(n)
			}
		}
	}()

	// Uplink: CONNECT-IP tunnel -> validate + anti-spoof -> TUN PacketDevice.
	go func() {
		for {
			pkt, err := tunnel.ReceivePacket(sessCtx)
			if errors.Is(err, connectip.ErrPacket) {
				sess.DroppedMalformed.Add(1)
				continue
			}
			if err != nil {
				errCh <- err
				return
			}
			src, _, ok := connectip.PacketAddrs(pkt)
			if !ok {
				sess.DroppedMalformed.Add(1)
				continue
			}
			if src != sess.AssignedIP {
				sess.DroppedSpoofed.Add(1)
				continue
			}
			if err := r.dev.WritePacket(sessCtx, pkt); err != nil {
				errCh <- err
				return
			}
			n := uint64(len(pkt))
			sess.RxBytes.Add(n)
			sess.RxPackets.Add(1)
			r.totalRxBytes.Add(n)
		}
	}()

	// Enforce certificate expiry even on long-lived sessions.
	expiryTimer := time.NewTimer(time.Until(sess.CertNotAfter))
	defer expiryTimer.Stop()

	select {
	case <-errCh:
	case <-sessCtx.Done():
	case <-expiryTimer.C:
	}
}

// RunTUNReader reads downlink packets from the gateway TUN device and dispatches
// each packet to the owning session's bounded queue without blocking other sessions.
func (r *Router) RunTUNReader(ctx context.Context) error {
	buf := make([]byte, 65575)
	for {
		n, err := r.dev.ReadPacket(ctx, buf)
		if err != nil {
			return err
		}
		if n <= 0 || n > len(buf) {
			continue
		}
		_, dst, ok := connectip.PacketAddrs(buf[:n])
		if !ok {
			continue
		}
		r.mu.RLock()
		sess := r.byIP[dst]
		r.mu.RUnlock()
		if sess == nil {
			continue
		}
		pkt := make([]byte, n)
		copy(pkt, buf[:n])
		select {
		case sess.sendQ <- pkt:
		default:
			sess.DroppedBackpressure.Add(1)
		}
	}
}

// RevokeDevice immediately terminates any active session for the given cert SHA-256.
func (r *Router) RevokeDevice(fp [32]byte) {
	r.mu.RLock()
	sess := r.byDevice[fp]
	r.mu.RUnlock()
	if sess != nil && sess.cancel != nil {
		sess.cancel()
	}
}

// Drain stops accepting new sessions and waits up to grace for active sessions
// to finish before forcefully cancelling any remaining ones.
func (r *Router) Drain(ctx context.Context, reason string, grace time.Duration) {
	r.mu.Lock()
	r.draining = true
	r.drainReason = reason
	r.mu.Unlock()

	if grace > 0 {
		deadline := time.NewTimer(grace)
		defer deadline.Stop()
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
	waitLoop:
		for {
			r.mu.RLock()
			remaining := len(r.byID)
			r.mu.RUnlock()
			if remaining == 0 {
				return
			}
			select {
			case <-ctx.Done():
				break waitLoop
			case <-deadline.C:
				break waitLoop
			case <-ticker.C:
			}
		}
	}

	r.mu.RLock()
	cancels := make([]context.CancelFunc, 0, len(r.byID))
	for _, s := range r.byID {
		if s.cancel != nil {
			cancels = append(cancels, s.cancel)
		}
	}
	r.mu.RUnlock()
	for _, c := range cancels {
		c()
	}
}

// Snapshot returns current gateway state and per-session byte counters.
func (r *Router) Snapshot() GatewaySnapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	sessions := make([]SessionSnapshot, 0, len(r.byID))
	for _, s := range r.byID {
		sessions = append(sessions, SessionSnapshot{
			ID:                  s.ID,
			DevicePrefix:        hex.EncodeToString(s.DeviceSHA256[:6]),
			AssignedIP:          s.AssignedIP.String(),
			ConnectedAt:         s.ConnectedAt.UTC().Format(time.RFC3339),
			RxBytes:             s.RxBytes.Load(),
			TxBytes:             s.TxBytes.Load(),
			RxPackets:           s.RxPackets.Load(),
			TxPackets:           s.TxPackets.Load(),
			DroppedSpoofed:      s.DroppedSpoofed.Load(),
			DroppedMalformed:    s.DroppedMalformed.Load(),
			DroppedBackpressure: s.DroppedBackpressure.Load(),
		})
	}
	return GatewaySnapshot{
		Draining:          r.draining,
		DrainReason:       r.drainReason,
		ActiveSessions:    len(sessions),
		PoolCapacity:      r.pool.Capacity(),
		ControlPlaneStale: r.revocation.ControlPlaneStale(r.nowFn()),
		TotalRxBytes:      r.totalRxBytes.Load(),
		TotalTxBytes:      r.totalTxBytes.Load(),
		Sessions:          sessions,
	}
}

func (r *Router) removeSessionLocked(sess *Session) {
	if cur, ok := r.byID[sess.ID]; ok && cur == sess {
		delete(r.byID, sess.ID)
	}
	if cur, ok := r.byIP[sess.AssignedIP]; ok && cur == sess {
		delete(r.byIP, sess.AssignedIP)
	}
	if cur, ok := r.byDevice[sess.DeviceSHA256]; ok && cur == sess {
		delete(r.byDevice, sess.DeviceSHA256)
	}
}
