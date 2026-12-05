package connectip

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"
)

type packetQueue struct{ in, out chan []byte }

func (q packetQueue) ReadPacket(ctx context.Context, dst []byte) (int, error) {
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case packet := <-q.in:
		return copy(dst, packet), nil
	}
}
func (q packetQueue) WritePacket(ctx context.Context, packet []byte) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case q.out <- bytes.Clone(packet):
		return nil
	}
}
func (q packetQueue) SendDatagram(packet []byte) error {
	q.out <- bytes.Clone(packet)
	return nil
}
func (q packetQueue) ReceiveDatagram(ctx context.Context) ([]byte, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case packet := <-q.in:
		return packet, nil
	}
}

func TestBridgeEnforcesAssignedGatewayAddresses(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	tun := packetQueue{make(chan []byte, 4), make(chan []byte, 4)}
	wire := packetQueue{make(chan []byte, 4), make(chan []byte, 4)}
	done := make(chan error, 1)
	go func() {
		done <- Bridge(ctx, &Tunnel{stream: wire}, tun, []netip.Prefix{netip.MustParsePrefix("192.0.2.2/32")}, true)
	}()
	fromClient := []byte{0x45, 0, 0, 20, 0, 0, 0, 0, 64, 59, 0, 0, 192, 0, 2, 2, 198, 51, 100, 5}
	spoof := bytes.Clone(fromClient)
	spoof[15] = 3
	wire.in <- append([]byte{0}, spoof...)
	wire.in <- append([]byte{0}, fromClient...)
	reply := bytes.Clone(fromClient)
	copy(reply[12:16], fromClient[16:20])
	copy(reply[16:20], fromClient[12:16])
	wrongDest := bytes.Clone(reply)
	wrongDest[19] = 3
	tun.in <- wrongDest
	tun.in <- reply
	for _, check := range []struct {
		queue chan []byte
		want  []byte
	}{{tun.out, fromClient}, {wire.out, append([]byte{0}, reply...)}} {
		select {
		case got := <-check.queue:
			if !bytes.Equal(got, check.want) {
				t.Fatalf("forwarded packet %x, expected %x", got, check.want)
			}
		case <-ctx.Done():
			t.Fatal("packet never forwarded")
		}
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("bridge did not shut down")
	}
}
