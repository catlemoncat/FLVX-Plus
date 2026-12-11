#!/usr/bin/env bash
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
(cd "$root/go-backend/internal/plus/scheduler" && GO111MODULE=off GOTOOLCHAIN=local go test -race -v .)
(cd "$root/go-backend/internal/plus/loginshield" && GO111MODULE=off GOTOOLCHAIN=local go test -race -v .)
bash "$root/plus-tests/test-auth-isolated.sh"
bash "$root/plus-tests/test-workspace-session.sh"
bash "$root/plus-tests/test-capacity.sh"
