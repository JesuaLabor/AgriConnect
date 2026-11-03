#!/usr/bin/env bash
# Restores a backup made by scripts/backup.sh.
#
#   MONGO_URI=... BACKUP_PASSPHRASE=... scripts/restore.sh <backup file> [--into <database>] [--drop]
#
# DB_NAME (default agriconnect) names the database. Without --into the data goes back into the database it came from; with it, into another database (use this first, to look at a
# backup without touching the live data: `--into agriconnect_restore_check`). --drop replaces collections that already exist; without
# it a collection that already holds data is left alone. Needs mongorestore and openssl (MONGORESTORE_BIN to override).
set -euo pipefail
: "${MONGO_URI:?set MONGO_URI}"
: "${BACKUP_PASSPHRASE:?set BACKUP_PASSPHRASE}"
FILE="${1:?usage: restore.sh <backup file> [--into <database>] [--drop]}"; shift
INTO=""; DROP=""
while [ $# -gt 0 ]; do
  case "$1" in
    --into) INTO="${2:?--into needs a database name}"; shift 2 ;;
    --drop) DROP="--drop"; shift ;;
    *) echo "unknown option $1" >&2; exit 2 ;;
  esac
done
RESTORE="${MONGORESTORE_BIN:-mongorestore}"
umask 077
TMP="$(mktemp)"; CFG="$(mktemp)"
trap 'rm -f "$TMP" "$CFG"' EXIT
printf 'uri: "%s"\n' "$MONGO_URI" >"$CFG" # not on the command line: ps would show the password
openssl enc -d -aes-256-cbc -pbkdf2 -iter 600000 -pass env:BACKUP_PASSPHRASE -in "$FILE" -out "$TMP" \
  || { echo "could not decrypt the backup: wrong passphrase or damaged file" >&2; exit 1; }
SRC_DB="${DB_NAME:-agriconnect}"
if [ -n "$INTO" ]; then
  "$RESTORE" --config="$CFG" --gzip --archive="$TMP" --nsFrom="$SRC_DB.*" --nsTo="$INTO.*" $DROP --quiet
else
  "$RESTORE" --config="$CFG" --gzip --archive="$TMP" $DROP --quiet
fi
echo "restored ${INTO:+into $INTO}"
