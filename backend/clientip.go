package main

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// clientIP returns the caller's address for rate limits and lockouts.
//
// Forwarding headers are trusted only when the direct peer is the local proxy
// (LiteSpeed/Passenger on the same host: loopback, private address or a unix
// socket). In that case the rightmost X-Forwarded-For entry is the one the
// proxy itself added; anything to its left was sent by the client and is
// ignored, so rotating a fake X-Forwarded-For no longer changes the key.
func clientIP(r *http.Request) string {
	peer := strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(peer); err == nil {
		peer = host
	}
	pip := net.ParseIP(peer)
	fromLocalProxy := pip == nil || pip.IsLoopback() || pip.IsPrivate()
	if !fromLocalProxy {
		return peer
	}
	if xf := r.Header.Get("X-Forwarded-For"); xf != "" {
		parts := strings.Split(xf, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			if ip := net.ParseIP(strings.TrimSpace(parts[i])); ip != nil {
				return ip.String()
			}
		}
	}
	if ip := net.ParseIP(strings.TrimSpace(r.Header.Get("X-Real-IP"))); ip != nil {
		return ip.String()
	}
	if peer == "" {
		return "unknown"
	}
	return peer
}

// trialIPLimiter caps how many free trials one address can start in a window.
// It is in memory: a restart clears it, which only loosens the cap briefly.
type trialIPLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string][]time.Time
}

func newTrialIPLimiter(max int, window time.Duration) *trialIPLimiter {
	return &trialIPLimiter{max: max, window: window, hits: map[string][]time.Time{}}
}

// allow records one trial for ip and reports whether it was within the cap.
func (l *trialIPLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	cut := now.Add(-l.window)
	kept := l.hits[ip][:0]
	for _, t := range l.hits[ip] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.max {
		l.hits[ip] = kept
		return false
	}
	l.hits[ip] = append(kept, now)
	return true
}
