# Stage 1 audit — neverdark-payment-fixes-v2.pdf

**Date:** 2026-12-26. **Branch:** payment-fix (this branch, HEAD before this commit `99924a3`).
**Code audited:** `source/payment-implementation-001` at `ba0b8f5` ("Work Unit 10"), read in a separate worktree at `/tmp/audit` — NOT merged into `payment-fix`. All line numbers below refer to that commit.
**No code was changed in Stage 1.** Only this report and `HANDOVER.md`.

Verdicts: CONFIRMED (the PDF describes the code as it is) · WRONG (the PDF's claim does not match the code) · ALREADY FIXED · CANNOT VERIFY (needs live server or owner input).

---

## Tests actually run

| Suite | Command | Result |
|---|---|---|
| Go vet | `go vet ./...` (golang:1.24 container) | clean, no output |
| Go tests | `go test ./...` | ok both packages (`backend`, `backend/cmd/neverdark-node-sync`), 0 failures |
| Flutter tests | `flutter pub get && flutter test` (ghcr.io/cirruslabs/flutter:stable) | **39 passed, 3 failed** |

Flutter failures, all in `app/test/pay_blueprint_flow_test.dart`:

- line 279 `expect(ctrl.useBlueprint, isTrue)` — actual false
- line 427 `expect(first, isNull)` — actual a `PayOrderView`
- line 520 `expect(ctrl.useBlueprint, isTrue)` — actual false

Two of them fail because `app/lib/features/pay/pay_controller.dart:29` is `bool get useBlueprint => false;` — hardcoded. The app therefore never uses the Blueprint payment engine. The third failure is not diagnosed yet. The PDF said "Flutter tests were not run"; they run, and three fail.

---

## Step 0

### 0.1 Match the repository to production — CONFIRMED (repo side), live server CANNOT VERIFY

- Live `GET https://api.otsi.cc/` → 200, 144,686 bytes, `<title>NEVERDARK VPN: The internet you expected</title>`, ids `gsToggle`, `gsBot`, `faqStarsLine`, `faqPriceBody`. This is `deploy/landing.html` (143,317 bytes, same title, same ids).
- The Go backend serves a **different** page at `/`: `backend/server.go:136` `mux.HandleFunc("/", s.handleLandingPage)` → `backend/landing_ui.go` (`<title>NEVERDARK VPN — True Privacy. Unlimited Freedom.</title>`, ids `pricingGrid`, `checkoutModal`, `apkMeta`; no `gsToggle`).
- No `/apk-meta` route exists in the Go backend. Only: a comment `backend/release_info.go:33`, a frontend fetch `deploy/landing.html:1376`, and the deploy guard `deploy/github-actions/deploy-backend.yml:66`.
- Live `GET /apk-meta` → 200 `{"bytes":124271358,"mb":"124.3","version":"2.0.0","build":4073,"apkUrl":"...","telegramUrl":"..."}`. No code in this repo produces that shape (`bytes`/`mb`/`telegramUrl` appear only at `backend/server.go:513` inside a direct-crypto order response).
- `deploy/server/neverdark-deploy:4-6` documents the live host as "Spaceship shared hosting, LiteSpeed + Passenger; **app.cjs** spawns ~/otsi-vpn/neverdark-backend". **`app.cjs` is not in this repository** (no `.cjs` file anywhere). So what serves live `/` and `/apk-meta` is a server-side file this repo does not contain: **CANNOT VERIFY** without the server.
- Deploy path today: `deploy/github-actions/deploy-backend.yml` (manual `workflow_dispatch`, `dry_run` default true, Passenger restart).

### 0.2 Confirm the price list — CONFIRMED

Live `GET /v3/checkout/catalog` (2026-12-26):

```
{"enabledMethods":[],"minorUnitDigits":{"RUB":2},"sandbox":false,
 "tiers":[{"devices":1,"prices":{"RUB":14999}},{"devices":3,"prices":{"RUB":35999}},
          {"devices":5,"prices":{"RUB":52499}},{"devices":10,"prices":{"RUB":89999}}],
 "version":"2026-12-04-v2"}
```

Minor units /100 = 149.99 / 359.99 / 524.99 / 899.99, identical to the owner's list and to the hardcoded table at `backend/checkout_catalog.go:13-18`. No conversion was done.

PDF sub-items superseded by the owner's message: NGN and USDT prices (RUB/SBP only now), 2/4/6-9/11+ device handling, hosted checkout and Stars (removed, not built later).

### OPEN ISSUE: `enabledMethods: []` — root cause in code, read-only

`backend/checkout_catalog.go:19-26` starts with an empty slice and adds `"RUB"` only when `s.checkoutSandbox(r)` is true. `checkoutSandbox` (`backend/checkout_http.go:15-19`) requires all three: loopback address, `ND_CHECKOUT_SANDBOX` set, and the store file named `checkout-sandbox.json`. On the live host none apply, so the list is empty by design.

No real provider can ever add a method to this catalog: `createCheckoutOrder` is only ever called with `checkoutSandboxProvider` (`backend/checkout_http.go:100`). The real SBP path lives in the *other* engine (Blueprint `LAVA_ENABLED`, `backend/pay_blueprint.go:139-140`) and in legacy `PaySettings` (`backend/pay_ext.go:56-64`), neither of which touches `/v3/checkout/catalog`.

Conclusion: the empty list is what this code produces; nothing is broken in the catalog handler. Whether the live build is this commit, and which provider settings the live env holds, **CANNOT VERIFY** (server not inspected).

---

## Critical fixes

### 1. One price source for every channel — CONFIRMED

Four independent sources:

- `backend/checkout_catalog.go:13-18` hardcoded tier table (serves `/v3/checkout/catalog`).
- `backend/pay_orders.go:213-217` default `Prices` with flat USDT 3 / 8 / 24 and `:218` `WaysOn: {"usdt": true}` — enabled by default.
- `backend/pay_ext.go:42-44` fills flat `1m/3m/12m` for usdt/sbp/ngn when Prices is empty.
- `backend/pay_blueprint.go:45-52` reads `PAY_PRICE_<CUR>_<DEVICES>` from env.
- `TierPrices` (`backend/pay_orders.go:162`, read at `:738`) is the intended single table and is empty by default.

Website 6/12-month prices are computed in the browser: `deploy/landing.html:1165` `PERIOD_MULT={monthly:1,semi:6,pct:10,annual:12,pct:20}` and `:1210` `totalMinor=Math.round(monthlyMinor*pm.months*(100-pm.pct)/100)`. The 1-month column does come from the live catalog (`:1209` `tier.prices[curCurrency]`).

### 2. Partial payment must be all or nothing — CONFIRMED for ConfirmPartial, WRONG for Confirm

`backend/pay_orders.go:1422-1485` (`ConfirmPartial`): ledger entry written at `:1439-1441` and `ReceivedMinor`/`ShortfallMinor` set at `:1442-1443` **before** the grant at `:1451-1471`; the `days < 1` guard at `:1446-1448` returns after those writes. Confirmed.

`Confirm` (`:1404-1418` → `confirmLocked`): grant first at `:1364-1388`, ledger after at `:1390-1392`. Ordering is already correct, so the PDF's "same check for full confirmation" is WRONG on ordering. What is missing in both: no restore if `save()` fails (`:1417`, `:1484`).

### 3. Confirmer must not record refunds — CONFIRMED

`backend/pay_auth.go:87-96`: block list of paths, ending `strings.HasSuffix(p, "/refund")`. `/refund-review` does not end with `/refund`, so a confirmer passes.

### 4. Close the admin login bypass — CONFIRMED

`backend/pay_ext.go:90-104` (`/v1/admin/orders`, registered `backend/server.go:126`): the only check is `r.Header.Get("X-Admin-Secret") != s.adminSecret` at `:95`. No TOTP, no failed-attempt limiter. The protected admin path is `backend/server.go:138` `PayRoleAuth(adminSecret, ADMIN_TOTP_SECRET, CONFIRMER_SECRET)`.

### 5. Protect Account Keys on old order lookup — CONFIRMED

`backend/server.go:827-839` (`GET /v1/payments/orders?id=`): no authentication, returns the whole `Order`. `Order` carries `AccountKey string \`json:"accountKey"\`` at `backend/store.go:53`. Anyone with an order ID gets the Account Key.

### 6. One payment engine — CONFIRMED, plus a new finding

- Blueprint creation: `POST /v1/orders` registered at `backend/pay_blueprint.go:1329`, handler `:1415`, gated by `MasterEnabled` (`PAYMENTS_V2_ENABLED`).
- Telegram creates Blueprint orders: buttons `pay:plan:1|3|5|10` at `backend/telegram_bot_safe.go:822`, callback dispatch `:428-440`.
- New finding: the Flutter app never uses Blueprint — `app/lib/features/pay/pay_controller.dart:29` `bool get useBlueprint => false;`. App orders go through the legacy `/v2/orders` path (`app/lib/data/pay_api.dart:253-265`). This is also why 2 Flutter tests fail.

### 7. App order retries — CONFIRMED, exactly as described

`app/lib/features/pay/pay_controller.dart`:

- `:228` `await _clearPendingIdemKey();` then `:230` `await _storage.write(key: _kOpenOrderId, value: ord.id);` — key cleared before the order ID is saved.
- Storage errors swallowed: `:176` `catch (_) {}` on read, `:192` on write, `:199` on delete.
- `createOrderForTier` (`:120-139`) accepts `idempotencyKey` and never forwards it (it passes only `plan`, `way`, `network`, `devices`).

### 8. One reviewed refund flow — CONFIRMED (review step missing), WRONG (device plans are not refused)

- Telegram `/refund` calls `b.paySvc.Refund(...)` at `backend/telegram_bot_safe.go:781`.
- Owner Console refund button posts `/admin/orders/{id}/refund` at `backend/admin_ui.go:445-447`.
- The only reviewed path is `RefundReview` at `backend/pay_orders.go:1516` (external reference + reason + explicit confirmation, `review_required` at `:1539-1549`). Neither caller offers it.
- `Refund` at `backend/pay_orders.go:1580` does **not** refuse device plans in this version; it calls `ApplyRefundForOrder` at `:1603`. The PDF's "refused as needing manual review" does not match this code.

---

## Important fixes

### 9. Reliable backups — CONFIRMED

`deploy/backup-payments.sh:4` `DATA_DIR="${1:-/opt/neverdark/backend/data}"`, but the service runs in `/var/lib/neverdark-cp` (`deploy/neverdark-backend.service:10`, `:22`). Files are copied only `if [ -f ... ]` (`:10-12`) — missing files are skipped silently. No off-server encrypted copy. The cron line in `deploy/PRODUCTION_LAUNCH.md:24` passes the same wrong path.

### 10. Price editing in the Owner Console — CONFIRMED

`backend/admin_ui.go:517` renders settings as a raw JSON `<textarea>`; `:519` `saveSettings` only runs `JSON.parse`. No table, no validation, no preview.

### 11. Telegram linking, alerts and polling — CONFIRMED for the example settings, live CANNOT VERIFY

`deploy/neverdark.env.example:21` `TELEGRAM_LINK_ENABLED=false`, `:19` `TELEGRAM_ADMIN_CHAT_ID=` empty. The live bot's settings were not inspected.

### 12. Documents and examples — CONFIRMED

TRC20 still documented: `deploy/PRODUCTION_LAUNCH.md:41`, `:47`; `CLAUDE_BRIEF.md:14`, `:72`, `:76`, `:113`; `deploy/neverdark.env.example:52` (`USDT_TRC20_ADDRESS=`).

---

## Differences between the live site and the owner's decisions

Live `https://api.otsi.cc/` (= `deploy/landing.html`) still:

- advertises USDT (22 mentions), "Crypto" currency (`cur_crypto`), NGN bank transfer, hosted checkout and Telegram Stars (`faq_a11_pre`, `faqStarsLine`);
- offers 6- and 12-month duration pills (`deploy/landing.html:494-495`) with client-side discounts (`:1165`);
- prices the 1-month column from the live catalog (`:1209`) — that part already matches.

Owner decisions say: 1 month only (6/12 = coming soon), RUB only (USD/NGN/Crypto unavailable), SBP the only method, no USDT / NGN / hosted checkout / Stars. The design to keep is `backend/landing_ui.go`; the live page `deploy/landing.html` is the content source.

---

## Plan for approval (no code until approved)

1. **Base**: owner confirms merging `source/payment-implementation-001` (`ba0b8f5`) forward into the work branch. `payment-fix` is 10 commits behind it and lacks 8,127 lines of payment code.
2. **0.1**: one website page — port the live content into the `backend/landing_ui.go` design, serve it at `/`, add `/apk-meta` with the live response shape, and stop the repo from deploying a second page. Needs the owner to supply `app.cjs` (or confirm it may be replaced) — otherwise this cannot be closed.
3. **Fix 2** (partial payment atomicity) with tests: grant → then ledger/order, rollback or reconcile on save failure, `days < 1` validated first.
4. **Fix 3, 4** (confirmer allow-list, admin TOTP + rate limit on every admin route) with tests.
5. **Fix 1** (single server-side price table keyed by devices/period/method; 1 month only; SBP enabled only with details; website stops calculating 6/12 months).
6. **Fix 5, 6** (order lookup requires `X-Account-Key`; retire Blueprint creation and Telegram pay buttons; decide on `useBlueprint => false`).
7. **Fix 7-9** (app retry key ordering, one refund flow, backup path).
8. **Fix 10-12** (price table in console, Telegram settings, docs).
Each step: Go and Flutter tests must pass; push to the work branch; no deploy, no production change.
