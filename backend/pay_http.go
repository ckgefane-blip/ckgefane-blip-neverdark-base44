// pay_http.go — HTTP routes for the owner-confirmed payment system.
// Wire in main():
//
//	svc, _ := NewPayService("data/payments.json", yourEntitler)
//	go svc.RunExpiry(stop, time.Minute)
//	(&PayHTTP{Svc: svc, Account: yourAccountResolver, Admin: PaySecretAuth(os.Getenv("ADMIN_SECRET")), Prefix: "/v1"}).Register(mux)
package main

import (
	"crypto/subtle"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// PayAccountAuth returns the caller's Account Key (however your app already identifies it).
type PayAccountAuth func(r *http.Request) (accountKey string, ok bool)

// PayAdminAuth returns the owner's name for the audit log.
type PayAdminAuth func(r *http.Request) (actor string, ok bool)

// PaySecretAuth is the launch-day owner login: X-Admin-Secret header, constant-time compare,
// 10 failures per 10 minutes per IP locks that IP out. Serve it over HTTPS only.
// Replace with password + TOTP and a confirmer role (next step in the build order).
func PaySecretAuth(secret string) PayAdminAuth {
	var mu sync.Mutex
	fails := map[string][]time.Time{}
	return func(r *http.Request) (string, bool) {
		ip := clientIP(r)
		mu.Lock()
		cut := time.Now().Add(-10 * time.Minute)
		kept := []time.Time{}
		for _, t := range fails[ip] {
			if t.After(cut) {
				kept = append(kept, t)
			}
		}
		fails[ip] = kept
		blocked := len(kept) >= 10
		mu.Unlock()
		if blocked {
			return "", false
		}
		got := r.Header.Get("X-Admin-Secret")
		if secret != "" && subtle.ConstantTimeCompare([]byte(got), []byte(secret)) == 1 {
			return "owner", true
		}
		mu.Lock()
		fails[ip] = append(fails[ip], time.Now())
		mu.Unlock()
		return "", false
	}
}

type PayHTTP struct {
	Svc     *PayService
	Account PayAccountAuth
	Admin   PayAdminAuth
	Prefix  string // default "/v1"
}

func (h *PayHTTP) p() string {
	if h.Prefix == "" {
		return "/v1"
	}
	return h.Prefix
}

func (h *PayHTTP) Register(mux *http.ServeMux) {
	p := h.p()
	mux.HandleFunc(p+"/payment-card", h.paymentCard)
	mux.HandleFunc(p+"/orders", h.orders)
	mux.HandleFunc(p+"/orders/", h.orderByID)
	mux.HandleFunc(p+"/admin/claims", h.adminClaims)
	mux.HandleFunc(p+"/admin/orders/", h.adminOrder)
	mux.HandleFunc(p+"/admin/unmatched", h.adminUnmatched)
	mux.HandleFunc(p+"/admin/unmatched/", h.adminUnmatchedMatch)
	mux.HandleFunc(p+"/admin/settings", h.adminSettings)
	mux.HandleFunc(p+"/admin/notifications", h.adminFailedNotifications)
	mux.HandleFunc(p+"/admin/summary", h.adminSummary)
	mux.HandleFunc(p+"/admin/ledger.csv", h.adminLedgerCSV)
}

// ---------- helpers ----------

func payJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func payErr(w http.ResponseWriter, err error) {
	code, key := http.StatusInternalServerError, "server_error"
	switch {
	case errors.Is(err, ErrPayNotFound):
		code, key = 404, "not_found"
	case errors.Is(err, ErrPayBadState), errors.Is(err, ErrPayAlreadyExtend), errors.Is(err, ErrPayHashUsed), errors.Is(err, ErrPayMismatch), errors.Is(err, ErrIdemConflict), errors.Is(err, ErrRefundNeedsManual):
		code, key = 409, "conflict"
	case errors.Is(err, ErrAccountRevoked):
		code, key = 403, "account_revoked"
	case errors.Is(err, ErrPayWayOff), errors.Is(err, ErrPayNetworkNotSet), errors.Is(err, ErrPayCapReached), errors.Is(err, ErrPayNoSlot), errors.Is(err, ErrPayNoPrice):
		code, key = 409, "unavailable"
	case errors.Is(err, ErrPayTooManyOpen):
		code, key = 429, "too_many_open_orders"
	case errors.Is(err, ErrPayBadPlan), errors.Is(err, ErrPayBadNetwork), errors.Is(err, ErrPayBadNote),
		errors.Is(err, ErrPayBadAmount), errors.Is(err, ErrPayNeedReason), errors.Is(err, ErrPayUnderpaid),
		errors.Is(err, ErrPayTooEarly), errors.Is(err, ErrPayBadSettings),
		errors.Is(err, ErrPricePeriodNotSold), errors.Is(err, ErrPriceWayNotSold), errors.Is(err, ErrPriceTierNotSold):
		code, key = 400, "bad_request"
	}
	msg := err.Error()
	if code == 500 {
		msg = "internal error" // never leak internals
	}
	payJSON(w, code, map[string]string{"error": key, "message": msg})
}

func payBody(w http.ResponseWriter, r *http.Request, v interface{}) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		payJSON(w, 400, map[string]string{"error": "bad_json", "message": "invalid request body"})
		return false
	}
	return true
}

func (h *PayHTTP) acct(w http.ResponseWriter, r *http.Request) (string, bool) {
	k, ok := h.Account(r)
	if !ok || k == "" {
		payJSON(w, 401, map[string]string{"error": "unauthorized"})
		return "", false
	}
	return k, true
}

func (h *PayHTTP) admin(w http.ResponseWriter, r *http.Request) (string, bool) {
	a, ok := h.Admin(r)
	if !ok {
		payJSON(w, 401, map[string]string{"error": "unauthorized"})
		return "", false
	}
	return a, true
}

func (h *PayHTTP) rest(r *http.Request, base string) []string {
	t := strings.TrimPrefix(r.URL.Path, h.p()+base)
	t = strings.Trim(t, "/")
	if t == "" {
		return nil
	}
	return strings.Split(t, "/")
}

// ---------- customer routes ----------

// GET /payment-card?plan=1m&way=usdt  -> price and which ways are on (no order created)
func (h *PayHTTP) paymentCard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		payJSON(w, 405, map[string]string{"error": "method"})
		return
	}
	if _, ok := h.acct(w, r); !ok {
		return
	}
	st := h.Svc.Settings()
	out := map[string]interface{}{}
	ways := map[string]interface{}{}
	networks := map[string][]string{}
	// One server-side table for every channel: SBP only, one month only, and
	// nothing is offered until real receiving details are configured.
	sbpOn := st.WaysOn[priceWay] && sbpDetailsReady(st.Details[priceWay])
	if sbpOn {
		prices := map[string]string{}
		if v, ok := priceTierMinor(1); ok {
			prices[pricePlan] = PayFormat(priceWay, v)
		}
		ways[priceWay] = map[string]interface{}{"currency": priceCurrency, "prices": prices}
	}
	tierPrices := map[string]map[string]map[string]string{}
	if sbpOn {
		for _, t := range priceTiers {
			tierPrices[fmt.Sprintf("%d", t.Devices)] = map[string]map[string]string{
				pricePlan: {priceWay: PayFormat(priceWay, t.Minor)},
			}
		}
	}
	out["ways"] = ways
	out["networks"] = networks
	out["tierPrices"] = tierPrices
	out["tiers"] = checkoutCatalog
	out["minorUnitDigits"] = map[string]int{priceCurrency: 2}
	out["version"] = checkoutPriceVersion
	out["notice"] = payNotice
	payJSON(w, 200, out)
}

// POST /orders {plan, way, network, devices?}   GET /orders -> my last 10 orders
func (h *PayHTTP) orders(w http.ResponseWriter, r *http.Request) {
	acct, ok := h.acct(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodPost:
		var in struct {
			Plan    string `json:"plan"`
			Way     string `json:"way"`
			Network string `json:"network"`
			Devices int    `json:"devices"`
		}
		if !payBody(w, r, &in) {
			return
		}
		if err := validateNewOrder(in.Plan, in.Way, in.Devices); err != nil {
			payErr(w, err)
			return
		}
		idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
		o, reused, err := h.Svc.CreateOrderWithIdempotency(acct, in.Plan, in.Way, in.Network, in.Devices, idemKey)
		if err != nil {
			payErr(w, err)
			return
		}
		status := 201
		if reused {
			status = 200
		}
		payJSON(w, status, h.Svc.View(o))
	case http.MethodGet:
		list := []PayOrderView{}
		for _, o := range h.Svc.ListForAccount(acct) {
			list = append(list, h.Svc.View(o))
		}
		payJSON(w, 200, list)
	default:
		payJSON(w, 405, map[string]string{"error": "method"})
	}
}

// GET /orders/{id} (poll every 5 s) · POST /orders/{id}/claim {note} · /extend · /void
func (h *PayHTTP) orderByID(w http.ResponseWriter, r *http.Request) {
	acct, ok := h.acct(w, r)
	if !ok {
		return
	}
	parts := h.rest(r, "/orders/")
	if len(parts) == 0 {
		payJSON(w, 404, map[string]string{"error": "not_found"})
		return
	}
	id := parts[0]
	if len(parts) == 1 && r.Method == http.MethodGet {
		o, err := h.Svc.Get(id, acct)
		if err != nil {
			payErr(w, err)
			return
		}
		payJSON(w, 200, h.Svc.View(o))
		return
	}
	if len(parts) == 2 && r.Method == http.MethodPost {
		var o PayOrder
		var err error
		switch parts[1] {
		case "claim":
			var in struct{ Note string }
			if !payBody(w, r, &in) {
				return
			}
			o, err = h.Svc.Claim(id, acct, in.Note)
		case "extend":
			o, err = h.Svc.Extend(id, acct)
		case "void":
			o, err = h.Svc.Void(id, acct)
		default:
			payJSON(w, 404, map[string]string{"error": "not_found"})
			return
		}
		if err != nil {
			payErr(w, err)
			return
		}
		payJSON(w, 200, h.Svc.View(o))
		return
	}
	payJSON(w, 405, map[string]string{"error": "method"})
}

// ---------- owner routes ----------

type payAdminView struct {
	PayOrderView
	AccountLast4  string     `json:"accountLast4"`
	ClaimNote     string     `json:"claimNote"`
	ClaimedAt     *time.Time `json:"claimedAt,omitempty"`
	WhatToLook    string     `json:"whatToLook"`
	LateClaim     bool       `json:"lateClaim"`
	Ambiguous     bool       `json:"ambiguous"`
	LinkedUnID    string     `json:"linkedUnmatchedId,omitempty"`
	ReceivedMinor int64      `json:"receivedMinor"`
	AgeSeconds    int64      `json:"ageSeconds"`
}

func (h *PayHTTP) adminView(o PayOrder) payAdminView {
	age := int64(0)
	if o.ClaimedAt != nil {
		age = int64(time.Since(*o.ClaimedAt).Seconds())
	}
	return payAdminView{
		PayOrderView: h.Svc.View(o), AccountLast4: payLast4(o.AccountKey), ClaimNote: o.ClaimNote,
		ClaimedAt: o.ClaimedAt, WhatToLook: PayWhatToLook(o),
		LateClaim: o.LateClaim, Ambiguous: o.Ambiguous, LinkedUnID: o.LinkedUnID,
		ReceivedMinor: o.ReceivedMinor, AgeSeconds: age,
	}
}

// GET /admin/claims  -> pending claims, oldest first
func (h *PayHTTP) adminClaims(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r); !ok {
		return
	}
	out := []payAdminView{}
	for _, o := range h.Svc.Pending() {
		out = append(out, h.adminView(o))
	}
	payJSON(w, 200, map[string]interface{}{"claims": out})
}

// GET /admin/orders/{id} · POST /admin/orders/{id}/confirm|confirm-partial|reject|refund
func (h *PayHTTP) adminOrder(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.admin(w, r)
	if !ok {
		return
	}
	parts := h.rest(r, "/admin/orders/")
	if len(parts) == 0 {
		payJSON(w, 404, map[string]string{"error": "not_found"})
		return
	}
	id := parts[0]
	if len(parts) == 1 && r.Method == http.MethodGet {
		o, err := h.Svc.GetAdmin(id)
		if err != nil {
			payErr(w, err)
			return
		}
		payJSON(w, 200, h.adminView(o))
		return
	}
	if len(parts) != 2 || r.Method != http.MethodPost {
		payJSON(w, 405, map[string]string{"error": "method"})
		return
	}
	var o PayOrder
	var err error
	switch parts[1] {
	case "confirm": // body optional: {"receivedMinor": n}
		var in struct{ ReceivedMinor int64 }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in)
		o, err = h.Svc.Confirm(id, actor, in.ReceivedMinor)
	case "confirm-partial":
		var in struct {
			ReceivedMinor int64
			CreditDays    bool
		}
		if !payBody(w, r, &in) {
			return
		}
		o, err = h.Svc.ConfirmPartial(id, actor, in.ReceivedMinor, in.CreditDays)
	case "reject":
		var in struct{ Reason string }
		if !payBody(w, r, &in) {
			return
		}
		o, err = h.Svc.Reject(id, actor, in.Reason)
	case "refund":
		// One reviewed refund flow: an unreviewed refund is no longer reachable
		// over HTTP.
		payJSON(w, http.StatusGone, map[string]string{
			"error":   "refund_review_required",
			"message": "use refund-review with a reason, an external reference and externalConfirmed",
		})
		return
	case "refund-review":
		var in struct {
			Reason            string `json:"reason"`
			ExternalRef       string `json:"externalRef"`
			Decision          string `json:"decision"`
			ExternalConfirmed bool   `json:"externalConfirmed"`
		}
		if !payBody(w, r, &in) {
			return
		}
		o, err = h.Svc.RefundReview(id, actor, in.Reason, in.ExternalRef, in.Decision, in.ExternalConfirmed)
	default:
		payJSON(w, 404, map[string]string{"error": "not_found"})
		return
	}
	if err != nil {
		payErr(w, err)
		return
	}
	payJSON(w, 200, h.adminView(o))
}

// GET /admin/unmatched · POST /admin/unmatched {way, amountMinor, receivedAt, reference}
func (h *PayHTTP) adminUnmatched(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.admin(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		payJSON(w, 200, map[string]interface{}{"unmatched": h.Svc.ListUnmatched()})
		return
	}
	if r.Method != http.MethodPost {
		payJSON(w, 405, map[string]string{"error": "method"})
		return
	}
	var in struct {
		Way         string
		AmountMinor int64
		ReceivedAt  time.Time
		Reference   string
	}
	if !payBody(w, r, &in) {
		return
	}
	if in.ReceivedAt.IsZero() {
		in.ReceivedAt = time.Now()
	}
	u, cands, err := h.Svc.AddUnmatched(actor, in.Way, in.AmountMinor, in.ReceivedAt, in.Reference)
	if err != nil {
		payErr(w, err)
		return
	}
	views := []payAdminView{}
	for _, c := range cands {
		views = append(views, h.adminView(c))
	}
	payJSON(w, 201, map[string]interface{}{"unmatched": u, "candidates": views})
}

// POST /admin/unmatched/{id}/match {orderId}
func (h *PayHTTP) adminUnmatchedMatch(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.admin(w, r)
	if !ok {
		return
	}
	parts := h.rest(r, "/admin/unmatched/")
	if len(parts) != 2 || parts[1] != "match" || r.Method != http.MethodPost {
		payJSON(w, 404, map[string]string{"error": "not_found"})
		return
	}
	var in struct{ OrderID string }
	if !payBody(w, r, &in) {
		return
	}
	o, err := h.Svc.MatchUnmatched(actor, parts[0], in.OrderID)
	if err != nil {
		payErr(w, err)
		return
	}
	payJSON(w, 200, h.adminView(o))
}

// GET /admin/notifications -> notifications that never reached the customer or
// the owner, so the console can alert on them.
func (h *PayHTTP) adminFailedNotifications(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		payJSON(w, 405, map[string]string{"error": "method"})
		return
	}
	failed := h.Svc.FailedNotifications()
	payJSON(w, 200, map[string]any{"count": len(failed), "failed": failed})
}

// GET /admin/settings · PUT /admin/settings (full replacement of prices, ways, caps, details, window)
func (h *PayHTTP) adminSettings(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.admin(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		payJSON(w, 200, h.Svc.Settings())
	case http.MethodPut:
		var in PaySettings
		if !payBody(w, r, &in) {
			return
		}
		err := h.Svc.UpdateSettings(actor, func(c *PaySettings) {
			c.Prices, c.WaysOn, c.DailyCapOrders, c.Details = in.Prices, in.WaysOn, in.DailyCapOrders, in.Details
			if in.TierPrices != nil {
				copied := make(map[int]map[string]map[string]int64, len(in.TierPrices))
				for dev, byPlan := range in.TierPrices {
					pm := make(map[string]map[string]int64, len(byPlan))
					for plan, byWay := range byPlan {
						wm := make(map[string]int64, len(byWay))
						for way, val := range byWay {
							wm[way] = val
						}
						pm[plan] = wm
					}
					copied[dev] = pm
				}
				c.TierPrices = copied
			}
			if in.WindowMin > 0 {
				c.WindowMin = in.WindowMin
			}
			if in.ExtendMin >= 0 {
				c.ExtendMin = in.ExtendMin
			}
			if in.ClaimedHoldHours > 0 {
				c.ClaimedHoldHours = in.ClaimedHoldHours
			}
			if in.TZ != "" {
				c.TZ = in.TZ
			}
		})
		if err != nil {
			payErr(w, err)
			return
		}
		payJSON(w, 200, h.Svc.Settings())
	default:
		payJSON(w, 405, map[string]string{"error": "method"})
	}
}

// GET /admin/summary?date=2026-12-02  (default: today)
func (h *PayHTTP) adminSummary(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r); !ok {
		return
	}
	day := time.Now()
	if d := r.URL.Query().Get("date"); d != "" {
		t, err := time.Parse("2006-01-02", d)
		if err != nil {
			payErr(w, ErrPayBadAmount)
			return
		}
		day = t
	}
	payJSON(w, 200, h.Svc.Summary(day))
}

// GET /admin/ledger.csv
func (h *PayHTTP) adminLedgerCSV(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r); !ok {
		return
	}
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", `attachment; filename="ledger.csv"`)
	cw := csv.NewWriter(w)
	cw.Write([]string{"date", "code", "kind", "way", "currency", "amount", "usd", "fee", "reference", "account_last4", "provider", "by"})
	for _, x := range h.Svc.LedgerRows() {
		cw.Write([]string{
			x.CreatedAt.Format(time.RFC3339), x.Code, x.Kind, x.Way, x.Currency,
			PayFormat(x.Way, x.ReceivedMinor), fmt.Sprintf("%.2f", float64(x.USDCents)/100),
			PayFormat(x.Way, x.FeeMinor), x.Reference, x.AccountLast4, x.Provider, x.CreatedBy,
		})
	}
	cw.Flush()
}
