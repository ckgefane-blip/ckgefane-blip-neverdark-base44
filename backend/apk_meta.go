package main

import (
	"fmt"
	"net/http"
	"os"
	"strings"
)

// telegramChannelURL is the public community channel shown in the release metadata.
const telegramChannelURL = "https://t.me/neverdark_vpn"

// handleAPKMeta serves the current Android release so the landing page can show
// the real build number, download link and APK size without a page edit.
//
// The size is only reported when the APK is readable on this host (APK_FILE), so
// the page never prints a guessed number.
func (s *Server) handleAPKMeta(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ver, build, apkURL, minVer, _ := loadAPKReleaseInfo()
	out := map[string]any{
		"version":     ver,
		"build":       build,
		"apkUrl":      apkURL,
		"telegramUrl": telegramChannelURL,
	}
	if minVer != "" {
		out["minVersion"] = minVer
	}
	if path := strings.TrimSpace(os.Getenv("APK_FILE")); path != "" {
		if st, err := os.Stat(path); err == nil && st.Size() > 0 {
			out["bytes"] = st.Size()
			out["mb"] = fmt.Sprintf("%.1f", float64(st.Size())/(1024*1024))
		}
	}
	writeJSON(w, http.StatusOK, out)
}
