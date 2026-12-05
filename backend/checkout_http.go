package main

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"time"
)

const checkoutSandboxProvider = "sandbox"

// The simulator can only grant access in an isolated local checkout store.
func (s *Server) checkoutSandbox(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	return err == nil && net.ParseIP(host).IsLoopback() &&
		envBool("ND_CHECKOUT_SANDBOX") &&
		filepath.Base(s.store.filePath) == "checkout-sandbox.json"
}

type checkoutOrderView struct {
	ID          string     `json:"id"`
	Devices     int        `json:"devices"`
	Amount      int64      `json:"amount"`
	Currency    string     `json:"currency"`
	Status      string     `json:"status"`
	ActiveUntil *time.Time `json:"activeUntil,omitempty"`
	Sandbox     bool       `json:"sandbox"`
}

func orderView(order checkoutOrder, now time.Time) checkoutOrderView {
	view := checkoutOrderView{
		ID: order.ID, Devices: order.Devices, Amount: order.Amount, Currency: order.Currency,
		Status: order.Status, Sandbox: order.Provider == checkoutSandboxProvider,
	}
	if view.Status == "awaiting_payment" && !now.Before(order.ExpiresAt) {
		view.Status = "expired"
	}
	if !order.ActiveUntil.IsZero() {
		view.ActiveUntil = &order.ActiveUntil
	}
	return view
}

func (s *Store) lookupCheckoutOrder(key, id string) (checkoutOrder, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id != "" {
		o := s.state.CheckoutOrders[id]
		if o == nil || o.AccountKey != key {
			return checkoutOrder{}, false
		}
		return *o, true
	}
	var latest checkoutOrder
	for _, o := range s.state.CheckoutOrders {
		if o.AccountKey == key && o.ExpiresAt.After(latest.ExpiresAt) {
			latest = *o
		}
	}
	return latest, latest.ID != ""
}

func (s *Server) handleCheckoutOrders(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	key := r.Header.Get("X-Account-Key")
	s.store.mu.Lock()
	known := key != "" && s.store.state.Accounts[key] != nil
	s.store.mu.Unlock()
	if !known {
		writeJSON(w, 401, map[string]string{"error": "account_required"})
		return
	}
	now := time.Now().UTC()
	id := r.PathValue("id")
	if r.Method == http.MethodGet {
		order, ok := s.store.lookupCheckoutOrder(key, id)
		if !ok {
			writeJSON(w, 404, map[string]string{"error": "order_not_found"})
			return
		}
		writeJSON(w, 200, orderView(order, now))
		return
	}
	if !s.checkoutSandbox(r) {
		writeJSON(w, 503, map[string]string{"error": "checkout_unavailable"})
		return
	}
	if id == "" {
		var request struct {
			Devices  int    `json:"devices"`
			Currency string `json:"currency"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 2048)
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			writeJSON(w, 400, map[string]string{"error": "invalid_request"})
			return
		}
		order, err := s.store.createCheckoutOrder(key, request.Devices, request.Currency, checkoutSandboxProvider, now)
		switch {
		case errors.Is(err, errCheckoutPending):
			writeJSON(w, 409, map[string]string{"error": "order_pending"})
		case errors.Is(err, errCheckoutQuote):
			writeJSON(w, 400, map[string]string{"error": "invalid_quote"})
		case err != nil:
			writeJSON(w, 503, map[string]string{"error": "order_unavailable"})
		default:
			writeJSON(w, 200, orderView(order, now))
		}
		return
	}
	order, ok := s.store.lookupCheckoutOrder(key, id)
	if !ok || order.Provider != checkoutSandboxProvider {
		writeJSON(w, 404, map[string]string{"error": "order_not_found"})
		return
	}
	ref := "test-" + order.ID
	if err := s.store.bindCheckoutReference(order.ID, ref); err != nil {
		writeJSON(w, 409, map[string]string{"error": "order_not_payable"})
		return
	}
	result, err := s.store.confirmCheckoutCharge(verifiedCheckoutCharge{
		OrderID: order.ID, Provider: checkoutSandboxProvider, Reference: ref, ChargeID: ref,
		Currency: order.Currency, Amount: order.Amount,
	}, now)
	if err != nil && !errors.Is(err, errCheckoutReview) {
		writeJSON(w, 503, map[string]string{"error": "activation_unavailable"})
		return
	}
	writeJSON(w, 200, orderView(result, now))
}
