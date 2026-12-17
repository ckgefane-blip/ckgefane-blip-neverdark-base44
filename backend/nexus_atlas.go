package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

const atlasMinCohort = 20

type AtlasReport struct {
	ASN             int    `json:"asn"`
	Country         string `json:"country"`
	RecipeID        string `json:"recipeId"`
	Outcome         string `json:"outcome"` // connected, blocked, timeout
	ConnectMs       int    `json:"connectMs"`
	ThroughputClass string `json:"throughputClass"` // high, medium, low
	HourBucket      string `json:"hourBucket"`
}

type AtlasCohortSummary struct {
	Country         string  `json:"country"`
	ASN             int     `json:"asn"`
	RecipeID        string  `json:"recipeId"`
	Samples         int     `json:"samples"`
	ConnectedCount  int     `json:"connectedCount"`
	SuccessRate     float64 `json:"successRate"`
	AvgConnectMs    int     `json:"avgConnectMs"`
}

type AtlasAggregator struct {
	mu      sync.Mutex
	reports []AtlasReport
	rl      map[string][]time.Time
}

func newAtlasAggregator() *AtlasAggregator {
	return &AtlasAggregator{
		rl: make(map[string][]time.Time),
	}
}

func (a *AtlasAggregator) allowRate(key string, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	cutoff := now.Add(-1 * time.Minute)
	var kept []time.Time
	for _, ts := range a.rl[key] {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= 30 {
		a.rl[key] = kept
		return false
	}
	a.rl[key] = append(kept, now)
	return true
}

func (a *AtlasAggregator) Add(rep AtlasReport) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reports = append(a.reports, rep)
	if len(a.reports) > 10000 {
		a.reports = a.reports[len(a.reports)-10000:]
	}
}

func (a *AtlasAggregator) Summary(minCohort int) []AtlasCohortSummary {
	if minCohort <= 0 {
		minCohort = atlasMinCohort
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	type cohortKey struct {
		country  string
		asn      int
		recipeID string
	}
	type acc struct {
		samples   int
		connected int
		sumMs     int
	}
	buckets := make(map[cohortKey]*acc)
	for _, r := range a.reports {
		k := cohortKey{country: r.Country, asn: r.ASN, recipeID: r.RecipeID}
		b := buckets[k]
		if b == nil {
			b = &acc{}
			buckets[k] = b
		}
		b.samples++
		if r.Outcome == "connected" {
			b.connected++
		}
		b.sumMs += r.ConnectMs
	}
	var out []AtlasCohortSummary
	for k, b := range buckets {
		if b.samples < minCohort {
			continue // privacy threshold: suppress cohorts below 20 samples
		}
		out = append(out, AtlasCohortSummary{
			Country:        k.country,
			ASN:            k.asn,
			RecipeID:       k.recipeID,
			Samples:        b.samples,
			ConnectedCount: b.connected,
			SuccessRate:    float64(b.connected) / float64(b.samples),
			AvgConnectMs:   b.sumMs / b.samples,
		})
	}
	return out
}

func (s *Server) ensureAtlas() *AtlasAggregator {
	nexusInitMu.Lock()
	defer nexusInitMu.Unlock()
	if s.atlas == nil {
		s.atlas = newAtlasAggregator()
	}
	return s.atlas
}

func (s *Server) handleNexusAtlas(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var raw map[string]any
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_json"})
		return
	}
	// Reject any PII/forbidden fields per 06-atlas-report-format.md.
	for _, forbidden := range []string{"accountKey", "deviceId", "clientIp", "destinations", "dns"} {
		if _, exists := raw[forbidden]; exists {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "forbidden_pii_field: " + forbidden})
			return
		}
	}
	b, _ := json.Marshal(raw)
	var rep AtlasReport
	if err := json.Unmarshal(b, &rep); err != nil || strings.TrimSpace(rep.Country) == "" || strings.TrimSpace(rep.RecipeID) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "country and recipeId required"})
		return
	}
	rep.Country = strings.ToUpper(strings.TrimSpace(rep.Country))
	ag := s.ensureAtlas()
	if !ag.allowRate(r.RemoteAddr, time.Now().UTC()) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "rate_limited"})
		return
	}
	ag.Add(rep)
	writeJSON(w, http.StatusAccepted, map[string]any{"accepted": true})
}

func (s *Server) handleNexusAtlasSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	ag := s.ensureAtlas()
	writeJSON(w, http.StatusOK, map[string]any{
		"minCohort": atlasMinCohort,
		"cohorts":   ag.Summary(atlasMinCohort),
	})
}
