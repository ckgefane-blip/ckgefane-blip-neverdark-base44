# NEVERDARK VPN: Brief for Claude Code

Written 2026-12-03 by the previous agent (Antigravity/Gemini). The user is passing the project to you because that agent's usage limit is low, and will return to it occasionally.

**Read first:** `D:\OTSI-Workspace\NEVERDARK\HANDOVER.md` has the file map, the build/deploy/ADB runbook, and the six bugs already fixed. This brief adds context, the payment-system audit, open work, and working conventions. Where the two overlap, this file is newer.

---

## 1. What the project is
NEVERDARK is a paid VPN product for users in Russia, with Nigerian and other users too.
- **Android app** (Flutter + Kotlin `VpnService`) running an embedded Xray-core + tun2socks engine built from Go.
- **Go control plane** at `https://api.otsi.cc`: accounts, plans, node directory, signed policy, sessions, telemetry, payments, admin UI.
- **Exit nodes** (VPS running Xray with VLESS + Reality). Only one exists so far.
- Payments are **manual and owner-confirmed**: the customer pays by SBP (RUB) transfer, taps "I paid", and the owner confirms in the admin panel. Only **1 month in RUB via SBP** is sold (Solo 1 device 149.99, Plus 3 devices 359.99, Family 5 devices 524.99, Max 10 devices 899.99); 6- and 12-month plans show "coming soon"; USDT/TRC20, NGN, hosted checkout and Telegram Stars are not offered.

Workspace root: `D:\OTSI-Workspace\NEVERDARK`
- `backend/` Go control plane
- `transport-manager/` Go tunnel engine, compiled to an AAR with gomobile
- `app/` Flutter + Android
- `releases/neverdark-vpn/app-release.apk` latest build
- `HANDOVER.md` runbook

The VS Code/agent workspace is `D:\OTSI-Workspace\VIE-Engine-v2`, which is unrelated to this project. Don't edit it.

## 2. Current state (verified)
- **App version `2.0.0+29`** is installed on the user's phone and live at `https://otsi.cc/downloads/neverdark-vpn/neverdark-vpn-release.apk`.
- **Verified on the phone:**
  - It connects and shows `SG · 153.79.248.191 · R1`.
  - `ifconfig.co`, `ipinfo.io/json` and `speed.cloudflare.com` load through the VPN.
  - Gosuslugi (`ru.rostel`) opens with no VPN warning, because Ghost Split bypasses it.
  - I did not measure actual throughput. `speed.cloudflare.com` loaded, but the test was never run.
- **Control plane** health: `https://api.otsi.cc/health`.
- **Exit node `sg-01`** is `153.79.248.191` (SSH port `22022`), with rungs R1 (`:443` Reality + vision) and R3 (`:8443` xhttp).
- **There is one exit node, which is a single point of failure.** Adding Gateway #2 is the top blocker before open paid sales.
- Tests: backend `go test` 22/22, transport-manager 6/6, `flutter analyze` has 0 errors (9 deprecation infos), widget test 1/1. These were run before the latest changes. Re-run them after any edit.

## 3. Open work, in priority order

### P0: Gateway #2 (Europe)
- Oracle Cloud failed: no SMS arrived during signup.
- The user then tried AWS. Account ID `169406897533` appears in their console URL, but the sign-in page said no account exists for `otsiscoutlab@gmail.com` as the root user. The real root email is unknown. `OTSI ScoutLab` is only the account label. Ask the user.
- Alternatives if AWS stays blocked: Hetzner, Vultr or Spaceship in the EU.
- If AWS works, prefer Lightsail (~$5/month, 2 TB transfer). EC2 free tier only includes about 100 GB of outbound traffic.
- Provision Ubuntu 24.04 and open `:443`, `:8443` and SSH. Install Xray with R1 and R3. Apply the same hardening as `sg-01` (BBR, TCPMSS clamp, systemd `Restart=always`, ufw, fail2ban, unattended-upgrades). Register both rungs through the control plane with a matching `countryCode`. Test switching and failover on the phone.
- The SSH details for `sg-01` are not in these notes. Find out how it was set up before building a second node. Do not assume keys.

### P1: Finish the payment audit and fix findings (section 4)

### P2
- Run one real end-to-end purchase test: create order, claim, owner confirms, days added, nodes unlock.
- Run a soak test across several Android devices, Wi-Fi/mobile handoffs and captive portals (the Resume VPN notification action).
- Optional: residential/ISP-IP exits if the user wants to promise Netflix/streaming. Don't advertise streaming until then.

## 4. Payment system audit (partial, nothing fixed yet)

**Architecture:**
- Customer routes `/v2/payment-card`, `/v2/orders` (create, get, claim, extend, void) live in `pay_http.go`.
- The state machine is in `pay_orders.go`: created, claimed, partial, active, expired, rejected, refunded, void.
- Extensions are in `pay_ext.go`: hashed gift/trial codes, admin overview, customers, nodes.
- Auth is in `pay_auth.go` (`PayRoleAuth`).
- State persists atomically to `data/payments.json`.
- The ledger is append-only and the audit log is recorded.
- `seedPaySettingsFromEnv` rewrites receiver details from env vars on every boot.

**Verified live on `api.otsi.cc`:**
- `/v2/payment-card` serves the owner-approved catalog: 1 month, RUB, SBP only — Solo (1 device) `149.99`, Plus (3) `359.99`, Family (5) `524.99`, Max (10) `899.99`. 6- and 12-month plans show "coming soon"; USDT/TRC20 and NGN are no longer sold.
- Creating and voiding an order was verified for SBP. Amounts get unique kopecks so the owner can match payments.
- `/v2/admin/claims` returns `401` without the secret.
- The legacy `/v1/payments/*` routes return `404` (`DISABLE_LEGACY_V1_PAYMENTS` is evidently set). Keep it that way.

**Findings:**
1. **CRITICAL, resolved by owner decision: USDT is no longer sold.** The old USDT rails carried placeholder values (a dummy Bybit UID and TRC20 address from the previous agent's test environment), so a customer paying USDT could have sent money to the wrong place. Owner rules now limit sales to 1 month RUB via SBP, so the USDT/TRC20/NGN settings must stay disabled and any leftover placeholder must never be shown to a customer. Ask the user to confirm the SBP (Alfa-Bank) details are the real ones before enabling SBP.
2. **Admin lockout bypass (medium).** `PayRoleAuth` takes the IP from the first `X-Forwarded-For` value, which a client can set. Rotating it evades the 10-failures-per-10-minutes lockout. Trust the header only from the known proxy, or use the socket peer address. Also check whether `ADMIN_TOTP_SECRET` is set on production. TOTP is only enforced if it is set.
3. **Legacy v1 code is dangerous if re-enabled.** `handleVerifyTx` accepts any successful on-chain hash as payment without checking recipient or amount. `handleMarkOrderPaid` and `handleOrderStatus` need no auth. `handleAdminListOrders` and `handleAdminApproveOrder` compare the admin secret with plain `!=` instead of a constant-time compare. Consider deleting the v1 payment handlers, the matching `ControlPlaneClient` methods, and the unused `_CheckoutSheet` in `app.dart`.
4. **Overpayment tolerance:** `payWays` `Tol` treats a 5 RUB overpayment as exact for SBP, which is negligible against a 149.99 RUB plan. The old 1 USDT tolerance against a 3 USDT plan was the real risk and went away with USDT. Review only if another currency is ever added.
5. **Manual confirmation latency.** Delivery speed depends on the owner confirming. The Telegram alert on a claim only fires if `TELEGRAM_BOT_TOKEN` and `TELEGRAM_ADMIN_CHAT_ID` are set. Not verified on production. Consider an auto-check of SBP transfers (recipient, amount) to speed this up.
6. **Possible trial farming (unverified).** `/v1/accounts/register` is open and unauthenticated, and a fresh account in the app showed 3 days remaining. `store.go` `RegisterAccount` was not read. Check whether re-registering gives unlimited trials, and rate-limit it.

**Not yet reviewed:** `store.go` (`CompleteOrder`, `CompleteOrderWithTx`, `ExtendAccount`, concurrency), `payments.go` beyond line 120, `telegram_bot.go`, `landing_ui.go`, the admin UI payments page, the `pay_*_test.go` coverage, and a full claim, confirm, activate run on live. The live run needs the admin secret. Ask the user and never print it.

**Test data left on live by the previous agent:** four voided orders and test accounts `pay_audit` and `diag_check`. Harmless, but delete them if you want clean data.

## 5. Environment and gotchas
Commands are in `HANDOVER.md` section 5. Highlights:
- **OS and shell:** Windows with PowerShell. The tools are at `D:\DevTools\` (go, flutter, gopath, gocache, gradle_home, pub_cache). The Android SDK is at `D:\OTSI-Workspace\VPN-Project\_toolchains\android-sdk`. Use NDK `28.2.13676358`, because `27.2.12479018` fails with gomobile.
- **gomobile:** pass `-target="android/arm64,android/arm"` in quotes. Unquoted, PowerShell splits at the comma and the command fails.
- **Deploy backend:** `scp -O` the binary, and run `ssh` as a separate command. Chaining them has failed before. The host is `sfbhenfezi@66.29.148.78` on port `21098` with key `C:\Users\Oruaroghene\.ssh\otsi-pms`. After the swap, run `pkill`, then `touch /home/sfbhenfezi/otsi-vpn/tmp/restart.txt`.
- **APK upload** takes a few minutes for ~116 MB. Verify with `curl.exe -sI https://otsi.cc/downloads/neverdark-vpn/neverdark-vpn-release.apk` (expect `200` and the new `content-length`).
- **ADB:**
  - The phone's wireless-debugging port changes. It was `192.168.1.67:40445`, and `42829` appeared earlier. Ask the user for the current one.
  - Run `adb connect` at the start of each command, since the daemon resets between calls.
  - Don't run two adb commands in parallel.
  - Don't capture screenshots with PowerShell `>`, which corrupts the PNG. Use `adb shell screencap -p /sdcard/x.png` then `adb pull`.
  - The first streamed install sometimes fails. Retrying works.
  - Disconnects usually mean the user's phone dropped wireless debugging.
- **Don't regress these fixes** (details in `HANDOVER.md` section 4):
  - IPv4-only TUN.
  - The `"CONNECTED"` check after `notifyNetworkChange()`.
  - SOCKS5-proxied egress check.
  - R1 preference.
  - MTU 1380 and the 20 s watchdog.

## 6. Working with this user
- The user is the owner and operator and works late, often in short messages. They get frustrated when the agent is slow, idle, or only reports instead of acting.
- They explicitly want you to **test on their phone yourself** (first-hand) rather than asking them to test.
- They expect every new APK to be **uploaded to `otsi.cc`** and verified.
- Be honest about what is verified and what isn't, and about anything needing paid external servers (Gateway #2, residential exits, soak testing). Don't claim "production ready" while there is one exit node.
- Never print secrets: `ADMIN_SECRET`, `CONFIRMER_SECRET`, keystore passwords, SSH keys, `neverdark.env`, account keys.
- Browser work (AWS console, etc.) goes through the browser subagent. Never solve or bypass CAPTCHAs, SMS or 2FA gates. Tell the user and let them complete those.
- Pay attention to "Zuma": the user sometimes sends messages meant for a different assistant. Ask if a message seems unrelated.

## 7. Suggested first actions
1. Ask the user to confirm the real SBP receiving details (phone, bank, recipient) (finding 1), then fix the server env or settings.
2. Ask for the root email or IAM details for AWS, or choose another EU VPS provider, then build Gateway #2.
3. Fix the admin auth `X-Forwarded-For` issue and decide on deleting the v1 payment handlers.
4. Read `store.go` and check the registration/trial and entitlement logic.
5. Run a full purchase test end to end.
6. Update `HANDOVER.md` as things change.
