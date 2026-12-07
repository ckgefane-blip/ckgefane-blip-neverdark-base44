package weave

import (
	"bytes"
	"testing"
)

func TestMinRTTAndXORFECRecovery(t *testing.T) {
	best, ok := SelectMinRTT([]PathMetric{
		{ID: "wifi", RTTMs: 90, Healthy: true},
		{ID: "cell", RTTMs: 42, Healthy: true},
		{ID: "vpn2", RTTMs: 10, Healthy: false},
	})
	if !ok || best.ID != "cell" {
		t.Fatalf("expected cell, got %+v ok=%v", best, ok)
	}

	pkts := [][]byte{
		[]byte("packet-0-alpha"),
		[]byte("packet-1-bravo"),
		[]byte("packet-2-chars"),
	}
	parity, err := ComputeXORParity(pkts)
	if err != nil {
		t.Fatal(err)
	}

	// Drop packet 1 and recover it from {pkt0, pkt2, parity}.
	pktsWithLoss := [][]byte{pkts[0], nil, pkts[2]}
	recovered, err := RecoverMissingPacket(pktsWithLoss, parity, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(recovered, pkts[1]) {
		t.Fatalf("recovered %q != original %q", recovered, pkts[1])
	}
}
