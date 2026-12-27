package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestAPKMetaServesReleaseWithoutGuessingSize(t *testing.T) {
	t.Setenv("APK_FILE", "")
	srv := &Server{}
	rec := httptest.NewRecorder()
	srv.handleAPKMeta(rec, httptest.NewRequest(http.MethodGet, "/apk-meta", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("body: %v", err)
	}
	if got["version"] == "" || got["build"] == nil || got["apkUrl"] == "" || got["telegramUrl"] == "" {
		t.Fatalf("missing release fields: %v", got)
	}
	if _, ok := got["mb"]; ok {
		t.Fatal("size must not be reported when no APK file is readable")
	}
}

func TestAPKMetaReportsSizeWhenFileExists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "release.apk")
	if err := os.WriteFile(path, make([]byte, 2*1024*1024), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("APK_FILE", path)
	srv := &Server{}
	rec := httptest.NewRecorder()
	srv.handleAPKMeta(rec, httptest.NewRequest(http.MethodGet, "/apk-meta", nil))
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("body: %v", err)
	}
	if got["mb"] != "2.0" {
		t.Fatalf("mb = %v, want 2.0", got["mb"])
	}
}
