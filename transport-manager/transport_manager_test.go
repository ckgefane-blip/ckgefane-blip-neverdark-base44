package transportmanager

import (
	"strings"
	"testing"

	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf/serial"
	_ "github.com/xtls/xray-core/main/distro/all"
)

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

type fakeProtector struct {
	allow bool
}

func (f fakeProtector) Protect(int32) bool { return f.allow }

func TestAtomicSocketProtectorLifecycle(t *testing.T) {
	clearActiveProtector()
	if err := protectRawFd(42); err == nil {
		t.Fatal("expected error when SocketProtector is nil")
	}

	setActiveProtector(fakeProtector{allow: false})
	if err := protectRawFd(42); err == nil {
		t.Fatal("expected error when Protect() returns false")
	}

	setActiveProtector(fakeProtector{allow: true})
	if err := protectRawFd(42); err != nil {
		t.Fatalf("unexpected error when Protect() returns true: %v", err)
	}

	clearActiveProtector()
	if err := protectRawFd(42); err == nil {
		t.Fatal("expected error after clearActiveProtector()")
	}
}

func TestStartTunnelRequiresProtector(t *testing.T) {
	err := StartTunnel(10, 1280, "vless://11111111-1111-1111-1111-111111111111@203.0.113.10:443?security=reality&sni=www.cloudflare.com&pbk=abc123&sid=01ab#Test", nil)
	if err == nil {
		t.Fatal("expected error when protector is nil")
	}
	StopTunnel()
}

func TestProxyHostnameUsesLocalhostDNS(t *testing.T) {
	uri := "vless://11111111-1111-1111-1111-111111111111@edge-sg1.otsi.cc:443?security=tls&type=ws&sni=edge-sg1.otsi.cc#NEVERDARK-SG-R4"
	ep, err := ParseConfigToXrayJSON(uri)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(ep.XrayJSON, `"full:edge-sg1.otsi.cc"`) || !strings.Contains(ep.XrayJSON, `"localhost"`) {
		t.Fatalf("expected localhost DNS rule for edge-sg1.otsi.cc, got %s", ep.XrayJSON)
	}
	if !strings.Contains(ep.XrayJSON, `"tcp://1.1.1.1"`) || !strings.Contains(ep.XrayJSON, `"::/0"`) {
		t.Fatalf("expected proxy DNS and ::/0 block rules, got %s", ep.XrayJSON)
	}
}

func TestBuildSplitRoutingRulesExplicitRuPolicy(t *testing.T) {
	noRu := BuildSplitRoutingRules(SplitRoutingOptions{BypassRuDomains: false})
	if len(noRu) != 4 {
		t.Fatalf("expected 4 base rules without .ru bypass, got %d", len(noRu))
	}
	withRu := BuildSplitRoutingRules(SplitRoutingOptions{
		BypassRuDomains:   true,
		EnabledCategories: []string{"banks"},
		CustomDomains:     []string{"example.local"},
	})
	if len(withRu) != 5 {
		t.Fatalf("expected 5 rules with .ru + banks + custom domain, got %d", len(withRu))
	}
}

func TestGeneratedXrayConfigLoadsInCore(t *testing.T) {
	uris := []string{
		"vless://11111111-1111-1111-1111-111111111111@203.0.113.10:443?security=reality&sni=www.microsoft.com&pbk=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&sid=01ab&fp=chrome&flow=xtls-rprx-vision#R1",
		"vless://11111111-1111-1111-1111-111111111111@edge-sg1.otsi.cc:443?security=tls&type=ws&sni=edge-sg1.otsi.cc#R4",
		"vless://11111111-1111-1111-1111-111111111111@lon1.otsi.cc:2053?encryption=none&security=tls&type=ws&sni=lon1.otsi.cc&host=lon1.otsi.cc&path=%2Fnd-ws-lon1#LON-WS",
		"vless://11111111-1111-1111-1111-111111111111@lon1.otsi.cc:2083?encryption=none&security=tls&type=xhttp&mode=packet-up&sni=lon1.otsi.cc&host=lon1.otsi.cc&path=%2Fnd-xh-lon1#LON-XHTTP",
	}
	for _, uri := range uris {
		ep, err := ParseConfigToXrayJSON(uri)
		if err != nil {
			t.Fatalf("ParseConfigToXrayJSON(%q) failed: %v", uri, err)
		}
		if strings.Contains(ep.XrayJSON, "geoip:") || strings.Contains(ep.XrayJSON, "geosite:") {
			t.Fatalf("generated config must not reference geoip/geosite .dat files: %s", ep.XrayJSON)
		}
		cfg, err := serial.LoadJSONConfig(strings.NewReader(ep.XrayJSON))
		if err != nil {
			t.Fatalf("serial.LoadJSONConfig failed: %v", err)
		}
		inst, err := core.New(cfg)
		if err != nil {
			t.Fatalf("core.New failed: %v", err)
		}
		_ = inst.Close()
	}
}
