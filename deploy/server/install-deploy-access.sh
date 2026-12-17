#!/usr/bin/env bash
# install-deploy-access.sh — run as root ON the production VPS, once.
# Usage: sudo ./install-deploy-access.sh /path/to/neverdark_deploy.pub
# Creates the restricted muse-deploy account, installs the root-owned
# deploy/rollback scripts and a sudoers rule limited to exactly those two.
# Idempotent. No server address hardcoded; no secrets handled here.
set -euo pipefail

PUBKEY_FILE="${1:-}"
[ -n "$PUBKEY_FILE" ] && [ -f "$PUBKEY_FILE" ] || {
  echo "usage: sudo $0 /path/to/neverdark_deploy.pub" >&2; exit 2; }
[ "$(id -u)" -eq 0 ] || { echo "must run as root" >&2; exit 1; }
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"

# 1. Dedicated deployment account (no password, no shell features needed).
if ! id muse-deploy >/dev/null 2>&1; then
  adduser --disabled-password --gecos "" muse-deploy
fi
install -d -m 700 -o muse-deploy -g muse-deploy /home/muse-deploy/.ssh
# restrict = no forwarding, no PTY, no agent/X11; command execution only.
KEY_LINE="restrict $(tr -d '\n' < "$PUBKEY_FILE")"
touch /home/muse-deploy/.ssh/authorized_keys
grep -qxF "$KEY_LINE" /home/muse-deploy/.ssh/authorized_keys \
  || printf '%s\n' "$KEY_LINE" >> /home/muse-deploy/.ssh/authorized_keys
chown muse-deploy:muse-deploy /home/muse-deploy/.ssh/authorized_keys
chmod 600 /home/muse-deploy/.ssh/authorized_keys

# 2. Directories. Staging writable by muse-deploy; backend/backups root/app.
install -d -m 755 /opt/neverdark /opt/neverdark/backend
install -d -m 755 -o muse-deploy -g muse-deploy /opt/neverdark/staging
install -d -m 700 /opt/neverdark/backups

# 3. Root-owned restricted scripts (muse-deploy cannot modify them).
install -o root -g root -m 755 "$SCRIPT_DIR/neverdark-deploy" /usr/local/sbin/neverdark-deploy
install -o root -g root -m 755 "$SCRIPT_DIR/neverdark-rollback" /usr/local/sbin/neverdark-rollback

# 4. Sudoers: ONLY the two scripts, nothing else.
SUDOERS=/etc/sudoers.d/neverdark-deploy
cat > "$SUDOERS.tmp" <<'EOF'
muse-deploy ALL=(root) NOPASSWD: /usr/local/sbin/neverdark-deploy, /usr/local/sbin/neverdark-rollback
EOF
chmod 440 "$SUDOERS.tmp"
visudo -cf "$SUDOERS.tmp"
mv -f "$SUDOERS.tmp" "$SUDOERS"

# 5. Optional config template (no secrets in this file).
if [ ! -f /etc/neverdark-deploy.conf ]; then
  cat > /etc/neverdark-deploy.conf <<'EOF'
# NEVERDARK deploy script config — paths/ports only, NEVER secrets.
BACKEND_DIR=/opt/neverdark/backend
STAGING_DIR=/opt/neverdark/staging
BACKUP_ROOT=/opt/neverdark/backups
SERVICE=neverdark-backend
HEALTH_PORT=8080
HEALTH_PATH=/health
APP_USER=neverdark
EOF
  chmod 644 /etc/neverdark-deploy.conf
fi

cat <<'NEXT'
Done. Next steps:
  1. Confirm the backend unit exists: systemctl status neverdark-backend
  2. Get this server's SSH host fingerprint (verify out-of-band):
       ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub
  3. In GitHub: create protected environment "production" and add the
     DEPLOY_* environment secrets (see deploy/GITHUB_ACTIONS_SETUP.md).
  4. First workflow run: dry_run = true. Real deploy only after review.
NEXT
