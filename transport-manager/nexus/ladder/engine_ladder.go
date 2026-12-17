package ladder

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"sync"
	"time"

	"github.com/otsi/neverdark/transport-manager/nexus/connectip"
)

// EngineSession is an active tunnel session opened by one of the three engines.
type EngineSession interface {
	io.Closer
	Engine() EngineID
	Carrier() string
	ReducedResilience() bool
	Tunnel() *connectip.Tunnel // nil for external Xray fallback
}

// Engine dials a specific transport engine.
type Engine interface {
	ID() EngineID
	Dial(ctx context.Context, authority string, tlsCfg *tls.Config) (EngineSession, error)
}

type nexusSession struct {
	id      EngineID
	carrier string
	reduced bool
	tunnel  *connectip.Tunnel
	closer  io.Closer
}

func (s *nexusSession) Engine() EngineID         { return s.id }
func (s *nexusSession) Carrier() string          { return s.carrier }
func (s *nexusSession) ReducedResilience() bool  { return s.reduced }
func (s *nexusSession) Tunnel() *connectip.Tunnel { return s.tunnel }
func (s *nexusSession) Close() error             { return s.closer.Close() }

// NexusH3Engine dials CONNECT-IP over HTTP/3 + QUIC.
type NexusH3Engine struct{}

func (NexusH3Engine) ID() EngineID { return EngineNexusH3 }

func (NexusH3Engine) Dial(ctx context.Context, authority string, tlsCfg *tls.Config) (EngineSession, error) {
	c, err := connectip.Dial(ctx, authority, tlsCfg)
	if err != nil {
		return nil, err
	}
	return &nexusSession{id: EngineNexusH3, carrier: "h3", reduced: false, tunnel: c.Tunnel, closer: c}, nil
}

// NexusH2Engine dials CONNECT-IP over HTTP/2 + TLS 1.3 TCP (single-path, reduced resilience).
type NexusH2Engine struct{}

func (NexusH2Engine) ID() EngineID { return EngineNexusH2 }

func (NexusH2Engine) Dial(ctx context.Context, authority string, tlsCfg *tls.Config) (EngineSession, error) {
	c, err := connectip.DialHTTP2(ctx, authority, tlsCfg)
	if err != nil {
		return nil, err
	}
	return &nexusSession{id: EngineNexusH2, carrier: "h2", reduced: true, tunnel: c.Tunnel, closer: c}, nil
}

// EngineLadder orchestrates ordered engine selection using LocalMemory,
// optional Network X-ray ordering, make-before-break switching, and SwitchGuard.
type EngineLadder struct {
	mu      sync.Mutex
	engines map[EngineID]Engine
	memory  *LocalMemory
	guard   *SwitchGuard
	active  EngineSession
}

// NewEngineLadder creates a ladder with nexus_h3, nexus_h2, and optional extra engines (e.g., xray).
func NewEngineLadder(mem *LocalMemory, guard *SwitchGuard, extra ...Engine) *EngineLadder {
	if mem == nil {
		mem = NewLocalMemory("")
	}
	if guard == nil {
		guard = NewSwitchGuard(30*time.Second, 0.20, 2)
	}
	m := map[EngineID]Engine{
		EngineNexusH3: NexusH3Engine{},
		EngineNexusH2: NexusH2Engine{},
	}
	for _, e := range extra {
		if e != nil {
			m[e.ID()] = e
		}
	}
	return &EngineLadder{engines: m, memory: mem, guard: guard}
}

// Connect tries engines in recipe/memory order until one succeeds, recording
// the winner in LocalMemory. Does not close an existing active session until
// the new session is established (make-before-break).
func (l *EngineLadder) Connect(ctx context.Context, networkKey, authority string, tlsCfg *tls.Config, recipeOrder []EngineID) (EngineSession, error) {
	order := l.memory.OrderFor(networkKey, recipeOrder)
	var errs []error
	for _, id := range order {
		eng, ok := l.engines[id]
		if !ok {
			continue
		}
		attemptCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		t0 := time.Now()
		sess, err := eng.Dial(attemptCtx, authority, tlsCfg)
		cancel()
		if err != nil {
			l.memory.RecordFailure(networkKey, id)
			errs = append(errs, fmt.Errorf("%s: %w", id, err))
			continue
		}
		rtt := time.Since(t0).Milliseconds()
		l.memory.RecordSuccess(networkKey, id, rtt)

		// Make-before-break: swap active session only after new session succeeded.
		l.mu.Lock()
		prev := l.active
		l.active = sess
		l.mu.Unlock()
		if prev != nil {
			_ = prev.Close()
		}
		l.guard.SetActive(authority)
		return sess, nil
	}
	return nil, errors.Join(errs...)
}

// TrySwitchGateway evaluates SwitchGuard before switching to candidateAuthority
// using make-before-break (dials and verifies candidate before closing old).
func (l *EngineLadder) TrySwitchGateway(ctx context.Context, networkKey, candidateAuthority string, currentRTTMs, candidateRTTMs int64, tlsCfg *tls.Config, recipeOrder []EngineID) (SwitchDecision, EngineSession, error) {
	dec := l.guard.Evaluate(candidateAuthority, currentRTTMs, candidateRTTMs)
	if !dec.Allowed {
		return dec, nil, nil
	}
	sess, err := l.Connect(ctx, networkKey, candidateAuthority, tlsCfg, recipeOrder)
	return dec, sess, err
}

// Close closes any active session held by the ladder.
func (l *EngineLadder) Close() error {
	l.mu.Lock()
	s := l.active
	l.active = nil
	l.mu.Unlock()
	if s != nil {
		return s.Close()
	}
	return nil
}

// VerifyAssignedPrefix ensures a prefix is valid /32 or /128.
func VerifyAssignedPrefix(p netip.Prefix) bool {
	return p.IsValid() && !p.Addr().Is4In6() && p.Bits() == p.Addr().BitLen()
}
