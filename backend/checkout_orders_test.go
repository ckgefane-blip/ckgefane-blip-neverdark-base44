package main

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestCheckoutChargeSurvivesRestartWithoutDoubleGrant(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	account := store.RegisterAccountWithTrial("device", "Phone", "android", false)
	now := time.Date(2030, time.January, 31, 10, 0, 0, 0, time.UTC)
	order, err := store.createCheckoutOrder(account.Key, 3, "RUB", "test", now)
	if err != nil || order.Amount != 35999 {
		t.Fatalf("quote = %+v, %v", order, err)
	}
	if err := store.bindCheckoutReference(order.ID, "provider-order"); err != nil {
		t.Fatal(err)
	}
	payment := verifiedCheckoutCharge{order.ID, "test", "provider-order", "charge", "RUB", 35999}
	wrong := payment
	wrong.Amount--
	if _, err := store.confirmCheckoutCharge(wrong, now); !errors.Is(err, errCheckoutQuote) {
		t.Fatalf("wrong amount accepted: %v", err)
	}
	activated, err := store.confirmCheckoutCharge(payment, now)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2030, time.February, 28, 10, 0, 0, 0, time.UTC)
	if !activated.ActiveUntil.Equal(want) {
		t.Fatalf("expiry = %s, want %s", activated.ActiveUntil, want)
	}
	reopened, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := reopened.confirmCheckoutCharge(payment, now.Add(time.Hour))
	if err != nil || !duplicate.ActiveUntil.Equal(want) {
		t.Fatalf("duplicate = %+v, %v", duplicate, err)
	}
	if got := reopened.state.Accounts[account.Key].PaidDeviceLimit; got != 3 {
		t.Fatalf("device limit = %d", got)
	}
}

func TestCheckoutLatePaymentEntersReview(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	account := store.RegisterAccountWithTrial("device", "Phone", "android", false)
	oldExpiry := account.ExpiresAt
	now := time.Now().UTC()
	order, err := store.createCheckoutOrder(account.Key, 1, "RUB", "test", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.bindCheckoutReference(order.ID, "reference"); err != nil {
		t.Fatal(err)
	}
	payment := verifiedCheckoutCharge{order.ID, "test", "reference", "late-charge", "RUB", 14999}
	reviewed, err := store.confirmCheckoutCharge(payment, order.ExpiresAt.Add(time.Minute))
	if !errors.Is(err, errCheckoutReview) || reviewed.Status != "review" || reviewed.ChargeID != "late-charge" {
		t.Fatalf("review = %+v, %v", reviewed, err)
	}
	if !account.ExpiresAt.Equal(oldExpiry) {
		t.Fatalf("late charge changed account expiry")
	}
}

func TestCheckoutV2PricesAndUnapprovedCurrencies(t *testing.T) {
	now := time.Now().UTC()
	store, err := NewStore("")
	if err != nil {
		t.Fatal(err)
	}
	prices := map[int]int64{1: 14999, 3: 35999, 5: 52499, 10: 89999}
	for devices, price := range prices {
		account := store.RegisterAccountWithTrial("", "Phone", "android", false)
		for _, currency := range []string{"NGN", "USDT", "USD", "XTR"} {
			if _, err := store.createCheckoutOrder(account.Key, devices, currency, "test", now); !errors.Is(err, errCheckoutQuote) {
				t.Errorf("unapproved %s quote: %v", currency, err)
			}
		}
		order, err := store.createCheckoutOrder(account.Key, devices, "RUB", "test", now)
		if err != nil || order.Amount != price || order.PriceVersion != "2026-12-04-v2" {
			t.Errorf("%d devices: got %+v, %v", devices, order, err)
		}
	}
}
