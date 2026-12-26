package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func sampleXrayConfig(sharedUUID string) []byte {
	return []byte(`{
  "inbounds": [
    {
      "tag": "r1-reality",
      "port": 443,
      "protocol": "vless",
      "settings": {
        "clients": [
          { "id": "` + sharedUUID + `", "flow": "xtls-rprx-vision" }
        ]
      }
    },
    {
      "tag": "r3-xhttp",
      "port": 8443,
      "protocol": "vless",
      "settings": {
        "clients": [
          { "id": "` + sharedUUID + `" }
        ]
      }
    }
  ]
}`)
}

func inboundClientIDs(t *testing.T, path, tag string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Inbounds []struct {
			Tag      string `json:"tag"`
			Settings struct {
				Clients []struct {
					ID   string `json:"id"`
					Flow string `json:"flow"`
				} `json:"clients"`
			} `json:"settings"`
		} `json:"inbounds"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	for _, ib := range cfg.Inbounds {
		if ib.Tag != tag {
			continue
		}
		out := make([]string, 0, len(ib.Settings.Clients))
		for _, c := range ib.Settings.Clients {
			if tag == "r1-reality" && c.Flow != "xtls-rprx-vision" {
				t.Fatalf("r1-reality client %s lost xtls-rprx-vision flow", c.ID)
			}
			out = append(out, c.ID)
		}
		return out
	}
	t.Fatalf("inbound tag %s not found", tag)
	return nil
}

func containsID(ids []string, want string) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

func TestNodeSyncLifecycleConvergenceAndRecovery(t *testing.T) {
	t.Setenv("NODE_SYNC_SECRET", "test-node-secret")
	t.Setenv("ADMIN_SECRET", "test-admin-secret")
	globalNodeSync.mu.Lock()
	globalNodeSync.nodes = make(map[string]NodeSyncStatus)
	globalNodeSync.mu.Unlock()

	dir := t.TempDir()
	store, err := NewStore(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(store)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	const legacyUUID = "00000000-0000-4000-8000-000000000001"
	gbCfg := filepath.Join(dir, "gb-01.json")
	seCfg := filepath.Join(dir, "se-02.json")
	if err := os.WriteFile(gbCfg, sampleXrayConfig(legacyUUID), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(seCfg, sampleXrayConfig(legacyUUID), 0o600); err != nil {
		t.Fatal(err)
	}

	gbReloads, seReloads := 0, 0
	failSE := false
	gbSync := nodeSyncConfig{
		NodeID: "gb-01", ControlPlaneURL: ts.URL, NodeSecret: "test-node-secret",
		XrayConfigPath: gbCfg, LegacySharedUUID: legacyUUID, HTTPClient: ts.Client(),
		ReloadFn: func(string) error { gbReloads++; return nil },
	}
	seSync := nodeSyncConfig{
		NodeID: "se-02", ControlPlaneURL: ts.URL, NodeSecret: "test-node-secret",
		XrayConfigPath: seCfg, LegacySharedUUID: legacyUUID, HTTPClient: ts.Client(),
		ReloadFn: func(string) error {
			if failSE {
				return errors.New("se-02 xray reload timeout")
			}
			seReloads++
			return nil
		},
	}

	checkAdminConverged := func(want bool) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/v1/admin/node-sync", nil)
		req.Header.Set("X-Admin-Secret", "test-admin-secret")
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out struct {
			Converged bool `json:"converged"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		if out.Converged != want {
			t.Fatalf("admin converged=%v, want %v", out.Converged, want)
		}
	}

	// 1. Provision new customer.
	now := time.Now().UTC()
	acc := store.RegisterAccount("dev-ns-1", "Phone", "android")
	if _, _, err := store.ApplyPlanGrantForOrder("ns_ord_1", acc.Key, 3, "PLUS", now); err != nil {
		t.Fatal(err)
	}
	cust, _ := store.GetAccount(acc.Key, "", "", "")
	if cust.SubUUID == "" {
		t.Fatal("expected SubUUID allocated on grant")
	}

	// 2. Both nodes receive the UUID + keep legacy shared UUID + preserve flow.
	if _, changed, err := syncNodeOnce(context.Background(), gbSync); err != nil || !changed {
		t.Fatalf("gb-01 initial sync: changed=%v err=%v", changed, err)
	}
	if _, changed, err := syncNodeOnce(context.Background(), seSync); err != nil || !changed {
		t.Fatalf("se-02 initial sync: changed=%v err=%v", changed, err)
	}
	for _, p := range []string{gbCfg, seCfg} {
		r1 := inboundClientIDs(t, p, "r1-reality")
		r3 := inboundClientIDs(t, p, "r3-xhttp")
		if !containsID(r1, cust.SubUUID) || !containsID(r1, legacyUUID) || !containsID(r3, cust.SubUUID) {
			t.Fatalf("%s missing expected UUIDs: r1=%v r3=%v", p, r1, r3)
		}
	}
	checkAdminConverged(true)

	// 3. Idempotent retry after restart triggers zero reloads.
	prevGBReloads := gbReloads
	if _, changed, err := syncNodeOnce(context.Background(), gbSync); err != nil || changed {
		t.Fatalf("expected idempotent no-op sync, changed=%v err=%v", changed, err)
	}
	if gbReloads != prevGBReloads {
		t.Fatal("expected no reload when already converged")
	}

	// 4. Renewal preserves the same UUID (no duplicate entries).
	if _, _, err := store.ApplyPlanGrantForOrder("ns_ord_2", acc.Key, 5, "FAMILY", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, changed, err := syncNodeOnce(context.Background(), gbSync); err != nil || changed {
		t.Fatalf("renewal should preserve UUID without node churn: changed=%v err=%v", changed, err)
	}

	// 5. Temporary se-02 failure on a second customer must NOT report converged.
	acc2 := store.RegisterAccount("dev-ns-2", "Tablet", "android")
	if _, _, err := store.ApplyPlanGrantForOrder("ns_ord_3", acc2.Key, 1, "SOLO", now); err != nil {
		t.Fatal(err)
	}
	cust2, _ := store.GetAccount(acc2.Key, "", "", "")
	failSE = true
	if _, _, err := syncNodeOnce(context.Background(), gbSync); err != nil {
		t.Fatalf("gb-01 sync should succeed while se-02 is down: %v", err)
	}
	if _, _, err := syncNodeOnce(context.Background(), seSync); err == nil {
		t.Fatal("expected se-02 sync failure when ReloadFn fails")
	}
	checkAdminConverged(false)
	// Confirm se-02 rolled back its config on reload failure.
	if containsID(inboundClientIDs(t, seCfg, "r1-reality"), cust2.SubUUID) {
		t.Fatal("se-02 kept unverified UUID after reload failure")
	}

	// Recovery: se-02 retries and converges cleanly.
	failSE = false
	if _, changed, err := syncNodeOnce(context.Background(), seSync); err != nil || !changed {
		t.Fatalf("se-02 recovery failed: changed=%v err=%v", changed, err)
	}
	checkAdminConverged(true)

	// 6. Administrative revocation removes cust2 immediately from both nodes.
	if err := store.RevokeAccountAccess(acc2.Key); err != nil {
		t.Fatal(err)
	}
	if _, _, err := syncNodeOnce(context.Background(), gbSync); err != nil {
		t.Fatal(err)
	}
	if _, _, err := syncNodeOnce(context.Background(), seSync); err != nil {
		t.Fatal(err)
	}
	if containsID(inboundClientIDs(t, gbCfg, "r1-reality"), cust2.SubUUID) || containsID(inboundClientIDs(t, seCfg, "r1-reality"), cust2.SubUUID) {
		t.Fatal("revoked UUID still present on exit node")
	}
	if !containsID(inboundClientIDs(t, gbCfg, "r1-reality"), cust.SubUUID) {
		t.Fatal("non-revoked customer was wrongly removed")
	}

	// 7. Expiration removes cust1 from both nodes while keeping legacyUUID.
	store.mu.Lock()
	store.state.Accounts[acc.Key].ExpiresAt = now.Add(-time.Minute)
	store.mu.Unlock()
	if _, _, err := syncNodeOnce(context.Background(), gbSync); err != nil {
		t.Fatal(err)
	}
	if _, _, err := syncNodeOnce(context.Background(), seSync); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{gbCfg, seCfg} {
		r1 := inboundClientIDs(t, p, "r1-reality")
		if containsID(r1, cust.SubUUID) {
			t.Fatalf("%s retained expired UUID", p)
		}
		if !containsID(r1, legacyUUID) {
			t.Fatalf("%s dropped legacy shared UUID during migration", p)
		}
	}
	checkAdminConverged(true)
}
