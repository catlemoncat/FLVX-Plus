#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
(cd "$root/go-backend/internal/plus/opscenter" && GO111MODULE=off GOTOOLCHAIN=local go test -race -v .)
python "$root/plus-tests/test-monitor-sql.py"
tmp=$(mktemp -d);trap 'rm -rf "$tmp"' EXIT
tsc --strict --target ES2020 --module commonjs --outDir "$tmp" "$root/vite-frontend/src/pages/node/plus-monitor-summary.ts"
SUMMARY_MODULE="$tmp/plus-monitor-summary.js" node --test "$root/plus-tests/test-monitor-summary.cjs"
