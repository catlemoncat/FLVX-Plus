#!/usr/bin/env bash
# Requires the upstream supported Go and Node versions, pnpm, and dependencies.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
(cd go-backend && go test ./... && go build -o /tmp/flvx-plus-paneld ./cmd/paneld)
(cd go-gost && go test ./... && go build -o /tmp/flvx-plus-agent .)
(cd go-gost/x && go test ./...)
(cd vite-frontend && pnpm install --frozen-lockfile && pnpm run build)
