# NEVERDARK Payment System Audit, Blueprint Matrix & Migration Plan

**Updated:** 2026-12-18  
**Branch:** `muse/menu-tree` (base VPN commit `538e391`, tag `neverdark-vpn-verified-baseline`)  
**Blueprint:** `NEVERDARK_Payment_System_Blueprint_v1.2.pdf`

---

## 1. Blueprint v1.2 Requirements Matrix

| Requirement (Blueprint Section) | Runtime Entry Point & Source Location | Status | Runtime Wiring | Automated Tests | Dependencies / Blockers | Action Taken / Remaining |
|---|---|---|---|---|---|---|
| **§4.1/4.2 Server Catalogue & Owner Prices** (`Solo 1 / Plus 3 / Family 5 / Max 10`, RUB + `PAY_PRICE_*` env) | `GET /v1/catalog` -> `Server.handleBPCatalog` ([backend/pay_blueprint.go](../backend/pay_blueprint.go)) & `CheckoutPlanScreen` ([checkout_plan_screen.dart](../app/lib/features/pay/checkout_plan_screen.dart)) | **Complete** | **Verified** | `TestBlueprintCatalogueAndPlanChange`, `pay_blueprint_flow_test.dart` | Owner env values for `USD`/`NGN`/`USDT` before enabling those currencies | Wired end-to-end; flags default `false` |
| **§4.3 Plan Change Conversion & Downgrade Grandfathering** | `Store.ApplyPlanGrant` & `Store.GetAccount` ([backend/store.go](../backend/store.go)), `bpPlanChangeDays` ([backend/pay_blueprint.go](../backend/pay_blueprint.go)) | **Complete** | **Verified** | `TestBlueprintCatalogueAndPlanChange`, `TestEndToEndUpgradeDowngradeGrandfatherAndBackups` | Explicit authorization to enable auto-grants (currently manual owner trigger only) | Implemented `§4.3` time conversion + grandfather deadline + earliest-device pruning |
| **§6 Provider Adapter Interface** (`lava.top`, `Bybit UID`, `CryptoBot`, `NGN`) | `bpHTTPProvider` ([backend/pay_blueprint.go](../backend/pay_blueprint.go)), `bybitClient` / `bybitReconciler` ([backend/bybit_client.go](../backend/bybit_client.go), [backend/bybit_flow.go](../backend/bybit_flow.go)) | **Partial / Scaffolded** | **Verified (fakes)** | `TestBlueprintWebhookFlow`, `bybit_flow_test.go`, `TestBlueprintCryptoClaimTxPersistDedupeReconcile` | Live provider credentials + docs verification (`LAVA_*`, `CRYPTOBOT_*`, `BYBIT_*`, `NGN_PROVIDER_*`) | Kept all provider flags `false` by default; no live calls made |
| **§6.5 / §19 Telegram Stars** (`XTR`) | `botPaymentsEnabled() == false` in [backend/telegram_bot_safe.go](../backend/telegram_bot_safe.go); test isolation in [backend/telegram_bot_stars.go](../backend/telegram_bot_stars.go) | **Paused (Owner Override)** | **Disabled in prod** | `TestSafeTelegramBot`, `TestStarsTestBotManualFlow` | Owner written release of Stars pause + RUB-parity Star table + test environment chat ID | Rejected safely in prod (`pre_checkout_query` `ok:false`); test flow stays flag-gated |
| **§7 / §8 Order State Machine, Idempotency & Replay Dedupe** | `POST /v1/orders`, `POST /v1/orders/{id}/cancel`, `POST /v1/webhooks/{provider}` ([backend/pay_blueprint.go](../backend/pay_blueprint.go)) | **Complete** | **Verified** | `TestBlueprintOrderIdempotentAndMethodDisabled`, `TestBlueprintWebhookFlow`, `TestEndToEndConcurrentAcceptAndAccounts` | None locally; live requires `PAYMENTS_V2_ENABLED=true` | Added `GET /v1/orders` account order list & concurrency test |
| **§7 Crash-Safe Atomic Storage & Pre-Mutation Backups** | `writeFileAtomicWithBackup` ([backend/checkout_orders.go](../backend/checkout_orders.go)), `Store.persistStateLocked` ([backend/store.go](../backend/store.go)), `bpService.saveLocked` ([backend/pay_blueprint.go](../backend/pay_blueprint.go)) | **Complete** | **Verified** | `TestEndToEndUpgradeDowngradeGrandfatherAndBackups` | Multi-process lock if multiple writers ever run (see Migration Plan §2) | Writes `.bak`, `fsync`s temp + backup with `0600`, atomic rename |
| **§9.4 / §14.1 Reconciliation & Expiry Scheduler** | `bpService.RunScheduler` / `Tick` wired in [backend/main.go](../backend/main.go); `BybitReconciler.Reconcile` ([backend/bybit_flow.go](../backend/bybit_flow.go)) | **Complete** | **Verified** | `TestBlueprintSchedulerTickAndFlagOff` | Host reliability under Passenger 300s idle exit | `Tick` no-ops unless `PAYMENTS_V2_ENABLED=true` |
| **§9.5 Fulfillment Boundary (Manual Owner Activation)** | `Server.bpManualActivate` -> `Store.ApplyPlanGrant` + `PayService.RecordBlueprintSale` ([backend/pay_blueprint.go](../backend/pay_blueprint.go), [backend/pay_orders.go](../backend/pay_orders.go)) | **Complete (Manual Only)** | **Verified** | `TestBlueprintAdminAcceptHandlerExactlyOneGrant`, `TestEndToEndUpgradeDowngradeGrandfatherAndBackups` | Auto-fulfilment remains intentionally blocked by owner rule | Stops at `PAID_ELIGIBLE`; `/admin/orders/{id}/accept` or TG `/done` grants once idempotently |
| **§9.7 / §12 Telegram Account Link & Bot Payment UI** | `POST /v1/link/code`, `/v1/link/redeem`, `/link`, `/buy`, `/plans`, `/orders`, `/tx`, `/pending`, `/done`, `/refund`, `/reply`, `pay:*` ([backend/telegram_bot_safe.go](../backend/telegram_bot_safe.go)) | **Complete** | **Verified (mocked TG)** | `TestBotPayCallbackDispatch`, `TestEndToEndTelegramBotBlueprintFlowAndOwnerDone` | Real test on `@neverdark_vpn_bot` requires deployment approval & flag enablement | No Account Key ever enters Telegram chat/logs; EN + RU `/buy` menu supported |
| **§11 App Module Wiring** | `PayOrderView`, `BlueprintCatalog`, `PayApi`, `PayController`, `CheckoutPlanScreen` ([app/lib/](../app/lib/features/pay/checkout_plan_screen.dart)) | **Complete** | **Verified (local mock HTTP)** | `app/test/pay_blueprint_flow_test.dart` | Installing rebuilt APK on phone requires explicit approval | Automatically uses `/v1/*` + `/v1/link/code` when `payments_v2_enabled=true`; falls back cleanly when `false` |
| **§14.3 / §15 Feature Flags & Admin Endpoints** | `/admin/orders`, `/admin/orders/{id}/accept`, `/refund-mark`, `/resend`, `/admin/deposits/unmatched` | **Complete** | **Verified** | `TestBlueprintAdminAcceptHandlerExactlyOneGrant`, `TestEndToEndConcurrentAcceptAndAccounts` | Live deploy gated on owner approval | All provider & v2 flags default OFF |

---

## 2. Production Hosting Migration Plan (London `gb-01` Candidate — `127.0.0.1:18081`)

**Why migrate off Spaceship Shared Hosting:** LiteSpeed Passenger terminates idle `lsnode` + `neverdark-backend` after `300s`, interrupting Telegram `getUpdates` polling and `bpService.RunScheduler`, and Spaceship Hosting AUP prohibits standalone daemons/VPN services.

**Target Host Metrics Verified Read-Only (`neverdark-do` / `178.128.41.48`):**
- `1 vCPU`, `961 MiB` RAM (`~584 MiB` observed available), `21 GiB` free disk, **`0` Swap**.
- Listeners currently active: `nexus-gateway-l` on `:443`, `xray` on `:4433/:8443/:2053/:2083`, lab backend on `:18080`.
- **Untouched listener invariant:** Never bind `:443`, `:4433`, `:8443`, `:2053`, or `:2083`; bind the migrated backend solely on **`127.0.0.1:18081`**.

### Step-by-Step Verification & Cutover Blueprint (Hold Until Written Approval)

1. **Pre-requisite System Hardening (Non-Destructive):**
   - Provision `1G` swapfile (`/swapfile`, `chmod 600`, `mkswap`, `swapon`, `/etc/fstab` entry + `vm.swappiness=10`) to give `OOM` headroom above the `1 GiB` RAM cap.
   - Create dedicated unprivileged system user `neverdark-cp` (`useradd -r -s /usr/sbin/nologin -M neverdark-cp`) with `chmod 700` data directory `/var/lib/neverdark-cp/` and env `/etc/neverdark-cp/neverdark.env` (`0600`).
2. **Single-Writer & Single-Poller Service (`systemd`):**
   - Run exactly **one** process (`MemoryMax=256M`, `Restart=always`, `RestartSec=3`, `DATA_FILE=/var/lib/neverdark-cp/state.json`, `PORT=18081`, `BindPaths`/`ProtectSystem=strict` read-write only on `/var/lib/neverdark-cp`).
   - Guarantees a **single active JSON-store writer** (preventing concurrent mutation races across `state.json`, `pay_blueprint.json`, `payments.json`) and a **single Telegram `getUpdates` poller** (preventing `409 Conflict` loops).
   - Ensure Spaceship `api.otsi.cc` Telegram poller is stopped (`TELEGRAM_BOT_TOKEN` removed from Spaceship env *before* starting the poller on `gb-01`) so only one poller ever holds `@neverdark_vpn_bot`.
3. **Ingress / Cloudflare Tunnel Feasibility (`api.otsi.cc -> 127.0.0.1:18081`):**
   - Install/configure `cloudflared` named tunnel on `gb-01` routing `api.otsi.cc` -> `http://127.0.0.1:18081` (or edge TLS proxy without colliding with `:443` owned by NEXUS).
   - Verify Android SPKI pins in `app/android/app/src/main/res/xml/network_security_config.xml` match Cloudflare edge certificate pins before shifting DNS CNAME.
4. **Encrypted Off-Host Backups & Restore Drill:**
   - Schedule a `systemd` timer every `15m` to snapshot `state.json`, `pay_blueprint.json`, `payments.json`, `pay_codes.json`, and `telegram_bot_state.json`, verify JSON validity (`jq` / `python3 -m json.tool`), encrypt with `age` / `gpg`, and pull off-host over SSH/scp with SHA-256 verification.
   - Perform an isolated staging restore drill onto a temp directory and check `NewStore` + `newBPService` startup + `/health` + account count parity before DNS cutover.
5. **Controlled Cutover & Zero-Data-Loss Rollback:**
   - Freeze/drain `/v1/orders` and `/admin` writes (`maintenance` window), sync final `state.json` + payment files from Spaceship (`66.29.148.78:/home/sfbhenfezi/private_vpn/neverdark-data/`) to `gb-01`, verify SHA-256 checksums, switch DNS/Cloudflare Tunnel, verify `/health`, `/v3/checkout/catalog`, `/v1/servers`, and `/v1/catalog`.
   - **Rollback:** Point DNS/Cloudflare Tunnel back to `66.29.148.78` and restart Passenger *only after* syncing any new orders created during the cutover window back to Spaceship so zero payment or subscription records are lost.
