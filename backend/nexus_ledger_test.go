package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestNexusReliabilityLedgerAndPromise(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(filepath.Join(dir, "store.json"))
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(store)
	l := srv.ensureLedger()
	now := time.Now().UTC()

	for i := 0; i < 9; i++ {
		l.RecordProbe("SG", true, 120, now)
	}
	l.RecordProbe("SG", false, 0, now) // 90% availability across 10 probes -> triggers Promise credit.

	snap := l.Snapshot()
	if len(snap) != 1 || snap[0].AvailabilityPct != 90.0 {
		t.Fatalf("unexpected ledger snapshot: %+v", snap)
	}
	if credit := EvaluatePromiseCredit(snap[0]); credit != 1 {
		t.Fatalf("expected 1 credit day below 99%% SLO, got %d", credit)
	}

	req := httptest.NewRequest(http.MethodGet, "/v1/nexus/ledger", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("ledger HTTP %d", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["sloTargetPct"] != 99.0 {
		t.Fatalf("unexpected sloTargetPct: %v", body["sloTargetPct"])
	}
}
