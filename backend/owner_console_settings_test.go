package main

import "testing"

// The Owner Console alerts on notifications that never reached anyone.
func TestFailedNotificationsSurfaceInConsole(t *testing.T) {
	_, ps, acc, _ := newCoreSafetyEnv(t)
	ord, err := ps.CreateOrder(acc.Key, "1m", "usdt", "bybit_uid")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ps.Confirm(ord.ID, "owner", 0); err != nil {
		t.Fatal(err)
	}
	ps.mu.Lock()
	if len(ps.st.Notifications) == 0 {
		ps.mu.Unlock()
		t.Fatal("confirmation enqueued no notification")
	}
	for i := range ps.st.Notifications {
		ps.st.Notifications[i].Attempts = payMaxNotificationAttempts
		ps.st.Notifications[i].LastError = "missing telegram chat id"
	}
	ps.mu.Unlock()
	failed := ps.FailedNotifications()
	if len(failed) != 1 {
		t.Fatalf("failed notifications = %d, want 1", len(failed))
	}
	if failed[0].LastError == "" || failed[0].SentAt != nil {
		t.Fatalf("failed notification wrong: %+v", failed[0])
	}
}

// The settings form can switch SBP on from the sold plan's table price; it no
// longer needs prices for the unsold 3- and 12-month plans.
func TestSettingsAcceptTablePricesForSBP(t *testing.T) {
	_, ps, _, _ := newCoreSafetyEnv(t)
	if err := ps.UpdateSettings("owner", func(p *PaySettings) {
		p.WaysOn["sbp"] = true
		p.Details["sbp"] = map[string]string{"phone": "+70000000001", "bank": "Test", "recipient": "Test"}
		p.TierPrices = map[int]map[string]map[string]int64{
			1: {"1m": {"sbp": 14999}},
		}
	}); err != nil {
		t.Fatalf("enabling SBP from the table price must be accepted: %v", err)
	}
	if !ps.Settings().WaysOn["sbp"] {
		t.Fatal("SBP was not enabled")
	}
	// A way with no price at all is still refused.
	if err := ps.UpdateSettings("owner", func(p *PaySettings) {
		p.WaysOn["ngn"] = true
	}); err == nil {
		t.Fatal("enabling a way without any price must be refused")
	}
}
