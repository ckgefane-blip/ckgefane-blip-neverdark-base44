package connectip

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"testing"

	"github.com/apernet/quic-go/quicvarint"
)

// Package 0 specification vectors verification.
func TestPackage0SpecVectors(t *testing.T) {
	// Vector 1: PATH_POLICY (type 0x4E5801, len 4, flags=0, mtu=1380, reserved=0)
	var b1 bytes.Buffer
	b1.Write(quicvarint.Append(nil, 0x4E5801))
	b1.Write(quicvarint.Append(nil, 4))
	b1.WriteByte(0x00)
	_ = binary.Write(&b1, binary.BigEndian, uint16(1380))
	b1.WriteByte(0x00)
	if got := hex.EncodeToString(b1.Bytes()); got != "804e58010400056400" {
		t.Fatalf("PATH_POLICY vector mismatch: got %s", got)
	}

	// Vector 2: DRAIN (type 0x4E5803, len 8, grace=30s, reason="maint")
	var b2 bytes.Buffer
	b2.Write(quicvarint.Append(nil, 0x4E5803))
	b2.Write(quicvarint.Append(nil, 8))
	_ = binary.Write(&b2, binary.BigEndian, uint16(30))
	b2.WriteByte(5)
	b2.WriteString("maint")
	if got := hex.EncodeToString(b2.Bytes()); got != "804e580308001e056d61696e74" {
		t.Fatalf("DRAIN vector mismatch: got %s", got)
	}

	// Vector 3: SEQ_CONTEXT (type 0x4E5804, len 6, context_id=1, window=256)
	var b3 bytes.Buffer
	b3.Write(quicvarint.Append(nil, 0x4E5804))
	b3.Write(quicvarint.Append(nil, 6))
	_ = binary.Write(&b3, binary.BigEndian, uint32(1))
	_ = binary.Write(&b3, binary.BigEndian, uint16(256))
	if got := hex.EncodeToString(b3.Bytes()); got != "804e580406000000010100" {
		t.Fatalf("SEQ_CONTEXT vector mismatch: got %s", got)
	}
}
