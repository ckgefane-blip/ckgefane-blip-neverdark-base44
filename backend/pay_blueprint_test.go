package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func bpTestService(t *testing.T) (*bpService, *httptest.Server) {
	t.Helper()
	n := 0
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/invoices") {
			n++
			_ = json.NewEncoder(w).Encode(map[string]any{"url": "https://pay.example/checkout/1", "id": fmt.Sprintf("inv-%d", n)})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "paid", "amount": "359.99", "currency": "RUB"})
	}))
	t.Cleanup(fake.Close)
	t.Setenv("PAYMENTS_V2_ENABLED", "true")
	t.Setenv("LAVA_ENABLED", "true")
	s, err := newBPService(filepath.Join(t.TempDir(), "bp.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.providers["lava_top"] = &bpHTTPProvider{id: "lava_top", baseURL: fake.URL,
		apiKey: "testkey", webhookKey: "testsecret", client: fake.Client()}
	return s, fake
}

func TestBlueprintCatalogueAndPlanChange(t *testing.T) {
	if v, ok := bpPriceMinor("RUB", 3); !ok || v != 35999 {
		t.Fatalf("RUB 3 devices = %d %v", v, ok)
	}
	if _, ok := bpPriceMinor("NGN", 1); ok {
		t.Fatal("NGN price must be owner-fill, absent by default")
	}
	d, err := bpPlanChangeDays(3, 5, 10) // T11
	if err != nil || d < 36.85 || d > 36.87 {
		t.Fatalf("T11 upgrade days=%v err=%v", d, err)
	}
	d, err = bpPlanChangeDays(10, 3, 20) // T12
	if err != nil || d < 79.99 || d > 80.01 {
		t.Fatalf("T12 downgrade days=%v err=%v", d, err)
	}
}

func TestBlueprintOrderIdempotentAndMethodDisabled(t *testing.T) {
	s, _ := bpTestService(t)
	o1, st, err := s.CreateOrder(context.Background(), "acct1", 3, "RUB", "sbp", "app", "idem-1", "")
	if err != nil || st != 201 || o1.AmountMinor != 35999 || o1.Checkout.URL == "" {
		t.Fatalf("create: %+v %d %v", o1, st, err)
	}
	o2, st, err := s.CreateOrder(context.Background(), "acct1", 3, "RUB", "sbp", "app", "idem-1", "")
	if err != nil || st != 200 || o2.ID != o1.ID { // T01
		t.Fatalf("T01 idempotent: %+v %d %v", o2, st, err)
	}
	if _, st, _ := s.CreateOrder(context.Background(), "acct1", 1, "NGN", "ngn_card", "app", "idem-2", ""); st != 422 {
		t.Fatalf("T21 disabled method status=%d", st)
	}
	if bpMethodEnabled("stars") {
		t.Fatal("Stars must stay paused")
	}
}

func TestBlueprintWebhookFlow(t *testing.T) {
	s, _ := bpTestService(t)
	o, _, err := s.CreateOrder(context.Background(), "acct1", 3, "RUB", "card", "app", "idem-w", "")
	if err != nil {
		t.Fatal(err)
	}
	prov := s.providers["lava_top"]
	raw := []byte(fmt.Sprintf(`{"event_id":"ev1","provider_ref":"inv-1","client_reference":"%s","status":"paid","amount":"359.99","currency":"RUB"}`, o.ID))
	hdr := http.Header{"X-Api-Key": {"wrong"}}
	if _, err := prov.VerifyWebhook(hdr, raw); err == nil { // T03
		t.Fatal("T03 invalid signature accepted")
	}
	hdr.Set("X-Api-Key", "testsecret")
	ev, err := prov.VerifyWebhook(hdr, raw)
	if err != nil {
		t.Fatal(err)
	}
	if state := s.ApplyEvent("lava_top", ev); state != bpPaidElig {
		t.Fatalf("paid state=%s (must be eligible only, no auto-grant)", state)
	}
	if state := s.ApplyEvent("lava_top", ev); state != bpPaidElig { // T02 replay
		t.Fatalf("T02 replay state=%s", state)
	}
	// Admin accept fails closed without manual activator wired.
	if _, err := s.AdminAccept(o.ID, "owner", "checked"); err == nil {
		t.Fatal("accept without manual activator must fail closed")
	}
	grants := 0
	s.ManualActivator = func(ord *bpOrder, actor string) error { grants++; return nil }
	done, err := s.AdminAccept(o.ID, "owner", "checked")
	if err != nil || done.State != bpFulfilled || grants != 1 {
		t.Fatalf("manual accept: %+v %v grants=%d", done, err, grants)
	}
	if done2, err := s.AdminAccept(o.ID, "owner", "again"); err != nil || done2.State != bpFulfilled || grants != 1 {
		t.Fatalf("retry accept must be idempotent, exactly one grant: %+v %v grants=%d", done2, err, grants)
	}
}

func TestBlueprintMismatchLateAndReconcile(t *testing.T) {
	s, _ := bpTestService(t)
	o, _, _ := s.CreateOrder(context.Background(), "acct1", 3, "RUB", "card", "app", "idem-m", "")
	ev := bpEvent{EventID: "e-m", OrderID: o.ID, Status: "paid", AmountMinor: 100, Currency: "RUB"}
	if state := s.ApplyEvent("lava_top", ev); state != bpNeedsReview { // T06
		t.Fatalf("T06 underpaid state=%s", state)
	}
	o2, _, _ := s.CreateOrder(context.Background(), "acct2", 3, "RUB", "card", "app", "idem-r", "")
	checked, changed := s.ReconcileOnce(context.Background()) // T05
	if checked == 0 || changed == 0 {
		t.Fatalf("T05 reconcile checked=%d changed=%d", checked, changed)
	}
	s.mu.Lock()
	state := s.state.Orders[o2.ID].State
	s.mu.Unlock()
	if state != bpPaidElig {
		t.Fatalf("T05 reconciled state=%s", state)
	}
	// T13 late payment
	o3, _, _ := s.CreateOrder(context.Background(), "acct3", 1, "RUB", "card", "app", "idem-l", "")
	s.mu.Lock()
	s.state.Orders[o3.ID].ExpiresAt = time.Now().Add(-time.Hour)
	s.mu.Unlock()
	s.ExpireSweep()
	ev = bpEvent{EventID: "e-l", OrderID: o3.ID, Status: "paid", AmountMinor: 14999, Currency: "RUB"}
	if state := s.ApplyEvent("lava_top", ev); state != bpNeedsReview {
		t.Fatalf("T13 late state=%s", state)
	}
}

func TestBlueprintLinkBotAndCryptoBotSig(t *testing.T) {
	s, _ := bpTestService(t)
	code, err := s.LinkCode("acct9")
	if err != nil || len(code) != 8 {
		t.Fatalf("link code %q %v", code, err)
	}
	acct, err := s.LinkRedeem(code, 42)
	if err != nil || acct != "acct9" {
		t.Fatalf("link redeem %q %v", acct, err)
	}
	if _, err := s.LinkRedeem(code, 42); err == nil {
		t.Fatal("link code must be single-use")
	}
	reply := s.BotCallback(context.Background(), "acct9", "pay:plan:3")
	if len(reply.Buttons) == 0 {
		t.Fatal("bot plan reply has no currency buttons")
	}
	reply = s.BotCallback(context.Background(), "acct9", "pay:method:sbp:RUB:3")
	if !strings.Contains(reply.Text, "359.99") {
		t.Fatalf("bot method reply: %s", reply.Text)
	}
	// CryptoBot signature scheme
	token := "test-token"
	key := sha256.Sum256([]byte(token))
	raw := []byte(`{"event_id":"cb1","status":"paid","amount":"4.99","currency":"USDT"}`)
	mac := hmac.New(sha256.New, key[:])
	mac.Write(raw)
	p := &bpHTTPProvider{id: "cryptobot", webhookKey: token}
	hdr := http.Header{"Crypto-Pay-Api-Signature": {hex.EncodeToString(mac.Sum(nil))}}
	ev, err := p.VerifyWebhook(hdr, raw)
	if err != nil || ev.Status != "paid" || ev.AmountMinor != 4990000 {
		t.Fatalf("cryptobot verify: %+v %v", ev, err)
	}
	// Bot service signature window
	now := time.Now()
	ts := fmt.Sprint(now.Unix())
	mac = hmac.New(sha256.New, []byte("svc"))
	mac.Write([]byte(ts + ".{}"))
	if !bpVerifyBotSig("svc", ts, hex.EncodeToString(mac.Sum(nil)), []byte("{}"), now) {
		t.Fatal("bot sig rejected")
	}
	if bpVerifyBotSig("svc", ts, hex.EncodeToString(mac.Sum(nil)), []byte("{}"), now.Add(10*time.Minute)) {
		t.Fatal("stale bot sig accepted")
	}
}

func TestBlueprintMasterFlagOff(t *testing.T) {
	os.Unsetenv("PAYMENTS_V2_ENABLED")
	s, err := newBPService(filepath.Join(t.TempDir(), "bp.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, st, _ := s.CreateOrder(context.Background(), "a", 1, "RUB", "card", "app", "i", ""); st != 503 { // T16
		t.Fatalf("T16 flag off status=%d", st)
	}
	if got := bpRemindersDue(time.Now().AddDate(0, 0, 3), time.Now()); len(got) != 1 || got[0] != "3d" {
		t.Fatalf("reminders %v", got)
	}
}
