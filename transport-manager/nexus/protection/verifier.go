// Package protection evaluates NEXUS protection evidence for one active path.
package protection

import (
	"errors"
	"sync"
	"time"
)

// Check identifies independent evidence collected after establishing a path.
type Check uint8

const (
	Tunnel Check = iota
	Routes
	DNS
	IPv6
	Egress
	checkCount
)

type Verdict uint8

const (
	Unknown Verdict = iota
	Pass
	Fail
)

type State uint8

const (
	Disconnected State = iota
	Verifying
	Protected
	Blocked
)

// Observation is bound to the generation returned by Begin. ExpiresAt is
// shortened by the verifier if it exceeds the configured maximum lifetime.
type Observation struct {
	Generation uint64
	Check      Check
	Verdict    Verdict
	ObservedAt time.Time
	ExpiresAt  time.Time
}

// Snapshot describes only the active generation. Check results become
// Unknown when their evidence expires.
type Snapshot struct {
	Generation uint64
	State      State
	Checks     [checkCount]Verdict
}

type Verifier struct {
	mu         sync.Mutex
	maxAge     time.Duration
	generation uint64
	started    time.Time
	evidence   [checkCount]Observation
}

func New(maxAge time.Duration) (*Verifier, error) {
	if maxAge <= 0 {
		return nil, errors.New("protection evidence lifetime must be positive")
	}
	return &Verifier{maxAge: maxAge}, nil
}

// Begin resets evidence. Call it before changing the path, gateway, or
// policy and before starting any checks for the new connection.
func (v *Verifier) Begin(now time.Time) uint64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.generation++
	v.started = now
	v.evidence = [checkCount]Observation{}
	return v.generation
}

// Disconnect invalidates all in-flight observations.
func (v *Verifier) Disconnect() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.started = time.Time{}
	v.evidence = [checkCount]Observation{}
}

// Observe ignores stale, malformed, or out-of-order evidence. For equal
// timestamps, a failure takes precedence over a pass.
func (v *Verifier) Observe(o Observation, now time.Time) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.started.IsZero() || o.Generation != v.generation || o.Check >= checkCount ||
		(o.Verdict != Pass && o.Verdict != Fail) || o.ObservedAt.Before(v.started) || o.ObservedAt.After(now) {
		return false
	}
	limit := o.ObservedAt.Add(v.maxAge)
	if o.ExpiresAt.After(limit) {
		o.ExpiresAt = limit
	}
	if !o.ExpiresAt.After(now) {
		return false
	}
	prev := v.evidence[o.Check]
	if o.ObservedAt.Before(prev.ObservedAt) ||
		(o.ObservedAt.Equal(prev.ObservedAt) && (prev.Verdict == Fail || o.Verdict == prev.Verdict)) {
		return false
	}
	v.evidence[o.Check] = o
	return true
}

func (v *Verifier) Status(now time.Time) Snapshot {
	v.mu.Lock()
	defer v.mu.Unlock()
	result := Snapshot{Generation: v.generation, State: Disconnected}
	if v.started.IsZero() {
		return result
	}
	result.State = Protected
	for check, proof := range v.evidence {
		if now.Before(proof.ObservedAt) || !now.Before(proof.ExpiresAt) {
			if result.State == Protected {
				result.State = Verifying
			}
			continue
		}
		result.Checks[check] = proof.Verdict
		if proof.Verdict == Fail {
			result.State = Blocked
		}
	}
	return result
}
