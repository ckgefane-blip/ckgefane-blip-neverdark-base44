package main

import (
	"net/http"
	"sync"
	"time"
)

type LedgerRegionSample struct {
	Region          string    `json:"region"`
	ProbesTotal     int       `json:"probesTotal"`
	ProbesPassed    int       `json:"probesPassed"`
	AvailabilityPct float64   `json:"availabilityPct"`
	MedianConnectMs int       `json:"medianConnectMs"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

type ReliabilityLedger struct {
	mu      sync.Mutex
	regions map[string]*LedgerRegionSample
}

func newReliabilityLedger() *ReliabilityLedger {
	return &ReliabilityLedger{
		regions: make(map[string]*LedgerRegionSample),
	}
}

func (l *ReliabilityLedger) RecordProbe(region string, passed bool, connectMs int, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := l.regions[region]
	if s == nil {
		s = &LedgerRegionSample{Region: region}
		l.regions[region] = s
	}
	s.ProbesTotal++
	if passed {
		s.ProbesPassed++
	}
	s.AvailabilityPct = (float64(s.ProbesPassed) / float64(s.ProbesTotal)) * 100.0
	if s.MedianConnectMs == 0 {
		s.MedianConnectMs = connectMs
	} else {
		s.MedianConnectMs = (s.MedianConnectMs + connectMs) / 2
	}
	s.UpdatedAt = now.UTC()
}

func (l *ReliabilityLedger) Snapshot() []LedgerRegionSample {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]LedgerRegionSample, 0, len(l.regions))
	for _, s := range l.regions {
		out = append(out, *s)
	}
	return out
}

// EvaluatePromiseCredit returns automatic credit days (0 or 1) when verified
// region availability falls below the 99.0% NeverDark Promise SLO.
func EvaluatePromiseCredit(s LedgerRegionSample) int {
	if s.ProbesTotal < 10 {
		return 0
	}
	if s.AvailabilityPct < 99.0 {
		return 1
	}
	return 0
}

func (s *Server) ensureLedger() *ReliabilityLedger {
	nexusInitMu.Lock()
	defer nexusInitMu.Unlock()
	if s.ledger == nil {
		s.ledger = newReliabilityLedger()
	}
	return s.ledger
}

func (s *Server) handleNexusLedger(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	l := s.ensureLedger()
	writeJSON(w, http.StatusOK, map[string]any{
		"sloTargetPct": 99.0,
		"regions":      l.Snapshot(),
		"generatedAt":  time.Now().UTC().Format(time.RFC3339),
	})
}
