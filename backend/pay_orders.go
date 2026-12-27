// pay_orders.go — NEVERDARK Owner-Confirmed Payments (no payment-provider API).
// Drop into backend/ (package main). Stdlib only. Needs Go 1.18+.
// Prefix "Pay" on every name so nothing collides with your existing Order/Store types.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------- statuses, errors, config ----------

const (
	PayCreated  = "created"
	PayClaimed  = "claimed"
	PayPartial  = "partial"
	PayActive   = "active"
	PayExpired  = "expired"
	PayRejected = "rejected"
	PayRefunded = "refunded"
	PayVoid     = "void"
)

var (
	ErrPayNotFound      = errors.New("order not found")
	ErrPayBadState      = errors.New("order is not in a state that allows this")
	ErrPayBadPlan       = errors.New("unknown plan")
	ErrPayWayOff        = errors.New("this way of paying is switched off")
	ErrPayNoPrice       = errors.New("price not set for this plan and way")
	ErrPayBadNetwork    = errors.New("unknown network")
	ErrPayNetworkNotSet = errors.New("receiving details for this network are not set")
	ErrPayTooManyOpen   = errors.New("too many open orders")
	ErrPayCapReached    = errors.New("daily limit for this way reached")
	ErrPayNoSlot        = errors.New("no free amount slot, try again in a few minutes")
	ErrPayBadNote       = errors.New("transaction hash or reference is not valid")
	ErrPayHashUsed      = errors.New("this transaction hash is already used by another order")
	ErrPayTooEarly      = errors.New("extend is available in the last 15 minutes")
	ErrPayAlreadyExtend = errors.New("order was already extended")
	ErrPayUnderpaid     = errors.New("received amount is below the order total; use confirm-partial")
	ErrPayBadAmount     = errors.New("amount is not valid")
	ErrPayNeedReason    = errors.New("a reason is required")
	ErrPayMismatch      = errors.New("unmatched payment amount or way does not match the order")
	ErrPayBadSettings   = errors.New("settings are not valid")
)

type payWay struct {
	Currency string
	Scale    int   // decimals stored
	Step     int64 // one offset step, in minor units
	Tol      int64 // overpay tolerance treated as exact, in minor units
	ShowDec  int   // decimals shown to the customer
}

var payWays = map[string]payWay{
	"usdt": {"USDT", 6, 1000, 1000000, 3}, // offset 0.001..0.099, tolerance 1 USDT
	"sbp":  {"RUB", 2, 1, 500, 2},         // offset 0.01..0.99 RUB, tolerance 5 RUB
	"ngn":  {"NGN", 0, 1, 100, 0},         // offset N1..N99, tolerance N100
}

// Plan codes: map your app's plan codes onto these three.
var payPlanDays = map[string]int{"1m": 30, "3m": 90, "12m": 365}
var payPlanUSD = map[string]int64{"1m": 3, "3m": 8, "12m": 24}

const (
	payMaxSlots          = 99
	payMaxOpenPerAccount = 3
	payNotice            = "Pay only to the details shown in this app. We never change payment details in chat."
)

// ---------- records ----------

type PayOrder struct {
	ID             string     `json:"id"`
	Code           string     `json:"code"`
	AccountKey     string     `json:"accountKey"`
	Plan           string     `json:"plan"`
	Devices        int        `json:"devices,omitempty"`
	Days           int        `json:"days"`
	Way            string     `json:"way"`
	Network        string     `json:"network,omitempty"`
	Currency       string     `json:"currency"`
	BaseMinor      int64      `json:"baseMinor"`
	OffsetMinor    int64      `json:"offsetMinor"`
	TotalMinor     int64      `json:"totalMinor"`
	PriceVersion   int        `json:"priceVersion"` // rate lock: price copied at creation
	Status         string     `json:"status"`
	CreatedAt      time.Time  `json:"createdAt"`
	ExpiresAt      time.Time  `json:"expiresAt"`
	Extended       bool       `json:"extended"`
	ClaimedAt      *time.Time `json:"claimedAt,omitempty"`
	ClaimNote      string     `json:"claimNote,omitempty"`
	TxHash         string     `json:"txHash,omitempty"`
	LateClaim      bool       `json:"lateClaim,omitempty"`
	Ambiguous      bool       `json:"ambiguous,omitempty"` // another order holds the same total now
	LinkedUnID     string     `json:"linkedUnmatchedId,omitempty"`
	ReceivedMinor  int64      `json:"receivedMinor"`
	ShortfallMinor int64      `json:"shortfallMinor"`
	LedgerMinor    int64      `json:"ledgerMinor"` // total already posted to the ledger
	CreditedDays   int        `json:"creditedDays"`
	EndsAt         *time.Time `json:"endsAt,omitempty"`
	ConfirmedBy    string     `json:"confirmedBy,omitempty"`
	ConfirmedAt    *time.Time `json:"confirmedAt,omitempty"`
	RejectReason   string     `json:"rejectReason,omitempty"`
	IdempotencyKey string     `json:"idempotencyKey,omitempty"`
	ReqFingerprint string     `json:"reqFingerprint,omitempty"`
	RefundStatus   string     `json:"refundStatus,omitempty"` // "" | "review_required" | "refunded"
	RefundRef      string     `json:"refundRef,omitempty"`
	RefundDecision string     `json:"refundDecision,omitempty"` // "" | "reversed" | "preserve_entitlement"
}

var ErrIdemConflict = errors.New("idempotency key reused with different request")

type PayUnmatched struct {
	ID             string    `json:"id"`
	Way            string    `json:"way"`
	AmountMinor    int64     `json:"amountMinor"`
	ReceivedAt     time.Time `json:"receivedAt"`
	Reference      string    `json:"reference"`
	AddedBy        string    `json:"addedBy"`
	CreatedAt      time.Time `json:"createdAt"`
	MatchedOrderID string    `json:"matchedOrderId,omitempty"`
}

type PayLedgerRow struct {
	ID            string    `json:"id"`
	OrderID       string    `json:"orderId"`
	Code          string    `json:"code"`
	Kind          string    `json:"kind"` // sale | partial | refund | adjustment
	Way           string    `json:"way"`
	Currency      string    `json:"currency"`
	ReceivedMinor int64     `json:"receivedMinor"`
	USDCents      int64     `json:"usdCents"`
	FeeMinor      int64     `json:"feeMinor"`
	Reference     string    `json:"reference"`
	AccountLast4  string    `json:"accountLast4"`
	Provider      string    `json:"provider"` // always "manual"
	CreatedBy     string    `json:"createdBy"`
	CreatedAt     time.Time `json:"createdAt"`
}

type PayAudit struct {
	At     time.Time `json:"at"`
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
	Target string    `json:"target"`
	Detail string    `json:"detail"`
}

type PaySettings struct {
	Prices           map[string]map[string]int64            `json:"prices"`               // plan -> way -> base minor units (legacy/devices==0)
	TierPrices       map[int]map[string]map[string]int64    `json:"tierPrices,omitempty"` // devices -> plan -> way -> base minor units
	WaysOn           map[string]bool                        `json:"waysOn"`
	DailyCapOrders   map[string]int                         `json:"dailyCapOrders"` // 0 = no cap
	Details          map[string]map[string]string           `json:"details"`        // way -> field -> value shown to customers
	WindowMin        int                                    `json:"windowMin"`
	ExtendMin        int                                    `json:"extendMin"`
	ClaimedHoldHours int                                    `json:"claimedHoldHours"`
	TZ               string                                 `json:"tz"`
	Version          int                                    `json:"version"`
}

// PayNotification is a durable, idempotent notification outbox entry stored
// inside payments.json atomically alongside the corresponding order transition.
// Delivery is at-least-once across process crashes; deterministic IDs prevent
// duplicate enqueue operations.
type PayNotification struct {
	ID          string     `json:"id"` // "<orderID>:<event>"
	OrderID     string     `json:"orderId"`
	Event       string     `json:"event"` // claim_admin | active_customer | rejected_customer | refunded_customer
	AccountKey  string     `json:"accountKey,omitempty"`
	ChatID      int64      `json:"chatId,omitempty"` // 0 means unresolved at enqueue time
	Text        string     `json:"text"`
	Attempts    int        `json:"attempts"`
	MaxAttempts int        `json:"maxAttempts,omitempty"`
	NextAttempt time.Time  `json:"nextAttempt"`
	SentAt      *time.Time `json:"sentAt,omitempty"`
	LastError   string     `json:"lastError,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
}

type PayTelegramLink struct {
	Code       string    `json:"code"`
	AccountRef string    `json:"account_ref"`
	TelegramID int64     `json:"telegram_id,omitempty"`
	ExpiresAt  time.Time `json:"expires_at"`
	Used       bool      `json:"used"`
}

type payState struct {
	Orders        map[string]*PayOrder        `json:"orders"`
	Unmatched     []*PayUnmatched             `json:"unmatched"`
	Ledger        []PayLedgerRow              `json:"ledger"`
	Audit         []PayAudit                  `json:"audit"`
	HashOwner     map[string]string           `json:"hashOwner"` // tx hash -> order id
	TelegramLinks map[string]*PayTelegramLink `json:"telegramLinks,omitempty"`
	Notifications []PayNotification           `json:"notifications,omitempty"`
	Settings      PaySettings                 `json:"settings"`
}

func defaultPaySettings() PaySettings {
	return PaySettings{
		Prices: map[string]map[string]int64{
			"1m":  {"usdt": 3000000},
			"3m":  {"usdt": 8000000},
			"12m": {"usdt": 24000000},
		},
		WaysOn:           map[string]bool{"usdt": true}, // sbp and ngn stay off until prices + details are set
		DailyCapOrders:   map[string]int{"sbp": 15},
		Details:          map[string]map[string]string{},
		WindowMin:        60,
		ExtendMin:        30,
		ClaimedHoldHours: 72,
		TZ:               "UTC",
		Version:          1,
	}
}

func newPayState() *payState {
	return &payState{
		Orders:        map[string]*PayOrder{},
		HashOwner:     map[string]string{},
		TelegramLinks: map[string]*PayTelegramLink{},
		Settings:      defaultPaySettings(),
	}
}

func (st *payState) fix() {
	if st.Orders == nil {
		st.Orders = map[string]*PayOrder{}
	}
	if st.HashOwner == nil {
		st.HashOwner = map[string]string{}
	}
	if st.TelegramLinks == nil {
		st.TelegramLinks = map[string]*PayTelegramLink{}
	}
	if st.Settings.Prices == nil {
		st.Settings = defaultPaySettings()
	}
	if st.Settings.WaysOn == nil {
		st.Settings.WaysOn = map[string]bool{}
	}
	if st.Settings.DailyCapOrders == nil {
		st.Settings.DailyCapOrders = map[string]int{}
	}
	if st.Settings.Details == nil {
		st.Settings.Details = map[string]map[string]string{}
	}
}

// ---------- service ----------

// PayEntitler is the only link to your existing account store.
// ExtendAccount must use: base = later of (now, current end); end = base + days; return end.
// ReduceAccount removes days (used by refunds); never below "now".
type PayEntitler interface {
	ExtendAccount(accountKey string, days int, now time.Time) (time.Time, error)
	ReduceAccount(accountKey string, days int, now time.Time) error
}

// PayDurableEntitler is optionally implemented by Store to provide atomic,
// receipt-backed day grants and compensating refunds across the two-file
// (state.json / payments.json) persistence boundary.
type PayDurableEntitler interface {
	ApplyDayGrantForOrder(orderID, accountKey string, days int, now time.Time) (GrantReceipt, bool, error)
	ApplyPlanGrantForOrderWithDuration(orderID, accountKey string, devices int, planCode string, durationDays int, now time.Time) (GrantReceipt, bool, error)
	ApplyRefundForOrder(orderID, accountKey, actor, reason string, now time.Time) (GrantReceipt, bool, error)
	GetGrantReceipt(orderID string) (GrantReceipt, bool)
}

type PayService struct {
	mu           sync.Mutex
	st           *payState
	path         string
	now          func() time.Time
	ent          PayEntitler
	Notify       func(event string, o PayOrder) // optional: "claim", "active", "partial", "rejected", "expired"
	ChatResolver func(accountKey string) int64  // optional: resolves customer Telegram chat ID
	AdminChatID  func() int64                   // optional: resolves owner Telegram chat ID
}

func NewPayService(path string, ent PayEntitler) (*PayService, error) {
	s := &PayService{path: path, ent: ent, now: time.Now, st: newPayState()}
	b, err := os.ReadFile(path)
	if err == nil {
		if uerr := json.Unmarshal(b, s.st); uerr != nil {
			return nil, fmt.Errorf("payment state file is corrupt: %w", uerr)
		}
		s.st.fix()
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return s, nil
}

// save writes atomically: temp file, fsync, rename. Caller holds s.mu.
func (s *PayService) save() error {
	b, err := json.MarshalIndent(s.st, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".pay-*.tmp")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}

func (s *PayService) notify(ev string, o PayOrder) {
	if s.Notify != nil {
		go s.Notify(ev, o)
	}
}

func (s *PayService) auditLocked(actor, action, target, detail string) {
	s.st.Audit = append(s.st.Audit, PayAudit{At: s.now(), Actor: actor, Action: action, Target: target, Detail: detail})
}

const payMaxNotificationAttempts = 10

func payBackoffDuration(attempts int) time.Duration {
	if attempts <= 1 {
		return 15 * time.Second
	}
	d := 15 * time.Second << (attempts - 1)
	if d > 30*time.Minute {
		return 30 * time.Minute
	}
	return d
}

// enqueueNotificationLocked appends a notification outbox row if its
// deterministic "<orderID>:<event>" ID does not already exist. Caller holds s.mu.
func (s *PayService) enqueueNotificationLocked(o *PayOrder, event string, chatID int64, text string, now time.Time) bool {
	if o == nil || strings.TrimSpace(o.ID) == "" || strings.TrimSpace(event) == "" {
		return false
	}
	id := o.ID + ":" + event
	for i := range s.st.Notifications {
		if s.st.Notifications[i].ID == id {
			return false
		}
	}
	if chatID == 0 {
		log.Printf("pay notification queued without chat_id (id=%s event=%s)", id, event)
	}
	s.st.Notifications = append(s.st.Notifications, PayNotification{
		ID:          id,
		OrderID:     o.ID,
		Event:       event,
		AccountKey:  o.AccountKey,
		ChatID:      chatID,
		Text:        text,
		MaxAttempts: payMaxNotificationAttempts,
		NextAttempt: now,
		CreatedAt:   now,
	})
	return true
}

func (s *PayService) resolveAdminChatID() int64 {
	if s.AdminChatID != nil {
		return s.AdminChatID()
	}
	return 0
}

func (s *PayService) resolveCustomerChatID(accountKey string) int64 {
	if id, ok := s.telegramForAccountLocked(accountKey); ok {
		return id
	}
	if s.ChatResolver != nil {
		return s.ChatResolver(accountKey)
	}
	return 0
}

// DispatchNotifications attempts delivery of all due, unsent outbox rows.
// Returns (sent, failed). Telegram failures never block entitlement fulfilment.
// FailedNotifications lists notifications that exhausted their attempts and
// were never delivered, so the Owner Console can alert on them.
func (s *PayService) FailedNotifications() []PayNotification {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []PayNotification{}
	for _, n := range s.st.Notifications {
		if n.SentAt != nil || n.LastError == "" {
			continue
		}
		maxA := n.MaxAttempts
		if maxA <= 0 {
			maxA = payMaxNotificationAttempts
		}
		if n.Attempts < maxA {
			continue
		}
		out = append(out, n)
	}
	return out
}

func (s *PayService) DispatchNotifications(sender func(chatID int64, text string) error) (sent, failed int) {
	if sender == nil {
		return 0, 0
	}
	s.mu.Lock()
	now := s.now()
	var due []int
	for i := range s.st.Notifications {
		n := &s.st.Notifications[i]
		if n.SentAt != nil {
			continue
		}
		maxA := n.MaxAttempts
		if maxA <= 0 {
			maxA = payMaxNotificationAttempts
		}
		if n.Attempts >= maxA {
			continue
		}
		if !n.NextAttempt.IsZero() && now.Before(n.NextAttempt) {
			continue
		}
		due = append(due, i)
	}
	type job struct {
		idx    int
		chatID int64
		text   string
		id     string
		event  string
		acct   string
	}
	jobs := make([]job, 0, len(due))
	for _, idx := range due {
		n := &s.st.Notifications[idx]
		cid := n.ChatID
		if cid == 0 {
			if n.Event == "claim_admin" {
				cid = s.resolveAdminChatID()
			} else if n.AccountKey != "" {
				cid = s.resolveCustomerChatID(n.AccountKey)
			}
			if cid != 0 {
				n.ChatID = cid
			}
		}
		jobs = append(jobs, job{idx: idx, chatID: cid, text: n.Text, id: n.ID, event: n.Event, acct: n.AccountKey})
	}
	s.mu.Unlock()

	if len(jobs) == 0 {
		return 0, 0
	}

	dirty := false
	for _, j := range jobs {
		var err error
		if j.chatID == 0 {
			err = errors.New("missing telegram chat id")
			log.Printf("pay notification skipped (missing chat id, id=%s event=%s)", j.id, j.event)
		} else {
			err = sender(j.chatID, j.text)
		}
		s.mu.Lock()
		n := &s.st.Notifications[j.idx]
		if n.SentAt == nil {
			t := s.now()
			n.Attempts++
			if err == nil {
				n.SentAt = &t
				n.LastError = ""
				sent++
			} else {
				n.LastError = err.Error()
				n.NextAttempt = t.Add(payBackoffDuration(n.Attempts))
				failed++
			}
			dirty = true
		}
		s.mu.Unlock()
	}
	if dirty {
		s.mu.Lock()
		if err := s.save(); err != nil {
			log.Printf("pay notification outbox save error: %v", err)
		}
		s.mu.Unlock()
	}
	return sent, failed
}

// ReconcileDurableReceipts recovers orders whose durable state.json receipt
// succeeded before payments.json was saved (either grant or refund). Safe to
// run repeatedly and never invents a grant or refund without a receipt.
func (s *PayService) ReconcileDurableReceipts() (repaired int, err error) {
	durable, ok := s.ent.(PayDurableEntitler)
	if !ok {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	changed := false
	for _, o := range s.st.Orders {
		if o == nil {
			continue
		}
		rec, found := durable.GetGrantReceipt(o.ID)
		if !found {
			continue
		}
		if rec.AccountKey != o.AccountKey {
			log.Printf("pay reconcile conflict: order %s account mismatch", o.ID)
			continue
		}
		recKind := rec.Kind
		if recKind == "" {
			recKind = "plan"
		}
		if o.Devices > 0 {
			expectedPlan := bpPlanCodeForDevices(o.Devices)
			if recKind != "plan" || rec.DeviceLimit != o.Devices || rec.PlanCode != expectedPlan {
				log.Printf("pay reconcile conflict: order %s tier/plan mismatch (kind=%s dev=%d plan=%s vs order dev=%d plan=%s)",
					o.ID, recKind, rec.DeviceLimit, rec.PlanCode, o.Devices, expectedPlan)
				continue
			}
		} else if recKind != "days" {
			// Historical Blueprint mirrored PayOrder has Devices==0 while the
			// durable receipt carries DeviceLimit>0 and PlanCode. Accept as valid
			// legacy compatibility without reinterpreting it as a new order.
			if recKind == "plan" && rec.DeviceLimit > 0 && rec.PlanCode != "" {
				// valid historical Blueprint plan receipt
			} else {
				log.Printf("pay reconcile conflict: order %s day-order matched non-day receipt kind=%s", o.ID, recKind)
				continue
			}
		}
		if rec.RefundedAt != nil {
			if o.Status != PayRefunded {
				if o.LedgerMinor > 0 {
					s.ledgerLocked(o, "refund", -o.LedgerMinor, "reconciler", now)
				}
				o.Status = PayRefunded
				if o.RejectReason == "" {
					o.RejectReason = rec.RefundReason
				}
				s.enqueueNotificationLocked(o, "refunded_customer", s.resolveCustomerChatID(o.AccountKey),
					fmt.Sprintf("Your NEVERDARK payment %s has been refunded.", o.Code), now)
				s.auditLocked("reconciler", "reconcile-refund", o.ID, o.Code)
				repaired++
				changed = true
			}
			continue
		}
		if o.Status != PayActive && o.Status != PayRefunded {
			target := o.ReceivedMinor
			if target <= 0 {
				target = o.TotalMinor
			}
			if post := target - o.LedgerMinor; post > 0 {
				s.ledgerLocked(o, "sale", post, "reconciler", now)
			}
			if o.ReceivedMinor <= 0 {
				o.ReceivedMinor = target
			}
			o.ShortfallMinor = 0
			recDays := rec.Days
			if recDays == 0 && recKind == "plan" {
				recDays = 30
			}
			o.CreditedDays = recDays
			o.Status = PayActive
			if o.ConfirmedBy == "" {
				o.ConfirmedBy = "reconciler"
			}
			if o.ConfirmedAt == nil {
				t := rec.GrantedAt
				o.ConfirmedAt = &t
			}
			e := rec.ExpiresAt
			o.EndsAt = &e
			s.enqueueNotificationLocked(o, "active_customer", s.resolveCustomerChatID(o.AccountKey),
				fmt.Sprintf("Payment confirmed for order %s. Access extended until %s.", o.Code, e.UTC().Format("2006-01-02")), now)
			s.auditLocked("reconciler", "reconcile-grant", o.ID, fmt.Sprintf("%s days=%d", o.Code, recDays))
			repaired++
			changed = true
		}
	}
	if changed {
		if err := s.save(); err != nil {
			return repaired, err
		}
	}
	return repaired, nil
}

func (s *PayService) loc() *time.Location {
	l, err := time.LoadLocation(s.st.Settings.TZ)
	if err != nil {
		return time.UTC
	}
	return l
}

func payRandInt(n int64) int64 {
	v, err := rand.Int(rand.Reader, big.NewInt(n))
	if err != nil {
		panic(err)
	}
	return v.Int64()
}

func payNewID(prefix string) string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return prefix + hex.EncodeToString(b)
}

func payPow10(n int) int64 {
	p := int64(1)
	for i := 0; i < n; i++ {
		p *= 10
	}
	return p
}

// PayFormat renders minor units for people: usdt "3.042", sbp "280.07", ngn "4757". No symbol.
func PayFormat(way string, minor int64) string {
	w, ok := payWays[way]
	if !ok {
		return fmt.Sprint(minor)
	}
	neg := ""
	if minor < 0 {
		neg = "-"
		minor = -minor
	}
	if w.Scale == 0 {
		return fmt.Sprintf("%s%d", neg, minor)
	}
	p := payPow10(w.Scale)
	whole, frac := minor/p, minor%p
	if w.ShowDec < w.Scale {
		frac /= payPow10(w.Scale - w.ShowDec)
	}
	return fmt.Sprintf("%s%d.%0*d", neg, whole, w.ShowDec, frac)
}

func payLast4(k string) string {
	if len(k) <= 4 {
		return k
	}
	return k[len(k)-4:]
}

func (s *PayService) holding(o *PayOrder, now time.Time) bool {
	switch o.Status {
	case PayCreated:
		return now.Before(o.ExpiresAt)
	case PayClaimed, PayPartial:
		return true
	}
	return false
}

// expireLocked: unclaimed orders expire at their deadline; claimed orders with no
// owner decision expire after ClaimedHoldHours. Both free their amount slot.
func (s *PayService) expireLocked(now time.Time) int {
	n := 0
	hold := time.Duration(s.st.Settings.ClaimedHoldHours) * time.Hour
	for _, o := range s.st.Orders {
		expire := false
		if o.Status == PayCreated && !now.Before(o.ExpiresAt) {
			expire = true
		}
		if o.Status == PayClaimed && o.ClaimedAt != nil && now.Sub(*o.ClaimedAt) > hold {
			expire = true
		}
		if expire {
			o.Status = PayExpired
			if o.TxHash != "" && s.st.HashOwner[o.TxHash] == o.ID {
				delete(s.st.HashOwner, o.TxHash)
			}
			s.auditLocked("system", "expire", o.ID, o.Code)
			n++
			s.notify("expired", *o)
		}
	}
	return n
}

// Expire runs the expiry job once. Call it every minute (see RunExpiry).
func (s *PayService) Expire() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.expireLocked(s.now())
	if n > 0 {
		return n, s.save()
	}
	return 0, nil
}

// RunExpiry blocks; run as: go svc.RunExpiry(stopCh, time.Minute)
func (s *PayService) RunExpiry(stop <-chan struct{}, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			s.Expire()
		}
	}
}

// ---------- customer actions ----------

// resolveBasePriceLocked returns the single authoritative base price in minor
// units for (devices, plan, way). It never falls back to a flat duration price
// when a specific device tier (devices > 0) has no configured tier price,
// preventing silent price mismatches between the displayed tier and the order.
func (s *PayService) resolveBasePriceLocked(plan, way string, devices int) (int64, error) {
	if devices == 0 {
		base := s.st.Settings.Prices[plan][way]
		if base <= 0 {
			return 0, ErrPayNoPrice
		}
		return base, nil
	}
	if byPlan, ok := s.st.Settings.TierPrices[devices]; ok {
		if byWay, ok := byPlan[plan]; ok {
			if base := byWay[way]; base > 0 {
				return base, nil
			}
		}
	}
	return 0, ErrPayNoPrice
}

// CreateOrder creates a day-based manual payment order (backward-compatible).
func (s *PayService) CreateOrder(acct, plan, way, network string) (PayOrder, error) {
	return s.createOrderCore(acct, plan, way, network, 0, "", "")
}

// CreateOrderForProduct creates an order with an immutable backend-computed
// product/price snapshot. Client-supplied prices are never accepted.
// devices may be 0 (legacy duration-only) or a known tier (1, 3, 5, 10) with an
// authoritative TierPrices entry configured in PaySettings.
func (s *PayService) CreateOrderForProduct(acct, plan, way, network string, devices int) (PayOrder, error) {
	o, _, err := s.CreateOrderWithIdempotency(acct, plan, way, network, devices, "")
	return o, err
}

// CreateOrderWithIdempotency enforces account-scoped idempotency on order
// creation. Same account + same key + same request fingerprint returns the
// original order (reused=true); a different fingerprint fails closed with
// ErrIdemConflict. Persistence failure rolls back the in-memory order.
func (s *PayService) CreateOrderWithIdempotency(acct, plan, way, network string, devices int, idemKey string) (PayOrder, bool, error) {
	if devices != 0 && !validPayTierDevices(devices) {
		return PayOrder{}, false, ErrPayBadPlan
	}
	idemKey = strings.TrimSpace(idemKey)
	fp := fmt.Sprintf("%s|%s|%s|%s|%d", acct, plan, way, network, devices)
	if idemKey != "" {
		s.mu.Lock()
		for _, existing := range s.st.Orders {
			if existing != nil && existing.AccountKey == acct && existing.IdempotencyKey == idemKey {
				if existing.ReqFingerprint != "" && existing.ReqFingerprint != fp {
					s.mu.Unlock()
					return PayOrder{}, false, ErrIdemConflict
				}
				cp := *existing
				s.mu.Unlock()
				return cp, true, nil
			}
		}
		s.mu.Unlock()
	}
	o, err := s.createOrderCore(acct, plan, way, network, devices, idemKey, fp)
	if err != nil {
		return PayOrder{}, false, err
	}
	return o, false, nil
}

func validPayTierDevices(devices int) bool {
	for _, t := range checkoutCatalog {
		if t.Devices == devices {
			return true
		}
	}
	return false
}

func (s *PayService) createOrderCore(acct, plan, way, network string, devices int, idemKey, fp string) (PayOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.expireLocked(now)

	// Re-check idempotency under lock to make concurrent duplicate requests atomic.
	if idemKey != "" {
		for _, existing := range s.st.Orders {
			if existing != nil && existing.AccountKey == acct && existing.IdempotencyKey == idemKey {
				if existing.ReqFingerprint != "" && existing.ReqFingerprint != fp {
					return PayOrder{}, ErrIdemConflict
				}
				return *existing, nil
			}
		}
	}

	days, ok := payPlanDays[plan]
	if !ok {
		return PayOrder{}, ErrPayBadPlan
	}
	w, ok := payWays[way]
	if !ok || !s.st.Settings.WaysOn[way] {
		return PayOrder{}, ErrPayWayOff
	}
	if acct == "" {
		return PayOrder{}, ErrPayNotFound
	}
	if revChecker, ok := s.ent.(interface{ IsAccountRevoked(string) bool }); ok && revChecker.IsAccountRevoked(acct) {
		return PayOrder{}, ErrAccountRevoked
	}
	base, err := s.resolveBasePriceLocked(plan, way, devices)
	if err != nil {
		return PayOrder{}, err
	}
	if way == "usdt" {
		switch network {
		case "":
			network = "bybit_uid"
		case "bybit_uid":
		default:
			return PayOrder{}, ErrPayBadNetwork
		}
		if !usdtNetworkReady(s.st.Settings.Details["usdt"], network) {
			return PayOrder{}, ErrPayNetworkNotSet
		}
	} else {
		network = ""
	}

	dayStart := now.In(s.loc())
	dayStart = time.Date(dayStart.Year(), dayStart.Month(), dayStart.Day(), 0, 0, 0, 0, dayStart.Location())
	openForAcct, today := 0, 0
	usedTotals := map[int64]bool{}
	usedCodes := map[string]bool{}
	for _, o := range s.st.Orders {
		if o.Way != way && o.AccountKey != acct {
			continue
		}
		if s.holding(o, now) {
			if o.AccountKey == acct {
				openForAcct++
			}
			if o.Way == way {
				usedTotals[o.TotalMinor] = true
			}
			usedCodes[o.Code] = true
		}
		if o.Way == way && o.Status != PayVoid && !o.CreatedAt.Before(dayStart) {
			today++
		}
	}
	if openForAcct >= payMaxOpenPerAccount {
		return PayOrder{}, ErrPayTooManyOpen
	}
	if c := s.st.Settings.DailyCapOrders[way]; c > 0 && today >= c {
		return PayOrder{}, ErrPayCapReached
	}

	// smallest unused offset for this way
	var offset int64
	for k := int64(1); k <= payMaxSlots; k++ {
		if !usedTotals[base+k*w.Step] {
			offset = k * w.Step
			break
		}
	}
	if offset == 0 {
		return PayOrder{}, ErrPayNoSlot
	}
	code := ""
	for i := 0; i < 200; i++ {
		c := fmt.Sprintf("NV-%d", 1000+payRandInt(9000))
		if !usedCodes[c] {
			code = c
			break
		}
	}
	if code == "" {
		return PayOrder{}, ErrPayNoSlot
	}

	o := &PayOrder{
		ID: payNewID("po_"), Code: code, AccountKey: acct, Plan: plan, Devices: devices, Days: days,
		Way: way, Network: network, Currency: w.Currency,
		BaseMinor: base, OffsetMinor: offset, TotalMinor: base + offset,
		PriceVersion: s.st.Settings.Version, Status: PayCreated, CreatedAt: now,
		ExpiresAt:      now.Add(time.Duration(s.st.Settings.WindowMin) * time.Minute),
		IdempotencyKey: idemKey, ReqFingerprint: fp,
	}
	prevAuditLen := len(s.st.Audit)
	s.st.Orders[o.ID] = o
	s.auditLocked("customer", "create", o.ID, fmt.Sprintf("%s %s %s %s", o.Code, plan, way, PayFormat(way, o.TotalMinor)))
	if err := s.save(); err != nil {
		delete(s.st.Orders, o.ID)
		s.st.Audit = s.st.Audit[:prevAuditLen]
		return PayOrder{}, err
	}
	return *o, nil
}

// Claim = the "I paid" button. note is the sender's Bybit UID or the transfer time.
func (s *PayService) Claim(id, acct, note string) (PayOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.expireLocked(now)
	o, ok := s.st.Orders[id]
	if !ok || o.AccountKey != acct {
		return PayOrder{}, ErrPayNotFound
	}
	switch o.Status {
	case PayCreated, PayExpired, PayRejected, PayPartial, PayClaimed:
	default:
		return *o, ErrPayBadState
	}
	note = strings.TrimSpace(note)
	if len(note) < 3 || len(note) > 80 {
		return *o, ErrPayBadNote
	}

	if o.Status == PayExpired || o.Status == PayRejected {
		o.LateClaim = true
		for _, x := range s.st.Orders {
			if x.ID != o.ID && x.Way == o.Way && x.TotalMinor == o.TotalMinor && s.holding(x, now) {
				o.Ambiguous = true
			}
		}
	}
	for _, u := range s.st.Unmatched {
		if u.MatchedOrderID == "" && u.Way == o.Way && u.AmountMinor == o.TotalMinor {
			o.LinkedUnID = u.ID
		}
	}
	t := now
	o.ClaimedAt = &t
	o.ClaimNote = note
	o.Status = PayClaimed
	o.RejectReason = ""
	s.enqueueNotificationLocked(o, "claim_admin", s.resolveAdminChatID(),
		fmt.Sprintf("PAYMENT CLAIM — %s (%s)\nWay: %s\nExpected: %s %s\nNote: %s\nKey: ...%s",
			o.Code, o.Plan, o.Way, PayFormat(o.Way, o.TotalMinor), o.Currency, o.ClaimNote, last4(o.AccountKey)), now)
	s.auditLocked("customer", "claim", o.ID, o.Code)
	err := s.save()
	s.notify("claim", *o)
	return *o, err
}

// Extend adds ExtendMin minutes once, in the last 15 minutes of the window.
func (s *PayService) Extend(id, acct string) (PayOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.expireLocked(now)
	o, ok := s.st.Orders[id]
	if !ok || o.AccountKey != acct {
		return PayOrder{}, ErrPayNotFound
	}
	if o.Status != PayCreated {
		return *o, ErrPayBadState
	}
	if o.Extended {
		return *o, ErrPayAlreadyExtend
	}
	if now.Add(15 * time.Minute).Before(o.ExpiresAt) {
		return *o, ErrPayTooEarly
	}
	o.ExpiresAt = o.ExpiresAt.Add(time.Duration(s.st.Settings.ExtendMin) * time.Minute)
	o.Extended = true
	s.auditLocked("customer", "extend", o.ID, o.Code)
	return *o, s.save()
}

func (s *PayService) Void(id, acct string) (PayOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(s.now())
	o, ok := s.st.Orders[id]
	if !ok || o.AccountKey != acct {
		return PayOrder{}, ErrPayNotFound
	}
	if o.Status != PayCreated {
		return *o, ErrPayBadState
	}
	o.Status = PayVoid
	s.auditLocked("customer", "void", o.ID, o.Code)
	return *o, s.save()
}

func (s *PayService) Get(id, acct string) (PayOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.expireLocked(s.now()) > 0 {
		s.save()
	}
	o, ok := s.st.Orders[id]
	if !ok || o.AccountKey != acct {
		return PayOrder{}, ErrPayNotFound
	}
	return *o, nil
}

func (s *PayService) ListForAccount(acct string) []PayOrder {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []PayOrder
	for _, o := range s.st.Orders {
		if o.AccountKey == acct {
			out = append(out, *o)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if len(out) > 10 {
		out = out[:10]
	}
	return out
}

// FindOrder resolves an order by exact ID or human-readable code (case-insensitive).
func (s *PayService) FindOrder(idOrCode string) (PayOrder, error) {
	q := strings.TrimSpace(idOrCode)
	if q == "" {
		return PayOrder{}, ErrPayNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if o, ok := s.st.Orders[q]; ok && o != nil {
		return *o, nil
	}
	for _, o := range s.st.Orders {
		if o != nil && strings.EqualFold(o.Code, q) {
			return *o, nil
		}
	}
	return PayOrder{}, ErrPayNotFound
}

// FindOrderForAccount resolves an order by ID or code strictly owned by acct.
func (s *PayService) FindOrderForAccount(acct, idOrCode string) (PayOrder, error) {
	o, err := s.FindOrder(idOrCode)
	if err != nil {
		return PayOrder{}, err
	}
	if o.AccountKey != acct {
		return PayOrder{}, ErrPayNotFound
	}
	return o, nil
}

// ListPendingClaims returns claimed, partial, and late-claim orders awaiting owner action.
func (s *PayService) ListPendingClaims() []PayOrder {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.expireLocked(s.now()) > 0 {
		_ = s.save()
	}
	var out []PayOrder
	for _, o := range s.st.Orders {
		if o != nil && (o.Status == PayClaimed || o.Status == PayPartial) {
			out = append(out, *o)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// ---------- authoritative Telegram account linking ----------

func (s *PayService) telegramForAccountLocked(acct string) (int64, bool) {
	for _, l := range s.st.TelegramLinks {
		if l != nil && l.Used && l.AccountRef == acct && l.TelegramID != 0 {
			return l.TelegramID, true
		}
	}
	return 0, false
}

func (s *PayService) accountForTelegramLocked(tgID int64) (string, bool) {
	if tgID == 0 {
		return "", false
	}
	for _, l := range s.st.TelegramLinks {
		if l != nil && l.Used && l.TelegramID == tgID {
			return l.AccountRef, true
		}
	}
	return "", false
}

// TelegramForAccount returns the linked Telegram user ID for acct, if any.
func (s *PayService) TelegramForAccount(acct string) (int64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.telegramForAccountLocked(acct)
}

// AccountForTelegram returns the linked NEVERDARK account key for tgID, if any.
func (s *PayService) AccountForTelegram(tgID int64) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.accountForTelegramLocked(tgID)
}

// LinkCode generates a single-use 8-char hex Telegram link code valid for 10 minutes.
// Supersedes any previously unused code for the same account.
func (s *PayService) LinkCode(acct string) (string, error) {
	acct = strings.TrimSpace(acct)
	if acct == "" {
		return "", errors.New("account key required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.TelegramLinks == nil {
		s.st.TelegramLinks = map[string]*PayTelegramLink{}
	}
	if _, already := s.telegramForAccountLocked(acct); already {
		return "", ErrLinkAlreadyLinked
	}
	for c, l := range s.st.TelegramLinks {
		if l != nil && l.AccountRef == acct && !l.Used {
			delete(s.st.TelegramLinks, c)
		}
	}
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	code := strings.ToUpper(hex.EncodeToString(b))
	s.st.TelegramLinks[code] = &PayTelegramLink{
		Code:       code,
		AccountRef: acct,
		ExpiresAt:  s.now().UTC().Add(10 * time.Minute),
	}
	if err := s.save(); err != nil {
		delete(s.st.TelegramLinks, code)
		return "", err
	}
	return code, nil
}

// LinkRedeem consumes code and binds telegramID to its account.
func (s *PayService) LinkRedeem(code string, telegramID int64) (string, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" || telegramID <= 0 {
		return "", ErrLinkCodeInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.TelegramLinks == nil {
		return "", ErrLinkCodeInvalid
	}
	l, ok := s.st.TelegramLinks[code]
	if !ok || l == nil {
		return "", ErrLinkCodeInvalid
	}
	if l.Used {
		return "", ErrLinkCodeUsed
	}
	if !s.now().UTC().Before(l.ExpiresAt) {
		return "", ErrLinkCodeExpired
	}
	if existingAcct, taken := s.accountForTelegramLocked(telegramID); taken && existingAcct != l.AccountRef {
		return "", ErrLinkTelegramTaken
	}
	if existingTG, linked := s.telegramForAccountLocked(l.AccountRef); linked && existingTG != telegramID {
		return "", ErrLinkAlreadyLinked
	}
	l.Used = true
	l.TelegramID = telegramID
	if err := s.save(); err != nil {
		l.Used = false
		l.TelegramID = 0
		return "", err
	}
	return l.AccountRef, nil
}

// LinkStatus reports linked state, Telegram ID, or remaining seconds on a pending code.
func (s *PayService) LinkStatus(acct string) (linked bool, tgID int64, pendingSec int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := s.telegramForAccountLocked(acct); ok {
		return true, id, 0
	}
	now := s.now().UTC()
	for _, l := range s.st.TelegramLinks {
		if l != nil && l.AccountRef == acct && !l.Used && now.Before(l.ExpiresAt) {
			rem := int(l.ExpiresAt.Sub(now).Seconds())
			if rem > pendingSec {
				pendingSec = rem
			}
		}
	}
	return false, 0, pendingSec
}

// MigrateBlueprintLinks imports bpState.Links from pay_blueprint.json into
// PayService.TelegramLinks. It is fail-closed on read errors, malformed JSON,
// invalid records, and conflicting duplicate Telegram IDs. It is idempotent and
// never overwrites existing PayService links or deletes the source file.
func (s *PayService) MigrateBlueprintLinks(bpPath string) (migrated int, err error) {
	if strings.TrimSpace(bpPath) == "" {
		return 0, nil
	}
	raw, err := os.ReadFile(bpPath)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("read blueprint links file: %w", err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return 0, errors.New("blueprint links file is empty")
	}
	var src struct {
		Links map[string]*PayTelegramLink `json:"links"`
	}
	if err := json.Unmarshal(raw, &src); err != nil {
		return 0, fmt.Errorf("decode blueprint links file: %w", err)
	}
	if len(src.Links) == 0 {
		return 0, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.TelegramLinks == nil {
		s.st.TelegramLinks = map[string]*PayTelegramLink{}
	}

	// Build map of existing used Telegram IDs -> account for conflict detection.
	seenTG := map[int64]string{}
	for _, l := range s.st.TelegramLinks {
		if l != nil && l.Used && l.TelegramID != 0 {
			seenTG[l.TelegramID] = l.AccountRef
		}
	}

	keys := make([]string, 0, len(src.Links))
	for k := range src.Links {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	added := map[string]*PayTelegramLink{}
	for _, k := range keys {
		l := src.Links[k]
		if l == nil {
			return 0, fmt.Errorf("invalid blueprint link entry for key %q: nil", k)
		}
		code := strings.ToUpper(strings.TrimSpace(l.Code))
		if code == "" {
			code = strings.ToUpper(strings.TrimSpace(k))
		}
		acct := strings.TrimSpace(l.AccountRef)
		if code == "" || acct == "" {
			return 0, fmt.Errorf("invalid blueprint link entry for key %q: missing code or account_ref", k)
		}
		if l.Used && l.TelegramID <= 0 {
			return 0, fmt.Errorf("invalid used blueprint link %q: missing telegram_id", code)
		}
		if l.Used {
			if prev, exists := seenTG[l.TelegramID]; exists && prev != acct {
				return 0, fmt.Errorf("%w: telegram_id %d linked to multiple accounts", ErrLinkTelegramTaken, l.TelegramID)
			}
			seenTG[l.TelegramID] = acct
		}
		// Idempotent: never overwrite existing PayService link.
		if _, exists := s.st.TelegramLinks[code]; exists {
			continue
		}
		cp := *l
		cp.Code = code
		cp.AccountRef = acct
		added[code] = &cp
	}

	if len(added) == 0 {
		return 0, nil
	}
	for c, l := range added {
		s.st.TelegramLinks[c] = l
	}
	if err := s.save(); err != nil {
		for c := range added {
			delete(s.st.TelegramLinks, c)
		}
		return 0, err
	}
	return len(added), nil
}

// ---------- owner actions ----------

func (s *PayService) ledgerLocked(o *PayOrder, kind string, minor int64, actor string, now time.Time) {
	usd := int64(0)
	if o.TotalMinor > 0 {
		usd = payPlanUSD[o.Plan] * 100 * minor / o.TotalMinor
	}
	s.st.Ledger = append(s.st.Ledger, PayLedgerRow{
		ID: payNewID("lg_"), OrderID: o.ID, Code: o.Code, Kind: kind, Way: o.Way, Currency: o.Currency,
		ReceivedMinor: minor, USDCents: usd, Reference: firstNonEmpty(o.TxHash, o.ClaimNote),
		AccountLast4: payLast4(o.AccountKey), Provider: "manual", CreatedBy: actor, CreatedAt: now,
	})
	o.LedgerMinor += minor
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// confirmLocked is idempotent: a second call on an active order changes nothing.
func (s *PayService) confirmLocked(o *PayOrder, actor string, received int64, now time.Time) (PayOrder, error) {
	switch o.Status {
	case PayActive:
		return *o, nil
	case PayRefunded, PayVoid:
		return *o, ErrPayBadState
	}
	if received <= 0 {
		received = o.TotalMinor
	}
	if received < o.TotalMinor {
		return *o, ErrPayUnderpaid
	}
	days := o.Days
	if received > o.TotalMinor+payWays[o.Way].Tol && o.BaseMinor > 0 {
		// Overpaid beyond tolerance: proportional extra days, capped at one extra plan length.
		// If the extra is above about $5, consider a refund instead (owner decision).
		extra := int64(o.Days) * (received - o.TotalMinor) / o.BaseMinor
		if extra > int64(o.Days) {
			extra = int64(o.Days)
		}
		days += int(extra)
	}
	var end time.Time
	var err error
	if durable, ok := s.ent.(PayDurableEntitler); ok {
		var rec GrantReceipt
		var derr error
		if o.Devices > 0 {
			rec, _, derr = durable.ApplyPlanGrantForOrderWithDuration(o.ID, o.AccountKey, o.Devices, bpPlanCodeForDevices(o.Devices), days, now)
		} else {
			rec, _, derr = durable.ApplyDayGrantForOrder(o.ID, o.AccountKey, days, now)
		}
		if derr != nil {
			return *o, derr
		}
		end = rec.ExpiresAt
		if rec.Days > 0 {
			days = rec.Days
		}
	} else {
		end, err = s.ent.ExtendAccount(o.AccountKey, days, now)
		if err != nil {
			return *o, err
		}
	}
	if post := received - o.LedgerMinor; post > 0 {
		s.ledgerLocked(o, "sale", post, actor, now)
	}
	o.ReceivedMinor, o.ShortfallMinor, o.CreditedDays = received, 0, days
	o.Status = PayActive
	o.ConfirmedBy = actor
	t := now
	o.ConfirmedAt = &t
	e := end
	o.EndsAt = &e
	s.enqueueNotificationLocked(o, "active_customer", s.resolveCustomerChatID(o.AccountKey),
		fmt.Sprintf("Payment confirmed for order %s. Access extended until %s.", o.Code, end.UTC().Format("2006-01-02")), now)
	s.auditLocked(actor, "confirm", o.ID, fmt.Sprintf("%s received %s days %d", o.Code, PayFormat(o.Way, received), days))
	s.notify("active", *o)
	return *o, nil
}

// Confirm: receivedMinor <= 0 means "I saw the exact total". For a top-up after a
// partial payment, pass the cumulative amount received.
func (s *PayService) Confirm(id, actor string, receivedMinor int64) (PayOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.expireLocked(now)
	o, ok := s.st.Orders[id]
	if !ok {
		return PayOrder{}, ErrPayNotFound
	}
	res, err := s.confirmLocked(o, actor, receivedMinor, now)
	if err != nil {
		return res, err
	}
	return res, s.save()
}

// ConfirmPartial: less than the total arrived. creditDays=true gives proportional days now;
// false keeps the order open (status partial) and shows the shortfall to the customer.
func (s *PayService) ConfirmPartial(id, actor string, receivedMinor int64, creditDays bool) (PayOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.expireLocked(now)
	o, ok := s.st.Orders[id]
	if !ok {
		return PayOrder{}, ErrPayNotFound
	}
	switch o.Status {
	case PayCreated, PayClaimed, PayPartial, PayExpired, PayRejected:
	default:
		return *o, ErrPayBadState
	}
	if receivedMinor <= 0 || receivedMinor >= o.TotalMinor {
		return *o, ErrPayBadAmount
	}
	days := 0
	if creditDays {
		days = int(int64(o.Days) * receivedMinor / o.TotalMinor)
		if days < 1 {
			return *o, ErrPayBadAmount
		}
	}
	// Nothing is recorded until access has been granted, and everything recorded
	// is undone if it cannot be saved.
	restore := s.snapshotLocked(o)
	record := func() {
		if receivedMinor > o.LedgerMinor {
			s.ledgerLocked(o, "partial", receivedMinor-o.LedgerMinor, actor, now)
		}
		o.ReceivedMinor = receivedMinor
		o.ShortfallMinor = o.TotalMinor - receivedMinor
	}
	event := "partial"
	if creditDays {
		var end time.Time
		var err error
		if durable, ok := s.ent.(PayDurableEntitler); ok {
			var rec GrantReceipt
			var derr error
			if o.Devices > 0 {
				rec, _, derr = durable.ApplyPlanGrantForOrderWithDuration(o.ID, o.AccountKey, o.Devices, bpPlanCodeForDevices(o.Devices), days, now)
			} else {
				rec, _, derr = durable.ApplyDayGrantForOrder(o.ID, o.AccountKey, days, now)
			}
			if derr != nil {
				return *o, derr
			}
			end = rec.ExpiresAt
			if rec.Days > 0 {
				days = rec.Days
			}
		} else {
			end, err = s.ent.ExtendAccount(o.AccountKey, days, now)
			if err != nil {
				return *o, err
			}
		}
		record()
		o.Status, o.CreditedDays, o.ConfirmedBy = PayActive, days, actor
		t, e := now, end
		o.ConfirmedAt, o.EndsAt = &t, &e
		s.enqueueNotificationLocked(o, "active_customer", s.resolveCustomerChatID(o.AccountKey),
			fmt.Sprintf("Partial payment credited for order %s (%d days). Access extended until %s.", o.Code, days, end.UTC().Format("2006-01-02")), now)
		s.auditLocked(actor, "confirm-partial-credit", o.ID, fmt.Sprintf("%s received %s days %d", o.Code, PayFormat(o.Way, receivedMinor), days))
		event = "active"
	} else {
		record()
		o.Status = PayPartial
		s.auditLocked(actor, "confirm-partial", o.ID, fmt.Sprintf("%s received %s short %s", o.Code, PayFormat(o.Way, receivedMinor), PayFormat(o.Way, o.ShortfallMinor)))
	}
	if err := s.save(); err != nil {
		restore()
		return *o, err
	}
	s.notify(event, *o)
	return *o, nil
}

func (s *PayService) Reject(id, actor, reason string) (PayOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(reason) == "" {
		return PayOrder{}, ErrPayNeedReason
	}
	s.expireLocked(s.now())
	o, ok := s.st.Orders[id]
	if !ok {
		return PayOrder{}, ErrPayNotFound
	}
	if (o.Status != PayCreated && o.Status != PayClaimed && o.Status != PayPartial && o.Status != PayExpired) || o.LedgerMinor > 0 {
		return *o, ErrPayBadState // money already posted: use Refund
	}
	o.Status, o.RejectReason = PayRejected, reason
	if o.TxHash != "" && s.st.HashOwner[o.TxHash] == o.ID {
		delete(s.st.HashOwner, o.TxHash) // released so the customer can send the right proof
	}
	s.enqueueNotificationLocked(o, "rejected_customer", s.resolveCustomerChatID(o.AccountKey),
		fmt.Sprintf("Payment order %s was rejected: %s", o.Code, reason), s.now())
	s.auditLocked(actor, "reject", o.ID, reason)
	s.notify("rejected", *o)
	return *o, s.save()
}

// RefundReview records an owner-reviewed external refund decision (e.g. for a
// device-tier plan grant where automatic entitlement clawback is unsafe).
// Requires explicit external confirmation (externalConfirmed=true) and a
// non-empty external reference and reason before marking the order PayRefunded.
func (s *PayService) RefundReview(id, actor, reason, externalRef, decision string, externalConfirmed bool) (PayOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reason = strings.TrimSpace(reason)
	externalRef = strings.TrimSpace(externalRef)
	if reason == "" {
		return PayOrder{}, ErrPayNeedReason
	}
	o, ok := s.st.Orders[id]
	if !ok {
		return PayOrder{}, ErrPayNotFound
	}
	if o.Status == PayRefunded {
		return *o, nil
	}
	if o.Status != PayActive && o.Status != PayPartial {
		return *o, ErrPayBadState
	}
	now := s.now()
	prev := *o
	prevLedgerLen := len(s.st.Ledger)
	prevAuditLen := len(s.st.Audit)
	prevNotifLen := len(s.st.Notifications)
	if !externalConfirmed {
		o.RefundStatus = "review_required"
		o.RefundRef = externalRef
		o.RejectReason = reason
		s.auditLocked(actor, "refund-review", o.ID, reason)
		if err := s.save(); err != nil {
			*o = prev
			s.st.Audit = s.st.Audit[:prevAuditLen]
			return *o, err
		}
		return *o, nil
	}
	if externalRef == "" {
		return *o, errors.New("external refund reference required")
	}
	if decision != "preserve_entitlement" {
		return *o, errors.New("unsupported refund decision")
	}
	if o.LedgerMinor > 0 {
		s.ledgerLocked(o, "refund", -o.LedgerMinor, actor, now)
	}
	o.Status = PayRefunded
	o.RefundStatus = "refunded"
	o.RefundRef = externalRef
	o.RefundDecision = decision
	o.RejectReason = reason
	s.enqueueNotificationLocked(o, "refunded_customer", s.resolveCustomerChatID(o.AccountKey),
		fmt.Sprintf("Your NEVERDARK payment %s has been refunded (ref: %s).", o.Code, externalRef), now)
	s.auditLocked(actor, "refund-reviewed", o.ID, fmt.Sprintf("ref=%s decision=%s reason=%s", externalRef, decision, reason))
	if err := s.save(); err != nil {
		*o = prev
		s.st.Ledger = s.st.Ledger[:prevLedgerLen]
		s.st.Audit = s.st.Audit[:prevAuditLen]
		s.st.Notifications = s.st.Notifications[:prevNotifLen]
		return *o, err
	}
	return *o, nil
}
// Idempotent when called repeatedly; uses ApplyRefundForOrder when available so
// unrelated paid time is preserved and later plan/tier changes fail closed with
// ErrRefundNeedsManual.
func (s *PayService) Refund(id, actor, reason string) (PayOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(reason) == "" {
		return PayOrder{}, ErrPayNeedReason
	}
	now := s.now()
	o, ok := s.st.Orders[id]
	if !ok {
		return PayOrder{}, ErrPayNotFound
	}
	if o.Status == PayRefunded {
		return *o, nil
	}
	if o.Status != PayActive && o.Status != PayPartial {
		return *o, ErrPayBadState
	}
	if o.CreditedDays > 0 {
		if durable, ok := s.ent.(PayDurableEntitler); ok {
			if _, _, err := durable.ApplyRefundForOrder(o.ID, o.AccountKey, actor, reason, now); err != nil {
				return *o, err
			}
		} else {
			if err := s.ent.ReduceAccount(o.AccountKey, o.CreditedDays, now); err != nil {
				return *o, err
			}
		}
	}
	if o.LedgerMinor > 0 {
		back := o.LedgerMinor
		s.ledgerLocked(o, "refund", -back, actor, now)
	}
	o.Status, o.RejectReason = PayRefunded, reason
	s.enqueueNotificationLocked(o, "refunded_customer", s.resolveCustomerChatID(o.AccountKey),
		fmt.Sprintf("Your NEVERDARK payment %s has been refunded.", o.Code), now)
	s.auditLocked(actor, "refund", o.ID, reason)
	return *o, s.save()
}

// ---------- unmatched payments inbox ----------

func (s *PayService) candidatesLocked(way string, amount int64, now time.Time) []PayOrder {
	var out []PayOrder
	hold := time.Duration(s.st.Settings.ClaimedHoldHours) * time.Hour
	for _, o := range s.st.Orders {
		if o.Way != way || o.TotalMinor != amount {
			continue
		}
		switch o.Status {
		case PayCreated, PayClaimed, PayPartial, PayRejected:
			out = append(out, *o)
		case PayExpired:
			if now.Sub(o.ExpiresAt) <= hold {
				out = append(out, *o)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

func (s *PayService) AddUnmatched(actor, way string, amount int64, receivedAt time.Time, ref string) (PayUnmatched, []PayOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := payWays[way]; !ok || amount <= 0 {
		return PayUnmatched{}, nil, ErrPayBadAmount
	}
	now := s.now()
	u := &PayUnmatched{ID: payNewID("um_"), Way: way, AmountMinor: amount, ReceivedAt: receivedAt, Reference: ref, AddedBy: actor, CreatedAt: now}
	s.st.Unmatched = append(s.st.Unmatched, u)
	s.auditLocked(actor, "unmatched-add", u.ID, fmt.Sprintf("%s %s", way, PayFormat(way, amount)))
	return *u, s.candidatesLocked(way, amount, now), s.save()
}

func (s *PayService) ListUnmatched() []PayUnmatched {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []PayUnmatched{}
	for _, u := range s.st.Unmatched {
		if u.MatchedOrderID == "" {
			out = append(out, *u)
		}
	}
	return out
}

func (s *PayService) MatchUnmatched(actor, unmatchedID, orderID string) (PayOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var u *PayUnmatched
	for _, x := range s.st.Unmatched {
		if x.ID == unmatchedID && x.MatchedOrderID == "" {
			u = x
		}
	}
	o, ok := s.st.Orders[orderID]
	if u == nil || !ok {
		return PayOrder{}, ErrPayNotFound
	}
	if o.Way != u.Way || o.TotalMinor != u.AmountMinor {
		return *o, ErrPayMismatch
	}
	u.MatchedOrderID = o.ID
	if o.ClaimNote == "" {
		o.ClaimNote = u.Reference
	}
	res, err := s.confirmLocked(o, actor, u.AmountMinor, now)
	if err != nil {
		u.MatchedOrderID = ""
		return res, err
	}
	s.auditLocked(actor, "unmatched-match", u.ID, o.ID)
	return res, s.save()
}

// ---------- owner reads ----------

func (s *PayService) Pending() []PayOrder {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.expireLocked(s.now()) > 0 {
		s.save()
	}
	out := []PayOrder{}
	for _, o := range s.st.Orders {
		if o.Status == PayClaimed || o.Status == PayPartial {
			out = append(out, *o)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].CreatedAt, out[j].CreatedAt
		if out[i].ClaimedAt != nil {
			a = *out[i].ClaimedAt
		}
		if out[j].ClaimedAt != nil {
			b = *out[j].ClaimedAt
		}
		return a.Before(b)
	})
	return out
}

func (s *PayService) GetAdmin(id string) (PayOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.st.Orders[id]
	if !ok {
		return PayOrder{}, ErrPayNotFound
	}
	return *o, nil
}

func (s *PayService) LedgerRows() []PayLedgerRow {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]PayLedgerRow(nil), s.st.Ledger...)
}

func (s *PayService) AuditRows() []PayAudit {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]PayAudit(nil), s.st.Audit...)
}

type PayWayTotals struct {
	Currency string `json:"currency"`
	Net      string `json:"net"`
	NetMinor int64  `json:"netMinor"`
	USDCents int64  `json:"usdCents"`
	Sales    int    `json:"sales"`
	Refunds  int    `json:"refunds"`
}

type PayDaySummary struct {
	Date           string                  `json:"date"`
	Ways           map[string]PayWayTotals `json:"ways"`
	OrdersByStatus map[string]int          `json:"ordersByStatus"`
}

// Summary for the 23:00 reconciliation. day is any time inside the wanted day (settings timezone).
func (s *PayService) Summary(day time.Time) PayDaySummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.loc()
	d := day.In(l)
	start := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, l)
	end := start.AddDate(0, 0, 1)
	out := PayDaySummary{Date: start.Format("2006-01-02"), Ways: map[string]PayWayTotals{}, OrdersByStatus: map[string]int{}}
	for _, r := range s.st.Ledger {
		if r.CreatedAt.Before(start) || !r.CreatedAt.Before(end) {
			continue
		}
		t := out.Ways[r.Way]
		t.Currency = r.Currency
		t.NetMinor += r.ReceivedMinor
		t.USDCents += r.USDCents
		if r.Kind == "sale" {
			t.Sales++
		}
		if r.Kind == "refund" {
			t.Refunds++
		}
		t.Net = PayFormat(r.Way, t.NetMinor)
		out.Ways[r.Way] = t
	}
	for _, o := range s.st.Orders {
		if !o.CreatedAt.Before(start) && o.CreatedAt.Before(end) {
			out.OrdersByStatus[o.Status]++
		}
	}
	return out
}

func (s *PayService) Settings() PaySettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, _ := json.Marshal(s.st.Settings)
	var c PaySettings
	json.Unmarshal(b, &c)
	return c
}

// UpdateSettings applies fn to a copy, validates, bumps the version, logs before/after.
func (s *PayService) UpdateSettings(actor string, fn func(*PaySettings)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	before, _ := json.Marshal(s.st.Settings)
	var c PaySettings
	json.Unmarshal(before, &c)
	fn(&c)
	if c.WindowMin < 10 || c.WindowMin > 240 || c.ExtendMin < 0 || c.ClaimedHoldHours < 1 {
		return ErrPayBadSettings
	}
	if _, err := time.LoadLocation(c.TZ); err != nil {
		return ErrPayBadSettings
	}
	for plan, m := range c.Prices {
		if _, ok := payPlanDays[plan]; !ok {
			return ErrPayBadSettings
		}
		for way, v := range m {
			if _, ok := payWays[way]; !ok || v < 0 {
				return ErrPayBadSettings
			}
		}
	}
	for dev, byPlan := range c.TierPrices {
		if !validPayTierDevices(dev) {
			return ErrPayBadSettings
		}
		for plan, byWay := range byPlan {
			if _, ok := payPlanDays[plan]; !ok {
				return ErrPayBadSettings
			}
			for way, v := range byWay {
				if _, ok := payWays[way]; !ok || v <= 0 {
					return ErrPayBadSettings
				}
			}
		}
	}
	for way, on := range c.WaysOn {
		if _, ok := payWays[way]; !ok {
			return ErrPayBadSettings
		}
		if on { // a way can only be switched on when the sold plan has a price
			priced := c.Prices[pricePlan][way] > 0
			for _, t := range priceTiers {
				if c.TierPrices[t.Devices][pricePlan][way] > 0 {
					priced = true
				}
			}
			if !priced {
				return ErrPayBadSettings
			}
		}
	}
	prevNorm := s.st.Settings
	prevNorm.Version = 0
	nextNorm := c
	nextNorm.Version = 0
	prevCanon, _ := json.Marshal(prevNorm)
	nextCanon, _ := json.Marshal(nextNorm)
	if string(prevCanon) == string(nextCanon) {
		return nil
	}
	prevSettings := s.st.Settings
	prevAuditLen := len(s.st.Audit)
	c.Version = s.st.Settings.Version + 1
	s.st.Settings = c
	s.st.fix()
	after, _ := json.Marshal(c)
	s.auditLocked(actor, "settings", "settings", fmt.Sprintf("before=%s after=%s", before, after))
	if err := s.save(); err != nil {
		s.st.Settings = prevSettings
		s.st.Audit = s.st.Audit[:prevAuditLen]
		return err
	}
	return nil
}

// ---------- views ----------

type PayOrderView struct {
	ID              string            `json:"id"`
	Code            string            `json:"code"`
	Plan            string            `json:"plan"`
	Devices         int               `json:"devices,omitempty"`
	Way             string            `json:"way"`
	Network         string            `json:"network,omitempty"`
	Currency        string            `json:"currency"`
	Status          string            `json:"status"`
	Amount          string            `json:"amount"` // exact number to type, no symbol
	AmountMinor     int64             `json:"amountMinor"`
	ExpiresAt       time.Time         `json:"expiresAt"`
	CanExtend       bool              `json:"canExtend"`
	ShortfallAmount string            `json:"shortfallAmount,omitempty"`
	RejectReason    string            `json:"rejectReason,omitempty"`
	EndsAt          *time.Time        `json:"endsAt,omitempty"`
	PayTo           map[string]string `json:"payTo"`
	Notice          string            `json:"notice"`
}

func (s *PayService) View(o PayOrder) PayOrderView {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	v := PayOrderView{
		ID: o.ID, Code: o.Code, Plan: o.Plan, Devices: o.Devices, Way: o.Way, Network: o.Network, Currency: o.Currency,
		Status: o.Status, Amount: PayFormat(o.Way, o.TotalMinor), AmountMinor: o.TotalMinor,
		ExpiresAt: o.ExpiresAt, RejectReason: o.RejectReason, EndsAt: o.EndsAt, Notice: payNotice,
		CanExtend: o.Status == PayCreated && !o.Extended && now.Before(o.ExpiresAt) && !now.Add(15*time.Minute).Before(o.ExpiresAt),
		PayTo:     map[string]string{},
	}
	if o.ShortfallMinor > 0 && o.Status == PayPartial {
		v.ShortfallAmount = PayFormat(o.Way, o.ShortfallMinor)
	}
	d := s.st.Settings.Details[o.Way]
	if o.Way == "usdt" {
		v.PayTo["bybit_uid"] = d["bybit_uid"]
	} else {
		for k, val := range d {
			v.PayTo[k] = val
		}
	}
	return v
}

// WhatToLook is the plain line shown to the owner under each claim.
func PayWhatToLook(o PayOrder) string {
	amt := PayFormat(o.Way, o.TotalMinor)
	switch {
	case o.Way == "usdt":
		return fmt.Sprintf("Bybit > Assets > Transfer history > %s USDT, sender UID %s, status Success, inside the window.", amt, o.ClaimNote)
	case o.Way == "sbp":
		return fmt.Sprintf("Bank app > incoming > %s RUB with kopecks, comment %s, inside the window.", amt, o.Code)
	default:
		return fmt.Sprintf("Bank alert > NGN %s, narration %s, inside the window.", amt, o.Code)
	}
}

// ErrPayMirrorConflict is returned when an existing PayService order or sale
// ledger entry contradicts the authoritative Blueprint order or GrantReceipt.
var ErrPayMirrorConflict = errors.New("payment mirror integrity conflict")

func validateMirrorOrderWithReceipt(o *bpOrder, receipt GrantReceipt) error {
	wantPlan := bpPlanCodeForDevices(o.Devices)
	if receipt.OrderID != o.ID ||
		receipt.AccountKey != o.AccountRef ||
		receipt.PlanCode != wantPlan ||
		receipt.DeviceLimit != o.Devices ||
		receipt.ExpiresAt.IsZero() ||
		receipt.GrantedAt.IsZero() {
		return fmt.Errorf("%w: blueprint order %s contradicts grant receipt", ErrPayMirrorConflict, o.ID)
	}
	return nil
}

func validateMirrorPayOrder(existing *PayOrder, o *bpOrder, receipt GrantReceipt, wantWay string) error {
	if existing == nil ||
		existing.ID != receipt.OrderID ||
		existing.AccountKey != receipt.AccountKey ||
		existing.Plan != receipt.PlanCode ||
		existing.Days != o.PeriodDays ||
		existing.Way != wantWay ||
		existing.Currency != o.Currency ||
		existing.TotalMinor != o.AmountMinor {
		return fmt.Errorf("%w: order %s metadata mismatch", ErrPayMirrorConflict, o.ID)
	}
	if existing.TxHash != o.TxID {
		return fmt.Errorf("%w: order %s tx mismatch", ErrPayMirrorConflict, o.ID)
	}
	if existing.EndsAt == nil || !existing.EndsAt.Equal(receipt.ExpiresAt) {
		return fmt.Errorf("%w: order %s expiry mismatch", ErrPayMirrorConflict, o.ID)
	}
	if existing.ConfirmedAt != nil && !existing.ConfirmedAt.Equal(receipt.GrantedAt) {
		return fmt.Errorf("%w: order %s grant timestamp mismatch", ErrPayMirrorConflict, o.ID)
	}
	return nil
}

func validateSaleLedgerRow(row PayLedgerRow, o *bpOrder, receipt GrantReceipt, wantWay string) error {
	if row.OrderID != o.ID ||
		row.Kind != "sale" ||
		row.Code != o.Code ||
		row.Way != wantWay ||
		row.Currency != o.Currency ||
		row.ReceivedMinor != o.AmountMinor ||
		row.AccountLast4 != payLast4(receipt.AccountKey) {
		return fmt.Errorf("%w: order %s sale ledger row mismatch", ErrPayMirrorConflict, o.ID)
	}
	if o.TxID != "" && row.Reference != o.TxID {
		return fmt.Errorf("%w: order %s sale ledger tx mismatch", ErrPayMirrorConflict, o.ID)
	}
	return nil
}

// RecordBlueprintSale records a verified, owner-confirmed blueprint order in
// PayService (mirrored order + single sale ledger row) without re-extending
// the store expiry (already applied by ApplyPlanGrantForOrder).
//
// Validates both the mirrored PayOrder and the sale ledger row against the
// authoritative Blueprint order and durable GrantReceipt across all states:
//   - A: active PayOrder + 1 matching sale row -> idempotent nil
//   - B: active PayOrder + 1 contradictory sale row -> ErrPayMirrorConflict
//   - C: active PayOrder + 0 sale rows -> validate order, append missing row
//   - D: non-active PayOrder + 1 sale row (or 0 rows) -> ErrPayMirrorConflict
//   - E: missing PayOrder + 1 sale row -> validate row, reconstruct order if valid
//   - F: >1 sale rows -> ErrPayMirrorConflict
//
// Rolls back all in-memory mutations if s.save() fails.
func (s *PayService) RecordBlueprintSale(o *bpOrder, receipt GrantReceipt, actor string) error {
	if o == nil {
		return errors.New("order required")
	}
	if err := validateMirrorOrderWithReceipt(o, receipt); err != nil {
		return err
	}
	wantWay := bpWayForCurrency(o.Currency)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.Orders == nil {
		s.st.Orders = make(map[string]*PayOrder)
	}
	if s.st.HashOwner == nil {
		s.st.HashOwner = make(map[string]string)
	}

	var saleRows []PayLedgerRow
	for _, row := range s.st.Ledger {
		if row.OrderID == o.ID && row.Kind == "sale" {
			saleRows = append(saleRows, row)
		}
	}
	// Case F: duplicate sale ledger rows always fail closed.
	if len(saleRows) > 1 {
		return fmt.Errorf("%w: order %s has %d sale ledger rows", ErrPayMirrorConflict, o.ID, len(saleRows))
	}
	hasSaleRow := len(saleRows) == 1

	existing, hasOrder := s.st.Orders[o.ID]
	if hasOrder && existing != nil {
		// Case D: never overwrite a non-active order (with or without a sale row).
		if existing.Status != PayActive {
			return fmt.Errorf("%w: order %s exists with non-active status %s", ErrPayMirrorConflict, o.ID, existing.Status)
		}
		if err := validateMirrorPayOrder(existing, o, receipt, wantWay); err != nil {
			return err
		}
		if hasSaleRow {
			// Case B: contradictory sale row fails closed.
			if err := validateSaleLedgerRow(saleRows[0], o, receipt, wantWay); err != nil {
				return err
			}
			// Case A: active order + 1 matching sale row -> idempotent success.
			return nil
		}
		// Case C: active matching PayOrder + 0 sale rows -> append missing row below.
	} else if hasSaleRow {
		// Case E: no PayOrder + 1 sale row -> validate before reconstructing order.
		if err := validateSaleLedgerRow(saleRows[0], o, receipt, wantWay); err != nil {
			return err
		}
	}

	// Snapshot in-memory state so a save failure leaves memory consistent with disk.
	var prevOrderCopy PayOrder
	if hasOrder && existing != nil {
		prevOrderCopy = *existing
	}
	prevLedgerLen := len(s.st.Ledger)
	prevAuditLen := len(s.st.Audit)
	prevHashOwner, hadHashOwner := "", false
	if o.TxID != "" {
		prevHashOwner, hadHashOwner = s.st.HashOwner[o.TxID]
		if hadHashOwner && prevHashOwner != o.ID {
			return ErrPayHashUsed
		}
		s.st.HashOwner[o.TxID] = o.ID
	}

	t := receipt.GrantedAt
	e := receipt.ExpiresAt
	po := existing
	if !hasOrder || po == nil {
		po = &PayOrder{
			ID: receipt.OrderID, Code: o.Code, AccountKey: receipt.AccountKey,
			Plan: receipt.PlanCode, Days: o.PeriodDays,
			Way: wantWay, Network: o.Method, Currency: o.Currency,
			BaseMinor: o.AmountMinor, TotalMinor: o.AmountMinor,
			ReceivedMinor: o.AmountMinor, CreditedDays: o.PeriodDays,
			Status: PayActive, CreatedAt: o.CreatedAt, ExpiresAt: o.ExpiresAt,
			ConfirmedBy: actor, ConfirmedAt: &t, EndsAt: &e,
			TxHash: o.TxID, ClaimNote: "blueprint order " + o.Code,
		}
		s.st.Orders[o.ID] = po
	}
	if !hasSaleRow {
		s.ledgerLocked(po, "sale", o.AmountMinor, actor, receipt.GrantedAt)
	}
	s.auditLocked(actor, "confirm", o.ID, fmt.Sprintf("%s %s %s blueprint-grant", o.Code, po.Plan, po.Currency))

	if err := s.save(); err != nil {
		if hasOrder && existing != nil {
			*existing = prevOrderCopy
			s.st.Orders[o.ID] = existing
		} else {
			delete(s.st.Orders, o.ID)
		}
		s.st.Ledger = s.st.Ledger[:prevLedgerLen]
		s.st.Audit = s.st.Audit[:prevAuditLen]
		if o.TxID != "" {
			if hadHashOwner {
				s.st.HashOwner[o.TxID] = prevHashOwner
			} else {
				delete(s.st.HashOwner, o.TxID)
			}
		}
		return err
	}
	return nil
}

// snapshotLocked returns a function that puts an order, and the ledger, audit and
// notification rows added after this call, back as they were. The caller holds s.mu.
// Access already granted stays granted: retrying reuses the durable grant for the order.
func (s *PayService) snapshotLocked(o *PayOrder) func() {
	before := *o
	ledger, audit, notes := len(s.st.Ledger), len(s.st.Audit), len(s.st.Notifications)
	return func() {
		*o = before
		s.st.Ledger = s.st.Ledger[:ledger]
		s.st.Audit = s.st.Audit[:audit]
		s.st.Notifications = s.st.Notifications[:notes]
	}
}
