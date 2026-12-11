#!/usr/bin/env bash
# Actual TOTP and threshold handlers, real JWT middleware and HTTP loopback.
# Repository and password verifier are test-only doubles; not GORM or real login.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d);trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/internal/http/handler" "$tmp/internal/store/repo" "$tmp/internal/security" "$tmp/internal/plus"
cp -r "$root/go-backend/internal/auth" "$tmp/internal/"
cp -r "$root/go-backend/internal/http/middleware" "$root/go-backend/internal/http/response" "$tmp/internal/http/"
cp -r "$root/go-backend/internal/plus/totp" "$root/go-backend/internal/plus/loginshield" "$root/go-backend/internal/plus/opscenter" "$root/go-backend/internal/plus/workspacebrand" "$tmp/internal/plus/"
cp "$root/go-backend/internal/http/handler/"{plus_totp.go,plus_login.go,plus_alert_thresholds.go,plus_notifications.go,plus_node_thresholds.go,plus_workspace_brand.go} "$tmp/internal/http/handler/"
cp "$root/plus-tests/recovery-http-fixtures/repo.go.txt" "$tmp/internal/store/repo/repo.go"
cp "$root/plus-tests/recovery-http-fixtures/security.go.txt" "$tmp/internal/security/security.go"
cp "$root/plus-tests/recovery-http-fixtures/handler.go.txt" "$tmp/internal/http/handler/fixture.go"
cp "$root/plus-tests/recovery-http-fixtures/handler_test.go.txt" "$tmp/internal/http/handler/fixture_test.go"
printf 'module go-backend\n\ngo 1.23\n' > "$tmp/go.mod"
(cd "$tmp" && GOTOOLCHAIN=local GOPROXY=off go test -race -v ./internal/http/handler)
