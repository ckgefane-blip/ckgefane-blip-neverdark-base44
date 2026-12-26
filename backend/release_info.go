package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
