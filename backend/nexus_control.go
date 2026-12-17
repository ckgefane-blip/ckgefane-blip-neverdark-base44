package main

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const nexusCertTTL = 24 * time.Hour

type NexusDeviceSlot struct {
	AccountKey string    `json:"accountKey"`
	DeviceID   string    `json:"deviceId"`
	AssignedIP string    `json:"assignedIp"`
	CertSHA256 string    `json:"certSha256"`
	ExpiresAt  time.Time `json:"expiresAt"`
	Revoked    bool      `json:"revoked"`
	RevokedAt  time.Time `json:"revokedAt,omitempty"`
}

type NexusGatewayStatus struct {
	GatewayID      string            `json:"gatewayId"`
	EgressIP       string            `json:"egressIp"`
	ActiveSessions int               `json:"activeSessions"`
	CPUPct         float64           `json:"cpuPct"`
	MemPct         float64           `json:"memPct"`
	Endpoints      map[string]string `json:"endpoints,omitempty"`
	LabOnly        bool              `json:"labOnly"`
	LastHeartbeat  time.Time         `json:"lastHeartbeat"`
}

type NexusControl struct {
	mu           sync.Mutex
	caCert       *x509.Certificate
	caKey        ed25519.PrivateKey
	caPEM        string
	gatewayToken string
	enabled      bool
	slots        map[string]*NexusDeviceSlot // key: accountKey + ":" + deviceId
	revoked      map[string]time.Time        // certSha256 -> revokedAt
	gateways     map[string]*NexusGatewayStatus
	pool         netip.Prefix
	ipOwner      map[string]string // assigned IP -> slot key
	serial       int64
}

func newNexusControl(dataDir string) (*NexusControl, error) {
	nc := &NexusControl{
		gatewayToken: strings.TrimSpace(os.Getenv("NEXUS_GATEWAY_TOKEN")),
		enabled:      strings.EqualFold(strings.TrimSpace(os.Getenv("NEXUS_ENABLED")), "true"),
		slots:        make(map[string]*NexusDeviceSlot),
		revoked:      make(map[string]time.Time),
		gateways:     make(map[string]*NexusGatewayStatus),
		ipOwner:      make(map[string]string),
		serial:       100,
	}
	cidr := strings.TrimSpace(os.Getenv("NEXUS_TUNNEL_CIDR"))
	if cidr == "" {
		cidr = "198.51.100.0/24" // must match the gateway -pool flag
	}
	pfx, err := netip.ParsePrefix(cidr)
	if err != nil || !pfx.Addr().Is4() || pfx.Bits() < 16 || pfx.Bits() > 30 {
		return nil, fmt.Errorf("invalid NEXUS_TUNNEL_CIDR %q", cidr)
	}
	nc.pool = pfx.Masked()

	caCertPath := filepath.Join(dataDir, "nexus_ca.crt")
	caKeyPath := filepath.Join(dataDir, "nexus_ca.key")
	if certB, err1 := os.ReadFile(caCertPath); err1 == nil {
		if keyB, err2 := os.ReadFile(caKeyPath); err2 == nil {
			if err := nc.loadCA(certB, keyB); err == nil {
				return nc, nil
			}
		}
	}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "NEVERDARK NEXUS Device CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		return nil, err
	}
	caCert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})

	if dataDir != "" {
		_ = os.MkdirAll(dataDir, 0o700)
		_ = os.WriteFile(caCertPath, certPEM, 0o644)
		_ = os.WriteFile(caKeyPath, keyPEM, 0o600)
	}

	nc.caCert = caCert
	nc.caKey = priv
	nc.caPEM = string(certPEM)
	return nc, nil
}

func (nc *NexusControl) loadCA(certPEM, keyPEM []byte) error {
	cb, _ := pem.Decode(certPEM)
	kb, _ := pem.Decode(keyPEM)
	if cb == nil || kb == nil {
		return errors.New("invalid CA PEM")
	}
	cert, err := x509.ParseCertificate(cb.Bytes)
	if err != nil {
		return err
	}
	parsedKey, err := x509.ParsePKCS8PrivateKey(kb.Bytes)
	if err != nil {
		return err
	}
	edKey, ok := parsedKey.(ed25519.PrivateKey)
	if !ok {
		return errors.New("NEXUS CA key must be Ed25519")
	}
	nc.caCert = cert
	nc.caKey = edKey
	nc.caPEM = string(certPEM)
	return nil
}

func (nc *NexusControl) Enabled() bool {
	return nc.enabled
}

func (nc *NexusControl) issueFromCSR(accountKey, deviceID, csrPEM string, now time.Time) (*NexusDeviceSlot, string, error) {
	block, _ := pem.Decode([]byte(csrPEM))
	if block == nil || block.Type != "CERTIFICATE REQUEST" {
		return nil, "", errors.New("invalid CSR PEM")
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return nil, "", fmt.Errorf("parse CSR: %w", err)
	}
	if err := csr.CheckSignature(); err != nil {
		return nil, "", fmt.Errorf("invalid CSR signature: %w", err)
	}
	switch csr.PublicKey.(type) {
	case ed25519.PublicKey, *ecdsa.PublicKey:
	default:
		return nil, "", errors.New("CSR public key must be Ed25519 or ECDSA")
	}

	nc.mu.Lock()
	defer nc.mu.Unlock()

	slotKey := accountKey + ":" + deviceID
	slot := nc.slots[slotKey]
	var assignedIP string
	if slot != nil && slot.AssignedIP != "" {
		assignedIP = slot.AssignedIP
	} else {
		ip, err := nc.allocateIPLocked(slotKey)
		if err != nil {
			return nil, "", err
		}
		assignedIP = ip
	}

	nc.serial++
	expiresAt := now.Add(nexusCertTTL)
	cnSum := sha256.Sum256([]byte(slotKey))
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(nc.serial),
		Subject:      pkix.Name{CommonName: "nx-" + hex.EncodeToString(cnSum[:8])},
		NotBefore:    now.Add(-1 * time.Minute),
		NotAfter:     expiresAt,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		// The gateway and the device both read the tunnel address from here.
		IPAddresses: []net.IP{net.ParseIP(assignedIP)},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, nc.caCert, csr.PublicKey, nc.caKey)
	if err != nil {
		return nil, "", err
	}
	fp := sha256.Sum256(der)
	fpHex := hex.EncodeToString(fp[:])
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))

	newSlot := &NexusDeviceSlot{
		AccountKey: accountKey,
		DeviceID:   deviceID,
		AssignedIP: assignedIP,
		CertSHA256: fpHex,
		ExpiresAt:  expiresAt,
	}
	nc.slots[slotKey] = newSlot
	return newSlot, certPEM, nil
}

// allocateIPLocked returns the first free host address in the pool, skipping
// the network address, the gateway (.1) and the broadcast address.
func (nc *NexusControl) allocateIPLocked(slotKey string) (string, error) {
	base := nc.pool.Addr().As4()
	start := uint32(base[0])<<24 | uint32(base[1])<<16 | uint32(base[2])<<8 | uint32(base[3])
	total := uint32(1) << (32 - nc.pool.Bits())
	for i := uint32(2); i < total-1; i++ {
		v := start + i
		ip := netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}).String()
		if _, used := nc.ipOwner[ip]; !used {
			nc.ipOwner[ip] = slotKey
			return ip, nil
		}
	}
	return "", errors.New("NEXUS tunnel address pool exhausted")
}

// gatewayCAPEM returns the public CA certificate that signed the gateway's TLS
// certificate. It is operator-provided (a public certificate, not a secret).
func (nc *NexusControl) gatewayCAPEM(dataDir string) string {
	b, err := os.ReadFile(filepath.Join(dataDir, "nexus_gateway_ca.pem"))
	if err != nil {
		return ""
	}
	return string(b)
}

func (s *Server) dataDir() string {
	if s.store != nil && s.store.filePath != "" {
		return filepath.Dir(s.store.filePath)
	}
	return "data"
}

var nexusInitMu sync.Mutex

func (s *Server) ensureNexus() *NexusControl {
	nexusInitMu.Lock()
	defer nexusInitMu.Unlock()
	if s.nexus == nil {
		dataDir := "data"
		if s.store != nil && s.store.filePath != "" {
			dataDir = filepath.Dir(s.store.filePath)
		}
		nc, err := newNexusControl(dataDir)
		if err == nil {
			s.nexus = nc
		}
	}
	return s.nexus
}

func (s *Server) registerNexusControlV1(mux *http.ServeMux) {
	mux.HandleFunc("/v1/nexus/devices/register", s.handleNexusRegisterDevice)
	mux.HandleFunc("/v1/nexus/devices/renew", s.handleNexusRegisterDevice)
	mux.HandleFunc("/v1/nexus/devices/revoke", s.handleNexusRevokeDevice)
	mux.HandleFunc("/v1/nexus/revocations", s.handleNexusRevocations)
	mux.HandleFunc("/v1/nexus/gateways/heartbeat", s.handleNexusGatewayHeartbeat)
	mux.HandleFunc("/v1/nexus/recipes", s.handleNexusRecipes)
	mux.HandleFunc("/v1/nexus/atlas", s.handleNexusAtlas)
	mux.HandleFunc("/v1/nexus/atlas/summary", s.handleNexusAtlasSummary)
	mux.HandleFunc("/v1/nexus/ledger", s.handleNexusLedger)
}

func (s *Server) authenticateAccount(w http.ResponseWriter, r *http.Request) (*Account, string, bool) {
	key := strings.TrimSpace(r.Header.Get("X-Account-Key"))
	if key == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing X-Account-Key"})
		return nil, "", false
	}
	acc, err := s.store.GetAccount(key, "", "", "")
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return nil, "", false
	}
	if daysRemaining(acc.ExpiresAt) <= 0 {
		writeJSON(w, http.StatusPaymentRequired, map[string]string{"error": "entitlement expired"})
		return nil, "", false
	}
	return acc, key, true
}

func (s *Server) authorizeGateway(r *http.Request) bool {
	nc := s.ensureNexus()
	tok := strings.TrimSpace(r.Header.Get("X-Gateway-Token"))
	adm := strings.TrimSpace(r.Header.Get("X-Admin-Secret"))
	if s.adminSecret != "" && adm == s.adminSecret {
		return true
	}
	if nc != nil && nc.gatewayToken != "" && tok == nc.gatewayToken {
		return true
	}
	return false
}

func (s *Server) handleNexusRegisterDevice(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	_, key, ok := s.authenticateAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		DeviceID string `json:"deviceId"`
		CSRPEM   string `json:"csrPem"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.DeviceID) == "" || strings.TrimSpace(req.CSRPEM) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "deviceId and csrPem required"})
		return
	}
	nc := s.ensureNexus()
	if nc == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "nexus unavailable"})
		return
	}
	slot, certPEM, err := nc.issueFromCSR(key, strings.TrimSpace(req.DeviceID), req.CSRPEM, time.Now().UTC())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"nexusEnabled":  nc.enabled,
		"deviceCertPem": certPEM,
		"caPem":         nc.caPEM,
		"gatewayCaPem":  nc.gatewayCAPEM(s.dataDir()),
		"gateway":       strings.TrimSpace(os.Getenv("NEXUS_GATEWAY_ENDPOINT")),
		"assignedIp":    slot.AssignedIP,
		"certSha256":    slot.CertSHA256,
		"expiresAt":     slot.ExpiresAt.Format(time.RFC3339),
	})
}

func (s *Server) handleNexusRevokeDevice(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	key := strings.TrimSpace(r.Header.Get("X-Account-Key"))
	isAdmin := s.adminSecret != "" && r.Header.Get("X-Admin-Secret") == s.adminSecret
	if !isAdmin {
		if _, k, ok := s.authenticateAccount(w, r); !ok {
			return
		} else {
			key = k
		}
	}
	var req struct {
		DeviceID   string `json:"deviceId"`
		CertSHA256 string `json:"certSha256"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_json"})
		return
	}
	nc := s.ensureNexus()
	now := time.Now().UTC()
	revokedCount := 0
	nc.mu.Lock()
	if req.CertSHA256 != "" {
		fp := strings.ToLower(strings.TrimSpace(req.CertSHA256))
		nc.revoked[fp] = now
		revokedCount++
	}
	if req.DeviceID != "" && key != "" {
		if slot, ok := nc.slots[key+":"+strings.TrimSpace(req.DeviceID)]; ok {
			slot.Revoked = true
			slot.RevokedAt = now
			if slot.CertSHA256 != "" {
				nc.revoked[slot.CertSHA256] = now
				revokedCount++
			}
		}
	}
	nc.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "revokedCount": revokedCount})
}

func (s *Server) handleNexusRevocations(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if !s.authorizeGateway(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "gateway auth required"})
		return
	}
	nc := s.ensureNexus()
	nc.mu.Lock()
	list := make([]string, 0, len(nc.revoked))
	for fp := range nc.revoked {
		list = append(list, fp)
	}
	nc.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"revoked_sha256": list,
		"generatedAt":    time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleNexusGatewayHeartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if !s.authorizeGateway(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "gateway auth required"})
		return
	}
	var hb NexusGatewayStatus
	if err := json.NewDecoder(r.Body).Decode(&hb); err != nil || strings.TrimSpace(hb.GatewayID) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "gatewayId required"})
		return
	}
	hb.LastHeartbeat = time.Now().UTC()
	nc := s.ensureNexus()
	nc.mu.Lock()
	nc.gateways[hb.GatewayID] = &hb
	nc.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleNexusRecipes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	nc := s.ensureNexus()
	if nc == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "nexus unavailable"})
		return
	}
	now := time.Now().UTC()
	nc.mu.Lock()
	var gws []string
	for _, gw := range nc.gateways {
		if gw.EgressIP != "" {
			gws = append(gws, gw.EgressIP)
		}
	}
	nc.mu.Unlock()
	if len(gws) == 0 {
		if ep := strings.TrimSpace(os.Getenv("NEXUS_GATEWAY_ENDPOINT")); ep != "" {
			gws = append(gws, strings.Split(ep, ":")[0])
		}
	}
	type timing struct {
		RaceDelayMs     int `json:"raceDelayMs"`
		DialTimeoutMs   int `json:"dialTimeoutMs"`
		VerifyTimeoutMs int `json:"verifyTimeoutMs"`
	}
	type recipe struct {
		ID             string   `json:"id"`
		Engine         string   `json:"engine"`
		Gateways       []string `json:"gateways"`
		Port           int      `json:"port"`
		TLSProfile     string   `json:"tlsProfile"`
		RelayOption    string   `json:"relayOption"`
		Timing         timing   `json:"timing"`
		Priority       int      `json:"priority"`
		NetworkFilters []string `json:"networkFilters"`
	}
	type pack struct {
		PackID    string    `json:"packId"`
		Version   int       `json:"version"`
		IssuedAt  time.Time `json:"issuedAt"`
		ExpiresAt time.Time `json:"expiresAt"`
		Recipes   []recipe  `json:"recipes"`
		Signature string    `json:"signature,omitempty"`
	}
	p := pack{
		PackID:    "pack-" + now.Format("2006-01-02"),
		Version:   1,
		IssuedAt:  now,
		ExpiresAt: now.Add(7 * 24 * time.Hour),
		Recipes: []recipe{
			{
				ID:             "nexus-h3-primary",
				Engine:         "nexus-h3",
				Gateways:       gws,
				Port:           443,
				TLSProfile:     "nexus-1.0-pq",
				RelayOption:    "none",
				Timing:         timing{RaceDelayMs: 250, DialTimeoutMs: 4000, VerifyTimeoutMs: 5000},
				Priority:       100,
				NetworkFilters: []string{"*"},
			},
			{
				ID:             "nexus-h2-fallback",
				Engine:         "nexus-h2",
				Gateways:       gws,
				Port:           443,
				TLSProfile:     "nexus-1.0-pq",
				RelayOption:    "none",
				Timing:         timing{RaceDelayMs: 0, DialTimeoutMs: 5000, VerifyTimeoutMs: 5000},
				Priority:       80,
				NetworkFilters: []string{"*"},
			},
		},
	}
	canonical, _ := json.Marshal(p)
	p.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(nc.caKey, canonical))
	writeJSON(w, http.StatusOK, map[string]any{
		"pack":         p,
		"publicKeyB64": base64.StdEncoding.EncodeToString(nc.caKey.Public().(ed25519.PublicKey)),
	})
}
