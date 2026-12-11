#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
tsc --strict --target ES2020 --module commonjs --outDir "$tmp" "$root/vite-frontend/src/pages/forward/weighted.ts" "$root/vite-frontend/src/pages/node/cost-plan.ts" "$root/vite-frontend/src/pages/tunnel/weights.ts"
WEIGHT_MODULE="$tmp/forward/weighted.js" COST_MODULE="$tmp/node/cost-plan.js" HOP_MODULE="$tmp/tunnel/weights.js" node --test "$root/plus-tests/stage4-ui.test.cjs"
