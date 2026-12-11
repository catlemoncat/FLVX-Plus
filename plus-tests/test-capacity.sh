#!/usr/bin/env bash
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
if [[ -x "$root/vite-frontend/node_modules/.bin/tsc" ]]; then tsc="$root/vite-frontend/node_modules/.bin/tsc"; else tsc=tsc; fi
"$tsc" --strict --target ES2020 --module commonjs --outDir "$tmp" "$root/vite-frontend/src/pages/tunnel/capacity.ts"
CAPACITY_MODULE="$tmp/capacity.js" node --test "$root/plus-tests/capacity.test.cjs"
