// Package gateway implements the multi-session NEXUS CONNECT-IP gateway:
// IP pool allocation, per-session routing with bounded queues, anti-spoofing,
// byte accounting without destination logging, revocation enforcement, and drain.
package gateway

import (
	"errors"
	"net/netip"
	"sync"
)

var ErrPoolExhausted = errors.New("tunnel IP pool exhausted")

// IPPool allocates individual IPv4 /32 addresses from a configured CIDR block.
// The network address, gateway address (.1), and broadcast address are reserved.
type IPPool struct {
	mu      sync.Mutex
	prefix  netip.Prefix
	gateway netip.Addr
	hosts   []netip.Addr
	inUse   map[netip.Addr][32]byte
	sticky  map[[32]byte]netip.Addr
}

// NewIPPool builds a pool from a prefix such as 198.51.100.0/24.
// Gateway IP is the first usable host (.1) unless explicitly excluded.
func NewIPPool(prefix netip.Prefix) (*IPPool, error) {
	if !prefix.IsValid() || !prefix.Addr().Is4() || prefix.Bits() < 16 || prefix.Bits() > 30 {
		return nil, errors.New("IPPool requires an IPv4 CIDR between /16 and /30")
	}
	p := prefix.Masked()
	base := p.Addr().As4()
	hostBits := 32 - p.Bits()
	total := 1 << hostBits
	gw := addOffset4(base, 1)
	hosts := make([]netip.Addr, 0, total-3)
	for i := 2; i < total-1; i++ {
		hosts = append(hosts, addOffset4(base, uint32(i)))
	}
	return &IPPool{
		prefix:  p,
		gateway: gw,
		hosts:   hosts,
		inUse:   make(map[netip.Addr][32]byte),
		sticky:  make(map[[32]byte]netip.Addr),
	}, nil
}

// GatewayAddr returns the reserved gateway tunnel IP (.1).
func (p *IPPool) GatewayAddr() netip.Addr {
	return p.gateway
}

// Capacity returns the maximum number of concurrent client addresses.
func (p *IPPool) Capacity() int {
	return len(p.hosts)
}

// Allocate assigns an IPv4 address to deviceSHA256, preferring its prior address if free.
func (p *IPPool) Allocate(deviceSHA256 [32]byte) (netip.Addr, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if prev, ok := p.sticky[deviceSHA256]; ok {
		if owner, busy := p.inUse[prev]; !busy || owner == deviceSHA256 {
			p.inUse[prev] = deviceSHA256
			return prev, nil
		}
	}
	for _, candidate := range p.hosts {
		if _, busy := p.inUse[candidate]; !busy {
			p.inUse[candidate] = deviceSHA256
			p.sticky[deviceSHA256] = candidate
			return candidate, nil
		}
	}
	return netip.Addr{}, ErrPoolExhausted
}

// Reserve assigns a specific address (taken from the device certificate) to
// deviceSHA256. It fails if the address is outside the pool, is the gateway or
// network address, or is already held by a different device.
func (p *IPPool) Reserve(addr netip.Addr, deviceSHA256 [32]byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !addr.Is4() || !p.prefix.Contains(addr) || addr == p.gateway || addr == p.prefix.Addr() {
		return errors.New("address is not assignable from this pool")
	}
	last := addOffset4(p.prefix.Addr().As4(), uint32(1)<<(32-p.prefix.Bits())-1)
	if addr == last {
		return errors.New("address is the broadcast address")
	}
	if owner, busy := p.inUse[addr]; busy && owner != deviceSHA256 {
		return errors.New("address already in use by another device")
	}
	p.inUse[addr] = deviceSHA256
	p.sticky[deviceSHA256] = addr
	return nil
}

// Release frees an address when a session closes.
func (p *IPPool) Release(addr netip.Addr, deviceSHA256 [32]byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if owner, ok := p.inUse[addr]; ok && owner == deviceSHA256 {
		delete(p.inUse, addr)
	}
}

func addOffset4(base [4]byte, offset uint32) netip.Addr {
	v := uint32(base[0])<<24 | uint32(base[1])<<16 | uint32(base[2])<<8 | uint32(base[3])
	v += offset
	return netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)})
}
