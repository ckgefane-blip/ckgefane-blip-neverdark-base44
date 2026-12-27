#!/usr/bin/env bash
# Back up the NEVERDARK control-plane state.
#
#   backup-payments.sh [DATA_DIR] [BACKUP_DIR]
#
# Everything the backend writes next to DATA_FILE is included: the account
# store, payment state, blueprint state, Telegram bot state, the release
# manifest, and the Ed25519 policy key plus the NEXUS CA key (losing those
# breaks signed policy and issued certificates). Copies are made 0600 inside a
# 0700 directory, so a backup directory is as sensitive as the data directory.
# Backups older than 30 days are removed.
#
# Restore: stop the backend, copy the files you need back into DATA_DIR under
# their original names, then start the backend again.
set -euo pipefail

DATA_DIR="${1:-/opt/neverdark/backend/data}"
BACKUP_DIR="${2:-/opt/neverdark/backups}"
STAMP=$(date -u +"%Y%m%d-%H%M%S")

if [ ! -d "$DATA_DIR" ]; then
  echo "backup failed: data dir $DATA_DIR does not exist" >&2
  exit 1
fi

mkdir -p "$BACKUP_DIR"
chmod 700 "$BACKUP_DIR"

FILES="state.json payments.json pay_codes.json pay_blueprint.json \
telegram_bot_state.json telegram_stars_test_state.json apk-release.json \
policy_ed25519.key nexus_ca.key"

copied=0
for f in $FILES; do
  src="$DATA_DIR/$f"
  [ -f "$src" ] || continue
  dst="$BACKUP_DIR/${STAMP}-${f}"
  cp -p "$src" "$dst"
  chmod 600 "$dst"
  if [ "$(wc -c <"$src")" != "$(wc -c <"$dst")" ]; then
    echo "backup failed: $f copied short" >&2
    exit 1
  fi
  copied=$((copied + 1))
done

if [ "$copied" -eq 0 ]; then
  echo "backup failed: nothing to copy in $DATA_DIR" >&2
  exit 1
fi

find "$BACKUP_DIR" -type f -mtime +30 -delete
echo "Backup complete: $STAMP ($copied files) -> $BACKUP_DIR"
