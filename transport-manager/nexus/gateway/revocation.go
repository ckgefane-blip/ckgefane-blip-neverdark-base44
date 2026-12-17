package gateway

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

// RevocationList tracks revoked device certificate fingerprints and control-plane freshness.
type RevocationList struct {
	mu       sync.RWMutex
	revoked  map[[32]byte]struct{}
	lastSync time.Time
	maxStale time.Duration
	onRevoke func([32]byte)
}

// NewRevocationList creates a revocation tracker. maxStale <= 0 disables staleness tracking.
func NewRevocationList(maxStale time.Duration, onRevoke func([32]byte)) *RevocationList {
	if maxStale == 0 {
		maxStale = 60 * time.Second
	}
	return &RevocationList{
		revoked:  make(map[[32]byte]struct{}),
		maxStale: maxStale,
		onRevoke: onRevoke,
	}
}

// Revoke marks a device certificate SHA-256 fingerprint as revoked immediately.
func (r *RevocationList) Revoke(sha [32]byte) {
	r.mu.Lock()
	r.revoked[sha] = struct{}{}
	cb := r.onRevoke
	r.mu.Unlock()
	if cb != nil {
		cb(sha)
	}
}

// ReplaceSet replaces the full revocation set (used by control-plane polling)
// and invokes onRevoke for every currently revoked fingerprint.
func (r *RevocationList) ReplaceSet(hexFingerprints []string, syncedAt time.Time) {
	next := make(map[[32]byte]struct{}, len(hexFingerprints))
	for _, h := range hexFingerprints {
		raw, err := hex.DecodeString(strings.TrimSpace(h))
		if err != nil || len(raw) != sha256.Size {
			continue
		}
		var fp [32]byte
		copy(fp[:], raw)
		next[fp] = struct{}{}
	}
	r.mu.Lock()
	r.revoked = next
	r.lastSync = syncedAt
	cb := r.onRevoke
	r.mu.Unlock()

	if cb != nil {
		for fp := range next {
			cb(fp)
		}
	}
}

// IsAuthorized checks certificate validity window and revocation status.
// Expired certificates are always refused, even when the control plane is unreachable.
func (r *RevocationList) IsAuthorized(cert *x509.Certificate, now time.Time) (bool, string) {
	if cert == nil {
		return false, "missing_certificate"
	}
	if now.Before(cert.NotBefore) {
		return false, "cert_not_yet_valid"
	}
	if now.After(cert.NotAfter) {
		return false, "cert_expired"
	}
	fp := sha256.Sum256(cert.Raw)
	r.mu.RLock()
	_, isRevoked := r.revoked[fp]
	r.mu.RUnlock()
	if isRevoked {
		return false, "cert_revoked"
	}
	return true, ""
}

// ControlPlaneStale reports whether the last successful sync exceeded maxStale.
func (r *RevocationList) ControlPlaneStale(now time.Time) bool {
	r.mu.RLock()
	last := r.lastSync
	maxStale := r.maxStale
	r.mu.RUnlock()
	if maxStale <= 0 || last.IsZero() {
		return false
	}
	return now.Sub(last) > maxStale
}

// PollHTTP periodically fetches revoked SHA-256 fingerprints from the control plane.
// Expected JSON: {"revoked_sha256": ["<64-hex>", ...]}
func PollHTTP(ctx context.Context, url string, interval time.Duration, client *http.Client, list *RevocationList) {
	if url == "" || list == nil {
		return
	}
	if interval <= 0 || interval > 30*time.Second {
		interval = 15 * time.Second
	}
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	fetchOnce := func() {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return
		}
		resp, err := client.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return
		}
		var payload struct {
			RevokedSHA256 []string `json:"revoked_sha256"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
			return
		}
		list.ReplaceSet(payload.RevokedSHA256, time.Now())
	}

	fetchOnce()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			fetchOnce()
		}
	}
}
