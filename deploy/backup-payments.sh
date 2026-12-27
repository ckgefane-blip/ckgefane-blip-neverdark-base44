#!/bin/sh
# Usage: backup-payments.sh [DATA_DIR] [BACKUP_DIR]
#   DATA_DIR    control-plane state directory (default: /var/lib/neverdark-cp)
#   BACKUP_DIR  archive destination (default: /opt/neverdark/backups)
#   NEVERDARK_OPTIONAL_STATE_FILES  space-separated state files allowed to be absent
# Backs up NEVERDARK control-plane state to a timestamped archive, writes a SHA-256
# checksum beside it, verifies the archive by re-extracting it, keeps 30 days of
# history, and exits non-zero on any failure. Run it as root or as the
# neverdark-cp service user: the data directory is mode 0700. The state files hold
# customer data, so this script reads no secrets and writes none.
set -eu

DATA_DIR="${1:-/var/lib/neverdark-cp}"
BACKUP_DIR="${2:-/opt/neverdark/backups}"
RETENTION_DAYS=30

# State files the control plane keeps next to DATA_FILE (see backend/server.go and
# backend/telegram_bot_safe.go). A missing one is an error: a silent partial backup
# looks complete but cannot restore payments.
EXPECTED_STATE_FILES="state.json payments.json pay_codes.json pay_blueprint.json telegram_bot_state.json"
# Files some features create lazily (Telegram bot, pay codes, blueprint). Declare them
# here only when this host legitimately has no such file, e.g.
#   NEVERDARK_OPTIONAL_STATE_FILES="telegram_bot_state.json"
OPTIONAL_STATE_FILES="${NEVERDARK_OPTIONAL_STATE_FILES:-}"

STAMP=$(date -u +"%Y%m%d-%H%M%S")

umask 077

fail() {
	printf 'ERROR: %s\n' "$*" >&2
	exit 1
}

# A backup that cannot be verified must not be left behind looking complete.
verify_fail() {
	rm -f "$ARCHIVE" "$CHECKSUM_FILE"
	fail "verification failed, archive discarded: $*"
}

is_optional() {
	case " $OPTIONAL_STATE_FILES " in
	*" $1 "*) return 0 ;;
	*) return 1 ;;
	esac
}

sha256_hex() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | awk '{print $1}'
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | awk '{print $1}'
	elif command -v openssl >/dev/null 2>&1; then
		openssl dgst -sha256 "$1" | awk '{print $NF}'
	else
		return 1
	fi
}

# 1. Loud pre-flight. Every expected state file must be present and readable before
# anything is written, so a backup is never silently incomplete.
[ -d "$DATA_DIR" ] || fail "data directory not found: $DATA_DIR (pass the control-plane state directory as the first argument)"
[ -r "$DATA_DIR" ] || fail "data directory not readable: $DATA_DIR (run as root or as the neverdark-cp service user)"

missing=""
present=""
for f in $EXPECTED_STATE_FILES; do
	if [ ! -f "$DATA_DIR/$f" ]; then
		if is_optional "$f"; then
			printf 'WARNING: expected state file absent but declared optional: %s/%s\n' "$DATA_DIR" "$f" >&2
		else
			printf 'ERROR: expected state file missing: %s/%s\n' "$DATA_DIR" "$f" >&2
			missing="$missing $f"
		fi
	elif [ ! -r "$DATA_DIR/$f" ]; then
		printf 'ERROR: expected state file not readable: %s/%s\n' "$DATA_DIR" "$f" >&2
		missing="$missing $f"
	else
		present="$present $f"
	fi
done
[ -z "$missing" ] || fail "aborting backup, missing or unreadable:$missing (set NEVERDARK_OPTIONAL_STATE_FILES to allow lazily created files to be absent)"
[ -n "$present" ] || fail "no state files to back up in $DATA_DIR"

# 2. Destination.
mkdir -p "$BACKUP_DIR" || fail "cannot create backup directory: $BACKUP_DIR"
[ -d "$BACKUP_DIR" ] || fail "backup path is not a directory: $BACKUP_DIR"
[ -w "$BACKUP_DIR" ] || fail "backup directory not writable: $BACKUP_DIR"

tmpdir=$(mktemp -d "${TMPDIR:-/tmp}/neverdark-backup.XXXXXX") || fail "cannot create temporary directory"
cleanup() { rm -rf "$tmpdir"; }
trap cleanup 0
trap 'cleanup; exit 1' 1 2 15

# Never overwrite an earlier backup from the same second.
ARCHIVE_NAME="neverdark-state-$STAMP.tar.gz"
n=0
while [ -e "$BACKUP_DIR/$ARCHIVE_NAME" ]; do
	n=$((n + 1))
	[ "$n" -lt 100 ] || fail "too many backups for timestamp $STAMP in $BACKUP_DIR"
	ARCHIVE_NAME="neverdark-state-$STAMP-$n.tar.gz"
done
ARCHIVE="$BACKUP_DIR/$ARCHIVE_NAME"
CHECKSUM_FILE="$ARCHIVE.sha256"

# 3. Write the archive (file names only, no directory prefix).
# shellcheck disable=SC2086
if ! tar -czf "$ARCHIVE" -C "$DATA_DIR" $present; then
	rm -f "$ARCHIVE"
	fail "tar failed writing $ARCHIVE"
fi
[ -s "$ARCHIVE" ] || verify_fail "archive is empty: $ARCHIVE"

# 4. Checksum file next to the archive (sha256sum -c compatible format).
hex=$(sha256_hex "$ARCHIVE") || fail "no SHA-256 tool found (need sha256sum, shasum or openssl)"
printf '%s  %s\n' "$hex" "$ARCHIVE_NAME" >"$CHECKSUM_FILE" || fail "cannot write checksum file: $CHECKSUM_FILE"

# 5. Verify what was written: re-hash the archive, then re-extract it and compare each
# file with the source byte for byte.
actual=$(sha256_hex "$ARCHIVE") || verify_fail "cannot re-hash archive: $ARCHIVE"
[ "$actual" = "$hex" ] || verify_fail "checksum mismatch after writing $ARCHIVE"

mkdir "$tmpdir/extract" || verify_fail "cannot create verification directory"
if ! tar -xzf "$ARCHIVE" -C "$tmpdir/extract"; then
	verify_fail "archive failed integrity check (tar -xzf): $ARCHIVE"
fi
for f in $present; do
	[ -f "$tmpdir/extract/$f" ] || verify_fail "archive is missing expected file: $f"
	src_sum=$(sha256_hex "$DATA_DIR/$f") || verify_fail "cannot hash source file: $DATA_DIR/$f"
	out_sum=$(sha256_hex "$tmpdir/extract/$f") || verify_fail "cannot hash archived file: $f"
	[ "$src_sum" = "$out_sum" ] || verify_fail "archived copy differs from source: $f"
done

# 6. Keep 30 days of backups (unchanged retention behaviour).
find "$BACKUP_DIR" -type f -mtime "+$RETENTION_DAYS" -delete || fail "retention cleanup failed in $BACKUP_DIR"

bytes=$(wc -c <"$ARCHIVE" | tr -d ' ')
printf 'Backup complete: %s\n' "$STAMP"
printf '  data:     %s\n' "$DATA_DIR"
printf '  archive:  %s (%s bytes)\n' "$ARCHIVE" "$bytes"
printf '  checksum: %s\n' "$CHECKSUM_FILE"
printf 'Restore with: cd %s && tar -xzf %s\n' "$DATA_DIR" "$ARCHIVE_NAME"
