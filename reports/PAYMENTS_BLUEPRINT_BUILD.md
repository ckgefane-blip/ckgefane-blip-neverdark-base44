# NEVERDARK Payment System — Blueprint v1.2 build report

Date: 2026-12-17. Base: main `a551079f` (Bybit integration). Blueprint:
`NEVERDARK_Payment_System_Blueprint_v1.2.pdf` (41 pp, 15 Dec 2026).

## Binding constraints applied (override blueprint where they clash)

- Telegram Stars PAUSED — never offered; no XTR path added. (Blueprint
  6.5/19 says Stars stays on — overridden by owner instruction 2026-12-17.)
- All provider flags default OFF; master `PAYMENTS_V2_ENABLED` off.
- No automatic grants: verified payment marks an order `PAID_ELIGIBLE`
  only. Access changes solely through the existing manual activation
  workflow. (Blueprint 9.5 auto-fulfilment — overridden.)
- Entitlement/device-limit code untouched. No live calls, no deploy.
- Secrets via env only; none in code, logs, or this report.

## Checklist status

Already implemented before this build (verified in backend at a551079f):
- RUB catalogue 149.99/359.99/524.99/899.99, price lock, checkout orders
  (checkout_catalog.go, checkout_orders.go).
- Owner-confirmed manual payments: orders, claim, confirm/partial, reject,
  refund, unmatched, ledger, audit, expiry sweeper, admin HTTP
  (pay_orders.go, pay_http.go, pay_ext.go).
- Bybit UID reconciliation, replay-safe, manual activation only
  (bybit_client.go, bybit_flow.go).
- Legacy provider webhooks with signature checks (payments.go, server.go).
- Telegram bot with owner commands (telegram_bot_safe.go).

Built now (backend/pay_blueprint.go + tests, wired in server.go):
- Blueprint §10 API: GET /v1/catalog, POST /v1/orders (Idempotency-Key,
  T01), GET /v1/orders/{id}, cancel, crypto-claim, link code/redeem (§9.7),
  POST /v1/webhooks/{provider} (raw-body verify, dedupe T02, invalid-sig
  401 + counter T03), admin orders/unmatched/accept/refund-mark/resend.
- Error vocabulary + rate limits (10 creates/min/account, 60 status/min/
  order), request IDs, method-disabled 422 (T21), master flag off (T16).
- Provider adapter interface (§6) with lava.top (card/SBP, RUB+USD),
  CryptoBot, and NGN provider adapters — HTTP, env-configured, flags off,
  fake-tested. Bybit UID checkout instructions via existing reconciler.
- Order state machine (§8): AWAITING_PAYMENT → PAID_ELIGIBLE /
  NEEDS_REVIEW (mismatch T06, wrong currency T07, late T13) / EXPIRED /
  CANCELLED / FAILED → FULFILLED (manual accept only) / REFUNDED (mark).
- Reconciliation worker step (§14.1, T05), expiry sweeper, audit rows for
  every transition, webhook event dedupe store (body hash kept).
- Plan-change maths (§4.3, T11/T12), reminder schedule calc (§9.6),
  bot pay: callbacks (§12), bot service HMAC auth (§10), catalogue
  switches (§14.3): currencies/methods from server config.

Blocked — exact blocker named:
- lava.top live: merchant account + official-docs verification of RUB
  card/SBP, USD, custom-amount invoices, email requirement, webhook
  IP/signature (blueprint 18.2 #1). Needs LAVA_API_KEY/LAVA_WEBHOOK_SECRET
  + LAVA_ENABLED approval.
- Second RUB provider: owner pick + written VPN acceptance (18.2 #5).
- NGN: provider approval in writing + owner prices (18.1 #2/#4).
  USD/USDT prices: owner-fill table (4.2) via PAY_PRICE_<CUR>_<DEVICES>.
- CryptoBot live: token + docs verification of signature/fees (18.2 #4).
- Bybit Pay Option B: merchant approval for Nigerian company/Russian
  payers (18.2 #2). Bybit UID live: read-only key + real transfer test.
- App module (§11) and bot.py deployment (§19): app source build/test on
  device and bot token/hosting are outside this backend push; API and
  bot callback logic are ready for them.
- PostgreSQL separate Payment Service (§5/7): existing backend uses JSON
  stores; blueprint store follows that pattern. Migration is an owner
  architecture decision, not done here.
- Auto-fulfilment (§9.5), recurring charges (§9.6): blocked by owner
  constraint above until explicitly approved.
- Legal/retention/descriptor decisions: 18.1 #10/#11, 18.2 #7/#8.

## Tests

Local, fakes only (httptest): `go vet ./...` clean, `go build` OK,
`go test ./... -count=1 -v` — 58 PASS, 0 FAIL (52 baseline + 6 new
blueprint tests covering T01, T02, T03, T05, T06, T11, T12, T13, T16,
T21, link codes, bot callbacks, CryptoBot signature, bot HMAC window).

## Flags / env (all default off)

PAYMENTS_V2_ENABLED, LAVA_ENABLED, BYBIT_ENABLED, CRYPTOBOT_ENABLED,
NGN_PROVIDER_ENABLED; keys: LAVA_API_KEY, LAVA_WEBHOOK_SECRET,
LAVA_BASE_URL, CRYPTOBOT_TOKEN, CRYPTOBOT_BASE_URL, NGN_PROVIDER_*,
BYBIT_RECEIVING_UID, BOT_SERVICE_SECRET, PAY_PRICE_<CUR>_<DEVICES>,
PAY_ORDER_TTL_MINUTES (default 60).

## Rollback

Set PAYMENTS_V2_ENABLED=false (instant, no release). Code rollback:
revert this commit; new files are pay_blueprint.go/_test.go plus 2 lines
in server.go. Data file pay_blueprint.json can be deleted; no migration,
existing payment data untouched.

## Code-review gaps fixed (2026-12-17, on b7d6ce35)

1. Owner approval wired: Server.bp() sets ManualActivator to
   bpManualActivate, which mirrors the blueprint order into PayService
   under the SAME order ID (claimed, TxHash carried, HashOwner dedupe)
   and runs existing PayService.Confirm. AdminAccept retry is
   idempotent. Handler test proves exactly one grant + one ledger sale.
2. Crypto claims persist tx ID: bpOrder.TxID + bpState.TxOwner dedupe
   (same ID/same order = idempotent retry; same ID/other order = 409
   TX_ALREADY_USED). Claim handler reconciles that same order against
   Bybit deposits; verified Success + exact amount stops at
   PAID_ELIGIBLE, no grant until owner approves.
3. Runtime wiring: bpService.Tick (provider reconcile + crypto-claim
   reconcile + expiry sweep) run by RunScheduler from main
   (PAY_RECONCILE_INTERVAL_SECONDS, default 300; Tick no-ops unless
   PAYMENTS_V2_ENABLED). Bot router dispatches pay: callbacks when
   master flag on and Telegram user linked (inline buttons); ignored
   when off. Tests cover Tick, flag-off no-op, bot dispatch/unlinked/off.

Tests after fixes: go vet clean, go build OK, go test ./... -count=1 -v
— 62 PASS, 0 FAIL (58 baseline + 4 wiring tests). Stars paused, all
provider flags default off, no live calls, no auto-grant.
