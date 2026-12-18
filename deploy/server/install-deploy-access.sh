#!/usr/bin/env bash
# install-deploy-access.sh — USER-LEVEL setup on the Spaceship Passenger
# host. No root, no sudo, no systemd (shared hosting reality).
# Run as the hosting account user, from a copy of deploy/server/:
#   ./install-deploy-access.sh /path/to/neverdark_deploy.pub
# Installs: restricted authorized_keys entry, ~/otsi-vpn/{staging,backups,
# deploy-tools}, deploy/rollback scripts. Idempotent. No secrets handled.
set -euo pipefail

PUBKEY_FILE="${1:-}"
[ -n "$PUBKEY_FILE" ] && [ -f "$PUBKEY_FILE" ] || {
  echo "usage: $0 /path/to/neverdark_deploy.pub" >&2; exit 2; }
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
APP_DIR="${HOME}/otsi-vpn"
[ -d "$APP_DIR" ] || { echo "app dir not found: $APP_DIR (verify Passenger layout first)" >&2; exit 1; }

# 1. Restricted key: no forwarding/PTY/agent; command execution only.
#    NOTE: shared-hosting account is the app owner, so this key is
#    account-level — protect the GitHub environment accordingly.
install -d -m 700 "${HOME}/.ssh"
KEY_LINE="restrict $(tr -d '\n' < "$PUBKEY_FILE")"
touch "${HOME}/.ssh/authorized_keys"
grep -qxF "$KEY_LINE" "${HOME}/.ssh/authorized_keys" \
  || printf '%s\n' "$KEY_LINE" >> "${HOME}/.ssh/authorized_keys"
chmod 600 "${HOME}/.ssh/authorized_keys"

# 2. Directories + scripts.
install -d -m 755 "$APP_DIR/staging" "$APP_DIR/deploy-tools"
install -d -m 700 "$APP_DIR/backups"
install -m 755 "$SCRIPT_DIR/neverdark-deploy" "$APP_DIR/deploy-tools/neverdark-deploy"
install -m 755 "$SCRIPT_DIR/neverdark-rollback" "$APP_DIR/deploy-tools/neverdark-rollback"
if [ ! -f "$APP_DIR/deploy-tools/neverdark-deploy.conf" ]; then
  cat > "$APP_DIR/deploy-tools/neverdark-deploy.conf" <<'EOF'
# Paths only — NEVER secrets. Defaults match documented Passenger layout.
# APP_DIR=$HOME/otsi-vpn
# ENV_FILE=$HOME/private_vpn/neverdark.env
# DATA_DIR=$HOME/private_vpn/neverdark-data
# HEALTH_URL=https://api.otsi.cc/health
EOF
  chmod 644 "$APP_DIR/deploy-tools/neverdark-deploy.conf"
fi

cat <<'NEXT'
Done. Next steps:
  1. Verify health: curl -fsS https://api.otsi.cc/health
  2. Host fingerprint (from hosting panel/console if available, else
     ssh-keyscan from your machine and verify out-of-band).
  3. GitHub: protected environment "production" + DEPLOY_* secrets
     (deploy/GITHUB_ACTIONS_SETUP.md). DEPLOY_USER = hosting account user,
     DEPLOY_PORT = documented SSH port for this host.
  4. First workflow run: dry_run = true. Real deploy only after review.
NEXT
