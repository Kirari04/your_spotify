#!/bin/sh
set -eu

corepack pnpm --dir apps/web build
exec go run ./cmd/yourspotify serve \
  --listen "${LISTEN_ADDR:-127.0.0.1:8080}" \
  --data-dir "${DATA_DIR:-.local-data}" --web-dir apps/web/dist "$@"
