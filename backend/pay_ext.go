package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// seedPaySettingsFromEnv bootstraps missing /v2 PaySettings fields from env
// vars on first boot only. Owner-managed runtime settings are never overwritten.
func seedPaySettingsFromEnv(svc *PayService) {
	if svc == nil {
		return
	}
	cfg := LoadDirectCryptoConfig()
	_ = svc.UpdateSettings("system", func(p *PaySettings) {
		if p.Prices == nil {
			p.Prices = map[string]map[string]int64{}
		}
		if p.WaysOn == nil {
			p.WaysOn = map[string]bool{}
		}
		if p.DailyCapOrders == nil {
			p.DailyCapOrders = map[string]int{}
		}
		if p.Details == nil {
			p.Details = map[string]map[string]string{}
		}
		if len(p.Prices) == 0 {
			p.Prices["1m"] = map[string]int64{"usdt": 3000000, "sbp": 28000, "ngn": 4750}
			p.Prices["3m"] = map[string]int64{"usdt": 8000000, "sbp": 75000, "ngn": 12500}
			p.Prices["12m"] = map[string]int64{"usdt": 24000000, "sbp": 225000, "ngn": 38000}
		}
		if p.Details["usdt"] != nil {
			delete(p.Details["usdt"], "trc20_address") // TRC20 removed 2026-12-03
		}
		if cfg.BybitUID != "" && strings.TrimSpace(p.Details["usdt"]["bybit_uid"]) == "" {
			if p.Details["usdt"] == nil {
				p.Details["usdt"] = map[string]string{}
			}
			p.Details["usdt"]["bybit_uid"] = cfg.BybitUID
			p.WaysOn["usdt"] = true
		}
		if cfg.SBPPhone != "" && strings.TrimSpace(p.Details["sbp"]["phone"]) == "" {
			p.Details["sbp"] = map[string]string{
				"phone":     cfg.SBPPhone,
				"bank":      cfg.SBPBank,
				"recipient": cfg.SBPRecipient,
			}
			p.WaysOn["sbp"] = true
			if p.DailyCapOrders["sbp"] == 0 {
				p.DailyCapOrders["sbp"] = 15
			}
		}
		if cfg.NGNAccountNo != "" && strings.TrimSpace(p.Details["ngn"]["account_number"]) == "" {
			p.Details["ngn"] = map[string]string{
				"bank":           cfg.NGNBankName,
				"account_number": cfg.NGNAccountNo,
				"account_name":   cfg.NGNAccountNm,
			}
			p.WaysOn["ngn"] = true
		}
		if p.WindowMin < 10 {
			p.WindowMin = 60
		}
		if p.ExtendMin <= 0 {
			p.ExtendMin = 30
		}
		if p.ClaimedHoldHours <= 0 {
			p.ClaimedHoldHours = 72
		}
		if p.TZ == "" {
			p.TZ = "UTC"
		}
	})
}

func (s *Server) handleAdminListOrders(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if s.adminSecret == "" || r.Header.Get("X-Admin-Secret") != s.adminSecret {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	orders := s.store.ListOrders()
	sort.Slice(orders, func(i, j int) bool {
		return orders[i].CreatedAt.After(orders[j].CreatedAt)
	})
	writeJSON(w, http.StatusOK, map[string]any{"orders": orders})
}

func notifyTelegramAdmin(o *Order, note string) {
	token := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))
	chatID := strings.TrimSpace(os.Getenv("TELEGRAM_ADMIN_CHAT_ID"))
	if token == "" || chatID == "" || o == nil {
		return
	}
	text := fmt.Sprintf(
		"NEVERDARK Payment Marked Paid\nOrder: %s\nPlan: %s (%d days)\nCurrency: %s (%s)\nNote: %s",
		o.ID, o.PlanCode, o.Days, o.Currency, o.Provider, note,
	)
	_, _ = http.PostForm("https://api.telegram.org/bot"+token+"/sendMessage", url.Values{
		"chat_id": {chatID},
		"text":    {text},
	})
}

func wirePayNotify(svc *PayService) {
	if svc == nil {
		return
	}
	svc.Notify = func(event string, o PayOrder) {
		if event != "claim" {
			return
		}
		token := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))
		chatID := strings.TrimSpace(os.Getenv("TELEGRAM_ADMIN_CHAT_ID"))
		if token == "" || chatID == "" {
			log.Printf("pay claim alert skipped: telegram token or TELEGRAM_ADMIN_CHAT_ID unset (order=%s)", o.Code)
			return
		}
		text := fmt.Sprintf(
			"PAYMENT CLAIM — %s (%s)\nWay: %s\nExpected: %s %s\nNote: %s\nKey: ...%s",
			o.Code, o.Plan, o.Way, PayFormat(o.Way, o.TotalMinor), o.Currency, o.ClaimNote, last4(o.AccountKey),
		)
		go func() {
			resp, err := http.PostForm("https://api.telegram.org/bot"+token+"/sendMessage", url.Values{
				"chat_id": {chatID},
				"text":    {text},
			})
			if err != nil {
				log.Printf("pay claim alert send error (order=%s): %v", o.Code, err)
				return
			}
			_ = resp.Body.Close()
		}()
	}
}

func last4(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= 4 {
		return s
	}
	return s[len(s)-4:]
}

// ---------- Hashed trial / gift / reseller codes ----------

type PayCodeRecord struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"` // trial | gift | reseller
	Hash       string     `json:"hash"`
	Days       int        `json:"days"`
	CreatedAt  time.Time  `json:"createdAt"`
	UsedLast4  string     `json:"usedLast4,omitempty"`
	UsedAt     *time.Time `json:"usedAt,omitempty"`
	VoidedAt   *time.Time `json:"voidedAt,omitempty"`
}

type PayCodeStore struct {
	mu       sync.Mutex
	path     string
	codes    []*PayCodeRecord
	failures map[string][]time.Time // ip/account -> timestamps
}

func NewPayCodeStore(path string) *PayCodeStore {
	cs := &PayCodeStore{
		path:     path,
		failures: map[string][]time.Time{},
	}
	if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
		_ = json.Unmarshal(b, &cs.codes)
	}
	return cs
}

func (cs *PayCodeStore) saveLocked() {
	if cs.path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(cs.path), 0o755)
	b, _ := json.MarshalIndent(cs.codes, "", "  ")
	tmp := cs.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err == nil {
		_ = os.Rename(tmp, cs.path)
	}
}

func hashCode(raw string) string {
	norm := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(raw), "-", ""))
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:])
}

func generateHumanCode() string {
	const chars = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	grp := func() string {
		b := make([]byte, 4)
		for i := range b {
			n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(chars))))
			b[i] = chars[n.Int64()]
		}
		return string(b)
	}
	return grp() + "-" + grp() + "-" + grp() + "-" + grp()
}

func (cs *PayCodeStore) CreateBatch(kind string, days int, count int) []string {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if count < 1 {
		count = 1
	}
	if count > 50 {
		count = 50
	}
	if days < 1 {
		days = 3
	}
	out := make([]string, 0, count)
	now := time.Now().UTC()
	for i := 0; i < count; i++ {
		raw := generateHumanCode()
		idBytes := make([]byte, 6)
		_, _ = rand.Read(idBytes)
		cs.codes = append(cs.codes, &PayCodeRecord{
			ID:        "cd_" + hex.EncodeToString(idBytes),
			Kind:      kind,
			Hash:      hashCode(raw),
			Days:      days,
			CreatedAt: now,
		})
		out = append(out, raw)
	}
	cs.saveLocked()
	return out
}

func (cs *PayCodeStore) List() []*PayCodeRecord {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	out := make([]*PayCodeRecord, len(cs.codes))
	copy(out, cs.codes)
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

func (cs *PayCodeStore) Void(id string) bool {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	for _, c := range cs.codes {
		if c.ID == id && c.UsedAt == nil && c.VoidedAt == nil {
			now := time.Now().UTC()
			c.VoidedAt = &now
			cs.saveLocked()
			return true
		}
	}
	return false
}

func (cs *PayCodeStore) Redeem(limiterKey, accountKey, raw string, st *Store) (int, time.Time, string) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	now := time.Now().UTC()
	cut := now.Add(-time.Hour)
	kept := cs.failures[limiterKey][:0]
	for _, t := range cs.failures[limiterKey] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	cs.failures[limiterKey] = kept
	if len(kept) >= 5 {
		return 0, time.Time{}, "rate_limited"
	}

	h := hashCode(raw)
	for _, c := range cs.codes {
		if c.Hash == h {
			if c.VoidedAt != nil {
				return 0, time.Time{}, "code_voided"
			}
			if c.UsedAt != nil {
				return 0, time.Time{}, "code_used"
			}
			endsAt, err := st.ExtendAccount(accountKey, c.Days, now)
			if err != nil {
				return 0, time.Time{}, "account_not_found"
			}
			c.UsedAt = &now
			c.UsedLast4 = last4(accountKey)
			cs.saveLocked()
			return c.Days, endsAt, ""
		}
	}
	cs.failures[limiterKey] = append(cs.failures[limiterKey], now)
	return 0, time.Time{}, "invalid_code"
}

// RegisterV2Extensions wires hashed codes, admin orders list, and customer admin routes under /v2.
func RegisterV2Extensions(mux *http.ServeMux, s *Server, codes *PayCodeStore, adminAuth PayAdminAuth) {
	mux.HandleFunc("/v2/admin/overview", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := adminAuth(r); !ok {
			payJSON(w, 401, map[string]string{"error": "unauthorized"})
			return
		}
		now := time.Now().UTC()
		s.store.mu.Lock()
		totalUsers := len(s.store.state.Accounts)
		activeUsers := 0
		for _, acc := range s.store.state.Accounts {
			if acc.ExpiresAt.After(now) {
				activeUsers++
			}
		}
		nodes := make([]ExitNode, len(s.store.state.Nodes))
		copy(nodes, s.store.state.Nodes)
		s.store.mu.Unlock()

		s.paySvc.mu.Lock()
		pendingClaims := 0
		dayOrders := map[string]int{}
		for _, o := range s.paySvc.st.Orders {
			if o.Status == PayClaimed {
				pendingClaims++
			}
			dKey := o.CreatedAt.UTC().Format("2006-01-02")
			dayOrders[dKey]++
		}
		var revCents int64
		dayRev := map[string]int64{}
		for _, l := range s.paySvc.st.Ledger {
			revCents += l.USDCents
			dKey := l.CreatedAt.UTC().Format("2006-01-02")
			dayRev[dKey] += l.USDCents
		}
		auditCopy := make([]PayAudit, len(s.paySvc.st.Audit))
		copy(auditCopy, s.paySvc.st.Audit)
		s.paySvc.mu.Unlock()

		dailySeries := make([]map[string]any, 0, 30)
		for i := 29; i >= 0; i-- {
			d := now.AddDate(0, 0, -i).Format("2006-01-02")
			dailySeries = append(dailySeries, map[string]any{
				"date":     d,
				"orders":   dayOrders[d],
				"revCents": dayRev[d],
			})
		}

		sort.Slice(auditCopy, func(i, j int) bool { return auditCopy[i].At.After(auditCopy[j].At) })
		if len(auditCopy) > 40 {
			auditCopy = auditCopy[:40]
		}
		payJSON(w, 200, map[string]any{
			"totalUsers":      totalUsers,
			"activeUsers":     activeUsers,
			"pendingClaims":   pendingClaims,
			"totalNodes":      len(nodes),
			"revenueUsdCents": revCents,
			"dailySeries":     dailySeries,
			"nodes":           nodes,
			"audit":           auditCopy,
		})
	})

	mux.HandleFunc("/v2/admin/nodes", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := adminAuth(r); !ok {
			payJSON(w, 401, map[string]string{"error": "unauthorized"})
			return
		}
		if r.Method == http.MethodGet {
			payJSON(w, 200, map[string]any{"nodes": s.store.ListNodes()})
			return
		}
		if r.Method == http.MethodPost {
			var req struct {
				Nodes []ExitNode `json:"nodes"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				payJSON(w, 400, map[string]string{"error": "bad_request"})
				return
			}
			s.store.SetNodes(req.Nodes)
			payJSON(w, 200, map[string]any{"ok": true, "count": len(req.Nodes)})
			return
		}
		payJSON(w, 405, map[string]string{"error": "method"})
	})

	mux.HandleFunc("/v2/codes/redeem", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			payJSON(w, 405, map[string]string{"error": "method"})
			return
		}
		key := strings.TrimSpace(r.Header.Get("X-Account-Key"))
		if key == "" {
			payJSON(w, 401, map[string]string{"error": "unauthorized", "reason": "unauthorized"})
			return
		}
		var req struct {
			Code string `json:"code"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Code) == "" {
			payJSON(w, 400, map[string]string{"error": "bad_request", "reason": "bad_code", "message": "code required"})
			return
		}
		ip := clientIP(r)
		days, endsAt, errReason := codes.Redeem(ip+"|"+last4(key), key, req.Code, s.store)
		if errReason != "" {
			status := 400
			if errReason == "rate_limited" {
				status = 429
			} else if errReason == "code_used" || errReason == "code_voided" {
				status = 409
			}
			payJSON(w, status, map[string]string{"error": errReason, "reason": errReason, "message": errReason})
			return
		}
		payJSON(w, 200, map[string]any{"ok": true, "daysAdded": days, "endsAt": endsAt})
	})

	mux.HandleFunc("/v2/admin/codes", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := adminAuth(r); !ok {
			payJSON(w, 401, map[string]string{"error": "unauthorized"})
			return
		}
		switch r.Method {
		case http.MethodGet:
			payJSON(w, 200, map[string]any{"codes": codes.List()})
		case http.MethodPost:
			var req struct {
				Kind  string `json:"kind"`
				Days  int    `json:"days"`
				Count int    `json:"count"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				payJSON(w, 400, map[string]string{"error": "bad_request"})
				return
			}
			if req.Kind == "" {
				req.Kind = "trial"
			}
			created := codes.CreateBatch(req.Kind, req.Days, req.Count)
			payJSON(w, 201, map[string]any{"codes": created})
		default:
			payJSON(w, 405, map[string]string{"error": "method"})
		}
	})

	mux.HandleFunc("/v2/admin/codes/", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := adminAuth(r); !ok {
			payJSON(w, 401, map[string]string{"error": "unauthorized"})
			return
		}
		if r.Method != http.MethodPost {
			payJSON(w, 405, map[string]string{"error": "method"})
			return
		}
		rest := strings.TrimPrefix(r.URL.Path, "/v2/admin/codes/")
		parts := strings.Split(rest, "/")
		if len(parts) == 2 && parts[1] == "void" {
			if !codes.Void(parts[0]) {
				payJSON(w, 409, map[string]string{"error": "cannot_void"})
				return
			}
			payJSON(w, 200, map[string]any{"ok": true})
			return
		}
		payJSON(w, 404, map[string]string{"error": "not_found"})
	})

	mux.HandleFunc("/v2/admin/orders", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := adminAuth(r); !ok {
			payJSON(w, 401, map[string]string{"error": "unauthorized"})
			return
		}
		if r.Method != http.MethodGet {
			payJSON(w, 405, map[string]string{"error": "method"})
			return
		}
		s.paySvc.mu.Lock()
		list := make([]map[string]any, 0, len(s.paySvc.st.Orders))
		for _, o := range s.paySvc.st.Orders {
			list = append(list, map[string]any{
				"id":           o.ID,
				"code":         o.Code,
				"accountLast4": last4(o.AccountKey),
				"plan":         o.Plan,
				"days":         o.Days,
				"way":          o.Way,
				"network":      o.Network,
				"currency":     o.Currency,
				"amount":       PayFormat(o.Way, o.TotalMinor),
				"totalMinor":   o.TotalMinor,
				"status":       o.Status,
				"claimNote":    o.ClaimNote,
				"txHash":       o.TxHash,
				"rejectReason": o.RejectReason,
				"createdAt":    o.CreatedAt,
				"expiresAt":    o.ExpiresAt,
			})
		}
		s.paySvc.mu.Unlock()
		sort.Slice(list, func(i, j int) bool {
			return list[i]["createdAt"].(time.Time).After(list[j]["createdAt"].(time.Time))
		})
		payJSON(w, 200, map[string]any{"orders": list})
	})

	mux.HandleFunc("/v2/admin/customers", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := adminAuth(r); !ok {
			payJSON(w, 401, map[string]string{"error": "unauthorized"})
			return
		}
		q := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("q")))
		s.store.mu.Lock()
		out := make([]map[string]any, 0)
		for _, acc := range s.store.state.Accounts {
			l4 := last4(acc.Key)
			if q != "" && !strings.Contains(strings.ToUpper(l4), q) {
				continue
			}
			out = append(out, map[string]any{
				"last4":         l4,
				"planCode":      acc.PlanCode,
				"expiresAt":     acc.ExpiresAt,
				"daysRemaining": daysRemaining(acc.ExpiresAt),
				"devicesCount":  len(acc.Devices),
				"createdAt":     acc.CreatedAt,
			})
		}
		s.store.mu.Unlock()
		sort.Slice(out, func(i, j int) bool {
			return out[i]["createdAt"].(time.Time).After(out[j]["createdAt"].(time.Time))
		})
		payJSON(w, 200, map[string]any{"customers": out})
	})

	mux.HandleFunc("/v2/admin/customers/", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := adminAuth(r); !ok {
			payJSON(w, 401, map[string]string{"error": "unauthorized"})
			return
		}
		if r.Method != http.MethodPost {
			payJSON(w, 405, map[string]string{"error": "method"})
			return
		}
		rest := strings.TrimPrefix(r.URL.Path, "/v2/admin/customers/")
		parts := strings.Split(rest, "/")
		if len(parts) != 2 {
			payJSON(w, 404, map[string]string{"error": "not_found"})
			return
		}
		targetLast4 := strings.ToUpper(strings.TrimSpace(parts[0]))
		if parts[1] == "revoke" {
			var req struct {
				Confirm string `json:"confirm"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(targetLast4) != 4 || req.Confirm != targetLast4 {
				payJSON(w, 400, map[string]string{"error": "confirmation_required"})
				return
			}
			status, code := s.store.revokeAccountBySuffix(targetLast4)
			if status != http.StatusOK {
				payJSON(w, status, map[string]string{"error": code})
				return
			}
			payJSON(w, 200, map[string]bool{"ok": true})
			return
		}
		var fullKey string
		s.store.mu.Lock()
		for k := range s.store.state.Accounts {
			if strings.ToUpper(last4(k)) == targetLast4 {
				fullKey = k
				break
			}
		}
		s.store.mu.Unlock()
		if fullKey == "" {
			payJSON(w, 404, map[string]string{"error": "customer_not_found"})
			return
		}

		switch parts[1] {
		case "adjust":
			var req struct {
				Days   int    `json:"days"`
				Reason string `json:"reason"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Reason) == "" {
				payJSON(w, 400, map[string]string{"error": "reason_required"})
				return
			}
			now := time.Now().UTC()
			var err error
			if req.Days >= 0 {
				_, err = s.store.ExtendAccount(fullKey, req.Days, now)
			} else {
				err = s.store.ReduceAccount(fullKey, -req.Days, now)
			}
			if err != nil {
				payJSON(w, 500, map[string]string{"error": "persist_failed"})
				return
			}
			payJSON(w, 200, map[string]any{"ok": true})
		case "reset-devices":
			s.store.mu.Lock()
			if acc, ok := s.store.state.Accounts[fullKey]; ok {
				prevDevices := acc.Devices
				acc.Devices = nil
				if err := s.store.persistStateLocked(); err != nil {
					acc.Devices = prevDevices
					s.store.mu.Unlock()
					payJSON(w, 500, map[string]string{"error": "persist_failed"})
					return
				}
			}
			s.store.mu.Unlock()
			payJSON(w, 200, map[string]any{"ok": true})
		default:
			payJSON(w, 404, map[string]string{"error": "not_found"})
		}
	})
}

func (s *Store) revokeAccountBySuffix(suffix string) (int, string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var key string
	for candidate := range s.state.Accounts {
		if !strings.EqualFold(last4(candidate), suffix) {
			continue
		}
		if key != "" {
			return http.StatusConflict, "ambiguous_key_suffix"
		}
		key = candidate
	}
	if key == "" {
		return http.StatusNotFound, "customer_not_found"
	}
	account := s.state.Accounts[key]
	delete(s.state.Accounts, key)
	if err := s.persistStateLocked(); err != nil {
		s.state.Accounts[key] = account
		return http.StatusInternalServerError, "revoke_persistence_failed"
	}
	return http.StatusOK, ""
}
