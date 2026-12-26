package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func newFulfilmentTestEnv(t *testing.T) (*Server, string, *Account) {
	t.Helper()
	t.Setenv("PAYMENTS_V2_ENABLED", "true")
	t.Setenv("LAVA_ENABLED", "true")
	t.Setenv("BYBIT_ENABLED", "true")
	t.Setenv("ADMIN_SECRET", "test-admin-secret")

	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")
	store, err := NewStore(statePath)
	if err != nil {
		t.Fatal(err)
	}
	acc := store.RegisterAccount("dev-fulfil-1", "Phone", "android")
	srv := NewServer(store)
	srv.bp()

	// Fake HTTP provider so CreateOrder succeeds offline.
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/invoices") {
			_ = json.NewEncoder(w).Encode(map[string]any{"url": "https://pay.example/i/1", "id": "inv-1"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "paid", "amount": "359.99", "currency": "RUB"})
	}))
	t.Cleanup(fake.Close)
	srv.bpSvc.providers["lava_top"] = &bpHTTPProvider{
		id: "lava_top", baseURL: fake.URL, apiKey: "k", webhookKey: "s", client: fake.Client(),
	}
	return srv, dir, acc
}

func createEligibleOrder(t *testing.T, srv *Server, acctKey string, devices int, idemKey string) *bpOrder {
	t.Helper()
	o, st, err := srv.bp().CreateOrder(context.Background(), acctKey, devices, "RUB", "sbp", "app", idemKey, "")
	if err != nil || st != http.StatusCreated {
		t.Fatalf("CreateOrder: st=%d err=%v", st, err)
	}
	ev := bpEvent{EventID: "ev-" + idemKey, OrderID: o.ID, Status: "paid", AmountMinor: o.AmountMinor, Currency: "RUB"}
	if state := srv.bp().ApplyEvent("lava_top", ev); state != bpPaidElig {
		t.Fatalf("ApplyEvent state=%s, want %s", state, bpPaidElig)
	}
	return o
}

func countSaleLedgerRows(pay *PayService, orderID string) int {
	pay.mu.Lock()
	defer pay.mu.Unlock()
	n := 0
	for _, row := range pay.st.Ledger {
		if row.OrderID == orderID && row.Kind == "sale" {
			n++
		}
	}
	return n
}

func TestFulfilmentFirstGrantAndReceipt(t *testing.T) {
	srv, _, acc := newFulfilmentTestEnv(t)
	o := createEligibleOrder(t, srv, acc.Key, 3, "idem-first")

	done, err := srv.bp().AdminAccept(o.ID, "owner", "verified")
	if err != nil {
		t.Fatalf("AdminAccept: %v", err)
	}
	if done.State != bpFulfilled || done.Grant == nil {
		t.Fatalf("unexpected order result: %+v", done)
	}
	rec, ok := srv.store.GetGrantReceipt(o.ID)
	if !ok {
		t.Fatal("durable GrantReceipt missing in Store")
	}
	if rec.OrderID != o.ID || rec.AccountKey != acc.Key || rec.PlanCode != "PLUS" || rec.DeviceLimit != 3 {
		t.Fatalf("unexpected receipt: %+v", rec)
	}
	if !rec.ExpiresAt.Equal(done.Grant.ExpiresAt) || !rec.GrantedAt.Equal(done.Grant.GrantedAt) {
		t.Fatalf("bp grant differs from store receipt: bp=%+v store=%+v", done.Grant, rec)
	}
	if got := countSaleLedgerRows(srv.paySvc, o.ID); got != 1 {
		t.Fatalf("sale ledger rows=%d, want 1", got)
	}
}

func TestFulfilmentRepeatedApprovalIdempotent(t *testing.T) {
	srv, _, acc := newFulfilmentTestEnv(t)
	o := createEligibleOrder(t, srv, acc.Key, 3, "idem-repeat")

	done1, err := srv.bp().AdminAccept(o.ID, "owner", "first")
	if err != nil {
		t.Fatal(err)
	}
	updated1, _ := srv.store.GetAccount(acc.Key, "", "", "")

	done2, err := srv.bp().AdminAccept(o.ID, "owner-tg", "retry")
	if err != nil {
		t.Fatal(err)
	}
	updated2, _ := srv.store.GetAccount(acc.Key, "", "", "")

	if !updated1.ExpiresAt.Equal(updated2.ExpiresAt) {
		t.Fatalf("expiry changed on repeat approval: %v -> %v", updated1.ExpiresAt, updated2.ExpiresAt)
	}
	if !done1.Grant.ExpiresAt.Equal(done2.Grant.ExpiresAt) || !done1.Grant.GrantedAt.Equal(done2.Grant.GrantedAt) {
		t.Fatalf("grant receipt changed on repeat approval: %+v vs %+v", done1.Grant, done2.Grant)
	}
	if got := countSaleLedgerRows(srv.paySvc, o.ID); got != 1 {
		t.Fatalf("sale ledger rows=%d, want 1", got)
	}
}

func TestFulfilmentConcurrentApprovalsSingleGrant(t *testing.T) {
	srv, _, acc := newFulfilmentTestEnv(t)
	o := createEligibleOrder(t, srv, acc.Key, 3, "idem-concurrent")

	bot := newSafeTelegramBot("tok", "9999", "")
	bot.bp = srv.bp()
	bot.apiBase = "http://127.0.0.1:1" // sendMessage fails cleanly; we only verify approval path

	var wg sync.WaitGroup
	var errHTTP error
	var doneHTTP *bpOrder
	var botKind string

	wg.Add(2)
	go func() {
		defer wg.Done()
		doneHTTP, errHTTP = srv.bp().AdminAccept(o.ID, "owner", "http-approve")
	}()
	go func() {
		defer wg.Done()
		msg := &safeTGUpdate{UpdateID: 1}
		msg.Message = &struct {
			From *struct {
				ID int64 `json:"id"`
			} `json:"from"`
			Chat struct {
				ID   int64  `json:"id"`
				Type string `json:"type"`
			} `json:"chat"`
			Text              string `json:"text"`
			SuccessfulPayment *struct {
				InvoicePayload          string `json:"invoice_payload"`
				TelegramPaymentChargeID string `json:"telegram_payment_charge_id"`
			} `json:"successful_payment"`
		}{}
		msg.Message.From = &struct {
			ID int64 `json:"id"`
		}{ID: 9999}
		msg.Message.Chat.ID = 9999
		msg.Message.Chat.Type = "private"
		msg.Message.Text = "/done " + o.Code + " concurrent-tg"
		botKind = bot.handleUpdate(*msg)
	}()
	wg.Wait()

	if errHTTP != nil || doneHTTP == nil || doneHTTP.State != bpFulfilled {
		t.Fatalf("HTTP AdminAccept failed: done=%+v err=%v", doneHTTP, errHTTP)
	}
	if botKind != "bp_done_ok" {
		t.Fatalf("Telegram /done kind=%s, want bp_done_ok", botKind)
	}
	if got := countSaleLedgerRows(srv.paySvc, o.ID); got != 1 {
		t.Fatalf("concurrent approval produced %d sale ledger rows, want 1", got)
	}
	// Verify Store receipt matches and expiry is only extended once (approx 33d, not 63d).
	rec, ok := srv.store.GetGrantReceipt(o.ID)
	if !ok {
		t.Fatal("missing GrantReceipt")
	}
	diffDays := rec.ExpiresAt.Sub(rec.GrantedAt).Hours() / 24.0
	if diffDays > 35 {
		t.Fatalf("expiry extended more than once: diffDays=%.2f", diffDays)
	}
}

func TestFulfilmentCrashAfterStoreGrantRecoversWithoutDoubleGrant(t *testing.T) {
	srv, dir, acc := newFulfilmentTestEnv(t)
	o := createEligibleOrder(t, srv, acc.Key, 3, "idem-crash")

	// Simulate crash right after durable Store grant (before PayService or bp.json updates).
	firstRec, reused, err := srv.store.ApplyPlanGrantForOrder(o.ID, acc.Key, 3, "PLUS", time.Now().UTC())
	if err != nil || reused {
		t.Fatalf("ApplyPlanGrantForOrder: reused=%v err=%v", reused, err)
	}

	// Simulate restart: reload Store, PayService, and bpService from disk.
	store2, err := NewStore(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	srv2 := NewServer(store2)
	srv2.bp()

	done, err := srv2.bp().AdminAccept(o.ID, "owner", "recover-after-crash")
	if err != nil {
		t.Fatalf("AdminAccept after crash: %v", err)
	}
	if done.State != bpFulfilled || done.Grant == nil {
		t.Fatalf("unexpected order after recovery: %+v", done)
	}
	if !done.Grant.ExpiresAt.Equal(firstRec.ExpiresAt) || !done.Grant.GrantedAt.Equal(firstRec.GrantedAt) {
		t.Fatalf("recovery changed grant: got=%+v want=%+v", done.Grant, firstRec)
	}
	if got := countSaleLedgerRows(srv2.paySvc, o.ID); got != 1 {
		t.Fatalf("sale ledger rows after recovery=%d, want 1", got)
	}
}

func TestFulfilmentPaymentMirrorSaveFailureRollbackAndRecovery(t *testing.T) {
	srv, dir, acc := newFulfilmentTestEnv(t)
	o := createEligibleOrder(t, srv, acc.Key, 5, "idem-payfail")

	// Force PayService.save() to fail by pointing paySvc.path at an existing directory.
	origPath := srv.paySvc.path
	blockDir := filepath.Join(dir, "block-pay-dir")
	if err := os.MkdirAll(blockDir, 0o755); err != nil {
		t.Fatal(err)
	}
	srv.paySvc.path = blockDir

	if _, err := srv.bp().AdminAccept(o.ID, "owner", "should-fail-mirror"); err == nil {
		t.Fatal("expected AdminAccept to fail when PayService.save fails")
	}

	// Verify in-memory rollback: no active order or sale row left behind in memory.
	if got := countSaleLedgerRows(srv.paySvc, o.ID); got != 0 {
		t.Fatalf("expected 0 sale rows after failed save rollback, got %d", got)
	}
	srv.paySvc.mu.Lock()
	_, inMem := srv.paySvc.st.Orders[o.ID]
	srv.paySvc.mu.Unlock()
	if inMem {
		t.Fatal("expected PayOrder rolled back from memory on save failure")
	}
	// Blueprint order must NOT be FULFILLED yet.
	if cur := srv.bp().state.Orders[o.ID].State; cur == bpFulfilled {
		t.Fatalf("blueprint order marked FULFILLED despite mirror save failure")
	}
	// Store receipt IS durably saved.
	firstRec, ok := srv.store.GetGrantReceipt(o.ID)
	if !ok {
		t.Fatal("expected durable Store receipt")
	}

	// Restore valid path and retry: must complete mirror and bp.json without re-extending.
	srv.paySvc.path = origPath
	done, err := srv.bp().AdminAccept(o.ID, "owner", "retry-mirror-ok")
	if err != nil {
		t.Fatalf("retry AdminAccept failed: %v", err)
	}
	if done.State != bpFulfilled || !done.Grant.ExpiresAt.Equal(firstRec.ExpiresAt) {
		t.Fatalf("retry mismatch: done=%+v firstRec=%+v", done, firstRec)
	}
	if got := countSaleLedgerRows(srv.paySvc, o.ID); got != 1 {
		t.Fatalf("expected 1 sale row after recovery, got %d", got)
	}
}

func TestFulfilmentRestartThenRetryRecoversExactReceipt(t *testing.T) {
	srv, dir, acc := newFulfilmentTestEnv(t)
	o := createEligibleOrder(t, srv, acc.Key, 3, "idem-restart-retry")

	done1, err := srv.bp().AdminAccept(o.ID, "owner", "first")
	if err != nil {
		t.Fatal(err)
	}

	// Restart from disk.
	store2, err := NewStore(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	srv2 := NewServer(store2)
	srv2.bp()

	done2, err := srv2.bp().AdminAccept(o.ID, "owner", "post-restart")
	if err != nil {
		t.Fatal(err)
	}
	if !done1.Grant.ExpiresAt.Equal(done2.Grant.ExpiresAt) || !done1.Grant.PreviousExpiry.Equal(done2.Grant.PreviousExpiry) {
		t.Fatalf("post-restart receipt mismatch: %+v vs %+v", done1.Grant, done2.Grant)
	}
	if got := countSaleLedgerRows(srv2.paySvc, o.ID); got != 1 {
		t.Fatalf("sale rows after restart retry=%d, want 1", got)
	}
}

func TestFulfilmentBlueprintSaveFailureFailsClosedAndRecovers(t *testing.T) {
	srv, dir, acc := newFulfilmentTestEnv(t)
	o := createEligibleOrder(t, srv, acc.Key, 3, "idem-bpfail")

	origBPPath := srv.bp().path
	blockDir := filepath.Join(dir, "block-bp-dir")
	if err := os.MkdirAll(blockDir, 0o755); err != nil {
		t.Fatal(err)
	}
	srv.bp().path = blockDir

	if _, err := srv.bp().AdminAccept(o.ID, "owner", "bp-save-fail"); err == nil {
		t.Fatal("expected AdminAccept to fail when bp.json save fails")
	}
	// Must have rolled back in-memory FULFILLED state.
	if st := srv.bp().state.Orders[o.ID].State; st == bpFulfilled {
		t.Fatal("bpOrder remained FULFILLED in memory after saveLocked failure")
	}

	// Restore path and retry -> succeeds with 1 grant and 1 sale row.
	srv.bp().path = origBPPath
	done, err := srv.bp().AdminAccept(o.ID, "owner", "bp-save-retry")
	if err != nil {
		t.Fatalf("retry AdminAccept after bp save restore: %v", err)
	}
	if done.State != bpFulfilled {
		t.Fatalf("state=%s, want FULFILLED", done.State)
	}
	if got := countSaleLedgerRows(srv.paySvc, o.ID); got != 1 {
		t.Fatalf("sale rows=%d, want 1", got)
	}
}

func makeTestReceipt(o *bpOrder, end, granted time.Time) GrantReceipt {
	return GrantReceipt{
		OrderID:        o.ID,
		AccountKey:     o.AccountRef,
		PlanCode:       bpPlanCodeForDevices(o.Devices),
		DeviceLimit:    o.Devices,
		PreviousExpiry: granted,
		ExpiresAt:      end,
		GrantedAt:      granted,
	}
}

func TestFulfilmentDuplicateLedgerPrevention(t *testing.T) {
	srv, _, acc := newFulfilmentTestEnv(t)
	o := createEligibleOrder(t, srv, acc.Key, 3, "idem-ledger")
	now := time.Now().UTC()
	end := now.Add(30 * 24 * time.Hour)
	rec := makeTestReceipt(o, end, now)

	if err := srv.paySvc.RecordBlueprintSale(o, rec, "owner"); err != nil {
		t.Fatal(err)
	}
	// Case A: active PayOrder + 1 matching sale row -> idempotent nil.
	if err := srv.paySvc.RecordBlueprintSale(o, rec, "owner"); err != nil {
		t.Fatal(err)
	}
	// Case E: missing PayOrder + 1 matching sale row -> safely reconstructs order.
	srv.paySvc.mu.Lock()
	delete(srv.paySvc.st.Orders, o.ID)
	srv.paySvc.mu.Unlock()
	if err := srv.paySvc.RecordBlueprintSale(o, rec, "owner"); err != nil {
		t.Fatal(err)
	}
	if got := countSaleLedgerRows(srv.paySvc, o.ID); got != 1 {
		t.Fatalf("expected exactly 1 sale ledger row, got %d", got)
	}
}

func TestFulfilmentConflictingOrderIDReuseRejected(t *testing.T) {
	srv, _, acc1 := newFulfilmentTestEnv(t)
	acc2 := srv.store.RegisterAccount("dev-fulfil-2", "Tablet", "android")
	now := time.Now().UTC()

	if _, _, err := srv.store.ApplyPlanGrantForOrder("ord_shared", acc1.Key, 3, "PLUS", now); err != nil {
		t.Fatal(err)
	}
	// Conflicting account.
	if _, _, err := srv.store.ApplyPlanGrantForOrder("ord_shared", acc2.Key, 3, "PLUS", now); !errors.Is(err, ErrGrantConflict) {
		t.Fatalf("expected ErrGrantConflict for conflicting account, got %v", err)
	}
	// Conflicting plan/device limit.
	if _, _, err := srv.store.ApplyPlanGrantForOrder("ord_shared", acc1.Key, 5, "FAMILY", now); !errors.Is(err, ErrGrantConflict) {
		t.Fatalf("expected ErrGrantConflict for conflicting plan, got %v", err)
	}
	// Matching call returns reused=true.
	if _, reused, err := srv.store.ApplyPlanGrantForOrder("ord_shared", acc1.Key, 3, "PLUS", now); err != nil || !reused {
		t.Fatalf("expected reused=true nil err, got reused=%v err=%v", reused, err)
	}
}

func TestFulfilmentRecoversPlanLimitExpiryAndGrandfathering(t *testing.T) {
	srv, dir, acc := newFulfilmentTestEnv(t)

	// First grant MAX (10 devices).
	oMax := createEligibleOrder(t, srv, acc.Key, 10, "idem-max")
	maxDone, err := srv.bp().AdminAccept(oMax.ID, "owner", "max-grant")
	if err != nil {
		t.Fatal(err)
	}

	// Downgrade to PLUS (3 devices) -> grandfathering must be recorded in receipt.
	oPlus := createEligibleOrder(t, srv, acc.Key, 3, "idem-plus")
	plusRec, reused, err := srv.store.ApplyPlanGrantForOrder(oPlus.ID, acc.Key, 3, "PLUS", time.Now().UTC())
	if err != nil || reused {
		t.Fatalf("downgrade grant: reused=%v err=%v", reused, err)
	}
	if plusRec.GrandfatherUntil.IsZero() || plusRec.GrandfatherLimit != 10 {
		t.Fatalf("expected grandfathering for downgrade 10->3, got %+v", plusRec)
	}
	if !plusRec.PreviousExpiry.Equal(maxDone.Grant.ExpiresAt) {
		t.Fatalf("previous expiry mismatch: got %v want %v", plusRec.PreviousExpiry, maxDone.Grant.ExpiresAt)
	}

	// Restart and recover blueprint fulfilment from receipt.
	store2, err := NewStore(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	srv2 := NewServer(store2)
	srv2.bp()

	plusDone, err := srv2.bp().AdminAccept(oPlus.ID, "owner", "recover-downgrade")
	if err != nil {
		t.Fatal(err)
	}
	if plusDone.Grant == nil || plusDone.Grant.PlanCode != "PLUS" || plusDone.Grant.DeviceLimit != 3 {
		t.Fatalf("wrong recovered grant: %+v", plusDone.Grant)
	}
	if plusDone.Grant.GrandfatherUntil == nil || !plusDone.Grant.GrandfatherUntil.Equal(plusRec.GrandfatherUntil) {
		t.Fatalf("grandfatherUntil not recovered: got=%v want=%v", plusDone.Grant.GrandfatherUntil, plusRec.GrandfatherUntil)
	}
	if !plusDone.Grant.ExpiresAt.Equal(plusRec.ExpiresAt) {
		t.Fatalf("expiresAt not recovered: got=%v want=%v", plusDone.Grant.ExpiresAt, plusRec.ExpiresAt)
	}
}

func TestFulfilmentMirrorConflictDetection(t *testing.T) {
	srv, _, acc := newFulfilmentTestEnv(t)
	o := createEligibleOrder(t, srv, acc.Key, 3, "idem-mirror-conflict")
	o.TxID = "tx-orig-1"
	now := time.Now().UTC()
	end := now.Add(30 * 24 * time.Hour)
	rec := makeTestReceipt(o, end, now)

	if err := srv.paySvc.RecordBlueprintSale(o, rec, "owner"); err != nil {
		t.Fatal(err)
	}

	// Conflicting account reference.
	badAcct := *o
	badAcct.AccountRef = "ND-OTHER-ACCT"
	badAcctRec := makeTestReceipt(&badAcct, end, now)
	if err := srv.paySvc.RecordBlueprintSale(&badAcct, badAcctRec, "owner"); !errors.Is(err, ErrPayMirrorConflict) {
		t.Fatalf("expected ErrPayMirrorConflict for account mismatch, got %v", err)
	}

	// Conflicting plan/device count.
	badPlan := *o
	badPlan.Devices = 5
	badPlanRec := makeTestReceipt(&badPlan, end, now)
	if err := srv.paySvc.RecordBlueprintSale(&badPlan, badPlanRec, "owner"); !errors.Is(err, ErrPayMirrorConflict) {
		t.Fatalf("expected ErrPayMirrorConflict for plan mismatch, got %v", err)
	}

	// Conflicting transaction reference.
	badTx := *o
	badTx.TxID = "tx-other-2"
	badTxRec := makeTestReceipt(&badTx, end, now)
	if err := srv.paySvc.RecordBlueprintSale(&badTx, badTxRec, "owner"); !errors.Is(err, ErrPayMirrorConflict) {
		t.Fatalf("expected ErrPayMirrorConflict for tx mismatch, got %v", err)
	}

	// Conflicting resulting expiry in receipt.
	badExpRec := rec
	badExpRec.ExpiresAt = end.Add(24 * time.Hour)
	if err := srv.paySvc.RecordBlueprintSale(o, badExpRec, "owner"); !errors.Is(err, ErrPayMirrorConflict) {
		t.Fatalf("expected ErrPayMirrorConflict for expiry mismatch, got %v", err)
	}

	// Conflicting order vs receipt fields.
	badOrderRec := rec
	badOrderRec.DeviceLimit = 10
	if err := srv.paySvc.RecordBlueprintSale(o, badOrderRec, "owner"); !errors.Is(err, ErrPayMirrorConflict) {
		t.Fatalf("expected ErrPayMirrorConflict for order/receipt mismatch, got %v", err)
	}

	// Case A: matching retry stays idempotent.
	if err := srv.paySvc.RecordBlueprintSale(o, rec, "owner"); err != nil {
		t.Fatalf("matching retry failed: %v", err)
	}

	// Case F: duplicate sale ledger rows must fail closed.
	srv.paySvc.mu.Lock()
	srv.paySvc.st.Ledger = append(srv.paySvc.st.Ledger, PayLedgerRow{
		ID: "lg_dup", OrderID: o.ID, Code: o.Code, Kind: "sale", Way: "sbp", Currency: o.Currency,
		ReceivedMinor: o.AmountMinor, AccountLast4: payLast4(acc.Key), Reference: o.TxID, CreatedAt: now,
	})
	srv.paySvc.mu.Unlock()
	if err := srv.paySvc.RecordBlueprintSale(o, rec, "owner"); !errors.Is(err, ErrPayMirrorConflict) {
		t.Fatalf("expected ErrPayMirrorConflict for duplicate sale rows, got %v", err)
	}
}

func TestFulfilmentMirrorMatrixCases(t *testing.T) {
	now := time.Now().UTC()
	end := now.Add(30 * 24 * time.Hour)

	t.Run("CaseB_ActiveOrderContradictorySaleRow", func(t *testing.T) {
		srv, _, acc := newFulfilmentTestEnv(t)
		o := createEligibleOrder(t, srv, acc.Key, 3, "idem-case-b")
		rec := makeTestReceipt(o, end, now)
		if err := srv.paySvc.RecordBlueprintSale(o, rec, "owner"); err != nil {
			t.Fatal(err)
		}
		srv.paySvc.mu.Lock()
		srv.paySvc.st.Ledger[0].ReceivedMinor = o.AmountMinor + 100
		srv.paySvc.mu.Unlock()
		if err := srv.paySvc.RecordBlueprintSale(o, rec, "owner"); !errors.Is(err, ErrPayMirrorConflict) {
			t.Fatalf("expected ErrPayMirrorConflict for contradictory sale row, got %v", err)
		}
	})

	t.Run("CaseC_ActiveOrderMissingSaleRowRecovers", func(t *testing.T) {
		srv, _, acc := newFulfilmentTestEnv(t)
		o := createEligibleOrder(t, srv, acc.Key, 3, "idem-case-c")
		rec := makeTestReceipt(o, end, now)
		if err := srv.paySvc.RecordBlueprintSale(o, rec, "owner"); err != nil {
			t.Fatal(err)
		}
		srv.paySvc.mu.Lock()
		srv.paySvc.st.Ledger = nil
		srv.paySvc.mu.Unlock()
		if err := srv.paySvc.RecordBlueprintSale(o, rec, "owner"); err != nil {
			t.Fatalf("expected safe recovery for missing sale row, got %v", err)
		}
		if got := countSaleLedgerRows(srv.paySvc, o.ID); got != 1 {
			t.Fatalf("sale rows=%d, want 1", got)
		}
	})

	t.Run("CaseD_NonActiveOrderWithSaleRowFailsClosed", func(t *testing.T) {
		srv, _, acc := newFulfilmentTestEnv(t)
		o := createEligibleOrder(t, srv, acc.Key, 3, "idem-case-d")
		rec := makeTestReceipt(o, end, now)
		if err := srv.paySvc.RecordBlueprintSale(o, rec, "owner"); err != nil {
			t.Fatal(err)
		}
		srv.paySvc.mu.Lock()
		srv.paySvc.st.Orders[o.ID].Status = PayVoid
		srv.paySvc.mu.Unlock()
		if err := srv.paySvc.RecordBlueprintSale(o, rec, "owner"); !errors.Is(err, ErrPayMirrorConflict) {
			t.Fatalf("expected ErrPayMirrorConflict for non-active order + sale row, got %v", err)
		}
	})

	t.Run("CaseE_NoOrderContradictorySaleRowFailsClosed", func(t *testing.T) {
		srv, _, acc := newFulfilmentTestEnv(t)
		o := createEligibleOrder(t, srv, acc.Key, 3, "idem-case-e")
		rec := makeTestReceipt(o, end, now)
		if err := srv.paySvc.RecordBlueprintSale(o, rec, "owner"); err != nil {
			t.Fatal(err)
		}
		srv.paySvc.mu.Lock()
		delete(srv.paySvc.st.Orders, o.ID)
		srv.paySvc.st.Ledger[0].AccountLast4 = "XXXX"
		srv.paySvc.mu.Unlock()
		if err := srv.paySvc.RecordBlueprintSale(o, rec, "owner"); !errors.Is(err, ErrPayMirrorConflict) {
			t.Fatalf("expected ErrPayMirrorConflict for contradictory orphan sale row, got %v", err)
		}
	})
}

func TestFulfilmentOrderLockCleanupUnderConcurrency(t *testing.T) {
	srv, _, acc1 := newFulfilmentTestEnv(t)
	acc2 := srv.store.RegisterAccount("dev-lock-2", "Tablet", "android")
	o1 := createEligibleOrder(t, srv, acc1.Key, 3, "idem-lock-1")
	o2 := createEligibleOrder(t, srv, acc2.Key, 5, "idem-lock-2")

	const workers = 20
	var wg sync.WaitGroup
	errs := make(chan error, workers*2)
	for i := 0; i < workers; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := srv.bp().AdminAccept(o1.ID, "owner", "race-1"); err != nil {
				errs <- err
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := srv.bp().AdminAccept(o2.ID, "owner-tg", "race-2"); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent AdminAccept failed: %v", err)
	}
	if got := countSaleLedgerRows(srv.paySvc, o1.ID); got != 1 {
		t.Fatalf("o1 sale rows=%d, want 1", got)
	}
	if got := countSaleLedgerRows(srv.paySvc, o2.ID); got != 1 {
		t.Fatalf("o2 sale rows=%d, want 1", got)
	}
	srv.bp().mu.Lock()
	remaining := len(srv.bp().orderLocks)
	srv.bp().mu.Unlock()
	if remaining != 0 {
		t.Fatalf("orderLocks not cleaned up after concurrent approvals: len=%d", remaining)
	}
}
