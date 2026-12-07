// Package recipes implements Ed25519-signed NEXUS Recipe Packs,
// ordered Lifeline channel resolution, and Lifeline Share (.ndpack) import/export.
package recipes

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

var (
	ErrMissingSignature = errors.New("recipe pack missing signature")
	ErrInvalidSignature = errors.New("recipe pack signature invalid")
	ErrPackExpired      = errors.New("recipe pack expired")
)

// TimingConfig bounds handshake and verification timeouts for a recipe.
type TimingConfig struct {
	RaceDelayMs     int `json:"raceDelayMs"`
	DialTimeoutMs   int `json:"dialTimeoutMs"`
	VerifyTimeoutMs int `json:"verifyTimeoutMs"`
}

// Recipe defines a prioritized connection strategy.
type Recipe struct {
	ID             string       `json:"id"`
	Engine         string       `json:"engine"`
	Gateways       []string     `json:"gateways"`
	Port           int          `json:"port"`
	TLSProfile     string       `json:"tlsProfile"`
	Hostnames      []string     `json:"hostnames,omitempty"`
	RelayOption    string       `json:"relayOption"`
	Timing         TimingConfig `json:"timing"`
	Priority       int          `json:"priority"`
	NetworkFilters []string     `json:"networkFilters"`
}

// RecipePack is a signed bundle of recipes.
type RecipePack struct {
	PackID    string    `json:"packId"`
	Version   int       `json:"version"`
	IssuedAt  time.Time `json:"issuedAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	Recipes   []Recipe  `json:"recipes"`
	Signature string    `json:"signature,omitempty"`
}

func (p *RecipePack) canonicalBytes() ([]byte, error) {
	clone := *p
	clone.Signature = ""
	return json.Marshal(clone)
}

// Sign computes and sets the base64 Ed25519 signature over the canonical JSON.
func (p *RecipePack) Sign(priv ed25519.PrivateKey) error {
	if len(priv) != ed25519.PrivateKeySize {
		return errors.New("invalid Ed25519 private key")
	}
	msg, err := p.canonicalBytes()
	if err != nil {
		return err
	}
	sig := ed25519.Sign(priv, msg)
	p.Signature = base64.StdEncoding.EncodeToString(sig)
	return nil
}

// Verify checks Ed25519 signature and expiry against pub and now.
func (p *RecipePack) Verify(pub ed25519.PublicKey, now time.Time) error {
	if len(pub) != ed25519.PublicKeySize {
		return ErrInvalidSignature
	}
	if p.Signature == "" {
		return ErrMissingSignature
	}
	if !p.ExpiresAt.After(now) {
		return ErrPackExpired
	}
	sig, err := base64.StdEncoding.DecodeString(p.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return ErrInvalidSignature
	}
	msg, err := p.canonicalBytes()
	if err != nil {
		return err
	}
	if !ed25519.Verify(pub, msg, sig) {
		return ErrInvalidSignature
	}
	return nil
}

// ExportNDPack serializes a verified pack for Lifeline Share (QR / .ndpack file).
func (p *RecipePack) ExportNDPack() ([]byte, error) {
	if p.Signature == "" {
		return nil, ErrMissingSignature
	}
	return json.Marshal(p)
}

// ImportNDPack parses and verifies a Lifeline Share (.ndpack / QR) payload.
func ImportNDPack(raw []byte, pub ed25519.PublicKey, now time.Time) (*RecipePack, error) {
	var pack RecipePack
	if err := json.Unmarshal(raw, &pack); err != nil {
		return nil, fmt.Errorf("invalid ndpack JSON: %w", err)
	}
	if err := pack.Verify(pub, now); err != nil {
		return nil, err
	}
	return &pack, nil
}

// LifelineChannel names one of the 6 ordered Lifeline delivery channels.
type LifelineChannel struct {
	Name  string
	Fetch func(ctx context.Context) ([]byte, error)
}

// ResolveLifeline tries ordered Lifeline channels until one yields a valid,
// unexpired, Ed25519-signed RecipePack.
func ResolveLifeline(ctx context.Context, pub ed25519.PublicKey, now time.Time, channels []LifelineChannel) (*RecipePack, string, error) {
	var errs []error
	for _, ch := range channels {
		if ch.Fetch == nil {
			continue
		}
		raw, err := ch.Fetch(ctx)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", ch.Name, err))
			continue
		}
		pack, err := ImportNDPack(raw, pub, now)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", ch.Name, err))
			continue
		}
		return pack, ch.Name, nil
	}
	return nil, "", errors.Join(errs...)
}

// HTTPChannel builds a LifelineChannel fetching from an HTTPS URL.
func HTTPChannel(name, url string, client *http.Client) LifelineChannel {
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	return LifelineChannel{
		Name: name,
		Fetch: func(ctx context.Context) ([]byte, error) {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
			if err != nil {
				return nil, err
			}
			resp, err := client.Do(req)
			if err != nil {
				return nil, err
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
			}
			var buf [256 * 1024]byte
			n, err := resp.Body.Read(buf[:])
			if n == 0 && err != nil {
				return nil, err
			}
			return buf[:n], nil
		},
	}
}
