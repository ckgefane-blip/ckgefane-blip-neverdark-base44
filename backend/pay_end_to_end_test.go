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

func TestEndToEndUpgradeDowngradeGrandfatherAndBackups(t *testing.T) {
	t.Setenv("PAYMENTS_V2_ENABLED", "true")
	t.Setenv("LAVA_ENABLED", "true")
	t.Setenv("ADMIN_SECRET", "adm-sec")

	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")
	store, err := NewStore(statePath)
	if err != nil {
		t.Fatal(err)
	}
	acc := store.RegisterAccount("dev-1", "Phone 1", "android")
	// Add a second registered device cleanly before upgrade/downgrade test.
	if _, err := store.GetAccount(acc.Key, "dev-2", "Tablet 2", "android"); err != nil {
		t.Fatal(err)
	}
	// Make account an active Plus (3 devices) with ~10 days remaining.
	store.mu.Lock()
	store.state.Accounts[acc.Key].PlanCode = "PLUS"
	store.state.Accounts[acc.Key].PaidDeviceLimit = 3
	store.state.Accounts[acc.Key].ExpiresAt = time.Now().UTC().Add(10 * 24 * time.Hour)
	if err := store.persistStateLocked(); err != nil {
		store.mu.Unlock()
		t.Fatal(err)
	}
	store.mu.Unlock()

	srv := NewServer(store)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"url": "https://pay.example/inv", "id": "inv-e2e"})
	}))
	defer fake.Close()
	bp := srv.bp()
	bp.providers["lava_top"] = &bpHTTPProvider{
		id: "lava_top", baseURL: fake.URL, apiKey: "k", webhookKey: "wh-sec", client: fake.Client(),
	}

	h := srv.Handler()

	// 1. Upgrade Plus (3) -> Family (5). The public /v1/orders route is retired,
	// so the order is created through the engine, then webhook + admin accept.
	retired := httptest.NewRequest("POST", "/v1/orders", strings.NewReader(`{"devices":5,"currency":"RUB","method":"sbp","client":"app"}`))
	retired.Header.Set("X-Account-Key", acc.Key)
	retiredRec := httptest.NewRecorder()
	h.ServeHTTP(retiredRec, retired)
	if retiredRec.Code != http.StatusGone {
		t.Fatalf("retired create route code=%d body=%s", retiredRec.Code, retiredRec.Body.String())
	}
	created, _, err := srv.bp().CreateOrder(context.Background(), acc.Key, 5, "RUB", "sbp", "app", "up-family-1", "")
	if err != nil {
		t.Fatal(err)
	}
	oid := created.ID

	// Verified webhook moves state to PAID_ELIGIBLE (must NOT grant access yet).
	whBody := `{"event_id":"ev-up","order_id":"","client_reference":"` + oid + `","status":"paid","amount":"524.99","currency":"RUB"}`
	whReq := httptest.NewRequest("POST", "/v1/webhooks/lava_top", strings.NewReader(whBody))
	whReq.Header.Set("X-Api-Key", "wh-sec")
	whRec := httptest.NewRecorder()
	h.ServeHTTP(whRec, whReq)
	if whRec.Code != 200 || !strings.Contains(whRec.Body.String(), bpPaidElig) {
		t.Fatalf("webhook code=%d body=%s", whRec.Code, whRec.Body.String())
	}
	midAcc, _ := store.GetAccount(acc.Key, "", "", "")
	if midAcc.PlanCode != "PLUS" || midAcc.PaidDeviceLimit != 3 {
		t.Fatalf("webhook granted access early: plan=%s limit=%d", midAcc.PlanCode, midAcc.PaidDeviceLimit)
	}

	// Owner accept triggers §4.3 conversion (~36.86 days from now) + Family cap.
	accReq := httptest.NewRequest("POST", "/admin/orders/"+oid+"/accept", strings.NewReader(`{"reason":"verified"}`))
	accReq.Header.Set("X-Admin-Secret", "adm-sec")
	accRec := httptest.NewRecorder()
	h.ServeHTTP(accRec, accReq)
	if accRec.Code != 200 {
		t.Fatalf("accept code=%d body=%s", accRec.Code, accRec.Body.String())
	}
	upAcc, _ := store.GetAccount(acc.Key, "", "", "")
	daysLeft := upAcc.ExpiresAt.Sub(time.Now().UTC()).Hours() / 24.0
	if upAcc.PlanCode != "FAMILY" || upAcc.PaidDeviceLimit != 5 || daysLeft < 36.5 || daysLeft > 37.2 {
		t.Fatalf("upgrade result plan=%s limit=%d daysLeft=%.2f", upAcc.PlanCode, upAcc.PaidDeviceLimit, daysLeft)
	}

	// Simulate restart: reload Store & bpService from disk and retry accept idempotently.
	store2, err := NewStore(statePath)
	if err != nil {
		t.Fatal(err)
	}
	srv2 := NewServer(store2)
	retryOrd, err := srv2.bp().AdminAccept(oid, "owner", "retry-after-restart")
	if err != nil || retryOrd.Grant == nil || retryOrd.Grant.PlanCode != "FAMILY" {
		t.Fatalf("retry after restart failed: ord=%+v err=%v", retryOrd, err)
	}
	afterRetryAcc, _ := store2.GetAccount(acc.Key, "", "", "")
	if !afterRetryAcc.ExpiresAt.Equal(upAcc.ExpiresAt) {
		t.Fatalf("retry changed expiry: %v -> %v", upAcc.ExpiresAt, afterRetryAcc.ExpiresAt)
	}

	// Pre-mutation .bak files must exist for both JSON stores.
	if _, err := os.Stat(statePath + ".bak"); err != nil {
		t.Fatalf("state.json.bak missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pay_blueprint.json.bak")); err != nil {
		t.Fatalf("pay_blueprint.json.bak missing: %v", err)
	}

	// 2. Downgrade Family (5) -> Solo (1) with 2 existing devices registered.
	oldExpBeforeDowngrade := afterRetryAcc.ExpiresAt
	srv2.bp().providers["lava_top"] = &bpHTTPProvider{id: "lava_top", baseURL: fake.URL, apiKey: "k", webhookKey: "wh-sec", client: fake.Client()}
	downOrd, _, err := srv2.bp().CreateOrder(context.Background(), acc.Key, 1, "RUB", "sbp", "app", "down-solo-1", "")
	if err != nil {
		t.Fatal(err)
	}
	if st := srv2.bp().ApplyEvent("lava_top", bpEvent{
		EventID: "ev-down", OrderID: downOrd.ID, Status: "paid", AmountMinor: 14999, Currency: "RUB",
	}); st != bpPaidElig {
		t.Fatalf("downgrade event state=%s", st)
	}
	if _, err := srv2.bp().AdminAccept(downOrd.ID, "owner", "downgrade ok"); err != nil {
		t.Fatal(err)
	}
	downAcc, _ := store2.GetAccount(acc.Key, "", "", "")
	if downAcc.PlanCode != "SOLO" || downAcc.PaidDeviceLimit != 1 || !downAcc.GrandfatherUntil.Equal(oldExpBeforeDowngrade) {
		t.Fatalf("downgrade account mismatch: %+v", downAcc)
	}
	// Existing dev-2 still works before GrandfatherUntil, while new dev-3 is blocked immediately.
	if _, err := store2.GetAccount(acc.Key, "dev-2", "Tablet 2", "android"); err != nil {
		t.Fatalf("grandfathered dev-2 blocked early: %v", err)
	}
	if _, err := store2.GetAccount(acc.Key, "dev-3", "New Phone", "android"); err == nil {
		t.Fatal("new dev-3 should be blocked immediately above Solo limit 1")
	}
	// Once GrandfatherUntil passes, dev-1 (earliest) is kept and dev-2 is pruned.
	store2.mu.Lock()
	store2.state.Accounts[acc.Key].GrandfatherUntil = time.Now().UTC().Add(-time.Minute)
	store2.mu.Unlock()
	if _, err := store2.GetAccount(acc.Key, "dev-2", "Tablet 2", "android"); err == nil {
		t.Fatal("dev-2 should be blocked after grandfather deadline passes")
	}
	if _, err := store2.GetAccount(acc.Key, "dev-1", "Phone 1", "android"); err != nil {
		t.Fatalf("earliest dev-1 should stay active after downgrade prune: %v", err)
	}
}

func TestEndToEndConcurrentAcceptAndAccounts(t *testing.T) {
	t.Setenv("PAYMENTS_V2_ENABLED", "true")
	t.Setenv("BYBIT_ENABLED", "true")
	t.Setenv("PAY_PRICE_USDT_1", "3.00")

	store, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	accA := store.RegisterAccount("dev-a", "A", "android")
	accB := store.RegisterAccount("dev-b", "B", "android")
	srv := NewServer(store)
	bp := srv.bp()

	oA, _, err := bp.CreateOrder(context.Background(), accA.Key, 1, "USDT", "bybit_uid", "app", "ca-1", "")
	if err != nil {
		t.Fatal(err)
	}
	oB, _, err := bp.CreateOrder(context.Background(), accB.Key, 1, "USDT", "bybit_uid", "app", "cb-1", "")
	if err != nil {
		t.Fatal(err)
	}
	bp.ApplyEvent("bybit_uid", bpEvent{EventID: "ea", OrderID: oA.ID, Status: "paid", AmountMinor: 3000000, Currency: "USDT"})
	bp.ApplyEvent("bybit_uid", bpEvent{EventID: "eb", OrderID: oB.ID, Status: "paid", AmountMinor: 3000000, Currency: "USDT"})

	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := bp.AdminAccept(oA.ID, "owner", "concurrent"); err != nil {
				t.Errorf("accept A failed: %v", err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := bp.AdminAccept(oB.ID, "owner", "concurrent"); err != nil {
				t.Errorf("accept B failed: %v", err)
			}
		}()
	}
	wg.Wait()

	salesA, salesB := 0, 0
	for _, r := range srv.paySvc.LedgerRows() {
		if r.Kind == "sale" && r.OrderID == oA.ID {
			salesA++
		}
		if r.Kind == "sale" && r.OrderID == oB.ID {
			salesB++
		}
	}
	if salesA != 1 || salesB != 1 {
		t.Fatalf("concurrent double grant detected: salesA=%d salesB=%d", salesA, salesB)
	}
}

func TestEndToEndTelegramBotBlueprintFlowAndOwnerDone(t *testing.T) {
	t.Setenv("PAYMENTS_V2_ENABLED", "true")
	t.Setenv("BYBIT_ENABLED", "true")
	t.Setenv("BYBIT_RECEIVING_UID", "537366445")
	t.Setenv("PAY_PRICE_USDT_3", "4.00")

	store, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	acc := store.RegisterAccount("dev-tg", "Phone", "android")
	srv := NewServer(store)
	bp := srv.bp()

	oldBybit := globalBybit
	globalBybit = &bybitReconciler{
		enabled: true,
		lister: fakeDepositLister{deps: []bybitDeposit{
			{TxID: "bybit-tx-777", Coin: "USDT", AmountMinor: 4000000, Status: bybitDepositSuccess, CreatedAt: time.Now().UTC()},
		}},
	}
	t.Cleanup(func() { globalBybit = oldBybit })

	mock, calls, _ := newMockTelegramServer(t, nil)
	defer mock.Close()
	bot := newSafeTelegramBot("bot-tok", "9999", "")
	bot.apiBase = mock.URL
	bot.bp = bp
	bot.logf = func(string, ...any) {}

	code, err := bp.LinkCode(acc.Key)
	if err != nil {
		t.Fatal(err)
	}

	mkMsg := func(uid int64, text string) safeTGUpdate {
		u := safeTGUpdate{UpdateID: 1}
		u.Message = &struct {
			From *struct {
				ID int64 `json:"id"`
			} `json:"from"`
			Chat struct {
				ID   int64  `json:"id"`
				Type string `json:"type"`
			} `json:"chat"`
			Text              string `json:"text"`
			SuccessfulPayment *struct {
				InvoicePayload          string `json:"invoice_payload"`
				TelegramPaymentChargeID string `json:"telegram_payment_charge_id"`
			} `json:"successful_payment"`
		}{Text: text}
		u.Message.From = &struct {
			ID int64 `json:"id"`
		}{ID: uid}
		u.Message.Chat.ID = uid
		u.Message.Chat.Type = "private"
		return u
	}
	mkCB := func(uid int64, data string) safeTGUpdate {
		u := safeTGUpdate{UpdateID: 2}
		u.CallbackQuery = &struct {
			ID   string `json:"id"`
			From struct {
				ID int64 `json:"id"`
			} `json:"from"`
			Data    string `json:"data"`
			Message *struct {
				Chat struct {
					ID int64 `json:"id"`
				} `json:"chat"`
			} `json:"message"`
		}{ID: "cb-e2e", Data: data}
		u.CallbackQuery.From.ID = uid
		return u
	}

	if k := bot.handleUpdate(mkMsg(1001, "/link "+code)); k != "bp_link_ok" {
		t.Fatalf("/link kind=%s", k)
	}
	if k := bot.handleUpdate(mkMsg(1001, "/buy")); k != "bp_buy" {
		t.Fatalf("/buy kind=%s", k)
	}
	if k := bot.handleUpdate(mkCB(1001, "pay:method:bybit_uid:USDT:3")); k != "pay_callback_retired" {
		t.Fatalf("pay:method kind=%s", k)
	}
	if got := len(bp.OrdersForAccount(acc.Key)); got != 0 {
		t.Fatalf("telegram must not create orders, got %d", got)
	}
	if _, _, err := bp.CreateOrder(context.Background(), acc.Key, 3, "USDT", "bybit_uid", "telegram", "tg-e2e-bybit-3", ""); err != nil {
		t.Fatalf("create order: %v", err)
	}
	orders := bp.OrdersForAccount(acc.Key)
	if len(orders) != 1 || orders[0].State != bpAwaiting {
		t.Fatalf("expected 1 awaiting order, got %+v", orders)
	}
	ordCode := orders[0].Code

	// Customer submits Bybit tx ID via /tx -> reconciles to PAID_ELIGIBLE (not yet active!).
	if k := bot.handleUpdate(mkMsg(1001, "/tx "+ordCode+" bybit-tx-777 555000")); k != "bp_tx_ok" {
		t.Fatalf("/tx kind=%s", k)
	}
	if got := bp.OrdersForAccount(acc.Key)[0].State; got != bpPaidElig {
		t.Fatalf("state after /tx = %s want PAID_ELIGIBLE", got)
	}

	// Non-owner cannot use /done or /pending.
	if k := bot.handleUpdate(mkMsg(1001, "/done "+ordCode)); k != "bp_admin_denied" {
		t.Fatalf("non-owner /done kind=%s", k)
	}

	// Owner /pending then /done activates Plus (3 devices) and notifies customer.
	if k := bot.handleUpdate(mkMsg(9999, "/pending")); k != "bp_pending" {
		t.Fatalf("owner /pending kind=%s", k)
	}
	if k := bot.handleUpdate(mkMsg(9999, "/done "+ordCode+" verified-uid")); k != "bp_done_ok" {
		t.Fatalf("owner /done kind=%s", k)
	}
	updated, _ := store.GetAccount(acc.Key, "", "", "")
	if updated.PlanCode != "PLUS" || updated.PaidDeviceLimit != 3 {
		t.Fatalf("account after /done: plan=%s limit=%d", updated.PlanCode, updated.PaidDeviceLimit)
	}
	var sent strings.Builder
	for _, c := range *calls {
		sent.WriteString(c.Body)
	}
	if strings.Contains(sent.String(), acc.Key) {
		t.Fatal("Account Key leaked into Telegram API calls")
	}
	if !strings.Contains(sent.String(), "is now active") {
		t.Fatalf("expected customer activation notice in Telegram calls: %s", sent.String())
	}
}
