package connectip

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
)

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
			if err := tunnel.SendPacket(packet[:n]); err != nil {
				done <- fmt.Errorf("send tunnel packet: %w", err)
				return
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
			if err := dev.WritePacket(ctx, packet); err != nil {
				done <- fmt.Errorf("write packet device: %w", err)
				return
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

func assignedAddress(packet []byte, prefixes []netip.Prefix, source bool) bool {
	if !validIPPacket(packet) {
		return false
	}
	offset, size := 12, 4
	if packet[0]>>4 == 6 {
		offset, size = 8, 16
	}
	if !source {
		offset += size
	}
	addr, ok := netip.AddrFromSlice(packet[offset : offset+size])
	if !ok || addr.Is4In6() {
		return false
	}
	for _, prefix := range prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}
