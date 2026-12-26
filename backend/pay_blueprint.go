package main

// pay_blueprint.go — Payment System Blueprint v1.2 layer (2026-12-17).
// Implements blueprint sections 4, 6 (adapter interface), 8, 9.4, 10, 12,
// 13, 14.3 on top of the existing backend. Binding owner constraints that
// override the blueprint where they clash:
//   - Telegram Stars PAUSED (never offered, no XTR path here).
//   - Every provider flag defaults OFF; master PAYMENTS_V2_ENABLED off.
//   - Verified payment only marks an order PAID_ELIGIBLE for the existing
//     manual activation workflow. Nothing here grants access automatically;
//     entitlement/device-limit code is untouched.
//   - No secrets in code/logs; env vars only. No live calls in tests.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---- catalogue (blueprint 4.1/4.2) ----

var bpDevices = []int{1, 3, 5, 10}

var bpRUBMinor = map[int]int64{1: 14999, 3: 35999, 5: 52499, 10: 89999}

// bpPriceMinor returns the locked price in minor units. RUB is the SOT
// catalogue; USD/NGN/USDT prices are owner-fill (blueprint 4.2) and come
// from env PAY_PRICE_<CUR>_<DEVICES> as a decimal string, e.g. "4.99".
// Absent price => currency not sellable.
func bpPriceMinor(currency string, devices int) (int64, bool) {
	if currency == "RUB" {
		v, ok := bpRUBMinor[devices]
		return v, ok
	}
	raw := strings.TrimSpace(os.Getenv(fmt.Sprintf("PAY_PRICE_%s_%d", currency, devices)))
	if raw == "" {
		return 0, false
	}
	return bpParseDecimalMinor(raw, bpScale(currency))
}

func bpScale(currency string) int {
	if currency == "USDT" {
		return 6
	}
	return 2
}

func bpParseDecimalMinor(raw string, scale int) (int64, bool) {
	parts := strings.Split(raw, ".")
	if len(parts) > 2 {
		return 0, false
	}
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || whole < 0 {
		return 0, false
	}
	frac := ""
	if len(parts) == 2 {
		frac = parts[1]
	}
	if len(frac) > scale {
		return 0, false
	}
	frac += strings.Repeat("0", scale-len(frac))
	var f int64
	if frac != "" {
		f, err = strconv.ParseInt(frac, 10, 64)
		if err != nil {
			return 0, false
		}
	}
	v := whole*int64(math.Pow10(scale)) + f
	return v, v > 0
}

func bpFormatMinor(minor int64, scale int) string {
	p := int64(math.Pow10(scale))
	return fmt.Sprintf("%d.%0*d", minor/p, scale, minor%p)
}

// bpPlanChangeDays implements blueprint 4.3 plan-change maths using the RUB
// column. Returns total days from now on the new plan (remaining converted
// plus the new 30-day period), rounded to the nearest minute.
func bpPlanChangeDays(oldDevices, newDevices int, remainingDays float64) (float64, error) {
	return bpPlanChangeDaysWithDuration(oldDevices, newDevices, remainingDays, 30)
}

func bpPlanChangeDaysWithDuration(oldDevices, newDevices int, remainingDays float64, durationDays int) (float64, error) {
	oldP, ok1 := bpRUBMinor[oldDevices]
	newP, ok2 := bpRUBMinor[newDevices]
	if !ok1 || !ok2 || remainingDays < 0 || durationDays <= 0 {
		return 0, errors.New("unknown plan")
	}
	total := remainingDays*float64(oldP)/float64(newP) + float64(durationDays)
	return math.Round(total*24*60) / (24 * 60), nil
}

// ---- switches (blueprint 14.3) ----

type bpConfig struct {
	MasterEnabled       bool
	TelegramLinkEnabled bool
	OrderTTL            time.Duration
}

func bpLoadConfig() bpConfig {
	ttl := 60
	if v, err := strconv.Atoi(os.Getenv("PAY_ORDER_TTL_MINUTES")); err == nil && v > 0 {
		ttl = v
	}
	return bpConfig{
		MasterEnabled:       envBool("PAYMENTS_V2_ENABLED"),
		TelegramLinkEnabled: envBool("TELEGRAM_LINK_ENABLED"),
		OrderTTL:            time.Duration(ttl) * time.Minute,
	}
}

// bpMethodEnabled: every provider flag defaults OFF.
func bpMethodEnabled(method string) bool {
	switch method {
	case "card", "sbp":
		return envBool("LAVA_ENABLED")
	case "bybit_uid":
		return envBool("BYBIT_ENABLED")
	case "cryptobot":
		return envBool("CRYPTOBOT_ENABLED")
	case "ngn_card", "ngn_transfer":
		return envBool("NGN_PROVIDER_ENABLED")
	}
	return false // stars and anything unknown: paused/never
}

func bpCurrencyMethods(currency string) []string {
	switch currency {
	case "RUB":
		return []string{"card", "sbp"}
	case "USD":
		return []string{"card"}
	case "NGN":
		return []string{"ngn_card", "ngn_transfer"}
	case "USDT":
		return []string{"bybit_uid", "cryptobot"}
	}
	return nil
}

// ---- provider adapter interface (blueprint 6) ----

type bpCheckout struct {
	Type        string `json:"type"` // url | crypto_uid | instructions
	URL         string `json:"url,omitempty"`
	Coin        string `json:"coin,omitempty"`
	ToUID       string `json:"to_uid,omitempty"`
	Amount      string `json:"amount,omitempty"`
	NetworkNote string `json:"network_note,omitempty"`
	ProviderRef string `json:"-"`
}

type bpEvent struct {
	EventID     string
	ProviderRef string
	OrderID     string
	Status      string // pending|paid|failed|expired|refunded
	AmountMinor int64
	Currency    string
}

type bpProvider interface {
	ID() string
	CreateCheckout(ctx context.Context, o *bpOrder) (bpCheckout, error)
	VerifyWebhook(headers http.Header, raw []byte) (bpEvent, error)
	FetchStatus(ctx context.Context, providerRef string) (bpEvent, error)
}

// httpProvider is the shared lava.top / CryptoBot style adapter. Endpoint
// shapes are VERIFY items in the blueprint (18.2); base URL and paths are
// env-configurable and the adapter is inert until its flag + key are set.
type bpHTTPProvider struct {
	id         string
	baseURL    string
	apiKey     string
	webhookKey string
	client     *http.Client
}

func (p *bpHTTPProvider) ID() string { return p.id }

func (p *bpHTTPProvider) CreateCheckout(ctx context.Context, o *bpOrder) (bpCheckout, error) {
	if p.baseURL == "" || p.apiKey == "" {
		return bpCheckout{}, errors.New("provider not configured")
	}
	body, _ := json.Marshal(map[string]any{
		"amount": bpFormatMinor(o.AmountMinor, bpScale(o.Currency)), "currency": o.Currency,
		"client_reference": o.ID, "description": "NEVERDARK VPN subscription",
		"return_url": o.ReturnURL,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.baseURL, "/")+"/invoices", bytes.NewReader(body))
	if err != nil {
		return bpCheckout{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Api-Key", p.apiKey)
	resp, err := p.client.Do(req)
	if err != nil {
		return bpCheckout{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return bpCheckout{}, fmt.Errorf("provider checkout failed: status %d", resp.StatusCode)
	}
	var out struct {
		URL string `json:"url"`
		ID  string `json:"id"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil || out.URL == "" {
		return bpCheckout{}, errors.New("provider checkout: bad response")
	}
	return bpCheckout{Type: "url", URL: out.URL, ProviderRef: out.ID}, nil
}

// VerifyWebhook: lava.top = shared secret header/Basic (blueprint 6.1);
// CryptoBot = HMAC-SHA256 keyed by SHA256(token) (VERIFY, 18.2 #4).
func (p *bpHTTPProvider) VerifyWebhook(headers http.Header, raw []byte) (bpEvent, error) {
	if p.webhookKey == "" {
		return bpEvent{}, errors.New("webhook secret not configured")
	}
	if p.id == "cryptobot" {
		key := sha256.Sum256([]byte(p.webhookKey))
		mac := hmac.New(sha256.New, key[:])
		mac.Write(raw)
		want := hex.EncodeToString(mac.Sum(nil))
		got := strings.ToLower(strings.TrimSpace(headers.Get("crypto-pay-api-signature")))
		if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
			return bpEvent{}, errors.New("invalid signature")
		}
	} else {
		got := headers.Get("X-Api-Key")
		if got == "" {
			if _, pass, ok := (&http.Request{Header: headers}).BasicAuth(); ok {
				got = pass
			}
		}
		if subtle.ConstantTimeCompare([]byte(got), []byte(p.webhookKey)) != 1 {
			return bpEvent{}, errors.New("invalid signature")
		}
	}
	var payload struct {
		EventID     string `json:"event_id"`
		ID          string `json:"id"`
		ProviderRef string `json:"provider_ref"`
		InvoiceID   string `json:"invoice_id"`
		OrderID     string `json:"client_reference"`
		Status      string `json:"status"`
		Amount      string `json:"amount"`
		Currency    string `json:"currency"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return bpEvent{}, errors.New("bad webhook body")
	}
	ev := bpEvent{EventID: firstNonEmpty(payload.EventID, payload.ID),
		ProviderRef: firstNonEmpty(payload.ProviderRef, payload.InvoiceID),
		OrderID:     payload.OrderID, Status: bpNormStatus(payload.Status), Currency: strings.ToUpper(payload.Currency)}
	if payload.Amount != "" && ev.Currency != "" {
		v, ok := bpParseDecimalMinor(payload.Amount, bpScale(ev.Currency))
		if !ok {
			return bpEvent{}, errors.New("bad webhook amount")
		}
		ev.AmountMinor = v
	}
	if ev.EventID == "" {
		ev.EventID = hex.EncodeToString(sha256sum(raw))
	}
	return ev, nil
}

func sha256sum(b []byte) []byte { s := sha256.Sum256(b); return s[:] }

func (p *bpHTTPProvider) FetchStatus(ctx context.Context, providerRef string) (bpEvent, error) {
	if p.baseURL == "" || p.apiKey == "" {
		return bpEvent{}, errors.New("provider not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		strings.TrimRight(p.baseURL, "/")+"/invoices/"+providerRef, nil)
	if err != nil {
		return bpEvent{}, err
	}
	req.Header.Set("X-Api-Key", p.apiKey)
	resp, err := p.client.Do(req)
	if err != nil {
		return bpEvent{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return bpEvent{}, fmt.Errorf("provider status failed: status %d", resp.StatusCode)
	}
	var out struct {
		Status   string `json:"status"`
		Amount   string `json:"amount"`
		Currency string `json:"currency"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return bpEvent{}, err
	}
	ev := bpEvent{ProviderRef: providerRef, Status: bpNormStatus(out.Status), Currency: strings.ToUpper(out.Currency)}
	if out.Amount != "" && ev.Currency != "" {
		ev.AmountMinor, _ = bpParseDecimalMinor(out.Amount, bpScale(ev.Currency))
	}
	return ev, nil
}

func bpNormStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "paid", "success", "succeeded", "completed":
		return "paid"
	case "failed", "declined", "cancelled", "canceled":
		return "failed"
	case "expired":
		return "expired"
	case "refunded":
		return "refunded"
	}
	return "pending"
}

func bpProvidersFromEnv() map[string]bpProvider {
	client := &http.Client{Timeout: 15 * time.Second}
	return map[string]bpProvider{
		"lava_top": &bpHTTPProvider{id: "lava_top", baseURL: os.Getenv("LAVA_BASE_URL"),
			apiKey: os.Getenv("LAVA_API_KEY"), webhookKey: os.Getenv("LAVA_WEBHOOK_SECRET"), client: client},
		"cryptobot": &bpHTTPProvider{id: "cryptobot", baseURL: os.Getenv("CRYPTOBOT_BASE_URL"),
			apiKey: os.Getenv("CRYPTOBOT_TOKEN"), webhookKey: os.Getenv("CRYPTOBOT_TOKEN"), client: client},
		"ngn_provider": &bpHTTPProvider{id: "ngn_provider", baseURL: os.Getenv("NGN_PROVIDER_BASE_URL"),
			apiKey: os.Getenv("NGN_PROVIDER_API_KEY"), webhookKey: os.Getenv("NGN_PROVIDER_WEBHOOK_SECRET"), client: client},
	}
}

func bpProviderForMethod(method string) string {
	switch method {
	case "card", "sbp":
		return "lava_top"
	case "bybit_uid":
		return "bybit_uid"
	case "cryptobot":
		return "cryptobot"
	case "ngn_card", "ngn_transfer":
		return "ngn_provider"
	}
	return ""
}

// ---- order store (blueprint 7, JSON file like existing pay store) ----

const (
	bpAwaiting    = "AWAITING_PAYMENT"
	bpPaidElig    = "PAID_ELIGIBLE" // blueprint PAID; manual activation still required
	bpNeedsReview = "NEEDS_REVIEW"
	bpExpired     = "EXPIRED"
	bpCancelled   = "CANCELLED"
	bpFailed      = "FAILED"
	bpFulfilled   = "FULFILLED"
	bpRefunded    = "REFUNDED"
)

type bpGrantResult struct {
	OrderID          string     `json:"order_id"`
	PlanCode         string     `json:"plan_code"`
	DeviceLimit      int        `json:"device_limit"`
	PreviousExpiry   time.Time  `json:"previous_expiry"`
	ExpiresAt        time.Time  `json:"expires_at"`
	GrandfatherUntil *time.Time `json:"grandfather_until,omitempty"`
	GrantedAt        time.Time  `json:"granted_at"`
}

func bpPlanCodeForDevices(devices int) string {
	switch {
	case devices <= 1:
		return "SOLO"
	case devices <= 3:
		return "PLUS"
	case devices <= 5:
		return "FAMILY"
	default:
		return "MAX"
	}
}

type bpOrder struct {
	ID             string         `json:"id"`
	Code           string         `json:"code"`
	AccountRef     string         `json:"account_ref"`
	Devices        int            `json:"devices"`
	PeriodDays     int            `json:"period_days"`
	Currency       string         `json:"currency"`
	AmountMinor    int64          `json:"amount_minor"`
	Method         string         `json:"method"`
	Provider       string         `json:"provider"`
	ProviderRef    string         `json:"provider_ref,omitempty"`
	Client         string         `json:"client"`
	State          string         `json:"state"`
	SenderUID      string         `json:"sender_uid,omitempty"`
	TxID           string         `json:"tx_id,omitempty"`
	Note           string         `json:"note,omitempty"`
	IdempotencyKey string         `json:"idempotency_key"`
	ReturnURL      string         `json:"return_url,omitempty"`
	Checkout       bpCheckout     `json:"checkout"`
	Grant          *bpGrantResult `json:"grant,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
	ExpiresAt      time.Time      `json:"expires_at"`
	PaidAt         *time.Time     `json:"paid_at,omitempty"`
	FulfilledAt    *time.Time     `json:"fulfilled_at,omitempty"`
}

type bpAudit struct {
	At      time.Time `json:"at"`
	Actor   string    `json:"actor"`
	OrderID string    `json:"order_id,omitempty"`
	Action  string    `json:"action"`
	From    string    `json:"from,omitempty"`
	To      string    `json:"to,omitempty"`
	Reason  string    `json:"reason,omitempty"`
}

type bpLink struct {
	Code       string    `json:"code"`
	AccountRef string    `json:"account_ref"`
	TelegramID int64     `json:"telegram_id,omitempty"`
	ExpiresAt  time.Time `json:"expires_at"`
	Used       bool      `json:"used"`
}

type bpState struct {
	Orders  map[string]*bpOrder `json:"orders"`
	Events  map[string]string   `json:"events"`   // provider|event_id -> body hash
	TxOwner map[string]string   `json:"tx_owner"` // crypto tx id -> order id (dedupe)
	Links   map[string]*bpLink  `json:"links"`
	Audit   []bpAudit           `json:"audit"`
	Invalid int                 `json:"invalid_signatures"`
}

type bpOrderLock struct {
	mu   sync.Mutex
	refs int
}

type bpService struct {
	mu         sync.Mutex
	orderLocks map[string]*bpOrderLock
	path       string
	cfg        bpConfig
	providers  map[string]bpProvider
	state      *bpState
	now        func() time.Time
	// ManualActivator is the existing manual activation workflow hook,
	// wired in Server.bp() to Server.bpManualActivate (same order ID).
	// Nil only if PayService unavailable: accept then fails closed.
	ManualActivator func(o *bpOrder, actor string) error
	Alert           func(kind, orderCode string)
	rates           map[string][]time.Time
}

func (s *bpService) lockOrder(orderID string) func() {
	s.mu.Lock()
	if s.orderLocks == nil {
		s.orderLocks = make(map[string]*bpOrderLock)
	}
	entry, ok := s.orderLocks[orderID]
	if !ok {
		entry = &bpOrderLock{}
		s.orderLocks[orderID] = entry
	}
	entry.refs++
	s.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		s.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(s.orderLocks, orderID)
		}
		s.mu.Unlock()
	}
}

func newBPService(path string) (*bpService, error) {
	s := &bpService{path: path, cfg: bpLoadConfig(), providers: bpProvidersFromEnv(),
		now: time.Now, rates: map[string][]time.Time{},
		state: &bpState{Orders: map[string]*bpOrder{}, Events: map[string]string{}, Links: map[string]*bpLink{}, TxOwner: map[string]string{}}}
	if path != "" {
		if b, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(b, s.state)
			if s.state.Orders == nil {
				s.state.Orders = map[string]*bpOrder{}
			}
			if s.state.Events == nil {
				s.state.Events = map[string]string{}
			}
			if s.state.Links == nil {
				s.state.Links = map[string]*bpLink{}
			}
			if s.state.TxOwner == nil {
				s.state.TxOwner = map[string]string{}
			}
		}
	}
	return s, nil
}

func (s *bpService) saveLocked() error {
	if s.path == "" {
		return nil
	}
	b, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomicWithBackup(s.path, b)
}

func (s *bpService) auditLocked(actor string, o *bpOrder, action, from, to, reason string) {
	id := ""
	if o != nil {
		id = o.ID
	}
	s.state.Audit = append(s.state.Audit, bpAudit{At: s.now().UTC(), Actor: actor, OrderID: id,
		Action: action, From: from, To: to, Reason: reason})
}

func bpRandomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *bpService) rateOK(key string, limit int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	cut := now.Add(-time.Minute)
	kept := s.rates[key][:0]
	for _, t := range s.rates[key] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= limit {
		s.rates[key] = kept
		return false
	}
	s.rates[key] = append(kept, now)
	return true
}

// CreateOrder: blueprint 10. Idempotent per Idempotency-Key + account.
func (s *bpService) CreateOrder(ctx context.Context, accountRef string, devices int, currency, method, client, idemKey, returnURL string) (*bpOrder, int, error) {
	if !s.cfg.MasterEnabled {
		return nil, http.StatusServiceUnavailable, errors.New("METHOD_DISABLED")
	}
	currency = strings.ToUpper(strings.TrimSpace(currency))
	method = strings.ToLower(strings.TrimSpace(method))
	if accountRef == "" || idemKey == "" || client == "" {
		return nil, http.StatusBadRequest, errors.New("INVALID_REQUEST")
	}
	amount, ok := bpPriceMinor(currency, devices)
	if !ok {
		return nil, http.StatusUnprocessableEntity, errors.New("METHOD_DISABLED")
	}
	valid := false
	for _, m := range bpCurrencyMethods(currency) {
		if m == method {
			valid = true
		}
	}
	if !valid || !bpMethodEnabled(method) {
		return nil, http.StatusUnprocessableEntity, errors.New("METHOD_DISABLED")
	}
	s.mu.Lock()
	for _, o := range s.state.Orders {
		if o.IdempotencyKey == idemKey && o.AccountRef == accountRef {
			cp := *o
			s.mu.Unlock()
			return &cp, http.StatusOK, nil
		}
	}
	now := s.now().UTC()
	o := &bpOrder{
		ID: bpRandomHex(16), Code: strings.ToUpper(bpRandomHex(2) + "-" + bpRandomHex(2)),
		AccountRef: accountRef, Devices: devices, PeriodDays: 30, Currency: currency,
		AmountMinor: amount, Method: method, Provider: bpProviderForMethod(method),
		Client: client, State: bpAwaiting, IdempotencyKey: idemKey, ReturnURL: returnURL,
		CreatedAt: now, ExpiresAt: now.Add(s.cfg.OrderTTL),
	}
	if method == "bybit_uid" {
		o.Checkout = bpCheckout{Type: "crypto_uid", Coin: "USDT", ToUID: os.Getenv("BYBIT_RECEIVING_UID"),
			Amount: bpFormatMinor(amount, 6), NetworkNote: "Bybit internal transfer"}
		s.state.Orders[o.ID] = o
		s.auditLocked("system", o, "create", "", bpAwaiting, method)
		err := s.saveLocked()
		cp := *o
		s.mu.Unlock()
		if err != nil {
			return nil, http.StatusInternalServerError, err
		}
		return &cp, http.StatusCreated, nil
	}
	s.mu.Unlock()
	prov := s.providers[o.Provider]
	if prov == nil {
		return nil, http.StatusServiceUnavailable, errors.New("PROVIDER_UNAVAILABLE")
	}
	co, err := prov.CreateCheckout(ctx, o)
	if err != nil {
		return nil, http.StatusServiceUnavailable, errors.New("PROVIDER_UNAVAILABLE")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	o.Checkout = co
	o.ProviderRef = co.ProviderRef
	s.state.Orders[o.ID] = o
	s.auditLocked("system", o, "create", "", bpAwaiting, method)
	if err := s.saveLocked(); err != nil {
		return nil, http.StatusInternalServerError, err
	}
	cp := *o
	return &cp, http.StatusCreated, nil
}

// ApplyEvent: blueprint 9.4 worker step. Verified paid => PAID_ELIGIBLE only.
func (s *bpService) ApplyEvent(provider string, ev bpEvent) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var o *bpOrder
	for _, cand := range s.state.Orders {
		if (ev.OrderID != "" && cand.ID == ev.OrderID) ||
			(ev.ProviderRef != "" && cand.ProviderRef == ev.ProviderRef && cand.Provider == provider) {
			o = cand
			break
		}
	}
	if o == nil {
		s.auditLocked("system", nil, "webhook_unknown_order", "", bpNeedsReview, provider)
		_ = s.saveLocked()
		if s.Alert != nil {
			s.Alert("needs_review", "")
		}
		return bpNeedsReview
	}
	if o.State == bpPaidElig || o.State == bpFulfilled || o.State == bpRefunded {
		return o.State // idempotent
	}
	now := s.now().UTC()
	from := o.State
	switch ev.Status {
	case "paid":
		if ev.Currency != o.Currency || ev.AmountMinor != o.AmountMinor {
			o.State = bpNeedsReview
			o.Note = "amount or currency mismatch"
		} else if o.State == bpExpired || now.After(o.ExpiresAt) {
			o.State = bpNeedsReview
			o.Note = "late payment"
		} else if o.State != bpAwaiting {
			o.State = bpNeedsReview
			o.Note = "paid in unexpected state"
		} else {
			o.State = bpPaidElig
			o.PaidAt = &now
		}
	case "failed":
		if o.State == bpAwaiting {
			o.State = bpFailed
		}
	case "expired":
		if o.State == bpAwaiting {
			o.State = bpExpired
		}
	case "refunded":
		o.State = bpNeedsReview
		o.Note = "provider refund reported; owner decision"
	default:
		return o.State
	}
	s.auditLocked("system", o, "provider_event", from, o.State, provider)
	_ = s.saveLocked()
	if o.State == bpNeedsReview && s.Alert != nil {
		s.Alert("needs_review", o.Code)
	}
	return o.State
}

// ReconcileOnce: blueprint 14.1 — ask providers about awaiting orders.
func (s *bpService) ReconcileOnce(ctx context.Context) (checked, changed int) {
	s.mu.Lock()
	var refs []struct{ provider, ref string }
	now := s.now().UTC()
	for _, o := range s.state.Orders {
		if o.State == bpAwaiting && o.ProviderRef != "" && now.Before(o.ExpiresAt.Add(24*time.Hour)) {
			refs = append(refs, struct{ provider, ref string }{o.Provider, o.ProviderRef})
		}
	}
	s.mu.Unlock()
	for _, r := range refs {
		prov := s.providers[r.provider]
		if prov == nil {
			continue
		}
		ev, err := prov.FetchStatus(ctx, r.ref)
		if err != nil {
			continue
		}
		checked++
		if ev.Status == "paid" || ev.Status == "failed" || ev.Status == "expired" {
			ev.EventID = "reconcile-" + r.ref
			s.ApplyEvent(r.provider, ev)
			changed++
		}
	}
	return checked, changed
}

func (s *bpService) ExpireSweep() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	n := 0
	for _, o := range s.state.Orders {
		if o.State == bpAwaiting && now.After(o.ExpiresAt) {
			o.State = bpExpired
			s.auditLocked("system", o, "expire", bpAwaiting, bpExpired, "ttl")
			n++
		}
	}
	if n > 0 {
		_ = s.saveLocked()
	}
	return n
}

// AdminAccept: manual activation only. Fails closed without activator.
// Serialized per canonical order ID so concurrent HTTP/Telegram approvals
// execute the fulfilment path strictly once and never ignore persist errors.
func (s *bpService) AdminAccept(orderID, actor, reason string) (*bpOrder, error) {
	s.mu.Lock()
	o := s.state.Orders[orderID]
	if o == nil {
		// allow lookup by support code
		for _, c := range s.state.Orders {
			if c.Code == orderID {
				o = c
				break
			}
		}
	}
	if o == nil {
		s.mu.Unlock()
		return nil, errors.New("ORDER_NOT_FOUND")
	}
	canonID := o.ID
	s.mu.Unlock()

	unlockOrder := s.lockOrder(canonID)
	defer unlockOrder()

	s.mu.Lock()
	o = s.state.Orders[canonID]
	if o == nil {
		s.mu.Unlock()
		return nil, errors.New("ORDER_NOT_FOUND")
	}
	if o.State == bpFulfilled {
		cp := *o // idempotent retry: already granted exactly once
		s.mu.Unlock()
		return &cp, nil
	}
	if o.State != bpPaidElig && o.State != bpNeedsReview {
		s.mu.Unlock()
		return nil, errors.New("ORDER_NOT_PAYABLE")
	}
	if s.ManualActivator == nil {
		s.mu.Unlock()
		return nil, errors.New("manual activation not wired; use existing manual workflow")
	}
	cp := *o
	s.mu.Unlock()

	if err := s.ManualActivator(&cp, actor); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	o = s.state.Orders[canonID]
	if o == nil {
		return nil, errors.New("ORDER_NOT_FOUND")
	}
	if o.State == bpFulfilled {
		out := *o
		return &out, nil
	}
	prevState := o.State
	prevFulfilledAt := o.FulfilledAt
	prevGrant := o.Grant
	prevAuditLen := len(s.state.Audit)

	now := s.now().UTC()
	o.State = bpFulfilled
	o.FulfilledAt = &now
	if cp.Grant != nil {
		g := *cp.Grant
		o.Grant = &g
	}
	s.auditLocked(actor, o, "admin_accept", prevState, bpFulfilled, reason)
	if err := s.saveLocked(); err != nil {
		o.State = prevState
		o.FulfilledAt = prevFulfilledAt
		o.Grant = prevGrant
		s.state.Audit = s.state.Audit[:prevAuditLen]
		return nil, err
	}
	out := *o
	return &out, nil
}

func (s *bpService) AdminRefundMark(orderID, actor, reason string) (*bpOrder, error) {
	if strings.TrimSpace(reason) == "" {
		return nil, errors.New("reason required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.state.Orders[orderID]
	if o == nil {
		for _, c := range s.state.Orders {
			if strings.EqualFold(c.Code, strings.TrimSpace(orderID)) {
				o = c
				break
			}
		}
	}
	if o == nil {
		return nil, errors.New("ORDER_NOT_FOUND")
	}
	from := o.State
	o.State = bpRefunded
	s.auditLocked(actor, o, "refund_mark", from, bpRefunded, reason)
	_ = s.saveLocked()
	cp := *o
	return &cp, nil
}

var (
	ErrLinkAlreadyLinked = errors.New("account already linked to telegram")
	ErrLinkTelegramTaken = errors.New("telegram account already linked elsewhere")
	ErrLinkCodeInvalid   = errors.New("invalid link code")
	ErrLinkCodeExpired   = errors.New("expired link code")
	ErrLinkCodeUsed      = errors.New("link code already used")
)

func bpBotUsername() string {
	u := strings.TrimPrefix(strings.TrimSpace(os.Getenv("TELEGRAM_BOT_USERNAME")), "@")
	if u == "" {
		return "neverdark_vpn_bot"
	}
	return u
}

// LinkCode creates a single-use, cryptographically random 8-character hex code
// (10-minute TTL) bound to accountRef. Any prior unused codes for accountRef are
// removed so at most one active code exists per account.
func (s *bpService) LinkCode(accountRef string) (string, error) {
	accountRef = strings.TrimSpace(accountRef)
	if accountRef == "" {
		return "", errors.New("account required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Links == nil {
		s.state.Links = make(map[string]*bpLink)
	}
	now := s.now().UTC()
	for _, l := range s.state.Links {
		if l != nil && l.Used && l.TelegramID != 0 && l.AccountRef == accountRef {
			return "", ErrLinkAlreadyLinked
		}
	}

	// Snapshot removed unused codes so we can roll back if saveLocked fails.
	removed := make(map[string]*bpLink)
	for k, l := range s.state.Links {
		if l != nil && !l.Used && l.AccountRef == accountRef {
			removed[k] = l
			delete(s.state.Links, k)
		}
	}

	code := ""
	for i := 0; i < 8; i++ {
		cand := strings.ToUpper(bpRandomHex(4))
		if _, exists := s.state.Links[cand]; !exists {
			code = cand
			break
		}
	}
	if code == "" {
		for k, l := range removed {
			s.state.Links[k] = l
		}
		return "", errors.New("could not generate unique link code")
	}
	s.state.Links[code] = &bpLink{
		Code:       code,
		AccountRef: accountRef,
		ExpiresAt:  now.Add(10 * time.Minute),
	}
	if err := s.saveLocked(); err != nil {
		delete(s.state.Links, code)
		for k, l := range removed {
			s.state.Links[k] = l
		}
		return "", err
	}
	return code, nil
}

// LinkRedeem atomically consumes a single-use code and binds telegramID to its
// account. Rejects invalid/expired/used codes and prevents silently reassigning
// a Telegram ID or account that is already linked.
func (s *bpService) LinkRedeem(code string, telegramID int64) (string, error) {
	if telegramID <= 0 {
		return "", ErrLinkCodeInvalid
	}
	norm := strings.ToUpper(strings.TrimSpace(code))
	if norm == "" {
		return "", ErrLinkCodeInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Links == nil {
		return "", ErrLinkCodeInvalid
	}
	l := s.state.Links[norm]
	if l == nil {
		return "", ErrLinkCodeInvalid
	}
	if l.Used {
		return "", ErrLinkCodeUsed
	}
	if s.now().UTC().After(l.ExpiresAt) {
		return "", ErrLinkCodeExpired
	}
	for _, other := range s.state.Links {
		if other == nil || !other.Used || other.TelegramID == 0 {
			continue
		}
		if other.TelegramID == telegramID && other.AccountRef != l.AccountRef {
			return "", ErrLinkTelegramTaken
		}
		if other.AccountRef == l.AccountRef && other.TelegramID != telegramID {
			return "", ErrLinkAlreadyLinked
		}
	}

	prevUsed := l.Used
	prevTG := l.TelegramID
	prevAudit := len(s.state.Audit)

	l.Used = true
	l.TelegramID = telegramID
	s.auditLocked("bot", nil, "link_redeem", "", "", "")
	if err := s.saveLocked(); err != nil {
		l.Used = prevUsed
		l.TelegramID = prevTG
		s.state.Audit = s.state.Audit[:prevAudit]
		return "", err
	}
	return l.AccountRef, nil
}

// LinkStatus returns the current Telegram link state for accountRef.
func (s *bpService) LinkStatus(accountRef string) (linked bool, telegramID int64, pendingExpiresIn int) {
	accountRef = strings.TrimSpace(accountRef)
	if accountRef == "" {
		return false, 0, 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	var bestExp time.Time
	var pendingExp time.Time
	for _, l := range s.state.Links {
		if l == nil || l.AccountRef != accountRef {
			continue
		}
		if l.Used && l.TelegramID != 0 && l.ExpiresAt.After(bestExp) {
			telegramID = l.TelegramID
			bestExp = l.ExpiresAt
		} else if !l.Used && l.ExpiresAt.After(now) && l.ExpiresAt.After(pendingExp) {
			pendingExp = l.ExpiresAt
		}
	}
	if telegramID != 0 {
		return true, telegramID, 0
	}
	if !pendingExp.IsZero() {
		sec := int(pendingExp.Sub(now).Seconds())
		if sec > 0 {
			pendingExpiresIn = sec
		}
	}
	return false, 0, pendingExpiresIn
}

// RemindersDue: blueprint 9.6 (3d, 1d, expiry day), pure calculation.
func bpRemindersDue(expiresAt, now time.Time) []string {
	var out []string
	for _, d := range []struct {
		name string
		days int
	}{{"3d", 3}, {"1d", 1}, {"0d", 0}} {
		at := expiresAt.AddDate(0, 0, -d.days)
		if !now.Before(at) && now.Before(at.Add(24*time.Hour)) {
			out = append(out, d.name)
		}
	}
	return out
}

// bpWayForCurrency maps a blueprint currency onto an existing PayService
// way (ledger/tolerance only; amount and currency stay as ordered).
func bpWayForCurrency(currency string) string {
	switch currency {
	case "USDT":
		return "usdt"
	case "NGN":
		return "ngn"
	default: // RUB, USD
		return "sbp"
	}
}

// bpManualActivate is the production ManualActivator: when triggered by an
// explicit owner confirmation (/admin/orders/{id}/accept or /done), it applies
// §4.3 plan conversion + device cap + downgrade grandfathering atomically in Store
// with a durable GrantReceipt keyed by o.ID, and then mirrors the single sale
// row in PayService under the same order ID.
// Idempotent across retries, concurrent callers, and restarts: returns the
// original GrantReceipt and recovers a missing PayService sale without
// re-extending the account.
func (s *Server) bpManualActivate(o *bpOrder, actor string) error {
	if s.store == nil || s.paySvc == nil {
		return errors.New("manual activation unavailable")
	}
	now := time.Now().UTC()
	planCode := bpPlanCodeForDevices(o.Devices)
	receipt, _, err := s.store.ApplyPlanGrantForOrder(o.ID, o.AccountRef, o.Devices, planCode, now)
	if err != nil {
		return err
	}
	if err := s.paySvc.RecordBlueprintSale(o, receipt, actor); err != nil {
		return err
	}
	res := &bpGrantResult{
		OrderID:        receipt.OrderID,
		PlanCode:       receipt.PlanCode,
		DeviceLimit:    receipt.DeviceLimit,
		PreviousExpiry: receipt.PreviousExpiry,
		ExpiresAt:      receipt.ExpiresAt,
		GrantedAt:      receipt.GrantedAt,
	}
	if !receipt.GrandfatherUntil.IsZero() {
		t := receipt.GrandfatherUntil
		res.GrandfatherUntil = &t
	}
	o.Grant = res
	return nil
}

// PendingOrders returns orders waiting in PAID_ELIGIBLE or NEEDS_REVIEW.
func (s *bpService) PendingOrders() []*bpOrder {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*bpOrder
	for _, o := range s.state.Orders {
		if o.State == bpPaidElig || o.State == bpNeedsReview {
			cp := *o
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// OrdersForAccount returns up to 10 most recent orders for an account.
func (s *bpService) OrdersForAccount(accountRef string) []*bpOrder {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*bpOrder
	for _, o := range s.state.Orders {
		if o.AccountRef == accountRef {
			cp := *o
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > 10 {
		out = out[:10]
	}
	return out
}

// ClaimCryptoByCode finds a customer's order by ID or support Code and records TxID/SenderUID.
func (s *bpService) ClaimCryptoByCode(accountRef, orderIDOrCode, senderUID, txID string) (*bpOrder, error) {
	id := ""
	target := strings.TrimSpace(orderIDOrCode)
	s.mu.Lock()
	for _, o := range s.state.Orders {
		if o.AccountRef == accountRef && (o.ID == target || strings.EqualFold(o.Code, target)) {
			id = o.ID
			break
		}
	}
	s.mu.Unlock()
	if id == "" {
		return nil, errors.New("ORDER_NOT_FOUND")
	}
	return s.ClaimCrypto(id, senderUID, txID)
}

// TelegramForAccount returns the most recently linked Telegram user ID for accountRef.
func (s *bpService) TelegramForAccount(accountRef string) (int64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var bestID int64
	var bestExp time.Time
	for _, l := range s.state.Links {
		if l.Used && l.TelegramID != 0 && l.AccountRef == accountRef && l.ExpiresAt.After(bestExp) {
			bestID = l.TelegramID
			bestExp = l.ExpiresAt
		}
	}
	return bestID, bestID != 0
}

// globalBP is wired once from main for bot pay: callbacks.
var globalBP *bpService

var ErrBPTxUsed = errors.New("TX_ALREADY_USED")

// ClaimCrypto persists the supplied tx ID on the order and deduplicates it:
// same ID + same order is an idempotent retry; same ID on a different
// order is rejected. Returns the order copy.
func (s *bpService) ClaimCrypto(orderID, senderUID, txID string) (*bpOrder, error) {
	txID = strings.TrimSpace(txID)
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.state.Orders[orderID]
	if o == nil {
		return nil, errors.New("ORDER_NOT_FOUND")
	}
	if txID != "" {
		if owner, taken := s.state.TxOwner[txID]; taken && owner != orderID {
			return nil, ErrBPTxUsed
		}
		if o.TxID != "" && o.TxID != txID {
			return nil, ErrBPTxUsed
		}
		s.state.TxOwner[txID] = orderID
		o.TxID = txID
	}
	if senderUID != "" {
		o.SenderUID = senderUID
	}
	s.auditLocked("customer", o, "crypto_claim", o.State, o.State, "")
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := *o
	return &cp, nil
}

// ReconcileCryptoTx applies provider reconciliation to one claimed order:
// a Success USDT deposit with the exact claimed tx ID and amount marks it
// PAID_ELIGIBLE (never a grant); amount mismatch goes to NEEDS_REVIEW.
func (s *bpService) ReconcileCryptoTx(ctx context.Context, orderID string, lister bybitDepositLister) string {
	s.mu.Lock()
	o := s.state.Orders[orderID]
	if o == nil || o.TxID == "" {
		s.mu.Unlock()
		return ""
	}
	txID, state := o.TxID, o.State
	s.mu.Unlock()
	if state == bpPaidElig || state == bpFulfilled {
		return state
	}
	now := s.now().UTC()
	deps, err := lister.ListInternalDeposits(ctx, "USDT", now.Add(-30*24*time.Hour), now)
	if err != nil {
		return state
	}
	for _, d := range deps {
		if d.TxID != txID {
			continue
		}
		if d.Status != bybitDepositSuccess || !strings.EqualFold(d.Coin, "USDT") {
			return state // pending/failed: stay awaiting
		}
		return s.ApplyEvent("bybit_uid", bpEvent{
			EventID: "bybit-tx-" + txID, OrderID: orderID, Status: "paid",
			AmountMinor: d.AmountMinor, Currency: "USDT",
		})
	}
	return state
}

// Tick is one scheduler pass: provider reconciliation + crypto-claim
// reconciliation + expiry sweep. No-op unless PAYMENTS_V2_ENABLED is on.
func (s *bpService) Tick(ctx context.Context) (checked, changed, expired int) {
	if !s.cfg.MasterEnabled {
		return 0, 0, 0
	}
	checked, changed = s.ReconcileOnce(ctx)
	if globalBybit != nil && globalBybit.enabled && globalBybit.lister != nil {
		s.mu.Lock()
		var ids []string
		for _, o := range s.state.Orders {
			if o.State == bpAwaiting && o.TxID != "" {
				ids = append(ids, o.ID)
			}
		}
		s.mu.Unlock()
		for _, id := range ids {
			if st := s.ReconcileCryptoTx(ctx, id, globalBybit.lister); st == bpPaidElig || st == bpNeedsReview {
				changed++
			}
		}
	}
	expired = s.ExpireSweep()
	return checked, changed, expired
}

// RunScheduler ticks on an interval (PAY_RECONCILE_INTERVAL_SECONDS,
// default 300) until stop closes. Tick itself is flag-gated.
func (s *bpService) RunScheduler(stop <-chan struct{}, every time.Duration) {
	if every <= 0 {
		secs := 300
		if v, err := strconv.Atoi(os.Getenv("PAY_RECONCILE_INTERVAL_SECONDS")); err == nil && v > 0 {
			secs = v
		}
		every = time.Duration(secs) * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			s.Tick(context.Background())
		}
	}
}

// AccountForTelegram resolves a linked Telegram user to their account ref.
func (s *bpService) AccountForTelegram(telegramID int64) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.state.Links {
		if l.Used && l.TelegramID == telegramID && l.AccountRef != "" {
			return l.AccountRef, true
		}
	}
	return "", false
}

// ---- HTTP API (blueprint 10) ----

func (s *Server) bp() *bpService {
	if s.bpSvc == nil {
		path := ""
		if s.store != nil && s.store.filePath != "" {
			path = filepath.Join(filepath.Dir(s.store.filePath), "pay_blueprint.json")
		}
		s.bpSvc, _ = newBPService(path)
		if s.bpSvc != nil && s.paySvc != nil {
			// Owner approval wired to existing manual activation flow.
			s.bpSvc.ManualActivator = s.bpManualActivate
		}
	}
	return s.bpSvc
}

func bpErr(w http.ResponseWriter, status int, code string) {
	w.Header().Set("X-Request-Id", bpRandomHex(8))
	writeJSON(w, status, map[string]any{"error": code})
}

func (s *Server) bpAccount(r *http.Request) (string, bool) {
	k := strings.TrimSpace(r.Header.Get("X-Account-Key"))
	if k == "" || s.store == nil {
		return "", false
	}
	if _, err := s.store.GetAccount(k, "", "", ""); err != nil {
		return "", false
	}
	return k, true
}

func (s *Server) registerBlueprintPayments(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/catalog", s.handleBPCatalog)
	mux.HandleFunc("GET /v1/orders", s.handleBPListOrders)
	mux.HandleFunc("POST /v1/orders", s.handleBPCreateOrder)
	mux.HandleFunc("GET /v1/orders/{id}", s.handleBPOrderStatus)
	mux.HandleFunc("POST /v1/orders/{id}/cancel", s.handleBPCancel)
	mux.HandleFunc("POST /v1/orders/{id}/crypto-claim", s.handleBPCryptoClaim)
	mux.HandleFunc("POST /v1/link/code", s.handleBPLinkCode)
	mux.HandleFunc("GET /v1/link/status", s.handleBPLinkStatus)
	mux.HandleFunc("POST /v1/link/redeem", s.handleBPLinkRedeem)
	mux.HandleFunc("POST /v1/webhooks/{provider}", s.handleBPWebhook)
	mux.HandleFunc("GET /admin/orders", s.handleBPAdminOrders)
	mux.HandleFunc("GET /admin/deposits/unmatched", s.handleBPAdminUnmatched)
	mux.HandleFunc("POST /admin/orders/{id}/accept", s.handleBPAdminAccept)
	mux.HandleFunc("POST /admin/orders/{id}/refund-mark", s.handleBPAdminRefund)
	mux.HandleFunc("POST /admin/orders/{id}/resend", s.handleBPAdminResend)
}

func (s *Server) handleBPListOrders(w http.ResponseWriter, r *http.Request) {
	acct, ok := s.bpAccount(r)
	if !ok {
		bpErr(w, http.StatusUnauthorized, "UNAUTHORIZED")
		return
	}
	orders := s.bp().OrdersForAccount(acct)
	out := make([]map[string]any, 0, len(orders))
	for _, o := range orders {
		out = append(out, bpOrderJSON(o))
	}
	w.Header().Set("X-Request-Id", bpRandomHex(8))
	writeJSON(w, http.StatusOK, map[string]any{"orders": out})
}

func (s *Server) handleBPCatalog(w http.ResponseWriter, r *http.Request) {
	bp := s.bp()
	plans := []map[string]any{}
	for _, d := range bpDevices {
		prices := map[string]string{}
		for _, cur := range []string{"RUB", "USD", "NGN", "USDT"} {
			if v, ok := bpPriceMinor(cur, d); ok {
				prices[cur] = bpFormatMinor(v, bpScale(cur))
			}
		}
		plans = append(plans, map[string]any{"devices": d, "period_days": 30, "prices": prices})
	}
	currencies := map[string]any{}
	for _, cur := range []string{"RUB", "USD", "NGN", "USDT"} {
		methods := []string{}
		if bp.cfg.MasterEnabled {
			for _, m := range bpCurrencyMethods(cur) {
				if bpMethodEnabled(m) {
					if _, ok := bpPriceMinor(cur, 1); ok {
						methods = append(methods, m)
					}
				}
			}
		}
		currencies[cur] = map[string]any{"enabled": len(methods) > 0, "methods": methods}
	}
	w.Header().Set("X-Request-Id", bpRandomHex(8))
	writeJSON(w, http.StatusOK, map[string]any{
		"version": checkoutPriceVersion, "payments_v2_enabled": bp.cfg.MasterEnabled,
		"plans": plans, "currencies": currencies,
		"stars": map[string]any{"enabled": false, "note": "paused"},
	})
}

func bpOrderJSON(o *bpOrder) map[string]any {
	m := map[string]any{
		"order_id": o.ID, "code": o.Code, "state": o.State,
		"amount": bpFormatMinor(o.AmountMinor, bpScale(o.Currency)), "currency": o.Currency,
		"devices": o.Devices, "period_days": o.PeriodDays, "method": o.Method,
		"expires_at": o.ExpiresAt.Format(time.RFC3339), "checkout": o.Checkout,
	}
	if o.Note != "" {
		m["note"] = o.Note
	}
	if o.TxID != "" {
		m["tx_id"] = o.TxID
	}
	if o.SenderUID != "" {
		m["sender_uid"] = o.SenderUID
	}
	if o.Grant != nil {
		m["grant"] = o.Grant
	}
	return m
}

func (s *Server) handleBPCreateOrder(w http.ResponseWriter, r *http.Request) {
	if s.paySvc != nil && !s.bp().cfg.MasterEnabled {
		bpErr(w, http.StatusGone, "ORDER_ENDPOINT_RETIRED")
		return
	}
	acct, ok := s.bpAccount(r)
	if !ok {
		bpErr(w, http.StatusUnauthorized, "UNAUTHORIZED")
		return
	}
	bp := s.bp()
	if !bp.rateOK("create:"+acct, 10) {
		w.Header().Set("Retry-After", "60")
		bpErr(w, http.StatusTooManyRequests, "RATE_LIMITED")
		return
	}
	var in struct {
		Devices  int    `json:"devices"`
		Currency string `json:"currency"`
		Method   string `json:"method"`
		Client   string `json:"client"`
		Return   string `json:"return_url"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		bpErr(w, http.StatusBadRequest, "INVALID_REQUEST")
		return
	}
	o, status, err := bp.CreateOrder(r.Context(), acct, in.Devices, in.Currency, in.Method,
		firstNonEmpty(in.Client, "app"), r.Header.Get("Idempotency-Key"), in.Return)
	if err != nil {
		bpErr(w, status, err.Error())
		return
	}
	w.Header().Set("X-Request-Id", bpRandomHex(8))
	writeJSON(w, status, bpOrderJSON(o))
}

func (s *Server) bpOwnedOrder(w http.ResponseWriter, r *http.Request) (*bpOrder, bool) {
	acct, ok := s.bpAccount(r)
	if !ok {
		bpErr(w, http.StatusUnauthorized, "UNAUTHORIZED")
		return nil, false
	}
	bp := s.bp()
	if !bp.rateOK("status:"+r.PathValue("id"), 60) {
		bpErr(w, http.StatusTooManyRequests, "RATE_LIMITED")
		return nil, false
	}
	bp.mu.Lock()
	defer bp.mu.Unlock()
	o := bp.state.Orders[r.PathValue("id")]
	if o == nil || o.AccountRef != acct {
		bpErr(w, http.StatusNotFound, "ORDER_NOT_FOUND")
		return nil, false
	}
	cp := *o
	return &cp, true
}

func (s *Server) handleBPOrderStatus(w http.ResponseWriter, r *http.Request) {
	if o, ok := s.bpOwnedOrder(w, r); ok {
		writeJSON(w, http.StatusOK, bpOrderJSON(o))
	}
}

func (s *Server) handleBPCancel(w http.ResponseWriter, r *http.Request) {
	o, ok := s.bpOwnedOrder(w, r)
	if !ok {
		return
	}
	bp := s.bp()
	bp.mu.Lock()
	defer bp.mu.Unlock()
	ord := bp.state.Orders[o.ID]
	if ord.State != bpAwaiting {
		bpErr(w, http.StatusConflict, "ORDER_NOT_PAYABLE")
		return
	}
	ord.State = bpCancelled
	bp.auditLocked("customer", ord, "cancel", bpAwaiting, bpCancelled, "")
	_ = bp.saveLocked()
	writeJSON(w, http.StatusOK, bpOrderJSON(ord))
}

func (s *Server) handleBPCryptoClaim(w http.ResponseWriter, r *http.Request) {
	o, ok := s.bpOwnedOrder(w, r)
	if !ok {
		return
	}
	var in struct {
		SenderUID string `json:"sender_uid"`
		TxID      string `json:"txid"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in)
	bp := s.bp()
	ord, err := bp.ClaimCrypto(o.ID, in.SenderUID, in.TxID)
	if err != nil {
		if errors.Is(err, ErrBPTxUsed) {
			bpErr(w, http.StatusConflict, "TX_ALREADY_USED")
			return
		}
		bpErr(w, http.StatusBadRequest, "INVALID_REQUEST")
		return
	}
	// Reconcile this same order now; verified stops at PAID_ELIGIBLE.
	if globalBybit != nil && globalBybit.enabled && globalBybit.lister != nil && ord.TxID != "" {
		bp.ReconcileCryptoTx(r.Context(), ord.ID, globalBybit.lister)
		bp.mu.Lock()
		if cur := bp.state.Orders[ord.ID]; cur != nil {
			cp := *cur
			ord = &cp
		}
		bp.mu.Unlock()
	}
	writeJSON(w, http.StatusOK, bpOrderJSON(ord))
}

func (s *Server) handleBPLinkCode(w http.ResponseWriter, r *http.Request) {
	acct, ok := s.bpAccount(r)
	if !ok {
		bpErr(w, http.StatusUnauthorized, "UNAUTHORIZED")
		return
	}
	bp := s.bp()
	if !bp.rateOK("link:"+acct, 5) {
		bpErr(w, http.StatusTooManyRequests, "RATE_LIMITED")
		return
	}
	var code string
	var err error
	if s.paySvc != nil {
		code, err = s.paySvc.LinkCode(acct)
	} else {
		code, err = bp.LinkCode(acct)
	}
	if errors.Is(err, ErrLinkAlreadyLinked) {
		bpErr(w, http.StatusConflict, "ALREADY_LINKED")
		return
	}
	if err != nil {
		bpErr(w, http.StatusInternalServerError, "INVALID_REQUEST")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"code":               code,
		"expires_in_seconds": 600,
		"bot_username":       bpBotUsername(),
	})
}

func (s *Server) handleBPLinkStatus(w http.ResponseWriter, r *http.Request) {
	acct, ok := s.bpAccount(r)
	if !ok {
		bpErr(w, http.StatusUnauthorized, "UNAUTHORIZED")
		return
	}
	var linked bool
	var tgID int64
	var pendingSec int
	if s.paySvc != nil {
		linked, tgID, pendingSec = s.paySvc.LinkStatus(acct)
	} else {
		linked, tgID, pendingSec = s.bp().LinkStatus(acct)
	}
	out := map[string]any{
		"linked":           linked,
		"bot_username":     bpBotUsername(),
		"unlink_available": false,
	}
	if linked {
		out["telegram_id"] = tgID
	} else if pendingSec > 0 {
		out["pending_expires_in_seconds"] = pendingSec
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleBPLinkRedeem(w http.ResponseWriter, r *http.Request) {
	// Bot service auth: HMAC timestamp.body (blueprint 10).
	secret := os.Getenv("BOT_SERVICE_SECRET")
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if secret == "" || !bpVerifyBotSig(secret, r.Header.Get("X-Timestamp"), r.Header.Get("X-Signature"), raw, time.Now()) {
		bpErr(w, http.StatusUnauthorized, "UNAUTHORIZED")
		return
	}
	var in struct {
		Code       string `json:"code"`
		TelegramID int64  `json:"telegram_id"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		bpErr(w, http.StatusBadRequest, "INVALID_REQUEST")
		return
	}
	var acct string
	var err error
	if s.paySvc != nil {
		acct, err = s.paySvc.LinkRedeem(in.Code, in.TelegramID)
	} else {
		acct, err = s.bp().LinkRedeem(in.Code, in.TelegramID)
	}
	if err != nil {
		bpErr(w, http.StatusBadRequest, "INVALID_REQUEST")
		return
	}
	_ = acct // account_ref stays server-side; bot gets only confirmation
	writeJSON(w, http.StatusOK, map[string]any{"linked": true})
}

func bpVerifyBotSig(secret, ts, sig string, body []byte, now time.Time) bool {
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || math.Abs(float64(now.Unix()-sec)) > 300 {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	want := hex.EncodeToString(mac.Sum(nil))
	return subtle.ConstantTimeCompare([]byte(strings.ToLower(sig)), []byte(want)) == 1
}

func (s *Server) handleBPWebhook(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	bp := s.bp()
	prov := bp.providers[provider]
	if prov == nil {
		bpErr(w, http.StatusNotFound, "ORDER_NOT_FOUND")
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	ev, err := prov.VerifyWebhook(r.Header, raw)
	if err != nil {
		bp.mu.Lock()
		bp.state.Invalid++
		invalid := bp.state.Invalid
		_ = bp.saveLocked()
		bp.mu.Unlock()
		if invalid > 5 && bp.Alert != nil {
			bp.Alert("invalid_signatures", "")
		}
		bpErr(w, http.StatusUnauthorized, "UNAUTHORIZED")
		return
	}
	key := provider + "|" + ev.EventID
	bp.mu.Lock()
	if _, dup := bp.state.Events[key]; dup {
		bp.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"duplicate": true})
		return
	}
	bp.state.Events[key] = hex.EncodeToString(sha256sum(raw))
	_ = bp.saveLocked()
	bp.mu.Unlock()
	state := bp.ApplyEvent(provider, ev)
	writeJSON(w, http.StatusOK, map[string]any{"state": state})
}

func (s *Server) bpAdmin(w http.ResponseWriter, r *http.Request) bool {
	if s.adminSecret == "" || subtle.ConstantTimeCompare(
		[]byte(r.Header.Get("X-Admin-Secret")), []byte(s.adminSecret)) != 1 {
		bpErr(w, http.StatusForbidden, "FORBIDDEN")
		return false
	}
	return true
}

func (s *Server) handleBPAdminOrders(w http.ResponseWriter, r *http.Request) {
	if !s.bpAdmin(w, r) {
		return
	}
	bp := s.bp()
	bp.mu.Lock()
	defer bp.mu.Unlock()
	var out []map[string]any
	for _, o := range bp.state.Orders {
		out = append(out, bpOrderJSON(o))
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["code"].(string) < out[j]["code"].(string) })
	writeJSON(w, http.StatusOK, map[string]any{"orders": out})
}

func (s *Server) handleBPAdminUnmatched(w http.ResponseWriter, r *http.Request) {
	if !s.bpAdmin(w, r) {
		return
	}
	var rows []any
	if s.paySvc != nil {
		for _, u := range s.paySvc.ListUnmatched() {
			rows = append(rows, u)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"unmatched": rows})
}

func (s *Server) handleBPAdminAccept(w http.ResponseWriter, r *http.Request) {
	if !s.bpAdmin(w, r) {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in)
	o, err := s.bp().AdminAccept(r.PathValue("id"), "owner", in.Reason)
	if err != nil {
		bpErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, bpOrderJSON(o))
}

func (s *Server) handleBPAdminRefund(w http.ResponseWriter, r *http.Request) {
	if !s.bpAdmin(w, r) {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in)
	o, err := s.bp().AdminRefundMark(r.PathValue("id"), "owner", in.Reason)
	if err != nil {
		bpErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, bpOrderJSON(o))
}

func (s *Server) handleBPAdminResend(w http.ResponseWriter, r *http.Request) {
	if !s.bpAdmin(w, r) {
		return
	}
	// Resend = re-check with provider (blueprint 15.1), never a grant.
	checked, changed := s.bp().ReconcileOnce(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"checked": checked, "changed": changed})
}

// ---- bot pay: callbacks (blueprint 12), transport-decoupled ----

type bpBotReply struct {
	Text    string
	Buttons []string // callback_data values
}

func (s *bpService) BotCallback(ctx context.Context, accountRef, data string) bpBotReply {
	parts := strings.Split(data, ":")
	if len(parts) < 2 || parts[0] != "pay" {
		return bpBotReply{Text: "Unknown action."}
	}
	switch parts[1] {
	case "plan":
		if len(parts) == 3 {
			devices, _ := strconv.Atoi(parts[2])
			var btns []string
			for _, cur := range []string{"RUB", "USDT", "USD", "NGN"} {
				if _, ok := bpPriceMinor(cur, devices); !ok {
					continue
				}
				hasMethod := false
				for _, m := range bpCurrencyMethods(cur) {
					if s.cfg.MasterEnabled && bpMethodEnabled(m) {
						hasMethod = true
						break
					}
				}
				if hasMethod {
					btns = append(btns, "pay:cur:"+cur+":"+parts[2])
				}
			}
			if len(btns) == 0 {
				return bpBotReply{Text: "No payment methods are enabled yet. Use the NEVERDARK app."}
			}
			return bpBotReply{Text: fmt.Sprintf("%s (%d devices, 30 days) — choose currency", bpPlanCodeForDevices(devices), devices), Buttons: btns}
		}
	case "cur":
		if len(parts) == 4 {
			var btns []string
			for _, m := range bpCurrencyMethods(parts[2]) {
				if s.cfg.MasterEnabled && bpMethodEnabled(m) {
					btns = append(btns, "pay:method:"+m+":"+parts[2]+":"+parts[3])
				}
			}
			if len(btns) == 0 {
				return bpBotReply{Text: "This currency is not available yet."}
			}
			return bpBotReply{Text: "Choose payment method", Buttons: btns}
		}
	case "method":
		if len(parts) == 5 {
			devices, _ := strconv.Atoi(parts[4])
			o, _, err := s.CreateOrder(ctx, accountRef, devices, parts[3], parts[2], "bot",
				"bot-"+bpRandomHex(8), "")
			if err != nil {
				return bpBotReply{Text: "Could not create the order. Try again later."}
			}
			if o.Checkout.Type == "crypto_uid" {
				return bpBotReply{Text: fmt.Sprintf("Order %s\nSend %s USDT to UID %s within 60 minutes.",
					o.Code, o.Checkout.Amount, o.Checkout.ToUID),
					Buttons: []string{"pay:check:" + o.ID, "pay:cancel:" + o.ID}}
			}
			return bpBotReply{Text: fmt.Sprintf("Order %s\nPay %s %s within 60 minutes: %s",
				o.Code, bpFormatMinor(o.AmountMinor, bpScale(o.Currency)), o.Currency, o.Checkout.URL),
				Buttons: []string{"pay:check:" + o.ID, "pay:cancel:" + o.ID}}
		}
	case "check", "cancel":
		if len(parts) == 3 {
			s.mu.Lock()
			defer s.mu.Unlock()
			o := s.state.Orders[parts[2]]
			if o == nil || o.AccountRef != accountRef {
				return bpBotReply{Text: "Order not found."}
			}
			if parts[1] == "cancel" && o.State == bpAwaiting {
				prev := o.State
				prevAudit := len(s.state.Audit)
				o.State = bpCancelled
				s.auditLocked("bot", o, "cancel", bpAwaiting, bpCancelled, "")
				if err := s.saveLocked(); err != nil {
					o.State = prev
					s.state.Audit = s.state.Audit[:prevAudit]
					return bpBotReply{Text: "Could not cancel the order right now. Try again."}
				}
			}
			return bpBotReply{Text: fmt.Sprintf("Order %s: %s", o.Code, o.State)}
		}
	case "status":
		return bpBotReply{Text: "Open the app to see your subscription."}
	}
	return bpBotReply{Text: "Unknown action."}
}
