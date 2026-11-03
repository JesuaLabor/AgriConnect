#!/usr/bin/env bash
# Encrypted backup of the AgriConnect database (everything, including beneficiary lists in GridFS).
#
#   MONGO_URI=... BACKUP_PASSPHRASE=... scripts/backup.sh [output-dir]
#
# Needs mongodump (MongoDB Database Tools) and openssl. Set MONGODUMP_BIN to use another command (for example a wrapper that runs
# mongodump in a container). The file is `agriconnect-<UTC time>.archive.gz.enc` (AES-256, PBKDF2): the passphrase is kept
# SEPARATELY from the backup, and so is AI_KEY_ENCRYPTION_KEY: without that key the encrypted beneficiary lists, two-step
# sign-in secrets and AI keys inside the backup cannot be read after a restore. Old backups beyond BACKUP_KEEP (default 14) are removed.
set -euo pipefail
: "${MONGO_URI:?set MONGO_URI}"
: "${BACKUP_PASSPHRASE:?set BACKUP_PASSPHRASE (at least 16 characters, stored apart from the backups)}"
[ "${#BACKUP_PASSPHRASE}" -ge 16 ] || { echo "BACKUP_PASSPHRASE must be at least 16 characters" >&2; exit 2; }
OUT="${1:-./backups}"
KEEP="${BACKUP_KEEP:-14}"
DUMP="${MONGODUMP_BIN:-mongodump}"
mkdir -p "$OUT"
umask 077
FILE="$OUT/agriconnect-$(date -u +%Y%m%dT%H%M%SZ).archive.gz.enc"
TMP="$(mktemp)"; CFG="$(mktemp)"
trap 'rm -f "$TMP" "$CFG"' EXIT
# the URI holds the database password: it goes in a private config file, not on a command line other users can read with ps
printf 'uri: "%s"\n' "$MONGO_URI" >"$CFG"
"$DUMP" --config="$CFG" --db="${DB_NAME:-agriconnect}" --gzip --archive="$TMP" --quiet
[ -s "$TMP" ] || { echo "the dump is empty; nothing was saved" >&2; exit 1; }
openssl enc -aes-256-cbc -pbkdf2 -iter 600000 -salt -pass env:BACKUP_PASSPHRASE -in "$TMP" -out "$FILE"
# keep the newest $KEEP
ls -1t "$OUT"/agriconnect-*.archive.gz.enc 2>/dev/null | tail -n +"$((KEEP + 1))" | xargs -r rm -f --
echo "backup written: $FILE ($(wc -c <"$FILE") bytes)"
