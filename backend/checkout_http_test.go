package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestCheckoutSandboxHTTP(t *testing.T) {
	t.Setenv("ND_CHECKOUT_SANDBOX", "true")
	store, err := NewStore(filepath.Join(t.TempDir(), "checkout-sandbox.json"))
	if err != nil {
		t.Fatal(err)
	}
	account := store.RegisterAccountWithTrial("one", "phone", "android", false)
	other := store.RegisterAccountWithTrial("two", "phone", "android", false)
	server := NewServer(store).Handler()
	request := func(method, path, key, remote, body string, want int) checkoutOrderView {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.RemoteAddr = remote
		req.Header.Set("X-Account-Key", key)
		w := httptest.NewRecorder()
		server.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s got %d: %s", method, path, w.Code, w.Body.String())
		}
		var o checkoutOrderView
		_ = json.Unmarshal(w.Body.Bytes(), &o)
		return o
	}
	const local = "127.0.0.1:7777"
	const prefix = "/v3/checkout/orders"
	request(http.MethodPost, prefix, account.Key, "192.0.2.1:7777", `{"devices":3,"currency":"RUB"}`, 503)
	pending := request(http.MethodPost, prefix, account.Key, local, `{"devices":3,"currency":"RUB","amount":1}`, 200)
	if pending.Amount != 35999 || pending.Status != "awaiting_payment" {
		t.Fatalf("order: %+v", pending)
	}
	recovered := request(http.MethodGet, prefix+"/latest", account.Key, local, "", 200)
	if recovered.ID != pending.ID {
		t.Fatalf("recovery: %+v", recovered)
	}
	request(http.MethodGet, prefix+"/"+pending.ID, other.Key, local, "", 404)
	active := request(http.MethodPost, prefix+"/"+pending.ID+"/simulate", account.Key, local, "", 200)
	duplicate := request(http.MethodPost, prefix+"/"+pending.ID+"/simulate", account.Key, local, "", 200)
	if active.Status != "active" || active.ActiveUntil == nil || duplicate.ActiveUntil == nil || !active.ActiveUntil.Equal(*duplicate.ActiveUntil) {
		t.Fatalf("activation: %+v, %+v", active, duplicate)
	}
	t.Setenv("ND_CHECKOUT_SANDBOX", "false")
	request(http.MethodPost, prefix+"/"+pending.ID+"/simulate", account.Key, local, "", 503)
}
