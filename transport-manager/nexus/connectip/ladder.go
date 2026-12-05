//go:build nexus_http2_lab && http2legacy

package connectip

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"time"
)

// LabConnection carries the selected transport label. HTTP/2 callers can
// expose reduced resilience because it has no unreliable datagrams.
type LabConnection struct {
	*Tunnel
	Carrier string
	stop    context.CancelFunc
	closer  io.Closer
	// quicClient is set only when Carrier is "h3"; it is the live QUIC
	// client, kept so the session can migrate paths (PreparePath, in
	// migration.go) after the ladder returns. The h2 carrier has no
	// migration path.
	quicClient *Client
}

func (c *LabConnection) Close() error {
	c.stop()
	return c.closer.Close()
}

// PreparePath probes a caller-owned socket on the ladder's QUIC
// connection (one-path-at-a-time migration, G3 mechanism). It fails on
// the h2 carrier, which has no QUIC connection to migrate. Lives here
// (not migration.go) because LabConnection is defined in this
// build-tagged file; without the lab tags this method does not exist.
func (c *LabConnection) PreparePath(ctx context.Context, socket *net.UDPConn) (*CandidatePath, error) {
	if c == nil || c.quicClient == nil {
		return nil, errors.New("migration needs the h3 carrier (this session is h2)")
	}
	return c.quicClient.PreparePath(ctx, socket)
}

type candidateResult struct {
	connection *LabConnection
	err        error
}

// Dial functions, so callers that must own their sockets (Android:
// VpnService.protect() before any packet leaves) can supply protected
// dialers. A nil dialer means the default (Dial / DialHTTP2).
type quicDialer func(ctx context.Context, authority string, config *tls.Config) (*Client, error)
type http2Dialer func(ctx context.Context, authority string, config *tls.Config) (*HTTP2Client, error)

// DialLabLadder starts QUIC first and starts HTTP/2 after the delay or a QUIC
// error. Both handshakes use the same verified hybrid security profile.
func DialLabLadder(ctx context.Context, authority string, config *tls.Config, delay time.Duration) (*LabConnection, error) {
	return DialLabLadderWithDialers(ctx, authority, config, delay, nil, nil)
}

// DialLabLadderWithDialers is DialLabLadder with caller-supplied dialers.
// The QUIC dialer owns its UDP socket for the session lifetime (the ladder
// never closes a winning dialer's socket; the loser is closed via
// LabConnection.Close). The HTTP/2 dialer owns its TCP connection likewise.
func DialLabLadderWithDialers(ctx context.Context, authority string, config *tls.Config, delay time.Duration, quicDial quicDialer, tcpDial http2Dialer) (*LabConnection, error) {
	if quicDial == nil {
		quicDial = Dial
	}
	if tcpDial == nil {
		tcpDial = DialHTTP2
	}
	if delay < 0 {
		return nil, errors.New("carrier delay cannot be negative")
	}
	quicCtx, stopQUIC := context.WithCancel(ctx)
	tcpCtx, stopTCP := context.WithCancel(ctx)
	quicResult := make(chan candidateResult, 1)
	tcpResult := make(chan candidateResult, 1)
	go func() {
		c, err := quicDial(quicCtx, authority, config)
		if err != nil {
			stopQUIC()
			quicResult <- candidateResult{err: err}
			return
		}
		quicResult <- candidateResult{connection: &LabConnection{Tunnel: c.Tunnel, Carrier: "h3", stop: stopQUIC, closer: c, quicClient: c}}
	}()
	timer := time.NewTimer(delay)
	defer timer.Stop()
	var quicErr, tcpErr error
	tcpStarted := false
	startTCP := func() {
		if tcpStarted {
			return
		}
		tcpStarted = true
		go func() {
			c, err := tcpDial(tcpCtx, authority, config)
			if err != nil {
				stopTCP()
				tcpResult <- candidateResult{err: err}
				return
			}
			tcpResult <- candidateResult{connection: &LabConnection{Tunnel: c.Tunnel, Carrier: "h2", stop: stopTCP, closer: c}}
		}()
	}
	clean := func(pending <-chan candidateResult) {
		go func() {
			if other := <-pending; other.connection != nil {
				_ = other.connection.Close()
			}
		}()
	}
	for {
		select {
		case <-ctx.Done():
			stopQUIC()
			stopTCP()
			if quicErr == nil {
				clean(quicResult)
			}
			if tcpStarted && tcpErr == nil {
				clean(tcpResult)
			}
			return nil, ctx.Err()
		case <-timer.C:
			startTCP()
		case r := <-quicResult:
			if r.connection != nil {
				stopTCP()
				if tcpStarted && tcpErr == nil {
					clean(tcpResult)
				}
				return r.connection, nil
			}
			quicErr = r.err
			startTCP()
		case r := <-tcpResult:
			if r.connection != nil {
				stopQUIC()
				if quicErr == nil {
					clean(quicResult)
				}
				return r.connection, nil
			}
			tcpErr = r.err
		}
		if quicErr != nil && tcpErr != nil {
			return nil, errors.Join(quicErr, tcpErr)
		}
	}
}
