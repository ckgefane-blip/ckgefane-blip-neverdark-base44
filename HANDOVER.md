# NEVERDARK VPN — Ultra-Comprehensive Engineering Handover (for Codex)

**Last Updated:** 2026-12-03  
**Current Live App Version:** `2.0.0+32`  
**Workspace Root:** `D:\OTSI-Workspace\NEVERDARK`  
**Live Control Plane:** `https://api.otsi.cc`  
**Live APK Download:** `https://otsi.cc/downloads/neverdark-vpn/neverdark-vpn-release.apk`  

---

## 1. Executive Summary & Production Readiness

NEVERDARK is an end-to-end VPN platform with:
- A **Go Control Plane** (`backend/`) deployed live at `https://api.otsi.cc` with Ed25519-signed policy, node directory, route selection, compatibility matrix, session lifecycle, anonymized telemetry, payment flows (USDT TRC20/BEP20/TON, SBP, NGN, Telegram bot), and an Admin Web UI (`/admin`).
- A **Go Xray-core + tun2socks Android Engine** (`transport-manager/`) compiled via `gomobile` into `transport_manager.aar`.
- A **Flutter + Kotlin Android Client** (`app/`) at version `2.0.0+29`, hardened for production (`usesCleartextTraffic="false"`, TLS SPKI pinning, `ENV=prod`, Always-on VPN & Battery Settings deep links, Captive-Portal Resume notification action, Ghost Split bypass for Russian banking/gov/maps/taxi apps).

### Current Readiness Verdict
- **Closed Beta / Early Testers:** **Ready now.** Verified firsthand on a physical Android phone (`192.168.1.67:40445`) running `2.0.0+29`.
- **Full Commercial / Paid Launch:** **Wait until Gateway #2 (EU) is live.** Right now only **1 exit node (`sg-01` in Singapore)** is deployed — a single point of failure. Once Gateway #2 (Germany/UK/Netherlands/Sweden) is online and verified, multi-region routing and automatic failover will be active.

---

## 2. Verified Repository & File Map

### `D:\OTSI-Workspace\NEVERDARK\backend\` (Go Control Plane)
- `main.go` — Server entrypoint and HTTP mux bootstrap.
- `server.go` / `server_test.go` — Core HTTP server, `/health`, `/v1/egress`, `/v1/accounts/*`, `/v1/nodes`, `/v1/gifts/*`, `/v1/weather/*`, CORS & auth middleware.
- `control_plane_v1.go` — v1 blueprint endpoints:
  - `GET /v1/policy` (Ed25519-signed routing/transport policy)
  - `GET /v1/servers` (node health, latency, rungs `["R1","R3"]`, service probes)
  - `POST /v1/routes/select`
  - `GET /v1/compatibility`
  - `POST /v1/telemetry`
  - `POST /v1/probe-report`
  - `POST /v1/sessions/register`, `POST /v1/sessions/heartbeat`, `POST /v1/sessions/close`
  - `GET /v1/admin/telemetry`
- `admin_ui.go` — Admin dashboard (`/admin`) including `loadNodes()` fetching `/v1/admin/telemetry` for the **Live Sessions, Bandwidth & Telemetry** card.
- `store.go` — Persistence layer.
- `payments.go`, `pay_auth.go`, `pay_ext.go`, `pay_http.go`, `pay_orders.go`, `direct_crypto.go`, `telegram_bot.go`, `landing_ui.go` — Payment gateways, direct crypto/SBP/NGN, Telegram bot, and landing page.
- `pay_auth_test.go`, `pay_orders_test.go`, `server_test.go` — Go test suite (`22/22` passing).
- `neverdark-backend-linux` — Compiled Linux `amd64` binary (`CGO_ENABLED=0`).

### `D:\OTSI-Workspace\NEVERDARK\transport-manager\` (Go Tunnel Engine)
- `transport_manager.go` — `StartTunnel(tunFd, mtu, rawConfig, protector)`, `StopTunnel()`, `NotifyNetworkChange()` (returns `"CONNECTED"` or `"DEGRADED"`), `Status()` returning `ConnectionSnapshot` (`State`, `Protocol`, `Rung`, `EndpointLabel`, `Protected`, `RxBytes`, `TxBytes`, `LatencyMs`, `ErrorCode` [`E200`/`E400`/`E600`], `LastError`).
- `uri_parser.go` — Parses `vless://` (`tcp`, `ws`, `grpc`, `xhttp`), `trojan://`, `ss://`, or raw Xray JSON into Xray config with:
  - SOCKS5 inbound on `127.0.0.1:10808` (`udp: true`)
  - Sniffing (`http`, `tls`, `quic`, `routeOnly: true`)
  - `sockopt` (`tcpNoDelay: true`, `tcpKeepAliveInterval: 15`, `tcpKeepAliveIdle: 30`)
  - Routing rules (in order):
    1. `ip: ["::/0"]` -> `block` (prevents IPv6 stalls inside Xray)
    2. `udp:443` for `netflix.com`, `nflxvideo.net`, `disneyplus.com`, `hulu.com` -> `block` (prevents QUIC bypass/leak on streaming)
    3. `regexp:.*\.ru$`, `.*\.su$`, `.*\.xn--p1ai$` -> `direct` (Russian domain bypass)
- `hunter.go` — `ParseCandidateList`, `BlackoutBackoff`, `HuntBestCandidate` with EWMA latency + failure cooldown + **`+200.0` score bonus for `Network == "tcp"` (`R1`)** over `xhttp`/`ws`.
- `hunter_test.go`, `transport_manager_test.go` — Go test suite (`6/6` passing).
- `cmd/` — Local exitnode test helper (`cmd/exitnode`).

### `D:\OTSI-Workspace\NEVERDARK\app\` (Flutter + Android)
- `pubspec.yaml` — Currently `version: 2.0.0+29`.
- `lib/main.dart`, `lib/ui/app.dart` — Main app UI, Connect/Account/Plan/Weather/Settings tabs, `_syncAccountFromBackend`, `_refreshNativeStatus`, `_syncSessionAndTelemetry`, Settings deep links (`Always-on VPN`, `Battery optimization`), `ENV=dev` gating for `_openControlPlaneSheet`.
- `lib/services/control_plane_client.dart` — `isDev`, `defaultBaseUrl`, HTTPS enforcement in `!isDev`, `fetchSignedPolicy`, `registerSession`, `heartbeatSession`, `closeSession`, `postTelemetry`, `fetchNodes`, `fetchAccount`, `registerAccount`, payment endpoints.
- `lib/platform/android_vpn_bridge.dart` — MethodChannel bridge (`prepareVpn`, `connect`, `disconnect`, `getStatus`, `setGhostSplit`, `openUrl`, `openAlwaysOnSettings`, `openBatterySettings`).
- `lib/features/pay/*`, `lib/data/*`, `lib/domain/*`, `lib/l10n/*`, `lib/theme/tokens.dart`, `lib/providers/dependencies.dart`, `lib/ui/payment_webview.dart`.
- `android/app/libs/transport_manager.aar` — Built from `transport-manager`.
- `android/app/src/main/AndroidManifest.xml` — `android:usesCleartextTraffic="false"`, `android:networkSecurityConfig="@xml/network_security_config"`.
- `android/app/src/main/res/xml/network_security_config.xml` — `cleartextTrafficPermitted="false"`, SPKI SHA-256 pin for `api.otsi.cc` (`EmQKg2ujFZ/M/8BJeaR4FI2dVirLemCirKn4wgAWZ9I=`) + backup root pin (`C5+lpZ7tcVwmwQIMcRtPbsQtWLABXhQzejna0wHFr8M=`).
- `android/app/src/main/kotlin/com/otsi/neverdark/neverdark_vpn/MainActivity.kt` — MethodChannel handler including `openAlwaysOnSettings` (`Settings.ACTION_VPN_SETTINGS`) and `openBatterySettings` (`Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS`).
- `android/app/src/main/kotlin/com/otsi/neverdark/neverdark_vpn/NeverdarkVpnService.kt` — Foreground `VpnService` (`TUN_MTU = 1380`, `WATCHDOG_INTERVAL_SEC = 20L`, IPv4-only TUN, `SocketProtector`, Ghost Split, Captive-Portal **Resume VPN** notification action, SOCKS5-proxied `verifyEgressOnce()`).

### Release Output
- `D:\OTSI-Workspace\NEVERDARK\releases\neverdark-vpn\app-release.apk` (116.4 MB, `2.0.0+29`).

---

## 3. Infrastructure & Live Servers

### A. Control Plane & Download Host (`api.otsi.cc` / `otsi.cc`)
- **SSH:** `sfbhenfezi@66.29.148.78` port `21098`, key `C:\Users\Oruaroghene\.ssh\otsi-pms`.
- **Backend Binary Path:** `/home/sfbhenfezi/otsi-vpn/neverdark-backend` (Passenger app; restart via `pkill` + `touch /home/sfbhenfezi/otsi-vpn/tmp/restart.txt`).
- **APK Public Path:** `/home/sfbhenfezi/otsi.cc/OTSi-PMS/public/downloads/neverdark-vpn/neverdark-vpn-release.apk`.
- **Public URLs:**
  - `https://api.otsi.cc/health`
  - `https://api.otsi.cc/v1/servers`
  - `https://otsi.cc/downloads/neverdark-vpn/neverdark-vpn-release.apk`

### B. Exit Node #1 (`sg-01` — Singapore)
- **IP:** `153.79.248.191` (SSH port `22022`).
- **Rungs:**
  - `R1`: VLESS + `xtls-rprx-vision` + Reality on `:443` (`sni=www.microsoft.com`, `fp=chrome`).
  - `R3`: VLESS + `xhttp` + Reality on `:8443` (`path=/nd-xhttp`).
- **Hardening:** BBR congestion control, TCPMSS clamping, systemd `Restart=always`, `ufw`, `fail2ban`, `unattended-upgrades`.

---

## 4. Critical Bugs Fixed (Do Not Regress!)

These were caught and verified on the user's physical Android phone (`192.168.1.67:40445`):

1. **Tunnel Restart Loop (`NeverdarkVpnService.kt` lines 452 & 484):**
   - *Cause:* `Transportmanager.notifyNetworkChange()` returns `"CONNECTED"` on success, but `NeverdarkVpnService.kt` checked `if (state != "PROTECTED") startTunnelInternal()`. Every `NetworkCallback.onAvailable` and watchdog recovery tore down and rebuilt the entire VPN.
   - *Fix:* Check `state != "CONNECTED" && state != "PROTECTED"`.

2. **IPv6 `ERR_CONNECTION_CLOSED` on Cloudflare / Dual-Stack Sites (`NeverdarkVpnService.kt` lines 277–286):**
   - *Cause:* Setting `.addAddress("fd00:8::2", 128)` + `.addRoute("::", 0)` told Android/Chrome the VPN supported IPv6. `tun2socks` accepted IPv6 TCP SYNs locally, and Xray's `blackhole` immediately closed them — causing Chrome to show `ERR_CONNECTION_CLOSED` on `speed.cloudflare.com` and `ifconfig.co` instead of falling back to IPv4.
   - *Fix:* Removed `fd00:8::2` and `::/0` from `VpnService.Builder` (IPv4-only TUN: `10.8.0.2/32`, `0.0.0.0/0`), while keeping `ip: ["::/0"] -> block` in `uri_parser.go` as defense-in-depth.

3. **Egress Check Showing Local ISP IP Instead of VPN IP (`NeverdarkVpnService.kt` line 403):**
   - *Cause:* `builder.addDisallowedApplication(packageName)` bypasses the app's own process from the TUN, so `URL(EGRESS_CHECK_URL).openConnection()` bypassed the VPN and showed the user's Russian ISP IP (`95.25.189.232 · 1ms`).
   - *Fix:* Route `verifyEgressOnce()` through `java.net.Proxy(Proxy.Type.SOCKS, InetSocketAddress("127.0.0.1", 10808))`, so it now accurately verifies `SG · 153.79.248.191`.

4. **Route Hunter Picking `R3` (`xhttp`) Over `R1` (`tcp+vision`) (`hunter.go` line 215):**
   - *Cause:* `defaultTCPProbe` only times TCP SYN/ACK, so if `:8443` had a lower TCP SYN time than `:443`, `R3` (`xhttp`) beat `R1` (`tcp+vision`).
   - *Fix:* Added `+200.0` score bonus for `candidate.Network == "tcp"` (`R1`) when reachable.

5. **Watchdog & MTU Tuning (`NeverdarkVpnService.kt` lines 44–45, 407–408, 441):**
   - Increased `TUN_MTU` from `1280` -> `1380`, `WATCHDOG_INTERVAL_SEC` from `8L` -> `20L`, HTTP timeouts from `3000ms` -> `6000ms`, and `watchdogMisses` threshold from `2` -> `3`.

6. **Ghost Split (`NeverdarkVpnService.kt`):**
   - Bypasses Russian banking/gov/maps/taxi packages (`ru.rostel` / Gosuslugi verified opening with zero VPN warning).

---

## 5. Exact Build, Test, Deploy & ADB Runbook

### A. Backend (`D:\OTSI-Workspace\NEVERDARK\backend`)
```powershell
$env:GOPATH="D:\DevTools\gopath"; $env:GOCACHE="D:\DevTools\gocache"; $env:PATH="D:\DevTools\go\bin;" + $env:PATH
Set-Location "D:\OTSI-Workspace\NEVERDARK\backend"
go test -v ./...
$env:GOOS="linux"; $env:GOARCH="amd64"; $env:CGO_ENABLED="0"
go build -trimpath -ldflags="-s -w" -o neverdark-backend-linux .

# Always run scp -O separately from ssh:
scp -O -i "C:\Users\Oruaroghene\.ssh\otsi-pms" -P 21098 -o BatchMode=yes neverdark-backend-linux sfbhenfezi@66.29.148.78:/home/sfbhenfezi/otsi-vpn/neverdark-backend.new
ssh -i "C:\Users\Oruaroghene\.ssh\otsi-pms" -p 21098 -o BatchMode=yes sfbhenfezi@66.29.148.78 "chmod +x /home/sfbhenfezi/otsi-vpn/neverdark-backend.new && mv /home/sfbhenfezi/otsi-vpn/neverdark-backend.new /home/sfbhenfezi/otsi-vpn/neverdark-backend && pkill -f '/home/sfbhenfezi/otsi-vpn/neverdark-backend' || true; mkdir -p /home/sfbhenfezi/otsi-vpn/tmp && touch /home/sfbhenfezi/otsi-vpn/tmp/restart.txt"
curl.exe -s https://api.otsi.cc/health
```

### B. Transport Manager AAR (`D:\OTSI-Workspace\NEVERDARK\transport-manager`)
```powershell
$env:GOPATH="D:\DevTools\gopath"; $env:GOCACHE="D:\DevTools\gocache"
$env:ANDROID_HOME="D:\OTSI-Workspace\VPN-Project\_toolchains\android-sdk"
$env:ANDROID_NDK_HOME="D:\OTSI-Workspace\VPN-Project\_toolchains\android-sdk\ndk\28.2.13676358"
$env:PATH="D:\DevTools\go\bin;D:\DevTools\gopath\bin;" + $env:PATH
Set-Location "D:\OTSI-Workspace\NEVERDARK\transport-manager"
go test -v ./...
gomobile bind -target="android/arm64,android/arm" -androidapi 23 -trimpath -ldflags="-s -w" -o D:\OTSI-Workspace\NEVERDARK\app\android\app\libs\transport_manager.aar .
```

### C. Flutter App & Release Upload (`D:\OTSI-Workspace\NEVERDARK\app`)
```powershell
$env:PUB_CACHE="D:\DevTools\pub_cache"
$env:ANDROID_HOME="D:\OTSI-Workspace\VPN-Project\_toolchains\android-sdk"
$env:GRADLE_USER_HOME="D:\DevTools\gradle_home"
$env:PATH="D:\DevTools\flutter\bin;" + $env:PATH
Set-Location "D:\OTSI-Workspace\NEVERDARK\app"
flutter analyze --no-pub --no-fatal-infos
flutter test --no-pub test\widget_test.dart
flutter build apk --release --dart-define=CONTROL_PLANE_URL=https://api.otsi.cc --dart-define=ENV=prod
Copy-Item -Force "build\app\outputs\flutter-apk\app-release.apk" "D:\OTSI-Workspace\NEVERDARK\releases\neverdark-vpn\app-release.apk"

scp -O -i "C:\Users\Oruaroghene\.ssh\otsi-pms" -P 21098 -o BatchMode=yes D:\OTSI-Workspace\NEVERDARK\releases\neverdark-vpn\app-release.apk sfbhenfezi@66.29.148.78:/home/sfbhenfezi/otsi.cc/OTSi-PMS/public/downloads/neverdark-vpn/neverdark-vpn-release.apk
curl.exe -sI https://otsi.cc/downloads/neverdark-vpn/neverdark-vpn-release.apk
```

### D. Wireless ADB Testing (`192.168.1.67:40445`)
- Always prefix each command with `adb connect` (daemon can reset between tool calls) and never run two `adb` commands in parallel.
- Do not use PowerShell `>` with `adb exec-out screencap -p` (PowerShell encodes as UTF-16LE and corrupts PNGs); use `adb shell screencap -p /sdcard/s.png` + `adb pull /sdcard/s.png`.
```powershell
$adb = "D:\OTSI-Workspace\VPN-Project\_toolchains\android-sdk\platform-tools\adb.exe"
& $adb connect 192.168.1.67:40445
& $adb -s 192.168.1.67:40445 install -r D:\OTSI-Workspace\NEVERDARK\releases\neverdark-vpn\app-release.apk
```

---

## 6. Remaining Work Playbook (Priority Order)

### P0: Provision & Harden Gateway #2 (Europe — Required Before Paid Launch)
- **Context:** Oracle Cloud signup failed due to missing SMS verification. User started switching to AWS (`signin.aws.amazon.com`), or can use Hetzner/Vultr/Spaceship EU.
- **Recommended AWS Option:** **Lightsail (\$5/mo, 2 TB outbound)** in Frankfurt (`eu-central-1`), London (`eu-west-2`), or Stockholm (`eu-north-1`) over EC2 Free Tier (only 100 GB/mo free outbound, then \$0.09/GB).
- **Steps once EU Ubuntu 24.04 VPS is created:**
  1. Open inbound TCP `:443`, `:8443`, and SSH port in security group/firewall.
  2. Install Xray-core with **R1** (VLESS + `xtls-rprx-vision` + Reality on `:443`) and **R3** (VLESS + `xhttp` + Reality on `:8443`).
  3. Apply hardening: BBR (`net.core.default_qdisc=fq`, `net.ipv4.tcp_congestion_control=bbr`), TCPMSS clamping, systemd `Restart=always`, `ufw`, `fail2ban`, `unattended-upgrades`.
  4. Register both rungs in `api.otsi.cc` (`/admin` -> Servers & Nodes) with matching `countryCode` (e.g. `DE` or `UK` or `SE`).
  5. Test country switching & automatic failover on the phone (`2.0.0+29`).

### P1: End-to-End Payment & Activation Smoke Test
- Test creating an account -> selecting a plan -> creating an order (USDT/SBP/NGN) -> marking paid in `/admin` (or verifying tx) -> confirming plan extension and node access on `2.0.0+29`.

### P2: Multi-Device Soak Matrix
- Run 24–72h soak tests across multiple Android devices, Wi-Fi <-> Mobile handoffs, captive portals (testing **Resume VPN** notification button), and Always-on VPN + Battery Exemption settings.

### P3: Residential / ISP-IP Streaming Exits (Optional)
- Only needed if marketing Netflix/streaming unblocking; attach static residential/ISP-IP exit proxies as outbound routes for streaming domains.

---

## 7. Security & Operational Rules
- **Never print or commit secrets** (`ADMIN_SECRET`, keystore passwords, SSH private keys, `neverdark.env`).
- **Always upload every new release APK** to `https://otsi.cc/downloads/neverdark-vpn/neverdark-vpn-release.apk` and verify `HTTP/1.1 200 OK` + `content-length`.
- **Keep `network_security_config.xml` SPKI pins updated** if `api.otsi.cc` TLS leaf/intermediate certs rotate.

---

## 8. Changes on 2026-12-03 (Claude Code session)

Live on `api.otsi.cc` and otsi.cc. Backups on the server: `otsi-vpn/neverdark-backend.bak-20261203`,
`private_vpn/neverdark.env.bak-20261203`, `private_vpn/neverdark-data/payments.json.bak-20261203`,
`downloads/neverdark-vpn/neverdark-vpn-release-2.0.0-29.apk.bak`. Local copies of the pre-change sources:
`D:\OTSI-Workspace\_tmp\neverdark-backup-20261203` (this folder has no git).

**Backend**
- `clientip.go`: `clientIP(r)` trusts `X-Forwarded-For` only from the local proxy and takes the rightmost entry.
  Used by the admin lockout (`PayRoleAuth`, `PaySecretAuth`), gift-code limiter and `/v1/egress`.
  Fixes the lockout bypass by rotating a fake `X-Forwarded-For`. Verified live: a faked header is ignored.
- Trial farming: one free trial per device ID (`TrialDevices` in the store, backfilled from existing accounts)
  and at most 3 trials per IP per 24 h (`trialsPerIPPerDay`, in memory). Over the limit an account is created
  with plan `NONE` and 0 days. Verified live: the second registration from the same device got `NONE`.
- `usdt_details.go`: USDT networks are offered and accepted only with real, well-formed details. The old
  placeholders (`123456789`, `T9yD14Nj9j7xAB4dbGeiX9h8unkKHxuWwb`) are refused. `/v2/payment-card` now returns
  `networks: {usdt: [...]}`. Live: Bybit UID `537366445` is set in `neverdark.env`.
  **TRC20 was removed completely in 2.0.0+33** (the owner has no TRC20 wallet): see below.
- `/v1/egress` also returns `countryName` and `city` from the node list.
- `release_info.go`: the APK version and versioned download link shown on the landing page. **Bump it with every
  APK upload.**
- Tests: 29/29 (`trial_ip_test.go`, `usdt_details_test.go` added).

**Env reload gotcha:** `app.cjs` (Node, `lsnode`) loads `~/private_vpn/neverdark.env` once at start and spawns the
Go binary. `pkill` of the binary alone keeps the OLD env. After changing env, also
`pkill -f 'lsnode:/home/sfbhenfezi/otsi-vpn/'`; LiteSpeed restarts it on the next request.

**App 2.0.0+31**
- "Recovering in Automatic" stuck state fixed: `markConnectedIfEngineProtected()` leaves VERIFYING/RECONNECTING
  once the engine reports the tunnel protected (after a handoff/watchdog probe or a failed egress check).
  The headline names the real country, and the label shows RECONNECTING instead of COUNTRY CONFIRMED.
- Connected country shown: a green "🇸🇬 Connected to Singapore" badge, "Automatic · Singapore" in the country box,
  and the notification reads "Protected · Singapore · IP".
- The VPN no longer captures LAN ranges (10/8, 172.16/12, 192.168/16, multicast): `PUBLIC_IPV4_ROUTES` replaces
  `0.0.0.0/0`. Wireless ADB, printers and casting keep working while connected. Verified on the TECNO CAMON 19.
- The pay sheet shows only the USDT networks the server lists.
- `appendLog` also writes to logcat (`adb logcat -s NeverdarkVpnService`).

**App 2.0.0+32**
- Egress probe: 15 s connect/read timeout (was 6 s), a fresh connection each time, one retry before a watchdog miss.
  Cause measured through the phone's SOCKS port (`adb forward tcp:18808 tcp:10808`, then
  `curl --socks5-hostname`): a new TLS handshake through sg-01 from a Russian ISP takes 1–11 s. A 6 s limit called a
  slow tunnel "down". Verified: no probe failures over several minutes on the TECNO.
- Weather tab rebuilt. The old rows pinged anycast DNS IPs (8.8.8.8, 1.1.1.1 …) labelled "New York", "São Paulo" etc.
  They measured a nearby PoP, not those countries or our servers, so it was misleading. Now each real server from
  `/v1/nodes` gets a TCP connect test per route (R1/R3), done directly from the phone (the app is outside the VPN),
  showing Reachable / Partly reachable / Not reachable, plus a CONNECTED badge and a "Your internet" row. Without a plan it
  falls back to public `/v1/servers` (names only, "Not tested").
- Backend `/v1/servers` no longer returns the hard-coded `services` block (youtube/whatsapp/bybit "ok", netflix
  "degraded"); nothing measured it. Node `status`/`latencyMs` are still admin-typed values, not measurements.

**Network finding (2026-12-03, owner's home Wi-Fi, Russia):** connections to sg-01 (153.79.248.191) "open" in 1–2 ms
from the PC and 15–28 ms in the Go hunter, against a real ~200 ms RTT from the US server. Something in the ISP path
answers the TCP handshake (DPI/TSPU-like). On the phone, R1 :443 then failed the Weather test while R3 :8443 answered
in 236 ms. The hunter chose R3 that session. Consequences: (1) `defaultTCPProbe` latency is fooled by in-path
handshakes, and the +200 R1 bonus can favour a route that DPI degrades; the hunter should time a real round trip
through Xray (e.g. a TLS/HTTP request) instead. (2) Gateway #2 in the EU and an alternative R1 port/SNI are worth
testing against this.

**App 2.0.0+33 + backend (route hunter, TRC20 removed)**
- Root cause of "connected but nothing loads": the engine's start/handoff check (`probeSocks5Route`) only read the
  SOCKS reply, and Xray's SOCKS inbound answers "succeeded" before its outbound reaches the exit server. A dead route
  passed. Now the check does TLS + `GET /cdn-cgi/trace` to 1.1.1.1 through the tunnel and needs an HTTP reply.
- `StartTunnel` now brings routes up in the hunter's order (`TryOrder`, max 4) and keeps the first that carries
  real traffic; a route that fails inside the tunnel is cooled down 2/4/8/16 min (`recordTunnelFailure`) and an
  outside probe passing again does not clear that. tun2socks starts once; only Xray is swapped between tries.
- Outside probe (`hunter_probe.go`, `defaultRouteProbe`): protected dial, uTLS Chrome handshake with the route's SNI
  (`ParsedEndpoint.SNI`, from `sni=`/`peer=`), then an 18 KB padded request that must get an HTTP reply (catches
  faked TCP handshakes and the 16 KB freeze). Non-TLS routes keep the TCP probe. Hunt window 9 s.
- `Status()` no longer waits on the engine lock (`stateMu` holds the reported state), so the screen never freezes
  while routes are tried.
- Measured 2026-12-03 from the owner's Wi-Fi (PC): TCP-only probe 2–5 ms (fake), real TLS 1.2–2 s; through Xray
  end to end R1 ~2.0 s, R3 2.5–7 s, both carry 200 KB without a freeze. Phone (TECNO): connected on R1, check 1090 ms,
  Singapore confirmed.
- Tests: transport-manager 16/16 (fake TCP answer, frozen flow, fake SOCKS success, try order, tunnel penalty).
- TRC20 removed: backend accepts only `bybit_uid` (`trc20` -> 400 bad network), stored `trc20_address` is deleted
  on start and ignored, TronScan link and hash-claim logic gone, `/v1/payments/direct-crypto` no longer returns a
  TRC20 address (`USDT_TRC20_ADDRESS` in the env is ignored). App pay sheet, how-to guide (EN/RU/FA/AR) and the old
  checkout screen show Bybit UID only. Landing page: "USDT (Bybit UID)" everywhere, and its checkout now sends
  `bybit_uid` (it used to send `trc20`/`bep20`, which the server refused) and shows the real amount and pay-to
  details instead of raw JSON.

**R4 via Cloudflare + App 2.0.0+34 (2026-12-03)**
- sg-01 access: Spaceship VPS `ubuntu-1vcpu-amd-2gb-sg-bsrak`, root, port 22022, key
  `D:\OTSI-Workspace\NEVERDARK\secrets\sg-01-ops` (added by the owner via Spaceship's browser command line).
  ⚠️ The VPS is a **TRIAL**: plan Standard 1, $4.90/month, renews **Dec 9, 2026**, auto-renew on.
- R4 = VLESS + xhttp + TLS through a Cloudflare Tunnel: `edge-sg1.otsi.cc:443` -> tunnel `neverdark-r4`
  (id 6d8891a3-dd10-48b4-8914-9b4f5ec7164a) -> cloudflared on sg-01 (`/etc/cloudflared/config.yml`, systemd
  `cloudflared`) -> Xray inbound `r4-cdn` on **127.0.0.1:10080** only (path in `/root/.nd-r4-path`). Xray config
  backups: `/usr/local/etc/xray/config.json.bak-20261203`, `.bak-r4ws`.
- NEVERDARK has its own Cloudflare login: `NEVERDARK\secrets\cf-home\.cloudflared\cert.pem` (+ tunnel
  credentials `neverdark-r4.json`). The VIE tunnel/login is separate and untouched.
- R4 was added as the 3rd line of the SG node URI via `/v1/admin/nodes`. Measured from the owner's Wi-Fi:
  end-to-end tunnel check 2.5–3.1 s (PC); phone TCP to R4 74 ms (Cloudflare edge).
- App 34: route names come from the link label (`-R4`) in Weather and the engine status (`rungOf`), the Weather
  row wraps, and Weather reloads `/v1/nodes` on each check.
- Xray warns that `www.microsoft.com` as the Reality target and Reality on a non-443 port raise block risk;
  consider another target for R1/R3 later.

**R5 via Cloudflare Workers (2026-12-04)**
- R5 = VLESS + WebSocket + TLS to a Cloudflare Worker `edge-r5.amber-field-31402.workers.dev` on a **separate free
  Cloudflare account** (otsirev@gmail.com, no domains) so a shutdown cannot touch otsi.cc or R4. Login for wrangler:
  `NEVERDARK\secrets\cf-r5` (set XDG_CONFIG_HOME there). UUID / path / relay host: `NEVERDARK\secrets\r5.env`
  (stored as Worker secrets). Code: `NEVERDARK\edge-worker` (`npm test`, `npx wrangler deploy`).
- The Worker connects to sites directly; sites hosted on Cloudflare (Workers cannot reach them) go through a relay
  on sg-01: Xray `dokodemo-door` inbounds `relay-tls` :2096 (SNI sniff -> :443) and `relay-http` :2095 (Host
  sniff -> :80), private IPs/localhost blocked. ufw opens 2095/2096 only to Cloudflare's published ranges plus
  104.28.0.0/16 (the Worker's actual egress, seen with tcpdump). Xray backup: `config.json.bak-r5`.
- DNS (UDP 53) is answered by the Worker over DoH; other UDP cannot leave a Worker (apps fall back to TCP).
  An HTTPS request to a bare Cloudflare IP (no SNI) cannot use the relay.
- Measured from the PC: google 1.0 s, github/instagram 1.6 s, youtube 2.2 s, Cloudflare-hosted sites 2.4–2.8 s
  (discord once 18 s), DNS 0.8 s, 10 MB download 5–7.7 Mbit/s. Exit IP = Cloudflare; Cloudflare-hosted sites see SG.
- Risk: Cloudflare's terms forbid using Workers as a general proxy; the account can be suspended. Free plan:
  100,000 requests/day.
- Added as the 4th line of the SG node (`NEVERDARK-CF-R5`) via `/v1/admin/nodes`.
- Phone (TECNO, app 34, owner's Wi-Fi, 2026-12-04): Weather R1 232 / R3 244 / R4 136 / R5 139 ms. Connect chose
  **R5** (check 930 ms, exit 104.28.164.198 = Cloudflare, geolocates to Sweden; from the PC the exit showed as US).
  R5's exit country is Cloudflare's choice and can change; sites see a Cloudflare address.

**Open**
- Measure real throughput on R1 vs R3 on the phone over a day; Gateway #2 (EU). Test data left live: device `audit_trial_20261203` (2 accounts),
  1 voided USDT order `NV-9326`.
- Users who see "App not installed": an older build with a different signing key is installed. Copy the
  Account Key, uninstall, then install. Release key: CN=NEVERDARK, O=OTSI LTD, SHA-256 7F:FB:B6:5D…54:C7.

---

## 9. VPN Recovery & Baseline Verification (2026-12-17)

### Incident Diagnosis (Why Connect Failed Across Automatic, London, and Sweden)
- **Root cause:** On `TECNO_CI6n` (`192.168.1.64:41889`, installed `2.0.0+4071`), Android User `10` (`NEVERDARK`, `u10_a263`, PID `4989`) had an orphaned `NeverdarkVpnService` running in the background for ~16h37m (left connected during the 2026-12-16 User 10 test) and holding loopback port `127.0.0.1:10808` (`socks-in`).
- Because Android shares the `127.0.0.1` loopback namespace across Android user profiles, every Connect attempt on primary User `0` (`Awore`, `u0_a263`, PID `32543`) failed immediately inside `Transportmanager.startTunnel` -> `startXray` with:
  `xray start error: app/proxyman/inbound: failed to listen TCP on 10808 > ... listen tcp 127.0.0.1:10808: bind: address already in use`.
- **Secondary app UX gap:** When `StartTunnel` throws before `tun2socks` starts, `NeverdarkVpnService.kt` calls `stopTunnelLocked()`, resetting `connectionPhase` to `DISCONNECTED` while keeping `lastServiceError`. `app/lib/ui/app.dart` shows `"Fix connection"` (`_lastError.isNotEmpty`) alongside `"Not connected / Tap to connect"` without displaying `_lastError` (which is only shown when `_nativeState == 'DEGRADED'`).
- **Gateway & backend verification (no payment regression found):**
  - `api.otsi.cc` (`server27.shared.spaceship.host`) is healthy (`2026-12-17T10:14Z`), serving 2 `Working` gateways (`gb-01` London, `se-02` Stockholm).
  - London `gb-01` (`178.128.41.48`): NEXUS owns `:443` (TCP+UDP), `neverdark-backend` lab listens on `:18080`, and `xray` owns `:4433` (`r1-reality`), `:8443` (`r3-xhttp`), `:2053` (`lon1-ws-tls`), `:2083` (`lon1-xhttp-tls`, TLS cert `CN=lon1.otsi.cc`).
  - Stockholm `se-02` (`51.20.41.32`): `xray` owns `:443` (`r1-reality`) and `:8443` (`r3-xhttp`).
  - `git merge-base HEAD origin/main` is `833d362`; `origin/main` (`e28ac22`) diverged before `menu-tree` and NEXUS Packages 0–14 (`863215f`), so local work is preserved intact.

### Live Physical Phone Verification (`TECNO_CI6n`, User `0`, `2.0.0+4071`) — Verified Baseline (`2026-12-18`)
- Cleared the orphaned User `10` process (`am force-stop --user 10 com.otsi.neverdark.neverdark_vpn`, freeing `127.0.0.1:10808` without uninstalling or clearing app data/registration).
- **Mandatory VPN Acceptance Test Matrix:**
  - **Automatic connection:** **PASS** — `Connected · Xray`, `Connected to Sweden · Stockholm` (`Best available`, `nd_after4.png` on `2026-12-18`; earlier `acc_auto_conn.png` connected to `United Kingdom · London`).
  - **London connection + egress:** **PASS** — `NEVERDARK-LON-R5` (`lon1.otsi.cc:2053`, `567ms`), `Connected to United Kingdom · London`, `https://api.otsi.cc/v1/egress` -> `178.128.41.48` (`London`, `GB`).
  - **Sweden connection + egress:** **PASS** — `Connected to Sweden · Stockholm`, `https://api.otsi.cc/v1/egress` -> `51.20.41.32` (`Stockholm`, `SE`, verified `2026-12-17` & `2026-12-18` `nd_auto_egress2.png`).
  - **Sweden -> London & London -> Sweden switching while connected:** **PASS** — live route switches verified against `178.128.41.48` and `51.20.41.32` (`2026-12-17`).
  - **Disconnect & Reconnect:** **PASS** — disconnected to `Not connected` (egress returned local ISP `95.25.182.248`), then reconnected cleanly on `2026-12-18` (`192.168.1.64:37653`) to `Connected to Sweden · Stockholm`.
  - **Screen locked & Extended connection:** **PASS** — stayed connected continuously for 5.5+ minutes (`20:25:44` -> `20:31:17+`), including 35s+ with keyguard locked (`showing=true`, `mIsShowing=true`); `NeverdarkVpnService` watchdog ran cleanly every 15s (`protect -> true`), `tun1` stayed active, and post-lock `api.otsi.cc:443` tunneled via `51.20.41.32:443`.
  - **DNS resolution & Internet browsing:** **PASS** — `dumpsys connectivity` confirmed `tun1` owns `DnsAddresses: [/1.1.1.1,/9.9.9.9]` (`ValidatedPrivateDnsAddresses`) and `::/0 unreachable`; `GoLog` showed `chrome.cloudflare-dns.com:443` and `example.com` tunneling via `51.20.41.32:443`, and `https://example.com` loaded in Chrome (`nd_browse.png`).
  - **Payment providers disabled:** **PASS** — `GET https://api.otsi.cc/v3/checkout/catalog` returned `"enabledMethods":[],"sandbox":false` while VPN operated normally.
  - **Wi-Fi / mobile transition:** **BLOCKED / COULD NOT RUN** — SIM 1 (`MTS RUS`, `subId=2`) has `mDataRegState=1(OUT_OF_SERVICE)` and `mDataConnectionState=-1` (SIM 2 `POWER_OFF`), and toggling Wi-Fi off over Wireless ADB drops ADB without a data-capable USB cable.
- **Additional User 0 Account Observation (`2026-12-18`):** User 0's Settings -> Account screen shows `Trial · 0 days left · ends 12/17` (`Devices 1 of 0`), whereas `CKZU` in live `state.json` has `planCode: ""` and `expiresAt: 2027-01-17T11:50:26Z` (to be audited after protected baseline commit).

### Protected Working Baseline & Rollback (`2026-12-18`)
- **Versions recorded:** Installed Android client `2.0.0+4071` (`pubspec.yaml` on `muse/menu-tree` = `2.0.0+55`); live control plane `https://api.otsi.cc` (`{"ok":true,"service":"neverdark-control-plane"}`).
- **Minimal app error-surfacing fix (`app/lib/ui/app.dart` + `app/test/vpn_status_test.dart`):** Surfaced `_lastError` on Home for `FAILED` / `ERROR` / `PERMISSION_REQUIRED` / `DISCONNECTED + lastError` and cleared `_connecting` on terminal failures (fixes silent `"Not connected"` masking startup errors).
- **Automated checks (all passing `2026-12-18`):**
  - `backend/`: `go test -count=1 ./...` **PASS** (`4.829s`).
  - `transport-manager/`: `go test -count=1 ./...` **PASS** (`transport-manager` + 9 `nexus/*` packages, `1m23s`).
  - `app/`: `flutter test --no-pub` **PASS** (`31/31` tests, including `vpn_status_test.dart`).
  - `app/`: `flutter analyze --no-pub --no-fatal-infos` — `0` errors (`5` warnings, `13` SDK deprecation infos).
- **Rollback baseline:**
  - Branch `muse/menu-tree` (`538e391`, tag `neverdark-vpn-verified-baseline`), Phase 0 ZIP snapshot `neverdark-payments-phase0-snapshot.zip` (`SHA256: BDACE4B3A9E34E7B40BF037F2AD8922A1CDD1C485A2B4443CAE29F91B370ED89`), and `api.otsi.cc` backups `neverdark.env.bak-20261216T161948Z` & `neverdark-backend.bak-20261216T161948Z`.
  - No production binary, gateway config, or installed APK was modified during VPN recovery.

---

## 10. Payment System End-to-End Integration & Audit (`2026-12-18`)

- **Consolidated `origin/main` Blueprint v1.2 + Bybit modules onto `muse/menu-tree`:**
  - Ported `backend/pay_blueprint.go`, `backend/pay_blueprint_test.go`, `backend/pay_blueprint_wiring_test.go`, `backend/bybit_client.go`, `backend/bybit_flow.go`, `backend/bybit_flow_test.go`, `deploy/` scripts, and `reports/PAYMENTS_BLUEPRINT_BUILD.md` without overwriting local NEXUS or `menu-tree` work.
  - Wired [backend/main.go](backend/main.go) (`globalBybit`, `globalBP`, `RunScheduler`) and [backend/server.go](backend/server.go) (`bpSvc`, `s.registerBlueprintPayments(mux)`), keeping all payment flags (`PAYMENTS_V2_ENABLED`, `BYBIT_ENABLED`, `LAVA_ENABLED`, `CRYPTOBOT_ENABLED`, `NGN_PROVIDER_ENABLED`) default OFF and Telegram Stars paused (`botPaymentsEnabled() == false`).
- **Completed blueprint wiring & safety gaps:**
  - **§4.3 plan change & downgrade grandfathering (`backend/store.go`, `backend/pay_orders.go`, `backend/pay_blueprint.go`):** `Server.bpManualActivate` (triggered only by explicit owner approval `/admin/orders/{id}/accept` or Telegram `/done`) now calls `Store.ApplyPlanGrant` (same-plan renewal, active upgrade/downgrade §4.3 RUB-value conversion rounded to UTC minute, `GrandfatherUntil` preserving existing devices through old expiry while blocking new excess devices immediately and keeping earliest devices at expiry) + `PayService.RecordBlueprintSale`, returning saved `bpGrantResult` idempotently across retries and restarts.
  - **Crash-safe JSON atomic writes with pre-mutation `.bak` (`backend/checkout_orders.go`, `backend/store.go`, `backend/pay_blueprint.go`):** Added `writeFileAtomicWithBackup` (`0600` `.bak` + `fsync` + same-dir temp + `fsync` + atomic rename) for both `state.json` and `pay_blueprint.json`.
  - **Telegram bot blueprint commands (`backend/telegram_bot_safe.go`):** Wired `/link`, `/pair`, `/buy`, `/plans`, `/orders`, `/tx`, `/pending`, `/done`, `/refund`, `/reply`, `pay:*` inline callbacks, and `/bybitcheck` behind `PAYMENTS_V2_ENABLED` with owner-only authorization and Account Key redaction.
  - **Flutter client blueprint wiring (`app/lib/domain/pay_models.dart`, `app/lib/data/pay_api.dart`, `app/lib/features/pay/pay_controller.dart`, `app/lib/features/pay/checkout_plan_screen.dart`):** Added `/v1/catalog`, `/v1/orders`, `/v1/orders/{id}`, `/cancel`, `/crypto-claim`, `/v1/link/code`, provider method chips, URL checkout polling, Bybit txid input, and Telegram link-code card with automatic fallback to v2/v1 when `payments_v2_enabled=false`.
- **Requirements Matrix & London `gb-01` Migration Plan:** Documented in [reports/PAYMENTS_AUDIT_AND_MIGRATION.md](reports/PAYMENTS_AUDIT_AND_MIGRATION.md).
- **Verification Results (`2026-12-18`, all executed after final edits):**
  - `backend/`: `go vet ./...`, `go build ./...`, `go test -count=1 ./...` — **PASS** (`4.863s`, including `TestEndToEndUpgradeDowngradeGrandfatherAndBackups`, `TestEndToEndConcurrentAcceptAndAccounts`, `TestEndToEndTelegramBotBlueprintFlowAndOwnerDone`, `TestBlueprint*`, `TestSafeTelegramBot`, `TestStarsTestBotManualFlow`).
  - `transport-manager/`: `go test -count=1 ./...` — **PASS** (`transport-manager` + all 9 `nexus/*` packages).
  - `app/`: `flutter analyze --no-pub --no-fatal-infos` (`0` errors) and `flutter test --no-pub` — **PASS** (`34/34` tests passing, including `pay_blueprint_flow_test.dart` and `vpn_status_test.dart`).
- **Open Gates (Awaiting Owner Authorization):**
  1. Deploying updated backend to `api.otsi.cc` (flags stay OFF initially until explicitly flipped) or migrating to London `gb-01` (`127.0.0.1:18081`) per [reports/PAYMENTS_AUDIT_AND_MIGRATION.md](reports/PAYMENTS_AUDIT_AND_MIGRATION.md).
  2. Supplying live provider credentials (`LAVA_*`, `BYBIT_*`, `CRYPTOBOT_*`, `NGN_PROVIDER_*`) and `PAY_PRICE_<CUR>_<DEVICES>` values when ready to activate any provider.
  3. Authorizing automatic grants (`§9.5`) and unpausing Telegram Stars (`§19`) if desired later.
  4. Pushing branch `muse/menu-tree` to GitHub (`538e391` VPN baseline + payment integration commits).

---

## 11. App Payment Audit Fixes & Production/Standby Deploy (`2026-12-23`)

- **Live deployment (`2026-12-18`):** Backed up `api.otsi.cc` (`/home/sfbhenfezi/otsi-vpn/backups/20261218T180933Z-9f81423`) and deployed `neverdark-backend` (`sha256: c4ed0d17375566946d84d358fcb431b8c6bebbe41d9dc2aafd3c140d6a9374d6` initially; `ed66796ef423c90abb5374b7b150ee79af4751c61c12527a71cbbd13ba6ba191` staged with `LISTEN_ADDR` on London `gb-01` `/opt/neverdark-cp/neverdark-backend` alongside `1G` `/swapfile`, `neverdark-cp` user, and off-host tarball `945ea6dd7a31dd6b67ab380b5efa495b7317b3844f8228c2b467c12e2eb50dde`). `https://api.otsi.cc/health`, `/v1/servers`, `/v1/catalog`, and `/v3/checkout/catalog` remain healthy (`enabledMethods: []`, `payments_v2_enabled: false`, `stars.enabled: false`).
- **App payment audit fixes (`2026-12-23`):**
  - **[app/lib/features/pay/checkout_plan_screen.dart](app/lib/features/pay/checkout_plan_screen.dart):** Removed fake currency fallback prices (`$149.99`, `₦149.99`, `0.01 USDT` derived from RUB minor units) so unavailable currencies render `Unavailable` and disable payment creation; read formatted tier prices from `/v1/catalog` (`BlueprintCatalog`); hid `6m`/`12m` period selector in Blueprint mode (fixed 30-day catalog) and replaced invalid `6m` with `3m` (`payPlanDays` compatible) in legacy mode; removed dead `/v1/payments/checkout` HTML fallback path; synchronized `_payStep` on mount/update/resume and added `"Choose another plan"` (`newPlanAfterOrderBtn`).
  - **[app/lib/features/pay/pay_controller.dart](app/lib/features/pay/pay_controller.dart):** Added deduplicated `onOrderActivated` callback (`_notifyIfActivated`), `clearCompletedOrder()`, stable per-selection `Idempotency-Key` across failed/retried order creation attempts (`_idemKeyFor`), and restored-order sync hooks.
  - **[app/lib/services/control_plane_client.dart](app/lib/services/control_plane_client.dart):** `_request()` now rejects non-empty non-JSON `200 OK` HTML responses (`_ok: false`).
  - **[app/lib/ui/app.dart](app/lib/ui/app.dart):** Wired `_payCtrl.onOrderActivated` to `_syncAccountFromBackend`, fixed `_accountPlanName` for expired / `NONE` / `GIFT` / paid accounts, and fixed Trial device cap display (`1 of 1` instead of `1 of 0` when `paidDeviceLimit == 0` on `TRIAL`).
  - **[backend/main.go](backend/main.go):** Added optional `LISTEN_ADDR` env override (defaults preserved as `:<port>` / `127.0.0.1:<port>` in sandbox).
- **Verification after final edits (`2026-12-23`):**
  - `backend/`: `go test -count=1 ./...` — **PASS** (`9.149s`).
  - `app/`: `flutter test --no-pub` — **PASS** (`37/37` tests passing, including new tests in [app/test/pay_blueprint_flow_test.dart](app/test/pay_blueprint_flow_test.dart)); `flutter analyze --no-pub --no-fatal-infos` — `0` errors (`19` pre-existing warnings/SDK infos).
- **Open for device testing:** TECNO wireless ADB (`192.168.1.64:46075`, `_adb-tls-connect._tcp`) failed TLS handshake with `SSLV3_ALERT_CERTIFICATE_UNKNOWN`; needs one-time `Pair device with pairing code` on the TECNO (or a data USB cable) to install/test an updated release APK live.

---

## 12. Repository-Centred Workflow, Milestones 001–008 & Release `2.0.0+4073` (`2026-12-26`)

### Governance & Controlled-Document Rules (Mandatory)
- **Protocol:** Read [AI_DEVELOPER_PROTOCOL.md](AI_DEVELOPER_PROTOCOL.md) completely before starting any work. GitHub (`https://github.com/ckgefane-blip/neverdark`) is the single authoritative source of truth. After every completed engineering work unit: verify -> update this existing `HANDOVER.md` -> commit -> push -> verify on GitHub -> report SHA.
- **Branch:** `payment-implementation-001` (branched from `muse/menu-tree` at `8f995e9ecb89d79ef4b9ff5b90da2b5d6a20e50c`). Do **not** modify `main` (`e28ac22023de0d995418d4301dcca151f94cc8b9`) without explicit owner approval.
- **Protected controlled documents (do NOT edit without owner approval):** `STATUS.md`, `CLAUDE_BRIEF.md`, `reports/PAYMENTS_AUDIT_AND_MIGRATION.md`, `reports/PAYMENTS_BLUEPRINT_BUILD.md`, `reports/PAYMENTS_PHASE_0*_HANDOVER.md`, and `reports/nexus/*`.

### Completed Work Secured in This Branch
1. **Payment Implementation 001 — Crash-Safe, Idempotent Fulfilment:**
   - [backend/store.go](backend/store.go): Added durable `GrantReceipt` (`PersistedState.GrantReceipts`), `ErrGrantConflict`, `computePlanGrant`, `GetGrantReceipt`, and `ApplyPlanGrantForOrder` (atomic account mutation + receipt persistence + rollback on persist failure; backwards compatible with older `state.json` without `grantReceipts`).
   - [backend/pay_orders.go](backend/pay_orders.go): Added `ErrPayMirrorConflict` and hardened `RecordBlueprintSale(o, receipt, actor)` to validate `PayOrder` and the `PayLedgerRow` against both `bpOrder` and durable `GrantReceipt` (covering A–F matrix cases, duplicate sale-row rejection, and full in-memory rollback on `s.save()` failure).
   - [backend/pay_blueprint.go](backend/pay_blueprint.go): Added bounded reference-counted `bpOrderLock` (`lockOrder`), serialized `AdminAccept` per canonical order ID with fail-closed rollback on `saveLocked()` error, and wired `bpManualActivate` through `ApplyPlanGrantForOrder` -> `RecordBlueprintSale`.
   - Tests: [backend/pay_fulfilment_integrity_test.go](backend/pay_fulfilment_integrity_test.go) (**13/13 PASS**).
2. **Telegram Payment Integration 002:**
   - [backend/telegram_bot_safe.go](backend/telegram_bot_safe.go): Wired `bot.bp.Alert` to `notifyAdmin`, made `/paysupport` truthful (`cmd_paysupport_unavailable` when `TELEGRAM_ADMIN_CHAT_ID` is unset or send fails), added admin notification on `/tx` proof submission, and added plan/device/expiry/grandfathering details to `/done` confirmations.
   - [backend/pay_blueprint.go](backend/pay_blueprint.go): Fail-closed rollback on `pay:cancel` persistence failure.
   - Tests: [backend/telegram_payment_integration_test.go](backend/telegram_payment_integration_test.go) (**2/2 PASS**).
3. **Operational Readiness 003 & 004 — Hosting Stability, Provisioning & Node Sync:**
   - [backend/main.go](backend/main.go): Added graceful `SIGINT`/`SIGTERM` shutdown (`signal.NotifyContext` + 10s `http.Server.Shutdown`).
   - [backend/store.go](backend/store.go) & [backend/subscription.go](backend/subscription.go): Allocated unique per-customer `SubUUID` + `SubToken` atomically inside `ApplyPlanGrantForOrder`; updated `isPayingLocked` to recognize Blueprint-fulfilled plans and exclude `Revoked` accounts; added deterministic `version` digest to `GET /v1/node/clients`.
   - [backend/node_sync.go](backend/node_sync.go), [backend/server.go](backend/server.go), & [backend/cmd/neverdark-node-sync/main.go](backend/cmd/neverdark-node-sync/main.go): Added `Store.RevokeAccountAccess`, `POST /v1/node/clients/ack`, `GET /v1/admin/node-sync`, idempotent Xray config reconciliation (preserving `flow` and `LEGACY_SHARED_UUID`), atomic write + `.bak` reload rollback, and standalone `neverdark-node-sync` CLI.
   - Deploy templates: [deploy/neverdark-backend.service](deploy/neverdark-backend.service), [deploy/neverdark-node-sync.service](deploy/neverdark-node-sync.service), [deploy/neverdark-node-sync.timer](deploy/neverdark-node-sync.timer), [deploy/neverdark.env.example](deploy/neverdark.env.example), [deploy/node-sync.env.example](deploy/node-sync.env.example).
   - Tests: [backend/subscription_provisioning_test.go](backend/subscription_provisioning_test.go) (**2/2 PASS**), [backend/node_sync_test.go](backend/node_sync_test.go) (**PASS**), [backend/cmd/neverdark-node-sync/main_test.go](backend/cmd/neverdark-node-sync/main_test.go) (**3/3 PASS**).
4. **Operational Readiness 005 — Staging E2E Test & Linux Bundle:**
   - [backend/staging_e2e_test.go](backend/staging_e2e_test.go) (**14-step customer journey PASS**, `0.22s`).
   - Built static Linux AMD64 binaries (`CGO_ENABLED=0`) packaged outside Git as `neverdark-staging-005.zip` (`neverdark-backend` SHA-256 `2082748d001b328aaf54c091687ffd4b0b137b00b458991bb1c2904df2d54a74`, `neverdark-node-sync` SHA-256 `04ca0719d8ea3b0acf43740afdca1a55b43f02dc5e8f7c8dcd76f83c8a6556e5`).
5. **Customer-Facing Telegram Account Linking & App Releases `2.0.0+4072` / `2.0.0+4073`:**
   - [backend/pay_blueprint.go](backend/pay_blueprint.go): Hardened `LinkCode`/`LinkRedeem`, added `LinkStatus` + `GET /v1/link/status`, rate limit (`5/min`, `429`), `409 ALREADY_LINKED`, `ErrLinkTelegramTaken`, `bot_username` from `TELEGRAM_BOT_USERNAME`. Tests: [backend/telegram_link_test.go](backend/telegram_link_test.go) (**3/3 PASS**).
   - [app/lib/domain/pay_models.dart](app/lib/domain/pay_models.dart), [app/lib/data/pay_api.dart](app/lib/data/pay_api.dart), [app/lib/features/pay/telegram_link_card.dart](app/lib/features/pay/telegram_link_card.dart), [app/lib/ui/app.dart](app/lib/ui/app.dart): Added `TelegramLinkCard` in **Settings → Account**, fixed `FormatException` on non-JSON `404` responses, and preserved code generation on `404`. Tests: [app/test/telegram_link_card_test.dart](app/test/telegram_link_card_test.dart) (**3/3 PASS**).
   - Updated [app/pubspec.yaml](app/pubspec.yaml), [backend/release_info.go](backend/release_info.go), [backend/landing_ui.go](backend/landing_ui.go), and [deploy/landing.html](deploy/landing.html) to `2.0.0+4073`.
6. **Android Post-Update Completion Experience (Local Source Secured Here — NOT Published as `4074`):**
   - [app/android/app/src/main/kotlin/com/otsi/neverdark/neverdark_vpn/UpdateCheckReceiver.kt](app/android/app/src/main/kotlin/com/otsi/neverdark/neverdark_vpn/UpdateCheckReceiver.kt): On `ACTION_MY_PACKAGE_REPLACED`, posts a single high-priority **`NEVERDARK Updated`** notification with **`Open NEVERDARK`** action **only** when a matching in-app update was recorded via `commit()` (respects Android 10–16 BAL restrictions on `targetSdk=36`).
   - [app/android/app/src/main/kotlin/com/otsi/neverdark/neverdark_vpn/MainActivity.kt](app/android/app/src/main/kotlin/com/otsi/neverdark/neverdark_vpn/MainActivity.kt): Records pending update before `session.commit()`, clears on failure/abort, sets `updateState = "cancelled"` on `STATUS_FAILURE_ABORTED`, and clears the post-update notification in `onResume()`.
   - [app/lib/ui/app.dart](app/lib/ui/app.dart): Displays accurate cancellation message in `_showUpdatePromptSheet`.

### Live Deployment & Staging State (`2026-12-26`)
- **Live published Android app (all channels verified `HTTP 200 OK`):** **`2.0.0` (build `4073`)** (`com.otsi.neverdark.neverdark_vpn`, cert SHA-256 `7ffbb65dcfc86b62d2d60c75a206f8aa04ae063510e471335ed5bfc5919b54c7`).
  - Universal APK SHA-256: `14ad2f66e6e7f560f33a7ed3e762d1a4334dcf173b919c0c0117cd9814db187f` (`124,271,358` B)
  - `arm64-v8a` APK SHA-256: `12f19bbef1de148cb59dc705c1547144fac7b6a899c3002cecaa0918a260fdf7` (`54,314,746` B)
  - `armeabi-v7a` APK SHA-256: `1a32deef925fec85326460fd34a9e10014669eddbb9e70c320c0f709b658a056` (`50,857,894` B)
  - Landing page (`https://api.otsi.cc/`): `4073` (`0` stale `4071`/`4072` refs).
  - Telegram `@neverdark_vpn`: release announcement posted as **message `11`**.
  - Backups retained on host with `.pre-4073` suffix (`apk-release.pre-4073.json`, `landing.html.pre-4073`, `.neverdark-vpn-*.apk.pre-4073`).
  - **Note:** Release **`4074`** (with Android post-update completion changes) has **not** been built or published.
- **Production backend (`api.otsi.cc`):** Still running earlier `9f81423` binary on Spaceship Passenger/`app.cjs` (`PAYMENTS_V2_ENABLED` unset/off, `TELEGRAM_ADMIN_CHAT_ID` unset, `DISABLE_LEGACY_V1_PAYMENTS=true`, `GET /v1/link/status` not deployed yet).
- **Isolated staging (`gb-01`, `127.0.0.1:18081`):** `neverdark-backend-staging.service` active as `neverdark-cp` polling **`@neverdark_test_bot`** (`id: 9156465301`), `TELEGRAM_ADMIN_CHAT_ID=1712475264`, `PAYMENTS_V2_ENABLED=true`, all live payment providers OFF. Offset persistence verified across restart (`offset=399679190`). Isolated node-sync verified against `/var/lib/neverdark-staging/xray-test.json` (`XRAY_RELOAD_CMD=/bin/true`, `converged: true`). Live `/usr/local/etc/xray/config.json` untouched.

### Verification Summary (Most Recent Runs)
- `backend/`: `gofmt`, `go vet ./...`, `go build ./...`, `go test ./... -count=1` — **PASS** (`0` failures; includes 001, 002, 003, 004, 005, and Telegram link tests).
- `backend/cmd/neverdark-node-sync`: `go vet`, `go build`, `go test -count=1 -v` — **3/3 PASS**.
- `app/`: `flutter test --no-pub` — **40/40 PASS**; `gradlew.bat :app:compileReleaseKotlin --no-daemon` — **`BUILD SUCCESSFUL`** (0 errors/warnings in `MainActivity.kt` and `UpdateCheckReceiver.kt`).
- **Blocked / not yet executed:** `CGO_ENABLED=1 go test -race ./... -count=1` (Windows host lacks `gcc`; WSL Ubuntu lacks Go/`gcc` and `sudo` needs interactive auth; Docker Desktop stopped).

### Known Limitations, Risks & Next Actions
1. **Race detector pending:** Run `CGO_ENABLED=1 go test -race ./... -count=1` on a Linux/CGO CI runner or container.
2. **Legacy `/v2` manual `PayService.Confirm` / `Store.ExtendAccount`:** Still lacks order-ID receipts (separate from Blueprint path).
3. **Single-process JSON locks:** Deployment requires a single active writer process per JSON store.
4. **No unlink endpoint yet:** `GET /v1/link/status` returns `unlink_available: false`.
5. **Android `4074` publication pending approval:** Needs owner approval to bump `app/pubspec.yaml` to `2.0.0+4074` and publish across all distribution channels.
6. **Production backend & Xray migration pending approval:** Spaceship Passenger recycles `app.cjs` (~5.5 min) with `:18080` bind-collision loops; migrate to `neverdark-backend.service` with `TELEGRAM_ADMIN_CHAT_ID` and `NODE_SYNC_SECRET` set, and deploy `neverdark-node-sync.timer` to `gb-01`/`se-02` keeping `LEGACY_SHARED_UUID` until customers migrate.
7. **Exact next step for the next developer:** Fetch `origin`, verify `payment-implementation-001` matches this `HANDOVER.md`, and await owner authorization for either (a) publishing Android `2.0.0+4074`, (b) completing live `@neverdark_test_bot` interactive validation (rebuild/redeploy updated staging binary with `GET /v1/link/status`), or (c) running Linux `-race` verification and preparing production cutover.

---

## 13. Telegram Linking Isolated Staging Validation (`2026-12-26`)

- **Source commit built & deployed to staging only:** `11729fc9829b7a8eb3a1b0f6931427b5886a7eb5` (`payment-implementation-001`).
- **Staging binary (`gb-01` `/opt/neverdark-staging/neverdark-backend`):** Linux AMD64 (`CGO_ENABLED=0`), `12,707,845` bytes, SHA-256 `ca0e136be735e7b4176bdbd59ae76fede70e77091de8bc82c1f20624cdc6a83e` (previous binary backed up to `/opt/neverdark-staging/neverdark-backend.pre-11729fc`).
- **Staging environment preserved (`/etc/neverdark/staging.env`):** `LISTEN_ADDR=127.0.0.1:18081` (loopback only), `TELEGRAM_BOT_USERNAME=neverdark_test_bot`, `TELEGRAM_ADMIN_CHAT_ID=1712475264`, `PAYMENTS_V2_ENABLED=true`, `DISABLE_LEGACY_V1_PAYMENTS=true`, `TELEGRAM_STARS_TEST_ENABLED=false`, all live payment providers unset/OFF.
- **Live staging HTTP validation (dedicated throwaway account `...TSPJ`, no secrets printed):**
  - `GET /health` -> `200 {"ok":true,"service":"neverdark-control-plane","time":"2026-12-26T09:29:15.238626825Z"}`
  - Unauthenticated `GET /v1/link/status` -> `401 {"error":"UNAUTHORIZED"}`
  - Unauthenticated `POST /v1/link/code` -> `401 {"error":"UNAUTHORIZED"}`
  - Initial `GET /v1/link/status` -> `200 {"bot_username":"neverdark_test_bot","linked":false,"unlink_available":false}`
  - First `POST /v1/link/code` -> `201` (8-char code, `expires_in_seconds: 600`, `bot_username: "neverdark_test_bot"`)
  - Pending `GET /v1/link/status` -> `200 {"bot_username":"neverdark_test_bot","linked":false,"pending_expires_in_seconds":599,"unlink_available":false}`
  - Regenerated `POST /v1/link/code` -> `201` (new code supersedes previous; verified on disk in `pay_blueprint.json`: `c1_present: False, c2_present: True`)
  - Rate limit (separate throwaway account `stg-link-rl-01`, 6 rapid calls) -> `[201, 201, 201, 201, 201, 429]`
- **Telegram bot offset persistence across binary upgrade:** Journal confirmed clean graceful shutdown and restart resuming from `offset=399679192` (prior real owner updates `399679190` `bp_buy_unlinked` and `399679191` `bp_link_invalid` preserved).
- **Local backend tests (`go test -count=1 -v -run TestTelegramLink .`):** **3/3 PASS** (`4.645s`, exit `0`).
  - `TestTelegramLinkCodeAuthAndIsolation` (0.17s)
  - `TestTelegramLinkRedeemSecurityAndConcurrency` (0.15s)
  - `TestTelegramLinkRateLimit` (0.15s)
- **Production untouched:** `xray`, `nexus-gateway`, `nexus-lab-backend`, and `neverdark-backend-staging` all `active`; `/usr/local/etc/xray/config.json` unchanged (`3,943` B, `Dec 8 15:35`). No production deployment, no `@neverdark_vpn_bot` activity, no APK published, no payment providers enabled.
- **Pending interactive owner step:** Redeem an active staging link code (`FF229E86` generated `09:29:15Z`, 10-min TTL) in **`@neverdark_test_bot`** to verify live end-to-end Telegram linking (`GET /v1/link/status` -> `linked: true`, duplicate/reuse rejection).
- **Exact next step after owner test:** Review staging evidence and decide whether to authorize deploying the updated backend to `api.otsi.cc` (or VPS cutover) and/or publishing Android `2.0.0+4074`.

### Live End-to-End Telegram Linking Completed (`2026-12-26T09:36:34Z`)
- **Owner action:** Sent `/link FF229E86` to **`@neverdark_test_bot`**; bot replied: `"Account linked! Send /buy to view 30-day plans or /orders to check your orders."`
- **Backend journal (`neverdark-backend-staging.service`):** `update_id=399679192 type=bp_link_ok offset=399679193 last_update_at=2026-12-26T09:36:34Z` (zero errors, zero leaked credentials/keys).
- **Live staging API verification (dedicated account `...TSPJ`):**
  - `GET /v1/link/status` -> **`200 {"bot_username":"neverdark_test_bot","linked":true,"telegram_id":1712475264,"unlink_available":false}`**
  - Duplicate `POST /v1/link/code` on linked account -> **`409 {"error":"ALREADY_LINKED"}`**
  - On-disk `/var/lib/neverdark-staging/pay_blueprint.json` -> `FF229E86` has `account_tail: "TSPJ"`, `telegram_id: 1712475264`, **`used: true`**, `expires_at: "2026-12-26T09:39:15.24820572Z"`; `PENDING_CODES_FOR_TSPJ: []`.
  - Reuse check note: `BOT_SERVICE_SECRET` is unset in staging because the in-process bot poller calls `LinkRedeem` directly rather than over HTTP `POST /v1/link/redeem`; `ErrLinkCodeUsed` reuse rejection is verified by `TestTelegramLinkRedeemSecurityAndConcurrency`.
- **Production isolation confirmed:** `xray`, `nexus-gateway`, `nexus-lab-backend`, and `neverdark-backend-staging` all `active`; `/usr/local/etc/xray/config.json` unchanged (`3,943` B, `Dec 8 15:35`). No production deployment, no `@neverdark_vpn_bot` activity, no APK published, no payment providers enabled.
- **Exact next action:** Await owner approval before any production backend deployment (to bring `GET /v1/link/status` live on `api.otsi.cc` and decide on `PAYMENTS_V2_ENABLED` / VPS migration) or Android `2.0.0+4074` publication.

## 14. Production Telegram Linking Decoupling & Deployment (2026-12-26)

Per owner-approved **Option A**, Telegram account linking (`/link CODE`) was decoupled from `PAYMENTS_V2_ENABLED` behind a dedicated `TELEGRAM_LINK_ENABLED` flag (default `false`) and deployed to production (`api.otsi.cc`) for `@neverdark_vpn_bot` with **all payment systems remaining disabled**.

### Code changes
- `backend/pay_blueprint.go`: Added `TelegramLinkEnabled bool` to `bpConfig`, loaded via `envBool("TELEGRAM_LINK_ENABLED")` (default `false`).
- `backend/telegram_bot_safe.go`: Added `telegramLinkEnabled()` and `handleLinkCommand()`. Routed `/link` independently when `TELEGRAM_LINK_ENABLED=true`. When `PAYMENTS_V2_ENABLED=false`, `/link` confirmation text omits `/buy` and `/orders` and directs the user back to the app. `/pair`, `/buy`, `/plans`, `/orders`, `/tx`, `/pending`, `/done`, `/refund`, `/reply`, `pay:*` callbacks, and `RunScheduler` remain strictly gated behind `PAYMENTS_V2_ENABLED`.
- `backend/telegram_link_test.go`: Added `TestTelegramLinkFeatureFlagDecoupling` verifying default `false`, `/link` disabled when `false`, `/link` enabled independently when `true`, `/pair` and all Blueprint payment commands/callbacks remaining disabled, `/v1/catalog` returning `payments_v2_enabled: false`, `POST /v1/orders` blocked, and all payment providers disabled.
- `deploy/neverdark.env.example`: Documented `TELEGRAM_LINK_ENABLED=false`.

### Verification tests (local, before deploy)
- `gofmt -l pay_blueprint.go telegram_bot_safe.go telegram_link_test.go`: clean.
- `go vet ./...`: exit `0`.
- `go test -v -run "TestTelegramLink|TestTelegramPaymentIntegration002" ./... -count=1`: **5/5 PASS** (`TestTelegramLinkCodeAuthAndIsolation`, `TestTelegramLinkRedeemSecurityAndConcurrency`, `TestTelegramLinkRateLimit`, `TestTelegramLinkFeatureFlagDecoupling`, `TestTelegramPaymentIntegration002EndToEnd`).
- `go test ./... -count=1`: **pre-existing unrelated failure** — `TestSignedPolicyCarriesAppUpdate` (`control_plane_v1_test.go:78`: `latestAppBuild = 4073, want 39`, left untouched out of scope). `backend/cmd/neverdark-node-sync` PASS.

### Production deployment (`server27.shared.spaceship.host`)
- **Binary:** `/home/sfbhenfezi/otsi-vpn/neverdark-backend` (`12,708,711` B, SHA-256 `52d76c349a51429959547eb7dbcf7ed5f2f4eeba945f3f166bb561d795f993e5`).
- **Backups (`BACKUP_TS=20261226T095841Z`):**
  - `~/otsi-vpn/neverdark-backend.bak-20261226T095841Z` (`8,720,544` B, `c4ed0d17...`)
  - `~/private_vpn/neverdark.env.bak-20261226T095841Z` (`456` B)
  - `~/private_vpn/neverdark-data/state.json.bak-20261226T095841Z` (`23,621` B)
- **Rollback:**
  `cp -p ~/otsi-vpn/neverdark-backend.bak-20261226T095841Z ~/otsi-vpn/neverdark-backend && cp -p ~/private_vpn/neverdark.env.bak-20261226T095841Z ~/private_vpn/neverdark.env && touch ~/otsi-vpn/tmp/restart.txt`
- **Production env flags (secrets masked):**
  - `TELEGRAM_BOT_USERNAME=neverdark_vpn_bot`
  - `TELEGRAM_LINK_ENABLED=true`
  - `DISABLE_LEGACY_V1_PAYMENTS=true`
  - `PAYMENTS_V2_ENABLED`, `TELEGRAM_ADMIN_CHAT_ID`, `LAVA_ENABLED`, `BYBIT_ENABLED`, `CRYPTOBOT_ENABLED`, `NGN_PROVIDER_ENABLED`, `TELEGRAM_STARS_TEST_ENABLED`: all unset/disabled.

### Live production verification
- `GET https://api.otsi.cc/health` → `200 {"ok":true,"service":"neverdark-control-plane","time":"2026-12-26T10:00:56.924615226Z"}`
- `GET https://api.otsi.cc/v1/catalog` → `200` (`payments_v2_enabled: false`; `NGN`, `RUB`, `USD`, `USDT` all `enabled: false, methods: []`)
- `GET https://api.otsi.cc/v1/link/status` (unauth) → `401 {"error":"UNAUTHORIZED"}` (previously `404` on `9f81423`)
- `POST https://api.otsi.cc/v1/link/code` (unauth) → `401 {"error":"UNAUTHORIZED"}`
- `POST https://api.otsi.cc/v1/orders` (unauth) → `401 {"error":"UNAUTHORIZED"}`
- Telegram `getMe`: `ok=True`, `username=neverdark_vpn_bot`, `id=9047954072`, `is_bot=True`.
- Processes: 1 `lsnode:/home/sfbhenfezi/otsi-vpn/` (`PID 2967739`) + 1 `/home/sfbhenfezi/otsi-vpn/neverdark-backend` (`PID 2988968`); `RECENT_409_COUNT=0` in `passenger.log`.
- `state.json` size preserved (`23,621` B).
- **Exact next action:** Owner performs live end-to-end Telegram linking test from the NEVERDARK app (`Settings -> Account -> Link Telegram`) against `@neverdark_vpn_bot`. No linking code was generated on the owner's account during deployment.

## 15. Work Unit 1: Real Production Payment Journey Audit (2026-12-26)

Read-only audit establishing the actual customer payment journey, production payment state, `TestSignedPolicyCarriesAppUpdate` diagnosis, and next Android release scope. No production files, flags, providers, records, or APKs were modified.

### Actual production payment status (three stacks)
1. **Legacy `/v1/payments/*` (`backend/server.go:76-92`):** **DISABLED** in production (`DISABLE_LEGACY_V1_PAYMENTS=true`; `GET /v1/payments/providers` → `404`). Includes USD hosted checkout.
2. **Blueprint `/v1/catalog`, `/v1/orders`, `/v1/webhooks/{provider}` (`backend/pay_blueprint.go:1323-1337`):** **DISABLED** in production (`PAYMENTS_V2_ENABLED` unset/false; all provider flags unset/false). `GET /v1/catalog` → `200` with `payments_v2_enabled: false` and all 4 currencies (`NGN`, `RUB`, `USD`, `USDT`) `enabled: false, methods: []`.
3. **Owner-confirmed `/v2/*` manual payments (`backend/pay_orders.go`, `backend/pay_http.go`, `backend/pay_ext.go`):** **LIVE AND OPERATIONAL.** Verified read-only against production `~/private_vpn/neverdark-data/payments.json` (masked booleans only, no secrets/PII):
   - `waysOn`: `sbp: true`, `usdt: true`, `ngn: false`.
   - `details` populated: `sbp` (`bank`/`phone`/`recipient` all true), `usdt` (`bybit_uid` true), `ngn` (`bank`/`account_name`/`account_number` all true, switched off in `waysOn`).
   - `dailyCapOrders`: `{"sbp": 15}`; `windowMin`: `60`; `claimedHoldHours`: `72`; `version`: `10751`.
   - Historical orders: `28` total (`void`: 19, `expired`: 6, `rejected`: 1, **`active`: 2** — both `sbp:active`); `ledger`: `2`.

### Working customer payment journey (must be preserved)
- `CheckoutPlanScreen` (`app/lib/features/pay/checkout_plan_screen.dart`) → `PayController` (`app/lib/features/pay/pay_controller.dart`) → `PayApi` (`app/lib/data/pay_api.dart`).
- On load: calls `GET /v3/checkout/catalog` (`200`, `tiers` 1/3/5/10 devices, RUB `14999`/`35999`/`52499`/`89999`), `GET /v1/catalog` (`payments_v2_enabled: false` keeps `controller.useBlueprint == false`), and `GET /v2/payment-card` (`401` unauth; authenticated returns `waysOn` + receiving details + prices).
- Customer creates order via `POST /v2/orders` (unique amount slot, 60-min window, rate-locked), pays externally (SBP or USDT Bybit UID), taps **I paid** (`POST /v2/orders/{id}/claim`), and app polls `GET /v2/orders/{id}` (and on resume via `didChangeAppLifecycleState`).
- Owner manually confirms in Owner Console (`GET /v2/admin/claims`, `POST /v2/admin/orders/{id}/confirm` — **note:** `TELEGRAM_ADMIN_CHAT_ID` is unset in production, so claimed orders do not send Telegram alerts to the owner).
- On confirm, backend marks order `active`, writes ledger row, and activates/extends the customer account; app detects `PayStatus.active` and invokes `onActivated`.
- **Can a real customer pay today?** **Yes, via manual SBP or USDT (Bybit UID)** with manual owner confirmation in the Owner Console. **No** for NGN (`waysOn.ngn=false`), USD hosted checkout (`DISABLE_LEGACY_V1_PAYMENTS=true`), or Blueprint automated providers (`PAYMENTS_V2_ENABLED=false`).

### `TestSignedPolicyCarriesAppUpdate` diagnosis
- **Stale test expectation (NOT a production regression).**
- `backend/release_info.go:13` updated fallback `androidAPKVersion` from `2.0.0+39` to `2.0.0+4073` in commit `11729fc` when aligning repo refs with the live `4073` release.
- `backend/control_plane_v1_test.go:78` still asserts `latestAppBuild == 39` (from commit `cf9dc5a`).

### Next Android release scope (preserve + unblocked)
- Live published APK: `2.0.0+4073` (`app/pubspec.yaml` still at `2.0.0+4073`).
- Local/GitHub changes ready for the next release (`4074`, **not yet published**): Android post-update completion (`UpdateCheckReceiver.kt`, `MainActivity.kt`, `app/lib/ui/app.dart`).
- Must preserve: `/v2` manual payment flow (`CheckoutPlanScreen`, `PayController`, `PayApi`) and Telegram account linking (`GET /v1/link/status` now live on prod via `4ec13cc`).
- Notable risks/blockers: `TELEGRAM_ADMIN_CHAT_ID` unset (no Telegram claim alerts), Passenger 300s idle recycles, `payments.json` size (`15.9` MB with `28` orders / `PRICES_VERSION: 10751`), and stale `control_plane_v1_test.go:78` expectation.
- **Next smallest implementation unit:** Update the stale test expectation in `backend/control_plane_v1_test.go:78` (or derive expected build/version from `androidAPKVersion`) so `go test ./... -count=1` returns green, OR proceed with owner-approved `2.0.0+4074` Android release packaging.


## 16. Work Unit 2: Signed Policy Test Uses Active Release Metadata (2026-12-26)

### Source change
- **File changed:** `backend/control_plane_v1_test.go`.
- **Commit:** `eb844a4c037157c486e62ae27d33e5817a2be932` — `Make signed policy test follow active APK release metadata`.
- Replaced hardcoded expectations for `latestAppVersion == "2.0.0"`, `latestAppBuild == 39`, the APK URL, and empty minimum version with values returned by `loadAPKReleaseInfo()`, the same release-metadata loader called by `handleSignedPolicy`.
- The test therefore follows both compiled fallback metadata and an available `apk-release.json` override instead of freezing a historical build number into the test.
- Existing non-empty release-notes checks and Ed25519 verification over the exact served policy bytes remain intact.

### Verification and limitations (verified 2026-12-26)
- Fast-forwarded local `payment-implementation-001` cleanly from `d3b9c60da6c95baaa28e87bf4a2a6dacbc31b1fa` to `ac32873dba4a82fffa3d2bfcbd7912208165917a` (contains `eb844a4c037157c486e62ae27d33e5817a2be932`). All 5 untracked files (`NIKA-Hub-*`, `backend/backend.exe`) left untouched.
- Commands run from `backend/` with Go (`D:\DevTools\go\bin`):
  - `go test -count=1 -run '^TestSignedPolicyCarriesAppUpdate$' ./...` → **exit `0`** (`ok github.com/otsi/neverdark/backend 4.465s`, `ok github.com/otsi/neverdark/backend/cmd/neverdark-node-sync 3.966s [no tests to run]`)
  - `go test ./... -count=1` → **exit `0`** (`ok github.com/otsi/neverdark/backend 7.155s`, `ok github.com/otsi/neverdark/backend/cmd/neverdark-node-sync 1.982s`)
  - `go vet ./...` → **exit `0`** (no output)
  - `gofmt -l control_plane_v1_test.go` → **exit `0`**, printed `control_plane_v1_test.go` **solely due to CRLF (`\r\n`) checkout line endings** on Windows (`gofmt -d` showed identical content, LF-only diff; `DIFF_EXIT=1`). No source file was modified.
- `CGO_ENABLED=1 go test -race ./... -count=1` remains blocked on this host (no `gcc` on Windows / WSL).
- No production files, flags, providers, customer records, entitlements, deployment, or APKs were changed.

### Exact next action
- Work Unit 2 is **verified passing**. Ready for owner decision on next unit (e.g., owner live `/link` test on `@neverdark_vpn_bot`, setting `TELEGRAM_ADMIN_CHAT_ID` for claim alerts, or `2.0.0+4074` Android release packaging).

## 17. Work Unit 5: Unified Payment Engine — Core Safety (2026-12-26)

Implemented the owner-approved core safety foundation for the authoritative `PayService` (`/v2`) + `Store` (`state.json`) payment engine. **Repository code only** — no production/staging changes, no deployment, no payment flag changes, no audit compaction executed, no real Telegram sends.

### Files changed
- `backend/store.go`:
  - Extended `GrantReceipt` with backward-compatible fields (`Kind`, `Days`, `RefundedAt`, `RefundActor`, `RefundReason`) and added `ErrGrantNotFound` and `ErrRefundNeedsManual`.
  - Added `ApplyDayGrantForOrder(orderID, key, days, now)` — atomically persists day-based entitlement extension and durable receipt in `state.json` via `persistStateLocked()`, rolls back in-memory on write failure, returns existing receipt on matching retry, and fails closed with `ErrGrantConflict` on mismatched details.
  - Added `ApplyRefundForOrder(orderID, key, actor, reason, now)` — idempotent compensating refund persisted atomically with `RefundedAt`; preserves unrelated subsequent day-based purchases; fails closed with `ErrRefundNeedsManual` if a subsequent non-refunded plan/tier grant exists (or if the refunded receipt itself is a plan grant); rolls back in-memory on write failure.
  - Updated `ExtendAccount()` and `ReduceAccount()` to call `persistStateLocked()` and roll back on error (previously called `saveLocked()` and discarded errors).
- `backend/pay_orders.go`:
  - Added `PayDurableEntitler` interface (implemented by `*Store`) and wired `confirmLocked()`, `ConfirmPartial(..., creditDays=true)`, and `Refund()` to durable grant/refund receipts with P1 partial-payment semantics (`creditDays=true` closes as `PayActive`; `creditDays=false` stays `PayPartial` with no receipt until full `Confirm()`).
  - Added `ReconcileDurableReceipts()` to detect durable `state.json` grant or refund receipts whose `payments.json` ledger/status/outbox update did not complete and repair them without re-granting or re-reversing. Safe to run repeatedly; never invents a grant or refund without a receipt.
  - Added durable `PayNotification` outbox inside `payments.json` (`<orderID>:<event>` deterministic ID deduplication, `claim_admin` / `active_customer` / `rejected_customer` / `refunded_customer`, `DispatchNotifications()` with bounded exponential backoff up to 10 attempts, visible logging when `chat_id` is missing). Wired into `Claim()`, `confirmLocked()`, `ConfirmPartial()`, `Reject()`, `Refund()`, and `ReconcileDurableReceipts()`.
  - Added canonical no-op check in `UpdateSettings()` (ignoring `Version`): identical effective settings produce **0 version bumps, 0 audit entries, and 0 disk writes**.
- `backend/pay_ext.go`:
  - Updated `seedPaySettingsFromEnv()` to bootstrap **missing/empty** receiver details only (never overwrites owner-managed runtime settings).
  - Updated `wirePayNotify()` to log visibly when `TELEGRAM_ADMIN_CHAT_ID`/token is unset or HTTP delivery fails.
- `backend/server.go`:
  - Calls `paySvc.ReconcileDurableReceipts()` on startup before accepting traffic.
- `backend/pay_core_safety_test.go`:
  - Added 7 test functions covering all 20 required scenarios (day grants, duplicate/conflict, failed `state.json` write rollback, grant crash recovery, duplicate `Confirm()`, P1 partial credit + non-crediting partial, refunds preserving unrelated purchases, refund after plan change → `ErrRefundNeedsManual`, refund crash recovery, failed refund rollback, settings no-op + bootstrap-only, genuine settings change, notification dedup + retry backoff).

### Verification results (run from `backend/`)
- `go vet ./...` → **exit `0`**
- `go build ./...` → **exit `0`**
- `go test -v -count=1 -run '^TestCoreSafety' ./...` → **exit `0`** (`7/7 PASS`, `2.663s`)
- `go test ./... -count=1` → **exit `0`** (`ok github.com/otsi/neverdark/backend 5.802s`, `ok github.com/otsi/neverdark/backend/cmd/neverdark-node-sync 2.218s`)
- `CGO_ENABLED=1 go test -race ./... -count=1`: remains blocked on this host (no `gcc` on Windows / WSL).

### Remaining before full unification (Stage B & C)
- Migrate `bpState.Links` (`pay_blueprint.json`) into `PayService` with fail-closed JSON loading.
- Wire `safeTelegramBot` (`/orders`, `/pending`, `/done`, `/refund`, `/buy` directing to App) and a background outbox dispatcher ticker to `PayService`.
- Unify App catalog/order endpoints (`GET /v2/payment-card` + retire `/v1/payments/*`, `/v3/checkout/*`, and Blueprint order code after soak).
- Separate owner-approved production operations: deploy hardened binary, set `TELEGRAM_ADMIN_CHAT_ID`, and run backed-up archival of duplicate `system` audit entries in production `payments.json`.

## 18. Work Unit 6: Unified Telegram Payment Integration (2026-12-26)

Implemented the single unified Telegram payment integration routing `@neverdark_vpn_bot` (`safeTelegramBot`) directly through `PayService`, migrating Telegram account linking into `PayService` (`payments.json`), making startup reconciliation fail-closed, and connecting the durable notification outbox worker. **Repository code only** — no production/staging changes, no deployment, no payment flag changes, no `pay_blueprint.json` deletion, no audit compaction, and no real Telegram sends.

### Files changed
- `backend/main.go`: Fails fast (`log.Fatalf`) if `srv.payInitErr != nil`; passes `srv.paySvc` and `stop` channel into `StartTelegramBotWithPayService(store, srv.paySvc, stop)`.
- `backend/server.go`: Tracks `payInitErr`; runs `paySvc.MigrateBlueprintLinks(bpPath)` and `paySvc.ReconcileDurableReceipts()` on startup before serving traffic (fail-closed: sets `paySvc = nil` and `payInitErr` on error, returning HTTP `503` on `/v2/*` payment routes if instantiated directly in tests/embedders).
- `backend/pay_orders.go`:
  - Added `PayTelegramLink` and `payState.TelegramLinks` (`payments.json`).
  - Added `FindOrder`, `FindOrderForAccount`, `ListPendingClaims`, `TelegramForAccount`, `AccountForTelegram`, `LinkCode`, `LinkRedeem`, `LinkStatus`, and `MigrateBlueprintLinks` (fail-closed on non-ENOENT read errors, empty/malformed JSON, invalid/nil entries, and conflicting duplicate Telegram IDs; idempotent; never overwrites existing `PayService` links or deletes `pay_blueprint.json`).
  - Updated `resolveCustomerChatID()` to check `telegramForAccountLocked()` directly under `s.mu` (fixing a self-deadlock when called from locked methods).
- `backend/pay_blueprint.go`: Repointed `handleBPLinkCode`, `handleBPLinkStatus`, and `handleBPLinkRedeem` to `s.paySvc` when initialized (falling back to `s.bp()` only if `paySvc == nil`). Blueprint payment routes remain intact for later controlled retirement.
- `backend/telegram_bot_safe.go`:
  - Added `StartTelegramBotWithPayService(store, paySvc, stop)` and `StartNotificationWorker(stop, interval)` guarded by `sync.Once` to prevent duplicate workers.
  - Added `sendTextErr()` and `handlePayServiceCommand()` routing active Telegram commands directly through `PayService`:
    - Customer: `/link` (`paySvc.LinkRedeem`), `/orders` (`paySvc.ListForAccount`), `/buy` & `/plans` (direct to App), `/tx` (`paySvc.FindOrderForAccount` + `paySvc.Claim`), `/paysupport` (existing support flow).
    - Owner (numeric `TELEGRAM_ADMIN_CHAT_ID`): `/pending` (`paySvc.ListPendingClaims`), `/done` (`paySvc.FindOrder` + `paySvc.Confirm`), `/refund` (`paySvc.FindOrder` + `paySvc.Refund`), `/reply`.
  - When `b.paySvc != nil`, `handleBlueprintCommand` is bypassed entirely for active Telegram payment commands.
  - Updated `telegramLinkEnabled()` to read `TELEGRAM_LINK_ENABLED` env directly.
- `backend/telegram_link_test.go`: Updated `TestTelegramLinkCodeAuthAndIsolation` to redeem via `srv.paySvc.LinkRedeem`.
- `backend/work_unit_6_test.go` *(new)*: Added `TestWU6FailClosedStartupReconciliation`, `TestWU6LinkMigrationAndFailClosedCases`, `TestWU6UnifiedTelegramCommandsAndAuth`, and `TestWU6NotificationWorkerLifecycleAndDelivery`.

### Verification results (run from `backend/`)
- `go vet ./...` → **exit `0`**
- `go build ./...` → **exit `0`**
- `go test -v -count=1 -timeout 30s -run '^(TestWU6|TestTelegramLink|TestCoreSafety)' ./...` → **exit `0`** (**15/15 PASS**, `3.649s`)
- `go test -count=1 -timeout 60s ./...` → **exit `0`** (`ok github.com/otsi/neverdark/backend 6.481s`, `ok github.com/otsi/neverdark/backend/cmd/neverdark-node-sync 2.235s`)
- `CGO_ENABLED=1 go test -race ./... -count=1`: remains blocked on this host (no `gcc` on Windows / WSL).

### Remaining before full unification & production
- Unify App catalog/order endpoints (`GET /v2/payment-card` carrying tier metadata) and retire `/v1/payments/*`, `/v3/checkout/*`, and Blueprint payment order/webhook code after soak.
- Note on delivery guarantee: Telegram `sendMessage` has no idempotency key; outbox delivers **at-least-once** across restarts with deterministic `<orderID>:<event>` enqueue deduplication.
- Separate owner-approved production operations: deploy unified binary, run backed-up link migration check (`pay_blueprint.json` preserved), set `TELEGRAM_ADMIN_CHAT_ID`, and run backed-up archival of duplicate `system` audit entries in production `payments.json`.

## 19. Work Unit 7: Unified App Payment Journey (2026-12-26)

Unified the active App payment journey onto `PayService` (`/v2/payment-card`, `/v2/orders*`, `/v1/link/*`). **Repository code only** — no deployment, no production/staging changes, no payment flag changes, no price changes, and no deletion of `pay_blueprint.json` or compatibility shims.

### Backend changes
- `backend/pay_orders.go`: Added `Devices int` (`json:"devices,omitempty"`) to `PayOrder` and `PayOrderView` (backward-compatible). Added `CreateOrderForProduct(acct, plan, way, network, devices)` validating `devices` is `0` or a known tier (`1, 3, 5, 10`) and snapshotting `devices` + backend-computed price immutably into `PayOrder` (client-supplied prices ignored). `CreateOrder()` delegates with `devices=0`.
- `backend/pay_http.go`: Extended `GET /v2/payment-card` to return `tiers` (`checkoutCatalog`), `minorUnitDigits`, and `version` alongside enabled `ways`/`networks`. Extended `POST /v2/orders` to accept optional `devices`.
- `backend/checkout_catalog.go`: Made `GET /v3/checkout/catalog` a read-only compatibility shim deriving `enabledMethods` from `s.paySvc.Settings().WaysOn` (preserves `sandbox` behaviour).
- `backend/pay_blueprint.go`: Retired `POST /v1/orders` with HTTP `410 Gone` (`ORDER_ENDPOINT_RETIRED`) when `s.paySvc != nil && !s.bp().cfg.MasterEnabled`.
- `backend/work_unit_7_test.go` *(new)*: Added `TestWU7UnifiedCatalogAndOrderSnapshot`.

### App changes
- `app/lib/data/pay_api.dart`: Extended `createOrder()` with optional `devices`.
- `app/lib/domain/pay_models.dart`: Added `tiers` and `minorUnitDigits` parsing to `PayCardResponse`.
- `app/lib/features/pay/pay_controller.dart`: Unified `useBlueprint => false`; routed `loadPaymentCard()`, `restoreOpenOrderIfAny()`, `refreshOrders()`, `createOrderForTier()`, and `claimCryptoTx()` exclusively through `/v2/payment-card` and `/v2/orders*`.
- `app/lib/features/pay/checkout_plan_screen.dart`: Migrated `_load()` from `ControlPlaneClient.fetchCheckoutCatalog` to `PayApi.fetchPaymentCard` and `_recoverOrder()` from `ControlPlaneClient.latestCheckoutOrder` to `controller.restoreOpenOrderIfAny()`.
- `app/test/unified_payment_flow_test.dart` *(new)*: Tests unified `/v2/payment-card`, `POST /v2/orders` (with `devices`), `GET /v2/orders`, `GET /v2/orders/{id}`, `POST /v2/orders/{id}/claim`, and `CheckoutPlanScreen` tier rendering.

### Post-migration caller check
- `Select-String -Path app\lib\features\**\*.dart -Pattern '/v1/catalog|/v1/orders|/v1/payments/|/v3/checkout/'` returned **0 matches**.
- Dormant helper methods remain in `pay_api.dart` and `control_plane_client.dart` only for rollback safety / compatibility until the next Android release (`2.0.0+4074+`) ships.

### Verification results
- Backend (`backend/`):
  - `go vet ./...` → **exit `0`**
  - `go build ./...` → **exit `0`**
  - `go test -v -count=1 -timeout 30s -run '^TestWU7' ./...` → **exit `0`** (`PASS`, `0.13s`)
  - `go test -count=1 -timeout 60s ./...` → **exit `0`** (`ok backend 6.223s`, `ok cmd/neverdark-node-sync 2.192s`)
- App (`app/`):
  - `flutter test --no-pub test/unified_payment_flow_test.dart test/telegram_link_card_test.dart test/menu_tree_test.dart` → **exit `0`** (**12/12 PASS**)
  - Known expected failures in legacy test file `app/test/pay_blueprint_flow_test.dart` (3 tests assert `ctrl.useBlueprint == true` against the retired Blueprint `/v1/catalog` + `/v1/orders` flow, left unweakened for owner review).

### Minimum unified App build & remaining before deployment
- Current published live APK remains `2.0.0+4073`; the unified App changes require publishing `2.0.0+4074+`.
- Compatibility shims `GET /v3/checkout/catalog` and `GET /v1/catalog` stay active until installed `4073` users upgrade.
- Separate owner-approved production actions: deploy unified backend binary, verify link migration, set `TELEGRAM_ADMIN_CHAT_ID`, publish Android `2.0.0+4074+`, and archive historical `system` audit churn in `payments.json`.

## 20. Device-Tier Pricing Mismatch Fix (2026-12-26)

### Root cause
1. **Backend:** `PayService.createOrderCore()` ignored `devices` and always priced orders from the flat duration-only map `Settings.Prices[plan][way]` (bootstrap: `1m/sbp = 280.00 RUB`, `1m/usdt = 3.000 USDT`). Meanwhile, `GET /v2/payment-card` exposed `checkoutCatalog` device-tier RUB prices (`149.99 / 359.99 / 524.99 / 899.99 RUB` for `1/3/5/10` devices). A customer choosing Max (`899.99 RUB`) or Solo (`149.99 RUB`) would be billed the flat `Settings.Prices` amount instead.
2. **App:** `CheckoutPlanScreen._formatTierPrice()` used `checkoutCatalog` + client-side `×3×0.95` / `×12×0.80` math instead of authoritative server prices, and `_isSelectedCurrencyPayable()` checked only `waysOn` without verifying a price exists for the selected `(devices, plan, way)`.
3. **Entitlement note (open owner decision):** `confirmLocked()` still calls `ApplyDayGrantForOrder()` and does not automatically update `acc.PaidDeviceLimit` when `o.Devices > 0` (left unchanged so tier-change / downgrade grandfathering rules are not guessed).

### Changes made
- `backend/pay_orders.go`:
  - Added optional `TierPrices map[int]map[string]map[string]int64` (`devices -> plan -> way -> minor units`) to `PaySettings`.
  - Added `resolveBasePriceLocked(plan, way, devices)`: `devices == 0` preserves legacy `Settings.Prices[plan][way]`; `devices > 0` **requires** an explicit `TierPrices[devices][plan][way]` entry and fails closed with `ErrPayNoPrice` (`409`) otherwise — never falls back silently to a flat price.
  - Wired `CreateOrderForProduct()` directly into `createOrderCore()` and persisted `Devices` in the same creation write.
- `backend/pay_http.go`: `GET /v2/payment-card` now returns authoritative `tierPrices` (`devices -> plan -> way -> formatted amount`) filtered to enabled ways (and ready USDT networks).
- `app/lib/domain/pay_models.dart`: Parsed `tierPrices` into `PayCardResponse` and added `tierPriceFor(devices, plan, way)`.
- `app/lib/features/pay/checkout_plan_screen.dart`: `_formatTierPrice()` displays the exact server `tierPriceFor(...)` value (shows `Unavailable` when `tierPrices` is present but omits the selected combination); `_isSelectedCurrencyPayable()` disables **Continue to payment** unless `waysOn` and a server `tierPriceFor(...)` entry both exist.
- `backend/work_unit_7_test.go`: Updated `TestWU7UnifiedCatalogAndOrderSnapshot` to verify `tierPrices` matches order `amountMinor` (`6.500 USDT + offset`), unconfigured `devices=10` fails closed with HTTP `409`, and legacy `devices=0` orders still use `Settings.Prices`.
- `app/test/unified_payment_flow_test.dart`: Added `tierPrices` to unified catalog test payload.

### Failing legacy Flutter tests diagnosis (`app/test/pay_blueprint_flow_test.dart`)
- All 3 assertions fail solely because those tests mock `/v1/catalog` with `payments_v2_enabled: true` and assert `expect(ctrl.useBlueprint, isTrue)` against the Blueprint payment engine retired from the active App path in WU7. Not a pricing regression; left unweakened for owner decision on retiring the obsolete test file.

### Verification results
- Backend (`backend/`):
  - `go vet ./...` → **exit `0`**
  - `go build ./...` → **exit `0`**
  - `go test -v -count=1 -timeout 30s -run '^TestWU7' ./...` → **exit `0`** (`PASS`, `0.10s`)
  - `go test -count=1 -timeout 60s ./...` → **exit `0`** (`ok backend 5.400s`, `ok cmd/neverdark-node-sync 2.180s`)
- App (`app/`): `flutter test --no-pub test/unified_payment_flow_test.dart test/telegram_link_card_test.dart test/menu_tree_test.dart` → **exit `0`** (**12/12 PASS**).

### Open owner decisions
1. Confirm exact authoritative `TierPrices` table for `(1, 3, 5, 10 devices) × (1m, 3m, 12m) × (sbp, usdt, ngn)` before enabling device-tier orders in production.
2. Confirm whether confirming a `PayOrder` with `Devices > 0` should also update `Account.PaidDeviceLimit` (and apply §4.3 downgrade grandfathering) or remain duration-only until Blueprint plan grants are merged.
3. Confirm whether to retire/remove the 3 obsolete Blueprint-mode assertions in `app/test/pay_blueprint_flow_test.dart`.

## 21. Unified Device-Tier Entitlement Fulfilment & Owner Adjustment Persistence (2026-12-26)

Completed the entitlement side of the unified device-tier payment journey, preserved the default 72-hour trial across trial-to-paid transitions, and fixed ignored persistence errors on Owner Console adjustment endpoints. **Repository code only** — no production/staging changes, no deployments, no APK publication, and no real Telegram sends.

### Root cause
1. `PayService.confirmLocked()` and `ConfirmPartial(..., creditDays=true)` called `ApplyDayGrantForOrder()` even when `o.Devices > 0`, extending expiry without setting `Account.PaidDeviceLimit`, `Account.PlanCode`, or downgrade grandfathering.
2. `computePlanGrant()` / `bpPlanChangeDays()` hardcoded `30` days instead of supporting `1m` (`30`), `3m` (`90`), `12m` (`365`), and proportional partial-credit durations.
3. `POST /v2/admin/customers/{last4}/adjust` (add/reduce days) and `reset-devices` discarded `ExtendAccount` / `ReduceAccount` / `saveLocked()` persistence errors and returned HTTP `200 OK` regardless.

### Changes made
- `backend/pay_blueprint.go`: Added `bpPlanChangeDaysWithDuration(oldDevices, newDevices, remainingDays, durationDays)`; `bpPlanChangeDays()` delegates with `30` (Blueprint 30-day behaviour preserved).
- `backend/store.go`:
  - Added `computePlanGrantWithDuration(acc, devices, planCode, durationDays, now)`: preserves active trial time (`PaidDeviceLimit == 0`) without §4.3 paid-tier value conversion; starts expired accounts from `now`; extends same-tier renewals by `durationDays`; applies §4.3 `bpRUBMinor` conversion + downgrade grandfathering for tier changes. `computePlanGrant()` delegates with `30`.
  - Added `ApplyPlanGrantForOrderWithDuration(orderID, key, devices, planCode, durationDays, now)` persisting `Kind: "plan"` and `Days: durationDays` atomically in `GrantReceipt`. Enforces strict `ErrGrantConflict` on mismatched `AccountKey`, `DeviceLimit`, `PlanCode`, or `Days` (historical empty-`Kind` / zero-`Days` plan receipts remain treated as `"plan"` / `30`). `ApplyPlanGrantForOrder()` delegates with `30`.
- `backend/pay_orders.go`:
  - Added `ApplyPlanGrantForOrderWithDuration` to `PayDurableEntitler`.
  - Wired `confirmLocked()` and `ConfirmPartial(..., creditDays=true)` to call `ApplyPlanGrantForOrderWithDuration(o.ID, o.AccountKey, o.Devices, bpPlanCodeForDevices(o.Devices), days, now)` when `o.Devices > 0`; `Devices == 0` retains `ApplyDayGrantForOrder()`.
  - Updated `ReconcileDurableReceipts()` to validate and recover both `"days"` and `"plan"` receipts (account, kind, device limit, plan code, duration) without re-granting; fails closed on mismatches.
  - Refunds on plan/tier grants fail closed with `ErrRefundNeedsManual` (leaving order `PayActive`).
- `backend/pay_ext.go`: Checked and returned HTTP `500 persist_failed` on persistence errors in `/v2/admin/customers/{last4}/adjust` (add/reduce) and `reset-devices` (with in-memory rollback).
- `backend/work_unit_8_test.go` *(new)*: Added `TestWU8DeviceTierGrantsDurationsAndRenewal`, `TestWU8TrialPreservationAndConversion`, `TestWU8UpgradeDowngradeGrandfatheringAndRefundGuard`, and `TestWU8PartialCreditCrashRecoveryAndLegacyCompat`.

### Verification results (run from `backend/`)
- `go vet ./...` → **exit `0`**
- `go build ./...` → **exit `0`**
- `go test -v -count=1 -timeout 30s -run '^TestWU8' ./...` → **exit `0`** (`4/4 PASS`, `2.429s`)
- `go test -count=1 -timeout 60s ./...` → **exit `0`** (`ok github.com/otsi/neverdark/backend 6.913s`, `ok github.com/otsi/neverdark/backend/cmd/neverdark-node-sync 2.214s`)

### Still requiring owner approval / separate operations
1. Authoritative `TierPrices` values for `(1, 3, 5, 10 devices) × (1m, 3m, 12m) × (sbp, usdt, ngn)`.
2. Deployment of unified backend binary, setting `TELEGRAM_ADMIN_CHAT_ID`, publishing Android `2.0.0+4074+` across all update channels, and backed-up archival of duplicate `system` audit entries in production `payments.json`.
3. Owner decision on retiring the 3 obsolete Blueprint-mode assertions in `app/test/pay_blueprint_flow_test.dart`.
4. Note: `POST /v2/admin/customers/{last4}/adjust` updates expiry directly (preserving existing Owner Console contract) and does not create payment ledger rows; owner day-adjustment receipt/audit tracking and reconciling the deployed `+7d` Owner Console UI vs source `+/- Days` control remain separate follow-up items.


## 22. Work Unit 9: Owner Console Contracts, XSS Fix, Persistence Hardening & TierPrices Settings (2026-12-26)

Implemented the core WU9 defects across backend, Owner Console, App currency guard, and backup script. **Repository code only** — no production/staging changes, no deployments, no APK publication, and no real Telegram sends.

### Files changed
- `backend/pay_http.go`:
  - Wrapped `GET /v2/admin/claims` as `{"claims": [...]}` and `GET /v2/admin/unmatched` as `{"unmatched": [...]}` to match Owner Console expectations.
  - Fixed `PUT /v2/admin/settings` to deep-copy and persist `TierPrices` (preserving existing `TierPrices` when omitted).
- `backend/pay_orders.go`:
  - Added `TierPrices` validation (allowed device tiers `1/3/5/10`, plans `1m/3m/12m`, ways `sbp/usdt/ngn`, positive values) and in-memory rollback in `UpdateSettings()` on save failure.
  - Updated `ReconcileDurableReceipts()` to accept historical Blueprint mirrored `PayOrder` records where `Devices == 0` while the durable receipt carries `DeviceLimit > 0` and `PlanCode != ""`.
- `backend/pay_ext.go`:
  - Removed duplicate direct Telegram claim sending from `wirePayNotify()` (durable `PayNotification` outbox is the single notification path; logs a visible warning when `TELEGRAM_ADMIN_CHAT_ID` is unset).
  - Hardened `NewPayCodeStore` (`LoadErr` on corrupt/unreadable JSON), atomic `saveLocked()` returning errors, `CreateBatchErr()`, `Void()` rollback on save error, and idempotent `Redeem()` via durable `ApplyDayGrantForOrder("code:"+c.ID, ...)`.
  - Updated `GET /v2/admin/customers` (`deviceAllowance`, `revoked`), added `GET /v2/admin/customers/{last4}` (safe detail with `entitlementEvents`, no full key), rejected ambiguous last-4 suffixes with HTTP `409 ambiguous_suffix`, wired `adjust` through durable `ApplyAdjustmentForEvent()` (preserving `TRIAL` `PlanCode`, requiring reason, idempotent via `idempotencyKey`), and audited `reset-devices` with rollback on write failure.
- `backend/store.go`:
  - Made `NewStore()` fail closed on corrupt JSON in `state.json`.
  - Added `EntitlementEvent` journal in `PersistedState`.
  - Added `RegisterAccountWithTrialErr()` (atomic account + `TrialDevices` + `trial` event with rollback on failure) and `ApplyAdjustmentForEvent()` (signed bounded non-zero adjustment, mandatory reason, idempotency, rollback on failure).
- `backend/admin_ui.go`:
  - Added `esc()` HTML escaping across claims, unmatched payments, orders, customers, and customer detail (fixes stored XSS via `claimNote`).
  - Reconciled API/UI contracts (`claims` flat/nested, `unmatched.id` on Match & Confirm).
  - Completed customer table with `Status`, real `deviceAllowance`, `Open`, `+7d`, `-7d`, `+/- Days`, `Reset Devices`, and `Revoke Key`.
  - Added response/error checking and `alert()` feedback on every owner action.
- `app/lib/features/pay/checkout_plan_screen.dart`:
  - Stopped mapping `USD` (or unknown currencies) to `sbp`; returns empty way and disables payment when currency is unsupported.
- `deploy/backup-payments.sh`: Added `pay_blueprint.json` and `telegram_bot_state.json`.
- `backend/work_unit_9_test.go` *(new)*: Added `TestWU9AdminContractsAndXSSDefense`, `TestWU9TierPricesSettingsPersistenceAndValidation`, and `TestWU9PersistenceFailClosedTrialAdjustCodesAndLegacyBP`.

### Verification results
- Backend (`backend/`):
  - `go vet ./...` → **exit `0`**
  - `go build ./...` → **exit `0`**
  - `go test -count=1 -timeout 60s ./...` → **exit `0`** (`ok github.com/otsi/neverdark/backend 6.295s`, `ok github.com/otsi/neverdark/backend/cmd/neverdark-node-sync 1.609s`)
- App (`app/`):
  - `flutter test --no-pub test/unified_payment_flow_test.dart test/telegram_link_card_test.dart test/menu_tree_test.dart` → **exit `0`** (**12/12 PASS**).
  - `CGO_ENABLED=1 go test -race ./...`: unavailable on this host (no `gcc`).

### Remaining items (not yet completed in this pass)
- Full `PayOrder` HTTP `Idempotency-Key` persistence + secure-storage retry in App (`POST /v2/orders`).
- Enforcing `Revoked` across all remaining auth/subscription/node endpoints without deleting historical account records.
- Owner-reviewed refund state machine for device-tier plan grants (currently fails closed with `ErrRefundNeedsManual`, now surfaced visibly in Owner Console).
- Retiring remaining legacy `/v1/payments/*` mutating routes at code level (currently gated by `DISABLE_LEGACY_V1_PAYMENTS=true` in production) and updating stale `app/test/pay_blueprint_flow_test.dart`.
- Persisting per-IP trial abuse limits to disk (hashed IP).
- Production Passenger hosting limitation (300s idle recycle) remains an operations blocker for long-poll Telegram workers.

## 23. Work Unit 10: V2 Idempotency, Soft Revocation, Owner-Reviewed Refunds, Legacy 410 & Persistent Trial IP Cap (2026-12-26)

Completed the WU10 payment, account-access, and entitlement integrity items across backend and App. **Repository code only** — no production/staging changes, no deployments, no APK publication, and no real Telegram sends.

### Files changed
- `backend/pay_orders.go`:
  - Added `IdempotencyKey`, `ReqFingerprint`, `RefundStatus`, `RefundRef`, and `RefundDecision` on `PayOrder`, plus `ErrIdemConflict`.
  - Added `CreateOrderWithIdempotency()` (account-scoped, re-checked under `s.mu` for concurrency, returns existing order on matching fingerprint, `ErrIdemConflict` on mismatch, rolls back on save failure).
  - Enforced `IsAccountRevoked()` inside `createOrderCore()` so revoked accounts cannot create orders.
  - Added `RefundReview()` requiring explicit external refund confirmation, external reference, reason, and `"preserve_entitlement"` decision before marking `PayRefunded` and appending a negative `refund` ledger entry (without confirmation, records `refundStatus="review_required"` and leaves order `PayActive`).
- `backend/pay_http.go`:
  - Wired `Idempotency-Key` header in `POST /v2/orders` (`201` created / `200` replayed / `409` conflict).
  - Mapped `ErrIdemConflict` and `ErrRefundNeedsManual` to HTTP `409` and `ErrAccountRevoked` to HTTP `403`.
  - Added `POST /v2/admin/orders/{id}/refund-review`.
- `backend/store.go`:
  - Added `ErrAccountRevoked`, `IsAccountRevoked()`, and `TrialIPDaily` (keyed-HMAC `"YYYY-MM-DD:<hmac>"`; raw IP never persisted).
  - Added `RegisterAccountWithTrialAndIPErr()` atomically persisting account, `TrialDevices`, `trial` event, and `TrialIPDaily` with full rollback on failure (and denying trials for empty `deviceID` to match `DeviceHadTrial("")`).
  - Hardened `GetAccount()`, `RemoveDevice()`, `CreateVoucherErr()`, and `RedeemVoucher()` to enforce `Revoked`, roll back on write failure, and record durable `GrantReceipt` + `EntitlementEvent` (`"voucher:"+code`).
  - Removed `acc.Revoked = false` from `ApplyPlanGrantForOrderWithDuration()` and blocked revoked accounts in both `ApplyPlanGrantForOrderWithDuration()` and `ApplyDayGrantForOrder()`.
- `backend/pay_ext.go`:
  - Converted `revokeAccountBySuffix()` to **soft revocation** (`acc.Revoked = true`, preserves Account record, orders, and receipts; records `revoke` `EntitlementEvent`; idempotent on repeat; rolls back on write failure).
  - Added `restoreAccountBySuffix()` and `POST /v2/admin/customers/{last4}/restore` (requires explicit owner reason, records `restore` event).
- `backend/server.go`:
  - Retired legacy `/v1/payments/*` mutating routes at code level (`410 Gone` regardless of `DISABLE_LEGACY_V1_PAYMENTS`); kept historical read endpoints (`/v1/payments/orders`, `/v1/admin/orders`).
  - Wired `handleRegister()` to `RegisterAccountWithTrialAndIPErr()` returning HTTP `500` on persistence failure.
- `backend/subscription.go`: Rejected revoked accounts on `/sub/` subscription URLs.
- `app/lib/data/pay_api.dart`: Sent `Idempotency-Key` header in `createOrder()`.
- `app/lib/features/pay/pay_controller.dart`: Persisted pending idempotency signature & key in `FlutterSecureStorage` before calling `POST /v2/orders`; clears key only on success or definitive 4xx rejection (retains on timeout/408/429/5xx).
- `backend/server_test.go`: Updated legacy `/v1/payments/*` mutation tests to assert `410 Gone` (preserving store-level `CompleteOrderWithTx` replay protection).
- `backend/work_unit_10_test.go` *(new)*: Added `TestWU10V2OrderIdempotencyAndConcurrency`, `TestWU10SoftRevocationAndEnforcement`, `TestWU10RefundReviewAndLegacyRetirement`, and `TestWU10PersistentTrialIPAndVoucherHardening`.

### Verification results
- Backend (`backend/`):
  - `go vet ./...` → **exit `0`**
  - `go build ./...` → **exit `0`**
  - `go test -count=1 -timeout 60s ./...` → **exit `0`** (`ok github.com/otsi/neverdark/backend 7.049s`, `ok github.com/otsi/neverdark/backend/cmd/neverdark-node-sync 1.132s`)
- App (`app/`):
  - `flutter test --no-pub test/unified_payment_flow_test.dart test/telegram_link_card_test.dart test/menu_tree_test.dart` → **exit `0`** (**12/12 PASS**).
  - `CGO_ENABLED=1 go test -race ./...`: unavailable on this host (no `gcc`).

### Remaining follow-ups
- Legacy test file `app/test/pay_blueprint_flow_test.dart` still holds 3 obsolete Blueprint-mode expectations (`useBlueprint == true`).
- Owner Console HTML buttons for the new `POST /v2/admin/orders/{id}/refund-review` and `POST /v2/admin/customers/{last4}/restore` endpoints can be added as a small UI follow-up.
- Production Passenger hosting limitation (300s idle recycle) remains an operations blocker for long-poll Telegram workers.
