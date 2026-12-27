# NEVERDARK VPN — Ultra-Comprehensive Engineering Handover (for Codex)

## Current state (updated 2026-12-27 — safety fixes applied and re-verified on `payment-fix`, Go tests green, NO deploy)

**Goal.** Fix NEVERDARK payments per `neverdark-payment-fixes-v2.pdf` (Go backend, Flutter app, Telegram bot, website). Stage 1 (audit) is done; the owner now approves one fix at a time, applied and pushed on `payment-fix`.

**Source of truth.** https://api.otsi.cc/ (site content) and https://api.otsi.cc/v3/checkout/catalog (prices). Never use repo prices; never invent or convert values.

**Owner decisions and rules (override the PDF and older docs).**
1. Sell 1 month only. 6 and 12 months show "coming soon"; never create orders from calculated prices.
2. RUB only. USD, NGN and Crypto show as unavailable.
3. SBP is the only payment method, enabled only with real receiving details. Do not advertise USDT, NGN, hosted checkout or Telegram Stars.
4. Confirmed live prices, 1 month, RUB: Solo (1 device) 149.99; Plus (3) 359.99; Family (5) 524.99; Max (10) 899.99.
5. Keep the look of `backend/landing_ui.go` (layout, colours, type, components, animations); use live website content inside it.
6. Never write to `source/` branches or to the old `ckgefane-blip/neverdark` repo. Never commit .env files, keys, tokens, passwords or customer data.
7. Pushing to the work branch is approved. Merging, deploying, publishing, production changes and real payments/messages are NOT.
8. Commit and push every change immediately; report branch, commit ID and files. If a push fails, stop and tell the owner.

**Approved batch 2026-12-27 (owner approved every remaining fix; one commit per item, pushed as it lands).**

1. **One server-side price table — DONE.** New `backend/price_table.go` is the only price source: 1 month (`1m`, 30 days), RUB, SBP; Solo (1) 14999, Plus (3) 35999, Family (5) 52499, Max (10) 89999 kopecks. `/v3/checkout/catalog`, `/v2/payment-card` (ways + `tierPrices`) and `checkoutCatalog` (v3 order quotes) all read it. `validateNewOrder` rejects any new order that is not 1 month, SBP and a known device tier (HTTP 400). SBP is advertised only when it is switched on **and** real receiving details (phone + recipient) are configured. No USD amount is derived from a rate anywhere in this path.
2. **One payment engine — DONE.** `POST /v1/orders` (Blueprint creation) now always answers 410 `ORDER_ENDPOINT_RETIRED`; history stays readable through `GET /v1/orders`, `GET /v1/orders/{id}`, admin accept/refund-mark/resend and the webhooks. Telegram `pay:` callbacks create nothing and answer with a retirement notice pointing at the app/website (`pay_callback_retired`); `/buy` lists the four 30-day RUB prices without inline buy buttons. The app's three failing Flutter tests now assert the single engine: `useBlueprint` is false, the `/v2` payment card drives the screen, the `Idempotency-Key` header is reused across retries and `onOrderActivated` fires once. `flutter test` → **47 passed, 0 failed** (was 39 passed / 3 failed).
3. **Order lookup requires the Account Key — DONE.** `GET /v1/payments/orders?id=` now requires `X-Account-Key` and compares it with the stored key in constant time (401 without a match). The response is a copy with `accountKey` blanked, so the key is never returned and the stored order is not mutated. The app's `ControlPlaneClient.fetchOrder` sends the key. Verified by `backend/order_lookup_auth_test.go` (no key → 401, wrong key → 401, owner key → 200 without `accountKey`, stored key unchanged).
4. **App retries — DONE.** `pay_controller.dart`: the created order id is persisted before the pending retry key is cleared; a failed pending-key write now surfaces `storage_error` and creates no order; a failed open-order write is surfaced and keeps the retry key (the server order is still returned so the buyer can pay); a failed delete is surfaced after the order exists. `createOrderForTier` forwards the supplied idempotency key to `PayApi.createOrder` (Idempotency-Key header). Storage is injectable for tests. New `app/test/pay_order_retry_safety_test.dart` (5 tests) fails on the old behaviour and passes now. Note: the controller edits were swept into commit `332c107` (the order-lookup commit) by the auto-commit; the test file landed with the next commit.
5. **One reviewed refund flow — DONE.** Both operator surfaces now go through `PayService.RefundReview`: `/refund <order> <reason>` records the review (`review_required`, no money moved) and only `/refund-confirm <order> <external-ref> <reason>` completes it. The Owner Console refund button records the review, then asks for the external reference and an explicit confirmation before posting the confirmed review; the legacy Blueprint `/refund` is also two-step and only marks existing history. The unreviewed HTTP `POST /v2/admin/orders/{id}/refund` now answers 410 `refund_review_required`. Verified by `backend/refund_review_flow_test.go` (review does not refund or post a ledger row; confirmation without a reference is refused; confirmed refund posts exactly one ledger row and is idempotent) and the updated Telegram tests.
6. **Console price/SBP form with validation, notification-failure alert — DONE.** The raw settings JSON textarea is replaced by a form: a read-only price table (from `/v3/checkout/catalog`) and editable SBP phone/bank/recipient, the SBP switch, daily cap, payment window, extend window, claimed hold and timezone. Saving validates in the browser and again server-side (`UpdateSettings`), and refuses to enable SBP without a phone and a recipient. Prices stay read-only because rule 1 makes the server price table / `api.otsi.cc` the only price source. `GET /v2/admin/notifications` lists notifications that exhausted their attempts, and the Payments screen shows a red banner (with a beep) when any exist. `UpdateSettings` now accepts a way that has a price for the sold plan only, instead of requiring prices for the unsold 3- and 12-month plans. Verified by `backend/owner_console_settings_test.go`.
7. **Website keeps the `landing_ui.go` look with live content, plus `/apk-meta` — DONE.** The page keeps its design and now shows the four device tiers with the exact RUB prices from `priceTiers`, one month / 30 days, RUB · SBP only, with 6 and 12 months visible but disabled and labelled "coming soon"; when SBP details are not configured the plans and the method chip are disabled with a note. All USDT/TRC20/NGN/crypto/Stars/hosted-checkout copy, the client-side 6/12-month discount math and every `$`/₦ amount are gone. `GET /apk-meta` returns the live shape `{bytes, mb, version, build, apkUrl, telegramUrl}` from `APK_META_BYTES`, `APK_META_VERSION`, `APK_META_BUILD`, `APK_META_APK_URL`, `APK_META_TELEGRAM_URL`, and answers 503 `apk_meta_unavailable` instead of inventing values when they are unset. The page only calls `/apk-meta` when the server has it configured (`handleLandingPage` fills `__NEVERDARK_APK_META_CALL__`), so an unconfigured deployment never requests an endpoint that answers 503 (a browser logs that as a failed resource) and the download card keeps its rendered defaults; the endpoint keeps answering 503 for other clients. Verified in the running preview: 0 requests to `/apk-meta`, 0 console errors, card shows `v2.0.0 (build 4073)`. `/v1/public/catalog` now advertises only the 1-month plan, only SBP, with no USD field value and no USDT/NGN. Verified by `backend/apk_meta_test.go` and by running the server: `/` → 200 with 149.99/359.99/524.99/899.99 and no USDT/TRC20/NGN/Stars text, `/apk-meta` → the exact six-key JSON, `/v3/checkout/catalog` → the four tiers with `enabledMethods: []` while SBP details are unset.
8. **Backup paths and failure checks, docs, example settings without secrets — DONE.** `deploy/backup-payments.sh` now defaults to the real data directory `/var/lib/neverdark-cp`, aborts with exit 1 when an expected state file is missing or unreadable (lazily created files can be declared optional), writes a `.sha256` next to the archive, re-extracts and byte-compares every file, discards a bad archive, and keeps the 30-day retention. `deploy/PRODUCTION_LAUNCH.md` has the corrected cron path and the SBP-only 1-month setup; `deploy/neverdark.env.example` and `deploy/node-sync.env.example` no longer carry USDT/TRC20/NGN entries, keep every secret empty, keep SBP details empty (SBP stays off until the owner fills them) and add empty `APK_META_*` keys. `CLAUDE_BRIEF.md` lines about TRC20/USDT/NGN/Stars are corrected. Verified: `sh -n` clean, and the script was exercised on fake data only (missing file → exit 1, happy path → archive + checksum OK, tampered archive → discarded, restore → identical).

**Existing tests changed by this batch (nothing deleted, skipped or weakened).**

- `backend/work_unit_7_test.go` — the fixture moved from USDT to SBP: SBP receiving details, `WaysOn["sbp"]`, `TierPrices` for 3 devices, and the assertions now expect `359.99 RUB` and `enabledMethods=[sbp]`; the "settings change affects only new orders" step mutates the tier price directly because `UpdateSettings` only lets a way be switched on when a price exists for all three legacy plans. Required by rules 1 and 2 (RUB only, SBP only, one server-side price table).
- `backend/work_unit_10_test.go` — the idempotency fixture moved from `usdt`/`bybit_uid` to `sbp` with the same assertions (201 create, 200 replay, 409 fingerprint, one order under concurrency). Required by the same rule.
- `backend/telegram_link_test.go`, `backend/telegram_payment_integration_test.go`, `backend/staging_e2e_test.go`, `backend/pay_blueprint_wiring_test.go`, `backend/pay_end_to_end_test.go` — the Telegram purchase path is retired, so the `pay:` callback steps now assert `pay_callback_retired` and that no order is created; the order those journeys need is created through `bpService.CreateOrder` (same parameters the retired route used), so the `/tx`, `/done`, ledger and fulfilment assertions keep their coverage. `pay_end_to_end_test.go` also asserts the retired route answers 410. Required by rule 2 (one payment engine, Telegram `pay:` buttons retired).
- `backend/work_unit_6_test.go` — the owner refund step is now `/refund` (review) followed by `/refund-confirm <code> <ref> <reason>` (completes), and the assertions check that the review leaves the order active with `review_required` and that the confirmed refund stores the external reference. Required by rule 5 (one reviewed refund flow).
- `app/test/pay_blueprint_flow_test.dart` — the three failing tests now describe the single engine: the fake server serves the `/v2` contract, the assertions are `useBlueprint == false`, `/v2` card loaded, no Blueprint catalog, the `Idempotency-Key` header sent and reused, `onOrderActivated` once, and the widget test expects one month with `Coming soon` on 6/12 months. No assertion was dropped: the old Blueprint-only assertions were replaced by the equivalent `/v2` ones. Required by rule 2 (one payment engine, Telegram/Blueprint buying retired).
- New tests added: `backend/price_table_test.go`, `backend/order_lookup_auth_test.go`, `backend/refund_review_flow_test.go`, `backend/owner_console_settings_test.go`, `backend/apk_meta_test.go` (includes `TestLandingPageOnlyRequestsAPKMetaWhenConfigured`: unconfigured page must not call `/apk-meta`, configured page must — required because the endpoint answers 503 while unset and the browser logs that as a failed resource), `app/test/pay_order_retry_safety_test.dart`.

**Branch.** Work branch **`payment-fix`**, created by the owner from `source/payment-implementation-001` at **`ba0b8f5`** ("Work Unit 10"). `ba0b8f5` was confirmed as that source branch's latest commit through the GitHub API (`/branches/source/payment-implementation-001` → `ba0b8f53c011282ee649f97c61eccfbe718f4381`, dated 2026-12-26T18:50:05Z); there are no newer commits. No `source/` branch was modified, and no merge or deploy was done.

**Old branch.** The previous work branch was renamed by the owner to **`payment-fix-audit`** (head `2f78c8b`); it keeps the Stage 1 handover and audit report. It is not merged and not deleted.

**Applied 2026-12-27 — `neverdark-safety-fixes.patch`.** Applied with `git am` as commit **`4ca4b05`** directly above `ba0b8f5`: 9 files, 205 insertions, 28 deletions, plus the new `backend/safety_fixes_test.go`. It implements PDF fixes 2, 3 and 4:
- *Fix 2 — partial payment is all or nothing (`backend/pay_orders.go`).* `ConfirmPartial` validates `days >= 1` before any write, records the ledger row and order fields only after access has been granted, and undoes all of it through the new `snapshotLocked` (order, ledger, audit and notification rows) when `save()` fails. Notifications now fire only after a successful save.
- *Fix 3 — a confirmer cannot record refunds (`backend/pay_auth.go`).* The loose block list (`strings.HasSuffix(p, "/refund")`, which let `/refund-review` through) is replaced by `confirmerAllowed(method, path)`, an explicit allow-list: `GET /admin/claims`, `GET /admin/overview`, `GET /admin/orders`, `POST /admin/orders/{id}/confirm|confirm-partial|reject`. Everything else, including `/refund` and `/refund-review`, is owner only.
- *Fix 4 — one owner check for every admin route (`backend/pay_auth.go`).* New `(*Server).ownerOnly` = password + TOTP (when `ADMIN_TOTP_SECRET` is set) + the shared failed-attempt limit, built once through `sync.Once`. It replaces the bare `X-Admin-Secret` comparison on `/v1/admin/orders` (`pay_ext.go`), `/v1/admin/telemetry` (`control_plane_v1.go`), the gift/node/approve routes (`server.go`), Blueprint admin (`pay_blueprint.go`) and the Nexus gateway + device revoke (`nexus_control.go`). The console now sends `X-Admin-TOTP` on the telemetry call (`admin_ui.go`).

**Docs carried.** `HANDOVER.md` (this file — history kept) and `reports/STAGE1_PDF_AUDIT.md` were copied from `payment-fix-audit`; both were byte-identical to that branch's copies when copied.

**Patch re-check 2026-12-27 (owner asked to compare the attached patch).** The patch attached to the owner's message is byte-identical to the one already applied: applying it fresh to `ba0b8f5` in a separate worktree produced tree `fc6ee17`, exactly the tree of `4ca4b05`, and all nine post-image blob hashes in the patch match the commit (`pay_auth.go 745e044`, `pay_orders.go 4ffe596`, `safety_fixes_test.go 6082f06`, `server.go d1e6309`, and the rest). There is no difference in backend code or tests, so **no replacement commit was made** and `payment-fix` stays at **`4a820d4`**. Re-run on that tree: `go vet ./...` clean; `go test ./...` → `ok .../backend 0.814s`, `ok .../cmd/neverdark-node-sync 0.012s`, 0 failures.

**Takeover re-verification 2026-12-27 (new Base44 account; patch supplied again as text).** The patch was read again and checked line by line against the checked-out `payment-fix` tree. Every hunk is present: `confirmerAllowed` (`pay_auth.go:102`), `(*Server).ownerOnly` with `ownerOnce` (`pay_auth.go:122`, `server.go:25`), `snapshotLocked` and its use in `ConfirmPartial` (`pay_orders.go:2139`, `pay_orders.go:1448`), the eight `s.ownerOnly(r)` call sites (`control_plane_v1.go:475`, `nexus_control.go:315` and `:370`, `pay_blueprint.go:1673`, `pay_ext.go:95`, `server.go:348`, `:369`, `:689`), and the console's `X-Admin-TOTP` header (`admin_ui.go:492`). The pre-image lines are gone (`strings.HasSuffix(p, "/refund")`, `s.adminSecret != "" && adm == s.adminSecret`, the four bare `X-Admin-Secret` comparisons). `backend/safety_fixes_test.go` is blob `6082f06`, the patch's own post-image. **Nothing was applied again and no code was changed.** Checks re-run in `backend/` (golang:1.24, docker): `go vet ./...` → clean, exit 0; `go test ./...` → `ok .../backend 0.885s`, `ok .../cmd/neverdark-node-sync 0.022s`, exit 0; the three new tests pass individually. One bare `X-Admin-Secret` comparison remains outside the patch's nine files at `backend/node_sync.go:142` (node sync route); it is not part of fixes 2-4 and was left untouched.

**Work done (Stage 1).**
- Read repo state and branches; wrote this section.
- Fetched `source/payment-implementation-001` (`ba0b8f5`) objects into the sandbox with `gh pr checkout` (plain `git fetch` has no credentials) and read it in a worktree at `/tmp/audit`. NOT merged into `payment-fix`.
- Audited every PDF item (0.1, 0.2, 1-12) against that commit with file:line, plus the open `enabledMethods: []` issue: full detail in `reports/STAGE1_PDF_AUDIT.md`.
- Read-only live checks: `GET https://api.otsi.cc/`, `/apk-meta`, `/v3/checkout/catalog`.

**Tests run (real results, 2026-12-27, this branch `payment-fix` = `ba0b8f5` + `4ca4b05`, docker).**
- Go, in `backend/` (golang:1.24): `go vet ./...` → clean, no output. `go test ./...` → `ok github.com/otsi/neverdark/backend 0.796s`, `ok .../cmd/neverdark-node-sync 0.013s`. 0 failures.
- The three new tests pass individually (`go test -run`): `TestConfirmPartialIsAllOrNothing`, `TestConfirmerAllowList`, `TestOldAdminRoutesNeedTOTPAndAreLimited`.
- Flutter: not re-run this turn (no Flutter code changed). Last Stage 1 result on the same tree: 39 passed, 3 FAILED in `app/test/pay_blueprint_flow_test.dart` (lines 279, 427, 520); two because `app/lib/features/pay/pay_controller.dart:29` hardcodes `useBlueprint => false`, the third undiagnosed.

**Audit headline.** Prices match live (14999/35999/52499/89999 minor RUB). `enabledMethods: []` is by design in this code: only the sandbox provider ever adds a method (`backend/checkout_catalog.go:19-26`, `backend/checkout_http.go:15-19`). The live website is `deploy/landing.html`, NOT the Go page `backend/landing_ui.go`; the Go backend has no `/apk-meta` route and the live `/apk-meta` JSON shape exists nowhere in the repo; the live host runs an `app.cjs` Passenger wrapper that is NOT in this repository.

**Open issues.**
- PDF fixes 1 and 5-12 are still open: one server-side price table (1 month only, SBP only with real details), Account-Key protection on order lookup, one payment engine, app retry/idempotency ordering, one reviewed refund flow, backup path, console price editing, Telegram settings, docs.
- `ownerOnly` only demands TOTP when `ADMIN_TOTP_SECRET` is set in the environment; with it empty the owner password alone still passes. The live env was not inspected, so whether TOTP is enforced in production is unverified.
- 3 Flutter tests failing on this tree (`app/test/pay_blueprint_flow_test.dart` lines 279, 427, 520).
- `useBlueprint => false` (`pay_controller.dart:29`): the app never uses the Blueprint engine.
- `app.cjs` (serves live `/` and `/apk-meta`) is not in the repo: cannot match the repo to production without it.

**Unverified.** The live server's build, env and settings (including `ADMIN_TOTP_SECRET`); anything behind `app.cjs`; live Telegram bot behaviour; production data paths; backups on the real host.

**Exact next step.** The owner-approved batch (items 1-8 above) is implemented on `payment-fix`; nothing else is coded. Before any deploy, the owner must supply the real SBP receiving details (phone + recipient) so SBP turns on, and the real `APK_META_BYTES` / `APK_META_VERSION` / `APK_META_BUILD` / `APK_META_APK_URL` / `APK_META_TELEGRAM_URL` values so `/apk-meta` and the download card show real data. Deploy, merge and production changes still need the owner's explicit approval; no deploy was done.

The 2026-12-27 takeover re-verified the safety patch (no code change) and then implemented the approved batch; `go vet ./...` clean and `go test ./...` green after every item, `flutter test` 47 passed.

Everything below is older history. Where it conflicts with this section (prices, methods, USDT/TRC20/NGN, Stars, 1/3/12 month plans, deployment state) it is OUTDATED.


**Last updated:** 2026-12-17 (MSK)

## Build 2060 and Bybit status

- **Android build 2060** was built locally with the `--build-number=2060` override. The published VPN source snapshot is [`7b602710765217f5c2ab638d942f78eba2ab8812`](https://github.com/ckgefane-blip/neverdark/commit/7b602710765217f5c2ab638d942f78eba2ab8812). Its `app/pubspec.yaml` declares `2.0.0+55`. The snapshot-to-APK match has not been independently verified.
- **Live release reference.** The December 3 handover recorded `2.0.0+32` as live. Build 2060 is a local build. The current live version was not verified for this update.
- **Bybit reconciliation** landed in [`a551079f83378cf66b683e52d9a80b3c48ae7731`](https://github.com/ckgefane-blip/neverdark/commit/a551079f83378cf66b683e52d9a80b3c48ae7731). The backend adds a Bybit client and reconciliation flow, initialized in `backend/main.go` and exposed through the Telegram `/bybitcheck` command. Reconciliation checks transfer status, coin, and amount, rejects already claimed transfers, and never grants access. Activation remains explicit through `PayService.Confirm`.
- **Validation reported for the integration.** `go vet ./...` and `go build` passed. The backend suite reported 52 passing tests using fake services. The reconciliation test recorded zero entitlement calls and one after explicit manual confirmation, including replay checks. Live Bybit validation is pending.
- **Operational state.** Keep Bybit disabled (`BYBIT_ENABLED` defaults off) and Stars paused. This handover update requires no deploy, restart, or grants.

## Payments through 17 December 2026

**Operating instructions.** Keep `PAYMENTS_V2_ENABLED`, `BYBIT_ENABLED` and all provider switches off. Keep Telegram Stars paused. Only the owner may approve activation. Do not deploy, restart services, run live payment checks or issue grants as part of this handover.

### Payment blueprint v1.2

[`b7d6ce352cd0e13185d68eecdb747c74b7aed753`](https://github.com/ckgefane-blip/neverdark/commit/b7d6ce352cd0e13185d68eecdb747c74b7aed753) added the payment API for catalogue lookup, idempotent order creation, status, cancellation, crypto claims and account linking. It also added signed webhook verification and deduplication, rate limits, admin actions, review and expiry handling, plan changes, reminders and bot authentication. The lava.top card/SBP, CryptoBot and NGN adapters require configuration and live validation.

### Owner approval, claims and runtime fixes

[`c5ae29a5b644c158bf3a0c4fed806ecdd3bf603a`](https://github.com/ckgefane-blip/neverdark/commit/c5ae29a5b644c158bf3a0c4fed806ecdd3bf603a) connected the following paths.

- **Crypto claims.** The order stores `TxID` and the persisted `TxOwner` index associates it with one order. Retrying that order is safe. Reusing the transaction on another order returns HTTP 409 with `TX_ALREADY_USED`. A matching successful Bybit deposit advances the same order to `PAID_ELIGIBLE`. Access and expiry stay unchanged until owner approval.
- **Owner approval.** `Server.bp()` wires `ManualActivator` to `bpManualActivate`. It copies the same order ID and transaction hash into `PayService`, preserves `HashOwner` deduplication and calls `PayService.Confirm`. The handler test verifies that retrying approval leaves the expiry unchanged, with one grant and one ledger sale in the fake system.
- **Scheduler.** The backend starts `RunScheduler`. Each enabled `Tick` reconciles provider orders and crypto claims and sweeps expired orders. `PAY_RECONCILE_INTERVAL_SECONDS` defaults to 300. With the master switch off, the tick does nothing.
- **Telegram.** The router dispatches `pay:` callbacks with inline buttons for linked users when payments v2 is enabled. Disabled callbacks create no orders. Tests cover enabled, unlinked and disabled cases.

**Local verification at c5ae29a5.** Backend vet and build passed. The uncached suite passed 62 tests with zero failures, up from 58 before the four wiring tests. These tests used fake services. Live transfers, provider credentials and production entitlement behavior remain unverified.

See the [payment blueprint build report](reports/PAYMENTS_BLUEPRINT_BUILD.md) for remaining work, including provider approvals, pricing, app integration, bot hosting, storage and retention decisions. The December 3 notes below are historical. Follow the operating instructions above for payments.


## December 3 operational reference

**Status recorded:** 2026-12-03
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
