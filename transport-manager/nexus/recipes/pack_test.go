package recipes

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"
	"time"
)

func TestRecipePackSignVerifyShareAndLifeline(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	now := time.Now().UTC()

	pack := &RecipePack{
		PackID:    "pack-2026-12-07-01",
		Version:   1,
		IssuedAt:  now,
		ExpiresAt: now.Add(7 * 24 * time.Hour),
		Recipes: []Recipe{{
			ID:             "lon-h3-primary",
			Engine:         "nexus-h3",
			Gateways:       []string{"178.128.41.48"},
			Port:           443,
			TLSProfile:     "nexus-1.0-pq",
			RelayOption:    "none",
			Timing:         TimingConfig{RaceDelayMs: 250, DialTimeoutMs: 4000, VerifyTimeoutMs: 5000},
			Priority:       100,
			NetworkFilters: []string{"*"},
		}},
	}

	// Unsigned must fail.
	if err := pack.Verify(pub, now); !errors.Is(err, ErrMissingSignature) {
		t.Fatalf("expected ErrMissingSignature, got %v", err)
	}

	if err := pack.Sign(priv); err != nil {
		t.Fatal(err)
	}
	if err := pack.Verify(pub, now); err != nil {
		t.Fatalf("Verify valid pack: %v", err)
	}

	// Unknown key must fail.
	if err := pack.Verify(otherPub, now); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected ErrInvalidSignature for wrong key, got %v", err)
	}

	// Expired must fail.
	if err := pack.Verify(pub, now.Add(8*24*time.Hour)); !errors.Is(err, ErrPackExpired) {
		t.Fatalf("expected ErrPackExpired, got %v", err)
	}

	// Lifeline Share (.ndpack) round-trip + tamper check.
	ndBytes, err := pack.ExportNDPack()
	if err != nil {
		t.Fatal(err)
	}
	imported, err := ImportNDPack(ndBytes, pub, now)
	if err != nil || imported.PackID != pack.PackID {
		t.Fatalf("ImportNDPack failed: %v", err)
	}

	// Lifeline ordered resolution: channel 1 fails, channel 2 returns tampered, channel 3 succeeds.
	tampered := append([]byte(nil), ndBytes...)
	tampered[15] ^= 0xFF
	resolved, source, err := ResolveLifeline(context.Background(), pub, now, []LifelineChannel{
		{Name: "cached", Fetch: func(context.Context) ([]byte, error) { return nil, errors.New("miss") }},
		{Name: "alt_domain", Fetch: func(context.Context) ([]byte, error) { return tampered, nil }},
		{Name: "apk_bootstrap", Fetch: func(context.Context) ([]byte, error) { return ndBytes, nil }},
	})
	if err != nil || source != "apk_bootstrap" || resolved.PackID != pack.PackID {
		t.Fatalf("ResolveLifeline got source=%q err=%v", source, err)
	}
}
