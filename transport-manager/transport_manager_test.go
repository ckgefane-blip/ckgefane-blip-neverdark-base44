package transportmanager

import "testing"

func TestParseVlessRealityURI(t *testing.T) {
	uri := "vless://11111111-1111-1111-1111-111111111111@203.0.113.10:443?security=reality&sni=www.cloudflare.com&pbk=abc123&sid=01ab&fp=chrome&flow=xtls-rprx-vision#Germany-Edge"
	ep, err := ParseConfigToXrayJSON(uri)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ep.Protocol != "vless" || ep.Host != "203.0.113.10" || ep.Port != 443 || ep.Security != "reality" {
		t.Fatalf("unexpected parsed endpoint: %+v", ep)
	}
	if ep.Label != "Germany-Edge" {
		t.Fatalf("expected label Germany-Edge, got %q", ep.Label)
	}
}

func TestParseTrojanURI(t *testing.T) {
	uri := "trojan://secretpass@203.0.113.20:443?sni=example.com#UK-Edge"
	ep, err := ParseConfigToXrayJSON(uri)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ep.Protocol != "trojan" || ep.Port != 443 {
		t.Fatalf("unexpected parsed endpoint: %+v", ep)
	}
}

func TestStatusInitialDisconnected(t *testing.T) {
	snap := Status()
	if snap.State != "DISCONNECTED" || snap.Protected {
		t.Fatalf("expected DISCONNECTED/unprotected, got %+v", snap)
	}
}
