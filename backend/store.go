package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Device struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Platform   string    `json:"platform"`
	LastActive time.Time `json:"lastActive"`
}

type Account struct {
	PaidDeviceLimit  int       `json:"paidDeviceLimit,omitempty"`
	GrandfatherUntil time.Time `json:"grandfatherUntil,omitempty"`
	GrandfatherLimit int       `json:"grandfatherLimit,omitempty"`
	Key              string    `json:"key"`
	PlanCode         string    `json:"planCode"`
	ExpiresAt        time.Time `json:"expiresAt"`
	TrialClaimed     bool      `json:"trialClaimed"`
	Revoked          bool      `json:"revoked,omitempty"`
	Devices          []Device  `json:"devices"`
	CreatedAt        time.Time `json:"createdAt"`
	// Subscription link for other clients (Happ, V2RayTun, Hiddify). SubUUID
	// is this customer's own key on the exit nodes, so it stops working when
	// the account expires and can be replaced without touching anyone else.
	SubToken string `json:"subToken,omitempty"`
	SubUUID  string `json:"subUuid,omitempty"`
}

type GiftVoucher struct {
	Code   string    `json:"code"`
	Days   int       `json:"days"`
	UsedBy string    `json:"usedBy,omitempty"`
	UsedAt time.Time `json:"usedAt,omitempty"`
}

type Order struct {
	ID          string    `json:"id"`
	AccountKey  string    `json:"accountKey"`
	PlanCode    string    `json:"planCode"`
	Currency    string    `json:"currency"`
	Provider    string    `json:"provider"`
	AmountCents int64     `json:"amountCents"`
	Days        int       `json:"days"`
	Status      string    `json:"status"` // waiting | confirming | active | failed
	CheckoutURL string    `json:"checkoutUrl,omitempty"`
	ProviderRef string    `json:"providerRef,omitempty"`
	TxHash      string    `json:"txHash,omitempty"`
	Network     string    `json:"network,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
}

type ExitNode struct {
	CountryCode string `json:"countryCode"`
	CountryName string `json:"countryName"`
	City        string `json:"city"`
	URI         string `json:"uri"`
	Status      string `json:"status"` // Working | Restricted | Unknown | Dark
	LatencyMs   int    `json:"latencyMs"`
}

type WeatherReport struct {
	CountryCode string    `json:"countryCode"`
	Status      string    `json:"status"`
	LatencyMs   int       `json:"latencyMs"`
	ReportedAt  time.Time `json:"reportedAt"`
}

type GrantReceipt struct {
	OrderID          string     `json:"orderId"`
	Kind             string     `json:"kind,omitempty"` // "plan" (default) | "days"
	AccountKey       string     `json:"accountKey"`
	PlanCode         string     `json:"planCode,omitempty"`
	DeviceLimit      int        `json:"deviceLimit,omitempty"`
	Days             int        `json:"days,omitempty"`
	PreviousExpiry   time.Time  `json:"previousExpiry"`
	ExpiresAt        time.Time  `json:"expiresAt"`
	GrandfatherUntil time.Time  `json:"grandfatherUntil,omitempty"`
	GrandfatherLimit int        `json:"grandfatherLimit,omitempty"`
	GrantedAt        time.Time  `json:"grantedAt"`
	RefundedAt       *time.Time `json:"refundedAt,omitempty"`
	RefundActor      string     `json:"refundActor,omitempty"`
	RefundReason     string     `json:"refundReason,omitempty"`
}

var (
	ErrGrantConflict     = errors.New("grant order id conflict")
	ErrGrantNotFound     = errors.New("grant receipt not found")
	ErrRefundNeedsManual = errors.New("refund requires manual owner adjustment")
	ErrAccountRevoked    = errors.New("account is revoked")
)

type EntitlementEvent struct {
	ID             string    `json:"id"`
	AccountKey     string    `json:"accountKey"`
	Kind           string    `json:"kind"` // trial | paid_plan | day_grant | owner_adjust | code_redeem | reset_devices | revoke | refund
	DaysDelta      int       `json:"daysDelta,omitempty"`
	PreviousExpiry time.Time `json:"previousExpiry,omitempty"`
	ExpiresAt      time.Time `json:"expiresAt,omitempty"`
	PreviousPlan   string    `json:"previousPlan,omitempty"`
	PlanCode       string    `json:"planCode,omitempty"`
	PreviousLimit  int       `json:"previousLimit,omitempty"`
	DeviceLimit    int       `json:"deviceLimit,omitempty"`
	Actor          string    `json:"actor"`
	Reason         string    `json:"reason,omitempty"`
	RefID          string    `json:"refId,omitempty"`
	At             time.Time `json:"at"`
}

type PersistedState struct {
	CheckoutOrders    map[string]*checkoutOrder `json:"checkoutOrders,omitempty"`
	Accounts          map[string]*Account       `json:"accounts"`
	Vouchers          map[string]*GiftVoucher   `json:"vouchers"`
	Orders            map[string]*Order         `json:"orders"`
	GrantReceipts     map[string]*GrantReceipt  `json:"grantReceipts,omitempty"`
	EntitlementEvents []EntitlementEvent        `json:"entitlementEvents,omitempty"`
	UsedTxHashes      map[string]string         `json:"usedTxHashes"`
	Nodes             []ExitNode                `json:"nodes"`
	Weather           []WeatherReport           `json:"weather"`
	// TrialDevices records every device ID that has been given a free trial,
	// so a device gets one trial however many accounts it registers.
	TrialDevices map[string]time.Time `json:"trialDevices"`
	// TrialIPDaily stores keyed-HMAC IP hashes ("YYYY-MM-DD:<hmac>") -> count.
	// Raw IP addresses are never persisted.
	TrialIPDaily map[string]int `json:"trialIpDaily,omitempty"`
}

type Store struct {
	mu       sync.Mutex
	filePath string
	state    PersistedState
}

func NewStore(filePath string) (*Store, error) {
	s := &Store{
		filePath: filePath,
		state: PersistedState{
			Accounts:      make(map[string]*Account),
			Vouchers:      make(map[string]*GiftVoucher),
			Orders:        make(map[string]*Order),
			GrantReceipts: make(map[string]*GrantReceipt),
			UsedTxHashes:  make(map[string]string),
		},
	}
	if filePath != "" {
		if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
			return nil, err
		}
		if data, err := os.ReadFile(filePath); err == nil && len(data) > 0 {
			if uerr := json.Unmarshal(data, &s.state); uerr != nil {
				return nil, fmt.Errorf("state file is corrupt: %w", uerr)
			}
			if s.state.Accounts == nil {
				s.state.Accounts = make(map[string]*Account)
			}
			if s.state.Vouchers == nil {
				s.state.Vouchers = make(map[string]*GiftVoucher)
			}
			if s.state.Orders == nil {
				s.state.Orders = make(map[string]*Order)
			}
			if s.state.GrantReceipts == nil {
				s.state.GrantReceipts = make(map[string]*GrantReceipt)
			}
			if s.state.UsedTxHashes == nil {
				s.state.UsedTxHashes = make(map[string]string)
			}
		}
	}
	s.backfillTrialDevices()
	return s, nil
}

func (s *Store) saveLocked() {
	_ = s.persistStateLocked()
}

func randomGroup(n int) string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	out := make([]byte, n)
	for i := range buf {
		out[i] = alphabet[int(buf[i])%len(alphabet)]
	}
	return string(out)
}

func generateAccountKey() string {
	return fmt.Sprintf("ND-%s-%s-%s-%s", randomGroup(4), randomGroup(4), randomGroup(4), randomGroup(4))
}

func generateOrderID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "ord_" + hex.EncodeToString(b)
}

// backfillTrialDevices marks the devices of accounts made before
// TrialDevices existed, so they cannot claim a second trial after the upgrade.
func (s *Store) backfillTrialDevices() {
	if s.state.TrialDevices == nil {
		s.state.TrialDevices = make(map[string]time.Time)
	}
	for _, acc := range s.state.Accounts {
		if !acc.TrialClaimed {
			continue
		}
		for _, d := range acc.Devices {
			if d.ID == "" {
				continue
			}
			if _, ok := s.state.TrialDevices[d.ID]; !ok {
				s.state.TrialDevices[d.ID] = acc.CreatedAt
			}
		}
	}
}

// DeviceHadTrial reports whether this device ID was already given a free trial.
// An empty ID counts as used: the server would invent a fresh one each time.
func (s *Store) DeviceHadTrial(deviceID string) bool {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.state.TrialDevices[deviceID]
	return ok
}

// RegisterAccount creates an account with the 72-hour trial (used by tests and
// internal callers). The public endpoint uses RegisterAccountWithTrial.
func (s *Store) RegisterAccount(deviceID, deviceName, platform string) *Account {
	return s.RegisterAccountWithTrial(deviceID, deviceName, platform, true)
}

// RegisterAccountWithTrial creates an account. The trial is given only when
// grantTrial is true and the device has not had one; otherwise the account
// starts expired (plan NONE) and becomes active once a plan or gift is applied.
func (s *Store) RegisterAccountWithTrial(deviceID, deviceName, platform string, grantTrial bool) *Account {
	acc, _ := s.RegisterAccountWithTrialErr(deviceID, deviceName, platform, grantTrial)
	return acc
}

// trialIPHash returns a privacy-preserving daily bucket key "YYYY-MM-DD:<hmac>".
// Raw IP addresses are never persisted to state.json.
func trialIPHash(ip, secret string, now time.Time) string {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		ip = "unknown"
	}
	if secret == "" {
		secret = "neverdark-trial-ip-default"
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ip))
	day := now.UTC().Format("2006-01-02")
	return day + ":" + hex.EncodeToString(mac.Sum(nil))[:24]
}

// RegisterAccountWithTrialAndIPErr atomically persists the new account,
// trial device claim, trial entitlement event, and keyed-HMAC daily IP counter.
// If persistence fails, all four mutations are rolled back.
func (s *Store) RegisterAccountWithTrialAndIPErr(deviceID, deviceName, platform, ip, hmacSecret string, maxPerIP int) (*Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	deviceID = strings.TrimSpace(deviceID)
	grantTrial := true
	rawHadTrial := false
	if deviceID == "" {
		grantTrial = false
		rawHadTrial = true
	} else {
		if _, used := s.state.TrialDevices[deviceID]; used {
			grantTrial = false
			rawHadTrial = true
		}
	}
	if s.state.TrialIPDaily == nil {
		s.state.TrialIPDaily = make(map[string]int)
	}
	ipKey := trialIPHash(ip, hmacSecret, now)
	prevIPCount := s.state.TrialIPDaily[ipKey]
	ipIncremented := false
	if grantTrial && maxPerIP > 0 {
		if prevIPCount >= maxPerIP {
			grantTrial = false
		} else {
			s.state.TrialIPDaily[ipKey] = prevIPCount + 1
			ipIncremented = true
		}
	}

	if deviceID == "" {
		deviceID = "dev_" + randomGroup(8)
	}
	if deviceName == "" {
		deviceName = "Android Device"
	}
	if platform == "" {
		platform = "android"
	}

	key := generateAccountKey()
	planCode, expires := "NONE", now
	if grantTrial {
		planCode, expires = "TRIAL", now.Add(72*time.Hour)
		s.state.TrialDevices[deviceID] = now
	}
	acc := &Account{
		Key:          key,
		PlanCode:     planCode,
		ExpiresAt:    expires,
		TrialClaimed: grantTrial,
		Devices: []Device{
			{
				ID:         deviceID,
				Name:       deviceName,
				Platform:   platform,
				LastActive: now,
			},
		},
		CreatedAt: now,
	}
	s.state.Accounts[key] = acc
	evLen := len(s.state.EntitlementEvents)
	if grantTrial {
		s.state.EntitlementEvents = append(s.state.EntitlementEvents, EntitlementEvent{
			ID:         "trial:" + key,
			AccountKey: key,
			Kind:       "trial",
			DaysDelta:  3,
			ExpiresAt:  expires,
			PlanCode:   "TRIAL",
			Actor:      "system",
			Reason:     "default 72h trial",
			At:         now,
		})
	}
	if err := s.persistStateLocked(); err != nil {
		delete(s.state.Accounts, key)
		if grantTrial && !rawHadTrial {
			delete(s.state.TrialDevices, deviceID)
		}
		if ipIncremented {
			if prevIPCount == 0 {
				delete(s.state.TrialIPDaily, ipKey)
			} else {
				s.state.TrialIPDaily[ipKey] = prevIPCount
			}
		}
		s.state.EntitlementEvents = s.state.EntitlementEvents[:evLen]
		return nil, err
	}
	return acc, nil
}

// RegisterAccountWithTrialErr persists the account, trial claim, and
// entitlement event atomically, rolling back in-memory state if saving fails.
func (s *Store) RegisterAccountWithTrialErr(deviceID, deviceName, platform string, grantTrial bool) (*Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	deviceID = strings.TrimSpace(deviceID)
	rawHadTrial := false
	if deviceID != "" {
		if _, used := s.state.TrialDevices[deviceID]; used {
			grantTrial = false
			rawHadTrial = true
		}
	}

	if deviceID == "" {
		deviceID = "dev_" + randomGroup(8)
	}
	if deviceName == "" {
		deviceName = "Android Device"
	}
	if platform == "" {
		platform = "android"
	}

	now := time.Now().UTC()
	key := generateAccountKey()
	planCode, expires := "NONE", now
	if grantTrial {
		planCode, expires = "TRIAL", now.Add(72*time.Hour)
		s.state.TrialDevices[deviceID] = now
	}
	acc := &Account{
		Key:          key,
		PlanCode:     planCode,
		ExpiresAt:    expires,
		TrialClaimed: grantTrial,
		Devices: []Device{
			{
				ID:         deviceID,
				Name:       deviceName,
				Platform:   platform,
				LastActive: now,
			},
		},
		CreatedAt: now,
	}
	s.state.Accounts[key] = acc
	evLen := len(s.state.EntitlementEvents)
	if grantTrial {
		s.state.EntitlementEvents = append(s.state.EntitlementEvents, EntitlementEvent{
			ID:         "trial:" + key,
			AccountKey: key,
			Kind:       "trial",
			DaysDelta:  3,
			ExpiresAt:  expires,
			PlanCode:   "TRIAL",
			Actor:      "system",
			Reason:     "default 72h trial",
			At:         now,
		})
	}
	if err := s.persistStateLocked(); err != nil {
		delete(s.state.Accounts, key)
		if grantTrial && !rawHadTrial {
			delete(s.state.TrialDevices, deviceID)
		}
		s.state.EntitlementEvents = s.state.EntitlementEvents[:evLen]
		return nil, err
	}
	return acc, nil
}

// ApplyAdjustmentForEvent applies a signed owner day adjustment idempotently
// with mandatory reason, recording an EntitlementEvent atomically in state.json.
// Never changes PlanCode (e.g. TRIAL stays TRIAL) or PaidDeviceLimit.
func (s *Store) ApplyAdjustmentForEvent(eventID, key string, days int, actor, reason string, now time.Time) (EntitlementEvent, bool, error) {
	eventID = strings.TrimSpace(eventID)
	key = strings.TrimSpace(key)
	reason = strings.TrimSpace(reason)
	if eventID == "" {
		return EntitlementEvent{}, false, errors.New("event id required")
	}
	if reason == "" {
		return EntitlementEvent{}, false, errors.New("reason required")
	}
	if days == 0 || days < -3650 || days > 3650 {
		return EntitlementEvent{}, false, errors.New("days adjustment must be non-zero within [-3650, 3650]")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ev := range s.state.EntitlementEvents {
		if ev.ID == eventID {
			if ev.AccountKey != key || ev.DaysDelta != days {
				return EntitlementEvent{}, false, fmt.Errorf("%w: adjustment event %s", ErrGrantConflict, eventID)
			}
			return ev, true, nil
		}
	}
	acc, ok := s.state.Accounts[key]
	if !ok {
		return EntitlementEvent{}, false, errors.New("account key not found")
	}
	prevAcc := *acc
	prevExpiry := acc.ExpiresAt
	var nextExpiry time.Time
	if days > 0 {
		base := acc.ExpiresAt
		if base.Before(now) {
			base = now
		}
		nextExpiry = base.AddDate(0, 0, days)
	} else {
		nextExpiry = acc.ExpiresAt.AddDate(0, 0, days)
		if nextExpiry.Before(now) {
			nextExpiry = now
		}
	}
	acc.ExpiresAt = nextExpiry
	ev := EntitlementEvent{
		ID:             eventID,
		AccountKey:     key,
		Kind:           "owner_adjust",
		DaysDelta:      days,
		PreviousExpiry: prevExpiry,
		ExpiresAt:      nextExpiry,
		PreviousPlan:   acc.PlanCode,
		PlanCode:       acc.PlanCode,
		PreviousLimit:  acc.PaidDeviceLimit,
		DeviceLimit:    acc.PaidDeviceLimit,
		Actor:          actor,
		Reason:         reason,
		At:             now,
	}
	s.state.EntitlementEvents = append(s.state.EntitlementEvents, ev)
	if err := s.persistStateLocked(); err != nil {
		*acc = prevAcc
		s.state.EntitlementEvents = s.state.EntitlementEvents[:len(s.state.EntitlementEvents)-1]
		return EntitlementEvent{}, false, err
	}
	return ev, false, nil
}

func (s *Store) IsAccountRevoked(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, ok := s.state.Accounts[strings.TrimSpace(key)]
	return ok && acc != nil && acc.Revoked
}

// GetAccount updates device tracking atomically with rollback on write failure
// and enforces soft revocation.
func (s *Store) GetAccount(key, deviceID, deviceName, platform string) (*Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	acc, ok := s.state.Accounts[strings.TrimSpace(key)]
	if !ok {
		return nil, errors.New("account key not found")
	}
	if acc.Revoked {
		return nil, ErrAccountRevoked
	}

	prevAcc := *acc
	prevDevices := make([]Device, len(acc.Devices))
	copy(prevDevices, acc.Devices)
	now := time.Now().UTC()
	stateDirty := false
	if !acc.GrandfatherUntil.IsZero() && !now.Before(acc.GrandfatherUntil) {
		capLimit := acc.PaidDeviceLimit
		if capLimit > 0 && len(acc.Devices) > capLimit {
			acc.Devices = acc.Devices[:capLimit]
		}
		acc.GrandfatherUntil = time.Time{}
		acc.GrandfatherLimit = 0
		stateDirty = true
	}
	if deviceID != "" {
		found := false
		for i := range acc.Devices {
			if acc.Devices[i].ID == deviceID {
				acc.Devices[i].LastActive = now
				found = true
				break
			}
		}
		if !found {
			limit := acc.PaidDeviceLimit
			if limit == 0 {
				limit = 3
			}
			if len(acc.Devices) >= limit {
				if stateDirty {
					if err := s.persistStateLocked(); err != nil {
						*acc = prevAcc
						acc.Devices = prevDevices
						return nil, err
					}
				}
				return nil, fmt.Errorf("device limit reached (max %d devices)", limit)
			}
			if deviceName == "" {
				deviceName = "Device"
			}
			acc.Devices = append(acc.Devices, Device{
				ID:         deviceID,
				Name:       deviceName,
				Platform:   platform,
				LastActive: now,
			})
		}
		if err := s.persistStateLocked(); err != nil {
			*acc = prevAcc
			acc.Devices = prevDevices
			return nil, err
		}
	} else if stateDirty {
		if err := s.persistStateLocked(); err != nil {
			*acc = prevAcc
			acc.Devices = prevDevices
			return nil, err
		}
	}
	return acc, nil
}

func (s *Store) RemoveDevice(key, deviceID string) (*Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	acc, ok := s.state.Accounts[strings.TrimSpace(key)]
	if !ok {
		return nil, errors.New("account key not found")
	}
	if acc.Revoked {
		return nil, ErrAccountRevoked
	}
	prevDevices := make([]Device, len(acc.Devices))
	copy(prevDevices, acc.Devices)
	filtered := make([]Device, 0, len(acc.Devices))
	for _, d := range acc.Devices {
		if d.ID != deviceID {
			filtered = append(filtered, d)
		}
	}
	acc.Devices = filtered
	if err := s.persistStateLocked(); err != nil {
		acc.Devices = prevDevices
		return nil, err
	}
	return acc, nil
}

func (s *Store) CreateVoucher(code string, days int) *GiftVoucher {
	v, _ := s.CreateVoucherErr(code, days)
	return v
}

func (s *Store) CreateVoucherErr(code string, days int) (*GiftVoucher, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if days <= 0 || days > 3650 {
		return nil, errors.New("days must be between 1 and 3650")
	}
	if code == "" {
		code = "NVD-" + randomGroup(4) + "-" + randomGroup(4)
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	v := &GiftVoucher{Code: code, Days: days}
	prev, existed := s.state.Vouchers[code]
	s.state.Vouchers[code] = v
	if err := s.persistStateLocked(); err != nil {
		if existed {
			s.state.Vouchers[code] = prev
		} else {
			delete(s.state.Vouchers, code)
		}
		return nil, err
	}
	return v, nil
}

// RedeemVoucher atomically grants voucher days, records a durable receipt and
// EntitlementEvent, marks the voucher redeemed, and rolls back on write error.
func (s *Store) RedeemVoucher(key, code string) (*Account, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	acc, ok := s.state.Accounts[strings.TrimSpace(key)]
	if !ok {
		return nil, 0, errors.New("account key not found")
	}
	if acc.Revoked {
		return nil, 0, ErrAccountRevoked
	}
	norm := strings.ToUpper(strings.TrimSpace(code))
	v, ok := s.state.Vouchers[norm]
	if !ok {
		return nil, 0, errors.New("invalid gift code")
	}
	if v.UsedBy != "" {
		return nil, 0, errors.New("gift code already redeemed")
	}
	if s.state.GrantReceipts == nil {
		s.state.GrantReceipts = make(map[string]*GrantReceipt)
	}
	recID := "voucher:" + norm
	if _, dup := s.state.GrantReceipts[recID]; dup {
		return nil, 0, errors.New("gift code already redeemed")
	}

	prevAcc := *acc
	prevV := *v
	evLen := len(s.state.EntitlementEvents)
	now := time.Now().UTC()
	prevExp := acc.ExpiresAt
	base := acc.ExpiresAt
	if base.Before(now) {
		base = now
	}
	acc.ExpiresAt = base.Add(time.Duration(v.Days) * 24 * time.Hour)
	acc.PlanCode = "GIFT"
	v.UsedBy = acc.Key
	v.UsedAt = now
	s.state.GrantReceipts[recID] = &GrantReceipt{
		OrderID:        recID,
		Kind:           "days",
		AccountKey:     acc.Key,
		Days:           v.Days,
		PreviousExpiry: prevExp,
		ExpiresAt:      acc.ExpiresAt,
		GrantedAt:      now,
	}
	s.state.EntitlementEvents = append(s.state.EntitlementEvents, EntitlementEvent{
		ID:             recID,
		AccountKey:     acc.Key,
		Kind:           "code_redeem",
		DaysDelta:      v.Days,
		PreviousExpiry: prevExp,
		ExpiresAt:      acc.ExpiresAt,
		PreviousPlan:   prevAcc.PlanCode,
		PlanCode:       acc.PlanCode,
		Actor:          "customer",
		Reason:         "legacy voucher",
		RefID:          norm,
		At:             now,
	})
	if err := s.persistStateLocked(); err != nil {
		*acc = prevAcc
		*v = prevV
		delete(s.state.GrantReceipts, recID)
		s.state.EntitlementEvents = s.state.EntitlementEvents[:evLen]
		return nil, 0, err
	}
	return acc, v.Days, nil
}

func (s *Store) CreateOrder(o *Order) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Orders[o.ID] = o
	s.saveLocked()
}

func (s *Store) GetOrder(id string) (*Order, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.state.Orders[id]
	return o, ok
}

func (s *Store) ListOrders() []*Order {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Order, 0, len(s.state.Orders))
	for _, o := range s.state.Orders {
		out = append(out, o)
	}
	return out
}

func (s *Store) CompleteOrderWithTx(id, network, txHash string) (*Order, *Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	normTx := strings.ToLower(strings.TrimSpace(txHash))
	if normTx != "" {
		if prevOrder, used := s.state.UsedTxHashes[normTx]; used && prevOrder != id {
			return nil, nil, errors.New("transaction hash already used for another order")
		}
		s.state.UsedTxHashes[normTx] = id
	}
	o, ok := s.state.Orders[id]
	if !ok {
		return nil, nil, errors.New("order not found")
	}
	if o.Status == "active" {
		acc := s.state.Accounts[o.AccountKey]
		return o, acc, nil
	}
	acc, ok := s.state.Accounts[o.AccountKey]
	if !ok {
		return nil, nil, errors.New("account not found")
	}
	now := time.Now().UTC()
	base := acc.ExpiresAt
	if base.Before(now) {
		base = now
	}
	acc.ExpiresAt = base.Add(time.Duration(o.Days) * 24 * time.Hour)
	acc.PlanCode = o.PlanCode
	o.Status = "active"
	o.Network = network
	o.TxHash = normTx
	s.saveLocked()
	return o, acc, nil
}

func (s *Store) CompleteOrder(id string) (*Order, *Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.state.Orders[id]
	if !ok {
		return nil, nil, errors.New("order not found")
	}
	if o.Status == "active" {
		acc := s.state.Accounts[o.AccountKey]
		return o, acc, nil
	}
	acc, ok := s.state.Accounts[o.AccountKey]
	if !ok {
		return nil, nil, errors.New("account not found")
	}
	now := time.Now().UTC()
	base := acc.ExpiresAt
	if base.Before(now) {
		base = now
	}
	acc.ExpiresAt = base.Add(time.Duration(o.Days) * 24 * time.Hour)
	acc.PlanCode = o.PlanCode
	o.Status = "active"
	s.saveLocked()
	return o, acc, nil
}

func (s *Store) SetNodes(nodes []ExitNode) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Nodes = nodes
	s.saveLocked()
}

func (s *Store) ListNodes() []ExitNode {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ExitNode, len(s.state.Nodes))
	copy(out, s.state.Nodes)
	return out
}

func (s *Store) AddWeatherReport(r WeatherReport) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Weather = append(s.state.Weather, r)
	if len(s.state.Weather) > 500 {
		s.state.Weather = s.state.Weather[len(s.state.Weather)-500:]
	}
	s.saveLocked()
}

func (s *Store) AggregateWeather() map[string]WeatherReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	latest := make(map[string]WeatherReport)
	for _, r := range s.state.Weather {
		latest[r.CountryCode] = r
	}
	return latest
}

// computePlanGrant calculates the new expiry and downgrade grandfathering
// under §4.3 for a standard 30-day Blueprint plan without mutating state.
func computePlanGrant(acc *Account, devices int, planCode string, now time.Time) (prevExpiry, newExpiry, gfUntil time.Time, gfLimit int, resolvedPlan string, err error) {
	return computePlanGrantWithDuration(acc, devices, planCode, 30, now)
}

// computePlanGrantWithDuration generalizes §4.3 plan-grant calculation to an
// explicit durationDays (e.g. 30, 90, 365, or proportional partial-credit days).
// Active trial time (PaidDeviceLimit == 0) is preserved without paid-tier
// value conversion; expired accounts start at now.
func computePlanGrantWithDuration(acc *Account, devices int, planCode string, durationDays int, now time.Time) (prevExpiry, newExpiry, gfUntil time.Time, gfLimit int, resolvedPlan string, err error) {
	if devices <= 0 {
		return time.Time{}, time.Time{}, time.Time{}, 0, "", errors.New("device limit must be positive")
	}
	if durationDays <= 0 {
		return time.Time{}, time.Time{}, time.Time{}, 0, "", errors.New("duration days must be positive")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	prevExpiry = acc.ExpiresAt
	oldDevices := 0
	if acc.PaidDeviceLimit > 0 && acc.ExpiresAt.After(now) {
		oldDevices = acc.PaidDeviceLimit
	}
	dur := time.Duration(durationDays) * 24 * time.Hour
	switch {
	case !acc.ExpiresAt.After(now):
		newExpiry = now.Add(dur)
	case oldDevices == 0 || oldDevices == devices:
		newExpiry = acc.ExpiresAt.Add(dur)
	default:
		remDays := acc.ExpiresAt.Sub(now).Hours() / 24.0
		totalDays, convErr := bpPlanChangeDaysWithDuration(oldDevices, devices, remDays, durationDays)
		if convErr != nil {
			return time.Time{}, time.Time{}, time.Time{}, 0, "", convErr
		}
		mins := math.Round(totalDays * 24 * 60)
		newExpiry = now.Add(time.Duration(mins) * time.Minute)
	}
	newExpiry = newExpiry.UTC().Round(time.Minute)

	if oldDevices > 0 && devices < oldDevices && prevExpiry.After(now) {
		gfUntil = prevExpiry
		gfLimit = oldDevices
	}
	resolvedPlan = strings.TrimSpace(planCode)
	if resolvedPlan == "" {
		resolvedPlan = bpPlanCodeForDevices(devices)
	}
	return prevExpiry, newExpiry, gfUntil, gfLimit, resolvedPlan, nil
}

// GetGrantReceipt returns the durable receipt for an order ID, if recorded.
func (s *Store) GetGrantReceipt(orderID string) (GrantReceipt, bool) {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return GrantReceipt{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.GrantReceipts == nil {
		return GrantReceipt{}, false
	}
	r, ok := s.state.GrantReceipts[orderID]
	if !ok || r == nil {
		return GrantReceipt{}, false
	}
	return *r, true
}

// ApplyPlanGrantForOrder preserves the original 30-day Blueprint plan grant.
func (s *Store) ApplyPlanGrantForOrder(orderID, key string, devices int, planCode string, now time.Time) (receipt GrantReceipt, reused bool, err error) {
	return s.ApplyPlanGrantForOrderWithDuration(orderID, key, devices, planCode, 30, now)
}

// ApplyPlanGrantForOrderWithDuration applies a paid subscription plan with
// duration-aware §4.3 remaining-value conversion and downgrade grandfathering,
// recording a durable GrantReceipt keyed by orderID in the same atomic write.
//
// Historical receipts with empty Kind are treated as "plan" (30 days when
// Days == 0). Conflicting reuse fails closed with ErrGrantConflict.
func (s *Store) ApplyPlanGrantForOrderWithDuration(orderID, key string, devices int, planCode string, durationDays int, now time.Time) (receipt GrantReceipt, reused bool, err error) {
	orderID = strings.TrimSpace(orderID)
	key = strings.TrimSpace(key)
	if orderID == "" {
		return GrantReceipt{}, false, errors.New("order id required")
	}
	if key == "" {
		return GrantReceipt{}, false, errors.New("account key required")
	}
	if durationDays <= 0 {
		return GrantReceipt{}, false, errors.New("duration days must be positive")
	}
	resolvedPlan := strings.TrimSpace(planCode)
	if resolvedPlan == "" {
		resolvedPlan = bpPlanCodeForDevices(devices)
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.GrantReceipts == nil {
		s.state.GrantReceipts = make(map[string]*GrantReceipt)
	}
	if existing, ok := s.state.GrantReceipts[orderID]; ok && existing != nil {
		kind := existing.Kind
		if kind == "" {
			kind = "plan"
		}
		existingDays := existing.Days
		if existingDays == 0 && kind == "plan" {
			existingDays = 30
		}
		if kind != "plan" || existing.AccountKey != key || existing.DeviceLimit != devices || existing.PlanCode != resolvedPlan || existingDays != durationDays {
			return GrantReceipt{}, false, fmt.Errorf("%w: order %s", ErrGrantConflict, orderID)
		}
		return *existing, true, nil
	}

	acc, ok := s.state.Accounts[key]
	if !ok {
		return GrantReceipt{}, false, errors.New("account key not found")
	}
	if acc.Revoked {
		return GrantReceipt{}, false, ErrAccountRevoked
	}
	prevAcc := *acc
	prevExpiry, newExpiry, gfUntil, gfLimit, resolvedPlan, err := computePlanGrantWithDuration(acc, devices, resolvedPlan, durationDays, now)
	if err != nil {
		return GrantReceipt{}, false, err
	}

	if !gfUntil.IsZero() {
		acc.GrandfatherUntil = gfUntil
		acc.GrandfatherLimit = gfLimit
	} else {
		acc.GrandfatherUntil = time.Time{}
		acc.GrandfatherLimit = 0
	}
	acc.PlanCode = resolvedPlan
	acc.PaidDeviceLimit = devices
	acc.ExpiresAt = newExpiry
	// A paid grant must NEVER silently clear Revoked.
	if acc.SubUUID == "" {
		acc.SubUUID = newUUID()
	}
	if acc.SubToken == "" {
		acc.SubToken = newSubToken()
	}

	rec := &GrantReceipt{
		OrderID:          orderID,
		Kind:             "plan",
		AccountKey:       key,
		PlanCode:         resolvedPlan,
		DeviceLimit:      devices,
		Days:             durationDays,
		PreviousExpiry:   prevExpiry,
		ExpiresAt:        newExpiry,
		GrandfatherUntil: gfUntil,
		GrandfatherLimit: gfLimit,
		GrantedAt:        now,
	}
	s.state.GrantReceipts[orderID] = rec

	if err := s.persistStateLocked(); err != nil {
		*acc = prevAcc
		delete(s.state.GrantReceipts, orderID)
		return GrantReceipt{}, false, err
	}
	return *rec, false, nil
}

// ApplyPlanGrant applies a paid subscription plan with §4.3 remaining-value
// conversion and downgrade grandfathering atomically under the store lock.
func (s *Store) ApplyPlanGrant(key string, devices int, planCode string, now time.Time) (previousExpiry, expiresAt, grandfatherUntil time.Time, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, ok := s.state.Accounts[strings.TrimSpace(key)]
	if !ok {
		return time.Time{}, time.Time{}, time.Time{}, errors.New("account key not found")
	}
	prevAcc := *acc
	prevExpiry, newExpiry, gfUntil, gfLimit, resolvedPlan, err := computePlanGrant(acc, devices, planCode, now)
	if err != nil {
		return time.Time{}, time.Time{}, time.Time{}, err
	}
	if !gfUntil.IsZero() {
		acc.GrandfatherUntil = gfUntil
		acc.GrandfatherLimit = gfLimit
	} else {
		acc.GrandfatherUntil = time.Time{}
		acc.GrandfatherLimit = 0
	}
	acc.PlanCode = resolvedPlan
	acc.PaidDeviceLimit = devices
	acc.ExpiresAt = newExpiry

	if err := s.persistStateLocked(); err != nil {
		*acc = prevAcc
		return time.Time{}, time.Time{}, time.Time{}, err
	}
	return prevExpiry, newExpiry, gfUntil, nil
}

// ApplyDayGrantForOrder extends an account by a fixed number of days and
// records a durable GrantReceipt keyed by orderID in the same atomic
// persistence operation. Repeated calls with matching orderID/account/days
// return the existing receipt with reused=true without extending again.
// Conflicting reuse fails closed with ErrGrantConflict.
func (s *Store) ApplyDayGrantForOrder(orderID, key string, days int, now time.Time) (receipt GrantReceipt, reused bool, err error) {
	orderID = strings.TrimSpace(orderID)
	key = strings.TrimSpace(key)
	if orderID == "" {
		return GrantReceipt{}, false, errors.New("order id required")
	}
	if key == "" {
		return GrantReceipt{}, false, errors.New("account key required")
	}
	if days <= 0 {
		return GrantReceipt{}, false, errors.New("days must be positive")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.GrantReceipts == nil {
		s.state.GrantReceipts = make(map[string]*GrantReceipt)
	}
	if existing, ok := s.state.GrantReceipts[orderID]; ok && existing != nil {
		kind := existing.Kind
		if kind == "" {
			kind = "plan"
		}
		if kind != "days" || existing.AccountKey != key || existing.Days != days {
			return GrantReceipt{}, false, fmt.Errorf("%w: order %s", ErrGrantConflict, orderID)
		}
		return *existing, true, nil
	}

	acc, ok := s.state.Accounts[key]
	if !ok {
		return GrantReceipt{}, false, errors.New("account key not found")
	}
	if acc.Revoked {
		return GrantReceipt{}, false, ErrAccountRevoked
	}
	prevAcc := *acc
	prevExpiry := acc.ExpiresAt
	base := acc.ExpiresAt
	if base.Before(now) {
		base = now
	}
	newExpiry := base.AddDate(0, 0, days)
	acc.ExpiresAt = newExpiry

	rec := &GrantReceipt{
		OrderID:        orderID,
		Kind:           "days",
		AccountKey:     key,
		Days:           days,
		PreviousExpiry: prevExpiry,
		ExpiresAt:      newExpiry,
		GrantedAt:      now,
	}
	s.state.GrantReceipts[orderID] = rec

	if err := s.persistStateLocked(); err != nil {
		*acc = prevAcc
		delete(s.state.GrantReceipts, orderID)
		return GrantReceipt{}, false, err
	}
	return *rec, false, nil
}

// ApplyRefundForOrder performs a durable, idempotent compensating refund for a
// day-based grant receipt. If a subsequent non-refunded plan/tier grant exists
// for the account (making automatic day subtraction unsafe), it fails closed
// with ErrRefundNeedsManual. Subsequent pure day-based grants are preserved.
func (s *Store) ApplyRefundForOrder(orderID, key, actor, reason string, now time.Time) (receipt GrantReceipt, reused bool, err error) {
	orderID = strings.TrimSpace(orderID)
	key = strings.TrimSpace(key)
	if orderID == "" {
		return GrantReceipt{}, false, errors.New("order id required")
	}
	if key == "" {
		return GrantReceipt{}, false, errors.New("account key required")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.GrantReceipts == nil {
		return GrantReceipt{}, false, fmt.Errorf("%w: order %s", ErrGrantNotFound, orderID)
	}
	rec, ok := s.state.GrantReceipts[orderID]
	if !ok || rec == nil {
		return GrantReceipt{}, false, fmt.Errorf("%w: order %s", ErrGrantNotFound, orderID)
	}
	if rec.AccountKey != key {
		return GrantReceipt{}, false, fmt.Errorf("%w: order %s", ErrGrantConflict, orderID)
	}
	if rec.RefundedAt != nil {
		return *rec, true, nil
	}
	if rec.Kind != "days" || rec.Days <= 0 {
		return GrantReceipt{}, false, fmt.Errorf("%w: order %s is a plan grant", ErrRefundNeedsManual, orderID)
	}
	for otherID, other := range s.state.GrantReceipts {
		if other == nil || otherID == orderID || other.AccountKey != key || other.RefundedAt != nil {
			continue
		}
		otherKind := other.Kind
		if otherKind == "" {
			otherKind = "plan"
		}
		if otherKind != "days" && !other.GrantedAt.Before(rec.GrantedAt) {
			return GrantReceipt{}, false, fmt.Errorf("%w: later plan grant %s exists", ErrRefundNeedsManual, otherID)
		}
	}

	acc, ok := s.state.Accounts[key]
	if !ok {
		return GrantReceipt{}, false, errors.New("account key not found")
	}
	prevAcc := *acc
	prevRec := *rec

	next := acc.ExpiresAt.AddDate(0, 0, -rec.Days)
	if next.Before(now) {
		next = now
	}
	acc.ExpiresAt = next
	t := now
	rec.RefundedAt = &t
	rec.RefundActor = actor
	rec.RefundReason = reason

	if err := s.persistStateLocked(); err != nil {
		*acc = prevAcc
		*rec = prevRec
		return GrantReceipt{}, false, err
	}
	return *rec, false, nil
}

// ExtendAccount adds days from the later of now or the account's current ExpiresAt.
func (s *Store) ExtendAccount(key string, days int, now time.Time) (time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, ok := s.state.Accounts[strings.TrimSpace(key)]
	if !ok {
		return time.Time{}, errors.New("account key not found")
	}
	prevAcc := *acc
	base := acc.ExpiresAt
	if base.Before(now) {
		base = now
	}
	acc.ExpiresAt = base.AddDate(0, 0, days)
	if err := s.persistStateLocked(); err != nil {
		*acc = prevAcc
		return time.Time{}, err
	}
	return acc.ExpiresAt, nil
}

// ReduceAccount subtracts days on refund without dropping below now.
func (s *Store) ReduceAccount(key string, days int, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, ok := s.state.Accounts[strings.TrimSpace(key)]
	if !ok {
		return errors.New("account key not found")
	}
	prevAcc := *acc
	next := acc.ExpiresAt.AddDate(0, 0, -days)
	if next.Before(now) {
		next = now
	}
	acc.ExpiresAt = next
	if err := s.persistStateLocked(); err != nil {
		*acc = prevAcc
		return err
	}
	return nil
}
