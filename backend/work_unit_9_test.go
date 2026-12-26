package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWU9AdminContractsAndXSSDefense(t *testing.T) {
	srv, accA, _, _, _ := newWU6Env(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Create and claim an order with a malicious XSS note.
	ord, err := srv.paySvc.CreateOrder(accA.Key, "1m", "usdt", "bybit_uid")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.paySvc.Claim(ord.ID, accA.Key, `<script>alert("xss")</script>`); err != nil {
		t.Fatal(err)
	}

	// GET /v2/admin/claims returns {"claims": [...]}.
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/v2/admin/claims", nil)
	req.Header.Set("X-Admin-Secret", "adm-wu6")
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var claimsBody struct {
		Claims []payAdminView `json:"claims"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&claimsBody); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(claimsBody.Claims) != 1 || claimsBody.Claims[0].ID != ord.ID {
		t.Fatalf("unexpected /v2/admin/claims body: status=%d %+v", resp.StatusCode, claimsBody)
	}

	// GET /v2/admin/unmatched returns {"unmatched": [...]}.
	uReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/v2/admin/unmatched", nil)
	uReq.Header.Set("X-Admin-Secret", "adm-wu6")
	uResp, err := ts.Client().Do(uReq)
	if err != nil {
		t.Fatal(err)
	}
	var uBody struct {
		Unmatched []PayUnmatched `json:"unmatched"`
	}
	if err := json.NewDecoder(uResp.Body).Decode(&uBody); err != nil {
		t.Fatal(err)
	}
	_ = uResp.Body.Close()
	if uResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /v2/admin/unmatched, got %d", uResp.StatusCode)
	}

	// Verify admin dashboard HTML includes esc(), Open, +7d, -7d, Revoke Key, and no raw claimNote innerHTML.
	if !strings.Contains(adminDashboardHTML, "function esc(") ||
		!strings.Contains(adminDashboardHTML, "esc(c.claimNote") ||
		!strings.Contains(adminDashboardHTML, "+7d") ||
		!strings.Contains(adminDashboardHTML, "-7d") ||
		!strings.Contains(adminDashboardHTML, "Revoke Key") ||
		!strings.Contains(adminDashboardHTML, "d.unmatched && d.unmatched.id") {
		t.Fatal("admin dashboard HTML missing required XSS escaping or contract/control updates")
	}

	// wirePayNotify must NOT register a duplicate direct claim sender.
	if srv.paySvc.Notify != nil {
		t.Fatal("expected paySvc.Notify to be nil (durable outbox is single notification path)")
	}
}

func TestWU9TierPricesSettingsPersistenceAndValidation(t *testing.T) {
	srv, _, _, _, _ := newWU6Env(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Valid TierPrices saved via PUT /v2/admin/settings.
	payload := map[string]any{
		"prices": map[string]any{
			"1m":  map[string]any{"usdt": 3000000},
			"3m":  map[string]any{"usdt": 8000000},
			"12m": map[string]any{"usdt": 24000000},
		},
		"tierPrices": map[string]any{
			"1": map[string]any{"1m": map[string]any{"usdt": 3000000}},
			"3": map[string]any{"1m": map[string]any{"usdt": 6500000}},
		},
		"waysOn": map[string]any{"usdt": true},
	}
	b, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/v2/admin/settings", bytes.NewReader(b))
	req.Header.Set("X-Admin-Secret", "adm-wu6")
	req.Header.Set("Content-Type", "application/json")
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 saving valid tierPrices, got %d", resp.StatusCode)
	}
	got := srv.paySvc.Settings()
	if got.TierPrices[3]["1m"]["usdt"] != 6500000 {
		t.Fatalf("tierPrices not persisted via admin settings API: %+v", got.TierPrices)
	}

	// Invalid device tier rejected with 400.
	badPayload := map[string]any{
		"prices":     payload["prices"],
		"tierPrices": map[string]any{"7": map[string]any{"1m": map[string]any{"usdt": 1000}}},
		"waysOn":     map[string]any{"usdt": true},
	}
	bb, _ := json.Marshal(badPayload)
	breq, _ := http.NewRequest(http.MethodPut, ts.URL+"/v2/admin/settings", bytes.NewReader(bb))
	breq.Header.Set("X-Admin-Secret", "adm-wu6")
	bresp, _ := ts.Client().Do(breq)
	_ = bresp.Body.Close()
	if bresp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid tierPrices device tier, got %d", bresp.StatusCode)
	}
}

func TestWU9PersistenceFailClosedTrialAdjustCodesAndLegacyBP(t *testing.T) {
	dir := t.TempDir()

	// Corrupt state.json fails closed.
	badState := filepath.Join(dir, "bad_state.json")
	_ = os.WriteFile(badState, []byte("{corrupt"), 0o600)
	if _, err := NewStore(badState); err == nil {
		t.Fatal("expected NewStore to fail closed on corrupt state.json")
	}

	// Corrupt pay_codes.json sets LoadErr.
	badCodes := filepath.Join(dir, "bad_codes.json")
	_ = os.WriteFile(badCodes, []byte("{corrupt"), 0o600)
	if cs := NewPayCodeStore(badCodes); cs.LoadErr == nil {
		t.Fatal("expected NewPayCodeStore to report LoadErr on corrupt JSON")
	}

	// RegisterAccountWithTrialErr rolls back on persistence failure.
	st, err := NewStore(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	origPath := st.filePath
	st.filePath = filepath.Join(dir, "missing", "sub", "state.json")
	if _, err := st.RegisterAccountWithTrialErr("dev-fail-1", "Phone", "android", true); err == nil {
		t.Fatal("expected error on failed trial persistence")
	}
	st.filePath = origPath
	if st.DeviceHadTrial("dev-fail-1") {
		t.Fatal("failed registration must roll back TrialDevices")
	}

	// Valid trial + owner adjustment preserves TRIAL plan and is idempotent.
	acc, err := st.RegisterAccountWithTrialErr("dev-ok-1", "Phone", "android", true)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	ev1, reused1, err := st.ApplyAdjustmentForEvent("adj-1", acc.Key, 7, "owner", "goodwill", now)
	if err != nil || reused1 || ev1.PlanCode != "TRIAL" {
		t.Fatalf("unexpected adjustment result: ev=%+v reused=%v err=%v", ev1, reused1, err)
	}
	ev2, reused2, err := st.ApplyAdjustmentForEvent("adj-1", acc.Key, 7, "owner", "goodwill", now)
	if err != nil || !reused2 || !ev2.ExpiresAt.Equal(ev1.ExpiresAt) {
		t.Fatalf("expected idempotent adjustment reuse, got reused=%v err=%v", reused2, err)
	}
	if st.state.Accounts[acc.Key].PlanCode != "TRIAL" {
		t.Fatal("owner adjustment must preserve TRIAL PlanCode")
	}

	// Code redemption is idempotent via durable GrantReceipt.
	cs := NewPayCodeStore(filepath.Join(dir, "pay_codes.json"))
	rawCodes, err := cs.CreateBatchErr("gift", 14, 1)
	if err != nil || len(rawCodes) != 1 {
		t.Fatalf("CreateBatchErr failed: %v", err)
	}
	expBefore := st.state.Accounts[acc.Key].ExpiresAt
	days, _, codeErr := cs.Redeem("lim", acc.Key, rawCodes[0], st)
	if codeErr != "" || days != 14 {
		t.Fatalf("first redeem failed: days=%d err=%s", days, codeErr)
	}
	if _, _, codeErr2 := cs.Redeem("lim", acc.Key, rawCodes[0], st); codeErr2 != "code_used" {
		t.Fatalf("expected code_used on repeat redeem, got %q", codeErr2)
	}
	if !st.state.Accounts[acc.Key].ExpiresAt.After(expBefore) {
		t.Fatal("expected account expiry extended by redeemed code")
	}

	// Historical Blueprint mirrored PayOrder (Devices==0) reconciles against plan receipt.
	ps, err := NewPayService(filepath.Join(dir, "payments.json"), st)
	if err != nil {
		t.Fatal(err)
	}
	ps.now = func() time.Time { return now }
	if err := ps.UpdateSettings("owner", func(p *PaySettings) {
		p.Prices["1m"]["usdt"] = 3000000
		p.Prices["3m"]["usdt"] = 8000000
		p.Prices["12m"]["usdt"] = 24000000
		p.WaysOn["usdt"] = true
		p.Details["usdt"] = map[string]string{"bybit_uid": "555666777"}
	}); err != nil {
		t.Fatal(err)
	}
	ord, err := ps.CreateOrder(acc.Key, "1m", "usdt", "bybit_uid")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.ApplyPlanGrantForOrder(ord.ID, acc.Key, 3, "PLUS", now); err != nil {
		t.Fatal(err)
	}
	repaired, err := ps.ReconcileDurableReceipts()
	if err != nil || repaired != 1 {
		t.Fatalf("expected historical BP plan receipt (Devices==0) to reconcile, got repaired=%d err=%v", repaired, err)
	}
}
