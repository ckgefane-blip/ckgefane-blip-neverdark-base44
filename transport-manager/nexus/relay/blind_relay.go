// Package relay implements a blind, allowlist-enforced UDP packet forwarder
// for NEXUS volunteer relays. Relays only forward opaque encrypted packets to
// registered NEVERDARK exit gateways and never act as open internet exits.
package relay

import (
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
)

var ErrGatewayNotAllowlisted = errors.New("destination gateway not in relay allowlist")

// BlindRelay forwards opaque datagrams between clients and allowlisted gateways.
type BlindRelay struct {
	mu        sync.RWMutex
	allowlist map[string]*net.UDPAddr
	listen    *net.UDPConn
	relayed   atomic.Uint64
	dropped   atomic.Uint64
}

// NewBlindRelay creates a BlindRelay bound to listenAddr with the given allowlisted gateway addresses.
func NewBlindRelay(listenAddr string, gateways []string) (*BlindRelay, error) {
	allow := make(map[string]*net.UDPAddr, len(gateways))
	for _, g := range gateways {
		ua, err := net.ResolveUDPAddr("udp", g)
		if err != nil {
			return nil, err
		}
		allow[ua.String()] = ua
	}
	la, err := net.ResolveUDPAddr("udp", listenAddr)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp", la)
	if err != nil {
		return nil, err
	}
	return &BlindRelay{
		allowlist: allow,
		listen:    conn,
	}, nil
}

// Addr returns the local bound address.
func (r *BlindRelay) Addr() string {
	return r.listen.LocalAddr().String()
}

// Close closes the relay socket.
func (r *BlindRelay) Close() error {
	return r.listen.Close()
}

// Stats returns (relayedBytes, droppedPackets).
func (r *BlindRelay) Stats() (uint64, uint64) {
	return r.relayed.Load(), r.dropped.Load()
}

// ForwardOpaque sends payload to targetGateway ONLY if targetGateway is in the allowlist.
func (r *BlindRelay) ForwardOpaque(ctx context.Context, targetGateway string, payload []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.RLock()
	gwAddr, ok := r.allowlist[targetGateway]
	r.mu.RUnlock()
	if !ok {
		r.dropped.Add(1)
		return nil, ErrGatewayNotAllowlisted
	}
	upstream, err := net.DialUDP("udp", nil, gwAddr)
	if err != nil {
		return nil, err
	}
	defer upstream.Close()
	if dl, has := ctx.Deadline(); has {
		_ = upstream.SetDeadline(dl)
	}
	if _, err := upstream.Write(payload); err != nil {
		return nil, err
	}
	r.relayed.Add(uint64(len(payload)))
	buf := make([]byte, 2048)
	n, err := upstream.Read(buf)
	if err != nil {
		return nil, err
	}
	r.relayed.Add(uint64(n))
	return buf[:n], nil
}
