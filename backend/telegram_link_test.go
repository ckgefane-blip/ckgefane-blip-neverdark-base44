package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTelegramLinkCodeAuthAndIsolation(t *testing.T) {
	srv, _, accA := newFulfilmentTestEnv(t)
	accB := srv.store.RegisterAccount("dev-link-b", "PhoneB", "android")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Unauthenticated request rejected.
	resp, err := http.Post(ts.URL+"/v1/link/code", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /v1/link/code, got %d", resp.StatusCode)
	}

	// Customer A passes Customer B's key in the body -> backend MUST bind strictly to X-Account-Key (A).
	body, _ := json.Marshal(map[string]string{"account_key": accB.Key, "accountKey": accB.Key})
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/link/code", bytes.NewReader(body))
	req.Header.Set("X-Account-Key", accA.Key)
	resp, err = ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 for authenticated /v1/link/code, got %d", resp.StatusCode)
	}
	var created struct {
		Code             string `json:"code"`
		ExpiresInSeconds int    `json:"expires_in_seconds"`
		BotUsername      string `json:"bot_username"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if len(created.Code) != 8 || created.ExpiresInSeconds != 600 {
		t.Fatalf("unexpected link code response: %+v", created)
	}

	// Redeeming binds strictly to Customer A, never Customer B.
	linkedAcct, err := srv.paySvc.LinkRedeem(created.Code, 7001)
	if err != nil || linkedAcct != accA.Key {
		t.Fatalf("expected code bound to A (%s), got %s err=%v", accA.Key, linkedAcct, err)
	}

	// GET /v1/link/status reflects linked state for A and unlinked for B.
	checkStatus := func(key string) (bool, int64) {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/v1/link/status", nil)
		req.Header.Set("X-Account-Key", key)
		r, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var st struct {
			Linked     bool  `json:"linked"`
			TelegramID int64 `json:"telegram_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&st)
		return st.Linked, st.TelegramID
	}
	if linked, tgID := checkStatus(accA.Key); !linked || tgID != 7001 {
		t.Fatalf("expected A linked to 7001, got linked=%v tgID=%d", linked, tgID)
	}
	if linked, _ := checkStatus(accB.Key); linked {
		t.Fatal("expected B unlinked")
	}

	// Already-linked account A gets 409 ALREADY_LINKED.
	req2, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/link/code", nil)
	req2.Header.Set("X-Account-Key", accA.Key)
	r2, err := ts.Client().Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	_ = r2.Body.Close()
	if r2.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 for already-linked account, got %d", r2.StatusCode)
	}
}

func TestTelegramLinkRedeemSecurityAndConcurrency(t *testing.T) {
	srv, _, accA := newFulfilmentTestEnv(t)
	accB := srv.store.RegisterAccount("dev-link-sec-b", "PhoneB", "android")
	bp := srv.bp()

	// Regeneration invalidates previous unused code.
	c1, err := bp.LinkCode(accA.Key)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := bp.LinkCode(accA.Key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bp.LinkRedeem(c1, 8001); !errors.Is(err, ErrLinkCodeInvalid) {
		t.Fatalf("expected superseded code rejected, got %v", err)
	}

	// Concurrent consumption of c2: strictly 1 succeeds.
	var wg sync.WaitGroup
	okCount := 0
	var mu sync.Mutex
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(id int64) {
			defer wg.Done()
			if _, err := bp.LinkRedeem(c2, 8000+id); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}(int64(i + 1))
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("expected strictly 1 concurrent redeem to succeed, got %d", okCount)
	}

	// Reusing consumed code is rejected.
	if _, err := bp.LinkRedeem(c2, 8099); !errors.Is(err, ErrLinkCodeUsed) {
		t.Fatalf("expected ErrLinkCodeUsed, got %v", err)
	}

	// Expired code is rejected.
	cExp, err := bp.LinkCode(accB.Key)
	if err != nil {
		t.Fatal(err)
	}
	bp.mu.Lock()
	bp.state.Links[cExp].ExpiresAt = time.Now().UTC().Add(-time.Minute)
	bp.mu.Unlock()
	if _, err := bp.LinkRedeem(cExp, 9001); !errors.Is(err, ErrLinkCodeExpired) {
		t.Fatalf("expected ErrLinkCodeExpired, got %v", err)
	}

	// Telegram ID already linked to A cannot be silently linked to B.
	linkedTG, ok := bp.TelegramForAccount(accA.Key)
	if !ok {
		t.Fatal("expected A linked")
	}
	cB, err := bp.LinkCode(accB.Key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bp.LinkRedeem(cB, linkedTG); !errors.Is(err, ErrLinkTelegramTaken) {
		t.Fatalf("expected ErrLinkTelegramTaken, got %v", err)
	}
}

func TestTelegramLinkRateLimit(t *testing.T) {
	srv, _, acc := newFulfilmentTestEnv(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	for i := 0; i < 5; i++ {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/link/code", nil)
		req.Header.Set("X-Account-Key", acc.Key)
		r, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Body.Close()
		if r.StatusCode != http.StatusCreated {
			t.Fatalf("attempt %d: expected 201, got %d", i+1, r.StatusCode)
		}
	}
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/link/code", nil)
	req.Header.Set("X-Account-Key", acc.Key)
	r, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Body.Close()
	if r.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 RATE_LIMITED on 6th request, got %d", r.StatusCode)
	}
}

func TestTelegramLinkFeatureFlagDecoupling(t *testing.T) {
	// Default when unset: both TelegramLinkEnabled and MasterEnabled are false.
	t.Setenv("TELEGRAM_LINK_ENABLED", "")
	t.Setenv("PAYMENTS_V2_ENABLED", "")
	t.Setenv("LAVA_ENABLED", "")
	t.Setenv("BYBIT_ENABLED", "")
	t.Setenv("CRYPTOBOT_ENABLED", "")
	t.Setenv("NGN_PROVIDER_ENABLED", "")
	t.Setenv("TELEGRAM_STARS_TEST_ENABLED", "")

	defCfg := bpLoadConfig()
	if defCfg.TelegramLinkEnabled || defCfg.MasterEnabled {
		t.Fatalf("expected defaults false, got TelegramLinkEnabled=%v MasterEnabled=%v", defCfg.TelegramLinkEnabled, defCfg.MasterEnabled)
	}

	srv, _, acc := newFulfilmentTestEnv(t)
	t.Setenv("TELEGRAM_LINK_ENABLED", "")
	t.Setenv("PAYMENTS_V2_ENABLED", "")
	t.Setenv("LAVA_ENABLED", "")
	t.Setenv("BYBIT_ENABLED", "")
	t.Setenv("CRYPTOBOT_ENABLED", "")
	t.Setenv("NGN_PROVIDER_ENABLED", "")
	t.Setenv("TELEGRAM_STARS_TEST_ENABLED", "")
	srv.bp().cfg = bpLoadConfig()
	if srv.bp().cfg.TelegramLinkEnabled || srv.bp().cfg.MasterEnabled {
		t.Fatalf("expected defaults false, got TelegramLinkEnabled=%v MasterEnabled=%v", srv.bp().cfg.TelegramLinkEnabled, srv.bp().cfg.MasterEnabled)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	code, err := srv.bp().LinkCode(acc.Key)
	if err != nil {
		t.Fatal(err)
	}

	bot, sent, mu := newMockTelegramBot(t, srv, "999999")

	// When TELEGRAM_LINK_ENABLED=false, /link is disabled and does not redeem.
	if kind := bot.handleUpdate(makeTGTextUpdate(1, 5001, "/link "+code)); kind != "unknown_message" {
		t.Fatalf("expected /link disabled (unknown_message), got %q", kind)
	}
	if _, ok := srv.bp().AccountForTelegram(5001); ok {
		t.Fatal("expected account NOT linked when TELEGRAM_LINK_ENABLED=false")
	}

	// Enable ONLY TELEGRAM_LINK_ENABLED; keep PAYMENTS_V2_ENABLED=false.
	srv.bp().cfg.TelegramLinkEnabled = true
	if srv.bp().cfg.MasterEnabled {
		t.Fatal("expected MasterEnabled to remain false")
	}

	// /pair and all Blueprint payment commands must remain disabled.
	disabledCmds := []string{
		"/pair " + code,
		"/buy",
		"/plans",
		"/orders",
		"/tx ND-12345 hash",
		"/pending",
		"/done ND-12345",
		"/refund ND-12345",
		"/reply 5001 hello",
	}
	for i, text := range disabledCmds {
		kind := bot.handleUpdate(makeTGTextUpdate(int64(10+i), 999999, text))
		if kind != "unknown_message" {
			t.Fatalf("expected %q disabled (unknown_message), got %q", text, kind)
		}
	}
	if kind := bot.handleUpdate(makeTGCallbackUpdate(30, 5001, "pay:plan:1")); kind != "pay_callback_retired" {
		t.Fatalf("expected retired pay:* callback, got %q", kind)
	}

	// /link works independently when TELEGRAM_LINK_ENABLED=true.
	if kind := bot.handleUpdate(makeTGTextUpdate(40, 5001, "/link "+code)); kind != "bp_link_ok" {
		t.Fatalf("expected bp_link_ok, got %q", kind)
	}
	if gotAcct, ok := srv.bp().AccountForTelegram(5001); !ok || gotAcct != acc.Key {
		t.Fatalf("expected telegram 5001 linked to %s, got %s ok=%v", acc.Key, gotAcct, ok)
	}
	mu.Lock()
	reply := lastMessageFor(*sent, 5001)
	mu.Unlock()
	if strings.Contains(reply, "/buy") || strings.Contains(reply, "/orders") {
		t.Fatalf("expected link reply without payment commands when PAYMENTS_V2_ENABLED=false, got %q", reply)
	}

	// GET /v1/catalog must NOT switch into Blueprint mode.
	catResp, err := http.Get(ts.URL + "/v1/catalog")
	if err != nil {
		t.Fatal(err)
	}
	defer catResp.Body.Close()
	var cat struct {
		PaymentsV2Enabled bool `json:"payments_v2_enabled"`
	}
	if err := json.NewDecoder(catResp.Body).Decode(&cat); err != nil {
		t.Fatal(err)
	}
	if cat.PaymentsV2Enabled {
		t.Fatal("expected /v1/catalog payments_v2_enabled=false")
	}

	// POST /v1/orders remains blocked when PAYMENTS_V2_ENABLED=false.
	ordReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/orders", bytes.NewReader([]byte(`{"plan":"solo","currency":"RUB","method":"sbp"}`)))
	ordReq.Header.Set("X-Account-Key", acc.Key)
	ordReq.Header.Set("Content-Type", "application/json")
	ordResp, err := ts.Client().Do(ordReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = ordResp.Body.Close()
	if ordResp.StatusCode < 400 {
		t.Fatalf("expected POST /v1/orders blocked when PAYMENTS_V2_ENABLED=false, got HTTP %d", ordResp.StatusCode)
	}

	// No payment provider becomes active.
	for _, m := range []string{"card", "sbp", "bybit_uid", "cryptobot", "ngn_card", "ngn_transfer", "stars"} {
		if bpMethodEnabled(m) {
			t.Fatalf("expected payment method %q disabled", m)
		}
	}
}
