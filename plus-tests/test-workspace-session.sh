#!/usr/bin/env bash
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
if [[ -x "$root/vite-frontend/node_modules/.bin/tsc" ]]; then tsc="$root/vite-frontend/node_modules/.bin/tsc"; else tsc=tsc; fi
"$tsc" --strict --target ES2020 --module commonjs --outDir "$tmp" "$root/vite-frontend/src/utils/workspace-preferences.ts" "$root/vite-frontend/src/utils/session.ts"
WORKSPACE_MODULE="$tmp/workspace-preferences.js" SESSION_MODULE="$tmp/session.js" node --test "$root/plus-tests/workspace-session.test.cjs"
