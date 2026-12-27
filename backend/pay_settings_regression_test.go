package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestUpdateSettingsNilMapsDoNotPanic guards the settings update path against
// the reported "assignment to entry in nil map" panic.
//
// A state file whose settings maps deserialize as JSON null must be repaired on
// load (payState.fix), and a full replacement carrying null maps — the shape a
// partial admin PUT produces — must be repaired instead of leaving the service
// with nil maps that later writes would panic on.
func TestUpdateSettingsNilMapsDoNotPanic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "payments.json")
	raw := `{"settings":{"prices":null,"waysOn":null,"dailyCapOrders":null,"details":null,"windowMin":0,"extendMin":0,"claimedHoldHours":0,"tz":""}}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	svc, err := NewPayService(path, &fakeEnt{days: map[string]int{}})
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	// Writing into a nested price map must not panic on a repaired service.
	if err := svc.UpdateSettings("owner", func(c *PaySettings) {
		c.Prices["1m"]["usdt"] = 4000000
	}); err != nil {
		t.Fatalf("update on repaired settings: %v", err)
	}
	if got := svc.Settings().Prices["1m"]["usdt"]; got != 4000000 {
		t.Fatalf("price not applied: got %d, want 4000000", got)
	}

	// A full replacement with nil maps (the admin PUT shape) must not panic and
	// must leave usable maps behind.
	if err := svc.UpdateSettings("owner", func(c *PaySettings) {
		c.Prices, c.WaysOn, c.DailyCapOrders, c.Details = nil, nil, nil, nil
	}); err != nil {
		t.Fatalf("nil replacement: %v", err)
	}
	s := svc.Settings()
	if s.Prices == nil || s.WaysOn == nil || s.DailyCapOrders == nil || s.Details == nil {
		t.Fatalf("settings maps left nil after update: %+v", s)
	}
}
