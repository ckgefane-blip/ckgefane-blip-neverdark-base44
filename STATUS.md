# NEVERDARK NEXUS — Project Status

Last updated: 2026-12-23

## Verified Baseline (2026-12-23)

| Component | Verified Status | Evidence |
|---|---|---|
| Production VPN (`TECNO_CI6n`, User `0`, `2.0.0+4071`) | **PASS** (London `178.128.41.48`, Sweden `51.20.41.32`, Auto, Switching, Reconnect, Lockscreen, Extended 5.5m+, DNS, Browsing, Payment-off) | Live phone ADB + Chrome verification (`HANDOVER.md` §9); Wi-Fi/mobile handoff blocked (`MTS RUS` data `OUT_OF_SERVICE`) |
| `nexus/connectip` (default build) | **PASS** (`TestBridgeEnforcesAssignedGatewayAddresses`, `TestHTTP3ConnectIPCarriesIPv4AndIPv6`) | `go test -count=1 ./...` |
| `nexus/protection` (default build) | **PASS** (`TestProtectionRequiresFreshEvidenceForCurrentGeneration`, `TestProtectionIgnoresOutOfOrderAndFutureObservations`) | `go test -count=1 ./...` |
| `nexus/connectip` (`http2` + `ladder`) | **PASS** (`TestHTTP2FallbackCarriesPacket`, `TestLadderPrefersHTTP3WhenBothListen`) | `go test -count=1 ./...` |
| `transport-manager` (Xray-core + tun2socks) | **PASS** (`10.318s`, plus all 9 `nexus/*` packages) | `go test -count=1 ./...` (`2026-12-18`) |
| `backend` (Go control plane) | **PASS** (`9.149s`, deployed `api.otsi.cc` + staged `gb-01`) | `go test -count=1 ./...` (`2026-12-23`) |
| `app` (Flutter Android) | **PASS** (`37/37` tests, App payment audit fixes + `pay_blueprint_flow_test.dart` + `vpn_status_test.dart`) | `flutter test --no-pub` (`2026-12-23`) |

---

## Work Packages

| Package | Title | State | Evidence / Notes |
|---|---|---|---|
| **0** | Specification and test vectors | **Done** | `specs/nexus/*`, `nexus/connectip/spec_vectors_test.go` (`PASS`) |
| **1** | Lab deployment and end-to-end proof (`178.128.41.48` / DigitalOcean) | **Done** | [package-01-lab-e2e.md](reports/nexus/package-01-lab-e2e.md) — Egress `178.128.41.48`, IPv6 `BLOCKED_OK`, 10MB `12.4 MB/s` vs WG `27.7 MB/s`, ping `3.55 ms` vs WG `2.59 ms` |
| **2** | Multi-session gateway | **Done** | [package-02-multi-session-gateway.md](reports/nexus/package-02-multi-session-gateway.md) — `nexus/gateway` + `cmd/nexus-gateway` (`PASS`, Linux build OK) |
| **3** | Production ladder and HTTP/2 fallback | **Done** | [package-03-ladder-and-http2.md](reports/nexus/package-03-ladder-and-http2.md) — `DialLadder` + `http2` `PASS`, `cmd/nexus-gateway` dual UDP+TCP |
| **4** | Backend control plane (CSR, certs, revocation, heartbeat) | **Done (lab-grade)** | [package-04-backend-control-plane.md](reports/nexus/package-04-backend-control-plane.md) — backend tests `PASS`; in-memory state, CA key custody and prod deploy pending |
| **5** | Android integration (`StartNexus` behind feature flag) | **Done in code/build; HUMAN-GATED device test** | [package-05-android-integration.md](reports/nexus/package-05-android-integration.md) — Keystore signer, cert-carried address, verified-egress Connected; all tests `PASS`, release APK `99.6 MB` (`--target-platform android-arm,android-arm64`, `118.3 MB` was `x86_64` Flutter libs); never run on a phone |
| **6** | Hostile-network lab (`netns` + `tc`) | **Done** | [package-06-hostile-lab.md](reports/nexus/package-06-hostile-lab.md) — clean/5%/10%/UDP-block(H2 `7.08 MB/s`)/3s+12s outage/`2Mbit+100ms` (`0%` loss, `205.5 ms`) PASS; `300ms+100ms` data-plane not re-tested |
| **7** | Windows privileged service & Wintun | **Done (code/build)** | [package-07-windows-service.md](reports/nexus/package-07-windows-service.md) — `tun_windows.go`, `nexus/winservice` (`PASS`), `nexus-windows-service.exe` builds; live Wintun/SCM requires Admin |
| **8** | Engine ladder, local memory and Network X-ray | **Done** | [package-08-engine-ladder-xray.md](reports/nexus/package-08-engine-ladder-xray.md) — `nexus/ladder` (`PASS`: `LocalMemory`, `SwitchGuard`, `RunNetworkXRay`, make-before-break) |
| **9** | Recipe Packs, Lifeline channels and Lifeline Share | **Done** | [package-09-recipe-packs-lifeline.md](reports/nexus/package-09-recipe-packs-lifeline.md) — `nexus/recipes` + `/v1/nexus/recipes` (`PASS`) |
| **10** | Throttle Shield and moving-target endpoints | **Done** | [package-10-throttle-shield.md](reports/nexus/package-10-throttle-shield.md) — `nexus/shield` (`PASS`: `ThrottleDetector`, `EndpointRotator`, `SeqDeduplicator`) |
| **11** | Recipe Atlas | **Done** | [package-11-recipe-atlas.md](reports/nexus/package-11-recipe-atlas.md) — `/v1/nexus/atlas` + `/summary` (`PASS`, PII filter + cohort `>= 20`) |
| **12** | Volunteer blind relays (design & legal memo first) | **Done (code/memo); HUMAN-GATED legal** | [package-12-blind-relays.md](reports/nexus/package-12-blind-relays.md) — `nexus/relay` (`PASS`, allowlist-only) + `08-volunteer-blind-relays-and-legal-memo.md` |
| **13** | NeverDark Promise and public reliability ledger | **Done (code/spec); HUMAN-GATED finance/legal** | [package-13-promise-ledger.md](reports/nexus/package-13-promise-ledger.md) — `/v1/nexus/ledger` + `EvaluatePromiseCredit` (`PASS`) |
| **14** | NEXUS Weave (research track) | **Done (research)** | [package-14-nexus-weave.md](reports/nexus/package-14-nexus-weave.md) — `nexus/weave` MinRTT + XOR FEC (`PASS`) |

---

## Human-Gated Release Gates

| Gate | State | Owner / Notes |
|---|---|---|
| Independent review of cryptographic & protocol design | **HUMAN-GATED** | Requires external reviewer |
| Independent penetration test | **HUMAN-GATED** | Requires external pentester |
| Written hosting provider permission for commercial VPN | **HUMAN-GATED** | DigitalOcean / Spaceship |
| Legal review per hosting/sales country & volunteer relays | **HUMAN-GATED** | Legal counsel |
| Finance & consumer-terms review of NeverDark Promise | **HUMAN-GATED** | Finance / legal |
| Field tests on real ISPs & phones | **HUMAN-GATED** | Owner verification |
