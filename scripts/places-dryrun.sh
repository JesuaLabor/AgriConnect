#!/usr/bin/env bash
# Dry run of the PSGC places migration on a COPY of production data.
#
#   scripts/places-dryrun.sh <source-mongo-uri> <source-db-name> [local-mongo-uri]
#
# Dumps the source database (read only), restores it into a throwaway database on your own machine, starts the API on
# the copy twice (the migration runs at startup), prints the migration reports, then drops the copy. The first report
# says what the migration changes; the second must change nothing (idempotent). Open the "Unmatched Places" page of
# that API if you want to look at what was left, before the copy is dropped: run with KEEP=1 to keep it.
#
# Needs mongodump and mongorestore (MongoDB Database Tools), mongosh and Go. The dump contains personal data: it is
# written to a private temp folder that is deleted at the end, and must never be committed or shared.
set -euo pipefail

SRC_URI="${1:?usage: $0 <source-mongo-uri> <source-db-name> [local-mongo-uri]}"
SRC_DB="${2:?usage: $0 <source-mongo-uri> <source-db-name> [local-mongo-uri]}"
LOCAL_URI="${3:-mongodb://localhost:27017}"
COPY_DB="agriconnect_dryrun"
PORT="${DRYRUN_PORT:-18080}"

for tool in mongodump mongorestore mongosh go; do
  command -v "$tool" >/dev/null || { echo "missing tool: $tool (mongodump and mongorestore come with the MongoDB Database Tools)"; exit 1; }
done

# Never restore into the source, and never anywhere but this machine.
[[ "$COPY_DB" != "$SRC_DB" ]] || { echo "refusing: the copy would have the same name as the source database"; exit 1; }
[[ "$LOCAL_URI" =~ ^mongodb://(localhost|127\.0\.0\.1)(:[0-9]+)?(/|$) ]] || { echo "refusing: the target must be a MongoDB on this machine (got $LOCAL_URI)"; exit 1; }
[[ "$SRC_URI" != "$LOCAL_URI" ]] || { echo "refusing: source and target are the same server; the source must be the production database"; exit 1; }

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
WORK="$(mktemp -d)"
chmod 700 "$WORK"
API_PID=""

cleanup() {
  [[ -n "$API_PID" ]] && kill "$API_PID" 2>/dev/null || true
  if [[ "${KEEP:-}" != "1" ]]; then
    mongosh "$LOCAL_URI/$COPY_DB" --quiet --eval 'db.dropDatabase()' >/dev/null 2>&1 || true
    echo "dropped $COPY_DB"
  else
    echo "kept $COPY_DB on $LOCAL_URI (drop it yourself when done)"
  fi
  rm -rf "$WORK"
}
trap cleanup EXIT

echo "1/4 dumping $SRC_DB (read only)..."
mongodump --uri="$SRC_URI" --db="$SRC_DB" --archive="$WORK/dump.archive" --quiet

echo "2/4 restoring into $COPY_DB on $LOCAL_URI..."
mongosh "$LOCAL_URI/$COPY_DB" --quiet --eval 'db.dropDatabase()' >/dev/null
mongorestore --uri="$LOCAL_URI" --archive="$WORK/dump.archive" --nsFrom="$SRC_DB.*" --nsTo="$COPY_DB.*" --quiet

echo "3/4 building the API..."
(cd "$ROOT/backend" && go build -o "$WORK/api" ./cmd/api)

run_api() { # run_api <label>
  local log="$WORK/api-$1.log"
  (cd "$WORK" && exec env MONGO_URI="$LOCAL_URI" DB_NAME="$COPY_DB" PORT="$PORT" UPLOAD_DIR="$WORK/uploads" \
    JWT_SECRET="dryrun-$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')" "$WORK/api" >"$log" 2>&1) &
  API_PID=$!
  for _ in $(seq 1 120); do
    grep -q "AgriConnect API starting" "$log" 2>/dev/null && break
    kill -0 "$API_PID" 2>/dev/null || { echo "the API stopped early:"; tail -20 "$log"; exit 1; }
    sleep 1
  done
  echo "--- $1 run ---"
  grep -E "tenant migration|places migration|Places migration failed|Tenant migration failed" "$log" || echo "(no migration line: nothing to migrate)"
  if [[ "${KEEP:-}" == "1" && "$1" == "second" ]]; then
    echo "the API stays up on http://localhost:$PORT until you press Enter (open the Platform Admin 'Unmatched places' page of a web build pointed at it)"
    read -r _
  fi
  kill "$API_PID" 2>/dev/null || true
  wait "$API_PID" 2>/dev/null || true
  API_PID=""
}

echo "4/4 running the migration twice..."
run_api first
run_api second
echo "The second run must report no new matches (matched map[]); anything else means the migration is not idempotent on this data."
