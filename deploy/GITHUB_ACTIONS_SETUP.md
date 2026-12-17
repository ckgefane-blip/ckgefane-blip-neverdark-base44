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

Copy `deploy/server/` from this repo to the server, then:

```bash
sudo ./install-deploy-access.sh /path/to/neverdark_deploy.pub
```

This creates the restricted `muse-deploy` account (key with `restrict`),
`/opt/neverdark/{backend,staging,backups}`, root-owned
`/usr/local/sbin/neverdark-deploy` + `neverdark-rollback`, and a sudoers
rule allowing `muse-deploy` to run only those two scripts. Idempotent.

Verify the backend unit and health port match `/etc/neverdark-deploy.conf`
(defaults: service `neverdark-backend`, binary
`/opt/neverdark/backend/neverdark-backend`, env
`/opt/neverdark/backend/.env`, health `http://127.0.0.1:8080/health`).
Production `.env`, payment records, subscriptions and entitlements stay
on the server and are preserved; backups are timestamped under
`/opt/neverdark/backups/`.

Get the SSH host fingerprint from the server console (out-of-band):

```bash
ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub
```

Then, from your machine, capture the host key and check its fingerprint
matches the console value before trusting it:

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
| `DEPLOY_PORT` | SSH port (e.g. `22`) |
| `DEPLOY_USER` | `muse-deploy` |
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
deploy if payment-provider flags are enabled in `.env` (initial state),
takes a timestamped backup, swaps atomically, restarts only
`neverdark-backend`, polls `/health` for 30 s, and rolls back
automatically on failure.

## 5. Rollback

Automatic on failed health check. Manual, on the server as root (or via
the restricted account):

```bash
sudo /usr/local/sbin/neverdark-rollback            # latest backup
sudo /usr/local/sbin/neverdark-rollback <backup-dir-name>
```

Restores the backed-up binary, restarts only the backend, verifies
health. Live config/data are preserved (restored only if missing), so
newer payment/subscription records are not lost.
