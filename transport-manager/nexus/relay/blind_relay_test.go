package relay

import (
	"bytes"
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

func TestBlindRelayAllowlistAndOpaqueForward(t *testing.T) {
	gwConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer gwConn.Close()
	go func() {
		buf := make([]byte, 2048)
		for {
			n, peer, err := gwConn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			_, _ = gwConn.WriteToUDP(buf[:n], peer)
		}
	}()

	rel, err := NewBlindRelay("127.0.0.1:0", []string{gwConn.LocalAddr().String()})
	if err != nil {
		t.Fatal(err)
	}
	defer rel.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// Non-allowlisted destination must be rejected.
	if _, err := rel.ForwardOpaque(ctx, "1.1.1.1:53", []byte("blocked")); !errors.Is(err, ErrGatewayNotAllowlisted) {
		t.Fatalf("expected ErrGatewayNotAllowlisted, got %v", err)
	}

	// Allowlisted gateway forwards opaque ciphertext untouched.
	opaque := []byte{0xde, 0xad, 0xbe, 0xef, 0x01, 0x02}
	got, err := rel.ForwardOpaque(ctx, gwConn.LocalAddr().String(), opaque)
	if err != nil || !bytes.Equal(got, opaque) {
		t.Fatalf("ForwardOpaque got %x err=%v", got, err)
	}
	relayed, dropped := rel.Stats()
	if relayed == 0 || dropped != 1 {
		t.Fatalf("unexpected stats relayed=%d dropped=%d", relayed, dropped)
	}
}
