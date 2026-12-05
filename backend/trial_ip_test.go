package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientIPIgnoresSpoofedForwardedFor(t *testing.T) {
	// Behind the local proxy: the proxy's own (rightmost) entry wins.
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("X-Forwarded-For", "1.2.3.4, 203.0.113.9")
	if got := clientIP(r); got != "203.0.113.9" {
		t.Fatalf("behind proxy: got %q, want 203.0.113.9", got)
	}
	// Direct public peer: headers are ignored entirely.
	r = httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "198.51.100.7:443"
	r.Header.Set("X-Forwarded-For", "1.2.3.4")
	if got := clientIP(r); got != "198.51.100.7" {
		t.Fatalf("direct peer: got %q, want 198.51.100.7", got)
	}
}

func TestAdminLockoutSurvivesForwardedForRotation(t *testing.T) {
	auth := PayRoleAuth("right-secret", "", "")
	for i := 0; i < 10; i++ {
		r := httptest.NewRequest("GET", "/v2/admin/claims", nil)
		r.RemoteAddr = "127.0.0.1:5000"
		r.Header.Set("X-Forwarded-For", "10.9.9."+string(rune('0'+i))+", 203.0.113.9")
		r.Header.Set("X-Admin-Secret", "wrong")
		auth(r)
	}
	r := httptest.NewRequest("GET", "/v2/admin/claims", nil)
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("X-Forwarded-For", "9.9.9.9, 203.0.113.9")
	r.Header.Set("X-Admin-Secret", "right-secret")
	if _, ok := auth(r); ok {
		t.Fatal("lockout bypassed by rotating the client part of X-Forwarded-For")
	}
}

func registerVia(t *testing.T, h http.Handler, deviceID, forwardedIP string) map[string]any {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"deviceId": deviceID, "deviceName": "Phone", "platform": "android"})
	r := httptest.NewRequest("POST", "/v1/accounts/register", bytes.NewReader(body))
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("X-Forwarded-For", forwardedIP)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("register status %d: %s", w.Code, w.Body.String())
	}
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return out
}

func TestTrialOncePerDevice(t *testing.T) {
	store, _ := NewStore("")
	h := NewServer(store).Handler()
	first := registerVia(t, h, "dev_same", "203.0.113.20")
	if first["active"] != true || first["planCode"] != "TRIAL" {
		t.Fatalf("first registration should get the trial: %v", first)
	}
	second := registerVia(t, h, "dev_same", "203.0.113.21")
	if second["active"] != false || second["planCode"] != "NONE" {
		t.Fatalf("same device must not get a second trial: %v", second)
	}
	noID := registerVia(t, h, "", "203.0.113.22")
	if noID["active"] != false {
		t.Fatalf("registration without a device ID must not get a trial: %v", noID)
	}
}

func TestTrialCapPerIP(t *testing.T) {
	store, _ := NewStore("")
	h := NewServer(store).Handler()
	for i := 0; i < trialsPerIPPerDay; i++ {
		got := registerVia(t, h, "dev_ip_"+string(rune('a'+i)), "203.0.113.30")
		if got["active"] != true {
			t.Fatalf("trial %d within the cap should be granted: %v", i+1, got)
		}
	}
	over := registerVia(t, h, "dev_ip_over", "203.0.113.30")
	if over["active"] != false {
		t.Fatalf("trial over the per-IP cap must not be granted: %v", over)
	}
	other := registerVia(t, h, "dev_ip_other", "203.0.113.31")
	if other["active"] != true {
		t.Fatalf("a different address should still get a trial: %v", other)
	}
}

func TestExistingAccountsBackfilledAsTrialUsed(t *testing.T) {
	store, _ := NewStore("")
	store.RegisterAccount("dev_old", "Phone", "android")
	store.state.TrialDevices = nil
	store.backfillTrialDevices()
	if !store.DeviceHadTrial("dev_old") {
		t.Fatal("devices of existing trial accounts must count as used after upgrade")
	}
}
