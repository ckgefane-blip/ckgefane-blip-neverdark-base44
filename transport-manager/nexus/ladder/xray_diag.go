package ladder

import (
	"context"
	"crypto/tls"
	"net"
	"time"

	"github.com/otsi/neverdark/transport-manager/nexus/connectip"
)

// XRayReport summarizes the measured reachability and latency of the current network.
type XRayReport struct {
	TimestampMs     int64  `json:"timestamp_ms"`
	TCP443Reachable bool   `json:"tcp443_reachable"`
	TCPTLSReachable bool   `json:"tcp_tls_reachable"`
	UDPReachable    bool   `json:"udp_reachable"`
	TCPHandshakeMs  int64  `json:"tcp_handshake_ms"`
	QUICHandshakeMs int64  `json:"quic_handshake_ms"`
	Classification  string `json:"classification"` // clean, udp_blocked, throttled, offline
}

// RunNetworkXRay probes TCP/TLS and UDP/QUIC reachability to targetAuthority
// within a bounded budget and classifies the network path.
func RunNetworkXRay(ctx context.Context, targetAuthority string, tlsCfg *tls.Config) XRayReport {
	rep := XRayReport{
		TimestampMs: time.Now().UnixMilli(),
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	// 1. Probe TCP 443 / TLS 1.3 reachability.
	t0 := time.Now()
	d := net.Dialer{Timeout: 1200 * time.Millisecond}
	rawConn, err := d.DialContext(probeCtx, "tcp", targetAuthority)
	if err == nil {
		rep.TCP443Reachable = true
		rep.TCPHandshakeMs = time.Since(t0).Milliseconds()
		if tlsCfg != nil {
			tc := tls.Client(rawConn, connectip.HTTP2TLSConfig(tlsCfg))
			if tc.HandshakeContext(probeCtx) == nil {
				rep.TCPTLSReachable = true
			}
			_ = tc.Close()
		} else {
			_ = rawConn.Close()
		}
	}

	// 2. Probe HTTP/3 QUIC reachability if TLS config is provided.
	if tlsCfg != nil {
		q0 := time.Now()
		qc, qerr := connectip.Dial(probeCtx, targetAuthority, tlsCfg)
		if qerr == nil {
			rep.UDPReachable = true
			rep.QUICHandshakeMs = time.Since(q0).Milliseconds()
			_ = qc.Close()
		}
	}

	switch {
	case !rep.TCP443Reachable && !rep.UDPReachable:
		rep.Classification = "offline"
	case !rep.UDPReachable && rep.TCP443Reachable:
		rep.Classification = "udp_blocked"
	case rep.QUICHandshakeMs > 600 || rep.TCPHandshakeMs > 600:
		rep.Classification = "throttled"
	default:
		rep.Classification = "clean"
	}
	return rep
}
