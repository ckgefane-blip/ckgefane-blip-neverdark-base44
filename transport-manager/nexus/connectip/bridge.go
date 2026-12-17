package connectip

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"sync/atomic"
	"time"

	quic "github.com/apernet/quic-go"
)

// BridgeStats records packet counts and first-return latency for a running Bridge.
type BridgeStats struct {
	DevRead       atomic.Uint64
	TunSent       atomic.Uint64
	TunRecv       atomic.Uint64
	DevWrite      atomic.Uint64
	TunToGateway  atomic.Uint64
	FirstReturnMs atomic.Int64
}

// PacketDevice is a native packet interface. ReadPacket and WritePacket must
// stop promptly when their context is cancelled.
type PacketDevice interface {
	ReadPacket(context.Context, []byte) (int, error)
	WritePacket(context.Context, []byte) error
}

// Bridge moves packets in both directions between the tunnel and an OS packet
// interface. The caller supplies the registered device's assigned prefixes.
// At the gateway, the device is remote; at the client, it is local.
func Bridge(ctx context.Context, tunnel *Tunnel, dev PacketDevice, devicePrefixes []netip.Prefix, gateway bool) error {
	return BridgeWithStats(ctx, tunnel, dev, devicePrefixes, gateway, nil)
}

func BridgeWithStats(ctx context.Context, tunnel *Tunnel, dev PacketDevice, devicePrefixes []netip.Prefix, gateway bool, stats *BridgeStats) error {
	if tunnel == nil || dev == nil || len(devicePrefixes) == 0 {
		return errors.New("CONNECT-IP bridge requires a tunnel, packet device, and assigned IP addresses")
	}
	prefixes := append([]netip.Prefix(nil), devicePrefixes...)
	for i, prefix := range prefixes {
		if !prefix.IsValid() || prefix.Addr().Is4In6() || prefix.Bits() != prefix.Addr().BitLen() {
			return errors.New("assigned device addresses must be individual IPv4 or IPv6 addresses")
		}
		prefixes[i] = prefix.Masked()
	}
	startedAt := time.Now()
	if stats != nil {
		stats.FirstReturnMs.Store(-1)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 2)
	go func() {
		packet := make([]byte, 65575)
		for {
			n, err := dev.ReadPacket(ctx, packet)
			if err != nil {
				done <- fmt.Errorf("read packet device: %w", err)
				return
			}
			if n <= 0 || n > len(packet) || !assignedAddress(packet[:n], prefixes, !gateway) {
				continue
			}
			if stats != nil {
				stats.DevRead.Add(1)
				if _, dst, ok := PacketAddrs(packet[:n]); ok && dst == netip.AddrFrom4([4]byte{178, 128, 41, 48}) {
					stats.TunToGateway.Add(1)
				}
			}
			if err := tunnel.SendPacket(packet[:n]); err != nil {
				var tooLarge *quic.DatagramTooLargeError
				if errors.As(err, &tooLarge) {
					continue
				}
				done <- fmt.Errorf("send tunnel packet: %w", err)
				return
			}
			if stats != nil {
				stats.TunSent.Add(1)
			}
		}
	}()
	go func() {
		for {
			packet, err := tunnel.ReceivePacket(ctx)
			if errors.Is(err, ErrPacket) {
				continue
			}
			if err != nil {
				done <- fmt.Errorf("receive tunnel packet: %w", err)
				return
			}
			if !assignedAddress(packet, prefixes, gateway) {
				continue
			}
			if stats != nil {
				if stats.TunRecv.Add(1) == 1 {
					stats.FirstReturnMs.CompareAndSwap(-1, time.Since(startedAt).Milliseconds())
				}
			}
			if err := dev.WritePacket(ctx, packet); err != nil {
				done <- fmt.Errorf("write packet device: %w", err)
				return
			}
			if stats != nil {
				stats.DevWrite.Add(1)
			}
		}
	}()
	first := <-done
	cancel()
	<-done
	if ctx.Err() != nil && errors.Is(first, context.Canceled) {
		return context.Canceled
	}
	return first
}

// PacketAddrs validates an IPv4 or IPv6 packet and returns its source and destination addresses.
func PacketAddrs(packet []byte) (src, dst netip.Addr, ok bool) {
	if !validIPPacket(packet) {
		return netip.Addr{}, netip.Addr{}, false
	}
	offset, size := 12, 4
	if packet[0]>>4 == 6 {
		offset, size = 8, 16
	}
	s, ok1 := netip.AddrFromSlice(packet[offset : offset+size])
	d, ok2 := netip.AddrFromSlice(packet[offset+size : offset+2*size])
	if !ok1 || !ok2 || s.Is4In6() || d.Is4In6() {
		return netip.Addr{}, netip.Addr{}, false
	}
	return s, d, true
}

func assignedAddress(packet []byte, prefixes []netip.Prefix, source bool) bool {
	src, dst, ok := PacketAddrs(packet)
	if !ok {
		return false
	}
	addr := dst
	if source {
		addr = src
	}
	for _, prefix := range prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}
