#!/usr/bin/env bash
set -euo pipefail

DATA_DIR="${1:-/opt/neverdark/backend/data}"
BACKUP_DIR="${2:-/opt/neverdark/backups}"
STAMP=$(date -u +"%Y%m%d-%H%M%S")

mkdir -p "$BACKUP_DIR"
for f in payments.json state.json pay_codes.json pay_blueprint.json telegram_bot_state.json; do
  if [ -f "$DATA_DIR/$f" ]; then
    cp "$DATA_DIR/$f" "$BACKUP_DIR/${STAMP}-${f}"
  fi
done

# Keep 30 days of backups
find "$BACKUP_DIR" -type f -mtime +30 -delete
echo "Backup complete: $STAMP"
