#!/usr/bin/env bash
# Fresh, disposable test only. Never supplies existing project/database names.
set -euo pipefail
cd "$(dirname "$0")/.."
command -v docker >/dev/null || { echo 'Docker CLI unavailable; cannot start full stack.' >&2; exit 2; }
docker compose version >/dev/null
docker info >/dev/null
command -v python3 >/dev/null
umask 077
envfile=$(mktemp)
project="flvx-plus-smoke-$(python3 -c 'import secrets; print(secrets.token_hex(6))')"
read -r front back < <(python3 - <<'PY'
import socket
s=[socket.socket(),socket.socket()]
for x in s: x.bind(('127.0.0.1',0))
print(*(x.getsockname()[1] for x in s))
PY
)
{
 printf 'PLUS_JWT_SECRET=%s\n' "$(python3 -c 'import secrets; print(secrets.token_hex(32))')"
 printf 'PLUS_FRONTEND_PORT=%s\nPLUS_BACKEND_PORT=%s\nPLUS_WEBAUTHN_ORIGIN=http://localhost:%s\n' "$front" "$back" "$front"
} > "$envfile"
compose=(docker compose --env-file "$envfile" -p "$project" -f compose.plus-dev.yml)
cleanup(){ rc=$?; trap - EXIT; if ((rc!=0)); then "${compose[@]}" logs --tail 100 || true; fi; "${compose[@]}" down -v --remove-orphans || true; rm -f "$envfile"; exit "$rc"; }
trap cleanup EXIT
"${compose[@]}" config --quiet
"${compose[@]}" up --build -d --wait --wait-timeout 180
python3 plus-tests/smoke-compose.py "http://127.0.0.1:$front" "$project" "$envfile"
