package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestNexusAtlasPrivacyAndCohortThreshold(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(filepath.Join(dir, "store.json"))
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(store)
	h := srv.Handler()

	// 1. Forbidden PII field must be rejected with 400.
	piiBody, _ := json.Marshal(map[string]any{
		"asn":        25159,
		"country":    "RU",
		"recipeId":   "nexus-h3-primary",
		"outcome":    "connected",
		"connectMs":  120,
		"accountKey": "secret-key",
	})
	reqPII := httptest.NewRequest(http.MethodPost, "/v1/nexus/atlas", bytes.NewReader(piiBody))
	recPII := httptest.NewRecorder()
	h.ServeHTTP(recPII, reqPII)
	if recPII.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for forbidden PII field, got %d", recPII.Code)
	}

	// 2. Submit 19 reports -> cohort must be suppressed (< 20).
	goodBody, _ := json.Marshal(map[string]any{
		"asn":             25159,
		"country":         "RU",
		"recipeId":        "nexus-h3-primary",
		"outcome":         "connected",
		"connectMs":       200,
		"throughputClass": "high",
		"hourBucket":      "2026-12-07T01:00:00Z",
	})
	for i := 0; i < 19; i++ {
		req := httptest.NewRequest(http.MethodPost, "/v1/nexus/atlas", bytes.NewReader(goodBody))
		req.RemoteAddr = "10.0.0.1:1234"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("atlas post %d status = %d", i, rec.Code)
		}
	}

	sumReq1 := httptest.NewRequest(http.MethodGet, "/v1/nexus/atlas/summary", nil)
	sumRec1 := httptest.NewRecorder()
	h.ServeHTTP(sumRec1, sumReq1)
	var sum1 struct {
		Cohorts []AtlasCohortSummary `json:"cohorts"`
	}
	_ = json.Unmarshal(sumRec1.Body.Bytes(), &sum1)
	if len(sum1.Cohorts) != 0 {
		t.Fatalf("expected 0 cohorts below threshold 20, got %d", len(sum1.Cohorts))
	}

	// 3. 20th report -> cohort surfaces cleanly.
	req20 := httptest.NewRequest(http.MethodPost, "/v1/nexus/atlas", bytes.NewReader(goodBody))
	req20.RemoteAddr = "10.0.0.1:1234"
	rec20 := httptest.NewRecorder()
	h.ServeHTTP(rec20, req20)
	if rec20.Code != http.StatusAccepted {
		t.Fatalf("atlas post 20 status = %d", rec20.Code)
	}
	sumReq2 := httptest.NewRequest(http.MethodGet, "/v1/nexus/atlas/summary", nil)
	sumRec2 := httptest.NewRecorder()
	h.ServeHTTP(sumRec2, sumReq2)
	var sum2 struct {
		Cohorts []AtlasCohortSummary `json:"cohorts"`
	}
	_ = json.Unmarshal(sumRec2.Body.Bytes(), &sum2)
	if len(sum2.Cohorts) != 1 || sum2.Cohorts[0].Samples != 20 || sum2.Cohorts[0].SuccessRate != 1.0 {
		t.Fatalf("expected 1 cohort with 20 samples, got %+v", sum2.Cohorts)
	}
}
