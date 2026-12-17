# Package 5 Completion Report: Android Integration (behind a flag, default OFF)

**Date:** 2026-12-07
**Status:** **Done in code and build; NOT verified on a phone** (device test is HUMAN-GATED, see below)

## What was built
- **Keystore identity (`NexusEngine.kt`):** ECDSA P-256 key generated inside the Android Keystore (StrongBox when available, software-Keystore fallback). The private key never leaves it. Go receives only the public key and a signing callback (`NexusSigner`).
- **Go side (`nexus_signer.go`, `nexus_android.go`):** `NexusCreateCSR` builds the CSR through the callback; `StartNexus` pairs the control-plane certificate with the Keystore signer, rejects a certificate that does not match the key, has no tunnel address, or is expired, and takes the tunnel address from the certificate. `StartNexusLab` is kept and shares one session routine.
- **Single address authority:** the backend writes the assigned address into the device certificate (IP SAN, pool from `NEXUS_TUNNEL_CIDR`, default `198.51.100.0/24` to match the gateway `-pool`, collision-free). The gateway now uses that address (`Router.assignAddress`, `IPPool.Reserve`) and rejects addresses outside the pool, the gateway address, broadcast, or held by another device. This closes the pool mismatch noted in Package 4.
- **Backend:** register response also returns `gatewayCaPem` (operator-provided public file `nexus_gateway_ca.pem`) and `gateway` (`NEXUS_GATEWAY_ENDPOINT`). Server flag `NEXUS_ENABLED` defaults off; the app refuses to provision if the server flag is off.
- **Service (`NeverdarkVpnService.kt`):** NEXUS is attempted only if the local flag is on AND a valid certificate is stored. Connected is shown only after a request through the tunnel returns an egress IP equal to the gateway address (3 attempts). On any failure the Xray-core path runs unchanged. The Xray-core and tun2socks code path was not altered, apart from releasing an idle NEXUS TUN descriptor before it takes over after a failed NEXUS attempt.
- **IPv6:** `::/0` is routed into the tunnel and dropped (gateway is IPv4-only), so IPv6 cannot leak. This is by design, not yet tested on a phone.
- **Flag plumbing:** `nexusSetEnabled`, `nexusState`, `nexusProvision` on the method channel and in `AndroidVpnBridge`. No UI calls them, so production behaviour is unchanged.

## Tests (all run, all passing)
- `transport-manager`: `go test ./...` PASS, including `TestNexusKeystoreSignerCSRAndMutualTLS` (a real TLS 1.3 mutual handshake where the client signs only through the callback) and `TestNexusCredentialRejectsWrongKeyAndMissingAddress`.
- `nexus/gateway`: PASS, including `TestCertificateAddressIsHonouredAndValidated`.
- `backend`: PASS (cert carries the assigned IP; second device gets a different one).
- `flutter test`: 26/26 PASS. `flutter analyze` on the bridge: no issues.
- `flutter build apk --release`: built, 118.3 MB. Kotlin compiled against the new AAR.

## Not measured / known gaps (not hidden)
- **Never run on a phone.** Whether Android accepts the `::/0` route with no IPv6 address, StrongBox behaviour, and real connect time are unknown until a device test.
- **APK is 118.3 MB versus 104.5 MB in production.** Not checked why; do not ship this build until the size is understood.
- **Debug builds use a separate stale AAR** (`app/android/app/src/debug/libs/transport_manager.aar`); I did not change it. Only release builds contain NEXUS.
- **Break-before-make on reconnect:** the NEXUS watchdog re-runs the start routine, which closes the TUN before opening the new one, so there is a short exposure window. Make-before-break belongs in Package 8.
- Android uses the HTTP/3 carrier only; the HTTP/2 fallback on Android arrives with the engine ladder (Package 8).
- Gateway must be an IP literal for now; certificate renewal is triggered by the app calling `nexusProvision` (nothing calls it automatically yet).
- No UI toggle exists. Turning the flag on needs a build or an owner-approved switch.

## HUMAN-GATED
Field test on the owner's phone (connect time, egress IP, YouTube, network switching). Evidence pack: this report plus the debug log lines `NEXUS starting`, `NEXUS verified: egress <ip>`.

## Rollback
Leave the flag off (default). To remove: delete the NEXUS branch at the top of `startTunnelInternal`. Xray-core path is unchanged.
