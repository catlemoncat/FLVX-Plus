#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
bash "$root/plus-tests/test-stage3.sh"
(cd "$root/go-backend/internal/plus/weighted" && GO111MODULE=off GOTOOLCHAIN=local go test -race -v .)
bash "$root/plus-tests/test-weighted-config-isolated.sh"
bash "$root/plus-tests/test-stage4-ui.sh"

bash "$root/plus-tests/test-assets-isolated.sh"

bash "$root/plus-tests/test-topology.sh"

bash "$root/plus-tests/test-ops-center.sh"

bash "$root/plus-tests/test-weight-plan.sh"

python "$root/plus-tests/test-session-sql.py"

(cd "$root/go-backend/internal/plus/totp" && GO111MODULE=off GOTOOLCHAIN=local go test -race -v .)
python "$root/plus-tests/test-totp-sql.py"

bash "$root/plus-tests/test-recovery-http-isolated.sh"
(cd "$root/go-backend/internal/plus/workspacebrand" && GO111MODULE=off GOTOOLCHAIN=local go test -race -v .)
