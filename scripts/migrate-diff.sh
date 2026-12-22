#!/usr/bin/env bash

set -euo pipefail

name="${1:?Usage: migrate-diff.sh <migration-name>}"

container=$(docker run --rm -d \
  -e POSTGRES_PASSWORD=migration \
  -e POSTGRES_DB=migration \
  -p 127.0.0.1::5432 \
  postgres:19)

trap 'docker rm -f "$container" >/dev/null 2>&1 || true' EXIT

for attempt in $(seq 1 60); do
  if docker exec "$container" pg_isready \
    -h 127.0.0.1 -U postgres -d migration >/dev/null 2>&1; then
    break
  fi
  sleep 1
done

docker exec "$container" pg_isready \
  -h 127.0.0.1 -U postgres -d migration

address=$(docker port "$container" 5432/tcp)

export SWELLFIN_MIGRATION_DEV_URL="postgres://postgres:migration@${address}/migration?sslmode=disable&search_path=public"

go run ./cmd/migrate "$name"
