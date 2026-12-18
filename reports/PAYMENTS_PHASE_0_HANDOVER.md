# NEVERDARK payment system handover

Discovery record for 15 December 2026, Moscow time. Phase 0 is in progress. The owner has explicitly withheld approval for Phase 0B and will approve provisioning separately. Work from the user's latest written decisions and the blueprint.

## Read first

1. Open `C:/Users/Oruaroghene/Downloads/NEVERDARK Implementation Prompt v1.2.md`.
2. Then read `C:/Users/Oruaroghene/Downloads/NEVERDARK Payment System Blueprint v1.2.pdf`, especially the Phase 0 checklist and §4.3. These are reference documents. The conversation determines current authorization. The separate Nexus blueprint covers VPN migration and is historical context for this task.
3. Use [HANDOVER.md](../HANDOVER.md), [STATUS.md](../STATUS.md), [production launch](../deploy/PRODUCTION_LAUNCH.md), [Nexus specs](../specs/nexus), and [Nexus reports](nexus) to recover project history. Check dates and compare against the running build and deployment. The generic handover describes older builds.

## App and repositories

- Workspace is `D:/OTSI-Workspace/NEVERDARK/Antigravity workspace/NEVERDARK/menu-tree`. The discovery snapshot was clean at `863215f`, tagged `neverdark-payments-phase-0-baseline`. Branch `muse/menu-tree` was 15 commits ahead of its remote-tracking branch when checked. Preserve local history. Inspect status if this handover is the sole new local file.
- **4071** is the Android version code of the production APK on the TECNO, version `2.0.0+4071`. **2069** is an older launch baseline. **+55** is the Flutter source build suffix in [app/pubspec.yaml](../app/pubspec.yaml). Consult build scripts and installed package metadata before comparing the numbers across build lanes.
- [app/](../app) contains the Flutter app and Android/Kotlin integration. Package is `com.otsi.neverdark.neverdark_vpn`, activity `.MainActivity`. [transport-manager/](../transport-manager) is the Go-based Xray/tun2socks transport via gomobile. [backend/](../backend) is the Go control plane for accounts, devices, signed route policy, orders, admin and Telegram. [edge-worker/](../edge-worker) and [deploy/](../deploy) contain edge and deployment material. Distinguish control-plane reachability from actual VPN route and traffic checks.

## Owner decisions

- Single Telegram identity `@neverdark_vpn_bot`. Use Go, new files only, one poller. The live Go bot is confirmed. Do not start `bot.py`, call `getUpdates` separately, or run a second Go poller. The new-file-only integration seam is open. Inspect the existing handler and the way it is started before proposing how to attach new behavior.
- Keep the existing in-app SBP path as the main payment path. Future sale scope is 30-day prices, RUB plus Telegram Stars. Price Stars close to the RUB plan equivalents before a real Stars sale. Exact Stars pricing is pending. The current app has other currency and duration choices, which are relevant baseline observations.
- On downgrade, apply the lower cap immediately, preserve existing registrations through the old expiry, block new ones when the new cap is reached or exceeded, then keep the earliest registrations. No device picker in scope. A future implementation should make ties deterministic.
- Provisioning must derive entitlement from an order ID and a stored verified payment. Use an in-process Go function in Phase 0B if approved. Apply §4.3 conversion and verified payment ordering. The owner will separately approve the specification and atomic storage plan.

## Production deployment and Telegram evidence

- SSH confirmed that `api.otsi.cc` is served by the Go backend on Spaceship shared hosting, `server27.shared.spaceship.host`, through Passenger. App directory is `/home/sfbhenfezi/otsi-vpn/neverdark-backend`. Confirmed transport used `ssh -o BatchMode=yes -o ConnectTimeout=8 -p 21098 -i "$env:USERPROFILE/.ssh/otsi-pms" sfbhenfezi@66.29.148.78` with network approval from PowerShell. This records a key location only. No credential material belongs in the handover. Prefer narrow read-only checks and small output.
- DigitalOcean and AWS came up in the conversation. DigitalOcean, Nexus lab and VPN node documentation is separate from the verified deployment of the production API. Avoid assuming a single provider hosts the control plane and every VPN node.
- The running Go process was PID `1353969` at inspection. The Go poller startup marker was observed. A read-only Telegram `getMe` request using the token from that running PID's environment returned `True` and username `neverdark_vpn_bot`. Re-discover the PID if repeating. Keep the token out of terminal output, command arguments, shell history and chat. Return only the Telegram success flag and username. [Telegram getMe](https://core.telegram.org/bots/api#getme)
- [backend/telegram_bot.go](../backend/telegram_bot.go) handles `/start` by prefix. Bare or unrecognized start payload leads to an app checkout prompt. `/start <orderId>` creates an XTR invoice from the legacy `AmountCents/2` formula with a 150-Star fallback. The current handler acknowledges pre-checkout unconditionally and routes successful payments through legacy completion. `/help` and `/paysupport` are absent in the inspected source. These are descriptions of existing behavior. Confirm live revision when auditing changes.
- An earlier transcript pasted Bash and systemd commands into Windows PowerShell. Standalone echo lines printed after failed conditions, so they establish nothing about the server. Use the working SSH route or Linux host console for Linux commands.

## TECNO baseline

The device is `TECNO_CI6n`. Wireless ADB had active serial `192.168.1.64:36143` and a stale offline entry at port 32809. Rediscover serial on reconnect. Tests use an isolated Android user `NEVERDARK Phase 0`, ID 10. User 0 is the owner's original profile. Existing APK was enabled with `adb -s SERIAL shell pm install-existing --user 10 com.otsi.neverdark.neverdark_vpn`, then launched with `adb -s SERIAL shell am start --user 10 -n com.otsi.neverdark.neverdark_vpn/.MainActivity`. Avoid dumping account keys, payment details, or full UI/log captures into chat.

| Blueprint check | Result at handover |
| --- | --- |
| Clean app launch and home | Passed on build 4071 in a fresh Android user using the already-installed APK. VPN consent appeared. |
| Test account, sign-in and subscription | The app automatically created a throwaway trial. Settings → Account showed a three-day trial ending Friday 18 December and “This device.” It also showed an unexpected `1 of 0` device count. Existing-key restore is unverified. Preserve the throwaway account and keep its key local. |
| VPN connect, browser traffic, egress IP and disconnect | Connection attempt remained “Not connected” and offered “Fix connection.” The Android battery exemption prompt was declined during this run. Browser traffic, egress IP and disconnect remain unverified. |
| Server selection while disconnected and connected | Disconnected selection passed. Home showed Sweden after selection. The list showed Sweden and UK as available and Brazil and Canada as coming soon. Switching while connected and route verification remain pending. |
| Update, in-app payment and channel Pay Bot destinations | In-app Settings → Account → Choose plan reached the RUB SBP entry, labeled “SBP transfer by phone number.” Displayed Solo 1 at ₽149.99, Plus 3 at ₽359.99, Family 5 at ₽524.99 and Max 10 at ₽899.99. Build also displayed legacy USD, NGN, Crypto and longer durations. Update and downstream checkout destination remain unverified. The owner said the channel link is coming separately. Report the actual Pay Bot button href when supplied. |
| Owner Console loads and issues account | Pending. Trial was created in-app. Use authorized access only. Keep owner and test credentials private. |

No charge was placed. Device testing is paused until the owner explicitly clears further phone access. Separate an APK that launches in a fresh user from a reinstall or update test.

## Proposed provisioning contract for separate approval

`grantPaidOrder(ctx context.Context, orderID string) (GrantResult, error)`

- Input is the order ID. Resolve account, plan, provider transaction, amount, currency and effective paid time through the trusted order and verified payment ledger. Provider ingress authenticates the payment and stores the verification on the server. Match trusted provider, charge ID, order, exact amount and currency. A Telegram invoice link or pre-checkout callback alone is insufficient. The internal grant function has no public HTTP endpoint and takes no client-supplied entitlement or shared secret.
- Return persisted `orderId`, `planId`, `previousExpiry`, `expiresAt`, `deviceLimit`, `grandfatherUntil` and `grantedAt`. An exact retry after commit returns the saved result even if other legitimate orders have since changed the subscription.
- Distinguish `ORDER_NOT_FOUND`, `ACCOUNT_NOT_FOUND`, `PAYMENT_NOT_VERIFIED`, `PAYMENT_MISMATCH`, `PAYMENT_ALREADY_USED` for reuse across orders, and `NEEDS_REVIEW` for a late or ambiguous order. Storage/lock failures and an order queued behind an earlier verified payment are retryable. A rejected grant changes no entitlement. A valid grant changes only the intended account entitlement, device eligibility, and required ledger/idempotency records.
- **§4.3.** New or expired subscriptions get now +30 days. Active same-plan renewals get existing expiry +30 days. Active plan changes get now +30 days + remaining time × old monthly RUB price ÷ new monthly RUB price. Use exact price/time arithmetic and round the resulting expiry to the nearest minute in UTC. Example with 10 days left on Plus at ₽359.99 moving to Family at ₽524.99 yields about 36.86 days from the calculation time.
- Process verified payments sequentially by `paid_at` per account. Define a stable tie-break and check the account's last applied payment order under lock. Route out-of-order arrivals behind the applied sequence to review. On downgrade, record the previous expiry as the grandfather deadline for previously registered devices and enforce the lower cap for new devices immediately.

## JSON atomicity and backups

1. Acquire a per-account lock, plus a store-wide transaction lock covering every writer to the shared JSON file. Confirm the single-writer architecture or enforce cross-process exclusion before relying on a Go mutex under Passenger. Use a consistent lock order.
2. Read authoritative state under lock. Resolve/validate the order and verified payment, reject cross-order charge reuse, and return the original result if already applied. Stage the account, grandfathering, charge uniqueness and grant-result records in the same transaction. If verification persists separately, durably record it before the grant and reconcile verified-but-ungranted orders on retry. Verify how the legacy order storage and [backend/store.go](../backend/store.go) save path work before promising this property.
3. Before any granted mutation, make a restricted, byte-for-byte backup of the existing `state.json` under lock and fsync the backup and its directory. Abort the write if the backup fails. Then write a same-directory temporary file with restricted permissions, fsync it, atomically rename it over `state.json`, and fsync the parent directory. Publish the in-memory change only in agreement with the committed file. After an ambiguous post-rename failure, reload and check the persisted grant before retrying.
4. Cover exact replays, duplicate charge across orders, two simultaneous legitimate payments for one account, concurrent writes for separate accounts, unknown account/order, mismatch, out-of-order payment, downgrade at and after the grandfather deadline, backup failure, failures before rename and recovery after rename. Include restore verification and check no unrelated state changes.

## Hosting risk and off-host recovery

Spaceship shared hosting runs this Passenger web app. Shared hosting terms restrict standalone/unattached daemons, and shared resources include CPU/RAM limits. The observed poller proves it ran at inspection time. Continuous operation through Passenger inactivity/recycling and explicit permission for the poller and VPN services on this specific plan are unverified. Payment risks include missed/delayed updates during recycling, duplicate pollers during process overlap, resource throttling, and an inconsistent JSON file or double grant if more than one writer bypasses the transaction. Confirm the plan and provider's permission before treating this as steady-state payment infrastructure. [Hosting AUP](https://www.spaceship.com/legal/hosting-aup/) · [Shared hosting](https://www.spaceship.com/web-hosting/)

[deploy/backup-payments.sh](../deploy/backup-payments.sh) defaults to copying payment/state files on the same host and uses paths for a different deployment layout. A live schedule and successful off-host transfer are unverified. Provider backups are best effort under its policy. Proposed recovery uses an encrypted off-host pull over an authorized channel to independent restricted storage, with a consistent state/ledger snapshot, hash verification, retention and periodic isolated restore drills. The pre-write backup and encrypted off-host copy serve different purposes. No production backup configuration was changed. [Hosting AUP](https://www.spaceship.com/legal/hosting-aup/)

## Continue from here

1. After the owner clears phone access and agrees to the test setup, complete the remaining TECNO checks and record individual results. Keep tests on the throwaway account and stop the checkout before a real charge.
2. Read the Pay Bot button destination when the owner supplies the channel link or screenshot. Compare it to the confirmed bot identity and preserve SBP as the principal in-app path.
3. Report the full Phase 0 results, hosting gaps and proposed grant contract to the owner. The channel link, console access, plan-specific hosting permission and off-host backup evidence remain open inputs or verification items.
4. Wait for written Phase 0B approval and separate provisioning approval. Keep production unchanged during discovery. The only authorized test mutations so far were the isolated Android profile and throwaway trial.

## Owner Console extension and backup status

The existing TECNO test account in Android profile 10 ends in **CKZU**. Before the owner extension, the app showed 3 days remaining, displayed expiry 12/18 and reported `1 of 0` devices. The owner will add 30 days in Owner Console. Verify the new expiry in the app before starting the post-extension baseline. Then record connect, browse, VPN public IP, server switch while connected and disconnect individually. The channel link is still pending.

The app displays the device count against the API's `paidDeviceLimit` and substitutes 3 only for a null value. A supplied zero therefore displays as zero. Backend registration treats zero as a fallback cap of 3. The backend expiry-only extension changes `ExpiresAt` without setting `PaidDeviceLimit`. Existing checkout provisioning sets the paid device cap from the order. Confirm the displayed count after extension and report this separately from the effective cap.

The local backup ZIP packages the verified Git bundle for snapshot `863215f` and tag `neverdark-payments-phase-0-baseline` alongside this Markdown handover. The ZIP is stored under this thread's local Codex artifacts directory outside the repository.

## TECNO retest after Owner Console extension

The owner reported adding 30 days to CKZU. After an app restart, TECNO showed Trial, 3 days left (ends 12/18), and 1 of 0 devices. The phone did not show the reported extension. Connect entered reconnecting, then returned to Not connected with Fix connection. The picker listed Sweden and the UK. Sweden selection attempts exited with status 1. Browsing through the tunnel, public exit IP, switching while connected, and disconnecting from a working tunnel remain unverified. The owner reported an unresponsive screen after automated taps. Pause device input until the owner is ready. The cause of the touch issue is unverified.

The Owner Console screenshot shows 41 total, 5 active, and 0 trial. Verify how those groups are calculated before changing the counters. The owner requires a one-device trial cap. The account response exposes the raw cap, the app preserves an explicit zero, and the paid store helper falls back to three. The Owner Console extension updates dates without assigning a plan cap. Checkout grants assign the plan cap. Treat these as code findings pending live account verification.

Update this handover after each fix with the change, affected files, verification results, and remaining work. Phase 0B still requires written approval. No fix was deployed in this retest.

### TECNO owner profile restored

The TECNO was in secondary Android user 10 (`NEVERDARK`), with setup incomplete and Setup Wizard handling Home. At the owner's request, switched back to Android owner user 0 (`Awore`) and verified that it was active and that Home resolves to the TECNO launcher. No Android user was deleted. Owner confirmation of touch, app visibility, and notification shade is pending. Keep device testing paused until the owner confirms recovery and agrees to the test setup.

## CKZU connected baseline attempt after Owner Console extension

The owner reported adding 30 days to CKZU. On TECNO the app still displayed Trial, 3 days, and 1 of 0 devices (expected 1 of 1 for a trial). The Sweden and UK choices were visible. The Sweden connection attempt showed Reconnecting and then Not connected / Fix connection. Browsing through the VPN, public IP, switching servers while connected, and disconnecting an active tunnel remain unverified. The handset was back on its primary Android user. Keep Phase 0B gated on reporting the completed connected baseline.

## Phase 0 completion findings (2026-12-15)

### 1. TECNO connected baseline (`TECNO_CI6n`, Android user 0, `versionCode=4071`)
- **ADB discovery & status:** `192.168.1.64:36143` (and `:32809`) were offline; mDNS `_adb-tls-connect._tcp` rediscovered the device online at `192.168.1.64:37655` on Android user `0`.
- **Phone account UI vs backend `CKZU`:** On User `0`, `Settings -> Account` displayed `Trial`, `3 days left` (no `ends` date), `Devices: 1 of 3` / `YOUR DEVICES: 1 OF 3`, and `About: Version 2.0.0 · Build 39` (fallback `'39'` when `_installedAppBuild == 0` before `PackageInfo` populates, despite `dumpsys package` showing `versionCode=4071`). No `1 of 0` label appeared on User `0`. Meanwhile, live `/home/sfbhenfezi/private_vpn/neverdark-data/state.json` confirms account ending `CKZU` has `planCode: ""`, `paidDeviceLimit: None` (0), `expiresAt: 2027-01-17T11:50:26.883589142Z` (33 days from creation `2026-12-15T11:50:26Z`), `devicesCount: 1`, and `lastActive: 2026-12-15T12:14:28Z`. Connecting from Home used cached `_serverConfig` (`_refreshNodesBeforeConnect` hits `/v1/nodes` without `/v1/accounts/me`), so User `0`'s in-memory Account UI did not refresh from backend during Connect.
- **Connect (Sweden):** **PASS.** Tapping Connect on Home transitioned to `Connected · Xray · Connected to Sweden · Stockholm` with Android VPN key icon active.
- **Browse & exit IP (Sweden):** **PASS.** Chrome opened `https://api.otsi.cc/v1/egress` over the tunnel and returned `{"city":"Stockholm","country":"SE","countryName":"Sweden","ip":"51.20.41.32","ok":true}`, matching live `se-02` (`51.20.41.32`).
- **Switch server while connected (Sweden -> UK):** **PARTIAL / UI SWITCH ONLY.** Opening the picker while connected (`Sweden 63 ms`, `UK 64 ms`) and tapping `UK` (`London`) switched the app status to `Connected · Xray · Connected to United Kingdom · London` (`United Kingdom 64 ms`).
- **Browse & exit IP after switching (UK):** **FAIL.** Chrome hung loading both `https://example.com` and `https://api.otsi.cc/v1/egress` (~5% progress bar). `NeverdarkVpnService` logcat recorded repeated `Egress probe retry after: Read timed out` and `Watchdog probe failed: timeout` while the UI remained `Connected to United Kingdom · London`.
- **Disconnect & tunnel-off check:** **PASS.** Tapping the power circle disconnected to `Not connected` with no VPN key icon, `dumpsys connectivity` showed `wlan0` default route without `tun0`/VPN, and Chrome `https://api.otsi.cc/v1/egress` returned `{"city":"","country":"","countryName":"","ip":"95.25.182.248","ok":true}` (local ISP IP).

### 2. Version numbers (`4071`, `2069`, `+55`)
- `+55` is the Flutter source `versionCode` in [app/pubspec.yaml](../app/pubspec.yaml) (`version: 2.0.0+55`), while [backend/release_info.go](../backend/release_info.go) still has fallback `2.0.0+39`.
- [app/android/app/build.gradle.kts](../app/android/app/build.gradle.kts) sets `versionCode = flutter.versionCode` and notes Flutter's split-per-ABI multiplier (`1000 * ABI_VERSION + build`).
- Server release manifests (`/home/sfbhenfezi/otsi-vpn/apk-release.pre-2057.json`, `pre-2058`, `pre-2069`, `apk-release-2069.json`, `apk-release.json`) trace the sequence `48` -> `2057` -> `2060` -> `2069` (pinned Telegram post #4) -> `4071` (live `apk-release.json`, `releases/4071/`, and `deploy/landing.html`). `4071` and `2069` were built outside this checkout's `pubspec.yaml` (`+55`).

### 3. Trial/device-limit & Owner Console dashboard findings (read-only audit)
- **Device limit (`1 of 0` vs `1/3` vs `1 of 1`):**
  - [backend/store.go](../backend/store.go) `RegisterAccountWithTrial` sets `PlanCode: "TRIAL"` with `PaidDeviceLimit: 0`. `GetAccount` treats `PaidDeviceLimit == 0` as `3` instead of `1` for `TRIAL`. `ExtendAccount` updates `ExpiresAt` without setting `PaidDeviceLimit` or `PlanCode`.
  - [backend/server.go](../backend/server.go) `accountPayload` returns `"paidDeviceLimit": acc.PaidDeviceLimit` (`0` when unset).
  - [app/lib/ui/app.dart](../app/lib/ui/app.dart) renders `'${_devices.length} of ${_paidDeviceLimit ?? 3}'` (lines 2627, 2864). When the backend sends `0`, `0 ?? 3` evaluates to `0` (`1 of 0`); when `_paidDeviceLimit` is `null` (pre-sync), it shows `1 of 3`.
  - Both live `/home/sfbhenfezi/otsi-vpn/admin.html` (line 196) and [backend/admin_ui.go](../backend/admin_ui.go) (line 437) hardcode `/3` (`${u.devicesCount ?? 0}/3`).
- **Dashboard counts (`41 total`, `5 active`, `0 trial`) & expired filter:**
  - `state.json` on `api.otsi.cc` contains `41` accounts: `5` active (`4` with `planCode: "TRIAL"`, `1` `CKZU` with `planCode: ""`) and `36` expired.
  - [backend/pay_ext.go](../backend/pay_ext.go) `/v2/admin/overview` sets `totalUsers := len(s.store.state.Accounts)` (`41`).
  - Live `/home/sfbhenfezi/otsi-vpn/admin.html` (line 194) checks `u.planCode === 'trial'` (lowercase) against backend `"TRIAL"` (uppercase), so all 4 active trial accounts are misclassified as `Active` (`5 active`, `0 trial`).
  - Diffing `admin.html.before-expired-filter` vs `admin.html` shows only a client-side JS filter (`u.st !== 'Expired'`) hiding expired accounts in the Users table; it does not delete them from `state.json`, so `Total users` stays `41`. Actual removal (`/v2/admin/customers/<last4>/revoke` -> `revokeAccountBySuffix`) deletes from `s.state.Accounts` while preserving `TrialDevices`.

### 4. Hosting, live bot, channel link & backups
- **Origin & process:** `api.otsi.cc` runs on Spaceship shared hosting (`server27.shared.spaceship.host`, `66.29.148.78`, CloudLinux) via LiteSpeed + Passenger (`app.cjs` spawning `/home/sfbhenfezi/otsi-vpn/neverdark-backend`), with no `systemd` unit. `passenger.log` confirms `NEVERDARK Telegram Pay Bot started` repeating roughly every 5 minutes as Passenger recycles the app.
- **Duplicate `TELEGRAM_BOT_TOKEN` on live host (critical):** `/home/sfbhenfezi/private_vpn/neverdark.env` contains two `TELEGRAM_BOT_TOKEN=` lines: line 1 resolves via `getMe` to `@neverdark_vpn_bot`, line 2 resolves to `@neverdark_test_bot`. Inspecting live PID `3504497` `/proc/3504497/environ` + `getMe` returned `True neverdark_test_bot`. Do not start a second local poller on `@neverdark_test_bot` while the live server is polling it (would cause `HTTP 409`).
- **Env var names in `neverdark.env` (values withheld):** `PORT`, `DATA_FILE`, `ADMIN_SECRET`, `DISABLE_LEGACY_V1_PAYMENTS`, `USDT_TRC20_ADDRESS`, `BYBIT_UID`, `SBP_PHONE`, `SBP_BANK`, `SBP_RECIPIENT`, `NGN_BANK_NAME`, `NGN_ACCOUNT_NUMBER`, `NGN_ACCOUNT_NAME`, `ND_CHECKOUT_CATALOG_PATH`, `TELEGRAM_BOT_TOKEN` (x2).
- **Existing Go bot commands:** [backend/telegram_bot.go](../backend/telegram_bot.go) handles only `/start` (bare prompt or `/start <orderId>` XTR invoice via `AmountCents/2` with 150-Star fallback), `pre_checkout_query`, and `successful_payment`.
- **Hosting rules:** Spaceship Hosting AUP (`https://www.spaceship.com/legal/hosting-aup/`) strictly prohibits *"Running stand-alone, unattached server-side processes/daemons"*, *"any kind of proxy server or other traffic relaying programs"*, cron intervals `< 5` min, and `> 5` simultaneous cron jobs (crontab currently has 7 entries). Hosting Manager plan name check (`https://www.spaceship.com/application/hosting-manager/`) requires Spaceship login. The 2 VPN exit nodes are separate VPS instances (`se-02` `51.20.41.32` on AWS `eu-north-1`; `gb-01` `lon1.otsi.cc` on DigitalOcean droplet `626766069`).
- **Channel Pay Bot link & primary payment path:** Pinned post `https://t.me/s/neverdark_vpn/4` has `Pay Bot` -> `https://t.me/neverdark_vpn_bot`. Existing in-app SBP checkout ([app/lib/features/pay/checkout_plan_screen.dart](../app/lib/features/pay/checkout_plan_screen.dart) + [backend/checkout_catalog.go](../backend/checkout_catalog.go)) remains the primary payment path per owner decision.
- **Backups:** No automated off-host backup or `backup-payments.sh` cron exists on `server27.shared.spaceship.host`; only manual point-in-time `.bak-*` files exist in `/home/sfbhenfezi/private_vpn/neverdark-data/`. Restore evidence is absent.

### 5. Snapshot & secret boundary verification
- `git rev-parse --show-toplevel` is `D:/OTSI-Workspace/NEVERDARK/Antigravity workspace/NEVERDARK/menu-tree`; `D:\OTSI-Workspace\NEVERDARK\secrets\NEVERDARK-secrets` is outside the Git repository.
- `https://github.com/ckgefane-blip/neverdark` returned HTTP 200 (public remote), so snapshot preservation uses a verified local ZIP outside the repo.

