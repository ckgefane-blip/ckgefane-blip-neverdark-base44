package connectip

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"time"
)

// Connection carries the selected transport label ("h3" or "h2"). HTTP/2 callers
// can expose reduced resilience because it has no unreliable datagrams.
type Connection struct {
	*Tunnel
	Carrier string
	stop    context.CancelFunc
	closer  io.Closer
}

// NewConnection wraps an already established tunnel so callers that dialled a
// single carrier directly can use the same type as DialLadder.
func NewConnection(t *Tunnel, carrier string, c io.Closer) *Connection {
	return &Connection{Tunnel: t, Carrier: carrier, stop: func() {}, closer: c}
}

// LabConnection is an alias for Connection preserved for backwards compatibility.
type LabConnection = Connection

func (c *Connection) Close() error {
	c.stop()
	return c.closer.Close()
}

type candidateResult struct {
	connection *Connection
	err        error
}

// DialLabLadder is preserved as an alias for DialLadder.
func DialLabLadder(ctx context.Context, authority string, config *tls.Config, delay time.Duration) (*Connection, error) {
	return DialLadder(ctx, authority, config, delay)
}

// DialLadder starts QUIC first and starts HTTP/2 after the delay or a QUIC
// error. Both handshakes use the same verified hybrid security profile.
func DialLadder(ctx context.Context, authority string, config *tls.Config, delay time.Duration) (*Connection, error) {
	if delay < 0 {
		return nil, errors.New("carrier delay cannot be negative")
	}
	quicCtx, stopQUIC := context.WithCancel(ctx)
	tcpCtx, stopTCP := context.WithCancel(ctx)
	quicResult := make(chan candidateResult, 1)
	tcpResult := make(chan candidateResult, 1)
	go func() {
		c, err := Dial(quicCtx, authority, config)
		if err != nil {
			stopQUIC()
			quicResult <- candidateResult{err: err}
			return
		}
		quicResult <- candidateResult{connection: &LabConnection{Tunnel: c.Tunnel, Carrier: "h3", stop: stopQUIC, closer: c}}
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
			c, err := DialHTTP2(tcpCtx, authority, config)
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
