// Package weave implements the experimental NEXUS Weave research track:
// multipath MinRTT scheduling and XOR Forward Error Correction (FEC).
// RESEARCH TRACK ONLY — not enabled in production.
package weave

import "errors"

// PathMetric describes a candidate network path (e.g. Wi-Fi, Cellular).
type PathMetric struct {
	ID      string
	RTTMs   int64
	Healthy bool
}

// SelectMinRTT returns the healthy path with the lowest RTT.
func SelectMinRTT(paths []PathMetric) (PathMetric, bool) {
	var best PathMetric
	found := false
	for _, p := range paths {
		if !p.Healthy {
			continue
		}
		if !found || p.RTTMs < best.RTTMs {
			best = p
			found = true
		}
	}
	return best, found
}

// ComputeXORParity computes a single XOR parity packet over equal-or-shorter
// data packets (zero-padded to max length) for 1-of-N loss recovery.
func ComputeXORParity(packets [][]byte) ([]byte, error) {
	if len(packets) == 0 {
		return nil, errors.New("empty FEC block")
	}
	maxLen := 0
	for _, p := range packets {
		if len(p) > maxLen {
			maxLen = len(p)
		}
	}
	parity := make([]byte, maxLen)
	for _, p := range packets {
		for i, b := range p {
			parity[i] ^= b
		}
	}
	return parity, nil
}

// RecoverMissingPacket recovers a single lost packet at missingIdx using the
// remaining data packets and the XOR parity packet.
func RecoverMissingPacket(packets [][]byte, parity []byte, missingIdx int) ([]byte, error) {
	if missingIdx < 0 || missingIdx >= len(packets) {
		return nil, errors.New("invalid missingIdx")
	}
	rec := make([]byte, len(parity))
	copy(rec, parity)
	for i, p := range packets {
		if i == missingIdx {
			continue
		}
		for j, b := range p {
			if j < len(rec) {
				rec[j] ^= b
			}
		}
	}
	return rec, nil
}
