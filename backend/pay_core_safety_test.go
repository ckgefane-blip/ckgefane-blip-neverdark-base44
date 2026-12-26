package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newCoreSafetyEnv(t *testing.T) (*Store, *PayService, *Account, time.Time) {
	t.Helper()
	dir := t.TempDir()
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

	st, err := NewStore(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	acc := st.RegisterAccount("dev-safety-1", "TestPhone", "android")
	ps, err := NewPayService(filepath.Join(dir, "payments.json"), st)
	if err != nil {
		t.Fatal(err)
	}
	ps.now = func() time.Time { return now }
	if err := ps.UpdateSettings("test", func(p *PaySettings) {
		p.Prices["1m"]["usdt"] = 3000000
		p.Prices["3m"]["usdt"] = 8000000
		p.Prices["12m"]["usdt"] = 24000000
		p.WaysOn["usdt"] = true
		p.Details["usdt"] = map[string]string{"bybit_uid": "123456"}
	}); err != nil {
		t.Fatal(err)
	}
	return st, ps, acc, now
}

func countLedgerKind(ps *PayService, orderID, kind string) int {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	n := 0
	for _, r := range ps.st.Ledger {
		if r.OrderID == orderID && r.Kind == kind {
			n++
		}
	}
	return n
}

func TestCoreSafetyDayGrantIdempotencyAndConflict(t *testing.T) {
	st, _, acc, now := newCoreSafetyEnv(t)

	// 1. Successful day-based grant.
	rec1, reused1, err := st.ApplyDayGrantForOrder("po_1", acc.Key, 30, now)
	if err != nil || reused1 {
		t.Fatalf("expected fresh grant, got reused=%v err=%v", reused1, err)
	}
	if rec1.Kind != "days" || rec1.Days != 30 {
		t.Fatalf("unexpected receipt: %+v", rec1)
	}
	expAfter1 := st.state.Accounts[acc.Key].ExpiresAt

	// 2. Duplicate grant returns existing receipt without extending again.
	rec2, reused2, err := st.ApplyDayGrantForOrder("po_1", acc.Key, 30, now.Add(time.Hour))
	if err != nil || !reused2 {
		t.Fatalf("expected reused=true, got reused=%v err=%v", reused2, err)
	}
	if !rec2.ExpiresAt.Equal(rec1.ExpiresAt) || !st.state.Accounts[acc.Key].ExpiresAt.Equal(expAfter1) {
		t.Fatalf("duplicate grant changed expiry: got %v want %v", st.state.Accounts[acc.Key].ExpiresAt, expAfter1)
	}

	// 3. Conflicting grant receipt fails closed.
	if _, _, err := st.ApplyDayGrantForOrder("po_1", acc.Key, 90, now); !errors.Is(err, ErrGrantConflict) {
		t.Fatalf("expected ErrGrantConflict on mismatched days, got %v", err)
	}
	if _, _, err := st.ApplyDayGrantForOrder("po_1", "other-account", 30, now); !errors.Is(err, ErrGrantConflict) {
		t.Fatalf("expected ErrGrantConflict on mismatched account, got %v", err)
	}
}

func TestCoreSafetyFailedStateWriteRollsBack(t *testing.T) {
	st, _, acc, now := newCoreSafetyEnv(t)
	origExp := st.state.Accounts[acc.Key].ExpiresAt

	// Force persistStateLocked to fail by pointing filePath at a non-existent directory.
	origPath := st.filePath
	st.filePath = filepath.Join(t.TempDir(), "missing-dir", "sub", "state.json")
	if _, _, err := st.ApplyDayGrantForOrder("po_fail", acc.Key, 30, now); err == nil {
		t.Fatal("expected error when state.json write fails")
	}
	st.filePath = origPath

	if !st.state.Accounts[acc.Key].ExpiresAt.Equal(origExp) {
		t.Fatal("expected in-memory expiry rolled back after write failure")
	}
	if _, ok := st.GetGrantReceipt("po_fail"); ok {
		t.Fatal("expected no receipt retained after failed write")
	}
}

func TestCoreSafetyGrantCrashRecoveryAndDuplicateConfirm(t *testing.T) {
	st, ps, acc, now := newCoreSafetyEnv(t)
	ord, err := ps.CreateOrder(acc.Key, "1m", "usdt", "bybit_uid")
	if err != nil {
		t.Fatal(err)
	}

	// 5. Simulate crash AFTER state.json durable grant succeeded, BEFORE payments.json save.
	rec, _, err := st.ApplyDayGrantForOrder(ord.ID, acc.Key, ord.Days, now)
	if err != nil {
		t.Fatal(err)
	}
	expAfterGrant := rec.ExpiresAt

	// 6. Reconciliation repairs payments.json without granting again.
	repaired, err := ps.ReconcileDurableReceipts()
	if err != nil || repaired != 1 {
		t.Fatalf("expected repaired=1 err=nil, got repaired=%d err=%v", repaired, err)
	}
	got, err := ps.Get(ord.ID, acc.Key)
	if err != nil || got.Status != PayActive {
		t.Fatalf("expected PayActive after reconcile, got %+v err=%v", got, err)
	}
	if countLedgerKind(ps, ord.ID, "sale") != 1 {
		t.Fatalf("expected exactly 1 sale ledger row, got %d", countLedgerKind(ps, ord.ID, "sale"))
	}
	if !st.state.Accounts[acc.Key].ExpiresAt.Equal(expAfterGrant) {
		t.Fatal("reconcile must not extend expiry again")
	}

	// Running reconcile again is a no-op.
	repaired2, err := ps.ReconcileDurableReceipts()
	if err != nil || repaired2 != 0 {
		t.Fatalf("expected repaired=0 on second reconcile, got %d err=%v", repaired2, err)
	}

	// 7. Duplicate Confirm() is idempotent.
	conf, err := ps.Confirm(ord.ID, "owner", 0)
	if err != nil || conf.Status != PayActive {
		t.Fatalf("expected idempotent Confirm, got %+v err=%v", conf, err)
	}
	if countLedgerKind(ps, ord.ID, "sale") != 1 {
		t.Fatalf("duplicate Confirm created extra ledger row: %d", countLedgerKind(ps, ord.ID, "sale"))
	}
	if !st.state.Accounts[acc.Key].ExpiresAt.Equal(expAfterGrant) {
		t.Fatal("duplicate Confirm extended expiry again")
	}
}

func TestCoreSafetyPartialPaymentP1Semantics(t *testing.T) {
	st, ps, acc, now := newCoreSafetyEnv(t)

	// 8. P1 partial-credit closes order as PayActive.
	ord1, err := ps.CreateOrder(acc.Key, "1m", "usdt", "bybit_uid")
	if err != nil {
		t.Fatal(err)
	}
	partialRes, err := ps.ConfirmPartial(ord1.ID, "owner", ord1.TotalMinor/2, true)
	if err != nil {
		t.Fatal(err)
	}
	if partialRes.Status != PayActive || partialRes.CreditedDays != ord1.Days/2 {
		t.Fatalf("unexpected P1 partial-credit result: %+v", partialRes)
	}
	exp1 := st.state.Accounts[acc.Key].ExpiresAt
	// Attempting Confirm() on closed P1 order is a no-op.
	if _, err := ps.Confirm(ord1.ID, "owner", ord1.TotalMinor); err != nil {
		t.Fatal(err)
	}
	if !st.state.Accounts[acc.Key].ExpiresAt.Equal(exp1) {
		t.Fatal("closed P1 partial order must not grant additional days")
	}

	// 9. Non-crediting partial keeps order PayPartial with NO grant receipt until full Confirm().
	ord2, err := ps.CreateOrder(acc.Key, "1m", "usdt", "bybit_uid")
	if err != nil {
		t.Fatal(err)
	}
	np, err := ps.ConfirmPartial(ord2.ID, "owner", ord2.TotalMinor/2, false)
	if err != nil || np.Status != PayPartial {
		t.Fatalf("expected PayPartial, got %+v err=%v", np, err)
	}
	if _, ok := st.GetGrantReceipt(ord2.ID); ok {
		t.Fatal("non-crediting partial must not create a grant receipt")
	}
	ps.now = func() time.Time { return now.Add(5 * time.Minute) }
	full, err := ps.Confirm(ord2.ID, "owner", ord2.TotalMinor)
	if err != nil || full.Status != PayActive || full.CreditedDays != ord2.Days {
		t.Fatalf("expected full grant after PayPartial, got %+v err=%v", full, err)
	}
	if _, ok := st.GetGrantReceipt(ord2.ID); !ok {
		t.Fatal("expected durable receipt after full Confirm")
	}
}

func TestCoreSafetyRefundsPreservationConflictAndRecovery(t *testing.T) {
	st, ps, acc, now := newCoreSafetyEnv(t)
	baseExp := st.state.Accounts[acc.Key].ExpiresAt
	if baseExp.Before(now) {
		baseExp = now
	}

	// 10. Successful refund & 11. Duplicate refund.
	ordA, err := ps.CreateOrder(acc.Key, "1m", "usdt", "bybit_uid")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ps.Confirm(ordA.ID, "owner", 0); err != nil {
		t.Fatal(err)
	}
	// 12. Subsequent purchase B (+30d) must be preserved when A is refunded.
	ordB, err := ps.CreateOrder(acc.Key, "1m", "usdt", "bybit_uid")
	if err != nil {
		t.Fatal(err)
	}
	ps.now = func() time.Time { return now.Add(time.Minute) }
	if _, err := ps.Confirm(ordB.ID, "owner", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := ps.Refund(ordA.ID, "owner", "customer request"); err != nil {
		t.Fatalf("refund A failed: %v", err)
	}
	wantAfterRefundA := baseExp.AddDate(0, 0, 30)
	if !st.state.Accounts[acc.Key].ExpiresAt.Equal(wantAfterRefundA) {
		t.Fatalf("expected unrelated order B preserved (%v), got %v", wantAfterRefundA, st.state.Accounts[acc.Key].ExpiresAt)
	}
	if countLedgerKind(ps, ordA.ID, "refund") != 1 {
		t.Fatalf("expected 1 refund ledger row, got %d", countLedgerKind(ps, ordA.ID, "refund"))
	}
	// Duplicate refund is idempotent.
	if _, err := ps.Refund(ordA.ID, "owner", "duplicate"); err != nil {
		t.Fatalf("duplicate refund failed: %v", err)
	}
	if !st.state.Accounts[acc.Key].ExpiresAt.Equal(wantAfterRefundA) || countLedgerKind(ps, ordA.ID, "refund") != 1 {
		t.Fatal("duplicate refund mutated expiry or ledger")
	}

	// 13. Refund after a later plan/tier grant fails closed with ErrRefundNeedsManual.
	if _, _, err := st.ApplyPlanGrantForOrder("bp_upgrade_1", acc.Key, 3, "plus", now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := ps.Refund(ordB.ID, "owner", "after upgrade"); !errors.Is(err, ErrRefundNeedsManual) {
		t.Fatalf("expected ErrRefundNeedsManual, got %v", err)
	}

	// 14 & 15. Crash after refund receipt in state.json, before payments.json save.
	st2, ps2, acc2, now2 := newCoreSafetyEnv(t)
	ordC, err := ps2.CreateOrder(acc2.Key, "1m", "usdt", "bybit_uid")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ps2.Confirm(ordC.ID, "owner", 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st2.ApplyRefundForOrder(ordC.ID, acc2.Key, "owner", "crash test", now2.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	repaired, err := ps2.ReconcileDurableReceipts()
	if err != nil || repaired != 1 {
		t.Fatalf("expected refund reconcile repaired=1, got %d err=%v", repaired, err)
	}
	gotC, _ := ps2.Get(ordC.ID, acc2.Key)
	if gotC.Status != PayRefunded || countLedgerKind(ps2, ordC.ID, "refund") != 1 {
		t.Fatalf("expected PayRefunded + 1 refund ledger row, got status=%s rows=%d", gotC.Status, countLedgerKind(ps2, ordC.ID, "refund"))
	}

	// 16. Failed refund persistence rolls back state.json receipt and account expiry.
	st3, _, acc3, now3 := newCoreSafetyEnv(t)
	if _, _, err := st3.ApplyDayGrantForOrder("po_rf_fail", acc3.Key, 30, now3); err != nil {
		t.Fatal(err)
	}
	expBeforeFail := st3.state.Accounts[acc3.Key].ExpiresAt
	origPath := st3.filePath
	st3.filePath = filepath.Join(t.TempDir(), "missing", "dir", "state.json")
	if _, _, err := st3.ApplyRefundForOrder("po_rf_fail", acc3.Key, "owner", "fail", now3); err == nil {
		t.Fatal("expected refund persistence error")
	}
	st3.filePath = origPath
	rec, ok := st3.GetGrantReceipt("po_rf_fail")
	if !ok || rec.RefundedAt != nil {
		t.Fatal("expected RefundedAt rolled back on persistence failure")
	}
	if !st3.state.Accounts[acc3.Key].ExpiresAt.Equal(expBeforeFail) {
		t.Fatal("expected expiry rolled back on refund persistence failure")
	}
}

func TestCoreSafetySettingsNoOpAndBootstrapOnly(t *testing.T) {
	_, ps, _, _ := newCoreSafetyEnv(t)

	// Record baseline version, audit count, and file mod time.
	ps.mu.Lock()
	v0 := ps.st.Settings.Version
	a0 := len(ps.st.Audit)
	ps.mu.Unlock()
	fi0, err := os.Stat(ps.path)
	if err != nil {
		t.Fatal(err)
	}

	// 17. Identical UpdateSettings produces zero version bumps, audit entries, or writes.
	time.Sleep(15 * time.Millisecond)
	if err := ps.UpdateSettings("system", func(p *PaySettings) {
		p.WindowMin = 60 // identical to existing default value
	}); err != nil {
		t.Fatal(err)
	}
	// seedPaySettingsFromEnv must also NOT overwrite owner-managed Bybit UID or bump version.
	t.Setenv("BYBIT_UID", "999999")
	seedPaySettingsFromEnv(ps)

	ps.mu.Lock()
	if ps.st.Settings.Version != v0 || len(ps.st.Audit) != a0 {
		ps.mu.Unlock()
		t.Fatalf("expected no-op settings: version %d->%d audit %d->%d", v0, ps.st.Settings.Version, a0, len(ps.st.Audit))
	}
	if ps.st.Settings.Details["usdt"]["bybit_uid"] != "123456" {
		got := ps.st.Settings.Details["usdt"]["bybit_uid"]
		ps.mu.Unlock()
		t.Fatalf("seedPaySettingsFromEnv overwrote owner setting: got %q want 123456", got)
	}
	ps.mu.Unlock()
	fi1, err := os.Stat(ps.path)
	if err != nil {
		t.Fatal(err)
	}
	if !fi1.ModTime().Equal(fi0.ModTime()) {
		t.Fatal("expected no disk write on identical settings")
	}

	// 18. Genuine change persists, bumps version, and records audit.
	if err := ps.UpdateSettings("owner", func(p *PaySettings) {
		p.WindowMin = 90
	}); err != nil {
		t.Fatal(err)
	}
	ps.mu.Lock()
	if ps.st.Settings.Version != v0+1 || len(ps.st.Audit) != a0+1 || ps.st.Settings.WindowMin != 90 {
		ps.mu.Unlock()
		t.Fatalf("expected genuine settings change persisted: v=%d audit=%d window=%d", ps.st.Settings.Version, len(ps.st.Audit), ps.st.Settings.WindowMin)
	}
	ps.mu.Unlock()
}

func TestCoreSafetyNotificationOutboxDedupAndRetry(t *testing.T) {
	_, ps, acc, now := newCoreSafetyEnv(t)
	ps.AdminChatID = func() int64 { return 111111 }
	ps.ChatResolver = func(key string) int64 {
		if key == acc.Key {
			return 222222
		}
		return 0
	}

	ord, err := ps.CreateOrder(acc.Key, "1m", "usdt", "bybit_uid")
	if err != nil {
		t.Fatal(err)
	}
	// 19. Duplicate notification enqueue deduplicates by "<orderID>:<event>".
	ps.mu.Lock()
	ok1 := ps.enqueueNotificationLocked(&ord, "active_customer", 222222, "hello", now)
	ok2 := ps.enqueueNotificationLocked(&ord, "active_customer", 222222, "hello again", now)
	ps.mu.Unlock()
	if !ok1 || ok2 {
		t.Fatalf("expected first enqueue true and duplicate false, got %v %v", ok1, ok2)
	}

	// 20. Retry on transient failure with backoff, then succeed on next attempt.
	calls := 0
	sent, failed := ps.DispatchNotifications(func(chatID int64, text string) error {
		calls++
		if calls == 1 {
			return errors.New("temporary telegram 502")
		}
		return nil
	})
	if sent != 0 || failed != 1 {
		t.Fatalf("expected sent=0 failed=1 on first attempt, got %d %d", sent, failed)
	}
	// Before backoff elapses, should not retry.
	sent, failed = ps.DispatchNotifications(func(chatID int64, text string) error {
		calls++
		return nil
	})
	if sent != 0 || failed != 0 || calls != 1 {
		t.Fatalf("expected skipped during backoff, got sent=%d failed=%d calls=%d", sent, failed, calls)
	}
	// After backoff elapses, retries and succeeds.
	ps.now = func() time.Time { return now.Add(20 * time.Second) }
	sent, failed = ps.DispatchNotifications(func(chatID int64, text string) error {
		calls++
		return nil
	})
	if sent != 1 || failed != 0 || calls != 2 {
		t.Fatalf("expected eventual delivery success, got sent=%d failed=%d calls=%d", sent, failed, calls)
	}
	// Subsequent dispatch does not re-send.
	sent, failed = ps.DispatchNotifications(func(chatID int64, text string) error {
		calls++
		return nil
	})
	if sent != 0 || failed != 0 || calls != 2 {
		t.Fatalf("expected no duplicate send after SentAt, got sent=%d failed=%d calls=%d", sent, failed, calls)
	}
}
