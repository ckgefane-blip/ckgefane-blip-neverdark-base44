package main

import "testing"

// One reviewed refund flow: a review records the decision without moving money,
// and only an explicit confirmation with an external reference refunds.
func TestReviewedRefundFlow(t *testing.T) {
	_, ps, acc, _ := newCoreSafetyEnv(t)
	ord, err := ps.CreateOrder(acc.Key, "1m", "usdt", "bybit_uid")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ps.Confirm(ord.ID, "owner", 0); err != nil {
		t.Fatal(err)
	}

	reviewed, err := ps.RefundReview(ord.ID, "owner", "duplicate charge", "", "preserve_entitlement", false)
	if err != nil {
		t.Fatal(err)
	}
	if reviewed.Status != PayActive || reviewed.RefundStatus != "review_required" {
		t.Fatalf("review must not refund: status=%s refund=%s", reviewed.Status, reviewed.RefundStatus)
	}
	if got := countLedgerKind(ps, ord.ID, "refund"); got != 0 {
		t.Fatalf("review posted %d refund ledger rows, want 0", got)
	}

	if _, err := ps.RefundReview(ord.ID, "owner", "duplicate charge", "", "preserve_entitlement", true); err == nil {
		t.Fatal("confirmation without an external reference must be refused")
	}

	done, err := ps.RefundReview(ord.ID, "owner", "duplicate charge", "SBP-REF-1", "preserve_entitlement", true)
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != PayRefunded || done.RefundStatus != "refunded" || done.RefundRef != "SBP-REF-1" {
		t.Fatalf("confirmed refund wrong: status=%s refund=%s ref=%s", done.Status, done.RefundStatus, done.RefundRef)
	}
	if got := countLedgerKind(ps, ord.ID, "refund"); got != 1 {
		t.Fatalf("refund ledger rows = %d, want 1", got)
	}

	again, err := ps.RefundReview(ord.ID, "owner", "duplicate charge", "SBP-REF-1", "preserve_entitlement", true)
	if err != nil {
		t.Fatal(err)
	}
	if again.Status != PayRefunded {
		t.Fatalf("repeat refund status = %s", again.Status)
	}
	if got := countLedgerKind(ps, ord.ID, "refund"); got != 1 {
		t.Fatalf("repeat refund posted another ledger row: %d", got)
	}
}
