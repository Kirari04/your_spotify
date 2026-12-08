#!/bin/sh
set -eu

if [ -f docker-compose-personal.yml ]; then
  exec docker compose -f docker-compose-prod.yml -f docker-compose-personal.yml up --build --attach app
fi
exec docker compose -f docker-compose-prod.yml up --build --attach app
