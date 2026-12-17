package shield

import (
	"testing"
	"time"
)

func TestThrottleDetectorAndRotator(t *testing.T) {
	det := NewThrottleDetector(200_000, 400, 5.0, 3)

	// Brief single spike must not trigger rotation.
	if det.Observe(ThrottleSample{ThroughputBps: 50_000, RTTMs: 600}) {
		t.Fatal("single degraded sample should not trigger")
	}
	// Clean sample resets counter.
	if det.Observe(ThrottleSample{ThroughputBps: 2_000_000, RTTMs: 40}) {
		t.Fatal("clean sample should not trigger")
	}

	// 3 consecutive degraded samples trigger Throttle Shield.
	for i := 0; i < 2; i++ {
		if det.Observe(ThrottleSample{ThroughputBps: 80_000, RTTMs: 500}) {
			t.Fatalf("triggered too early at %d", i)
		}
	}
	if !det.Observe(ThrottleSample{ThroughputBps: 80_000, RTTMs: 500}) {
		t.Fatal("expected trigger on 3rd consecutive degraded sample")
	}

	now := time.Unix(2000, 0)
	rot, err := NewEndpointRotator([]Endpoint{
		{ID: "ep-1", Authority: "178.128.41.48:443", Carrier: "h3"},
		{ID: "ep-2", Authority: "178.128.41.48:8443", Carrier: "h2"},
	}, 20*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	rot.nowFn = func() time.Time { return now }

	ep, ok, _ := rot.Rotate()
	if !ok || ep.ID != "ep-2" {
		t.Fatalf("expected rotation to ep-2, got %+v ok=%v", ep, ok)
	}
	// Immediate second rotation must be blocked by cooldown.
	ep2, ok2, reason := rot.Rotate()
	if ok2 || ep2.ID != "ep-2" || reason != "cooldown_active" {
		t.Fatalf("expected cooldown_active, got %+v ok=%v reason=%s", ep2, ok2, reason)
	}
	now = now.Add(25 * time.Second)
	ep3, ok3, _ := rot.Rotate()
	if !ok3 || ep3.ID != "ep-1" {
		t.Fatalf("expected rotation back to ep-1 after cooldown, got %+v ok=%v", ep3, ok3)
	}
}

func TestSeqDeduplicatorWindow(t *testing.T) {
	var d SeqDeduplicator
	if !d.Accept(10) || !d.Accept(12) || !d.Accept(11) {
		t.Fatal("expected in-order and slightly reordered packets to be accepted")
	}
	if d.Accept(11) || d.Accept(12) || d.Accept(10) {
		t.Fatal("expected duplicate packets to be rejected")
	}
	if !d.Accept(100) {
		t.Fatal("expected jump forward to 100 to be accepted")
	}
	if d.Accept(20) {
		t.Fatal("expected packet outside 64-packet window to be rejected")
	}
}
