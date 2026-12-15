package transportmanager

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"sync"
	"time"
)

// CandidateHealth tracks EWMA latency and failure cooldown for a single endpoint.
type CandidateHealth struct {
	Key           string
	Successes     int
	Failures      int
	EwmaLatencyMs float64
	CooldownUntil time.Time
	LastError     string
	// TunnelFailures counts times the route passed the outside probe but
	// carried no traffic once the tunnel was up.
	TunnelFailures      int
	TunnelCooldownUntil time.Time
}

// Hunter tracks route scores across sessions and handoffs.
type Hunter struct {
	mu                  sync.Mutex
	health              map[string]*CandidateHealth
	consecutiveBlackout int
}

var defaultHunter = &Hunter{
	health: make(map[string]*CandidateHealth),
}

// ParseCandidateList parses a single URI/Xray-JSON or multiple newline-separated URIs
// into a list of validated ParsedEndpoint candidates for the Route Hunter.
func ParseCandidateList(raw string) ([]*ParsedEndpoint, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("empty server config")
	}

	// Single raw Xray JSON object
	if strings.HasPrefix(trimmed, "{") {
		ep, err := ParseConfigToXrayJSON(trimmed)
		if err != nil {
			return nil, err
		}
		return []*ParsedEndpoint{ep}, nil
	}

	lines := strings.Split(trimmed, "\n")
	var out []*ParsedEndpoint
	var firstErr error
	for _, line := range lines {
		l := strings.TrimSpace(line)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		ep, err := ParseConfigToXrayJSON(l)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		out = append(out, ep)
	}

	if len(out) == 0 {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, errors.New("no valid server URIs found")
	}
	return out, nil
}

// BlackoutBackoff returns a battery-aware retry delay when all routes are unreachable.
func BlackoutBackoff(consecutiveFailures int, survivalMode string) time.Duration {
	if consecutiveFailures < 1 {
		consecutiveFailures = 1
	}
	var schedule []time.Duration
	switch strings.ToLower(survivalMode) {
	case "battery":
		schedule = []time.Duration{10 * time.Second, 30 * time.Second, 60 * time.Second, 120 * time.Second}
	case "reliability":
		schedule = []time.Duration{3 * time.Second, 8 * time.Second, 15 * time.Second, 30 * time.Second}
	default: // balanced
		schedule = []time.Duration{5 * time.Second, 15 * time.Second, 30 * time.Second, 60 * time.Second}
	}
	idx := consecutiveFailures - 1
	if idx >= len(schedule) {
		idx = len(schedule) - 1
	}
	return schedule[idx]
}

// Score returns a ranking score (higher is better) for an endpoint.
func (h *Hunter) Score(key string, now time.Time) float64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	st, ok := h.health[key]
	if !ok {
		return 500.0 // neutral prior for unprobed endpoints
	}
	score := 1000.0 - st.EwmaLatencyMs
	score -= float64(st.Failures) * 120.0
	score += float64(st.Successes) * 15.0
	if now.Before(st.CooldownUntil) {
		score -= 600.0
	}
	if now.Before(st.TunnelCooldownUntil) {
		score -= 800.0
	}
	return score
}

func (h *Hunter) recordSuccess(key string, latencyMs int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.consecutiveBlackout = 0
	st, ok := h.health[key]
	if !ok {
		st = &CandidateHealth{Key: key, EwmaLatencyMs: float64(latencyMs)}
		h.health[key] = st
	} else {
		st.EwmaLatencyMs = 0.65*st.EwmaLatencyMs + 0.35*float64(latencyMs)
	}
	st.Successes++
	st.Failures = 0
	st.CooldownUntil = time.Time{}
	st.LastError = ""
}

func (h *Hunter) recordFailure(key string, err error, now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	st, ok := h.health[key]
	if !ok {
		st = &CandidateHealth{Key: key, EwmaLatencyMs: 999}
		h.health[key] = st
	}
	st.Failures++
	st.LastError = err.Error()
	shift := st.Failures - 1
	if shift > 4 {
		shift = 4
	}
	st.CooldownUntil = now.Add(time.Duration(15<<shift) * time.Second)
}

type probeResult struct {
	ep        *ParsedEndpoint
	latencyMs int64
	score     float64
	err       error
}

func endpointKey(ep *ParsedEndpoint) string {
	return fmt.Sprintf("%s:%d", ep.Host, ep.Port)
}

// recordTunnelFailure marks a route that looked reachable from outside but
// carried no traffic once the tunnel was up. Only a real tunnel success clears
// it; an outside probe passing again does not.
func (h *Hunter) recordTunnelFailure(key string, now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	st, ok := h.health[key]
	if !ok {
		st = &CandidateHealth{Key: key, EwmaLatencyMs: 999}
		h.health[key] = st
	}
	st.TunnelFailures++
	shift := st.TunnelFailures - 1
	if shift > 3 {
		shift = 3
	}
	st.TunnelCooldownUntil = now.Add(time.Duration(2<<shift) * time.Minute) // 2, 4, 8, 16 min
}

func (h *Hunter) recordTunnelSuccess(key string, latencyMs int64) {
	h.recordSuccess(key, latencyMs)
	h.mu.Lock()
	defer h.mu.Unlock()
	if st, ok := h.health[key]; ok {
		st.TunnelFailures = 0
		st.TunnelCooldownUntil = time.Time{}
	}
}

// probeAll probes every candidate concurrently (bypassing the VPN TUN via
// protector) and records the outcome.
func (h *Hunter) probeAll(
	candidates []*ParsedEndpoint,
	protector SocketProtector,
	probeFn func(ctx context.Context, ep *ParsedEndpoint, protector SocketProtector) (int64, error),
) []probeResult {
	if probeFn == nil {
		probeFn = defaultRouteProbe
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	sem := make(chan struct{}, 4)
	results := make(chan probeResult, len(candidates))
	var wg sync.WaitGroup
	for _, ep := range candidates {
		wg.Add(1)
		go func(candidate *ParsedEndpoint) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			key := endpointKey(candidate)
			if candidate.Host == "custom" {
				results <- probeResult{ep: candidate, latencyMs: 50, score: 400}
				return
			}
			lat, err := probeFn(ctx, candidate, protector)
			if err != nil {
				h.recordFailure(key, err, time.Now())
				results <- probeResult{ep: candidate, err: err, score: h.Score(key, time.Now())}
				return
			}
			h.recordSuccess(key, lat)
			score := h.Score(key, time.Now())
			if candidate.Network == "tcp" {
				score += 200.0 // Prefer R1 (TCP+Vision) over xhttp/ws fallbacks when it really works
			}
			results <- probeResult{ep: candidate, latencyMs: lat, score: score}
		}(ep)
	}
	wg.Wait()
	close(results)

	out := make([]probeResult, 0, len(candidates))
	for r := range results {
		out = append(out, r)
	}
	return out
}

// TryOrder probes all candidates and returns the order in which to bring them
// up: routes that passed the outside probe, best first, then the ones that
// failed it (an outside probe can be wrong both ways, so they still get a turn).
func (h *Hunter) TryOrder(
	candidates []*ParsedEndpoint,
	protector SocketProtector,
	probeFn func(ctx context.Context, ep *ParsedEndpoint, protector SocketProtector) (int64, error),
) []*ParsedEndpoint {
	if len(candidates) == 0 {
		return nil
	}
	if len(candidates) == 1 && candidates[0].Host == "custom" {
		return candidates
	}
	results := h.probeAll(candidates, protector, probeFn)
	var passed, failed []probeResult
	for _, r := range results {
		if r.err == nil {
			passed = append(passed, r)
		} else {
			failed = append(failed, r)
		}
	}
	if len(passed) == 0 {
		h.mu.Lock()
		h.consecutiveBlackout++
		h.mu.Unlock()
	}
	byScore := func(list []probeResult) {
		sort.SliceStable(list, func(i, j int) bool {
			pi := routePriorityRank(list[i].ep)
			pj := routePriorityRank(list[j].ep)
			if pi != pj {
				return pi < pj
			}
			return list[i].score > list[j].score
		})
	}
	byScore(passed)
	byScore(failed)
	// Backup routes (R5, through a Cloudflare Worker) are only used when the
	// main routes fail: passed main, passed backup, failed main, failed backup.
	order := make([]*ParsedEndpoint, 0, len(results))
	for _, group := range [][]probeResult{passed, failed} {
		for _, backup := range []bool{false, true} {
			for _, r := range group {
				if isBackupRoute(r.ep) == backup {
					order = append(order, r.ep)
				}
			}
		}
	}
	return order
}

// isBackupRoute reports whether a route is a last-resort route.
func isBackupRoute(ep *ParsedEndpoint) bool {
	return ep != nil && rungOf(ep.Label) == "R5"
}

// routePriorityRank prefers direct R1 (Reality+Vision :443) and R3 (xhttp :8443)
// ahead of R4 (cloudflared CDN) and R5 (backup).
func routePriorityRank(ep *ParsedEndpoint) int {
	if ep == nil {
		return 99
	}
	switch rungOf(ep.Label) {
	case "R1":
		return 0
	case "R3":
		return 1
	case "R4":
		return 3
	case "R5":
		return 4
	default:
		return 2
	}
}

// HuntBestCandidate returns the best route that passed the outside probe.
func (h *Hunter) HuntBestCandidate(
	candidates []*ParsedEndpoint,
	protector SocketProtector,
	probeFn func(ctx context.Context, ep *ParsedEndpoint, protector SocketProtector) (int64, error),
) (*ParsedEndpoint, int64, error) {
	if len(candidates) == 0 {
		return nil, 0, errors.New("no candidate endpoints")
	}
	if len(candidates) == 1 && candidates[0].Host == "custom" {
		return candidates[0], 0, nil
	}
	results := h.probeAll(candidates, protector, probeFn)
	var best *probeResult
	var lastErr error
	for i := range results {
		r := results[i]
		if r.err != nil {
			lastErr = r.err
			continue
		}
		if best == nil || r.score > best.score {
			best = &results[i]
		}
	}
	if best == nil {
		h.mu.Lock()
		h.consecutiveBlackout++
		n := h.consecutiveBlackout
		h.mu.Unlock()
		return nil, 0, fmt.Errorf("all %d routes unreachable (blackout/DPI #%d): %v", len(candidates), n, lastErr)
	}
	return best.ep, best.latencyMs, nil
}

func defaultTCPProbe(ctx context.Context, ep *ParsedEndpoint, protector SocketProtector) (int64, error) {
	addr := net.JoinHostPort(ep.Host, fmt.Sprintf("%d", ep.Port))
	dialer := protectedDialer(protector)
	start := time.Now()
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return 0, err
	}
	_ = conn.Close()
	return time.Since(start).Milliseconds(), nil
}
