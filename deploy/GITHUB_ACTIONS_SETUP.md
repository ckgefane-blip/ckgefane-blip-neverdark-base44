# NEVERDARK backend deployment — GitHub Actions setup

Manual trigger only. No automatic deployment on push. Stars paused,
payment providers disabled initially, no automatic grants. Only the
backend unit is restarted; Xray is untouched. No server address is
hardcoded anywhere in this repo — host/port/user/key are secrets.

> Singapore (the old node) is dropped and excluded from all deployment
> work. Configure only the current, explicitly authorized production
> server.

## 1. Generate the dedicated deployment key (on your own machine)

```bash
ssh-keygen -t ed25519 -f neverdark_deploy -C "neverdark-github-actions-deploy"
```

- `neverdark_deploy.pub` → goes on the server (step 2).
- `neverdark_deploy` (private) → goes ONLY into the GitHub environment
  secret `DEPLOY_SSH_KEY` (step 3). Never commit it, never paste it in
  chat. Delete your local private copy after adding the secret if you
  don't need it.

## 2. Prepare the server (as root, on the production VPS)

Copy `deploy/server/` to the hosting account (scp -O, documented SSH port), then:

```bash
./install-deploy-access.sh /path/to/neverdark_deploy.pub
```

User-level only (shared hosting: no root/sudo/systemd). This installs a
restricted key (`restrict`) for the hosting account, creates
`~/otsi-vpn/{staging,backups,deploy-tools}` and the deploy/rollback
scripts there. Idempotent. Note: the key is account-level, so protect
the GitHub `production` environment with required reviewers.

Documented layout: binary `~/otsi-vpn/neverdark-backend` (Passenger via
`app.cjs`), env `~/private_vpn/neverdark.env`, data
`~/private_vpn/neverdark-data/`, restart via `pkill` +
`touch ~/otsi-vpn/tmp/restart.txt`, health `https://api.otsi.cc/health`.
Overrides: `~/otsi-vpn/deploy-tools/neverdark-deploy.conf` (paths only).
Production env, payment records, subscriptions and entitlements are
preserved; backups are timestamped under `~/otsi-vpn/backups/`.

Get the SSH host fingerprint from the server console (out-of-band):

```bash
(shared hosting: use the hosting panel's SSH fingerprint if shown).

Then, from your machine, capture the host key and check its fingerprint
matches the panel/console value before trusting it:

```bash
ssh-keyscan -p <SSH_PORT> <SERVER_HOST> > known_hosts.txt
ssh-keygen -lf known_hosts.txt
```

## 3. GitHub: protected environment + secrets

Repo `ckgefane-blip/neverdark` → **Settings → Environments → New
environment → `production`**. Enable **Required reviewers** (add
yourself) so every deployment needs your approval. Then in that
environment → **Environment secrets → Add secret**, create exactly:

| Secret | Value |
|---|---|
| `DEPLOY_HOST` | Production VPS public IP or hostname |
| `DEPLOY_PORT` | Documented SSH port for this host (`21098`) |
| `DEPLOY_USER` | Hosting account user (documented: `sfbhenfezi`) |
| `DEPLOY_SSH_KEY` | Full contents of the private key file `neverdark_deploy` |
| `DEPLOY_KNOWN_HOSTS` | Contents of the verified `known_hosts.txt` from step 2 |

No other secrets are needed. Bybit/provider credentials stay in the
server `.env` only — never in GitHub, never in the repo.

## 4. Run it

Actions → **Deploy backend (manual)** → Run workflow:

1. `confirm` = `DEPLOY`
2. `expected_live_build` = build currently served by
   `https://api.otsi.cc/apk-meta` (4071 at time of writing). The
   workflow fails if live differs — production moved; re-verify newer
   work before deploying over it.
3. First run: `dry_run` = **true** (checks paths/unit/health on the
   server, no swap, no restart). Approve the `production` environment
   gate when prompted.
4. Real deployment: same, with `dry_run` = **false**, only after the
   dry run passes and you explicitly authorize it.

The workflow runs `go vet`, `go build`, and the full uncached backend
test suite before any deployment step; any failure stops it. On the
server, `neverdark-deploy` verifies the binary checksum, refuses to
deploy if payment-provider flags are enabled in the env file (initial
state), takes a timestamped backup (binary+env+data), swaps atomically,
restarts Passenger (`tmp/restart.txt`), polls
`https://api.otsi.cc/health`, and rolls back automatically on failure.

## 5. Rollback

Automatic on failed health check. Manual, on the server as root (or via
the restricted account):

```bash
~/otsi-vpn/deploy-tools/neverdark-rollback            # latest backup
~/otsi-vpn/deploy-tools/neverdark-rollback <backup-dir-name>
```

Restores the backed-up binary, restarts only the backend, verifies
health. Live config/data are preserved (restored only if missing), so
newer payment/subscription records are not lost.

## Current documented backend location — assessment (2026-12-17)

Source: `HANDOVER.md` §A + `reports/PAYMENTS_PHASE_0_HANDOVER.md` +
`reports/PAYMENTS_PHASE_0B_HANDOVER.md` on `main`.

| Item | Documented reality |
|---|---|
| Host | Spaceship shared hosting (`server27.shared.spaceship.host`), LiteSpeed + Passenger; **no systemd, no root** |
| App | `~/otsi-vpn/neverdark-backend`, spawned by `app.cjs` (lsnode) |
| Env / data | `~/private_vpn/neverdark.env`, `~/private_vpn/neverdark-data/` (state/payments JSON) |
| Restart | `pkill` backend + lsnode, `touch ~/otsi-vpn/tmp/restart.txt`, wake `/health` |
| SSH | Hosting account user, documented port 21098 (values go in secrets, not repo) |
| Gateways | London `gb-01` (DigitalOcean) + Stockholm `se-02` (AWS eu-north-1) — Xray exits, untouched by deploys |
| Singapore | Dropped; excluded from all deployment work |

Known Passenger limits (from phase-0 reports): app killed after ~300 s
HTTP inactivity (Telegram bot polling stops when idle, recycles ~5 min
under traffic), shared CPU/RAM, AUP forbids standalone daemons, no
automated off-host backup yet, single-writer JSON store risk under
process overlap.

### Recommendation: move backend + bot to Stockholm `se-02` (AWS), keep London as pure gateway

| Option | Verdict |
|---|---|
| Stay Passenger | Works for API, but bot/reconciliation scheduler die when idle; AUP risk; no root/systemd/cron control. Not steady-state for payments. |
| **Stockholm `se-02` (recommended)** | Already a proven live exit (egress verified), AWS reliability, EU latency good for RU/EU users, full systemd + backups + monitoring; backend load is tiny next to Xray. Add separate systemd unit + resource limits so API never starves the gateway; keep Xray config untouched. |
| London `gb-01` | Viable, but documented intermittent post-switch stall (2026-12-15) — fix/verify gateway stability first; don't stack control plane on the flakier node. |

Recommendation only — no move executed. Decision + migration window are
the owner's; deploy workflow targets Passenger layout until then and
adapts via `neverdark-deploy.conf` paths after any move.

### HANDOVER infra sections needing update

- Any systemd/`/opt/neverdark` assumptions (repo `deploy/neverdark-backend.service`
  does not match production Passenger layout).
- Singapore node references (dropped 2026-12-17).
- Live build references pre-4071; backend binary provenance vs `main` SHA.
- Backup/restore: manual `.bak-*` only; no off-host backup or restore drill.
- Duplicate `TELEGRAM_BOT_TOKEN` note is resolved in phase-0B (single
  production token) — HANDOVER should say so.

## Workflow file placement (one-time)

The workflow source is committed at
`deploy/github-actions/deploy-backend.yml` because the automation
integration that pushed it lacks GitHub `workflows` permission
(`403 Resource not accessible by integration` on `.github/workflows/`).
Activate it once, either:

- GitHub web UI: create file `.github/workflows/deploy-backend.yml`
  with the exact contents of `deploy/github-actions/deploy-backend.yml`, or
- `git mv deploy/github-actions/deploy-backend.yml .github/workflows/`
  from a local clone and push, or
- grant the GitHub App `workflows` permission and re-push.

Until then the workflow does not exist in Actions and nothing can run.
