package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

var (
	errCheckoutQuote   = errors.New("invalid checkout quote")
	errCheckoutPending = errors.New("account already has a payable order")
	errCheckoutReview  = errors.New("verified payment requires reconciliation")
)

type checkoutOrder struct {
	ID           string
	AccountKey   string
	Devices      int
	Currency     string
	Amount       int64
	PriceVersion string
	Provider     string
	ProviderRef  string
	ChargeID     string
	Status       string
	ExpiresAt    time.Time
	ActiveUntil  time.Time
}

type verifiedCheckoutCharge struct {
	OrderID   string
	Provider  string
	Reference string
	ChargeID  string
	Currency  string
	Amount    int64
}

// createCheckoutOrder is called by a configured payment adapter. Quotes are
// server-owned and persisted before any provider side effects are attempted.
func (s *Store) createCheckoutOrder(key string, devices int, currency, provider string, now time.Time) (checkoutOrder, error) {
	var order checkoutOrder
	if provider == "" {
		return order, errCheckoutQuote
	}
	var amount int64
	for _, tier := range checkoutCatalog {
		if tier.Devices != devices {
			continue
		}
		amount = tier.Prices[currency]
		break
	}
	if amount <= 0 {
		return order, errCheckoutQuote
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Accounts[key] == nil {
		return order, errors.New("account not found")
	}
	for _, existing := range s.state.CheckoutOrders {
		if existing.AccountKey != key || existing.Status != "awaiting_payment" || !now.Before(existing.ExpiresAt) {
			continue
		}
		if existing.Devices == devices && existing.Currency == currency && existing.Provider == provider {
			return *existing, nil
		}
		return order, errCheckoutPending
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return order, err
	}
	order = checkoutOrder{
		ID: "nd-" + hex.EncodeToString(id[:]), AccountKey: key, Devices: devices,
		Currency: currency, Amount: amount, Provider: provider, PriceVersion: checkoutPriceVersion,
		Status: "awaiting_payment", ExpiresAt: now.Add(30 * time.Minute),
	}
	if s.state.CheckoutOrders == nil {
		s.state.CheckoutOrders = make(map[string]*checkoutOrder)
	}
	s.state.CheckoutOrders[order.ID] = &order
	if err := s.persistStateLocked(); err != nil {
		delete(s.state.CheckoutOrders, order.ID)
		return checkoutOrder{}, err
	}
	return order, nil
}

func (s *Store) bindCheckoutReference(id, reference string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	order := s.state.CheckoutOrders[id]
	if order == nil || reference == "" {
		return errCheckoutQuote
	}
	if order.ProviderRef == reference {
		return nil
	}
	if order.ProviderRef != "" || order.Status != "awaiting_payment" {
		return errCheckoutQuote
	}
	order.ProviderRef = reference
	if err := s.persistStateLocked(); err != nil {
		order.ProviderRef = ""
		return err
	}
	return nil
}

// confirmCheckoutCharge expects an independently authenticated, final
// provider result. A client redirect must never call this method directly.
func (s *Store) confirmCheckoutCharge(payment verifiedCheckoutCharge, now time.Time) (checkoutOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	order := s.state.CheckoutOrders[payment.OrderID]
	if order == nil || payment.ChargeID == "" || order.Provider != payment.Provider ||
		order.ProviderRef == "" || order.ProviderRef != payment.Reference ||
		order.Currency != payment.Currency || order.Amount != payment.Amount {
		return checkoutOrder{}, errCheckoutQuote
	}
	for _, existing := range s.state.CheckoutOrders {
		if existing.Provider != payment.Provider || existing.ChargeID != payment.ChargeID {
			continue
		}
		if existing.ID == order.ID && existing.Status == "active" {
			return *existing, nil
		}
		return *order, errCheckoutReview
	}
	if order.Status != "awaiting_payment" && order.Status != "cancelled" {
		return *order, errCheckoutReview
	}
	account := s.state.Accounts[order.AccountKey]
	previousOrder := *order
	order.ChargeID = payment.ChargeID
	if account == nil || order.Status == "cancelled" || !now.Before(order.ExpiresAt) ||
		(account.PaidDeviceLimit != 0 && account.PaidDeviceLimit != order.Devices && account.ExpiresAt.After(now)) {
		order.Status = "review"
		if err := s.persistStateLocked(); err != nil {
			*order = previousOrder
			return *order, err
		}
		return *order, errCheckoutReview
	}
	previousAccount := *account
	start := now
	if account.ExpiresAt.After(start) {
		start = account.ExpiresAt
	}
	// Use a calendar month, clamping dates such as January 31 to February's end.
	next := time.Date(start.Year(), start.Month()+1, 1, 0, 0, 0, 0, start.Location())
	lastDay := next.AddDate(0, 1, -1).Day()
	day := min(start.Day(), lastDay)
	account.ExpiresAt = time.Date(next.Year(), next.Month(), day, start.Hour(), start.Minute(), start.Second(), start.Nanosecond(), start.Location())
	account.PaidDeviceLimit = order.Devices
	account.PlanCode = "MONTHLY"
	order.ActiveUntil = account.ExpiresAt
	order.Status = "active"
	if err := s.persistStateLocked(); err != nil {
		*account, *order = previousAccount, previousOrder
		return *order, err
	}
	return *order, nil
}

func writeFileAtomicWithBackup(path string, body []byte) error {
	if path == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if prev, err := os.ReadFile(path); err == nil && len(prev) > 0 {
		bak, berr := os.OpenFile(path+".bak", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if berr != nil {
			return berr
		}
		if _, werr := bak.Write(prev); werr != nil {
			_ = bak.Close()
			return werr
		}
		if serr := bak.Sync(); serr != nil {
			_ = bak.Close()
			return serr
		}
		if cerr := bak.Close(); cerr != nil {
			return cerr
		}
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	_ = tmp.Chmod(0o600)
	if _, err := tmp.Write(body); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func (s *Store) persistStateLocked() error {
	if s.filePath == "" {
		return nil
	}
	body, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomicWithBackup(s.filePath, body)
}
