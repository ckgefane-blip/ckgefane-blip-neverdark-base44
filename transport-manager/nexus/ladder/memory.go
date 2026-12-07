// Package ladder implements the 3-engine NEXUS connection ladder
// (nexus_h3, nexus_h2, xray), per-network local memory, Network X-ray
// diagnostics, and hysteresis-guarded gateway switching.
package ladder

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// EngineID identifies one of the three ordered transport engines.
type EngineID string

const (
	EngineNexusH3 EngineID = "nexus_h3"
	EngineNexusH2 EngineID = "nexus_h2"
	EngineXray    EngineID = "xray"
)

// NetworkRecord stores observed engine performance for a single network key.
type NetworkRecord struct {
	NetworkKey    string    `json:"network_key"`
	Preferred     EngineID  `json:"preferred"`
	LastRTTMs     int64     `json:"last_rtt_ms"`
	SuccessCount  int       `json:"success_count"`
	FailureCount  int       `json:"failure_count"`
	UDPBlocked    bool      `json:"udp_blocked"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// LocalMemory caches per-network winning engines so repeat connects are instant.
type LocalMemory struct {
	mu       sync.RWMutex
	filePath string
	records  map[string]*NetworkRecord
	nowFn    func() time.Time
}

// NewLocalMemory creates a LocalMemory backed optionally by filePath.
func NewLocalMemory(filePath string) *LocalMemory {
	m := &LocalMemory{
		filePath: filePath,
		records:  make(map[string]*NetworkRecord),
		nowFn:    time.Now,
	}
	if filePath != "" {
		if b, err := os.ReadFile(filePath); err == nil {
			var loaded map[string]*NetworkRecord
			if json.Unmarshal(b, &loaded) == nil && loaded != nil {
				m.records = loaded
			}
		}
	}
	return m
}

// OrderFor returns the ordered engine list for networkKey, promoting the
// remembered winner first (unless stale > 7 days) while keeping all fallbacks.
func (m *LocalMemory) OrderFor(networkKey string, defaults []EngineID) []EngineID {
	if len(defaults) == 0 {
		defaults = []EngineID{EngineNexusH3, EngineNexusH2, EngineXray}
	}
	m.mu.RLock()
	rec := m.records[networkKey]
	m.mu.RUnlock()
	if rec == nil || rec.Preferred == "" || m.nowFn().Sub(rec.UpdatedAt) > 7*24*time.Hour {
		return append([]EngineID(nil), defaults...)
	}
	out := []EngineID{rec.Preferred}
	for _, e := range defaults {
		if e != rec.Preferred {
			out = append(out, e)
		}
	}
	return out
}

// RecordSuccess records a successful connection on networkKey.
func (m *LocalMemory) RecordSuccess(networkKey string, engine EngineID, rttMs int64) {
	if networkKey == "" {
		return
	}
	m.mu.Lock()
	rec := m.records[networkKey]
	if rec == nil {
		rec = &NetworkRecord{NetworkKey: networkKey}
		m.records[networkKey] = rec
	}
	rec.Preferred = engine
	rec.LastRTTMs = rttMs
	rec.SuccessCount++
	if engine == EngineNexusH3 {
		rec.UDPBlocked = false
	}
	rec.UpdatedAt = m.nowFn().UTC()
	m.saveLocked()
	m.mu.Unlock()
}

// RecordFailure records a failure for engine on networkKey.
func (m *LocalMemory) RecordFailure(networkKey string, engine EngineID) {
	if networkKey == "" {
		return
	}
	m.mu.Lock()
	rec := m.records[networkKey]
	if rec == nil {
		rec = &NetworkRecord{NetworkKey: networkKey}
		m.records[networkKey] = rec
	}
	rec.FailureCount++
	if engine == EngineNexusH3 {
		rec.UDPBlocked = true
		if rec.Preferred == EngineNexusH3 {
			rec.Preferred = EngineNexusH2
		}
	}
	rec.UpdatedAt = m.nowFn().UTC()
	m.saveLocked()
	m.mu.Unlock()
}

func (m *LocalMemory) saveLocked() {
	if m.filePath == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(m.filePath), 0o700)
	if b, err := json.MarshalIndent(m.records, "", "  "); err == nil {
		_ = os.WriteFile(m.filePath, b, 0o600)
	}
}

// SwitchDecision describes whether a gateway switch is allowed and why.
type SwitchDecision struct {
	Allowed bool
	Reason  string
}

// SwitchGuard prevents flapping by enforcing a minimum dwell time, sustained
// improvement across consecutive probes, and a minimum RTT improvement delta.
type SwitchGuard struct {
	mu               sync.Mutex
	minDwell         time.Duration
	minImprovePct    float64
	minConsecutive   int
	lastSwitchAt     time.Time
	currentGateway   string
	candidateGateway string
	candidateHits    int
	nowFn            func() time.Time
}

// NewSwitchGuard builds a SwitchGuard with safe defaults (30s dwell, 20% improvement, 2 consecutive probes).
func NewSwitchGuard(minDwell time.Duration, minImprovePct float64, minConsecutive int) *SwitchGuard {
	if minDwell <= 0 {
		minDwell = 30 * time.Second
	}
	if minImprovePct <= 0 {
		minImprovePct = 0.20
	}
	if minConsecutive <= 0 {
		minConsecutive = 2
	}
	return &SwitchGuard{
		minDwell:       minDwell,
		minImprovePct:  minImprovePct,
		minConsecutive: minConsecutive,
		nowFn:          time.Now,
	}
}

// SetActive records the initial active gateway.
func (g *SwitchGuard) SetActive(gateway string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.currentGateway = gateway
	g.lastSwitchAt = g.nowFn()
	g.candidateGateway = ""
	g.candidateHits = 0
}

// Evaluate checks whether switching from currentGateway to candidateGateway
// is justified by persistent improvement past the dwell and threshold gates.
func (g *SwitchGuard) Evaluate(candidateGateway string, currentRTTMs, candidateRTTMs int64) SwitchDecision {
	g.mu.Lock()
	defer g.mu.Unlock()

	if candidateGateway == "" || candidateGateway == g.currentGateway {
		g.candidateGateway = ""
		g.candidateHits = 0
		return SwitchDecision{Allowed: false, Reason: "same_gateway"}
	}
	now := g.nowFn()
	if !g.lastSwitchAt.IsZero() && now.Sub(g.lastSwitchAt) < g.minDwell {
		return SwitchDecision{Allowed: false, Reason: "dwell_time_not_elapsed"}
	}
	if currentRTTMs > 0 {
		improvement := float64(currentRTTMs-candidateRTTMs) / float64(currentRTTMs)
		if improvement < g.minImprovePct {
			g.candidateGateway = ""
			g.candidateHits = 0
			return SwitchDecision{Allowed: false, Reason: "below_improvement_threshold"}
		}
	}
	if g.candidateGateway != candidateGateway {
		g.candidateGateway = candidateGateway
		g.candidateHits = 1
	} else {
		g.candidateHits++
	}
	if g.candidateHits < g.minConsecutive {
		return SwitchDecision{Allowed: false, Reason: "awaiting_sustained_improvement"}
	}
	prev := g.currentGateway
	g.currentGateway = candidateGateway
	g.lastSwitchAt = now
	g.candidateGateway = ""
	g.candidateHits = 0
	return SwitchDecision{
		Allowed: true,
		Reason:  "sustained_rtt_improvement_from_" + prev,
	}
}
