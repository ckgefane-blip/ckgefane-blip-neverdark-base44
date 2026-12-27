package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeEnt struct {
	days  map[string]int
	calls int
}

func (f *fakeEnt) ExtendAccount(k string, d int, now time.Time) (time.Time, error) {
	f.days[k] += d
	f.calls++
	return now.AddDate(0, 0, f.days[k]), nil
}
func (f *fakeEnt) ReduceAccount(k string, d int, now time.Time) error {
	f.days[k] -= d
	return nil
}

type rig struct {
	t     *testing.T
	svc   *PayService
	ent   *fakeEnt
	clock time.Time
	path  string
}

func newRig(t *testing.T) *rig {
	r := &rig{t: t, ent: &fakeEnt{days: map[string]int{}}, clock: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)}
	r.path = filepath.Join(t.TempDir(), "payments.json")
	svc, err := NewPayService(r.path, r.ent)
	if err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return r.clock }
	// Well-formed test receiving details (not real accounts) so USDT orders are allowed.
	if svc.st.Settings.Details == nil {
		svc.st.Settings.Details = map[string]map[string]string{}
	}
	svc.st.Settings.Details["usdt"] = map[string]string{
		"bybit_uid": "100200300",
	}
	r.svc = svc
	return r
}

func (r *rig) create(acct, plan, way, net string) PayOrder {
	o, err := r.svc.CreateOrder(acct, plan, way, net)
	if err != nil {
		r.t.Fatalf("create: %v", err)
	}
	return o
}


func TestUniqueOffsetsAndFormat(t *testing.T) {
	r := newRig(t)
	a := r.create("acc1", "1m", "usdt", "")
	b := r.create("acc2", "1m", "usdt", "")
	if a.TotalMinor != 3001000 || b.TotalMinor != 3002000 {
		t.Fatalf("totals %d %d", a.TotalMinor, b.TotalMinor)
	}
	if PayFormat("usdt", a.TotalMinor) != "3.001" {
		t.Fatal(PayFormat("usdt", a.TotalMinor))
	}
	if !strings.HasPrefix(a.Code, "NV-") || a.Code == b.Code {
		t.Fatal("codes", a.Code, b.Code)
	}
}

func TestExpiryFreesAmount(t *testing.T) {
	r := newRig(t)
	a := r.create("acc1", "1m", "usdt", "")
	r.clock = r.clock.Add(61 * time.Minute)
	if n, _ := r.svc.Expire(); n != 1 {
		t.Fatalf("expired %d", n)
	}
	b := r.create("acc2", "1m", "usdt", "")
	if b.TotalMinor != a.TotalMinor {
		t.Fatalf("slot not reused: %d vs %d", b.TotalMinor, a.TotalMinor)
	}
}

func TestMaxThreeOpenPerAccount(t *testing.T) {
	r := newRig(t)
	for i := 0; i < 3; i++ {
		r.create("acc1", "1m", "usdt", "")
	}
	if _, err := r.svc.CreateOrder("acc1", "1m", "usdt", ""); err != ErrPayTooManyOpen {
		t.Fatalf("got %v", err)
	}
}

func TestTRC20IsRefused(t *testing.T) {
	r := newRig(t)
	r.svc.st.Settings.Details["usdt"]["trc20_address"] = "T" + strings.Repeat("A", 33)
	if _, err := r.svc.CreateOrder("acc1", "1m", "usdt", "trc20"); err != ErrPayBadNetwork {
		t.Fatalf("trc20 order: got %v, want ErrPayBadNetwork", err)
	}
	if got := usdtNetworksReady(r.svc.st.Settings.Details["usdt"]); len(got) != 1 || got[0] != "bybit_uid" {
		t.Fatalf("offered networks %v, want only bybit_uid", got)
	}
}

func TestConfirmIdempotentAndDaysAdd(t *testing.T) {
	r := newRig(t)
	a := r.create("acc1", "1m", "usdt", "")
	r.svc.Claim(a.ID, "acc1", "uid 12345")
	for i := 0; i < 2; i++ {
		if _, err := r.svc.Confirm(a.ID, "owner", 0); err != nil {
			t.Fatal(err)
		}
	}
	if r.ent.calls != 1 || r.ent.days["acc1"] != 30 {
		t.Fatalf("calls %d days %d", r.ent.calls, r.ent.days["acc1"])
	}
	b := r.create("acc1", "6m", "usdt", "")
	r.svc.Claim(b.ID, "acc1", "uid 12345")
	r.svc.Confirm(b.ID, "owner", 0)
	if r.ent.days["acc1"] != 210 {
		t.Fatalf("days should add up, got %d", r.ent.days["acc1"])
	}
	if len(r.svc.LedgerRows()) != 2 {
		t.Fatal("ledger rows")
	}
}

func TestPartialThenTopUp(t *testing.T) {
	r := newRig(t)
	a := r.create("acc1", "1m", "usdt", "")
	r.svc.Claim(a.ID, "acc1", "uid 12345")
	if _, err := r.svc.Confirm(a.ID, "owner", 2001000); err != ErrPayUnderpaid {
		t.Fatalf("got %v", err)
	}
	o, err := r.svc.ConfirmPartial(a.ID, "owner", 2001000, false)
	if err != nil || o.Status != PayPartial || o.ShortfallMinor != 1000000 {
		t.Fatalf("%v %+v", err, o)
	}
	if r.ent.calls != 0 {
		t.Fatal("no days before full payment")
	}
	if _, err := r.svc.Confirm(a.ID, "owner", 3001000); err != nil {
		t.Fatal(err)
	}
	var sum int64
	for _, x := range r.svc.LedgerRows() {
		sum += x.ReceivedMinor
	}
	if sum != 3001000 || r.ent.days["acc1"] != 30 {
		t.Fatalf("sum %d days %d", sum, r.ent.days["acc1"])
	}
}

func TestPartialCreditDays(t *testing.T) {
	r := newRig(t)
	a := r.create("acc1", "1m", "usdt", "")
	o, err := r.svc.ConfirmPartial(a.ID, "owner", 1500500, true)
	if err != nil || o.Status != PayActive || o.CreditedDays != 15 {
		t.Fatalf("%v %+v", err, o)
	}
}

func TestRejectThenReclaim(t *testing.T) {
	r := newRig(t)
	a := r.create("acc1", "1m", "usdt", "bybit_uid")
	r.svc.Claim(a.ID, "acc1", "sender 55667788")
	if _, err := r.svc.Reject(a.ID, "owner", ""); err != ErrPayNeedReason {
		t.Fatal(err)
	}
	if o, err := r.svc.Reject(a.ID, "owner", "not found"); err != nil || o.Status != PayRejected {
		t.Fatal(err)
	}
	if o, err := r.svc.Claim(a.ID, "acc1", "sender 55667788 at 14:05"); err != nil || o.Status != PayClaimed {
		t.Fatalf("%v", err)
	}
}

func TestRateLock(t *testing.T) {
	r := newRig(t)
	a := r.create("acc1", "1m", "usdt", "")
	r.svc.UpdateSettings("owner", func(s *PaySettings) { s.Prices["1m"]["usdt"] = 4000000 })
	got, _ := r.svc.Get(a.ID, "acc1")
	if got.BaseMinor != 3000000 {
		t.Fatal("price changed under an open order")
	}
	b := r.create("acc2", "1m", "usdt", "")
	if b.BaseMinor != 4000000 {
		t.Fatal("new order should use the new price")
	}
}

func TestExtendOnlyOnceAndOnlyLate(t *testing.T) {
	r := newRig(t)
	a := r.create("acc1", "1m", "usdt", "")
	r.clock = r.clock.Add(10 * time.Minute)
	if _, err := r.svc.Extend(a.ID, "acc1"); err != ErrPayTooEarly {
		t.Fatalf("early: %v", err)
	}
	r.clock = r.clock.Add(36 * time.Minute) // minute 46
	o, err := r.svc.Extend(a.ID, "acc1")
	if err != nil || !o.ExpiresAt.Equal(a.ExpiresAt.Add(30*time.Minute)) {
		t.Fatalf("%v", err)
	}
	if _, err := r.svc.Extend(a.ID, "acc1"); err != ErrPayAlreadyExtend {
		t.Fatalf("second: %v", err)
	}
}

func TestDailyCapHidesWay(t *testing.T) {
	r := newRig(t)
	r.svc.UpdateSettings("owner", func(s *PaySettings) { s.DailyCapOrders["usdt"] = 2 })
	r.create("a1", "1m", "usdt", "")
	r.create("a2", "1m", "usdt", "")
	if _, err := r.svc.CreateOrder("a3", "1m", "usdt", ""); err != ErrPayCapReached {
		t.Fatalf("got %v", err)
	}
}

func TestSbpNeedsPricesBeforeSwitchOn(t *testing.T) {
	r := newRig(t)
	err := r.svc.UpdateSettings("owner", func(s *PaySettings) { s.WaysOn["sbp"] = true })
	if err != ErrPayBadSettings {
		t.Fatalf("got %v", err)
	}
	err = r.svc.UpdateSettings("owner", func(s *PaySettings) {
		s.Prices["1m"] = map[string]int64{"usdt": 3000000, "sbp": 28000}
		s.Prices["6m"] = map[string]int64{"usdt": 8000000, "sbp": 150000}
		s.Prices["12m"] = map[string]int64{"usdt": 24000000, "sbp": 225000}
		s.WaysOn["sbp"] = true
	})
	if err != nil {
		t.Fatal(err)
	}
	o := r.create("acc1", "1m", "sbp", "")
	if PayFormat("sbp", o.TotalMinor) != "280.01" {
		t.Fatal(PayFormat("sbp", o.TotalMinor))
	}
}

func TestUnmatchedPaymentMatches(t *testing.T) {
	r := newRig(t)
	a := r.create("acc1", "1m", "usdt", "")
	u, cands, err := r.svc.AddUnmatched("owner", "usdt", a.TotalMinor, r.clock, "uid 777")
	if err != nil || len(cands) != 1 || cands[0].ID != a.ID {
		t.Fatalf("%v %v", err, cands)
	}
	o, err := r.svc.MatchUnmatched("owner", u.ID, a.ID)
	if err != nil || o.Status != PayActive || r.ent.days["acc1"] != 30 {
		t.Fatalf("%v %+v", err, o)
	}
	if len(r.svc.ListUnmatched()) != 0 {
		t.Fatal("should be matched")
	}
}

func TestRefundRemovesDaysAndNetsLedger(t *testing.T) {
	r := newRig(t)
	a := r.create("acc1", "1m", "usdt", "")
	r.svc.Confirm(a.ID, "owner", 0)
	if _, err := r.svc.Refund(a.ID, "owner", "customer asked"); err != nil {
		t.Fatal(err)
	}
	var sum int64
	for _, x := range r.svc.LedgerRows() {
		sum += x.ReceivedMinor
	}
	if sum != 0 || r.ent.days["acc1"] != 0 {
		t.Fatalf("sum %d days %d", sum, r.ent.days["acc1"])
	}
}

func TestStateSurvivesRestart(t *testing.T) {
	r := newRig(t)
	a := r.create("acc1", "1m", "usdt", "")
	again, err := NewPayService(r.path, r.ent)
	if err != nil {
		t.Fatal(err)
	}
	again.now = r.svc.now
	got, err := again.Get(a.ID, "acc1")
	if err != nil || got.Code != a.Code {
		t.Fatalf("%v", err)
	}
}

func TestWrongAccountCannotSeeOrder(t *testing.T) {
	r := newRig(t)
	a := r.create("acc1", "1m", "usdt", "")
	if _, err := r.svc.Get(a.ID, "acc2"); err != ErrPayNotFound {
		t.Fatal(err)
	}
}
