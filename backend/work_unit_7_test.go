package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWU7UnifiedCatalogAndOrderSnapshot(t *testing.T) {
	srv, accA, accB, _, _ := newWU6Env(t)
	// The sold product: SBP, one month, table prices.
	srv.paySvc.st.Settings.WaysOn["sbp"] = true
	srv.paySvc.st.Settings.Details["sbp"] = map[string]string{"phone": "+70000000001", "bank": "Test", "recipient": "Test"}
	srv.paySvc.st.Settings.Prices["1m"]["sbp"] = 14999
	srv.paySvc.st.Settings.TierPrices = map[int]map[string]map[string]int64{
		3: {"1m": {"sbp": 35999}},
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Unified GET /v2/payment-card returns enabled ways + tiers + authoritative tierPrices.
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/v2/payment-card", nil)
	req.Header.Set("X-Account-Key", accA.Key)
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var card struct {
		Ways       map[string]any                          `json:"ways"`
		Tiers      []checkoutTier                          `json:"tiers"`
		TierPrices map[string]map[string]map[string]string `json:"tierPrices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&card); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(card.Tiers) != 4 {
		t.Fatalf("expected 200 with 4 tiers, got %d tiers=%d", resp.StatusCode, len(card.Tiers))
	}
	if got := card.TierPrices["3"]["1m"]["sbp"]; got != "359.99" {
		t.Fatalf("expected tierPrices[3][1m][sbp]=359.99 from the price table, got %q", got)
	}
	if _, ok := card.Ways["sbp"]; !ok {
		t.Fatal("expected the sbp way in the unified catalog")
	}
	if _, ok := card.Ways["usdt"]; ok {
		t.Fatal("only SBP is sold: usdt must not be offered")
	}
	if _, ok := card.Ways["ngn"]; ok {
		t.Fatal("disabled ngn way must not be offered")
	}

	// 4. Invalid device limit rejected.
	badBody, _ := json.Marshal(map[string]any{"plan": "1m", "way": "sbp", "devices": 99})
	badReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v2/orders", bytes.NewReader(badBody))
	badReq.Header.Set("X-Account-Key", accA.Key)
	badResp, _ := ts.Client().Do(badReq)
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid devices, got %d", badResp.StatusCode)
	}

	// Unconfigured multi-device tier (devices=10) must fail closed (409) instead of charging flat price.
	missBody, _ := json.Marshal(map[string]any{"plan": "1m", "way": "sbp", "devices": 10})
	missReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v2/orders", bytes.NewReader(missBody))
	missReq.Header.Set("X-Account-Key", accA.Key)
	missResp, _ := ts.Client().Do(missReq)
	_ = missResp.Body.Close()
	if missResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 for unpriced device tier, got %d", missResp.StatusCode)
	}

	// 5 & 6. Client-supplied price cannot override backend TierPrices; devices & price are snapshotted.
	ordBody, _ := json.Marshal(map[string]any{
		"plan": "1m", "way": "sbp", "devices": 3,
		"amountMinor": 1, "totalMinor": 1, "price": 1,
	})
	ordReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v2/orders", bytes.NewReader(ordBody))
	ordReq.Header.Set("X-Account-Key", accA.Key)
	ordResp, err := ts.Client().Do(ordReq)
	if err != nil {
		t.Fatal(err)
	}
	var ord PayOrderView
	_ = json.NewDecoder(ordResp.Body).Decode(&ord)
	_ = ordResp.Body.Close()
	if ordResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 order created, got %d", ordResp.StatusCode)
	}
	if ord.Devices != 3 || ord.AmountMinor < 35999 || ord.AmountMinor >= 36200 {
		t.Fatalf("expected order priced from TierPrices (359.99 RUB + offset), got %+v", ord)
	}

	// Legacy duration-only order (devices=0) still uses Settings.Prices[plan][way].
	legOrd, err := srv.paySvc.CreateOrder(accA.Key, "1m", "usdt", "bybit_uid")
	if err != nil {
		t.Fatalf("legacy devices=0 order failed: %v", err)
	}
	if legOrd.Devices != 0 || legOrd.BaseMinor != 3000000 {
		t.Fatalf("expected legacy base 3000000, got %+v", legOrd)
	}

	// 9 & 10. Account B cannot read or claim Account A's order.
	getB, _ := http.NewRequest(http.MethodGet, ts.URL+"/v2/orders/"+ord.ID, nil)
	getB.Header.Set("X-Account-Key", accB.Key)
	rGetB, _ := ts.Client().Do(getB)
	_ = rGetB.Body.Close()
	if rGetB.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 when B reads A's order, got %d", rGetB.StatusCode)
	}
	claimB, _ := http.NewRequest(http.MethodPost, ts.URL+"/v2/orders/"+ord.ID+"/claim", bytes.NewReader([]byte(`{"note":"STEAL-123"}`)))
	claimB.Header.Set("X-Account-Key", accB.Key)
	rClaimB, _ := ts.Client().Do(claimB)
	_ = rClaimB.Body.Close()
	if rClaimB.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 when B claims A's order, got %d", rClaimB.StatusCode)
	}

	// 11. Settings price change affects only new orders.
	origAmt := ord.AmountMinor
	srv.paySvc.st.Settings.TierPrices[3]["1m"]["sbp"] = 99999
	checkA, _ := srv.paySvc.Get(ord.ID, accA.Key)
	if checkA.TotalMinor != origAmt {
		t.Fatalf("settings change mutated existing order: got %d want %d", checkA.TotalMinor, origAmt)
	}

	// 12. Compatibility /v3/checkout/catalog is read-only and backed by PayService.
	catResp, _ := http.Get(ts.URL + "/v3/checkout/catalog")
	var compat struct {
		EnabledMethods []string `json:"enabledMethods"`
	}
	_ = json.NewDecoder(catResp.Body).Decode(&compat)
	_ = catResp.Body.Close()
	if catResp.StatusCode != http.StatusOK || len(compat.EnabledMethods) != 1 || compat.EnabledMethods[0] != "sbp" {
		t.Fatalf("expected compat catalog enabledMethods=[sbp], got %d %+v", catResp.StatusCode, compat.EnabledMethods)
	}

	// 13. Retired Blueprint POST /v1/orders returns 410 Gone when PAYMENTS_V2_ENABLED=false.
	bpReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/orders", bytes.NewReader([]byte(`{"devices":1,"currency":"RUB","method":"sbp"}`)))
	bpReq.Header.Set("X-Account-Key", accA.Key)
	bpResp, _ := ts.Client().Do(bpReq)
	_ = bpResp.Body.Close()
	if bpResp.StatusCode != http.StatusGone {
		t.Fatalf("expected 410 Gone for retired POST /v1/orders, got %d", bpResp.StatusCode)
	}
}
