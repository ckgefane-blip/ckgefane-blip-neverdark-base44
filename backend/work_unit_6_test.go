package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newWU6Env(t *testing.T) (*Server, *Account, *Account, *safeTelegramBot, *[]tgSentMessage) {
	t.Helper()
	t.Setenv("ADMIN_SECRET", "adm-wu6")
	t.Setenv("WEBHOOK_SECRET", "hook-wu6")
	t.Setenv("TELEGRAM_LINK_ENABLED", "true")
	t.Setenv("PAYMENTS_V2_ENABLED", "false")
	t.Setenv("TELEGRAM_BOT_USERNAME", "neverdark_test_bot")

	dir := t.TempDir()
	st, err := NewStore(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	accA := st.RegisterAccount("dev-wu6-a", "PhoneA", "android")
	accB := st.RegisterAccount("dev-wu6-b", "PhoneB", "android")
	srv := NewServer(st)
	if srv.paySvc == nil {
		t.Fatalf("expected paySvc initialized, err=%v", srv.payInitErr)
	}
	if err := srv.paySvc.UpdateSettings("test", func(p *PaySettings) {
		p.Prices["1m"]["usdt"] = 3000000
		p.Prices["3m"]["usdt"] = 8000000
		p.Prices["12m"]["usdt"] = 24000000
		p.WaysOn["usdt"] = true
		p.Details["usdt"] = map[string]string{"bybit_uid": "555666"}
	}); err != nil {
		t.Fatal(err)
	}

	bot, sent, _ := newMockTelegramBot(t, srv, "999001")
	bot.paySvc = srv.paySvc
	srv.paySvc.AdminChatID = func() int64 { return 999001 }
	return srv, accA, accB, bot, sent
}

func TestWU6FailClosedStartupReconciliation(t *testing.T) {
	dir := t.TempDir()
	// Make payments.json corrupt so NewServer fails closed.
	badPay := filepath.Join(dir, "payments.json")
	if err := os.WriteFile(badPay, []byte("{corrupt-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := NewStore(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(st)
	if srv.payInitErr == nil || srv.paySvc != nil {
		t.Fatalf("expected fail-closed payInitErr != nil and paySvc == nil, got err=%v svc=%v", srv.payInitErr, srv.paySvc)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	for _, ep := range []string{"/v2/payment-card", "/v2/orders", "/v2/admin/claims"} {
		resp, err := http.Get(ts.URL + ep)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("%s: expected 503 when payment init failed, got %d", ep, resp.StatusCode)
		}
	}
}

func TestWU6LinkMigrationAndFailClosedCases(t *testing.T) {
	dir := t.TempDir()
	st, err := NewStore(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	ps, err := NewPayService(filepath.Join(dir, "payments.json"), st)
	if err != nil {
		t.Fatal(err)
	}

	// Empty initial migration (file does not exist).
	n, err := ps.MigrateBlueprintLinks(filepath.Join(dir, "nonexistent.json"))
	if err != nil || n != 0 {
		t.Fatalf("expected 0, nil for missing file, got %d, %v", n, err)
	}

	// Read error (directory path) fails closed.
	subDir := filepath.Join(dir, "adir")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ps.MigrateBlueprintLinks(subDir); err == nil {
		t.Fatal("expected read error on directory path")
	}

	// Malformed JSON fails closed.
	badJSON := filepath.Join(dir, "bad_bp.json")
	if err := os.WriteFile(badJSON, []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ps.MigrateBlueprintLinks(badJSON); err == nil {
		t.Fatal("expected decode error on malformed JSON")
	}

	// Duplicate Telegram ID mapped to two different accounts fails closed.
	dupJSON := filepath.Join(dir, "dup_bp.json")
	dupData, _ := json.Marshal(map[string]any{
		"links": map[string]any{
			"AAAA1111": map[string]any{"code": "AAAA1111", "account_ref": "acc-1", "telegram_id": 777, "used": true},
			"BBBB2222": map[string]any{"code": "BBBB2222", "account_ref": "acc-2", "telegram_id": 777, "used": true},
		},
	})
	if err := os.WriteFile(dupJSON, dupData, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ps.MigrateBlueprintLinks(dupJSON); !errors.Is(err, ErrLinkTelegramTaken) {
		t.Fatalf("expected ErrLinkTelegramTaken conflict, got %v", err)
	}

	// Successful migration + idempotent repeat.
	okJSON := filepath.Join(dir, "ok_bp.json")
	okData, _ := json.Marshal(map[string]any{
		"links": map[string]any{
			"CCCC3333": map[string]any{"code": "CCCC3333", "account_ref": "acc-1", "telegram_id": 888, "used": true, "expires_at": time.Now().UTC().Add(time.Hour)},
		},
	})
	if err := os.WriteFile(okJSON, okData, 0o600); err != nil {
		t.Fatal(err)
	}
	n, err = ps.MigrateBlueprintLinks(okJSON)
	if err != nil || n != 1 {
		t.Fatalf("expected migrated=1, got %d err=%v", n, err)
	}
	// Repeat is a no-op and preserves source file.
	n2, err := ps.MigrateBlueprintLinks(okJSON)
	if err != nil || n2 != 0 {
		t.Fatalf("expected idempotent repeat=0, got %d err=%v", n2, err)
	}
	if _, err := os.Stat(okJSON); err != nil {
		t.Fatal("source pay_blueprint.json must not be deleted")
	}
	if acct, ok := ps.AccountForTelegram(888); !ok || acct != "acc-1" {
		t.Fatalf("expected 888 -> acc-1, got %s ok=%v", acct, ok)
	}
}

func TestWU6UnifiedTelegramCommandsAndAuth(t *testing.T) {
	srv, accA, accB, bot, sent := newWU6Env(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// App generates link code via /v1/link/code (now backed by PayService).
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/link/code", nil)
	req.Header.Set("X-Account-Key", accA.Key)
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var lc struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&lc)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated || lc.Code == "" {
		t.Fatalf("expected 201 link code, got %d code=%q", resp.StatusCode, lc.Code)
	}

	// Customer links via Telegram /link.
	if kind := bot.handleUpdate(makeTGTextUpdate(1, 50001, "/link "+lc.Code)); kind != "bp_link_ok" {
		t.Fatalf("expected bp_link_ok, got %q", kind)
	}
	// Reusing already-used code fails.
	if kind := bot.handleUpdate(makeTGTextUpdate(2, 50002, "/link "+lc.Code)); kind != "bp_link_invalid" {
		t.Fatalf("expected bp_link_invalid for used code, got %q", kind)
	}

	// App GET /v1/link/status reflects the exact Telegram redemption.
	stReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/v1/link/status", nil)
	stReq.Header.Set("X-Account-Key", accA.Key)
	stResp, err := ts.Client().Do(stReq)
	if err != nil {
		t.Fatal(err)
	}
	var stBody struct {
		Linked     bool  `json:"linked"`
		TelegramID int64 `json:"telegram_id"`
	}
	_ = json.NewDecoder(stResp.Body).Decode(&stBody)
	_ = stResp.Body.Close()
	if !stBody.Linked || stBody.TelegramID != 50001 {
		t.Fatalf("expected linked=true tg=50001, got %+v", stBody)
	}

	// /buy directs customer to the App.
	if kind := bot.handleUpdate(makeTGTextUpdate(3, 50001, "/buy")); kind != "pay_buy_app" {
		t.Fatalf("expected pay_buy_app, got %q", kind)
	}

	// Create order for A and order for B directly in PayService.
	ordA, err := srv.paySvc.CreateOrder(accA.Key, "1m", "usdt", "bybit_uid")
	if err != nil {
		t.Fatal(err)
	}
	ordB, err := srv.paySvc.CreateOrder(accB.Key, "1m", "usdt", "bybit_uid")
	if err != nil {
		t.Fatal(err)
	}

	// /orders shows A's order (not B's).
	if kind := bot.handleUpdate(makeTGTextUpdate(4, 50001, "/orders")); kind != "pay_orders" {
		t.Fatalf("expected pay_orders, got %q", kind)
	}
	msg := lastMessageFor(*sent, 50001)
	if !strings.Contains(msg, ordA.Code) || strings.Contains(msg, ordB.Code) {
		t.Fatalf("unexpected /orders reply: %q", msg)
	}

	// /tx on another customer's order is rejected.
	if kind := bot.handleUpdate(makeTGTextUpdate(5, 50001, "/tx "+ordB.Code+" TX-OTHER-123")); kind != "pay_tx_not_found" {
		t.Fatalf("expected pay_tx_not_found for other account order, got %q", kind)
	}

	// /tx on own order submits claim via PayService.
	if kind := bot.handleUpdate(makeTGTextUpdate(6, 50001, "/tx "+ordA.Code+" TX-WU6-12345")); kind != "pay_tx_ok" {
		t.Fatalf("expected pay_tx_ok, got %q", kind)
	}

	// Customer is denied owner commands.
	for i, cmd := range []string{"/pending", "/done " + ordA.Code, "/refund " + ordA.Code + " test"} {
		if kind := bot.handleUpdate(makeTGTextUpdate(int64(10+i), 50001, cmd)); kind != "pay_admin_denied" {
			t.Fatalf("expected pay_admin_denied for %q, got %q", cmd, kind)
		}
	}

	// Owner sees pending claim, confirms via /done, then refunds via /refund.
	if kind := bot.handleUpdate(makeTGTextUpdate(20, 999001, "/pending")); kind != "pay_pending" {
		t.Fatalf("expected pay_pending, got %q", kind)
	}
	if !strings.Contains(lastMessageFor(*sent, 999001), ordA.Code) {
		t.Fatal("expected ordA in /pending list")
	}
	if kind := bot.handleUpdate(makeTGTextUpdate(21, 999001, "/done "+ordA.Code)); kind != "pay_done_ok" {
		t.Fatalf("expected pay_done_ok, got %q", kind)
	}
	afterDone, _ := srv.paySvc.Get(ordA.ID, accA.Key)
	if afterDone.Status != PayActive {
		t.Fatalf("expected PayActive after /done, got %s", afterDone.Status)
	}
	// Reviewed refund: /refund records the review, /refund-confirm completes it.
	if kind := bot.handleUpdate(makeTGTextUpdate(22, 999001, "/refund "+ordA.Code+" test refund")); kind != "pay_refund_review" {
		t.Fatalf("expected pay_refund_review, got %q", kind)
	}
	afterReview, _ := srv.paySvc.Get(ordA.ID, accA.Key)
	if afterReview.Status != PayActive || afterReview.RefundStatus != "review_required" {
		t.Fatalf("review must not refund: status=%s refund=%s", afterReview.Status, afterReview.RefundStatus)
	}
	if kind := bot.handleUpdate(makeTGTextUpdate(23, 999001, "/refund-confirm "+ordA.Code+" SBP-REF-9 test refund")); kind != "pay_refund_ok" {
		t.Fatalf("expected pay_refund_ok, got %q", kind)
	}
	afterRef, _ := srv.paySvc.Get(ordA.ID, accA.Key)
	if afterRef.Status != PayRefunded || afterRef.RefundRef != "SBP-REF-9" {
		t.Fatalf("expected PayRefunded with the external ref, got %s %s", afterRef.Status, afterRef.RefundRef)
	}
}

func TestWU6NotificationWorkerLifecycleAndDelivery(t *testing.T) {
	srv, accA, _, bot, sent := newWU6Env(t)

	// Link customer A so active_customer resolves chat ID.
	code, err := srv.paySvc.LinkCode(accA.Key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.paySvc.LinkRedeem(code, 60001); err != nil {
		t.Fatal(err)
	}
	ord, err := srv.paySvc.CreateOrder(accA.Key, "1m", "usdt", "bybit_uid")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.paySvc.Confirm(ord.ID, "owner", 0); err != nil {
		t.Fatal(err)
	}

	stop := make(chan struct{})
	// Calling twice must be safe (sync.Once prevents duplicate workers).
	bot.StartNotificationWorker(stop, 20*time.Millisecond)
	bot.StartNotificationWorker(stop, 20*time.Millisecond)
	time.Sleep(80 * time.Millisecond)
	close(stop)

	msg := lastMessageFor(*sent, 60001)
	if !strings.Contains(msg, ord.Code) {
		t.Fatalf("expected outbox worker to deliver activation message for %s, got %q", ord.Code, msg)
	}
}
