# NEVERDARK NEXUS Lab — build notes (lab app, debug flavour)

**What this is:** the SEPARATE NEXUS lab app, built ON Codex's real source
(`../codex-handoff/NEVERDARK-source-handoff-2026-12-05.zip`, SHA-256
`d6290f482486bce6c599637139a130b4abf335ea5f1b76bb500841623f212a7c`).
Debug build = lab app: native `NexusLabActivity` + `NexusLabVpnService`,
debug AAR with the Go NEXUS transport. Production files are untouched
(release AAR, `NeverdarkVpnService.kt`, `backend/`, build 39).

**Status:** built 2026-12-05. Lab APK below. No live-device gate has run
yet — G1–G3 are NOT passed until they run on the phone.

## 1. What changed vs Codex's snapshot

| Area | Change | Why |
|---|---|---|
| `transport-manager/nexus/connectip/carrier.go` | `Tunnel` counts tunnelled packets (`Counts()` — sent/received atomics, incremented in `SendPacket`/`ReceivePacket`). | G2 needs a client-side count of tunnelled packets after Disconnect. |
| `transport-manager/nexus/connectip/ladder.go` | `DialLabLadderWithDialers` (caller-supplied QUIC/H2 dialers); `LabConnection` keeps the winning `*Client` (`quicClient`) + `PreparePath` (migration) on it. `DialLabLadder` is now a thin wrapper over it. | The Android entry point must own its sockets (protect) — the old ladder dialled its own unprotected sockets. |
| `transport-manager/nexus/connectip/http2.go` | `DialHTTP2WithDialer` + `DialTLSFunc`; `DialHTTP2` delegates with nil. | Protected TCP+TLS dial for the H2 fallback leg. |
| `transport-manager/nexus/connectip/migration.go` | No logic change (a `PreparePath` method added here first was moved to `ladder.go` — `LabConnection` is defined in the build-tagged file). | — |
| `transport-manager/nexus_android.go` | `StartNexusLab` now dials through `DialLabLadderWithDialers` (QUIC first, H2 after 250 ms, first success wins) with a protected UDP socket for QUIC and a protected TCP+TLS dialer for H2. New session methods: `Carrier()` ("h3"/"h2"), `TunnelCounts()` (JSON), `Migrate()` (PreparePath+Switch on a fresh protected socket; h3 only). | HTTP/2 fallback + ladder were source-only, 0 refs in either shipped AAR. |
| `app/android/app/src/debug/kotlin/NexusLabVpnService.kt` | Guided G1–G3 runs, real-traffic prober (UDP echo to the tunnel peer, ping fallback), carrier display, auto-reconnect during gates, results JSON per run + `summary.json` in external files dir. | No gate runner, measurement, or results file existed. |
| `app/android/app/src/debug/AndroidManifest.xml` | Added `ACCESS_NETWORK_STATE` + `ACCESS_WIFI_STATE` (Wi-Fi tracking for G3). | — |
| `app/android/settings.gradle.kts` | AGP 9.3.1 → 8.11.1, KGP 2.4.20 → 2.0.21 (VM offline build; see §4). Mirror repo added FIRST in `pluginManagement`. | JVM networking through the egress proxy resets; only the curl mirror resolves. |
| `app/android/build.gradle.kts` | Mirror repo added FIRST in `allprojects { repositories { ... } }`. (Found 2026-12-05: the init script only covers buildscript repos — without this, Gradle never consulted the mirror for app dependencies and tried google()/mavenCentral() over the dead proxy.) | Same. |
| `app/lib/data/pay_api.dart` + `app/lib/data/mock/repositories.dart` | **LAB-BUILD STUBs** (clearly marked in-file): `PayApi` + the `Mock*` classes the snapshot imports but does not contain. Real files must come from the production tree/build 39; do not ship these stubs in production. | `lib/data/` does not exist in the handoff; without the stubs the Dart graph does not compile. |
| `app/android/app/src/debug/libs/transport_manager.aar` | **Rebuilt** with `-tags "nexus_http2_lab http2legacy"`, arm64 only. | The shipped debug AAR had no ladder/H2 code. |
| `deploy/nexus-lab-gateway/` (repo branch only) | Gateway deploy text files copied from the gateway package: `deploy.sh`, `teardown.sh`, `verify.sh`, `gen-test-certs.sh`, `nexus-gateway.service`, `nexus-lab-config.json`, `README.md`, `DEPLOY.md`. Binary + `MANIFEST.sha256` NOT copied (binary is rebuilt from the frozen Rust core). | Lab harness deploy belongs in the repo with the lab app. |

**Not changed:** production AAR, `NeverdarkVpnService.kt`, `MainActivity.kt`,
`backend/`, `deploy/`, checkout config, `pubspec.yaml` version (2.0.0+35 —
build 39 came from the production workspace, not this snapshot; do not
bump versions from here).

## 2. Toolchain (verified by running)

| Tool | Version | Path |
|---|---|---|
| Go | 1.27.4 | `~/workspace/goals/neverdark-flutter-go-app/hidden_files/toolchains/go/bin/go` |
| gomobile | v0.0.0-20261202152028-1141fba19917 | `/srv/nexus-lab/gopath/bin/gomobile` |
| Flutter | 3.50.1 / Dart 3.14.0 | `.../toolchains/flutter/` |
| Java | OpenJDK 17.0.21.1 (Temurin, installed 2026-12-05 — the system JDK vanished in the restart) | `/srv/nexus-lab/jdk-17` (`JAVA_HOME` must point here) |
| Android SDK | cmdline-tools 19, platform-tools 37.0.3, build-tools 35.0.0 + 36.0.0, platforms android-34 (ext12) / android-35 / android-36 | `/srv/nexus-lab/android-sdk` |
| Android NDK | 28.2.13676358 (r28c, Flutter's `ndkVersion`) — r27c NOT needed | `/srv/nexus-lab/android-sdk/ndk/28.2.13676358` |
| Gradle | 8.14 (wrapper dist pre-seeded) | `/srv/nexus-lab/gradle/wrapper/dists/gradle-8.14-all/c2qonpi39x1mddn7hk5gh9iqj/` |
| Maven mirror | curl-seeded, 1,490 artifacts (2026-12-05 rebuild; AGP 8.11.1 / KGP 2.0.21 + 1.7.22 + 2.3.0 closure, debug Flutter engine artifacts) | `/srv/nexus-lab/maven-mirror` |

`/srv` is wiped on VM restarts — it happened again 2026-12-05 ~16:10 UTC,
mid-build (the running `flutter build apk` was killed, no APK). What
survived (all under `$HOME`, which persists): the extracted tree with all
edits, the rebuilt debug AAR, BUILD.md + scripts, the Flutter/Go
toolchains, the handoff zip. What was lost and rebuilt: the whole
`/srv/nexus-lab` tree (SDK, NDK, Gradle dist, Maven mirror, Go caches,
Gradle user home). Recovery, in order: `scripts/install-sdk.sh`
(re-installs SDK + NDK 28 + Gradle dist; now installs the PLAIN
platform-36_r02 + platform-35_r02 + platform-34-ext12 + build-tools
35.0.0/36.0.0 with correct `package.xml` files — see the script header
for the lessons), `scripts/mirror-build.py` (full mirror rebuild,
~35 min), recreate `/srv/nexus-lab/gradle/gradle.properties` +
`init.d/mirror.init.gradle.kts` (contents in §4), re-create the
`/srv/neverdark/maven-mirror` symlink, re-run `go vet` (both tag modes —
clean again 2026-12-05). The Go module cache is at
`/srv/nexus-lab/gomodcache`, build cache `/srv/nexus-lab/gocache`
(both re-downloadable; `GOCACHE` must NOT be `/tmp` — tmpfs is 512 MB and
the bind fails with "no space left on device").

## 3. Verification (firsthand, this VM)

- `go vet ./nexus/...` (no tags): **clean**. `go vet -tags "nexus_http2_lab http2legacy" ./nexus/...`: **clean**.
- `go test ./nexus/...` (both tag modes): **cannot run on this VM** —
  the sandbox seccomp filter blocks UDP `sendmsg` (`operation not permitted`),
  the same restriction documented in the Rust core's CORE_BUILD.md §5.
  The `protection` package passes; the `connectip` tests fail at the first
  UDP send, before any protocol logic runs. Recorded as an environment
  block, NOT a code result. Run `go test ./nexus/...` on a normal host.
- Debug AAR rebuilt: **23,458,465 B**, SHA-256
  `795514c9f5da7d40a077b1129698efe71aad28ee6b03c477ba9ed646127ab970`.
  Verified: `classes.jar` 21 entries incl. `NexusLabSession` (exports
  `carrier()`, `lastError()`, `migrate()`, `stop()`, `tunnelCounts()`);
  `libgojni.so` (arm64-v8a) has 18 refs to `DialLabLadder`/`DialHTTP2`
  (was 0 in both shipped AARs) + `DialHTTP2WithDialer`,
  `DialLabLadderWithDialers`, `PreparePath`.
- `flutter analyze`: **0 errors** (15 infos/warnings only) after the two
  LAB-BUILD STUBs were added. Before the stubs: 37 issues / 22 errors
  (`lib/data/` missing from the snapshot).
- `flutter build apk --debug`: (fill in — APK facts below).

## 4. Build commands (exact)

```sh
export ANDROID_HOME=/srv/nexus-lab/android-sdk ANDROID_SDK_ROOT=$ANDROID_HOME
export ANDROID_NDK_HOME=$ANDROID_HOME/ndk/28.2.13676358
export GRADLE_USER_HOME=/srv/nexus-lab/gradle
export JAVA_HOME=/srv/nexus-lab/jdk-17
export PATH=$HOME/workspace/goals/neverdark-flutter-go-app/hidden_files/toolchains/flutter/bin:$PATH

# AAR (from transport-manager/):
export GO_TELEMETRY=off GOCACHE=/srv/nexus-lab/gocache GOMODCACHE=/srv/nexus-lab/gomodcache
export GOPATH=/srv/nexus-lab/gopath TMPDIR=/srv/nexus-lab/tmp
export PATH=$HOME/workspace/goals/neverdark-flutter-go-app/hidden_files/toolchains/go/bin:/srv/nexus-lab/gopath/bin:$PATH
gomobile bind -target=android/arm64 -tags "nexus_http2_lab http2legacy" \
  -o ../app/android/app/src/debug/libs/transport_manager.aar \
  github.com/otsi/neverdark/transport-manager

# APK (from app/):
flutter pub get
flutter build apk --debug --no-pub --android-skip-build-dependency-validation
```

JVM notes (same as the production build): Gradle needs
`-Djava.net.preferIPv4Stack=true` (in `GRADLE_USER_HOME/gradle.properties`,
already set) and offline resolution against the file mirror (JVM HTTPS
through the proxy resets; curl works). No proxy `systemProp` lines in
`gradle.properties` (AGP crashes on the proxy's plaintext policy message).
`flutter build apk` has NO `--offline` flag — offline is enforced by the
Gradle init script (`$GRADLE_USER_HOME/init.d/mirror.init.gradle.kts`,
recreated after the restart):

```kotlin
// mirror.init.gradle.kts — buildscript repos + offline
allprojects {
    buildscript {
        repositories {
            maven { url = uri("file:///srv/nexus-lab/maven-mirror") }
        }
    }
}
gradle.startParameter.isOffline = true
```

```properties
# gradle.properties (GRADLE_USER_HOME)
org.gradle.jvmargs=-Xmx1g -Djava.net.preferIPv4Stack=true
org.gradle.daemon=false
kotlin.incremental=false
kotlin.compiler.execution.strategy=in-process
```

Mirror gaps found by the debug build (all fixed in `scripts/mirror-build.py`
ROOTS unless noted): plugin-pinned KGP 1.7.22 (share_plus) + 2.3.0
(webview_flutter_android) and AGP 8.3.1/8.5.1/8.7.0/8.13.1 (other
plugins); debug runtime deps annotation 1.8.2/1.10.0, core-ktx 1.13.1,
webkit 1.15.0, `io.flutter:*_debug` engine artifacts (the 181 MB
`arm64_v8a_debug` jar needs the walker's 600 s curl cap); the aapt2
classifier jar `aapt2-8.11.1-12782657-linux.jar` (walker fetches plain
jars only — fetch by hand into the mirror + append to `artifacts.txt`).
SDK gaps: platform-36 must be the PLAIN `platform-36_r02.zip` (the ext19
package declares the wrong path); plugins need platforms 34 (ext12) and
35 too; build-tools 35.0.0 is pinned by a plugin. All covered by
`scripts/install-sdk.sh` now.

## 5. The lab APK


**Built 2026-12-05 ~17:11 UTC** (`flutter build apk --debug --no-pub
--android-skip-build-dependency-validation`, exit 0; the first clean build
after the restart took ~7 min, incremental rebuilds ~90 s).

| Fact | Value |
|---|---|
| File | `neverdark-nexus-lab-debug.apk` |
| Canonical copy | `/srv/nexus-lab/deliverables/neverdark-nexus-lab-debug.apk` |
| Build output path | `app/build/app/outputs/flutter-apk/app-debug.apk` (see quota note below) |
| Size | **194,467,658 B** (~185 MB — fat debug APK, all ABIs' `libflutter.so`; the lab AAR itself is arm64-only) |
| SHA-256 | `f417fcd038607bc705651986d1af6faf7aac14214f88649480370cb70203e9d8` |
| Package | `com.otsi.neverdark.neverdark_vpn.lab`, versionCode 35, versionName 2.0.0 |
| Label | NEVERDARK NEXUS Lab |

Verified firsthand with `aapt2 dump badging` / `xmltree` / `dexdump` /
`apksigner verify`:
- `NexusLabActivity` is the LAUNCHER (MAIN + LAUNCHER intent-filter);
  `MainActivity` is `enabled=false`.
- `NexusLabVpnService` present (`BIND_VPN_SERVICE`, `exported=false`,
  `foregroundServiceType` specialUse). Production `NeverdarkVpnService`
  also present, untouched.
- Permissions include `INTERNET`, `ACCESS_NETWORK_STATE`,
  `ACCESS_WIFI_STATE`.
- `lib/arm64-v8a/libgojni.so` present, **35,316,744 B** (the rebuilt
  tagged AAR's native library).
- Dex contains `GateRunner`, `LabProbe`, `ProbeRec`,
  `NexusLabVpnService`, `NexusLabActivity` (with the `runG1`/`runG3`/
  `runPing`/`runUdpLoop`/`gapAround`/`pingReplies` lambdas).
- `apksigner verify`: Verifies, v2 scheme (debug-signed).
- `flutter analyze`: 0 errors (15 infos/warnings only).

**Quota note:** the home volume (`/home/hatch`) quota rejected the
194 MB copy into the workspace, so the APK's canonical copy lives on
`/srv` (overlay, no quota). The build dir itself is a symlink:
`app/build` → `/srv/nexus-lab/app-build`, so all Gradle intermediates
land on `/srv` too. The symlink is part of the working tree; a future
build recreates the target dir automatically. Do NOT copy the APK into
the workspace without checking quota first.

## 6. What Codex does next (pull + install + run)

1. Pull the Drive bundle (APK + this file + sources) from the NEVERDARK VPN
   Drive folder. Do NOT touch the production app or build 39.
2. Install the debug APK on the TECNO (it is a separate app id
   `com.otsi.neverdark.neverdark_vpn.lab` — installs side-by-side with
   production; open "NEVERDARK NEXUS Lab", NOT the Flutter app).
3. Set up the gateway FIRST (the gateway-package deploy): the Go lab
   gateway must be running on a directly-reachable public host (NOT the
   Rust gateway — that one has no CONNECT-IP/TUN and is not the tunnel
   endpoint), and the four files must be on the phone in the app's private
   `filesDir/nexus-lab/`: `gateway` (numeric host:port, e.g.
   `203.0.113.10:4433`), `ca.pem`, `client.pem`, `client.key`. The deploy
   script writes exactly those four files into `./nexus-lab/`.
   **Gateway dependency to confirm before G1–G3:** the H2 fallback leg
   needs the gateway to serve HTTP/2 CONNECT-IP on TCP :4433 (same port
   number as QUIC UDP :4433). The gateway source has `HTTP2Handler` but
   `main_linux.go` serves HTTP/3 only — the deployed gateway must add the
   TCP listener, or the ladder will always pick h3 (and fail closed when
   UDP is blocked). If H2 is not served yet, G1/G3 still run on h3; the
   UDP-blocked case (test F) cannot be exercised.
4. Open the lab app. If it says "Lab gateway setup is required.", the four
   files are missing — do not tap Connect; fix the files first.
5. Tap Connect. The status must show the carrier, e.g. "Connected to the
   lab gateway via h3". If it shows a carrier of "?" or an error, stop and
   report the status text.
6. Run the gates IN ORDER from the app: **Run G1** (pause the gateway 5 s
   when told, tap PAUSED, restore it, tap RESTORED), **Run G2**
   (disconnect is automatic), **Run G3** (20 runs; turn Wi-Fi off/on when
   told, or tap the Wi-Fi off/on buttons). Each run writes one JSON file.
7. Send back the whole results folder:
   `Android/data/com.otsi.neverdark.neverdark_vpn.lab/files/nexus-lab-results/`
   (`adb pull` it, or copy the files out) — every `g1/g2/g3-*.json` plus
   `summary.json`. Do NOT edit the files. Report anything that crashes,
   hangs, or claims Connected without a gateway.

## 7. Known limits (honest)

- G1–G3 have NOT run on a device. Nothing here claims a gate passes.
- Multipath does NOT exist in this tree: migration is one-path-at-a-time
  switching only (RFC 10069 concurrent paths are not implemented).
- The protection verifier (`nexus/protection/verifier.go`) is still
  unwired (zero callers); the lab UI shows carrier + counts + probe
  results instead of verifier verdicts.
- Probe cadence: UDP echo (50–100 ms) if the gateway answers it on its
  TUN address (port 7 — the gateway binary has NO echo service, so the
  prober will use ping mode in practice unless the deploy adds one).
  Ping mode: the probe pings the gateway's own TUN address
  (198.51.100.1) — which only answers if the deploy assigns that address
  to the gateway's TUN device (the gateway binary does NOT assign it;
  `OpenTUN` leaves addresses to the operator). Ping cadence may be floored
  at 200 ms by Android for unprivileged ping; the ACHIEVED cadence is
  measured and recorded per run — G3's 300 ms bar is judged against
  measured gaps, with the quantization noted in the result file.
- The gateway serves ONE session at a time (`occupied` flag, verified in
  `main_linux.go`). A connect right after a previous session can be refused
  until the gateway clears it — the app retries the launch up to 3 times
  per gate run.
- The gateway has no NAT/egress of its own: packets go to its TUN only.
  The probe target is the gateway's own TUN address (198.51.100.1) — the
  deploy must assign that address to the TUN device (the binary does not);
  no internet egress is needed or claimed.
- `go test ./nexus/...` does not run on this VM (sandbox UDP block).
- The debug AAR is arm64-only (the shipped debug AAR also covered
  armeabi-v7a). The TECNO is arm64; v7a devices cannot use this build.
## 8. Repo re-alignment (ckgefane-blip/neverdark, main @ 833d362)

Verified firsthand 2026-12-05 via the GitHub MCP (both commits, full tree
walk). The repo is main, 2 commits: `e75e3e0` "Import NEVERDARK VPN and
NEXUS Android lab" + `833d362` "Connect NEXUS lab VPN from its Android
launcher" (touches only the two debug files). The handoff zip is NEWER
than the repo in places — the build is based on the zip, and the branch
below carries the zip-newer content plus the lab work:

| File | Repo (main) vs zip |
|---|---|
| `app/android/app/src/debug/kotlin/NexusLabVpnService.kt` | Repo = 202 lines (crude: `stopSelf()` on failure, `stopService` for disconnect). Zip = 241 lines (adds `finishTunnel`/`releaseTunnel`, `ACTION_DISCONNECT`, monitor future). The lab rewrite is based on the zip's 241-line version. |
| `app/android/app/src/debug/AndroidManifest.xml` | Same content, whitespace only. |
| `transport-manager/`, `app/android/settings.gradle.kts`, `build.gradle.kts`, `gradle-wrapper.properties`, `nexus_android.go`, both AARs | Identical to the zip (sizes match; build files identical modulo CRLF). |
| Zip-only (NOT in the repo) | `DECISIONS.md`, `MUSE-HANDOFF.md`, `compose.checkout.yml`, `deploy/publish-android-apk.ps1`, backend checkout files (`checkout_bybit*`, `checkout_hosted*`, `checkout_lava*`, `checkout_paystack*`, `checkout_stars*`), `backend/config/checkout.v1.json`, `backend/migrations/*`, `backend/scripts/*`, `app/test/checkout_plan_screen_test.dart`. None of these are lab-app work; the branch does not add them. |

**Branch:** `muse/nexus-lab-gates` (from main @ 833d362). Push via the
GitHub MCP `push-files` (UTF-8 only, ≤16 MiB total — the rebuilt debug
AAR is 23 MB binary and CANNOT go through it; the branch carries sources
+ the AAR rebuild command in §4, and the Drive bundle carries the APK).
Pushed paths: the lab Kotlin + manifest, the Go ladder/H2/counters
edits, the build-config edits (settings, root build.gradle.kts, wrapper
8.14), the two Dart LAB-BUILD STUBs, `deploy/nexus-lab-gateway/` text
files, and this file as `NEXUS_LAB_BUILD.md` at repo root. NOT pushed:
`local.properties` (machine-specific), the AARs, `build/` outputs,
`nexus-gateway` binary + `MANIFEST.sha256` (binary is rebuilt from the
frozen Rust core: `cargo build --release --bin nexus-gateway`).
No force-push, no production files touched.

## 9. Drive bundle (for the parent's upload)


Bundle dir: `/srv/nexus-lab/deliverables/nexus-lab-bundle/` (on `/srv`
because the home quota cannot hold the 194 MB APK — see §5).

| Entry | Size (B) | SHA-256 |
|---|---|---|
| `neverdark-nexus-lab-debug.apk` | 194,467,658 | `f417fcd038607bc705651986d1af6faf7aac14214f88649480370cb70203e9d8` |
| `NEXUS_LAB_BUILD.md` | (see MANIFEST.txt) | (see MANIFEST.txt) |
| `sources/` | (see MANIFEST.txt) | per-file in MANIFEST.txt |
| `scripts/mirror-build.py`, `scripts/install-sdk.sh` | (see MANIFEST.txt) | per-file in MANIFEST.txt |

`sources/` is the adapted lab tree (the extracted handoff tree, cleaned
of build outputs, `local.properties`, and the generated wrapper files —
see `MANIFEST.txt` for the exact file list). The Drive folder is
`NEVERDARK VPN` (id `1gmOPRDD4song2EiaE4KL6lY9AwPAqzJC`). Upload is the
parent's step — nothing here was uploaded by the builder.
