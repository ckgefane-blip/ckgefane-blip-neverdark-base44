package main

import (
	"encoding/base32"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTOTPVerificationAndRoles(t *testing.T) {
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))
	now := time.Now().UTC()
	code := totpAt([]byte("12345678901234567890"), now.Unix()/30)
	if !verifyTOTP(secret, code, now) {
		t.Fatal("expected valid TOTP to pass")
	}
	if verifyTOTP(secret, "000000", now) && code != "000000" {
		t.Fatal("expected invalid TOTP to fail")
	}

	auth := PayRoleAuth("owner-sec", secret, "conf-sec")

	// Owner without TOTP fails
	r1 := httptest.NewRequest(http.MethodGet, "/v2/admin/settings", nil)
	r1.Header.Set("X-Admin-Secret", "owner-sec")
	if _, ok := auth(r1); ok {
		t.Fatal("expected owner without TOTP to be rejected")
	}

	// Owner with valid TOTP passes Settings
	r2 := httptest.NewRequest(http.MethodGet, "/v2/admin/settings", nil)
	r2.Header.Set("X-Admin-Secret", "owner-sec")
	r2.Header.Set("X-Admin-TOTP", code)
	if actor, ok := auth(r2); !ok || actor != "owner" {
		t.Fatalf("expected owner auth, got %q %v", actor, ok)
	}

	// Confirmer allowed on /claims, refused on /settings
	r3 := httptest.NewRequest(http.MethodGet, "/v2/admin/claims", nil)
	r3.Header.Set("X-Admin-Secret", "conf-sec")
	if actor, ok := auth(r3); !ok || actor != "confirmer" {
		t.Fatalf("expected confirmer on claims, got %q %v", actor, ok)
	}

	r4 := httptest.NewRequest(http.MethodGet, "/v2/admin/settings", nil)
	r4.Header.Set("X-Admin-Secret", "conf-sec")
	if _, ok := auth(r4); ok {
		t.Fatal("expected confirmer to be refused on settings")
	}
}
