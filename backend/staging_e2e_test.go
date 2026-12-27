package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestStagingCompleteCustomerJourney demonstrates all 14 steps of the
// integrated NEVERDARK customer journey in an isolated local environment
// (real Store, PayService, bpService, HTTP Server, Telegram bot handlers,
// and two simulated Xray nodes syncing over HTTP with NODE_SYNC_SECRET).
func TestStagingCompleteCustomerJourney(t *testing.T) {
	t.Setenv("PAYMENTS_V2_ENABLED", "true")
	t.Setenv("LAVA_ENABLED", "true")
	t.Setenv("ADMIN_SECRET", "staging-admin-secret")
	t.Setenv("NODE_SYNC_SECRET", "staging-node-secret")
	globalNodeSync.mu.Lock()
	globalNodeSync.nodes = make(map[string]NodeSyncStatus)
	globalNodeSync.mu.Unlock()

	dir := t.TempDir()
	store, err := NewStore(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(store)
	srv.bp()

	// Fake payment provider (no external network / no real money).
	fakeProv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/invoices") {
			_ = json.NewEncoder(w).Encode(map[string]any{"url": "https://staging-pay.example/inv/1", "id": "inv-stg-1"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "paid", "amount": "359.99", "currency": "RUB"})
	}))
	defer fakeProv.Close()
	srv.bpSvc.providers["lava_top"] = &bpHTTPProvider{
		id: "lava_top", baseURL: fakeProv.URL, apiKey: "k", webhookKey: "s", client: fakeProv.Client(),
	}

	// Real control-plane HTTP server for node sync + ACKs.
	cp := httptest.NewServer(srv.Handler())
	defer cp.Close()

	// Mocked Telegram Bot API capturing outbound messages.
	var mu sync.Mutex
	var sent []tgSentMessage
	mockTG := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sendMessage") {
			var m tgSentMessage
			_ = json.NewDecoder(r.Body).Decode(&m)
			mu.Lock()
			sent = append(sent, m)
			mu.Unlock()
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	}))
	defer mockTG.Close()

	const (
		customerID = int64(5001)
		adminID    = int64(9001)
		legacyUUID = "00000000-0000-4000-8000-000000000001"
	)
	bot := newSafeTelegramBot("staging-bot-token", "9001", "")
	bot.bp = srv.bp()
	bot.apiBase = mockTG.URL
	bot.client = mockTG.Client()

	// Two simulated Xray exit nodes (gb-01 and se-02).
	gbCfg := filepath.Join(dir, "gb-01-xray.json")
	seCfg := filepath.Join(dir, "se-02-xray.json")
	_ = os.WriteFile(gbCfg, sampleXrayConfig(legacyUUID), 0o600)
	_ = os.WriteFile(seCfg, sampleXrayConfig(legacyUUID), 0o600)
	gbSync := nodeSyncConfig{
		NodeID: "gb-01", ControlPlaneURL: cp.URL, NodeSecret: "staging-node-secret",
		XrayConfigPath: gbCfg, LegacySharedUUID: legacyUUID, HTTPClient: cp.Client(),
		ReloadFn: func(string) error { return nil },
	}
	seSync := nodeSyncConfig{
		NodeID: "se-02", ControlPlaneURL: cp.URL, NodeSecret: "staging-node-secret",
		XrayConfigPath: seCfg, LegacySharedUUID: legacyUUID, HTTPClient: cp.Client(),
		ReloadFn: func(string) error { return nil },
	}

	// Register customer account.
	acc := store.RegisterAccount("dev-stg-1", "StagingPhone", "android")

	// 1. Customer starts bot.
	if k := bot.handleUpdate(makeTGTextUpdate(1, customerID, "/start")); k != "cmd_start" {
		t.Fatalf("step 1 /start: %s", k)
	}
	// 2. Customer links NEVERDARK account.
	code, err := srv.bp().LinkCode(acc.Key)
	if err != nil {
		t.Fatal(err)
	}
	if k := bot.handleUpdate(makeTGTextUpdate(2, customerID, "/link "+code)); k != "bp_link_ok" {
		t.Fatalf("step 2 /link: %s", k)
	}
	// 3. Customer views available plans.
	if k := bot.handleUpdate(makeTGTextUpdate(3, customerID, "/buy")); k != "bp_buy" {
		t.Fatalf("step 3 /buy: %s", k)
	}
	// 4 & 5. Buying in Telegram is retired: the callback creates nothing and
	// points the customer at the app, while the order comes from the engine.
	if k := bot.handleUpdate(makeTGCallbackUpdate(4, customerID, "pay:plan:3")); k != "pay_callback_retired" {
		t.Fatalf("step 4 pay callback: %s", k)
	}
	if orders := srv.bp().OrdersForAccount(acc.Key); len(orders) != 0 {
		t.Fatalf("step 4 telegram must not create orders, got %d", len(orders))
	}
	ord, _, err := srv.bp().CreateOrder(context.Background(), acc.Key, 3, "RUB", "sbp", "telegram", "tg-staging-order-3", "")
	if err != nil {
		t.Fatalf("step 4 create: %v", err)
	}
	mu.Lock()
	retiredMsg := lastMessageFor(sent, customerID)
	mu.Unlock()
	if !strings.Contains(retiredMsg, "retired") || !strings.Contains(retiredMsg, "app") {
		t.Fatalf("step 5 customer was not pointed at the app: %q", retiredMsg)
	}

	// 6 & 7. Customer submits proof -> admin receives notification.
	if k := bot.handleUpdate(makeTGTextUpdate(7, customerID, "/tx "+ord.Code+" tx-stg-001 uid-42")); k != "bp_tx_ok" {
		t.Fatalf("step 6 /tx: %s", k)
	}
	mu.Lock()
	adminAlert := lastMessageFor(sent, adminID)
	mu.Unlock()
	if !strings.Contains(adminAlert, "PAYMENT PROOF SUBMITTED") || !strings.Contains(adminAlert, ord.Code) {
		t.Fatalf("step 7 admin alert missing: %q", adminAlert)
	}

	// 8, 9 & 10. Provider marks paid eligible -> admin approves -> fulfilment allocates individual UUID & token.
	srv.bp().ApplyEvent("lava_top", bpEvent{
		EventID: "ev-stg-1", OrderID: ord.ID, Status: "paid", AmountMinor: ord.AmountMinor, Currency: "RUB",
	})
	if k := bot.handleUpdate(makeTGTextUpdate(8, adminID, "/done "+ord.Code+" staging-approved")); k != "bp_done_ok" {
		t.Fatalf("step 8 /done: %s", k)
	}
	custAfter, _ := store.GetAccount(acc.Key, "", "", "")
	if custAfter.SubUUID == "" || custAfter.SubToken == "" || custAfter.PaidDeviceLimit != 3 {
		t.Fatalf("step 10 expected UUID/token/limit=3, got uuid=%q token=%q limit=%d", custAfter.SubUUID, custAfter.SubToken, custAfter.PaidDeviceLimit)
	}
	origUUID := custAfter.SubUUID

	// 11. Both Xray nodes receive the customer's UUID (preserving legacy UUID).
	if _, _, err := syncNodeOnce(context.Background(), gbSync); err != nil {
		t.Fatalf("step 11 gb-01 sync: %v", err)
	}
	if _, _, err := syncNodeOnce(context.Background(), seSync); err != nil {
		t.Fatalf("step 11 se-02 sync: %v", err)
	}
	if !containsID(inboundClientIDs(t, gbCfg, "r1-reality"), origUUID) || !containsID(inboundClientIDs(t, seCfg, "r1-reality"), origUUID) {
		t.Fatal("step 11 both nodes did not receive customer UUID")
	}

	// 12. Customer received confirmation with plan, device limit, and expiry.
	mu.Lock()
	confirmMsg := lastMessageFor(sent, customerID)
	mu.Unlock()
	if !strings.Contains(confirmMsg, "PLUS") || !strings.Contains(confirmMsg, "3 devices") || !strings.Contains(confirmMsg, "Expires:") {
		t.Fatalf("step 12 customer confirmation incomplete: %q", confirmMsg)
	}

	// 13. Renewal preserves the customer's UUID.
	if _, _, err := store.ApplyPlanGrantForOrder("ord_stg_renew", acc.Key, 5, "FAMILY", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	custRenew, _ := store.GetAccount(acc.Key, "", "", "")
	if custRenew.SubUUID != origUUID {
		t.Fatalf("step 13 renewal changed UUID: %s -> %s", origUUID, custRenew.SubUUID)
	}

	// 14. Revocation removes access from both nodes while retaining legacy shared UUID.
	if err := store.RevokeAccountAccess(acc.Key); err != nil {
		t.Fatal(err)
	}
	if _, _, err := syncNodeOnce(context.Background(), gbSync); err != nil {
		t.Fatal(err)
	}
	if _, _, err := syncNodeOnce(context.Background(), seSync); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{gbCfg, seCfg} {
		ids := inboundClientIDs(t, p, "r1-reality")
		if containsID(ids, origUUID) {
			t.Fatalf("step 14 revoked UUID still present in %s", p)
		}
		if !containsID(ids, legacyUUID) {
			t.Fatalf("step 14 legacy shared UUID wrongly removed from %s", p)
		}
	}
}
