#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/internal/http" "$tmp/internal/plus" "$tmp/internal/store/repo"
cp -r "$root/go-backend/internal/auth" "$tmp/internal/"
cp -r "$root/go-backend/internal/http/middleware" "$root/go-backend/internal/http/response" "$tmp/internal/http/"
cp -r "$root/go-backend/internal/plus/assetplan" "$root/go-backend/internal/plus/linepool" "$root/go-backend/internal/plus/dnspublish" "$root/go-backend/internal/plus/opscenter" "$tmp/internal/plus/"
cp "$root/go-backend/internal/store/repo/"config_policy{,_test}.go "$tmp/internal/store/repo/"
printf 'module go-backend\n\ngo 1.23\n' > "$tmp/go.mod"
(cd "$tmp" && GOTOOLCHAIN=local GOPROXY=off go test -race -v ./internal/plus/assetplan ./internal/plus/linepool ./internal/plus/dnspublish ./internal/store/repo)
