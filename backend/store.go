package main

import (
	"crypto/rand"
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
	PlanCode        string    `json:"planCode"`
	ExpiresAt       time.Time `json:"expiresAt"`
	TrialClaimed    bool      `json:"trialClaimed"`
	Devices         []Device  `json:"devices"`
	CreatedAt       time.Time `json:"createdAt"`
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

type PersistedState struct {
	CheckoutOrders map[string]*checkoutOrder `json:"checkoutOrders,omitempty"`
	Accounts       map[string]*Account       `json:"accounts"`
	Vouchers       map[string]*GiftVoucher   `json:"vouchers"`
	Orders         map[string]*Order         `json:"orders"`
	UsedTxHashes   map[string]string         `json:"usedTxHashes"`
	Nodes          []ExitNode                `json:"nodes"`
	Weather        []WeatherReport           `json:"weather"`
	// TrialDevices records every device ID that has been given a free trial,
	// so a device gets one trial however many accounts it registers.
	TrialDevices map[string]time.Time `json:"trialDevices"`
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
			Accounts:     make(map[string]*Account),
			Vouchers:     make(map[string]*GiftVoucher),
			Orders:       make(map[string]*Order),
			UsedTxHashes: make(map[string]string),
		},
	}
	if filePath != "" {
		if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
			return nil, err
		}
		if data, err := os.ReadFile(filePath); err == nil && len(data) > 0 {
			_ = json.Unmarshal(data, &s.state)
			if s.state.Accounts == nil {
				s.state.Accounts = make(map[string]*Account)
			}
			if s.state.Vouchers == nil {
				s.state.Vouchers = make(map[string]*GiftVoucher)
			}
			if s.state.Orders == nil {
				s.state.Orders = make(map[string]*Order)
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
	s.mu.Lock()
	defer s.mu.Unlock()
	deviceID = strings.TrimSpace(deviceID)
	if deviceID != "" {
		if _, used := s.state.TrialDevices[deviceID]; used {
			grantTrial = false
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
	s.saveLocked()
	return acc
}

func (s *Store) GetAccount(key, deviceID, deviceName, platform string) (*Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	acc, ok := s.state.Accounts[strings.TrimSpace(key)]
	if !ok {
		return nil, errors.New("account key not found")
	}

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
					s.saveLocked()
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
		s.saveLocked()
	} else if stateDirty {
		s.saveLocked()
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
	filtered := acc.Devices[:0]
	for _, d := range acc.Devices {
		if d.ID != deviceID {
			filtered = append(filtered, d)
		}
	}
	acc.Devices = filtered
	s.saveLocked()
	return acc, nil
}

func (s *Store) CreateVoucher(code string, days int) *GiftVoucher {
	s.mu.Lock()
	defer s.mu.Unlock()
	if code == "" {
		code = "NVD-" + randomGroup(4) + "-" + randomGroup(4)
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	v := &GiftVoucher{Code: code, Days: days}
	s.state.Vouchers[code] = v
	s.saveLocked()
	return v
}

func (s *Store) RedeemVoucher(key, code string) (*Account, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	acc, ok := s.state.Accounts[strings.TrimSpace(key)]
	if !ok {
		return nil, 0, errors.New("account key not found")
	}
	norm := strings.ToUpper(strings.TrimSpace(code))
	v, ok := s.state.Vouchers[norm]
	if !ok {
		return nil, 0, errors.New("invalid gift code")
	}
	if v.UsedBy != "" {
		return nil, 0, errors.New("gift code already redeemed")
	}

	now := time.Now().UTC()
	base := acc.ExpiresAt
	if base.Before(now) {
		base = now
	}
	acc.ExpiresAt = base.Add(time.Duration(v.Days) * 24 * time.Hour)
	acc.PlanCode = "GIFT"
	v.UsedBy = acc.Key
	v.UsedAt = now
	s.saveLocked()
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

// ApplyPlanGrant applies a paid subscription plan with §4.3 remaining-value
// conversion and downgrade grandfathering atomically under the store lock.
func (s *Store) ApplyPlanGrant(key string, devices int, planCode string, now time.Time) (previousExpiry, expiresAt, grandfatherUntil time.Time, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, ok := s.state.Accounts[strings.TrimSpace(key)]
	if !ok {
		return time.Time{}, time.Time{}, time.Time{}, errors.New("account key not found")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	prevAcc := *acc
	prevExpiry := acc.ExpiresAt
	oldDevices := 0
	if acc.PaidDeviceLimit > 0 && acc.ExpiresAt.After(now) {
		oldDevices = acc.PaidDeviceLimit
	}
	var newExpiry time.Time
	switch {
	case !acc.ExpiresAt.After(now):
		newExpiry = now.Add(30 * 24 * time.Hour)
	case oldDevices == 0 || oldDevices == devices:
		newExpiry = acc.ExpiresAt.Add(30 * 24 * time.Hour)
	default:
		remDays := acc.ExpiresAt.Sub(now).Hours() / 24.0
		totalDays, convErr := bpPlanChangeDays(oldDevices, devices, remDays)
		if convErr != nil {
			return time.Time{}, time.Time{}, time.Time{}, convErr
		}
		mins := math.Round(totalDays * 24 * 60)
		newExpiry = now.Add(time.Duration(mins) * time.Minute)
	}
	newExpiry = newExpiry.UTC().Round(time.Minute)

	var gfUntil time.Time
	if oldDevices > 0 && devices < oldDevices && prevExpiry.After(now) {
		gfUntil = prevExpiry
		acc.GrandfatherUntil = prevExpiry
		acc.GrandfatherLimit = oldDevices
	} else {
		acc.GrandfatherUntil = time.Time{}
		acc.GrandfatherLimit = 0
	}
	if planCode == "" {
		planCode = bpPlanCodeForDevices(devices)
	}
	acc.PlanCode = planCode
	acc.PaidDeviceLimit = devices
	acc.ExpiresAt = newExpiry

	if err := s.persistStateLocked(); err != nil {
		*acc = prevAcc
		return time.Time{}, time.Time{}, time.Time{}, err
	}
	return prevExpiry, newExpiry, gfUntil, nil
}

// ExtendAccount adds days from the later of now or the account's current ExpiresAt.
func (s *Store) ExtendAccount(key string, days int, now time.Time) (time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, ok := s.state.Accounts[strings.TrimSpace(key)]
	if !ok {
		return time.Time{}, errors.New("account key not found")
	}
	base := acc.ExpiresAt
	if base.Before(now) {
		base = now
	}
	acc.ExpiresAt = base.AddDate(0, 0, days)
	s.saveLocked()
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
	next := acc.ExpiresAt.AddDate(0, 0, -days)
	if next.Before(now) {
		next = now
	}
	acc.ExpiresAt = next
	s.saveLocked()
	return nil
}
