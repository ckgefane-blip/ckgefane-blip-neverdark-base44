package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type brokenEnt struct{ fail bool }

func (e *brokenEnt) ExtendAccount(_ string, days int, now time.Time) (time.Time, error) {
	if e.fail {
		return time.Time{}, errors.New("grant failed")
	}
	return now.AddDate(0, 0, days), nil
}
func (e *brokenEnt) ReduceAccount(string, int, time.Time) error { return nil }

func TestConfirmPartialIsAllOrNothing(t *testing.T) {
	ent := &brokenEnt{fail: true}
	dir := t.TempDir()
	s, err := NewPayService(filepath.Join(dir, "p.json"), ent)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateSettings("t", func(c *PaySettings) {
		c.Details["usdt"] = map[string]string{"bybit_uid": "87654321"}
	}); err != nil {
		t.Fatal(err)
	}
	o, err := s.CreateOrder("acct", "1m", "usdt", "bybit_uid")
	if err != nil {
		t.Fatal(err)
	}
	unchanged := func(step string) {
		t.Helper()
		got, _ := s.FindOrder(o.ID)
		if got.Status != PayCreated || got.LedgerMinor != 0 || got.ReceivedMinor != 0 || len(s.st.Ledger) != 0 {
			t.Fatalf("%s: state changed: %+v rows=%d", step, got, len(s.st.Ledger))
		}
	}
	if _, err := s.ConfirmPartial(o.ID, "owner", o.TotalMinor/2, true); err == nil {
		t.Fatal("expected grant error")
	}
	unchanged("grant failure")

	ent.fail = false
	good := s.path
	s.path = filepath.Join(dir, "missing", "p.json")
	if _, err := s.ConfirmPartial(o.ID, "owner", o.TotalMinor/2, false); err == nil {
		t.Fatal("expected save error")
	}
	unchanged("save failure")
	s.path = good

	if _, err := s.ConfirmPartial(o.ID, "owner", o.TotalMinor/2, true); err != nil {
		t.Fatal(err)
	}
	if len(s.st.Ledger) != 1 {
		t.Fatalf("ledger rows = %d", len(s.st.Ledger))
	}
}

func TestConfirmerAllowList(t *testing.T) {
	auth := PayRoleAuth("own", "", "conf")
	for _, c := range []struct {
		method, path string
		want         bool
	}{
		{"GET", "/v2/admin/claims", true},
		{"POST", "/v2/admin/orders/x/confirm", true},
		{"POST", "/v2/admin/orders/x/confirm-partial", true},
		{"POST", "/v2/admin/orders/x/reject", true},
		{"POST", "/v2/admin/orders/x/refund", false},
		{"POST", "/v2/admin/orders/x/refund-review", false},
		{"GET", "/v2/admin/overview", true},
		{"GET", "/v2/admin/summary", false},
		{"POST", "/v2/admin/nodes", false},
		{"PUT", "/v2/admin/settings", false},
	} {
		r := httptest.NewRequest(c.method, c.path, nil)
		r.Header.Set("X-Admin-Secret", "conf")
		if _, ok := auth(r); ok != c.want {
			t.Errorf("%s %s: allowed=%v", c.method, c.path, ok)
		}
	}
}

func TestOldAdminRoutesNeedTOTPAndAreLimited(t *testing.T) {
	os.Setenv("ADMIN_SECRET", "own")
	os.Setenv("ADMIN_TOTP_SECRET", "JBSWY3DPEHPK3PXP")
	defer os.Unsetenv("ADMIN_SECRET")
	defer os.Unsetenv("ADMIN_TOTP_SECRET")
	st, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	h := NewServer(st).Handler()
	call := func(secret, code string) int {
		r := httptest.NewRequest("GET", "/v1/admin/orders", nil)
		r.Header.Set("X-Admin-Secret", secret)
		r.Header.Set("X-Admin-TOTP", code)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	code := totpAt([]byte("Hello!\xde\xad\xbe\xef"), time.Now().Unix()/30)
	if call("own", "") != http.StatusUnauthorized {
		t.Fatal("password without TOTP accepted")
	}
	if call("own", code) != http.StatusOK {
		t.Fatal("password with TOTP refused")
	}
	for i := 0; i < 10; i++ {
		call("bad", "")
	}
	if call("own", code) != http.StatusUnauthorized {
		t.Fatal("no attempt limit")
	}
}
