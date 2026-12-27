# NEVERDARK — Production Assembly

This document describes the production assembly of the NEVERDARK ecosystem as it
exists in this repository. It records only what was verified first-hand while
assembling it; anything that was not executed is marked as such.

Owner-controlled documents (`HANDOVER.md`, `STATUS.md`, `CLAUDE_BRIEF.md`) are
inputs to this work and were not modified.

## 1. Source of truth

| Component | Source of truth | Notes |
| --- | --- | --- |
| Backend (landing page, owner console, API, payments, Telegram bot) | `backend/` in this repository | Go 1.24, standard library only, module `github.com/otsi/neverdark/backend` |
| Android client | `app/` in this repository | Flutter; built with `flutter build apk` |
| NEXUS transport / lab | `transport-manager/`, `edge-worker/` | Not part of the customer payment path |
| Deployment scripts | `deploy/`, `.github/workflows/deploy-backend.yml` | Manual-only workflow, see §6 |
| Base44 sandbox | Environment configuration (separate config repo) | Development preview only, see §3 |

Rule: a production component is edited here and nowhere else. The Base44
sandbox runs this same source, so a preview result is evidence about the code,
not a second copy of it.

## 2. Architecture (as assembled and verified)

One Go process is the whole server side:

- `GET /` — landing page (`backend/landing.html`, embedded by `landing_ui.go`)
- `GET /admin` — owner console (`backend/admin_ui.go`)
- `/v1/*` — accounts, nodes, gifts, public catalogue, subscription links
- `/v2/*` — owner-confirmed payment system (`pay_*.go`): payment card, orders,
  claim, admin claims/confirm/reject/partial/refund, settings, ledger
- `/v1/orders`, `/v1/link/*`, `/v1/webhooks/*`, `/admin/orders*` — payment
  blueprint v1.2 layer (`pay_blueprint.go`), provider flags off by default
- `/v3/checkout/*` — device-tier checkout catalogue
- `/health`, `/apk-meta` — operations

State is JSON under the data directory (`DATA_FILE`, default `data/state.json`;
payments, codes, blueprint state and bot offsets are derived from the same
directory). The Android app talks to the same base URL with an Account Key.

The Telegram bot (`telegram_bot_safe.go`) is a long-poll worker inside the same
process, started when `TELEGRAM_BOT_TOKEN` is set.

### Why production stays on the Go backend

Verified in this environment:

- The Base44 project runs the Go backend from source in a development container
  and serves it on the preview port. It is a development preview, not a
  publishing path for Go services.
- Base44 has no mechanism here to deploy or host the Go binary, the JSON state,
  the payment webhooks or the Telegram long-poll worker.
- The production address `https://api.otsi.cc/` and `https://api.otsi.cc/admin`
  are served by that same Go binary on shared hosting (Passenger), with the
  landing page and console on the same origin as the API.

Therefore: **single origin, Go backend authoritative**. The landing page, the
owner console and the API share one host, which keeps cookies, CORS and webhook
URLs trivial. Publishing a separate Base44 frontend over `api.otsi.cc` would
break `/v1`, `/v2`, `/v3`, `/admin`, payment webhooks and the Telegram webhook
path — it was not done and must not be done without a verified routing plan.

## 3. Base44 environment findings

- One Compose service `web` builds `backend/` from the bind-mounted source and
  restarts on `.go` changes; host port 3000 is the preview.
- `DISABLE_LEGACY_V1_PAYMENTS=1` matches production posture: the old
  unauthenticated v1 payment handlers are not registered.
- Secrets arrive through `/run/base44/app.env`; `BYBIT_UID` is present. The
  sandbox has no `SBP_*`/`NGN_*` details and no `ADMIN_SECRET`, so those paths
  show their honest "not configured" state.
- Placeholder receiving values (`123456789`,
  `T9yD14Nj9j7xAB4dbGeiX9h8unkKHxuWwb`) are refused by `usdt_details.go`; a
  real Bybit UID is required to offer USDT.

## 4. Payment lifecycle (verified)

`/v2` is the live payment path used by the landing page and the Android app:

1. `GET /v2/payment-card` (account key) — plans, prices, enabled ways.
2. `POST /v2/orders` — order with a unique offset amount.
3. `POST /v2/orders/{id}/claim` — customer submits proof (note / tx reference).
4. `GET /v2/admin/claims` (owner secret) — the claim queue.
5. `POST /v2/admin/orders/{id}/confirm` — grants days exactly once.
   `confirm-partial`, `reject`, `refund` cover the other outcomes.
6. Ledger (`/v2/admin/ledger.csv`) and audit records are written on each step.

Verified on a throwaway instance (separate data file, no real money): order
created, claimed, listed for the owner, approved (account 3 → 33 days), a repeat
approval kept 33 days, a rejected order granted nothing, and the ledger showed
the sale row.

The blueprint layer (`/v1/orders`, `/admin/orders/{id}/accept`) stays behind
`PAYMENTS_V2_ENABLED` and provider flags. Owner approval there now also accepts
a *claimed* order (transaction ID or sender UID on file), because the owner
verifies the transfer in the receiving account; an unclaimed order is still
refused.

### Exactly-once approval (verified)

Approval now claims the order under the service lock (`bpService.fulfilling`)
before releasing it, so two approvals racing from two console tabs cannot grant
twice. Measured with `TestConcurrentAdminAcceptGrantsOnce`: 8 simultaneous
`AdminAccept` calls produced **one** entitlement grant, **one** `admin_accept`
audit row and **one** customer confirmation; the losers answered
`409 APPROVAL_IN_PROGRESS`. A later retry returns the fulfilled order and grants
nothing. Before the guard, the same test granted 8 times — the defect was
reproduced before it was fixed, and the fix re-verified with the race detector.

`TestBlueprintOrderSurvivesRestart` reloads the state file the way a restarted
process does and confirms the order, its payment claim, the tx-ID dedupe entry,
the Telegram link and the fulfilled state all survive, and that a post-restart
approval grants nothing.

## 5. Telegram customer journey

Steps and where each one lives:

| # | Step | Implementation | Status |
| --- | --- | --- | --- |
| 1 | Customer opens the bot | `/start` in `telegram_bot_safe.go` | implemented, integration-tested with a mock API |
| 2 | Links the NEVERDARK account | app issues a code (`POST /v1/link/code`), bot `/link CODE` redeems it | implemented, integration-tested |
| 3 | Views plans | `/plans` (buttons per device tier) | implemented, integration-tested |
| 4 | Creates an order | `pay:plan:* → pay:cur:* → pay:method:*` callbacks | implemented, integration-tested |
| 5 | Receives payment instructions | order code, amount, receiving UID, 60-minute window | implemented, integration-tested |
| 6 | Submits proof | `POST /v1/orders/{id}/crypto-claim`, or "I have paid" callback | implemented, integration-tested |
| 7 | Owner is notified | `bpService.Alert` → `TELEGRAM_ADMIN_CHAT_ID` | implemented, integration-tested |
| 8 | Verified, approved or rejected | `POST /admin/orders/{id}/accept` (owner secret) / `reject` | implemented, integration-tested through the real HTTP route, including the 403 without the secret |
| 9 | Entitlement activated | `ManualActivator` → existing `PayService.Confirm` | implemented, integration-tested (fake activator in tests); exactly once under concurrent approval |
| 10 | Customer confirmation | `bpService.NotifyCustomer` to the linked Telegram user | implemented, integration-tested |

Nothing above contacted the real Telegram API or granted real access: the test
replaces Telegram with a local mock and the activator with a counter.

## 6. Deployment procedure (existing, manual)

Production runs on shared hosting behind Passenger at `api.otsi.cc`.

1. **Build and verify** — the manual workflow `.github/workflows/deploy-backend.yml`
   requires the operator to type `DEPLOY`, pass `expected_live_build` (checked
   against `https://api.otsi.cc/apk-meta`) and runs `go vet`, a static build,
   `go test ./... -count=1`, then uploads the binary as an artifact.
2. **Dry run first** — run the same workflow with `dry_run: true`; it checks
   server paths, unit state and health without swapping anything.
3. **Swap** — `deploy/server/neverdark-deploy` on the host installs the binary
   and restarts the Passenger app (`tmp/restart.txt`).
4. **Rollback** — `deploy/server/neverdark-rollback` restores the previous
   binary and restarts.
5. **Backup** — `deploy/backup-payments.sh <data-dir> <backup-dir>` archives the
   JSON state; the runbook schedules it daily (`deploy/PRODUCTION_LAUNCH.md`).

### SSH port guard

The workflow's SSH command used to fall back to port **22** when `DEPLOY_PORT`
was empty. That is both forbidden here (the production SSH port is 21098) and a
silent two-minute timeout. It now defaults to 21098 and still lets `DEPLOY_PORT`
override it. The most recent dispatched run failed exactly that way —
`ssh: connect to host *** port 22: Connection timed out` — which shows
`DEPLOY_PORT` was not set in the `production` environment when it ran. The
connection was attempted, so `DEPLOY_HOST`, `DEPLOY_USER`, `DEPLOY_SSH_KEY` and
`DEPLOY_KNOWN_HOSTS` are present; only the port was missing.

The key-install step also wrote the secret with a doubled backslash
(`%s\\n` in the YAML) instead of a real newline, so `deploy_key` and
`known_hosts` would have ended with a literal `\n` and no trailing newline —
malformed key material that fails the first real connection even after the port
is fixed. Both the active workflow and the reference copy under
`deploy/github-actions/` now emit a real newline, and the reference copy's port
default is 21098 too, so no copy of the workflow can fall back to port 22.

Local equivalent (what was used to verify this branch):

```sh
docker compose --project-name app --project-directory "$BASE44_PROJECT_ROOT" \
  -f "$BASE44_CONFIG_ROOT/docker-compose.base44.yml" exec -T web \
  sh -c 'cd /workspace/backend && go test ./... -count=1'
```

## 7. Configuration required before selling

These are configuration, not code gaps. Each one is enforced by the code
(refusing to invent prices or receiving details):

- `ADMIN_SECRET` (32+ chars) and optionally `ADMIN_TOTP_SECRET`,
  `CONFIRMER_SECRET` for the owner console.
- `BYBIT_UID` — a real Bybit UID; placeholders are refused.
- `SBP_PHONE`, `SBP_BANK`, `SBP_RECIPIENT` and `NGN_BANK_NAME`,
  `NGN_ACCOUNT_NUMBER`, `NGN_ACCOUNT_NAME` to offer those ways.
- Device-tier prices per currency for USD/USDT/NGN (built-in table ships RUB
  only); until they are set the landing page shows "coming soon" for those
  methods instead of a price.
- `TELEGRAM_BOT_TOKEN` and `TELEGRAM_ADMIN_CHAT_ID` to run the bot and owner
  alerts.
- For the blueprint layer only: `PAYMENTS_V2_ENABLED` plus provider flags
  (`BYBIT_ENABLED`, `LAVA_ENABLED`, …) and `PAY_PRICE_<CUR>_<DEVICES>`.

## 8. Status matrix

| Area | Status |
| --- | --- |
| Landing page, catalogue, registration, account key | implemented, locally tested, verified in preview |
| Owner console page + API gates | implemented, locally tested (HTTP), auth gate verified |
| `/v2` payment lifecycle (claim, confirm, repeat, reject, ledger) | implemented, locally + integration tested on a throwaway instance |
| Telegram journey (steps 1–10) | implemented, integration tested with a mock Telegram API |
| Bot against the real @neverdark_vpn_bot | **not verified** — needs the real token and owner authorisation |
| Provider-verified payments (Bybit API, Lava, CryptoBot, NGN) | **not verified** — flags off, no credentials |
| Owner approval exactly once (concurrent approvals) | implemented, reproduced as broken (8 grants) then fixed, re-verified with `-race` |
| Restart recovery of orders, claims, links, entitlements | implemented, verified by reloading the state file in a test |
| Default-branch suite under the production posture (`DISABLE_LEGACY_V1_PAYMENTS=1`) | 5 legacy-route tests returned 404 on the default branch; fixed on this branch by enabling the v1 routes those tests exercise. The reported `UpdateSettings` nil-map panic did **not** reproduce on either branch (default branch passes fully with legacy enabled, and fails only those 5 tests with legacy disabled — no panic); a regression test (`pay_settings_regression_test.go`) now locks the nil-map-safe load and update path. |
| Production deployment | **not performed** — blocked on the missing `DEPLOY_PORT` secret and the owner's explicit go-ahead |
| Staging | none exists |

## 9. New repository: `Never-dark-production`

The Base44 tooling available in this session can read this repository and open
pull requests against it. It cannot create a GitHub repository: the GitHub
integration is scoped to the connected repository and exposes no repository
creation call. No repository was created, and none is claimed.

Required permission (either one):

- **Owner creates the repository** (simplest): create `Never-dark-production`
  on GitHub, then push this branch's tree to it:
  ```sh
  git remote add production https://github.com/<owner>/Never-dark-production.git
  git push production assemble-production-ecosystem:main
  ```
- **Grant repo-creation rights** to the GitHub app/token used here (GitHub App
  permission `Administration: read & write` on the owner account, or a token
  with the `repo` scope for a classic PAT), then the repository can be created
  and pushed from this session.

What the new repository should contain, in this order: `backend/`, `deploy/`,
`app/`, `transport-manager/`, `edge-worker/`, `specs/`, `reports/`,
`.github/workflows/`, and this document. `HANDOVER.md`, `STATUS.md` and
`CLAUDE_BRIEF.md` are owner-controlled and should be copied only with the
owner's approval.

Do not run the deploy workflow, change DNS or republish `api.otsi.cc` until the
owner approves a deployment window.

## 10. Remaining blockers

1. GitHub repository creation needs the permission described in §9.
2. **`DEPLOY_PORT` is not set** in the `production` environment secrets. Add it
   with the value `21098` (Settings → Environments → production → Environment
   secrets, or the repository secrets). This session's GitHub integration has no
   `secrets` permission, so it cannot read, confirm or set it — the API refuses
   with *"the GitHub App install … doesn't grant the permission this needs
   (granted: … workflows: write)"*. Grant `Secrets: read` (to verify) and
   `Secrets: write` (to set it) at
   https://github.com/settings/installations/196792120/permissions/update, or add
   the secret by hand.
   The workflow also cannot be dispatched from this session: the `gh`
   integration rejects `workflow run --ref` and can only dispatch on the default
   branch. Trigger the dry run from the GitHub UI (Actions → Deploy backend
   (manual) → Run workflow → branch `assemble-production-ecosystem`) or after
   this PR merges.
3. A real Bybit UID and, if wanted, SBP/NGN details plus device-tier prices.
4. A real bot token and admin chat ID to exercise the bot against Telegram.
5. Owner authorisation for a production deployment and for one real-money
   purchase test (the existing runbook asks for it before opening to customers).
6. Provider-verified automatic reconciliation (Bybit API keys) if manual
   confirmation is to be reduced; not implemented.
