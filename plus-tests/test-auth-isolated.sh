#!/usr/bin/env bash
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/internal/http"
cp -r "$root/go-backend/internal/auth" "$tmp/internal/"
cp -r "$root/go-backend/internal/http/middleware" "$root/go-backend/internal/http/response" "$tmp/internal/http/"
printf 'module go-backend\n\ngo 1.23\n' > "$tmp/go.mod"
(cd "$tmp" && GOTOOLCHAIN=local GOPROXY=off go test -race -v ./internal/auth ./internal/http/middleware ./internal/http/response)
