// Package shield implements NEXUS Throttle Shield: sustained-throttling detection,
// moving-target endpoint rotation with hysteresis, and O(1) sequenced-packet deduplication.
package shield

import (
	"errors"
	"sync"
	"time"
)

// Endpoint describes a verified moving-target gateway endpoint.
type Endpoint struct {
	ID        string `json:"id"`
	Authority string `json:"authority"` // ip:port
	Carrier   string `json:"carrier"`   // h3 or h2
	SNI       string `json:"sni,omitempty"`
}

// ThrottleSample represents a periodic link-quality observation.
type ThrottleSample struct {
	Timestamp     time.Time
	ThroughputBps int64
	RTTMs         int64
	LossPct       float64
}

// ThrottleDetector detects sustained ISP throttling (rather than brief jitter)
// by requiring consecutive degraded windows.
type ThrottleDetector struct {
	mu              sync.Mutex
	minBps          int64
	maxRTTMs        int64
	maxLossPct      float64
	requiredHits    int
	consecutiveHits int
}

// NewThrottleDetector builds a detector with safe defaults.
func NewThrottleDetector(minBps, maxRTTMs int64, maxLossPct float64, requiredHits int) *ThrottleDetector {
	if minBps <= 0 {
		minBps = 150_000 // 1.2 Mbps floor
	}
	if maxRTTMs <= 0 {
		maxRTTMs = 450
	}
	if maxLossPct <= 0 {
		maxLossPct = 8.0
	}
	if requiredHits <= 0 {
		requiredHits = 3
	}
	return &ThrottleDetector{
		minBps:       minBps,
		maxRTTMs:     maxRTTMs,
		maxLossPct:   maxLossPct,
		requiredHits: requiredHits,
	}
}

// Observe evaluates a sample and returns true once throttling is sustained.
func (d *ThrottleDetector) Observe(s ThrottleSample) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	degraded := (s.ThroughputBps > 0 && s.ThroughputBps < d.minBps) ||
		s.RTTMs > d.maxRTTMs ||
		s.LossPct > d.maxLossPct
	if !degraded {
		d.consecutiveHits = 0
		return false
	}
	d.consecutiveHits++
	return d.consecutiveHits >= d.requiredHits
}

// Reset clears the consecutive degradation counter after a successful rotation.
func (d *ThrottleDetector) Reset() {
	d.mu.Lock()
	d.consecutiveHits = 0
	d.mu.Unlock()
}

// EndpointRotator manages moving-target endpoint rotation with cooldowns.
type EndpointRotator struct {
	mu           sync.Mutex
	endpoints    []Endpoint
	currentIdx   int
	minCooldown  time.Duration
	lastRotated  time.Time
	nowFn        func() time.Time
}

// NewEndpointRotator builds a rotator over a verified list of endpoints.
func NewEndpointRotator(endpoints []Endpoint, minCooldown time.Duration) (*EndpointRotator, error) {
	if len(endpoints) == 0 {
		return nil, errors.New("EndpointRotator requires at least one verified endpoint")
	}
	if minCooldown <= 0 {
		minCooldown = 20 * time.Second
	}
	cp := append([]Endpoint(nil), endpoints...)
	return &EndpointRotator{
		endpoints:   cp,
		minCooldown: minCooldown,
		nowFn:       time.Now,
	}, nil
}

// Current returns the active endpoint.
func (r *EndpointRotator) Current() Endpoint {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.endpoints[r.currentIdx]
}

// Rotate advances to the next verified endpoint if the cooldown has elapsed.
func (r *EndpointRotator) Rotate() (Endpoint, bool, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.endpoints) < 2 {
		return r.endpoints[r.currentIdx], false, "single_endpoint"
	}
	now := r.nowFn()
	if !r.lastRotated.IsZero() && now.Sub(r.lastRotated) < r.minCooldown {
		return r.endpoints[r.currentIdx], false, "cooldown_active"
	}
	r.currentIdx = (r.currentIdx + 1) % len(r.endpoints)
	r.lastRotated = now
	return r.endpoints[r.currentIdx], true, "rotated_on_throttle"
}

// SeqDeduplicator implements a 64-packet sliding-window bitmap for the
// negotiated SEQ_CONTEXT (0x4E5804) duplicate-removal extension.
type SeqDeduplicator struct {
	mu      sync.Mutex
	highest uint64
	bitmap  uint64
	init    bool
}

// Accept returns true if seq has not been seen before and is within the replay/dedup window.
func (d *SeqDeduplicator) Accept(seq uint64) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.init {
		d.init = true
		d.highest = seq
		d.bitmap = 1
		return true
	}
	if seq > d.highest {
		shift := seq - d.highest
		if shift >= 64 {
			d.bitmap = 1
		} else {
			d.bitmap = (d.bitmap << shift) | 1
		}
		d.highest = seq
		return true
	}
	diff := d.highest - seq
	if diff >= 64 {
		return false // too old
	}
	mask := uint64(1) << diff
	if d.bitmap&mask != 0 {
		return false // duplicate
	}
	d.bitmap |= mask
	return true
}
