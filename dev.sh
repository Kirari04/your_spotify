#!/bin/sh
set -eu

bun run --cwd apps/web build
exec go run ./cmd/yourspotify serve \
  --listen "${LISTEN_ADDR:-127.0.0.1:8080}" \
  --data-dir "${DATA_DIR:-.local-data}" --web-dir apps/web/dist "$@"
