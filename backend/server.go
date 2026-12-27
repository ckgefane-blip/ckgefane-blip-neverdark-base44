package main

import (
	"crypto/subtle"
	"encoding/json"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Server struct {
	store       *Store
	paySvc      *PayService
	codeStore   *PayCodeStore
	cp          *ControlPlaneState
	nexus       *NexusControl
	atlas       *AtlasAggregator
	ledger      *ReliabilityLedger
	adminSecret string
	ownerOnce   sync.Once
	ownerAuth   PayAdminAuth
	bpSvc       *bpService
	hookSecret  string
	trialIPs    *trialIPLimiter
	payInitErr  error
}

func NewServer(store *Store) *Server {
	payPath := "data/payments.json"
	codesPath := "data/pay_codes.json"
	bpPath := "data/pay_blueprint.json"
	if store != nil && store.filePath != "" {
		dir := filepath.Dir(store.filePath)
		payPath = filepath.Join(dir, "payments.json")
		codesPath = filepath.Join(dir, "pay_codes.json")
		bpPath = filepath.Join(dir, "pay_blueprint.json")
	}
	var payInitErr error
	paySvc, err := NewPayService(payPath, store)
	if err != nil {
		paySvc = nil
		payInitErr = err
		log.Printf("pay service init failed (fail-closed): %v", err)
	} else {
		if migrated, merr := paySvc.MigrateBlueprintLinks(bpPath); merr != nil {
			log.Printf("pay link migration failed (fail-closed): %v", merr)
			paySvc = nil
			payInitErr = merr
		} else if migrated > 0 {
			log.Printf("pay migrated %d Telegram link(s) from blueprint", migrated)
		}
		if paySvc != nil {
			seedPaySettingsFromEnv(paySvc)
			if repaired, rerr := paySvc.ReconcileDurableReceipts(); rerr != nil {
				log.Printf("pay reconcile failed (fail-closed): %v", rerr)
				paySvc = nil
				payInitErr = rerr
			} else if repaired > 0 {
				log.Printf("pay reconciled %d order(s) from durable receipts on startup", repaired)
			}
			wirePayNotify(paySvc)
		}
	}
	return &Server{
		store:       store,
		paySvc:      paySvc,
		payInitErr:  payInitErr,
		codeStore:   NewPayCodeStore(codesPath),
		adminSecret: os.Getenv("ADMIN_SECRET"),
		hookSecret:  os.Getenv("WEBHOOK_SECRET"),
		trialIPs:    newTrialIPLimiter(trialsPerIPPerDay, 24*time.Hour),
	}
}

// trialsPerIPPerDay caps free trials from one address. Mobile carriers put many
// people behind one address, so the cap is not 1; the per-device rule does most of the work.
const trialsPerIPPerDay = 3

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("GET /v3/checkout/catalog", s.handleCheckoutCatalog)
	mux.HandleFunc("GET /v3/checkout/orders/latest", s.handleCheckoutOrders)
	mux.HandleFunc("GET /v3/checkout/orders/{id}", s.handleCheckoutOrders)
	mux.HandleFunc("POST /v3/checkout/orders", s.handleCheckoutOrders)
	mux.HandleFunc("POST /v3/checkout/orders/{id}/simulate", s.handleCheckoutOrders)
	mux.HandleFunc("/v1/accounts/register", s.handleRegister)
	mux.HandleFunc("/v1/accounts/me", s.handleAccountMe)
	mux.HandleFunc("/v1/accounts/devices", s.handleRemoveDevice)
	mux.HandleFunc("/v1/accounts/subscription", s.handleAccountSubscription)
	mux.HandleFunc("/sub/", s.handleSubscription)
	mux.HandleFunc("/v1/node/clients", s.handleNodeClients)
	mux.HandleFunc("/v1/node/clients/ack", s.handleNodeClientsAck)
	mux.HandleFunc("/v1/admin/node-sync", s.handleAdminNodeSyncStatus)
	mux.HandleFunc("/v1/gifts/redeem", s.handleRedeemGift)
	mux.HandleFunc("/v1/admin/gifts", s.handleAdminCreateGift)
	mux.HandleFunc("/v1/admin/nodes", s.handleAdminSetNodes)
	// Code-level retirement of legacy /v1/payments/* mutating routes (410 Gone)
	// regardless of DISABLE_LEGACY_V1_PAYMENTS. Historical reads stay available.
	retiredLegacy := func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusGone, map[string]string{
			"error":   "legacy_payment_retired",
			"message": "Legacy /v1/payments mutation endpoints are retired. Use /v2/orders.",
		})
	}
	for _, p := range []string{
		"/v1/payments/checkout",
		"/v1/payments/direct-crypto",
		"/v1/payments/direct-sbp",
		"/v1/payments/direct-ngn",
		"/v1/payments/mark-paid",
		"/v1/payments/verify-tx",
		"/v1/payments/verify",
		"/v1/payments/webhook",
		"/v1/payments/webhook/paystack",
		"/v1/payments/webhook/stripe",
		"/v1/payments/webhook/nowpayments",
		"/v1/payments/webhook/yookassa",
		"/v1/admin/approve-order",
	} {
		mux.HandleFunc(p, retiredLegacy)
	}
	mux.HandleFunc("/v1/payments/orders", s.handleOrderStatus)
	mux.HandleFunc("/v1/admin/orders", s.handleAdminListOrders)
	mux.HandleFunc("/admin", s.handleAdminDashboard)
	mux.HandleFunc("/v1/nodes", s.handleNodes)
	mux.HandleFunc("/v1/weather", s.handleWeather)
	mux.HandleFunc("/v1/weather/report", s.handleWeatherReport)
	mux.HandleFunc("/v1/public/catalog", s.handlePublicCatalog)
	mux.HandleFunc("GET /apk-meta", handleAPKMeta)
	mux.HandleFunc("/v1/egress", s.handleEgressCheck)
	s.registerBlueprintPayments(mux)
	s.registerControlPlaneV1(mux)
	s.registerNexusControlV1(mux)
	mux.HandleFunc("/", s.handleLandingPage)
	if s.paySvc != nil {
		roleAuth := PayRoleAuth(s.adminSecret, os.Getenv("ADMIN_TOTP_SECRET"), os.Getenv("CONFIRMER_SECRET"))
		(&PayHTTP{
			Svc: s.paySvc,
			Account: func(r *http.Request) (string, bool) {
				k := strings.TrimSpace(r.Header.Get("X-Account-Key"))
				if k == "" {
					return "", false
				}
				if _, err := s.store.GetAccount(k, "", "", ""); err != nil {
					return "", false
				}
				return k, true
			},
			Admin:  roleAuth,
			Prefix: "/v2",
		}).Register(mux)
		RegisterV2Extensions(mux, s, s.codeStore, roleAuth)
	} else if s.payInitErr != nil {
		unavail := func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error":   "payment_unavailable",
				"message": "Payment service failed startup reconciliation and is disabled.",
			})
		}
		for _, p := range []string{
			"/v2/payment-card",
			"/v2/orders",
			"/v2/orders/",
			"/v2/admin/claims",
			"/v2/admin/orders/",
			"/v2/admin/unmatched",
			"/v2/admin/unmatched/",
			"/v2/admin/settings",
			"/v2/admin/summary",
			"/v2/admin/ledger.csv",
		} {
			mux.HandleFunc(p, unavail)
		}
	}
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func daysRemaining(expires time.Time) int {
	rem := time.Until(expires).Hours() / 24.0
	if rem <= 0 {
		return 0
	}
	return int(math.Ceil(rem))
}

func accountPayload(acc *Account) map[string]any {
	days := daysRemaining(acc.ExpiresAt)
	return map[string]any{
		"key":             acc.Key,
		"planCode":        acc.PlanCode,
		"expiresAt":       acc.ExpiresAt,
		"daysRemaining":   days,
		"active":          days > 0,
		"devices":         acc.Devices,
		"paidDeviceLimit": acc.PaidDeviceLimit,
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"service": "neverdark-control-plane",
		"time":    time.Now().UTC(),
	})
}

func (s *Server) handleEgressCheck(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	country := strings.ToUpper(strings.TrimSpace(r.Header.Get("CF-IPCountry")))
	if country == "XX" || country == "T1" {
		country = ""
	}
	countryName, city := "", ""
	if s.store != nil && ip != "" {
		for _, n := range s.store.ListNodes() {
			if strings.Contains(n.URI, "@"+ip+":") || strings.Contains(n.URI, "@"+ip+"?") {
				if country == "" {
					country = strings.ToUpper(n.CountryCode)
				}
				if strings.EqualFold(n.CountryCode, country) {
					countryName, city = n.CountryName, n.City
				}
				break
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"ip":          ip,
		"country":     country,
		"countryName": countryName,
		"city":        city,
		"time":        time.Now().UTC(),
	})
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		DeviceID   string `json:"deviceId"`
		DeviceName string `json:"deviceName"`
		Platform   string `json:"platform"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	// A free trial is given once per device, and at most trialsPerIPPerDay per
	// address, so clearing app data or scripting new device IDs stops paying out.
	// Over the cap the account is still created, just without trial days.
	ipSecret := strings.TrimSpace(os.Getenv("TRIAL_IP_HMAC_SECRET"))
	if ipSecret == "" {
		ipSecret = s.adminSecret
	}
	acc, err := s.store.RegisterAccountWithTrialAndIPErr(req.DeviceID, req.DeviceName, req.Platform, clientIP(r), ipSecret, trialsPerIPPerDay)
	if err != nil {
		log.Printf("register account persist failed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "account_persistence_failed"})
		return
	}
	writeJSON(w, http.StatusCreated, accountPayload(acc))
}

func (s *Server) handleAccountMe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	key := r.Header.Get("X-Account-Key")
	if key == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing X-Account-Key"})
		return
	}
	acc, err := s.store.GetAccount(
		key,
		r.Header.Get("X-Device-Id"),
		r.Header.Get("X-Device-Name"),
		r.Header.Get("X-Platform"),
	)
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, accountPayload(acc))
}

func (s *Server) handleRemoveDevice(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete && r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	key := r.Header.Get("X-Account-Key")
	var req struct {
		DeviceID string `json:"deviceId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if key == "" || req.DeviceID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "X-Account-Key and deviceId required"})
		return
	}
	acc, err := s.store.RemoveDevice(key, req.DeviceID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, accountPayload(acc))
}

func (s *Server) handleRedeemGift(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	key := r.Header.Get("X-Account-Key")
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || key == "" || req.Code == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "X-Account-Key and code required"})
		return
	}
	acc, addedDays, err := s.store.RedeemVoucher(key, req.Code)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	resp := accountPayload(acc)
	resp["addedDays"] = addedDays
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAdminCreateGift(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if !s.ownerOnly(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	var req struct {
		Code string `json:"code"`
		Days int    `json:"days"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Days <= 0 {
		req.Days = 30
	}
	v := s.store.CreateVoucher(req.Code, req.Days)
	writeJSON(w, http.StatusCreated, v)
}

func (s *Server) handleAdminSetNodes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if !s.ownerOnly(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	var req struct {
		Nodes []ExitNode `json:"nodes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	s.store.SetNodes(req.Nodes)
	writeJSON(w, http.StatusOK, map[string]any{"count": len(req.Nodes)})
}

func (s *Server) handleCheckout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	key := r.Header.Get("X-Account-Key")
	if key == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing X-Account-Key"})
		return
	}
	if _, err := s.store.GetAccount(key, "", "", ""); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}

	var req struct {
		PlanCode string `json:"planCode"`
		Currency string `json:"currency"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	spec, ok := Plans[strings.ToUpper(req.PlanCode)]
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid planCode (M1, M3, M12)"})
		return
	}
	provider := map[string]string{
		"USD":    "stripe",
		"NGN":    "paystack",
		"RUB":    "yookassa",
		"CRYPTO": "bybit",
	}[strings.ToUpper(req.Currency)]
	if provider == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid currency (USD, NGN, RUB, Crypto)"})
		return
	}

	order := &Order{
		ID:          generateOrderID(),
		AccountKey:  key,
		PlanCode:    spec.Code,
		Currency:    req.Currency,
		Provider:    provider,
		AmountCents: spec.USDCent,
		Days:        spec.Days,
		Status:      "waiting",
		CreatedAt:   time.Now().UTC(),
	}

	checkoutURL, providerRef, err := CreateProviderCheckout(order)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error":    "provider_not_configured",
			"provider": provider,
			"detail":   err.Error(),
		})
		return
	}
	order.CheckoutURL = checkoutURL
	order.ProviderRef = providerRef
	s.store.CreateOrder(order)
	writeJSON(w, http.StatusCreated, order)
}

func (s *Server) handlePaymentProviders(w http.ResponseWriter, r *http.Request) {
	cfg := LoadDirectCryptoConfig()
	writeJSON(w, http.StatusOK, map[string]any{
		"providers": ProviderStatus(),
		"direct":    cfg,
	})
}

func (s *Server) handleDirectCryptoOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	key := r.Header.Get("X-Account-Key")
	if key == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing X-Account-Key"})
		return
	}
	if _, err := s.store.GetAccount(key, "", "", ""); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	var req struct {
		PlanCode string `json:"planCode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	spec, ok := Plans[strings.ToUpper(req.PlanCode)]
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid planCode"})
		return
	}
	cfg := LoadDirectCryptoConfig()
	if cfg.BEP20Address == "" && cfg.TONAddress == "" && cfg.BybitUID == "" && cfg.TelegramBot == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "no direct wallet (USDT_BEP20_ADDRESS / TON_ADDRESS / BYBIT_UID / TELEGRAM_BOT_USERNAME) configured on server",
		})
		return
	}

	order := &Order{
		ID:          generateOrderID(),
		AccountKey:  key,
		PlanCode:    spec.Code,
		Currency:    "USDT",
		Provider:    "direct_crypto",
		AmountCents: spec.USDCent,
		Days:        spec.Days,
		Status:      "waiting",
		CreatedAt:   time.Now().UTC(),
	}
	s.store.CreateOrder(order)

	tgURL := ""
	if cfg.TelegramBot != "" {
		tgURL = "https://t.me/" + cfg.TelegramBot + "?start=" + order.ID
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"order":        order,
		"amountUsdt":   float64(spec.USDCent) / 100.0,
		"bep20Address": cfg.BEP20Address,
		"tonAddress":   cfg.TONAddress,
		"bybitUid":     cfg.BybitUID,
		"telegramUrl":  tgURL,
	})
}

func (s *Server) handleVerifyTx(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		OrderID string `json:"orderId"`
		Network string `json:"network"`
		TxHash  string `json:"txHash"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.OrderID == "" || req.TxHash == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "orderId, network, and txHash required"})
		return
	}
	cfg := LoadDirectCryptoConfig()
	if err := VerifyOnChainTx(req.Network, req.TxHash, cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	o, acc, err := s.store.CompleteOrderWithTx(req.OrderID, req.Network, req.TxHash)
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"paid":    true,
		"order":   o,
		"account": accountPayload(acc),
	})
}

func (s *Server) handleDirectSbpOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	key := r.Header.Get("X-Account-Key")
	if key == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing X-Account-Key"})
		return
	}
	if _, err := s.store.GetAccount(key, "", "", ""); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	var req struct {
		PlanCode string `json:"planCode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	spec, ok := Plans[strings.ToUpper(req.PlanCode)]
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid planCode"})
		return
	}
	cfg := LoadDirectCryptoConfig()
	if cfg.SBPPhone == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "SBP_PHONE not configured on server"})
		return
	}
	order := &Order{
		ID:          generateOrderID(),
		AccountKey:  key,
		PlanCode:    spec.Code,
		Currency:    "RUB",
		Provider:    "direct_sbp",
		AmountCents: spec.USDCent,
		Days:        spec.Days,
		Status:      "waiting",
		CreatedAt:   time.Now().UTC(),
	}
	s.store.CreateOrder(order)
	amountRub := (spec.USDCent / 100) * 93
	writeJSON(w, http.StatusCreated, map[string]any{
		"order":        order,
		"amountRub":    amountRub,
		"sbpPhone":     cfg.SBPPhone,
		"sbpBank":      cfg.SBPBank,
		"sbpRecipient": cfg.SBPRecipient,
	})
}

func (s *Server) handleDirectNgnOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	key := r.Header.Get("X-Account-Key")
	if key == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing X-Account-Key"})
		return
	}
	if _, err := s.store.GetAccount(key, "", "", ""); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	var req struct {
		PlanCode string `json:"planCode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	spec, ok := Plans[strings.ToUpper(req.PlanCode)]
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid planCode"})
		return
	}
	cfg := LoadDirectCryptoConfig()
	if cfg.NGNAccountNo == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "NGN_ACCOUNT_NUMBER not configured on server"})
		return
	}
	order := &Order{
		ID:          generateOrderID(),
		AccountKey:  key,
		PlanCode:    spec.Code,
		Currency:    "NGN",
		Provider:    "direct_ngn",
		AmountCents: spec.USDCent,
		Days:        spec.Days,
		Status:      "waiting",
		CreatedAt:   time.Now().UTC(),
	}
	s.store.CreateOrder(order)
	amountNgn := (spec.USDCent / 100) * 1550
	writeJSON(w, http.StatusCreated, map[string]any{
		"order":            order,
		"amountNgn":        amountNgn,
		"ngnBankName":      cfg.NGNBankName,
		"ngnAccountNumber": cfg.NGNAccountNo,
		"ngnAccountName":   cfg.NGNAccountNm,
	})
}

func (s *Server) handleMarkOrderPaid(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		OrderID string `json:"orderId"`
		Note    string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.OrderID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "orderId required"})
		return
	}
	o, ok := s.store.GetOrder(req.OrderID)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "order not found"})
		return
	}
	if o.Status == "waiting" {
		o.Status = "confirming"
		o.ProviderRef = strings.TrimSpace(req.Note)
		s.store.CreateOrder(o)
		go notifyTelegramAdmin(o, o.ProviderRef)
	}
	writeJSON(w, http.StatusOK, map[string]any{"order": o})
}

func (s *Server) handleAdminApproveOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if !s.ownerOnly(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	var req struct {
		OrderID string `json:"orderId"`
		TxRef   string `json:"txRef"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.OrderID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "orderId required"})
		return
	}
	o, acc, err := s.store.CompleteOrderWithTx(req.OrderID, "SBP", req.TxRef)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"approved": true,
		"order":    o,
		"account":  accountPayload(acc),
	})
}

func (s *Server) handleVerifyOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		OrderID string `json:"orderId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.OrderID == "" {
		req.OrderID = r.URL.Query().Get("id")
	}
	o, ok := s.store.GetOrder(req.OrderID)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "order not found"})
		return
	}
	if o.Status == "active" {
		acc, _ := s.store.GetAccount(o.AccountKey, "", "", "")
		writeJSON(w, http.StatusOK, map[string]any{"paid": true, "order": o, "account": accountPayload(acc)})
		return
	}
	paid, status, err := VerifyOrderWithProvider(o)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	if !paid {
		writeJSON(w, http.StatusOK, map[string]any{"paid": false, "status": status, "order": o})
		return
	}
	completed, acc, err := s.store.CompleteOrder(o.ID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"paid": true, "order": completed, "account": accountPayload(acc)})
}

func (s *Server) handlePaystackWebhook(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	if !VerifyPaystackSignature(raw, r.Header.Get("X-Paystack-Signature"), os.Getenv("PAYSTACK_SECRET_KEY")) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid signature"})
		return
	}
	var ev struct {
		Event string `json:"event"`
		Data  struct {
			Reference string `json:"reference"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &ev)
	if ev.Event == "charge.success" && ev.Data.Reference != "" {
		_, _, _ = s.store.CompleteOrder(ev.Data.Reference)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"received": true})
}

func (s *Server) handleStripeWebhook(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	if !VerifyStripeSignature(raw, r.Header.Get("Stripe-Signature"), os.Getenv("STRIPE_WEBHOOK_SECRET")) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid signature"})
		return
	}
	var ev struct {
		Type string `json:"type"`
		Data struct {
			Object struct {
				ClientReferenceID string `json:"client_reference_id"`
			} `json:"object"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &ev)
	if ev.Type == "checkout.session.completed" && ev.Data.Object.ClientReferenceID != "" {
		_, _, _ = s.store.CompleteOrder(ev.Data.Object.ClientReferenceID)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"received": true})
}

func (s *Server) handleNowPaymentsWebhook(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	if !VerifyNowPaymentsSignature(raw, r.Header.Get("x-nowpayments-sig"), os.Getenv("NOWPAYMENTS_IPN_SECRET")) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid signature"})
		return
	}
	var ev struct {
		PaymentStatus string `json:"payment_status"`
		OrderID       string `json:"order_id"`
	}
	_ = json.Unmarshal(raw, &ev)
	if (ev.PaymentStatus == "finished" || ev.PaymentStatus == "confirmed") && ev.OrderID != "" {
		_, _, _ = s.store.CompleteOrder(ev.OrderID)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"received": true})
}

func (s *Server) handleYooKassaWebhook(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var ev struct {
		Event  string `json:"event"`
		Object struct {
			Metadata struct {
				OrderID string `json:"order_id"`
			} `json:"metadata"`
		} `json:"object"`
	}
	_ = json.Unmarshal(raw, &ev)
	if ev.Event == "payment.succeeded" && ev.Object.Metadata.OrderID != "" {
		if o, ok := s.store.GetOrder(ev.Object.Metadata.OrderID); ok {
			if paid, _, err := VerifyOrderWithProvider(o); err == nil && paid {
				_, _, _ = s.store.CompleteOrder(o.ID)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"received": true})
}

func (s *Server) handleOrderStatus(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing id"})
		return
	}
	o, ok := s.store.GetOrder(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "order not found"})
		return
	}
	// An order ID alone is not a credential: the owner's Account Key must match,
	// and the key itself is never returned.
	key := strings.TrimSpace(r.Header.Get("X-Account-Key"))
	if key == "" || subtle.ConstantTimeCompare([]byte(key), []byte(o.AccountKey)) != 1 {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "account_key_required"})
		return
	}
	safe := *o
	safe.AccountKey = ""
	writeJSON(w, http.StatusOK, safe)
}

func (s *Server) handleWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if s.hookSecret == "" || r.Header.Get("X-Webhook-Secret") != s.hookSecret {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	var req struct {
		OrderID string `json:"orderId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.OrderID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "orderId required"})
		return
	}
	o, acc, err := s.store.CompleteOrder(req.OrderID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"order":   o,
		"account": accountPayload(acc),
	})
}

func (s *Server) handleNodes(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("X-Account-Key")
	if key == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing X-Account-Key"})
		return
	}
	acc, err := s.store.GetAccount(key, "", "", "")
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	if daysRemaining(acc.ExpiresAt) <= 0 {
		writeJSON(w, http.StatusPaymentRequired, map[string]string{"error": "entitlement expired"})
		return
	}
	nc := s.ensureNexus()
	nc.mu.Lock()
	gateways := make([]*NexusGatewayStatus, 0, len(nc.gateways))
	for _, gw := range nc.gateways {
		gateways = append(gateways, gw)
	}
	nc.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"nodes":         s.store.ListNodes(),
		"nexusEnabled":  nc.Enabled(),
		"nexusCaPem":    nc.caPEM,
		"nexusGateways": gateways,
	})
}

func (s *Server) handleWeather(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"regions": s.store.AggregateWeather(),
	})
}

func (s *Server) handleWeatherReport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var rep WeatherReport
	if err := json.NewDecoder(r.Body).Decode(&rep); err != nil || rep.CountryCode == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "countryCode and status required"})
		return
	}
	rep.ReportedAt = time.Now().UTC()
	s.store.AddWeatherReport(rep)
	writeJSON(w, http.StatusAccepted, map[string]bool{"accepted": true})
}
