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

func TestRegisterRedeemAndNodesFlow(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ADMIN_SECRET", "adm-test")
	t.Setenv("WEBHOOK_SECRET", "hook-test")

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

	// 3. Retired legacy /v1/payments/checkout returns 410 Gone at code level
	chkReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/payments/checkout", bytes.NewBufferString(`{"planCode":"M3","currency":"NGN"}`))
	chkReq.Header.Set("X-Account-Key", key)
	chkResp, _ := http.DefaultClient.Do(chkReq)
	if chkResp.StatusCode != http.StatusGone {
		t.Fatalf("expected 410 Gone for retired /v1/payments/checkout, got %d", chkResp.StatusCode)
	}
}

func TestPaystackWebhookCreditsAccount(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PAYSTACK_SECRET_KEY", "sk_test_neverdark_secret")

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

	// Retired legacy Paystack webhook returns 410 Gone at code level (no second entitlement path).
	badReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/payments/webhook/paystack", bytes.NewReader(body))
	badReq.Header.Set("X-Paystack-Signature", "deadbeef")
	badResp, _ := http.DefaultClient.Do(badReq)
	if badResp.StatusCode != http.StatusGone {
		t.Fatalf("expected 410 Gone for retired paystack webhook, got %d", badResp.StatusCode)
	}

	okReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/payments/webhook/paystack", bytes.NewReader(body))
	okReq.Header.Set("X-Paystack-Signature", sig)
	okResp, _ := http.DefaultClient.Do(okReq)
	if okResp.StatusCode != http.StatusGone {
		t.Fatalf("expected 410 Gone for retired paystack webhook, got %d", okResp.StatusCode)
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
	if resp.StatusCode != http.StatusGone {
		t.Fatalf("expected 410 Gone for retired direct-crypto, got %d", resp.StatusCode)
	}

	// Preserve store-level CompleteOrderWithTx replay protection for historical orders.
	ord1 := &Order{
		ID:          "ord_first",
		AccountKey:  acc.Key,
		PlanCode:    "M1",
		Currency:    "USDT",
		Provider:    "direct_crypto",
		AmountCents: 300,
		Days:        30,
		Status:      "waiting",
		CreatedAt:   time.Now().UTC(),
	}
	store.CreateOrder(ord1)
	if _, _, err := store.CompleteOrderWithTx("ord_first", "BEP20", "0xabc123def4567890"); err != nil {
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
	if resp.StatusCode != http.StatusGone {
		t.Fatalf("expected 410 Gone for retired direct-sbp, got %d", resp.StatusCode)
	}
	appReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/admin/approve-order", bytes.NewBufferString(`{"orderId":"legacy_1","txRef":"sbp_ref_1"}`))
	appReq.Header.Set("X-Admin-Secret", "adm-sbp")
	appResp, _ := http.DefaultClient.Do(appReq)
	if appResp.StatusCode != http.StatusGone {
		t.Fatalf("expected 410 Gone for retired approve-order, got %d", appResp.StatusCode)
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
	if resp.StatusCode != http.StatusGone {
		t.Fatalf("expected 410 Gone for retired direct-ngn, got %d", resp.StatusCode)
	}
	markReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/payments/mark-paid", bytes.NewBufferString(`{"orderId":"legacy_1","note":"sent via Opay"}`))
	markReq.Header.Set("X-Account-Key", acc.Key)
	markResp, err := http.DefaultClient.Do(markReq)
	if err != nil {
		t.Fatal(err)
	}
	defer markResp.Body.Close()
	if markResp.StatusCode != http.StatusGone {
		t.Fatalf("expected 410 Gone for retired mark-paid, got %d", markResp.StatusCode)
	}
}



