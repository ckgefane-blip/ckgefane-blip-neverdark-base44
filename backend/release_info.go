package main

// The Android build the landing page offers. Bump all three with every APK
// uploaded to otsi.cc; the ?v= part makes browsers fetch the new file instead
// of a cached older one.
//
// The same three values feed the signed policy's appUpdate block (see
// control_plane_v1.go), so the app's "Update Available" check and the
// landing page can never disagree about which build is latest. Bump them
// together with pubspec.yaml's version on every release, or an installed
// build newer than these values will keep being told to update.
const (
	androidAPKVersion = "2.0.0+39"
	androidAPKLabel   = "v2.0.0 (build 39)"
	androidAPKURL     = "https://otsi.cc/downloads/neverdark-vpn/neverdark-vpn-release.apk?v=2.0.0-39"
	// androidAPKMinVersion forces an update when set (e.g. "2.0.0").
	// Empty means updates are optional. Only set it when an old build
	// must stop working.
	androidAPKMinVersion = ""
)

// androidReleaseNotes is what the app shows in "What's new in this version"
// after an update to androidAPKVersion. Plain-language lines, one change
// each. Keep them true: only list changes that actually shipped in this
// build (here: the build-39 working-tree fixes — new checkout screen and
// the APK update settings row). Empty means the app shows no What's-new
// sheet for this version.
var androidReleaseNotes = []string{
	"New checkout screen when you choose a plan",
	"APK update settings in Settings, so you can allow app updates to install",
}
