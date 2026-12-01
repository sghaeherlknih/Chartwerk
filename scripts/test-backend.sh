#!/bin/sh
# Runs the backend test suite against a fresh, disposable PostgreSQL (testing.md).
#
# The database lives in its own Compose project and is removed again afterwards. Its password is
# generated per run and exists only in this process's environment - it is never printed or saved.
set -eu

ROOT_DIR=$(cd "$(dirname "$0")/.." && pwd)

DB_NAME=chartwerk_test
DB_USER=chartwerk_test
DB_PASSWORD=$(od -An -tx1 -N24 /dev/urandom | tr -d ' \n')
export DB_NAME DB_USER DB_PASSWORD

# Wraps docker compose so paths containing spaces stay intact.
test_compose() {
  docker compose -p chartwerk-test \
    -f "$ROOT_DIR/docker-compose.yaml" \
    -f "$ROOT_DIR/docker-compose.test.yaml" \
    "$@"
}

cleanup() {
  test_compose down -v --remove-orphans >/dev/null 2>&1 || true
}
trap cleanup EXIT INT TERM

cleanup
test_compose up -d --wait --wait-timeout 90 chartwerk-db

cd "$ROOT_DIR/backend"
DB_HOST=127.0.0.1 DB_PORT=55442 DB_SSLMODE=disable go test "$@" ./...
