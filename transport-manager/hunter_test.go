package transportmanager

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestParseCandidateListMultiURI(t *testing.T) {
	raw := `
# Primary & fallback bridges
vless://11111111-1111-1111-1111-111111111111@203.0.113.10:443?security=reality&sni=www.cloudflare.com&pbk=abc&sid=01#Edge-A
trojan://pass@203.0.113.20:8443?sni=cdn.example.com#Edge-B
`
	list, err := ParseCandidateList(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 candidates, got %d", len(list))
	}
}

func TestHunterSelectsWorkingOverBlocked(t *testing.T) {
	h := &Hunter{health: make(map[string]*CandidateHealth)}
	c1 := &ParsedEndpoint{Protocol: "vless", Host: "203.0.113.1", Port: 443, Label: "Blocked-Node"}
	c2 := &ParsedEndpoint{Protocol: "trojan", Host: "203.0.113.2", Port: 8443, Label: "Fast-Bridge"}
	c3 := &ParsedEndpoint{Protocol: "vless", Host: "203.0.113.3", Port: 443, Label: "Slow-Bridge"}

	best, lat, err := h.HuntBestCandidate([]*ParsedEndpoint{c1, c2, c3}, nil, func(ctx context.Context, ep *ParsedEndpoint, p SocketProtector) (int64, error) {
		switch ep.Host {
		case "203.0.113.1":
			return 0, errors.New("connection reset by DPI")
		case "203.0.113.2":
			return 32, nil
		default:
			return 180, nil
		}
	})
	if err != nil {
		t.Fatalf("unexpected hunt error: %v", err)
	}
	if best.Label != "Fast-Bridge" || lat != 32 {
		t.Fatalf("expected Fast-Bridge (32ms), got %s (%dms)", best.Label, lat)
	}
}

func TestHunterBlackoutBackoff(t *testing.T) {
	if d := BlackoutBackoff(1, "battery"); d != 10*time.Second {
		t.Fatalf("expected 10s battery backoff, got %v", d)
	}
	if d := BlackoutBackoff(4, "reliability"); d != 30*time.Second {
		t.Fatalf("expected 30s reliability cap, got %v", d)
	}
}
