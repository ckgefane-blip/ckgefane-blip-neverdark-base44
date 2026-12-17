package main

// bybit_flow.go — Bybit UID payment reconciliation integrated with PayService
// (2026-12-17). Binding constraints: BYBIT_ENABLED flag default OFF; Stars
// paused (no Stars code here); a verified deposit only marks the order
// claimed/eligible for the existing manual activation (PayService.Confirm);
// entitlement and device-limit code untouched; no auto-grant; read-only
// Bybit key from env, never logged.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

var ErrBybitDisabled = errors.New("bybit payments are disabled")

// bybitDepositLister is substitutable in tests (fake Bybit server / stub).
type bybitDepositLister interface {
	ListInternalDeposits(ctx context.Context, coin string, start, end time.Time) ([]bybitDeposit, error)
}

type bybitReconciler struct {
	svc     *PayService
	lister  bybitDepositLister
	enabled bool
	uid     string // receiving Bybit UID shown to customers
	now     func() time.Time
}

// globalBybit is wired once from main (nil / disabled unless BYBIT_ENABLED).
var globalBybit *bybitReconciler

func bybitEnabledFromEnv() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("BYBIT_ENABLED")))
	return v == "1" || v == "true" || v == "yes"
}

// newBybitReconcilerFromEnv builds the reconciler; disabled unless
// BYBIT_ENABLED is explicitly on. Credentials come from env only.
func newBybitReconcilerFromEnv(svc *PayService) *bybitReconciler {
	r := &bybitReconciler{svc: svc, enabled: bybitEnabledFromEnv(), uid: strings.TrimSpace(os.Getenv("BYBIT_UID")), now: time.Now}
	if r.enabled {
		r.lister = &bybitClient{
			BaseURL:   strings.TrimSpace(os.Getenv("BYBIT_API_BASE")),
			APIKey:    strings.TrimSpace(os.Getenv("BYBIT_API_KEY")),
			APISecret: strings.TrimSpace(os.Getenv("BYBIT_API_SECRET")),
		}
	}
	return r
}

// StartCheckout creates a usdt/bybit_uid order through the existing
// PayService (unique exact amount) and returns payment instructions.
func (r *bybitReconciler) StartCheckout(acct, plan string) (PayOrder, string, error) {
	if r == nil || !r.enabled {
		return PayOrder{}, "", ErrBybitDisabled
	}
	o, err := r.svc.CreateOrder(acct, plan, "usdt", "bybit_uid")
	if err != nil {
		return PayOrder{}, "", err
	}
	uid := r.uid
	if uid == "" {
		uid = r.svc.Settings().Details["usdt"]["bybit_uid"]
	}
	instr := fmt.Sprintf("Send exactly %s USDT to Bybit UID %s before %s. Order %s. Then tap Check payment.",
		bybitFormatMinor(o.TotalMinor), uid, o.ExpiresAt.UTC().Format("2006-01-02 15:04 UTC"), o.Code)
	return o, instr, nil
}

type bybitReconcileSummary struct {
	Deposits       int
	Verified       int // marked eligible for manual activation
	AlreadyClaimed int
	Pending        int
	Failed         int
	Mismatched     int // wrong coin/amount/no candidate/outside window
	Ambiguous      int
	Apply          bool
}

// Reconcile fetches internal deposits and matches them to holding
// usdt/bybit_uid orders. Accept only: USDT + Success + exact TotalMinor +
// deposit inside [CreatedAt-5m, ExpiresAt+72h claim hold] + tx unclaimed +
// exactly one candidate. Verified orders become PayClaimed with TxHash set
// (eligible for manual Confirm). This NEVER grants access.
func (r *bybitReconciler) Reconcile(ctx context.Context, apply bool) (bybitReconcileSummary, error) {
	sum := bybitReconcileSummary{Apply: apply}
	if r == nil || !r.enabled {
		return sum, ErrBybitDisabled
	}
	now := r.now()
	deps, err := r.lister.ListInternalDeposits(ctx, "USDT", now.Add(-30*24*time.Hour), now)
	if err != nil {
		return sum, err
	}
	sum.Deposits = len(deps)
	for _, d := range deps {
		switch {
		case d.Status == bybitDepositProcessing:
			sum.Pending++
			continue
		case d.Status != bybitDepositSuccess || !strings.EqualFold(d.Coin, "USDT") || d.TxID == "":
			sum.Failed++
			continue
		}
		cands := r.candidates(d)
		switch {
		case len(cands) == 0:
			// Already-claimed txs land here too; distinguish for the summary.
			if r.txClaimed(d.TxID) {
				sum.AlreadyClaimed++
			} else {
				sum.Mismatched++
			}
		case len(cands) > 1:
			sum.Ambiguous++
		default:
			if !apply {
				sum.Verified++
				continue
			}
			ok, err := r.svc.markBybitVerified(cands[0].ID, d.TxID, d.AmountMinor, now)
			if err != nil {
				return sum, err
			}
			if ok {
				sum.Verified++
			} else {
				sum.AlreadyClaimed++
			}
		}
	}
	return sum, nil
}

func (r *bybitReconciler) candidates(d bybitDeposit) []PayOrder {
	r.svc.mu.Lock()
	defer r.svc.mu.Unlock()
	now := r.now()
	var out []PayOrder
	for _, o := range r.svc.st.Orders {
		if o.Way != "usdt" || o.Network != "bybit_uid" || o.TotalMinor != d.AmountMinor {
			continue
		}
		if o.TxHash != "" || !r.svc.holding(o, now) {
			continue
		}
		if d.CreatedAt.Before(o.CreatedAt.Add(-5*time.Minute)) || d.CreatedAt.After(o.ExpiresAt.Add(72*time.Hour)) {
			continue
		}
		out = append(out, *o)
	}
	return out
}

func (r *bybitReconciler) txClaimed(txID string) bool {
	r.svc.mu.Lock()
	defer r.svc.mu.Unlock()
	_, ok := r.svc.st.HashOwner[txID]
	return ok
}

// markBybitVerified atomically claims txID in HashOwner and marks the order
// claimed/eligible. Returns false on replay. Does NOT credit entitlement.
func (s *PayService) markBybitVerified(orderID, txID string, receivedMinor int64, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.HashOwner[txID]; ok {
		return false, nil // replay: tx already claimed
	}
	o, ok := s.st.Orders[orderID]
	if !ok || o.TxHash != "" {
		return false, nil
	}
	switch o.Status {
	case PayCreated, PayClaimed:
	default:
		return false, nil
	}
	s.st.HashOwner[txID] = orderID
	o.TxHash = txID
	o.ReceivedMinor = receivedMinor
	t := now
	o.ClaimedAt = &t
	if o.ClaimNote == "" {
		o.ClaimNote = "bybit verified"
	}
	o.Status = PayClaimed
	s.auditLocked("bybit-reconcile", "bybit-verified", o.ID, o.Code)
	if err := s.save(); err != nil {
		return false, err
	}
	s.notify("claim", *o)
	return true, nil
}

// OperatorActivate is the ONLY grant path: existing manual Confirm, and only
// for a Bybit-verified (claimed + TxHash) order. Replay/second call: Confirm
// on an active order is a no-op in confirmLocked, so access extends once.
func (r *bybitReconciler) OperatorActivate(orderID, actor string) (PayOrder, error) {
	if r == nil || !r.enabled {
		return PayOrder{}, ErrBybitDisabled
	}
	o, err := r.svc.GetAdmin(orderID)
	if err != nil {
		return PayOrder{}, err
	}
	if o.Status == PayActive {
		return o, nil
	}
	if o.TxHash == "" || o.Status != PayClaimed {
		return o, ErrPayBadState
	}
	return r.svc.Confirm(orderID, actor, o.ReceivedMinor)
}

// handleBybitCheckCommand serves "/bybitcheck <orderId>" in the safe bot:
// reconciles (apply) and replies status. Never grants, never sends invoices.
func handleBybitCheckCommand(orderID string) string {
	if globalBybit == nil || !globalBybit.enabled {
		return "Bybit payments are not available right now. Use the NEVERDARK app."
	}
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return "Send /bybitcheck followed by your order ID from the app."
	}
	if _, err := globalBybit.Reconcile(context.Background(), true); err != nil {
		return "Payment check failed, please try again later."
	}
	o, err := globalBybit.svc.GetAdmin(orderID)
	if err != nil {
		return "Order not found."
	}
	switch {
	case o.Status == PayActive:
		return "This order is active."
	case o.TxHash != "" && o.Status == PayClaimed:
		return "Payment verified. Your order is queued for manual activation."
	default:
		return "No matching Bybit payment found yet. Send the exact amount shown in the app, then check again."
	}
}
