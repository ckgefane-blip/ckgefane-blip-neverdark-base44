package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type fakeBybitLister struct {
	deps []bybitDeposit
	err  error
}

func (f *fakeBybitLister) ListInternalDeposits(ctx context.Context, coin string, start, end time.Time) ([]bybitDeposit, error) {
	return f.deps, f.err
}

func newBybitRig(t *testing.T) (*rig, *bybitReconciler, *fakeBybitLister) {
	t.Helper()
	r := newRig(t)
	fl := &fakeBybitLister{}
	rec := &bybitReconciler{svc: r.svc, lister: fl, enabled: true, uid: "100200300", now: func() time.Time { return r.clock }}
	return r, rec, fl
}

func TestBybitE2EManualActivationOnly(t *testing.T) {
	r, rec, fl := newBybitRig(t)
	o, instr, err := rec.StartCheckout("acc1", "1m")
	if err != nil || !strings.Contains(instr, "3.001") {
		t.Fatalf("checkout %v %q", err, instr)
	}
	fl.deps = []bybitDeposit{{TxID: "tx1", Coin: "USDT", AmountMinor: o.TotalMinor, Status: bybitDepositSuccess, CreatedAt: r.clock}}
	sum, err := rec.Reconcile(context.Background(), true)
	if err != nil || sum.Verified != 1 {
		t.Fatalf("reconcile %+v %v", sum, err)
	}
	got, _ := r.svc.GetAdmin(o.ID)
	if got.Status != PayClaimed || got.TxHash != "tx1" {
		t.Fatalf("eligible state %+v", got)
	}
	if r.ent.calls != 0 || r.ent.days["acc1"] != 0 {
		t.Fatal("access granted before manual activation")
	}
	// Replay: no second verification.
	sum, _ = rec.Reconcile(context.Background(), true)
	if sum.Verified != 0 || sum.AlreadyClaimed != 1 {
		t.Fatalf("replay %+v", sum)
	}
	act, err := rec.OperatorActivate(o.ID, "operator")
	if err != nil || act.Status != PayActive || r.ent.days["acc1"] != 30 || r.ent.calls != 1 {
		t.Fatalf("activate %+v %v days=%d calls=%d", act, err, r.ent.days["acc1"], r.ent.calls)
	}
	// Second activation + replay cannot extend again.
	if _, err := rec.OperatorActivate(o.ID, "operator"); err != nil {
		t.Fatal(err)
	}
	sum, _ = rec.Reconcile(context.Background(), true)
	if sum.Verified != 0 || r.ent.calls != 1 || r.ent.days["acc1"] != 30 {
		t.Fatalf("double grant sum=%+v calls=%d days=%d", sum, r.ent.calls, r.ent.days["acc1"])
	}
}

func TestBybitRejectsPendingMismatchAndProviderFailure(t *testing.T) {
	r, rec, fl := newBybitRig(t)
	o, _, _ := rec.StartCheckout("acc1", "1m")
	fl.deps = []bybitDeposit{
		{TxID: "p1", Coin: "USDT", AmountMinor: o.TotalMinor, Status: bybitDepositProcessing, CreatedAt: r.clock},
		{TxID: "m1", Coin: "USDT", AmountMinor: o.TotalMinor + 1000, Status: bybitDepositSuccess, CreatedAt: r.clock},
		{TxID: "w1", Coin: "BTC", AmountMinor: o.TotalMinor, Status: bybitDepositSuccess, CreatedAt: r.clock},
		{TxID: "f1", Coin: "USDT", AmountMinor: o.TotalMinor, Status: bybitDepositFailed, CreatedAt: r.clock},
	}
	sum, err := rec.Reconcile(context.Background(), true)
	if err != nil || sum.Verified != 0 || sum.Pending != 1 || sum.Mismatched != 1 {
		t.Fatalf("rejects %+v %v", sum, err)
	}
	if got, _ := r.svc.GetAdmin(o.ID); got.TxHash != "" || r.ent.calls != 0 {
		t.Fatal("bad deposit accepted")
	}
	fl.err = errors.New("bybit: http 500")
	if _, err := rec.Reconcile(context.Background(), true); err == nil {
		t.Fatal("provider failure not surfaced")
	}
}

func TestBybitDisabledFlag(t *testing.T) {
	r := newRig(t)
	rec := &bybitReconciler{svc: r.svc, enabled: false}
	if _, _, err := rec.StartCheckout("acc1", "1m"); !errors.Is(err, ErrBybitDisabled) {
		t.Fatal(err)
	}
	if _, err := rec.Reconcile(context.Background(), true); !errors.Is(err, ErrBybitDisabled) {
		t.Fatal(err)
	}
	globalBybit = rec
	defer func() { globalBybit = nil }()
	if msg := handleBybitCheckCommand("po_x"); !strings.Contains(msg, "not available") {
		t.Fatal(msg)
	}
}

func TestBybitClientFakeServerPagination(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls++
		if req.Header.Get("X-BAPI-SIGN") == "" || req.Header.Get("X-BAPI-API-KEY") != "testkey" {
			t.Error("missing signed headers")
		}
		if req.URL.Query().Get("cursor") == "" {
			fmt.Fprint(w, `{"retCode":0,"retMsg":"OK","result":{"rows":[{"id":"1","type":1,"coin":"USDT","amount":"3.001","status":2,"createdTime":"1764660000000","fromMemberId":"999","txID":"tx1"}],"nextPageCursor":"c2"}}`)
		} else {
			fmt.Fprint(w, `{"retCode":0,"retMsg":"OK","result":{"rows":[{"id":"2","type":1,"coin":"USDT","amount":"8.002","status":1,"createdTime":"1764660001000","fromMemberId":"999","txID":"tx2"}],"nextPageCursor":""}}`)
		}
	}))
	defer srv.Close()
	c := &bybitClient{BaseURL: srv.URL, APIKey: "testkey", APISecret: "testsecret"}
	deps, err := c.ListInternalDeposits(context.Background(), "USDT", time.Unix(0, 0), time.Now())
	if err != nil || len(deps) != 2 || calls != 2 || deps[0].AmountMinor != 3001000 {
		t.Fatalf("deps %+v err %v calls %d", deps, err, calls)
	}
}
