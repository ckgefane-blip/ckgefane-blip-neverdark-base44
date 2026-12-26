package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type ackRecord struct {
	NodeID      string `json:"nodeId"`
	Version     string `json:"version"`
	ClientCount int    `json:"clientCount"`
	OK          bool   `json:"ok"`
	Error       string `json:"error"`
}

func testXrayJSON(legacy string) []byte {
	return []byte(`{
  "inbounds": [
    {
      "tag": "r1-reality",
      "protocol": "vless",
      "settings": { "clients": [{ "id": "` + legacy + `", "flow": "xtls-rprx-vision" }] }
    },
    {
      "tag": "r3-xhttp",
      "protocol": "vless",
      "settings": { "clients": [{ "id": "` + legacy + `" }] }
    }
  ]
}`)
}

func TestNodeSyncCLISuccessAndIdempotent(t *testing.T) {
	var mu sync.Mutex
	var acks []ackRecord
	const (
		secret     = "sync-secret"
		legacyUUID = "00000000-0000-4000-8000-000000000001"
		custUUID   = "11111111-1111-4111-8111-111111111111"
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Node-Secret") != secret {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v1/node/clients" {
			_ = json.NewEncoder(w).Encode(map[string]any{"uuids": []string{custUUID}})
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/v1/node/clients/ack" {
			var a ackRecord
			_ = json.NewDecoder(r.Body).Decode(&a)
			mu.Lock()
			acks = append(acks, a)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	cfgPath := filepath.Join(t.TempDir(), "xray.json")
	if err := os.WriteFile(cfgPath, testXrayJSON(legacyUUID), 0o600); err != nil {
		t.Fatal(err)
	}

	reloads := 0
	cfg := config{
		NodeID: "gb-01", ControlPlaneURL: srv.URL, NodeSecret: secret,
		XrayConfigPath: cfgPath, LegacySharedUUID: legacyUUID, HTTPClient: srv.Client(),
		ReloadFn: func(context.Context, string) error { reloads++; return nil },
	}

	ver, changed, count, err := runSync(context.Background(), cfg)
	if err != nil || !changed || count != 1 || ver == "" {
		t.Fatalf("first sync failed: ver=%q changed=%v count=%d err=%v", ver, changed, count, err)
	}
	if reloads != 1 {
		t.Fatalf("expected 1 reload, got %d", reloads)
	}
	raw, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(raw), custUUID) || !strings.Contains(string(raw), legacyUUID) || !strings.Contains(string(raw), "xtls-rprx-vision") {
		t.Fatalf("reconciled config missing expected entries: %s", string(raw))
	}

	// Second run must be a no-op (no reload).
	_, changed2, _, err := runSync(context.Background(), cfg)
	if err != nil || changed2 || reloads != 1 {
		t.Fatalf("expected idempotent no-op: changed=%v reloads=%d err=%v", changed2, reloads, err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(acks) != 2 || !acks[0].OK || !acks[1].OK || acks[0].NodeID != "gb-01" {
		t.Fatalf("unexpected acks: %+v", acks)
	}
}

func TestNodeSyncCLIReloadFailureRollbackAndAck(t *testing.T) {
	var acks []ackRecord
	const (
		secret     = "sync-secret"
		legacyUUID = "00000000-0000-4000-8000-000000000001"
		custUUID   = "22222222-2222-4222-8222-222222222222"
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/v1/node/clients" {
			_ = json.NewEncoder(w).Encode(map[string]any{"uuids": []string{custUUID}})
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/v1/node/clients/ack" {
			var a ackRecord
			_ = json.NewDecoder(r.Body).Decode(&a)
			acks = append(acks, a)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	cfgPath := filepath.Join(t.TempDir(), "xray.json")
	orig := testXrayJSON(legacyUUID)
	if err := os.WriteFile(cfgPath, orig, 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := config{
		NodeID: "se-02", ControlPlaneURL: srv.URL, NodeSecret: secret,
		XrayConfigPath: cfgPath, LegacySharedUUID: legacyUUID, HTTPClient: srv.Client(),
		ReloadFn: func(context.Context, string) error { return errors.New("systemctl reload failed") },
	}
	if _, _, _, err := runSync(context.Background(), cfg); err == nil {
		t.Fatal("expected reload failure error")
	}
	after, _ := os.ReadFile(cfgPath)
	if strings.Contains(string(after), custUUID) || !strings.Contains(string(after), legacyUUID) {
		t.Fatalf("config was not rolled back after reload failure: %s", string(after))
	}
	if len(acks) != 1 || acks[0].OK || !strings.Contains(acks[0].Error, "reload failed") {
		t.Fatalf("expected failure ACK, got %+v", acks)
	}
}

func TestLoadEnvFileRespectsExistingEnv(t *testing.T) {
	p := filepath.Join(t.TempDir(), "node-sync.env")
	if err := os.WriteFile(p, []byte("NODE_ID=se-02\nCONTROL_PLANE_URL=https://api.otsi.cc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NODE_ID", "gb-01")
	_ = os.Unsetenv("CONTROL_PLANE_URL")
	if err := loadEnvFile(p, false); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("NODE_ID"); got != "gb-01" {
		t.Fatalf("expected existing NODE_ID preserved, got %q", got)
	}
	if got := os.Getenv("CONTROL_PLANE_URL"); got != "https://api.otsi.cc" {
		t.Fatalf("expected CONTROL_PLANE_URL loaded, got %q", got)
	}
}
