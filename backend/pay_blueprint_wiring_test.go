package main

// Wiring tests for the three code-review gaps (2026-12-17): owner approval
// wired to PayService.Confirm, crypto-claim tx ID persisted/deduped and
// reconciled to PAID_ELIGIBLE, scheduler Tick + bot pay: dispatch.
// Fakes only; no live calls; flags set per-test.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeDepositLister struct{ deps []bybitDeposit }

func (f fakeDepositLister) ListInternalDeposits(ctx context.Context, coin string, start, end time.Time) ([]bybitDeposit, error) {
	return f.deps, nil
}

func bpWiringServer(t *testing.T) (*Server, *Store, *Account) {
	t.Helper()
	t.Setenv("PAYMENTS_V2_ENABLED", "true")
	t.Setenv("LAVA_ENABLED", "true")
	t.Setenv("ADMIN_SECRET", "test-admin")
	store, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	acct := store.RegisterAccount("dev-1", "Phone", "android")
	srv := NewServer(store)
	// Fake lava provider: checkout + paid status.
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/invoices") {
			_ = json.NewEncoder(w).Encode(map[string]any{"url": "https://pay.example/1", "id": "inv-1"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "paid", "amount": "359.99", "currency": "RUB"})
	}))
	t.Cleanup(fake.Close)
	srv.bp().providers["lava_top"] = &bpHTTPProvider{id: "lava_top", baseURL: fake.URL,
		apiKey: "k", webhookKey: "testsecret", client: fake.Client()}
	return srv, store, acct
}

// Gap 1: admin accept handler -> PayService.Confirm, same order ID, retry = 1 grant.
func TestBlueprintAdminAcceptHandlerExactlyOneGrant(t *testing.T) {
	srv, store, acct := bpWiringServer(t)
	bp := srv.bp()
	if bp.ManualActivator == nil {
		t.Fatal("ManualActivator not wired in production construction")
	}
	o, _, err := bp.CreateOrder(context.Background(), acct.Key, 3, "RUB", "card", "app", "idem-acc", "")
	if err != nil {
		t.Fatal(err)
	}
	if st := bp.ApplyEvent("lava_top", bpEvent{EventID: "e1", OrderID: o.ID, Status: "paid", AmountMinor: 35999, Currency: "RUB"}); st != bpPaidElig {
		t.Fatalf("state=%s want PAID_ELIGIBLE", st)
	}
	beforeAcc, _ := store.GetAccount(acct.Key, "", "", "")
	before := beforeAcc.ExpiresAt
	handler := srv.Handler()
	accept := func() int {
		req := httptest.NewRequest("POST", "/admin/orders/"+o.ID+"/accept", strings.NewReader(`{"reason":"checked"}`))
		req.Header.Set("X-Admin-Secret", "test-admin")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := accept(); code != 200 {
		t.Fatalf("accept code=%d", code)
	}
	midAcc, _ := store.GetAccount(acct.Key, "", "", "")
	mid := midAcc.ExpiresAt
	if !mid.After(before.Add(29 * 24 * time.Hour)) {
		t.Fatalf("grant missing: before=%v after=%v", before, mid)
	}
	// Mirror order exists in PayService under the SAME order ID, active.
	po, err := srv.paySvc.GetAdmin(o.ID)
	if err != nil || po.Status != PayActive {
		t.Fatalf("mirror PayOrder: %+v err=%v", po, err)
	}
	if code := accept(); code != 200 { // retry approval
		t.Fatalf("retry accept code=%d", code)
	}
	afterAcc, _ := store.GetAccount(acct.Key, "", "", "")
	if !afterAcc.ExpiresAt.Equal(mid) {
		t.Fatalf("retry granted again: %v -> %v", mid, afterAcc.ExpiresAt)
	}
	sales := 0
	for _, row := range srv.paySvc.LedgerRows() {
		if row.OrderID == o.ID && row.Kind == "sale" {
			sales++
		}
	}
	if sales != 1 {
		t.Fatalf("ledger sale rows=%d want 1", sales)
	}
}

// Gap 2: crypto claim persists + dedupes tx ID, reconciles same order to PAID_ELIGIBLE.
func TestBlueprintCryptoClaimTxPersistDedupeReconcile(t *testing.T) {
	srv, store, acct := bpWiringServer(t)
	t.Setenv("PAY_PRICE_USDT_1", "3.00")
	t.Setenv("BYBIT_ENABLED", "true")
	bp := srv.bp()
	o, _, err := bp.CreateOrder(context.Background(), acct.Key, 1, "USDT", "bybit_uid", "app", "idem-by", "")
	if err != nil {
		t.Fatal(err)
	}
	old := globalBybit
	globalBybit = &bybitReconciler{enabled: true, lister: fakeDepositLister{deps: []bybitDeposit{
		{TxID: "tx-abc", Coin: "USDT", AmountMinor: 3000000, Status: bybitDepositSuccess, CreatedAt: time.Now().UTC()},
	}}}
	t.Cleanup(func() { globalBybit = old })

	beforeAcc, _ := store.GetAccount(acct.Key, "", "", "")
	before := beforeAcc.ExpiresAt
	handler := srv.Handler()
	claim := func(orderID, tx string) (int, map[string]any) {
		req := httptest.NewRequest("POST", "/v1/orders/"+orderID+"/crypto-claim",
			strings.NewReader(`{"sender_uid":"12345","txid":"`+tx+`"}`))
		req.Header.Set("X-Account-Key", acct.Key)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	code, out := claim(o.ID, "tx-abc")
	if code != 200 || out["state"] != bpPaidElig {
		t.Fatalf("claim code=%d out=%v want PAID_ELIGIBLE", code, out)
	}
	// Tx ID persisted on the order (state + file).
	bp.mu.Lock()
	stored := bp.state.Orders[o.ID].TxID
	owner := bp.state.TxOwner["tx-abc"]
	bp.mu.Unlock()
	if stored != "tx-abc" || owner != o.ID {
		t.Fatalf("tx not persisted: stored=%q owner=%q", stored, owner)
	}
	if raw, err := os.ReadFile(bp.path); err != nil || !strings.Contains(string(raw), "tx-abc") {
		t.Fatalf("tx not in persisted file: err=%v", err)
	}
	// No grant yet.
	mid, _ := store.GetAccount(acct.Key, "", "", "")
	if !mid.ExpiresAt.Equal(before) {
		t.Fatal("crypto claim granted access; must stop at PAID_ELIGIBLE")
	}
	// Idempotent retry, same order + same tx.
	if code, out := claim(o.ID, "tx-abc"); code != 200 || out["state"] != bpPaidElig {
		t.Fatalf("retry claim code=%d out=%v", code, out)
	}
	// Same tx on a different order: rejected.
	o2, _, err := bp.CreateOrder(context.Background(), acct.Key, 1, "USDT", "bybit_uid", "app", "idem-by2", "")
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := claim(o2.ID, "tx-abc"); code != http.StatusConflict {
		t.Fatalf("duplicate tx on other order code=%d want 409", code)
	}
}

// Gap 3a: scheduler Tick reconciles + expires; flags off = no-op.
func TestBlueprintSchedulerTickAndFlagOff(t *testing.T) {
	srv, _, acct := bpWiringServer(t)
	bp := srv.bp()
	o, _, err := bp.CreateOrder(context.Background(), acct.Key, 3, "RUB", "card", "app", "idem-tick", "")
	if err != nil {
		t.Fatal(err)
	}
	// Second order already past TTL.
	bp.mu.Lock()
	bp.state.Orders[o.ID].ProviderRef = "inv-1"
	stale := *bp.state.Orders[o.ID]
	stale.ID, stale.Code, stale.ProviderRef = "stale-order", "ST-ALE", ""
	stale.ExpiresAt = time.Now().UTC().Add(-time.Hour)
	bp.state.Orders[stale.ID] = &stale
	bp.mu.Unlock()

	checked, changed, expired := bp.Tick(context.Background())
	if checked != 1 || changed < 1 || expired != 1 {
		t.Fatalf("tick checked=%d changed=%d expired=%d", checked, changed, expired)
	}
	bp.mu.Lock()
	st1, st2 := bp.state.Orders[o.ID].State, bp.state.Orders[stale.ID].State
	bp.mu.Unlock()
	if st1 != bpPaidElig || st2 != bpExpired {
		t.Fatalf("after tick states %s / %s", st1, st2)
	}

	// Flags off: Tick is a no-op.
	t.Setenv("PAYMENTS_V2_ENABLED", "false")
	off, err := newBPService(filepath.Join(t.TempDir(), "off.json"))
	if err != nil {
		t.Fatal(err)
	}
	off.state.Orders["x"] = &bpOrder{ID: "x", State: bpAwaiting, ExpiresAt: time.Now().Add(-time.Hour)}
	if c, ch, ex := off.Tick(context.Background()); c+ch+ex != 0 || off.state.Orders["x"].State != bpAwaiting {
		t.Fatalf("flag-off tick not no-op: %d %d %d state=%s", c, ch, ex, off.state.Orders["x"].State)
	}
}

// Gap 3b: bot router dispatches pay: callbacks when enabled+linked; ignored when off.
func TestBotPayCallbackDispatch(t *testing.T) {
	srv, _, acct := bpWiringServer(t)
	bp := srv.bp()
	code, err := bp.LinkCode(acct.Key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bp.LinkRedeem(code, 42); err != nil {
		t.Fatal(err)
	}
	mock, calls, _ := newMockTelegramServer(t, nil)
	defer mock.Close()
	bot := newSafeTelegramBot("test-token", "", "")
	bot.apiBase = mock.URL
	bot.bp = bp
	bot.logf = func(string, ...any) {}

	mkUpdate := func(data string, from int64) safeTGUpdate {
		u := safeTGUpdate{UpdateID: 1}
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
		}{ID: "cb1", Data: data}
		u.CallbackQuery.From.ID = from
		return u
	}
	before := len(bp.state.Orders)
	if kind := bot.handleUpdate(mkUpdate("pay:cur:RUB:3", 42)); kind != "pay_callback_retired" {
		t.Fatalf("dispatch kind=%s", kind)
	}
	sent := ""
	for _, c := range *calls {
		sent += c.Body
	}
	if !strings.Contains(sent, "retired") {
		t.Fatalf("bot reply missing the retirement notice: %s", sent)
	}
	// Retirement is unconditional: linked or not, and whatever the flags say.
	if kind := bot.handleUpdate(mkUpdate("pay:cur:RUB:3", 99)); kind != "pay_callback_retired" {
		t.Fatalf("unlinked kind=%s", kind)
	}
	bp.cfg.MasterEnabled = false
	if kind := bot.handleUpdate(mkUpdate("pay:method:card:RUB:3", 42)); kind != "pay_callback_retired" {
		t.Fatalf("flag-off kind=%s", kind)
	}
	if len(bp.state.Orders) != before {
		t.Fatal("retired callback created an order")
	}
}
