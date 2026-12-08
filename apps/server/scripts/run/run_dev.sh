#!/bin/sh
set -e

source /app/apps/server/scripts/run/deprecated.sh

cd apps/server
bun run build
bun run migrate
exec bun run dev
