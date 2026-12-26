package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestTelegramLinkCodeAuthAndIsolation(t *testing.T) {
	srv, _, accA := newFulfilmentTestEnv(t)
	accB := srv.store.RegisterAccount("dev-link-b", "PhoneB", "android")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Unauthenticated request rejected.
	resp, err := http.Post(ts.URL+"/v1/link/code", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /v1/link/code, got %d", resp.StatusCode)
	}

	// Customer A passes Customer B's key in the body -> backend MUST bind strictly to X-Account-Key (A).
	body, _ := json.Marshal(map[string]string{"account_key": accB.Key, "accountKey": accB.Key})
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/link/code", bytes.NewReader(body))
	req.Header.Set("X-Account-Key", accA.Key)
	resp, err = ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 for authenticated /v1/link/code, got %d", resp.StatusCode)
	}
	var created struct {
		Code             string `json:"code"`
		ExpiresInSeconds int    `json:"expires_in_seconds"`
		BotUsername      string `json:"bot_username"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if len(created.Code) != 8 || created.ExpiresInSeconds != 600 {
		t.Fatalf("unexpected link code response: %+v", created)
	}

	// Redeeming binds strictly to Customer A, never Customer B.
	linkedAcct, err := srv.bp().LinkRedeem(created.Code, 7001)
	if err != nil || linkedAcct != accA.Key {
		t.Fatalf("expected code bound to A (%s), got %s err=%v", accA.Key, linkedAcct, err)
	}

	// GET /v1/link/status reflects linked state for A and unlinked for B.
	checkStatus := func(key string) (bool, int64) {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/v1/link/status", nil)
		req.Header.Set("X-Account-Key", key)
		r, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var st struct {
			Linked     bool  `json:"linked"`
			TelegramID int64 `json:"telegram_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&st)
		return st.Linked, st.TelegramID
	}
	if linked, tgID := checkStatus(accA.Key); !linked || tgID != 7001 {
		t.Fatalf("expected A linked to 7001, got linked=%v tgID=%d", linked, tgID)
	}
	if linked, _ := checkStatus(accB.Key); linked {
		t.Fatal("expected B unlinked")
	}

	// Already-linked account A gets 409 ALREADY_LINKED.
	req2, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/link/code", nil)
	req2.Header.Set("X-Account-Key", accA.Key)
	r2, err := ts.Client().Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	_ = r2.Body.Close()
	if r2.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 for already-linked account, got %d", r2.StatusCode)
	}
}

func TestTelegramLinkRedeemSecurityAndConcurrency(t *testing.T) {
	srv, _, accA := newFulfilmentTestEnv(t)
	accB := srv.store.RegisterAccount("dev-link-sec-b", "PhoneB", "android")
	bp := srv.bp()

	// Regeneration invalidates previous unused code.
	c1, err := bp.LinkCode(accA.Key)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := bp.LinkCode(accA.Key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bp.LinkRedeem(c1, 8001); !errors.Is(err, ErrLinkCodeInvalid) {
		t.Fatalf("expected superseded code rejected, got %v", err)
	}

	// Concurrent consumption of c2: strictly 1 succeeds.
	var wg sync.WaitGroup
	okCount := 0
	var mu sync.Mutex
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(id int64) {
			defer wg.Done()
			if _, err := bp.LinkRedeem(c2, 8000+id); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}(int64(i + 1))
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("expected strictly 1 concurrent redeem to succeed, got %d", okCount)
	}

	// Reusing consumed code is rejected.
	if _, err := bp.LinkRedeem(c2, 8099); !errors.Is(err, ErrLinkCodeUsed) {
		t.Fatalf("expected ErrLinkCodeUsed, got %v", err)
	}

	// Expired code is rejected.
	cExp, err := bp.LinkCode(accB.Key)
	if err != nil {
		t.Fatal(err)
	}
	bp.mu.Lock()
	bp.state.Links[cExp].ExpiresAt = time.Now().UTC().Add(-time.Minute)
	bp.mu.Unlock()
	if _, err := bp.LinkRedeem(cExp, 9001); !errors.Is(err, ErrLinkCodeExpired) {
		t.Fatalf("expected ErrLinkCodeExpired, got %v", err)
	}

	// Telegram ID already linked to A cannot be silently linked to B.
	linkedTG, ok := bp.TelegramForAccount(accA.Key)
	if !ok {
		t.Fatal("expected A linked")
	}
	cB, err := bp.LinkCode(accB.Key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bp.LinkRedeem(cB, linkedTG); !errors.Is(err, ErrLinkTelegramTaken) {
		t.Fatalf("expected ErrLinkTelegramTaken, got %v", err)
	}
}

func TestTelegramLinkRateLimit(t *testing.T) {
	srv, _, acc := newFulfilmentTestEnv(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	for i := 0; i < 5; i++ {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/link/code", nil)
		req.Header.Set("X-Account-Key", acc.Key)
		r, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Body.Close()
		if r.StatusCode != http.StatusCreated {
			t.Fatalf("attempt %d: expected 201, got %d", i+1, r.StatusCode)
		}
	}
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/link/code", nil)
	req.Header.Set("X-Account-Key", acc.Key)
	r, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Body.Close()
	if r.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 RATE_LIMITED on 6th request, got %d", r.StatusCode)
	}
}
