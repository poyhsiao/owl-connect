#!/usr/bin/env bash
# Run Go tests against a disposable PostgreSQL container.
#
# Usage: scripts/test-db.sh [go test flags/packages]
#   scripts/test-db.sh ./...
#   scripts/test-db.sh ./tests/feature -run Runtime -count=1
#
# Set DATABASE_URL to reuse an existing database instead of starting a container.
# Defaults to -p 1: parallel test binaries exhaust macOS ephemeral ports against
# the container's random host port (laraveltest creates laravel_test_N databases).
set -euo pipefail

if [[ -n "${DATABASE_URL:-}" ]]; then
  exec go test -p 1 "$@"
fi

if ! command -v docker >/dev/null 2>&1; then
  echo "test-db: docker is required, or set DATABASE_URL" >&2
  exit 1
fi

container=$(docker run --rm -d \
  --name "owl-test-db-$$" \
  -e POSTGRES_PASSWORD=postgres \
  -p 127.0.0.1::5432 \
  postgres:17-alpine)

cleanup() { docker stop "$container" >/dev/null 2>&1 || true; }
trap cleanup EXIT

for _ in $(seq 1 30); do
  if docker exec "$container" pg_isready -U postgres >/dev/null 2>&1; then
    break
  fi
  sleep 1
done

port=$(docker port "$container" 5432/tcp | head -n1 | sed 's/.*://')

export DATABASE_URL="postgres://postgres:postgres@127.0.0.1:${port}/laravel"
# Test-only key: credentials are encrypted at rest, so tests need an APP_KEY.
export APP_KEY="${APP_KEY:-base64:FxzFQhfdzRIRjWqbCTUQLgx1v7MJIubiznizn1iashI=}"

go test -p 1 "$@"
