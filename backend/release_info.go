package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Fallback release values when apk-release.json is absent.
const (
	androidAPKVersion    = "2.0.0+4073"
	androidAPKLabel      = "v2.0.0 (build 4073)"
	androidAPKURL        = "https://otsi.cc/downloads/neverdark-vpn/neverdark-vpn-release.apk?v=2.0.0-4073"
	androidAPKMinVersion = ""
)

var androidReleaseNotes = []string{
	"Fixed Connect button and server-sync handling",
	"Added release version numbering and update notifications",
}

type apkReleaseManifest struct {
	Version      string   `json:"version"`
	Build        int      `json:"build"`
	APKURL       string   `json:"apkUrl"`
	MinVersion   string   `json:"minVersion"`
	ReleaseNotes []string `json:"releaseNotes"`
}

// apkMeta is the exact JSON shape served by the live GET https://api.otsi.cc/apk-meta
// endpoint: {"bytes":124271358,"mb":"124.3","version":"2.0.0","build":4073,
// "apkUrl":"...","telegramUrl":"..."}.
type apkMeta struct {
	Bytes       int64  `json:"bytes"`
	MB          string `json:"mb"`
	Version     string `json:"version"`
	Build       int    `json:"build"`
	APKURL      string `json:"apkUrl"`
	TelegramURL string `json:"telegramUrl"`
}

// loadAPKMeta builds the /apk-meta payload from APK_META_* settings only.
// It reports false unless bytes, version, build, apkUrl and telegramUrl are all
// configured: the endpoint never invents a size, a version or a download URL.
func loadAPKMeta() (apkMeta, bool) {
	var m apkMeta
	rawBytes := strings.TrimSpace(os.Getenv("APK_META_BYTES"))
	rawBuild := strings.TrimSpace(os.Getenv("APK_META_BUILD"))
	m.Version = strings.TrimSpace(os.Getenv("APK_META_VERSION"))
	m.APKURL = strings.TrimSpace(os.Getenv("APK_META_APK_URL"))
	m.TelegramURL = strings.TrimSpace(os.Getenv("APK_META_TELEGRAM_URL"))

	bytes, err := strconv.ParseInt(rawBytes, 10, 64)
	if err != nil || bytes <= 0 {
		return apkMeta{}, false
	}
	build, err := strconv.Atoi(rawBuild)
	if err != nil || build <= 0 {
		return apkMeta{}, false
	}
	if m.Version == "" || m.APKURL == "" || m.TelegramURL == "" {
		return apkMeta{}, false
	}

	m.Bytes = bytes
	m.Build = build
	// One decimal, decimal megabytes (124271358 → "124.3"), same as live.
	m.MB = strconv.FormatFloat(float64(bytes)/1e6, 'f', 1, 64)
	return m, true
}

// handleAPKMeta serves GET /apk-meta. Values are configuration, never guesses:
// until every required key is set the answer is 503 apk_meta_unavailable.
func handleAPKMeta(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	m, ok := loadAPKMeta()
	if !ok {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "apk_meta_unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, m)
}

// loadAPKReleaseInfo reads apk-release.json dynamically so bumping the release
// manifest updates /v1/policy and /apk-meta without recompiling the backend.
func loadAPKReleaseInfo() (latestVer string, latestBuild int, apkURL string, minVer string, notes []string) {
	latestVer, latestBuild = splitAppVersion(androidAPKVersion)
	apkURL = androidAPKURL
	minVer = androidAPKMinVersion
	notes = androidReleaseNotes

	candidates := []string{}
	if p := strings.TrimSpace(os.Getenv("APK_RELEASE_FILE")); p != "" {
		candidates = append(candidates, p)
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "apk-release.json"))
	}
	candidates = append(candidates, "apk-release.json", "/home/sfbhenfezi/otsi-vpn/apk-release.json")

	for _, p := range candidates {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var m apkReleaseManifest
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		if v := strings.TrimSpace(m.Version); v != "" {
			latestVer = v
		}
		if m.Build > 0 {
			latestBuild = m.Build
		}
		if u := strings.TrimSpace(m.APKURL); u != "" {
			apkURL = u
		} else if latestVer != "" && latestBuild > 0 {
			apkURL = fmt.Sprintf("https://otsi.cc/downloads/neverdark-vpn/neverdark-vpn-release.apk?v=%s-%d", latestVer, latestBuild)
		}
		if mv := strings.TrimSpace(m.MinVersion); mv != "" {
			minVer = mv
		}
		if m.ReleaseNotes != nil {
			notes = m.ReleaseNotes
		}
		break
	}
	return latestVer, latestBuild, apkURL, minVer, notes
}
