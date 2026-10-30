#!/usr/bin/env bash
# A throwaway MongoDB for the Go tests: data lives in memory (index builds do not wait for the disk) and the open-file limit is high
# (every test database adds collection and index files; a low limit crashes mongod mid-run).
#   scripts/test-mongo.sh start   -> prints the TEST_MONGO_URI to use
#   scripts/test-mongo.sh stop
set -euo pipefail
NAME=agri-test-mongo
PORT=${TEST_MONGO_PORT:-27099}
case "${1:-start}" in
  start)
    docker rm -f "$NAME" >/dev/null 2>&1 || true
    docker run -d --name "$NAME" -p "127.0.0.1:$PORT:27017" --ulimit nofile=262144:262144 --tmpfs /data/db mongo:7.0 >/dev/null
    for _ in $(seq 1 30); do
      if docker exec "$NAME" mongosh --quiet --eval 'db.runCommand({ping:1}).ok' >/dev/null 2>&1; then
        echo "export TEST_MONGO_URI=mongodb://127.0.0.1:$PORT"
        exit 0
      fi
      sleep 1
    done
    echo "mongod did not become ready" >&2; exit 1 ;;
  stop) docker rm -f "$NAME" >/dev/null 2>&1 || true ;;
  *) echo "usage: $0 start|stop" >&2; exit 2 ;;
esac
