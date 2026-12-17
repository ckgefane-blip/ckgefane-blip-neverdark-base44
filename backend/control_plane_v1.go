package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type TelemetryEvent struct {
	Timestamp   time.Time `json:"ts"`
	Node        string    `json:"node"`
	Rung        string    `json:"rung"`
	RTTMs       int       `json:"rtt"`
	LossPct     float64   `json:"loss"`
	State       string    `json:"state"`
	Drops       int       `json:"drops"`
	NetworkType string    `json:"network_type"`
	Carrier     string    `json:"carrier"`
	Country     string    `json:"country"`
	AppVer      string    `json:"app_ver"`
	ErrorCode   string    `json:"error_code"`
}

type ProbeReport struct {
	Timestamp   time.Time `json:"ts"`
	NetworkType string    `json:"network_type"`
	Carrier     string    `json:"carrier"`
	FailedRungs []string  `json:"failed_rungs"`
	WinningRung string    `json:"winning_rung"`
	Country     string    `json:"country"`
}

type ActiveSession struct {
	SessionID   string    `json:"sessionId"`
	CountryCode string    `json:"countryCode"`
	Rung        string    `json:"rung"`
	RxBytes     int64     `json:"rxBytes"`
	TxBytes     int64     `json:"txBytes"`
	StartedAt   time.Time `json:"startedAt"`
	LastBeatAt  time.Time `json:"lastBeatAt"`
}

type ControlPlaneState struct {
	mu           sync.Mutex
	privKey      ed25519.PrivateKey
	pubKeyB64    string
	policyVer    int
	telemetry    []TelemetryEvent
	probeReports []ProbeReport
	sessions     map[string]*ActiveSession
	totalRxBytes int64
	totalTxBytes int64
}

func newControlPlaneState(dataDir string) *ControlPlaneState {
	cp := &ControlPlaneState{
		policyVer: 1,
		sessions:  map[string]*ActiveSession{},
	}
	seedHex := strings.TrimSpace(os.Getenv("POLICY_ED25519_SEED"))
	var seed []byte
	if len(seedHex) == 64 {
		seed, _ = hex.DecodeString(seedHex)
	}
	keyFile := filepath.Join(dataDir, "policy_ed25519.key")
	if len(seed) != ed25519.SeedSize {
		if b, err := os.ReadFile(keyFile); err == nil && len(b) == ed25519.SeedSize {
			seed = b
		}
	}
	if len(seed) != ed25519.SeedSize {
		seed = make([]byte, ed25519.SeedSize)
		_, _ = rand.Read(seed)
		if dataDir != "" {
			_ = os.MkdirAll(dataDir, 0700)
			_ = os.WriteFile(keyFile, seed, 0600)
		}
	}
	cp.privKey = ed25519.NewKeyFromSeed(seed)
	cp.pubKeyB64 = base64.StdEncoding.EncodeToString(cp.privKey.Public().(ed25519.PublicKey))
	return cp
}

func (s *Server) ensureCP() *ControlPlaneState {
	if s.cp != nil {
		return s.cp
	}
	dir := "data"
	if s.store != nil && s.store.filePath != "" {
		dir = filepath.Dir(s.store.filePath)
	}
	s.cp = newControlPlaneState(dir)
	return s.cp
}

func (s *Server) registerControlPlaneV1(mux *http.ServeMux) {
	s.ensureCP()
	mux.HandleFunc("/v1/policy", s.handleSignedPolicy)
	mux.HandleFunc("/v1/servers", s.handleServersList)
	mux.HandleFunc("/v1/servers/", s.handleServerSubroute)
	mux.HandleFunc("/v1/routes/select", s.handleRouteSelect)
	mux.HandleFunc("/v1/compatibility", s.handleCompatibility)
	mux.HandleFunc("/v1/telemetry", s.handleTelemetry)
	mux.HandleFunc("/v1/probe-report", s.handleProbeReport)
	mux.HandleFunc("/v1/sessions/register", s.handleSessionRegister)
	mux.HandleFunc("/v1/sessions/heartbeat", s.handleSessionHeartbeat)
	mux.HandleFunc("/v1/sessions/close", s.handleSessionClose)
	mux.HandleFunc("/v1/admin/telemetry", s.handleAdminTelemetry)
}

// splitAppVersion splits a "version+build" string such as "2.0.0+39" into
// its version part ("2.0.0") and build number (39). A missing or
// non-numeric build is 0; a missing version part is "".
func splitAppVersion(v string) (string, int) {
	ver, build, _ := strings.Cut(v, "+")
	n, err := strconv.Atoi(strings.TrimSpace(build))
	if err != nil {
		n = 0
	}
	return ver, n
}

func (s *Server) handleSignedPolicy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	cp := s.ensureCP()
	cp.mu.Lock()
	ver := cp.policyVer
	priv := cp.privKey
	pubB64 := cp.pubKeyB64
	cp.mu.Unlock()

	latestVer, latestBuild, apkURL, minVer, releaseNotes := loadAPKReleaseInfo()
	policyObj := map[string]any{
		"schemaVersion": 1,
		"version":       ver,
		"issuedAt":      time.Now().UTC().Format(time.RFC3339),
		"udp443":        "block-for-streaming",
		"ipv6":          "tunnel",
		"ladder":        []string{"R1", "R3", "R2", "R4", "R0"},
		"directDomains": []string{"ru", "su", "xn--p1ai"},
		// App-update notice. This block lives inside the signed payload,
		// so a tampered version or download link fails signature checks.
		// releaseNotes describes latestAppVersion only; the app shows
		// them once, after an update to that version, and shows nothing
		// when the list is empty.
		"appUpdate": map[string]any{
			"latestAppVersion": latestVer,
			"latestAppBuild":   latestBuild,
			"latestVersion":    latestVer,
			"latestBuild":      latestBuild,
			"apkUrl":           apkURL,
			"minAppVersion":    minVer,
			"releaseNotes":     releaseNotes,
		},
		"rules": []map[string]any{
			{"match": []string{"geosite:netflix", "geosite:disney", "geosite:hulu"}, "pool": "stream", "fallback": "fast"},
			{"match": []string{"*"}, "pool": "fast"},
		},
	}
	raw, _ := json.Marshal(policyObj)
	sig := ed25519.Sign(priv, raw)
	sum := sha256.Sum256(raw)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("ETag", etag)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"schema":    "v1",
		"timestamp": time.Now().UTC(),
		"publicKey": pubB64,
		"signature": base64.StdEncoding.EncodeToString(sig),
		"policy":    policyObj,
	})
}

func buildServerViews(nodes []ExitNode) []map[string]any {
	out := make([]map[string]any, 0, len(nodes))
	for i, n := range nodes {
		cc := strings.ToUpper(strings.TrimSpace(n.CountryCode))
		if cc == "" {
			cc = "UN"
		}
		st := n.Status
		if st == "" {
			st = "Working"
		}
		rungs := []string{}
		for _, line := range strings.Split(n.URI, "\n") {
			u := strings.TrimSpace(line)
			if u == "" {
				continue
			}
			switch {
			case strings.Contains(u, "type=xhttp"):
				rungs = append(rungs, "R3")
			case strings.Contains(u, "type=ws"):
				rungs = append(rungs, "R4")
			case strings.HasPrefix(u, "hysteria2://") || strings.HasPrefix(u, "hy2://"):
				rungs = append(rungs, "R2")
			case strings.HasPrefix(u, "wg://"):
				rungs = append(rungs, "R0")
			default:
				rungs = append(rungs, "R1")
			}
		}
		out = append(out, map[string]any{
			"id":          fmt.Sprintf("%s-%02d", strings.ToLower(cc), i+1),
			"countryCode": cc,
			"countryName": n.CountryName,
			"city":        n.City,
			"status":      st,
			"latencyMs":   n.LatencyMs,
			"rungs":       rungs,
			// No per-service results here: nothing measures them yet, and fixed
			// "ok" values would be shown to users as if they were tested.
			"checkedAt": time.Now().UTC(),
		})
	}
	return out
}

func (s *Server) handleServersList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	nodes := s.store.ListNodes()
	ccFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("cc")))
	filtered := make([]ExitNode, 0, len(nodes))
	for _, n := range nodes {
		if ccFilter != "" && ccFilter != "AUTO" && strings.ToUpper(n.CountryCode) != ccFilter {
			continue
		}
		filtered = append(filtered, n)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"schema":    "v1",
		"timestamp": time.Now().UTC(),
		"servers":   buildServerViews(filtered),
	})
}

func (s *Server) handleServerSubroute(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/v1/servers/"), "/"), "/")
	if len(parts) < 2 {
		http.NotFound(w, r)
		return
	}
	views := buildServerViews(s.store.ListNodes())
	for _, v := range views {
		if v["id"] == parts[0] {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":        true,
				"schema":    "v1",
				"timestamp": time.Now().UTC(),
				"server":    v,
			})
			return
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "server_not_found"})
}

func (s *Server) handleRouteSelect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		CountryCode string `json:"countryCode"`
		Profile     string `json:"profile"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	cc := strings.ToUpper(strings.TrimSpace(req.CountryCode))
	if cc == "" {
		cc = "AUTO"
	}
	nodes := s.store.ListNodes()
	eligible := make([]ExitNode, 0, len(nodes))
	for _, n := range nodes {
		if n.URI == "" {
			continue
		}
		if cc != "AUTO" && strings.ToUpper(n.CountryCode) != cc {
			continue
		}
		eligible = append(eligible, n)
	}
	if len(eligible) == 0 {
		writeJSON(w, http.StatusConflict, map[string]any{
			"ok":          false,
			"error":       "COUNTRY_UNAVAILABLE",
			"countryCode": cc,
			"message":     "No eligible gateway currently available for selected country",
			"timestamp":   time.Now().UTC(),
		})
		return
	}
	best := eligible[0]
	for _, n := range eligible[1:] {
		if n.LatencyMs > 0 && (best.LatencyMs == 0 || n.LatencyMs < best.LatencyMs) {
			best = n
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"schema":         "v1",
		"timestamp":      time.Now().UTC(),
		"decisionReason": "country_locked_lowest_rtt",
		"countryCode":    best.CountryCode,
		"selected":       best,
		"candidates":     eligible,
	})
}

func (s *Server) handleCompatibility(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	views := buildServerViews(s.store.ListNodes())
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"schema":    "v1",
		"timestamp": time.Now().UTC(),
		"results":   views,
	})
}

func (s *Server) handleTelemetry(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var ev TelemetryEvent
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&ev); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_json"})
		return
	}
	ev.Timestamp = time.Now().UTC()
	cp := s.ensureCP()
	cp.mu.Lock()
	cp.telemetry = append(cp.telemetry, ev)
	if len(cp.telemetry) > 500 {
		cp.telemetry = cp.telemetry[len(cp.telemetry)-500:]
	}
	cp.mu.Unlock()
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

func (s *Server) handleProbeReport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var pr ProbeReport
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&pr); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_json"})
		return
	}
	pr.Timestamp = time.Now().UTC()
	cp := s.ensureCP()
	cp.mu.Lock()
	cp.probeReports = append(cp.probeReports, pr)
	if len(cp.probeReports) > 200 {
		cp.probeReports = cp.probeReports[len(cp.probeReports)-200:]
	}
	cp.mu.Unlock()
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

func (s *Server) handleSessionRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		SessionID   string `json:"sessionId"`
		CountryCode string `json:"countryCode"`
		Rung        string `json:"rung"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.SessionID == "" {
		req.SessionID = fmt.Sprintf("sess-%d", time.Now().UnixNano())
	}
	cp := s.ensureCP()
	now := time.Now().UTC()
	cp.mu.Lock()
	cp.sessions[req.SessionID] = &ActiveSession{
		SessionID:   req.SessionID,
		CountryCode: req.CountryCode,
		Rung:        req.Rung,
		StartedAt:   now,
		LastBeatAt:  now,
	}
	cp.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "sessionId": req.SessionID})
}

func (s *Server) handleSessionHeartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		SessionID string `json:"sessionId"`
		RxBytes   int64  `json:"rxBytes"`
		TxBytes   int64  `json:"txBytes"`
		Rung      string `json:"rung"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	cp := s.ensureCP()
	cp.mu.Lock()
	if sess, ok := cp.sessions[req.SessionID]; ok {
		if req.RxBytes > sess.RxBytes {
			cp.totalRxBytes += (req.RxBytes - sess.RxBytes)
			sess.RxBytes = req.RxBytes
		}
		if req.TxBytes > sess.TxBytes {
			cp.totalTxBytes += (req.TxBytes - sess.TxBytes)
			sess.TxBytes = req.TxBytes
		}
		if req.Rung != "" {
			sess.Rung = req.Rung
		}
		sess.LastBeatAt = time.Now().UTC()
	}
	cp.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSessionClose(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	cp := s.ensureCP()
	cp.mu.Lock()
	delete(cp.sessions, req.SessionID)
	cp.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminTelemetry(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if s.adminSecret == "" || r.Header.Get("X-Admin-Secret") != s.adminSecret {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	cp := s.ensureCP()
	cp.mu.Lock()
	defer cp.mu.Unlock()
	// Prune stale sessions older than 5 min
	cutoff := time.Now().UTC().Add(-5 * time.Minute)
	for id, sess := range cp.sessions {
		if sess.LastBeatAt.Before(cutoff) {
			delete(cp.sessions, id)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"activeSessions": len(cp.sessions),
		"totalRxBytes":   cp.totalRxBytes,
		"totalTxBytes":   cp.totalTxBytes,
		"telemetryCount": len(cp.telemetry),
		"recentEvents":   cp.telemetry,
		"probeReports":   cp.probeReports,
	})
}
