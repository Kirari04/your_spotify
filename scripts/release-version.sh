#!/usr/bin/env bash
set -euo pipefail

version=$(node -p "require('./package.json').version")
if [[ ! "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "Expected a stable version in package.json" >&2
  exit 1
fi
printf '%s\n' "$version"
