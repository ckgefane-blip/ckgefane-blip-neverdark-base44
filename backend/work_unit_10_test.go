package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestWU10V2OrderIdempotencyAndConcurrency(t *testing.T) {
	srv, accA, _, _, _ := newWU6Env(t)
	// The sold product: SBP, one month, table prices.
	srv.paySvc.st.Settings.WaysOn["sbp"] = true
	srv.paySvc.st.Settings.Details["sbp"] = map[string]string{"phone": "+70000000001", "bank": "Test", "recipient": "Test"}
	srv.paySvc.st.Settings.TierPrices = map[int]map[string]map[string]int64{
		3: {"1m": {"sbp": 35999}},
		5: {"1m": {"sbp": 52499}},
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Normal creation + replay with same key & same request returns original order.
	makeOrder := func(key string, devices int) (*http.Response, PayOrderView) {
		body, _ := json.Marshal(map[string]any{"plan": "1m", "way": "sbp", "devices": devices})
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v2/orders", bytes.NewReader(body))
		req.Header.Set("X-Account-Key", accA.Key)
		req.Header.Set("Idempotency-Key", key)
		r, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var v PayOrderView
		_ = json.NewDecoder(r.Body).Decode(&v)
		_ = r.Body.Close()
		return r, v
	}

	r1, o1 := makeOrder("idem-wu10-1", 3)
	if r1.StatusCode != http.StatusCreated || o1.ID == "" {
		t.Fatalf("expected 201 order created, got %d %+v", r1.StatusCode, o1)
	}
	r2, o2 := makeOrder("idem-wu10-1", 3)
	if r2.StatusCode != http.StatusOK || o2.ID != o1.ID {
		t.Fatalf("expected 200 replay of %s, got %d %s", o1.ID, r2.StatusCode, o2.ID)
	}

	// Same key + different request returns 409 Conflict.
	r3, _ := makeOrder("idem-wu10-1", 5)
	if r3.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 on fingerprint mismatch, got %d", r3.StatusCode)
	}

	// Concurrent duplicates create strictly 1 order.
	var wg sync.WaitGroup
	ids := make([]string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			o, _, err := srv.paySvc.CreateOrderWithIdempotency(accA.Key, "1m", "sbp", "", 3, "idem-concurrent")
			if err != nil {
				t.Errorf("concurrent create error: %v", err)
				return
			}
			ids[idx] = o.ID
		}(i)
	}
	wg.Wait()
	for i := 1; i < len(ids); i++ {
		if ids[i] == "" || ids[i] != ids[0] {
			t.Fatalf("concurrent idempotency created different orders: %v", ids)
		}
	}
}

func TestWU10SoftRevocationAndEnforcement(t *testing.T) {
	srv, accA, _, _, _ := newWU6Env(t)
	suf := last4(accA.Key)

	// Revoke keeps Account record present with Revoked=true.
	status, code := srv.store.revokeAccountBySuffixWithActor(suf, "owner", "fraud review")
	if status != http.StatusOK || code != "" {
		t.Fatalf("revoke failed: status=%d code=%s", status, code)
	}
	if _, ok := srv.store.state.Accounts[accA.Key]; !ok {
		t.Fatal("soft revocation must preserve Account record")
	}
	if !srv.store.IsAccountRevoked(accA.Key) {
		t.Fatal("expected account marked Revoked=true")
	}

	// Duplicate revoke is safe.
	if st2, _ := srv.store.revokeAccountBySuffixWithActor(suf, "owner", "dup"); st2 != http.StatusOK {
		t.Fatalf("duplicate revoke failed: %d", st2)
	}

	// Access paths reject revoked account.
	if _, err := srv.store.GetAccount(accA.Key, "dev-x", "X", "android"); !errors.Is(err, ErrAccountRevoked) {
		t.Fatalf("expected ErrAccountRevoked from GetAccount, got %v", err)
	}
	if _, err := srv.store.RemoveDevice(accA.Key, "dev-wu6-a"); !errors.Is(err, ErrAccountRevoked) {
		t.Fatalf("expected ErrAccountRevoked from RemoveDevice, got %v", err)
	}
	if _, err := srv.paySvc.CreateOrder(accA.Key, "1m", "usdt", "bybit_uid"); !errors.Is(err, ErrAccountRevoked) {
		t.Fatalf("expected ErrAccountRevoked from CreateOrder, got %v", err)
	}
	if _, _, err := srv.store.ApplyPlanGrantForOrderWithDuration("po_rev", accA.Key, 3, "PLUS", 30, time.Now().UTC()); !errors.Is(err, ErrAccountRevoked) {
		t.Fatalf("paid grant must never clear Revoked, got %v", err)
	}

	// Explicit owner restore works.
	if rst, _ := srv.store.restoreAccountBySuffix(suf, "owner", "cleared"); rst != http.StatusOK {
		t.Fatalf("restore failed: %d", rst)
	}
	if srv.store.IsAccountRevoked(accA.Key) {
		t.Fatal("expected account restored")
	}
}

func TestWU10RefundReviewAndLegacyRetirement(t *testing.T) {
	srv, accA, _, _, _ := newWU6Env(t)
	if err := srv.paySvc.UpdateSettings("owner", func(p *PaySettings) {
		p.TierPrices = map[int]map[string]map[string]int64{
			3: {"1m": {"usdt": 6500000}},
		}
	}); err != nil {
		t.Fatal(err)
	}
	ord, err := srv.paySvc.CreateOrderForProduct(accA.Key, "1m", "usdt", "bybit_uid", 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.paySvc.Confirm(ord.ID, "owner", 0); err != nil {
		t.Fatal(err)
	}

	// Without external confirmation: stays PayActive with refundStatus=review_required.
	rev, err := srv.paySvc.RefundReview(ord.ID, "owner", "customer asked", "", "", false)
	if err != nil || rev.Status != PayActive || rev.RefundStatus != "review_required" {
		t.Fatalf("expected PayActive + review_required, got %+v err=%v", rev, err)
	}

	// With explicit external confirmation + ref + preserve_entitlement: marks PayRefunded.
	fin, err := srv.paySvc.RefundReview(ord.ID, "owner", "returned in bank", "EXT-REF-99", "preserve_entitlement", true)
	if err != nil || fin.Status != PayRefunded || fin.RefundRef != "EXT-REF-99" {
		t.Fatalf("expected PayRefunded + EXT-REF-99, got %+v err=%v", fin, err)
	}

	// Legacy mutating /v1/payments/* routes return 410 Gone even when DISABLE_LEGACY_V1_PAYMENTS=false.
	t.Setenv("DISABLE_LEGACY_V1_PAYMENTS", "false")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	for _, ep := range []string{"/v1/payments/checkout", "/v1/payments/direct-sbp", "/v1/payments/direct-crypto", "/v1/payments/mark-paid", "/v1/payments/webhook"} {
		resp, err := http.Post(ts.URL+ep, "application/json", strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusGone {
			t.Fatalf("%s: expected 410 Gone, got %d", ep, resp.StatusCode)
		}
	}
}

func TestWU10PersistentTrialIPAndVoucherHardening(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")
	st, err := NewStore(statePath)
	if err != nil {
		t.Fatal(err)
	}

	// 3 trials allowed per IP/day; 4th does NOT receive trial.
	rawIP := "203.0.113.42"
	for i := 1; i <= 3; i++ {
		acc, err := st.RegisterAccountWithTrialAndIPErr("dev-ip-"+string(rune('0'+i)), "P", "android", rawIP, "secret-1", 3)
		if err != nil || !acc.TrialClaimed || acc.PlanCode != "TRIAL" {
			t.Fatalf("trial %d should succeed: acc=%+v err=%v", i, acc, err)
		}
	}
	acc4, err := st.RegisterAccountWithTrialAndIPErr("dev-ip-4", "P", "android", rawIP, "secret-1", 3)
	if err != nil || acc4.TrialClaimed || acc4.PlanCode != "NONE" {
		t.Fatalf("4th trial from same IP must be denied: acc=%+v err=%v", acc4, err)
	}

	// Raw IP must NOT be persisted in state.json.
	rawBytes, _ := os.ReadFile(statePath)
	if strings.Contains(string(rawBytes), rawIP) {
		t.Fatal("raw IP address leaked into state.json")
	}

	// Reload store (simulated restart): 5th trial from same IP is still denied.
	st2, err := NewStore(statePath)
	if err != nil {
		t.Fatal(err)
	}
	acc5, err := st2.RegisterAccountWithTrialAndIPErr("dev-ip-5", "P", "android", rawIP, "secret-1", 3)
	if err != nil || acc5.TrialClaimed {
		t.Fatalf("IP cap must survive restart: acc=%+v err=%v", acc5, err)
	}

	// Voucher creation & redemption are atomic, durable, and idempotent.
	v, err := st2.CreateVoucherErr("TEST-WU10", 10)
	if err != nil {
		t.Fatal(err)
	}
	accRedeem := st2.RegisterAccount("dev-v-1", "V", "android")
	if _, days, err := st2.RedeemVoucher(accRedeem.Key, v.Code); err != nil || days != 10 {
		t.Fatalf("voucher redeem failed: days=%d err=%v", days, err)
	}
	if _, _, err := st2.RedeemVoucher(accRedeem.Key, v.Code); err == nil {
		t.Fatal("duplicate voucher redeem must fail")
	}
	if _, ok := st2.GetGrantReceipt("voucher:" + v.Code); !ok {
		t.Fatal("expected durable GrantReceipt for redeemed voucher")
	}
}
