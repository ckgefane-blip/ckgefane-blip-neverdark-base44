package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestOrderLookupNeedsTheAccountKeyAndNeverReturnsIt(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	acc := store.RegisterAccount("dev-lookup", "Phone", "android")
	store.CreateOrder(&Order{
		ID: "ord_lookup_1", AccountKey: acc.Key, PlanCode: "PLUS", Currency: "RUB",
		Provider: "manual", AmountCents: 35999, Days: 30, Status: "waiting",
	})
	h := NewServer(store).Handler()
	call := func(key string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/v1/payments/orders?id=ord_lookup_1", nil)
		if key != "" {
			r.Header.Set("X-Account-Key", key)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := call(""); w.Code != http.StatusUnauthorized {
		t.Fatalf("lookup without a key = %d, want 401", w.Code)
	}
	if w := call("not-the-key"); w.Code != http.StatusUnauthorized {
		t.Fatalf("lookup with a wrong key = %d, want 401", w.Code)
	}
	w := call(acc.Key)
	if w.Code != http.StatusOK {
		t.Fatalf("lookup with the owner key = %d, want 200", w.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if got, ok := body["accountKey"]; ok && got != "" {
		t.Fatalf("order lookup returned the account key: %v", got)
	}
	if !strings.Contains(w.Body.String(), "ord_lookup_1") {
		t.Fatalf("order lookup did not return the order: %s", w.Body.String())
	}
	// The stored order keeps its key: the response is a copy.
	if stored, ok := store.GetOrder("ord_lookup_1"); !ok || stored.AccountKey != acc.Key {
		t.Fatal("order lookup mutated the stored account key")
	}
}
