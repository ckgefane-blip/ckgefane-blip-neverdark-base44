package protection

import (
	"testing"
	"time"
)

func TestProtectionRequiresFreshEvidenceForCurrentGeneration(t *testing.T) {
	clock := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	v, err := New(2 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	first := v.Begin(clock)
	record := func(g uint64, c Check, verdict Verdict, at time.Time) bool {
		t.Helper()
		return v.Observe(Observation{g, c, verdict, at, at.Add(time.Hour)}, at)
	}
	for _, check := range []Check{Tunnel, Routes, DNS, IPv6} {
		if !record(first, check, Pass, clock) {
			t.Fatalf("check %d rejected", check)
		}
	}
	if got := v.Status(clock).State; got != Verifying {
		t.Fatalf("missing egress produced %v", got)
	}
	if !record(first, Egress, Pass, clock) || v.Status(clock).State != Protected {
		t.Fatal("all fresh checks should pass")
	}
	if got := v.Status(clock.Add(2 * time.Second)).State; got != Verifying {
		t.Fatalf("expired checks produced %v", got)
	}
	nextAt := clock.Add(3 * time.Second)
	second := v.Begin(nextAt)
	if record(first, Egress, Pass, nextAt) {
		t.Fatal("previous path callback accepted")
	}
	if got := v.Status(nextAt).State; got != Verifying {
		t.Fatalf("new path should verify: %v", got)
	}
	if !record(second, DNS, Fail, nextAt) || v.Status(nextAt).State != Blocked {
		t.Fatal("DNS policy failure must block")
	}
	if record(second, DNS, Pass, nextAt) {
		t.Fatal("same-time pass overrode failure")
	}
	v.Disconnect()
	if record(second, DNS, Pass, nextAt.Add(time.Second)) || v.Status(nextAt).State != Disconnected {
		t.Fatal("disconnected verifier accepted a callback")
	}
}

func TestProtectionIgnoresOutOfOrderAndFutureObservations(t *testing.T) {
	now := time.Now()
	v, err := New(time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	generation := v.Begin(now.Add(-time.Second))
	if !v.Observe(Observation{generation, DNS, Fail, now, now.Add(time.Second)}, now) {
		t.Fatal("failure rejected")
	}
	for _, observed := range []time.Time{now.Add(-time.Millisecond), now.Add(time.Millisecond)} {
		if v.Observe(Observation{generation, DNS, Pass, observed, now.Add(time.Second)}, now) {
			t.Fatal("invalid observation accepted")
		}
	}
	if got := v.Status(now).Checks[DNS]; got != Fail {
		t.Fatalf("DNS verdict = %v", got)
	}
}
