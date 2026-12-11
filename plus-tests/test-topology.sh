#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d);trap 'rm -rf "$tmp"' EXIT
tsc --strict --target ES2020 --module commonjs --outDir "$tmp" "$root/vite-frontend/src/pages/tunnel/topology.ts"
TOPOLOGY_MODULE="$tmp/topology.js" node --test "$root/plus-tests/topology.test.cjs"
