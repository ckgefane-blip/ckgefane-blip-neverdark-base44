package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestSplitAppVersion(t *testing.T) {
	cases := []struct {
		in      string
		version string
		build   int
	}{
		{"2.0.0+39", "2.0.0", 39},
		{"1.9.9+7", "1.9.9", 7},
		{"2.0.0", "2.0.0", 0},
		{"", "", 0},
		{"2.0.0+abc", "2.0.0", 0},
		{"2.0.0+ 39 ", "2.0.0", 39},
	}
	for _, tc := range cases {
		ver, build := splitAppVersion(tc.in)
		if ver != tc.version || build != tc.build {
			t.Errorf("splitAppVersion(%q) = (%q, %d), want (%q, %d)",
				tc.in, ver, build, tc.version, tc.build)
		}
	}
}

// The signed policy must carry the app-update block — version, build,
// download link and release notes — inside the signed payload, so the
// app can trust it and a tampered value fails verification.
func TestSignedPolicyCarriesAppUpdate(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ADMIN_SECRET", "adm-test")
	t.Setenv("WEBHOOK_SECRET", "hook-test")

	srv := NewServer(store)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/v1/policy")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var body struct {
		Policy    json.RawMessage `json:"policy"`
		Signature string          `json:"signature"`
		PublicKey string          `json:"publicKey"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	var policy map[string]any
	if err := json.Unmarshal(body.Policy, &policy); err != nil {
		t.Fatal(err)
	}
	update, ok := policy["appUpdate"].(map[string]any)
	if !ok {
		t.Fatal("policy has no appUpdate block")
	}
	// Derive expectations from the same release source used by the policy
	// handler. This covers both compiled fallback values and apk-release.json
	// overrides without hardcoding a particular published build into the test.
	wantVersion, wantBuild, wantAPKURL, wantMinVersion, _ := loadAPKReleaseInfo()

	if got, _ := update["latestAppVersion"].(string); got != wantVersion {
		t.Errorf("latestAppVersion = %q, want %q", got, wantVersion)
	}
	if got, _ := update["latestAppBuild"].(float64); got != float64(wantBuild) {
		t.Errorf("latestAppBuild = %v, want %d", got, wantBuild)
	}
	if got, _ := update["apkUrl"].(string); got != wantAPKURL {
		t.Errorf("apkUrl = %q, want %q", got, wantAPKURL)
	}
	if got, _ := update["minAppVersion"].(string); got != wantMinVersion {
		t.Errorf("minAppVersion = %q, want %q", got, wantMinVersion)
	}
	notes, ok := update["releaseNotes"].([]any)
	if !ok || len(notes) == 0 {
		t.Fatalf("releaseNotes = %v, want a non-empty list of lines", update["releaseNotes"])
	}
	for i, n := range notes {
		if s, _ := n.(string); s == "" {
			t.Errorf("releaseNotes[%d] is empty", i)
		}
	}

	// The signature must cover the policy bytes exactly as served,
	// including the appUpdate block.
	sig, err := base64.StdEncoding.DecodeString(body.Signature)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := base64.StdEncoding.DecodeString(body.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), body.Policy, sig) {
		t.Fatal("policy signature does not verify over the served policy bytes")
	}
}
