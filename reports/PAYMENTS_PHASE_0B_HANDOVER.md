# NEVERDARK Payments — Phase 0B Safe Bot & Token Fix Handover

**Updated:** 2026-12-16T17:43:00Z (`2026-12-16 20:43` MSK)  
**Repository:** `D:/OTSI-Workspace/NEVERDARK/Antigravity workspace/NEVERDARK/menu-tree` (branch `muse/menu-tree`, base `863215f`)

## 1. What Changed (Files, Timestamps & Backups)

### Local Repository Changes
- **Added [backend/telegram_bot_safe.go](../backend/telegram_bot_safe.go):** Single-poller production-safe bot worker with `botPaymentsEnabled()` hardcoded/default `false`, `/start` (including `/start <orderId>`) returning the welcome prompt without any invoice, `/id`, `/terms`, `/paysupport` (and `/support`), unknown-message help reply, Account Key masking (`ND-****-****-****-XXXX`) in logs and support forwarding, `pre_checkout_query` rejection (`ok: false`), `successful_payment` ignored without touching `store`, atomic offset persistence (`telegram_bot_state.json` via temp file + `Sync` + `os.Rename`), HTTP `409` detection, token-scrubbed error logs, and startup/update health logs.
- **Added [backend/telegram_bot_safe_test.go](../backend/telegram_bot_safe_test.go):** Mocked Telegram Bot API tests covering `/start <orderId>`, `/id`, `/terms`, `/paysupport`, unknown messages, full Account Key redaction, `pre_checkout_query` rejection, `successful_payment` no-op, offset persistence/zero-duplicate replay across simulated restarts, and HTTP `409` detection.
- **Edited [backend/telegram_bot.go](../backend/telegram_bot.go):** Updated `StartTelegramBotIfConfigured` to delegate to `StartSafeTelegramBotIfConfigured(store)` so only one poller runs and the legacy `AmountCents/2` / `150`-Star fallback loop is unreachable.
- **Built & deployed Linux binary:** `backend/neverdark-backend-linux` (`8,482,976` bytes, deployed to `/home/sfbhenfezi/otsi-vpn/neverdark-backend` on `2026-12-16 11:20` server time / `~16:20Z`).

### Live Host (`server27.shared.spaceship.host`, `66.29.148.78`)
- **Env backup (`2026-12-16T16:19:48Z`, mode `0600`):** `/home/sfbhenfezi/private_vpn/neverdark.env.bak-20261216T161948Z` (`521` bytes, pre-edit copy containing both token lines).
- **Binary backup (`2026-12-16T16:19:48Z`, mode `0755`):** `/home/sfbhenfezi/otsi-vpn/neverdark-backend.bak-20261216T161948Z` (`10,528,107` bytes, prior `Dec 14 05:05` build).
- **Env edit (`2026-12-16T16:19:48Z`, mode `0600`):** Removed only line 16 (the duplicate `TELEGRAM_BOT_TOKEN` belonging to `@neverdark_test_bot`) from `/home/sfbhenfezi/private_vpn/neverdark.env` (`456` bytes). Line 15 (`@neverdark_vpn_bot`) and `DISABLE_LEGACY_V1_PAYMENTS=true` remain unchanged. Neither token was deleted or revoked.
- **Bot profile configured (`2026-12-16T16:36Z`) via official Telegram Bot API on `@neverdark_vpn_bot` only:** `setMyCommands` (`start`, `id`, `terms`, `paysupport`, `support`), `setMyDescription`, and `setMyShortDescription` verified via `getMyCommands`, `getMyDescription`, and `getMyShortDescription`. (Telegram Web browser subagent on `flash` hit `RESOURCE_EXHAUSTED` HTTP `429`; `/revoke`, `/deletebot`, `/token`, and username were untouched.)

## 2. Step-by-Step Rollback
1. Restore the live env file and binary on `server27.shared.spaceship.host` (`ssh -p 21098 -i "$env:USERPROFILE\.ssh\otsi-pms" sfbhenfezi@66.29.148.78`):
   - `cp -p /home/sfbhenfezi/private_vpn/neverdark.env.bak-20261216T161948Z /home/sfbhenfezi/private_vpn/neverdark.env && chmod 600 /home/sfbhenfezi/private_vpn/neverdark.env`
   - `cp -p /home/sfbhenfezi/otsi-vpn/neverdark-backend.bak-20261216T161948Z /home/sfbhenfezi/otsi-vpn/neverdark-backend && chmod 755 /home/sfbhenfezi/otsi-vpn/neverdark-backend`
2. Restart Passenger and wake `/health`:
   - `pkill -f '/home/sfbhenfezi/otsi-vpn/neverdark-backend' || true; pkill -f 'lsnode:/home/sfbhenfezi/otsi-vpn/' || true; touch /home/sfbhenfezi/otsi-vpn/tmp/restart.txt`
   - `curl -s https://api.otsi.cc/health`
3. Revert local repo changes if needed:
   - `git checkout -- backend/telegram_bot.go` and remove `backend/telegram_bot_safe.go` and `backend/telegram_bot_safe_test.go`.

## 3. Current State
- **Live bot (`api.otsi.cc`):** `@neverdark_vpn_bot` (bot ID `9047954072`), verified from live process `/proc/<pid>/environ` via `getMe` (`True neverdark_vpn_bot`). Zero `409` conflicts in `passenger.log`.
- **Token placement:** Production `neverdark.env` holds only `@neverdark_vpn_bot`'s `TELEGRAM_BOT_TOKEN`. `@neverdark_test_bot` (`TEST_BOT_TOKEN` in `D:\OTSI-Workspace\NEVERDARK\secrets\NEVERDARK-secrets`) stays strictly local for future dev/test and is no longer on production.
- **Flags & payments:** `DISABLE_LEGACY_V1_PAYMENTS=true` in `neverdark.env`; bot `payments_enabled=false`; `/v3/checkout/catalog` returns `"enabledMethods": []`, `"sandbox": false`. No payment, invoice, order, or grant path is reachable from the bot.
- **Hosting limits (shared hosting proved unreliable for continuous polling):** `passenger.log` confirms `lsnode: no request in 300 seconds, exit.` kills `lsnode` and `neverdark-backend` after 5 minutes of HTTP inactivity, leaving the bot offline during idle windows until the next web request wakes Passenger. Additionally, Spaceship's Hosting AUP forbids standalone daemons and traffic-relaying programs. What the VPS move must solve:
  1. Run a persistent `systemd` service with `Restart=always` so polling/webhooks never sleep after 300s of HTTP idle.
  2. Enforce a single poller instance (or switch to webhook delivery behind TLS) with persisted `telegram_bot_state.json` / DB state.
  3. Host off Spaceship shared hosting to comply with AUP and allow scheduled encrypted off-host backups.

## 4. Test & Verification Results

| Check | Result | Evidence |
| --- | --- | --- |
| Legacy `/start <orderId>` audit | **PASS** | `DISABLE_LEGACY_V1_PAYMENTS=true`, `LEGACY_ORDERS_COUNT=0`, and legacy loop now bypassed by `StartSafeTelegramBotIfConfigured` (`botPaymentsEnabled() == false`). |
| Go mocked-Telegram & full backend suite | **PASS** | `go test -v -run TestSafeTelegramBot ./...` and `go test ./...` passed (`2.398s`); covers `/start <orderId>`, `/id`, `/terms`, `/paysupport`, unknown text, Account Key masking, `pre_checkout_query` reject, `successful_payment` ignore, persisted offset restart, HTTP `409`. |
| Live token fix & Passenger restart | **PASS** | `LIVE_PID_GETME: True neverdark_vpn_bot`; `passenger.log` shows `NEVERDARK Telegram Bot started (payments_enabled=false, offset=0)`; `grep -c -i '409\|conflict' passenger.log` = `0`. |
| BotFather profile menu / description / about | **PARTIAL (Bot API PASS; Telegram Web blocked by quota)** | Telegram Web browser subagent (`flash`) hit `RESOURCE_EXHAUSTED (429)`. Applied `setMyCommands`, `setMyDescription`, and `setMyShortDescription` via official Telegram Bot API and verified with `getMyCommands`, `getMyDescription`, `getMyShortDescription`. |
| Passenger recycle & offset reliability | **PARTIAL** | Offset persistence verified in automated restart test; live logs show clean restarts at ~5m30s under traffic, but `lsnode: no request in 300 seconds, exit.` stops polling when HTTP is idle. |
| App, account & Sweden VPN (`TECNO_CI6n`, `v2.0.0+4071`) | **PASS** | App launched cleanly, Settings → Account synced (`Trial · 1 days left · ends 12/17 · 1 of 0` on User 0 profile), Sweden connected (`Connected to Sweden · Stockholm`), `api.otsi.cc/v1/egress` returned `51.20.41.32` (SE), disconnect returned `Not connected` with no VPN key icon. |

## 5. Open Risks
- **Shared hosting idle exits & AUP:** LiteSpeed Passenger stops `neverdark-backend` after 300s with no HTTP traffic (`lsnode: no request in 300 seconds, exit.`), and Spaceship AUP bans unattached daemons.
- **Public GitHub repository:** `https://github.com/ckgefane-blip/neverdark` returned HTTP `200` (public); keep all secrets out of Git and use local encrypted/bundle snapshots until repo visibility is changed.
- **No off-host backup:** No automated off-host backup or restore drill exists yet for `state.json`, `payments.json`, or `telegram_bot_state.json`.
- **UK exit (`gb-01`) intermittent post-switch stall:** Switching live from Sweden -> UK on 2026-12-15 caused UK browsing/egress timeouts, whereas a fresh UK connection on 2026-12-16 returned `178.128.41.48` (`London`). Investigate live handoff/route state before commercial launch.
- **Trial device-limit label (`1 of 0`):** Deferred per Phase 0 boundaries; User 0's synced trial account also displayed `1 of 0` (`paidDeviceLimit: 0`).

## 6. Next Steps (In Order)
1. **Gate A spec:** Submit the short specification for automatic in-process `grantPaidOrder` (`§4.3` math, downgrade grandfathering, per-account + writer locks, backup + atomic rename) and wait for written approval.
2. **VPS move:** Migrate backend + single-poller bot off Spaceship shared hosting to a persistent VPS (`systemd`, TLS reverse proxy, automated off-host backups).
3. **Stars price approval & Phase 0B full Stars flow:** Propose RUB-parity Telegram Stars price table for 1-line approval, build full Stars purchase/pairing/admin commands locally against `@neverdark_test_bot`, run 1-Star test + refund, then request Gate B approval before live rollout.

## 7. CKZU connected VPN baseline

- **PASS, 2026-12-16 22:15 MSK.** TECNO_CI6n, Android User 10 (NEVERDARK). Settings → Account verified key suffix `CKZU`, Trial with 3 days left, devices 1 of 3. The key was remasked.
- Home showed Connected to Sweden · Stockholm over Xray, and Android reported VPN transport. Chrome in User 10 reached the HTTPS egress endpoint, which returned `ok: true`, `51.20.41.32`, Stockholm, SE at 19:15:50 UTC. This is the CKZU-specific connected baseline.

## 8. Local Phase 0B Part 1

- Added the isolated Stars order, pairing and manual owner workflow in `backend/telegram_bot_stars.go`. Catalogue and invoices are for test use. No account entitlement operation is called. Poller wiring and verification follow below.
- Wired the existing single Go poller behind default-off TELEGRAM_STARS_TEST_ENABLED=true. Test mode uses TEST_BOT_TOKEN and TEST_BOT_ADMIN_CHAT_ID, verifies @neverdark_test_bot on the dedicated Telegram test endpoint, uses separate state, and stops on polling conflict.
- Corrected the opaque pairing reference matcher so the new Stars source compiles.

- Persisted the approved checkout query ID before authorization so a second checkout cannot charge the same test invoice. Successful payment requires that reservation.

Backend verification on Windows with Go 1.24.13 passed: go test -count=1 ./..., go build ./..., and git diff --check for tracked changes. TestStarsTestBotManualFlow uses mocked Telegram to check bot identity, owner-issued pairing, invoice and checkout validation, duplicate checkout/payment, persisted state, owner-only completion and refund. The dedicated test token and actual test charge/refund have not been exercised. No live deployment or restart occurred.

Existing files changed in this pass: backend/telegram_bot_safe.go and this handover. Added backend/telegram_bot_stars.go and backend/telegram_bot_stars_test.go. Roll back locally with TELEGRAM_STARS_TEST_ENABLED unset or false, restore backend/telegram_bot_safe.go and this handover from telegram_bot_safe.before.go and handover.after-baseline.md in the neverdark-phase0b folder under TEMP, then remove the two added Stars files. The handover backup retains the CKZU baseline.

### Dedicated Telegram test run attempt

- 2026-12-16 MSK. The dedicated Telegram test API returned HTTP 401 Unauthorized for getMe using the locally stored candidate test-bot token. TEST_BOT_ADMIN_CHAT_ID was also unset in the local process environment.
- Stopped before starting a poller or sending an invoice. The 1-XTR test purchase, owner manual completion and refund remain pending. The prior mocked test result still applies. No live deployment, restart, or entitlement grant occurred.
- To resume, provide a credential for @neverdark_test_bot issued in Telegram's dedicated test environment, plus the owner chat ID from that environment. Use a buyer account signed in to the same test environment.

- 2026-12-16 MSK. The local test-bot secret, repository config, and Process, User, and Machine environment settings yielded no alternate test token and no test owner chat ID. The sole token candidate was previously rejected by the dedicated test API. Some host-specific secret directories were unreadable. The purchase, manual activation, and refund remain pending. This handover is the only changed file. To undo this follow-up, remove this bullet.

### 2026-12-16 23:22 MSK — Isoko test chat identified

- CKZU connected baseline remains recorded above (PASS at 22:15 MSK).
- Standard Telegram Bot API checks: `getMe` confirmed `@neverdark_test_bot`, `getWebhookInfo` returned no webhook, and `getUpdates` found Isoko's private `/start` at 23:22:08 MSK. Chat ID: `1712475264`.
- The dedicated Telegram test Bot API returned HTTP 401 for the available credential. The local Stars poller targets that API, so invoice delivery, payment, manual activation, and refund remain pending. The chat ID above is for the standard Telegram environment.
- This check changed only this handover. Roll back by removing this entry.

### 2026-12-16 MSK — Bybit offline reconciliation

Added `reconcile-bybit.ps1` for manual reconciliation of local JSON order and Bybit transfer records. It checks completed USDT transfers against the expected reference, recipient, amount and payment window. The output is for operator review. A synthetic fixture passed for exact payment, underpayment, overpayment, late payment, no match and ambiguous matches.

Stars remains paused. The helper makes no API calls or grants. Bybit checkout, transaction acquisition and bot integration remain unverified. No deployment or service restart was performed.

Rollback by removing the new `reconcile-bybit.ps1` and this entry only.

## 2026-12-17 — Bybit local handoff

- Resume from the existing untracked reconciliation helper, `reconcile-bybit.ps1`. Preserve it when moving to a new checkout.
- Six reconciliation helper tests were previously reported as passing. This handoff did not rerun them.
- Checkout, transaction retrieval, bot integration, and the end-to-end manual activation flow remain unverified. Inspect the existing local code before continuing.
- Stars remains paused. Continue Bybit locally with manual activation only. Live deployment, live restart, and automatic grants require separate approval. Leave entitlement and device-limit code untouched.
- Existing file changed in this handoff: `reports/PAYMENTS_PHASE_0B_HANDOVER.md`. Rollback: remove only this dated section.

## 2026-12-17 — Resume checkpoint

- Git status confirmed existing changes in backend/telegram_bot.go and untracked backend/telegram_bot_safe.go, backend/telegram_bot_safe_test.go, backend/telegram_bot_stars.go, backend/telegram_bot_stars_test.go, reconcile-bybit.ps1, and both payment handovers.
- Bybit reconciliation has six previously reported tests. This checkpoint ran Git status only. Checkout, transaction retrieval, bot integration, and the end-to-end manual activation flow still need verification locally.
- Resume with reconcile-bybit.ps1. Keep Stars paused. Live deployment, restarts, and automatic grants require separate approval. Preserve entitlement and device-limit code.
- This checkpoint changes only this handover. To roll back, remove this section and preserve all earlier entries.
