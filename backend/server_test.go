package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

// enableLegacyV1ForTest registers the legacy /v1 payment routes for the tests
// that cover them. Production posture sets DISABLE_LEGACY_V1_PAYMENTS=1, which
// leaves those routes unregistered and would turn these tests into 404s on any
// machine that runs the suite with production flags.
func enableLegacyV1ForTest(t *testing.T) {
	t.Helper()
	t.Setenv("DISABLE_LEGACY_V1_PAYMENTS", "")
}

func TestRegisterRedeemAndNodesFlow(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ADMIN_SECRET", "adm-test")
	t.Setenv("WEBHOOK_SECRET", "hook-test")
	enableLegacyV1ForTest(t)

	srv := NewServer(store)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Register account
	resp, err := http.Post(ts.URL+"/v1/accounts/register", "application/json", bytes.NewBufferString(`{"deviceId":"dev1","deviceName":"Phone","platform":"android"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", resp.StatusCode)
	}
	var acc map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&acc)
	key, _ := acc["key"].(string)
	if key == "" {
		t.Fatal("expected generated account key")
	}

	// 2. Admin creates gift voucher and user redeems it
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/admin/gifts", bytes.NewBufferString(`{"code":"NVD-TEST-2026","days":30}`))
	req.Header.Set("X-Admin-Secret", "adm-test")
	admResp, _ := http.DefaultClient.Do(req)
	if admResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 creating gift, got %d", admResp.StatusCode)
	}

	redReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/gifts/redeem", bytes.NewBufferString(`{"code":"NVD-TEST-2026"}`))
	redReq.Header.Set("X-Account-Key", key)
	redResp, _ := http.DefaultClient.Do(redReq)
	if redResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 redeeming gift, got %d", redResp.StatusCode)
	}
	var redBody map[string]any
	_ = json.NewDecoder(redResp.Body).Decode(&redBody)
	if days, _ := redBody["daysRemaining"].(float64); days < 32 {
		t.Fatalf("expected >=32 days after 3+30, got %v", days)
	}

	// 3. Checkout without provider key honestly reports 503 provider_not_configured
	chkReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/payments/checkout", bytes.NewBufferString(`{"planCode":"M3","currency":"NGN"}`))
	chkReq.Header.Set("X-Account-Key", key)
	chkResp, _ := http.DefaultClient.Do(chkReq)
	if chkResp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when Paystack key not set, got %d", chkResp.StatusCode)
	}
}

func TestPaystackWebhookCreditsAccount(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PAYSTACK_SECRET_KEY", "sk_test_neverdark_secret")
	enableLegacyV1ForTest(t)

	acc := store.RegisterAccount("dev_pay", "Phone", "android")
	ord := &Order{
		ID:          "ord_paystack_1",
		AccountKey:  acc.Key,
		PlanCode:    "M3",
		Currency:    "NGN",
		Provider:    "paystack",
		AmountCents: 800,
		Days:        90,
		Status:      "waiting",
		CreatedAt:   time.Now().UTC(),
	}
	store.CreateOrder(ord)

	srv := NewServer(store)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	body := []byte(`{"event":"charge.success","data":{"reference":"ord_paystack_1"}}`)
	mac := hmac.New(sha512.New, []byte("sk_test_neverdark_secret"))
	mac.Write(body)
	sig := hex.EncodeToString(mac.Sum(nil))

	// Invalid signature must be rejected
	badReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/payments/webhook/paystack", bytes.NewReader(body))
	badReq.Header.Set("X-Paystack-Signature", "deadbeef")
	badResp, _ := http.DefaultClient.Do(badReq)
	if badResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad paystack signature, got %d", badResp.StatusCode)
	}

	// Valid HMAC-SHA512 signature credits 90 days
	okReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/payments/webhook/paystack", bytes.NewReader(body))
	okReq.Header.Set("X-Paystack-Signature", sig)
	okResp, _ := http.DefaultClient.Do(okReq)
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for valid paystack signature, got %d", okResp.StatusCode)
	}

	updatedAcc, _ := store.GetAccount(acc.Key, "", "", "")
	if daysRemaining(updatedAcc.ExpiresAt) < 92 {
		t.Fatalf("expected >=92 days after webhook credit, got %d", daysRemaining(updatedAcc.ExpiresAt))
	}
}

func TestDirectCryptoOrderAndTxReplayProtection(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("USDT_TRC20_ADDRESS", "T9yD14Nj9j7xAB4dbGeiX9h8unkKHxuWwb") // must be ignored
	t.Setenv("BYBIT_UID", "123456789")
	t.Setenv("TELEGRAM_BOT_USERNAME", "neverdark_pay_bot")
	enableLegacyV1ForTest(t)

	acc := store.RegisterAccount("dev_crypto", "Phone", "android")
	srv := NewServer(store)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/payments/direct-crypto", bytes.NewBufferString(`{"planCode":"M1"}`))
	req.Header.Set("X-Account-Key", acc.Key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", resp.StatusCode)
	}
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	if body["bybitUid"] != "123456789" || body["trc20Address"] != nil {
		t.Fatalf("unexpected direct crypto response: %v", body)
	}
	ord := body["order"].(map[string]any)
	orderID := ord["id"].(string)

	// Complete with txHash and ensure replay onto another order fails
	if _, _, err := store.CompleteOrderWithTx(orderID, "BEP20", "0xabc123def4567890"); err != nil {
		t.Fatalf("unexpected complete error: %v", err)
	}
	ord2 := &Order{
		ID:          "ord_second",
		AccountKey:  acc.Key,
		PlanCode:    "M1",
		Currency:    "USDT",
		Provider:    "direct_crypto",
		AmountCents: 300,
		Days:        30,
		Status:      "waiting",
		CreatedAt:   time.Now().UTC(),
	}
	store.CreateOrder(ord2)
	if _, _, err := store.CompleteOrderWithTx("ord_second", "BEP20", "0xabc123def4567890"); err == nil {
		t.Fatal("expected txHash replay error, got nil")
	}
}

func TestDirectSbpOrderAndAdminApproval(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ADMIN_SECRET", "adm-sbp")
	t.Setenv("SBP_PHONE", "+79990001122")
	t.Setenv("SBP_BANK", "T-Bank")
	t.Setenv("SBP_RECIPIENT", "OTSI")
	enableLegacyV1ForTest(t)

	acc := store.RegisterAccount("dev_sbp", "Phone", "android")
	srv := NewServer(store)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/payments/direct-sbp", bytes.NewBufferString(`{"planCode":"M1"}`))
	req.Header.Set("X-Account-Key", acc.Key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", resp.StatusCode)
	}
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	if body["sbpPhone"] != "+79990001122" || body["sbpBank"] != "T-Bank" {
		t.Fatalf("unexpected SBP response: %v", body)
	}
	ord := body["order"].(map[string]any)
	orderID := ord["id"].(string)

	appReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/admin/approve-order", bytes.NewBufferString(`{"orderId":"`+orderID+`","txRef":"sbp_ref_1"}`))
	appReq.Header.Set("X-Admin-Secret", "adm-sbp")
	appResp, _ := http.DefaultClient.Do(appReq)
	if appResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 approving SBP order, got %d", appResp.StatusCode)
	}
	updatedAcc, _ := store.GetAccount(acc.Key, "", "", "")
	if daysRemaining(updatedAcc.ExpiresAt) < 32 {
		t.Fatalf("expected >=32 days after SBP approval, got %d", daysRemaining(updatedAcc.ExpiresAt))
	}
}

func TestDirectNgnOrderAndMarkPaid(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ADMIN_SECRET", "adm-ngn")
	t.Setenv("NGN_BANK_NAME", "Opay / Access Bank")
	t.Setenv("NGN_ACCOUNT_NUMBER", "8100001122")
	t.Setenv("NGN_ACCOUNT_NAME", "OTSI")
	enableLegacyV1ForTest(t)

	acc := store.RegisterAccount("dev_ngn", "Phone", "android")
	srv := NewServer(store)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/payments/direct-ngn", bytes.NewBufferString(`{"planCode":"M1"}`))
	req.Header.Set("X-Account-Key", acc.Key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", resp.StatusCode)
	}
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	if body["ngnBankName"] != "Opay / Access Bank" || body["ngnAccountNumber"] != "8100001122" {
		t.Fatalf("unexpected NGN response: %v", body)
	}
	ord := body["order"].(map[string]any)
	orderID := ord["id"].(string)

	markReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/payments/mark-paid", bytes.NewBufferString(`{"orderId":"`+orderID+`","note":"sent via Opay"}`))
	markReq.Header.Set("X-Account-Key", acc.Key)
	markResp, err := http.DefaultClient.Do(markReq)
	if err != nil {
		t.Fatal(err)
	}
	defer markResp.Body.Close()
	if markResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 marking NGN order paid, got %d", markResp.StatusCode)
	}
	var markBody map[string]any
	_ = json.NewDecoder(markResp.Body).Decode(&markBody)
	markedOrd := markBody["order"].(map[string]any)
	if markedOrd["status"] != "confirming" {
		t.Fatalf("expected confirming status, got %v", markedOrd["status"])
	}

	appReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/admin/approve-order", bytes.NewBufferString(`{"orderId":"`+orderID+`","txRef":"ngn_ref_1"}`))
	appReq.Header.Set("X-Admin-Secret", "adm-ngn")
	appResp, _ := http.DefaultClient.Do(appReq)
	if appResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 approving NGN order, got %d", appResp.StatusCode)
	}
	updatedAcc, _ := store.GetAccount(acc.Key, "", "", "")
	if daysRemaining(updatedAcc.ExpiresAt) < 32 {
		t.Fatalf("expected >=32 days after NGN approval, got %d", daysRemaining(updatedAcc.ExpiresAt))
	}
}



