#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d);trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/internal/http" "$tmp/internal/plus" "$tmp/internal/store/repo"
cp -r "$root/go-backend/internal/auth" "$tmp/internal/"
cp -r "$root/go-backend/internal/http/middleware" "$root/go-backend/internal/http/response" "$tmp/internal/http/"
cp -r "$root/go-backend/internal/plus/weightplan" "$tmp/internal/plus/"
cp "$root/go-backend/internal/store/repo/"config_policy{,_test}.go "$tmp/internal/store/repo/"
printf 'module go-backend\n\ngo 1.23\n' > "$tmp/go.mod"
(cd "$tmp" && GOTOOLCHAIN=local GOPROXY=off go test -race -v ./internal/plus/weightplan)
tsc --strict --target ES2020 --module commonjs --outDir "$tmp/js" "$root/vite-frontend/src/pages/tunnel/weight-plan.ts"
WEIGHT_PLAN_MODULE="$tmp/js/weight-plan.js" node --test "$root/plus-tests/weight-plan.test.cjs"
