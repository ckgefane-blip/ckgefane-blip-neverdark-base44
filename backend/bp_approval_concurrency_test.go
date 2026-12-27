package main

// bp_approval_concurrency_test.go — exactly-once guarantees for owner approval.
//
// The owner can approve from two browser tabs, or retry after a slow response.
// Two approvals must never grant subscription days twice and must never send
// the customer two confirmations. The activator used here is deliberately not
// idempotent, so the guarantee has to come from bpService itself and not from
// the PayService mirror underneath it.
//
// Also covers restart recovery: orders, payment claims and the fulfilled state
// are read back from the same state file a restarted process would load.

import (
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func bpConcurrencyService(t *testing.T) (*bpService, string) {
	t.Helper()
	t.Setenv("PAYMENTS_V2_ENABLED", "1")
	t.Setenv("BYBIT_ENABLED", "1")
	t.Setenv("BYBIT_RECEIVING_UID", "123456789")
	t.Setenv("PAY_PRICE_USDT_1", "3.00")
	path := filepath.Join(t.TempDir(), "pay_blueprint.json")
	bp, err := newBPService(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bp.cfg.MasterEnabled {
		t.Fatal("test needs PAYMENTS_V2_ENABLED=1")
	}
	return bp, path
}

// TestConcurrentAdminAcceptGrantsOnce fires simultaneous approvals at one
// claimed order and requires exactly one grant and one customer message.
func TestConcurrentAdminAcceptGrantsOnce(t *testing.T) {
	bp, _ := bpConcurrencyService(t)

	var grants, notices int32
	bp.ManualActivator = func(o *bpOrder, actor string) error {
		// Widen the window between the state check and the state write.
		time.Sleep(20 * time.Millisecond)
		atomic.AddInt32(&grants, 1)
		return nil
	}
	bp.NotifyCustomer = func(telegramID int64, text string) {
		atomic.AddInt32(&notices, 1)
	}

	const accountRef = "ND-CONC-0001-TEST"
	code, err := bp.LinkCode(accountRef)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bp.LinkRedeem(code, 990001); err != nil {
		t.Fatal(err)
	}
	o, _, err := bp.CreateOrder(context.Background(), accountRef, 1, "USDT", "bybit_uid", "app", "idem-conc", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bp.ClaimCrypto(o.ID, "990001", "tx-conc-0001"); err != nil {
		t.Fatal(err)
	}

	const attempts = 8
	var wg sync.WaitGroup
	var ok, inProgress, other int32
	start := make(chan struct{})
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := bp.AdminAccept(o.ID, "owner", "verified")
			switch {
			case err == nil:
				atomic.AddInt32(&ok, 1)
			case errors.Is(err, ErrBPApprovalInProgress):
				atomic.AddInt32(&inProgress, 1)
			default:
				atomic.AddInt32(&other, 1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if got := atomic.LoadInt32(&grants); got != 1 {
		t.Fatalf("granted %d times, want exactly 1", got)
	}
	if got := atomic.LoadInt32(&notices); got != 1 {
		t.Fatalf("sent %d customer confirmations, want exactly 1", got)
	}
	if atomic.LoadInt32(&ok) == 0 {
		t.Fatal("no concurrent approval succeeded")
	}
	if got := atomic.LoadInt32(&other); got != 0 {
		t.Fatalf("%d approvals failed for an unexpected reason", got)
	}
	if got := atomic.LoadInt32(&ok) + atomic.LoadInt32(&inProgress); got != attempts {
		t.Fatalf("%d of %d approvals were accounted for", got, attempts)
	}

	bp.mu.Lock()
	final := bp.state.Orders[o.ID]
	accepts := 0
	for _, a := range bp.state.Audit {
		if a.OrderID == o.ID && a.Action == "admin_accept" {
			accepts++
		}
	}
	bp.mu.Unlock()
	if final == nil || final.State != bpFulfilled {
		t.Fatalf("final state = %+v, want FULFILLED", final)
	}
	if accepts != 1 {
		t.Fatalf("audit has %d admin_accept rows, want 1", accepts)
	}

	// A later retry stays a no-op too.
	if _, err := bp.AdminAccept(o.ID, "owner", "retry"); err != nil {
		t.Fatalf("retry after fulfilment failed: %v", err)
	}
	if got := atomic.LoadInt32(&grants); got != 1 {
		t.Fatalf("retry granted again: %d grants", got)
	}
}

// TestConcurrentAcceptThroughPayServiceGrantsOnce runs the same race through the
// production wiring (bpManualActivate -> PayService.Confirm) and requires one
// entitlement extension and one ledger sale row, not just one grant call.
func TestConcurrentAcceptThroughPayServiceGrantsOnce(t *testing.T) {
	srv, store, acct := bpWiringServer(t)
	bp := srv.bp()
	o, _, err := bp.CreateOrder(context.Background(), acct.Key, 3, "RUB", "card", "app", "idem-conc-wired", "")
	if err != nil {
		t.Fatal(err)
	}
	if st := bp.ApplyEvent("lava_top", bpEvent{EventID: "e1", OrderID: o.ID, Status: "paid", AmountMinor: 35999, Currency: "RUB"}); st != bpPaidElig {
		t.Fatalf("state=%s want PAID_ELIGIBLE", st)
	}
	beforeAcc, _ := store.GetAccount(acct.Key, "", "", "")
	before := beforeAcc.ExpiresAt

	handler := srv.Handler()
	const attempts = 6
	var wg sync.WaitGroup
	var ok int32
	start := make(chan struct{})
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			req := httptest.NewRequest("POST", "/admin/orders/"+o.ID+"/accept", strings.NewReader(`{"reason":"checked"}`))
			req.Header.Set("X-Admin-Secret", "test-admin")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code == 200 {
				atomic.AddInt32(&ok, 1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if atomic.LoadInt32(&ok) == 0 {
		t.Fatal("no concurrent approval succeeded")
	}

	afterAcc, _ := store.GetAccount(acct.Key, "", "", "")
	granted := afterAcc.ExpiresAt.Sub(before)
	if granted != 30*24*time.Hour {
		t.Fatalf("account extended by %v, want exactly 30 days", granted)
	}
	sales := 0
	for _, row := range srv.paySvc.LedgerRows() {
		if row.OrderID == o.ID && row.Kind == "sale" {
			sales++
		}
	}
	if sales != 1 {
		t.Fatalf("ledger sale rows=%d, want exactly 1", sales)
	}
	if po, err := srv.paySvc.GetAdmin(o.ID); err != nil || po.Status != PayActive {
		t.Fatalf("mirror PayOrder: %+v err=%v", po, err)
	}
}

// TestBlueprintOrderSurvivesRestart reloads the state file the way a restarted
// process does and requires the order, its claim and the fulfilled state to
// still be there, with the tx ID still owned by that order.
func TestBlueprintOrderSurvivesRestart(t *testing.T) {
	bp, path := bpConcurrencyService(t)
	bp.ManualActivator = func(o *bpOrder, actor string) error { return nil }

	const accountRef = "ND-RESTART-0001-TEST"
	code, err := bp.LinkCode(accountRef)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bp.LinkRedeem(code, 990002); err != nil {
		t.Fatal(err)
	}
	o, _, err := bp.CreateOrder(context.Background(), accountRef, 1, "USDT", "bybit_uid", "app", "idem-restart", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bp.ClaimCrypto(o.ID, "990002", "tx-restart-0001"); err != nil {
		t.Fatal(err)
	}
	if _, err := bp.AdminAccept(o.ID, "owner", "verified"); err != nil {
		t.Fatal(err)
	}

	reopened, err := newBPService(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened.ManualActivator = bp.ManualActivator
	reopened.NotifyCustomer = bp.NotifyCustomer

	got := reopened.state.Orders[o.ID]
	if got == nil {
		t.Fatal("order lost across restart")
	}
	if got.State != bpFulfilled {
		t.Fatalf("state after restart = %s, want FULFILLED", got.State)
	}
	if got.TxID != "tx-restart-0001" {
		t.Fatalf("payment claim lost across restart: tx=%q", got.TxID)
	}
	if owner := reopened.state.TxOwner["tx-restart-0001"]; owner != o.ID {
		t.Fatalf("tx dedupe lost across restart: owner=%q want %q", owner, o.ID)
	}
	if _, linked := reopened.AccountForTelegram(990002); !linked {
		t.Fatal("telegram link lost across restart")
	}
	// The restored order must not grant a second time after a restart either.
	var grants int
	reopened.ManualActivator = func(o *bpOrder, actor string) error { grants++; return nil }
	if _, err := reopened.AdminAccept(o.ID, "owner", "after restart"); err != nil {
		t.Fatalf("retry after restart failed: %v", err)
	}
	if grants != 0 {
		t.Fatalf("restart retry granted again: %d grants", grants)
	}
}
