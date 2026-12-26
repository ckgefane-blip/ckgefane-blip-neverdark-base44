package main

import (
	"errors"
	"math"
	"path/filepath"
	"testing"
	"time"
)

func newWU8Env(t *testing.T) (*Store, *PayService, *Account, time.Time) {
	t.Helper()
	dir := t.TempDir()
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

	st, err := NewStore(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	acc := st.RegisterAccount("dev-wu8-1", "PhoneWU8", "android")
	ps, err := NewPayService(filepath.Join(dir, "payments.json"), st)
	if err != nil {
		t.Fatal(err)
	}
	ps.now = func() time.Time { return now }
	if err := ps.UpdateSettings("owner", func(p *PaySettings) {
		p.Prices["1m"]["sbp"] = 14999
		p.Prices["3m"]["sbp"] = 42747
		p.Prices["12m"]["sbp"] = 143990
		p.WaysOn["sbp"] = true
		p.Details["sbp"] = map[string]string{"phone": "+79001112233", "bank": "TestBank", "recipient": "Test"}
		p.TierPrices = map[int]map[string]map[string]int64{
			1:  {"1m": {"sbp": 14999}, "3m": {"sbp": 42747}, "12m": {"sbp": 143990}},
			3:  {"1m": {"sbp": 35999}, "3m": {"sbp": 102597}, "12m": {"sbp": 345590}},
			5:  {"1m": {"sbp": 52499}, "3m": {"sbp": 149622}, "12m": {"sbp": 503990}},
			10: {"1m": {"sbp": 89999}, "3m": {"sbp": 256497}, "12m": {"sbp": 863990}},
		}
	}); err != nil {
		t.Fatal(err)
	}
	return st, ps, acc, now
}

func TestWU8DeviceTierGrantsDurationsAndRenewal(t *testing.T) {
	// 1 & 2. First-time 1/3/5/10 device grants set exact PlanCode and PaidDeviceLimit.
	for _, tc := range []struct {
		devices int
		plan    string
		days    int
		code    string
	}{
		{1, "1m", 30, "SOLO"},
		{3, "3m", 90, "PLUS"},
		{5, "12m", 365, "FAMILY"},
		{10, "1m", 30, "MAX"},
	} {
		st, ps, acc, now := newWU8Env(t)
		// Expire initial trial to verify purchase starts from now.
		st.mu.Lock()
		st.state.Accounts[acc.Key].ExpiresAt = now.Add(-time.Hour)
		st.mu.Unlock()

		ord, err := ps.CreateOrderForProduct(acc.Key, tc.plan, "sbp", "", tc.devices)
		if err != nil {
			t.Fatalf("create dev=%d plan=%s failed: %v", tc.devices, tc.plan, err)
		}
		if _, err := ps.Confirm(ord.ID, "owner", 0); err != nil {
			t.Fatalf("confirm dev=%d plan=%s failed: %v", tc.devices, tc.plan, err)
		}
		got := st.state.Accounts[acc.Key]
		if got.PaidDeviceLimit != tc.devices || got.PlanCode != tc.code {
			t.Fatalf("dev=%d plan=%s: got limit=%d plan=%q, want limit=%d plan=%q",
				tc.devices, tc.plan, got.PaidDeviceLimit, got.PlanCode, tc.devices, tc.code)
		}
		wantExp := now.Add(time.Duration(tc.days) * 24 * time.Hour).UTC().Round(time.Minute)
		if !got.ExpiresAt.Equal(wantExp) {
			t.Fatalf("dev=%d plan=%s: got exp=%v, want %v", tc.devices, tc.plan, got.ExpiresAt, wantExp)
		}
		rec, ok := st.GetGrantReceipt(ord.ID)
		if !ok || rec.Kind != "plan" || rec.DeviceLimit != tc.devices || rec.Days != tc.days {
			t.Fatalf("unexpected receipt for dev=%d plan=%s: ok=%v rec=%+v", tc.devices, tc.plan, ok, rec)
		}
	}

	// 4. Same-tier renewal extends existing expiry by exact purchased duration (90d).
	st, ps, acc, now := newWU8Env(t)
	st.mu.Lock()
	st.state.Accounts[acc.Key].ExpiresAt = now.Add(-time.Hour)
	st.mu.Unlock()
	o1, _ := ps.CreateOrderForProduct(acc.Key, "1m", "sbp", "", 3)
	if _, err := ps.Confirm(o1.ID, "owner", 0); err != nil {
		t.Fatal(err)
	}
	exp1 := st.state.Accounts[acc.Key].ExpiresAt
	o2, _ := ps.CreateOrderForProduct(acc.Key, "3m", "sbp", "", 3)
	if _, err := ps.Confirm(o2.ID, "owner", 0); err != nil {
		t.Fatal(err)
	}
	wantExp2 := exp1.Add(90 * 24 * time.Hour).UTC().Round(time.Minute)
	if !st.state.Accounts[acc.Key].ExpiresAt.Equal(wantExp2) {
		t.Fatalf("same-tier 90d renewal: got %v want %v", st.state.Accounts[acc.Key].ExpiresAt, wantExp2)
	}
}

func TestWU8TrialPreservationAndConversion(t *testing.T) {
	// Active 72-hour trial + 3m (90d) purchase preserves remaining trial time without §4.3 conversion.
	for _, tc := range []struct {
		plan string
		days int
	}{
		{"1m", 30},
		{"3m", 90},
		{"12m", 365},
	} {
		st, ps, acc, now := newWU8Env(t)
		trialExp := now.Add(72 * time.Hour).UTC().Round(time.Minute)
		st.mu.Lock()
		st.state.Accounts[acc.Key].PlanCode = "TRIAL"
		st.state.Accounts[acc.Key].PaidDeviceLimit = 0
		st.state.Accounts[acc.Key].ExpiresAt = trialExp
		st.mu.Unlock()

		ord, err := ps.CreateOrderForProduct(acc.Key, tc.plan, "sbp", "", 3)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ps.Confirm(ord.ID, "owner", 0); err != nil {
			t.Fatal(err)
		}
		want := trialExp.Add(time.Duration(tc.days) * 24 * time.Hour).UTC().Round(time.Minute)
		got := st.state.Accounts[acc.Key]
		if got.PlanCode != "PLUS" || got.PaidDeviceLimit != 3 || !got.ExpiresAt.Equal(want) {
			t.Fatalf("trial+%s: got plan=%q dev=%d exp=%v, want PLUS/3/%v",
				tc.plan, got.PlanCode, got.PaidDeviceLimit, got.ExpiresAt, want)
		}
	}
}

func TestWU8UpgradeDowngradeGrandfatheringAndRefundGuard(t *testing.T) {
	// 5. Upgrade (Solo 1 -> Plus 3) with 90-day purchase converts remaining paid time under §4.3.
	st, ps, acc, now := newWU8Env(t)
	st.mu.Lock()
	st.state.Accounts[acc.Key].PlanCode = "solo"
	st.state.Accounts[acc.Key].PaidDeviceLimit = 1
	st.state.Accounts[acc.Key].ExpiresAt = now.Add(30 * 24 * time.Hour)
	st.mu.Unlock()

	upOrd, err := ps.CreateOrderForProduct(acc.Key, "3m", "sbp", "", 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ps.Confirm(upOrd.ID, "owner", 0); err != nil {
		t.Fatal(err)
	}
	wantTotalDays := math.Round((30.0*14999.0/35999.0+90.0)*24*60) / (24 * 60)
	wantUpExp := now.Add(time.Duration(math.Round(wantTotalDays*24*60)) * time.Minute).UTC().Round(time.Minute)
	if !st.state.Accounts[acc.Key].ExpiresAt.Equal(wantUpExp) {
		t.Fatalf("upgrade §4.3+90d: got %v want %v", st.state.Accounts[acc.Key].ExpiresAt, wantUpExp)
	}

	// 15. Tier-plan refund fails closed with ErrRefundNeedsManual.
	if _, err := ps.Refund(upOrd.ID, "owner", "refund test"); !errors.Is(err, ErrRefundNeedsManual) {
		t.Fatalf("expected ErrRefundNeedsManual for tier-plan refund, got %v", err)
	}
	if got, _ := ps.Get(upOrd.ID, acc.Key); got.Status != PayActive {
		t.Fatalf("refused plan refund must leave order PayActive, got %s", got.Status)
	}

	// 6. Downgrade (Plus 3 -> Solo 1) sets GrandfatherUntil and GrandfatherLimit=3.
	st2, ps2, acc2, now2 := newWU8Env(t)
	prevExp := now2.Add(20 * 24 * time.Hour)
	st2.mu.Lock()
	st2.state.Accounts[acc2.Key].PlanCode = "plus"
	st2.state.Accounts[acc2.Key].PaidDeviceLimit = 3
	st2.state.Accounts[acc2.Key].ExpiresAt = prevExp
	st2.mu.Unlock()

	dnOrd, err := ps2.CreateOrderForProduct(acc2.Key, "1m", "sbp", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ps2.Confirm(dnOrd.ID, "owner", 0); err != nil {
		t.Fatal(err)
	}
	got2 := st2.state.Accounts[acc2.Key]
	if got2.PaidDeviceLimit != 1 || got2.GrandfatherLimit != 3 || !got2.GrandfatherUntil.Equal(prevExp) {
		t.Fatalf("downgrade grandfathering wrong: limit=%d gfLimit=%d gfUntil=%v want %v",
			got2.PaidDeviceLimit, got2.GrandfatherLimit, got2.GrandfatherUntil, prevExp)
	}
}

func TestWU8PartialCreditCrashRecoveryAndLegacyCompat(t *testing.T) {
	// 8. Credited partial P1 on device-tier order grants tier + proportional days and closes order.
	st, ps, acc, now := newWU8Env(t)
	st.mu.Lock()
	st.state.Accounts[acc.Key].ExpiresAt = now.Add(-time.Hour)
	st.mu.Unlock()

	ord, err := ps.CreateOrderForProduct(acc.Key, "3m", "sbp", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	res, err := ps.ConfirmPartial(ord.ID, "owner", ord.TotalMinor/2, true)
	if err != nil {
		t.Fatal(err)
	}
	wantDays := int(int64(ord.Days) * (ord.TotalMinor / 2) / ord.TotalMinor)
	if res.Status != PayActive || res.CreditedDays != wantDays {
		t.Fatalf("unexpected P1 tier partial result: %+v (want days=%d)", res, wantDays)
	}
	gotAcc := st.state.Accounts[acc.Key]
	if gotAcc.PaidDeviceLimit != 5 || gotAcc.PlanCode != "FAMILY" {
		t.Fatalf("partial credit did not apply tier: limit=%d plan=%q", gotAcc.PaidDeviceLimit, gotAcc.PlanCode)
	}

	// 9. Non-crediting partial grants nothing.
	ordNC, _ := ps.CreateOrderForProduct(acc.Key, "1m", "sbp", "", 10)
	ncRes, err := ps.ConfirmPartial(ordNC.ID, "owner", ordNC.TotalMinor/2, false)
	if err != nil || ncRes.Status != PayPartial {
		t.Fatalf("expected PayPartial, got %+v err=%v", ncRes, err)
	}
	if _, ok := st.GetGrantReceipt(ordNC.ID); ok {
		t.Fatal("non-crediting partial must not create receipt")
	}

	// 10 & 11. Crash after durable plan grant before payments.json save recovers without double grant.
	ordCR, _ := ps.CreateOrderForProduct(acc.Key, "12m", "sbp", "", 10)
	recCR, _, err := st.ApplyPlanGrantForOrderWithDuration(ordCR.ID, acc.Key, 10, "MAX", 365, now)
	if err != nil {
		t.Fatal(err)
	}
	repaired, err := ps.ReconcileDurableReceipts()
	if err != nil || repaired != 1 {
		t.Fatalf("expected repaired=1, got %d err=%v", repaired, err)
	}
	afterCR, _ := ps.Get(ordCR.ID, acc.Key)
	if afterCR.Status != PayActive || afterCR.CreditedDays != 365 {
		t.Fatalf("expected PayActive/365 after reconcile, got %+v", afterCR)
	}
	if !st.state.Accounts[acc.Key].ExpiresAt.Equal(recCR.ExpiresAt) {
		t.Fatal("reconcile changed expiry")
	}
	// Duplicate confirm is idempotent.
	if _, err := ps.Confirm(ordCR.ID, "owner", 0); err != nil {
		t.Fatal(err)
	}
	if !st.state.Accounts[acc.Key].ExpiresAt.Equal(recCR.ExpiresAt) {
		t.Fatal("duplicate confirm extended expiry")
	}

	// 12. Conflicting receipt details fail closed.
	if _, _, err := st.ApplyPlanGrantForOrderWithDuration(ordCR.ID, acc.Key, 5, "FAMILY", 365, now); !errors.Is(err, ErrGrantConflict) {
		t.Fatalf("expected ErrGrantConflict on mismatched tier, got %v", err)
	}
	if _, _, err := st.ApplyPlanGrantForOrderWithDuration(ordCR.ID, acc.Key, 10, "MAX", 30, now); !errors.Is(err, ErrGrantConflict) {
		t.Fatalf("expected ErrGrantConflict on mismatched duration, got %v", err)
	}

	// 14. Existing Blueprint ApplyPlanGrantForOrder preserves 30-day default.
	stBP, _, accBP, nowBP := newWU8Env(t)
	stBP.mu.Lock()
	stBP.state.Accounts[accBP.Key].ExpiresAt = nowBP.Add(-time.Hour)
	stBP.mu.Unlock()
	recBP, _, err := stBP.ApplyPlanGrantForOrder("bp_30d", accBP.Key, 3, "PLUS", nowBP)
	if err != nil {
		t.Fatal(err)
	}
	if recBP.Days != 30 || !recBP.ExpiresAt.Equal(nowBP.Add(30*24*time.Hour).UTC().Round(time.Minute)) {
		t.Fatalf("Blueprint default must remain 30 days, got %+v", recBP)
	}
}
