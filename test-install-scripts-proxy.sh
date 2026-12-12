#!/bin/bash
# shellcheck disable=SC2034,SC1090
# SC2034: 这些变量由被 source 进来的 install.sh 函数读取；SC1090: source 的是去掉主函数后的临时副本。
set -euo pipefail

ROOT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)

fail() {
  echo "FAIL: $1" >&2
  exit 1
}

assert_equals() {
  local expected="$1"
  local actual="$2"
  local message="$3"

  if [[ "$actual" != "$expected" ]]; then
    fail "$message (expected: $expected, actual: $actual)"
  fi
}

load_script_without_main() {
  local script_path="$1"
  local temp_file

  temp_file=$(mktemp)
  sed '/^# 执行主函数$/,$d' "$script_path" > "$temp_file"
  VERSION="v-test"
  source "$temp_file"
  rm -f "$temp_file"
}

test_install_script_respects_disabled_proxy() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  PROXY_ENABLED="false"
  PROXY_URL=""

  local actual
  actual=$(maybe_proxy_url "https://github.com/example/release")

  assert_equals \
    "https://github.com/example/release" \
    "$actual" \
    "install.sh should bypass the proxy when disabled"
)

test_install_script_asks_for_proxy_config() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  PROXY_ENABLED=""
  PROXY_URL=""
  stdin_is_tty() { return 0; }

  ask_proxy_config >/dev/null < <(printf 'y\nmirror.example.com/\n')

  assert_equals "true" "$PROXY_ENABLED" "install.sh should enable the proxy when the user opts in"
  assert_equals "mirror.example.com/" "$PROXY_URL" "install.sh should keep the entered proxy URL"

  local actual
  actual=$(maybe_proxy_url "https://github.com/example/release")

  assert_equals \
    "https://mirror.example.com/https://github.com/example/release" \
    "$actual" \
    "install.sh should normalize the entered proxy URL"
)

test_install_script_defaults_to_direct_download() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  PROXY_ENABLED=""
  PROXY_URL=""

  ask_proxy_config >/dev/null < /dev/null

  assert_equals "false" "$PROXY_ENABLED" "install.sh must not use a third-party proxy by default"
  assert_equals "" "$PROXY_URL" "install.sh must not carry a built-in proxy address"

  PROXY_ENABLED="true"
  local actual
  actual=$(maybe_proxy_url "https://github.com/example/release")
  assert_equals \
    "https://github.com/example/release" \
    "$actual" \
    "install.sh should download directly when the proxy is enabled without an address"
)

test_install_script_recomputes_download_url_after_prompt() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  PROXY_ENABLED=""
  PROXY_URL=""
  DOWNLOAD_URL=""
  stdin_is_tty() { return 0; }

  ask_proxy_config >/dev/null < <(printf 'n\n')
  ensure_download_url_initialized

  local expected
  expected=$(build_download_url)

  assert_equals \
    "$expected" \
    "$DOWNLOAD_URL" \
    "install.sh should build the final download URL after the interactive proxy choice"
)

test_update_flux_agent_asks_for_proxy_config() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  SERVICE_MANAGER="systemd"
  INSTALL_DIR=$(mktemp -d)
  cat > "$INSTALL_DIR/flux_agent" <<'EOF'
#!/bin/bash
echo "old version"
EOF
  chmod +x "$INSTALL_DIR/flux_agent"

  local ask_called="0"
  local cleanup_called="0"

  ask_proxy_config() {
    ask_called="1"
    PROXY_ENABLED="false"
    DOWNLOAD_URL=""
  }

  cleanup_legacy_gost_installation() {
    cleanup_called="1"
  }

  check_and_install_tcpkill() { :; }
  verify_downloaded_binary() { :; }

  systemctl() {
    return 0
  }

  curl() {
    local output=""

    while [[ $# -gt 0 ]]; do
      if [[ "$1" == "-o" ]]; then
        output="$2"
        shift 2
        continue
      fi
      shift
    done

    cat > "$output" <<'EOF'
#!/bin/bash
echo "new version"
EOF
    chmod +x "$output"
  }

  update_flux_agent >/dev/null

  assert_equals "1" "$ask_called" "update_flux_agent should ask for proxy config before downloading"
  assert_equals "1" "$cleanup_called" "update_flux_agent should clean up legacy gost before restarting the agent"
  assert_equals "$(build_download_url)" "$DOWNLOAD_URL" "update_flux_agent should honor the prompted proxy choice"
)

test_update_flux_agent_skips_proxy_prompt_when_not_installed() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  INSTALL_DIR=$(mktemp -u)

  local ask_called="0"

  ask_proxy_config() {
    ask_called="1"
  }

  local rc="0"
  update_flux_agent >/dev/null || rc="$?"

  assert_equals "1" "$rc" "update_flux_agent should fail when the agent is not installed"
  assert_equals "0" "$ask_called" "update_flux_agent should not prompt for proxy config when the agent is missing"
)

test_install_flux_agent_preserves_legacy_gost_when_download_fails() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  SERVICE_MANAGER="systemd"
  INSTALL_DIR=$(mktemp -d)
  cat > "$INSTALL_DIR/flux_agent" <<'EOF'
#!/bin/bash
echo "old version"
EOF
  chmod +x "$INSTALL_DIR/flux_agent"
  SERVER_ADDR="panel.example.com:443"
  SECRET="secret"
  DOWNLOAD_URL="https://example.com/gost"

  local cleanup_called="0"
  local rc="0"

  ask_proxy_config() { :; }
  ensure_download_url_initialized() { :; }
  get_config_params() { :; }
  check_and_install_tcpkill() { :; }
  cleanup_legacy_gost_installation() {
    cleanup_called="1"
  }
  systemctl() { return 0; }
  curl() { return 0; }

  ( install_flux_agent >/dev/null 2>&1 ) || rc="$?"

  assert_equals "1" "$rc" "install_flux_agent should fail when the download artifact is missing"
  assert_equals "0" "$cleanup_called" "install_flux_agent should preserve legacy gost when download fails"
  [[ -f "$INSTALL_DIR/flux_agent" ]] || fail "install_flux_agent should keep the existing flux_agent binary when download fails"
)

test_update_flux_agent_preserves_legacy_gost_when_download_fails() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  SERVICE_MANAGER="systemd"
  INSTALL_DIR=$(mktemp -d)
  cat > "$INSTALL_DIR/flux_agent" <<'EOF'
#!/bin/bash
echo "old version"
EOF
  chmod +x "$INSTALL_DIR/flux_agent"
  cat > "$INSTALL_DIR/flux_agent.new" <<'EOF'
#!/bin/bash
echo "stale version"
EOF
  chmod +x "$INSTALL_DIR/flux_agent.new"

  local cleanup_called="0"
  local rc="0"

  ask_proxy_config() {
    PROXY_ENABLED="false"
    DOWNLOAD_URL="https://example.com/gost"
  }
  check_and_install_tcpkill() { :; }
  cleanup_legacy_gost_installation() {
    cleanup_called="1"
  }
  systemctl() { return 0; }
  curl() { return 0; }

  update_flux_agent >/dev/null || rc="$?"

  assert_equals "1" "$rc" "update_flux_agent should fail when the download artifact is missing"
  assert_equals "0" "$cleanup_called" "update_flux_agent should preserve legacy gost when download fails"
  [[ ! -f "$INSTALL_DIR/flux_agent.new" ]] || fail "update_flux_agent should remove stale download artifacts before retrying"
)

test_install_flux_agent_writes_json_safe_config() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  SERVICE_MANAGER="systemd"
  INSTALL_DIR=$(mktemp -d)
  FLUX_AGENT_SYSTEMD_SERVICE_FILE="$INSTALL_DIR/flux_agent.service"
  SERVER_ADDR='panel"addr'
  SECRET='sec\ret"1'
  DOWNLOAD_URL="https://example.com/gost"

  ask_proxy_config() { :; }
  ensure_download_url_initialized() { :; }
  get_config_params() { :; }
  check_and_install_tcpkill() { :; }
  cleanup_legacy_gost_installation() { :; }
  verify_downloaded_binary() { :; }
  systemctl() { return 0; }
  curl() {
    local output=""
    while [[ $# -gt 0 ]]; do
      if [[ "$1" == "-o" ]]; then
        output="$2"
        shift 2
        continue
      fi
      shift
    done

    cat > "$output" <<'EOF'
#!/bin/bash
echo "new version"
EOF
    chmod +x "$output"
  }

  ( install_flux_agent >/dev/null 2>/dev/null ) || true

  local actual
  actual=$(<"$INSTALL_DIR/config.json")
  local expected=$'{\n  "addr": "panel\\"addr",\n  "secret": "sec\\\\ret\\"1"\n}'

  assert_equals "$expected" "$actual" "install_flux_agent should JSON-escape config values"
  grep -Fqx 'Environment=GODEBUG=disablethp=1' "$FLUX_AGENT_SYSTEMD_SERVICE_FILE" || \
    fail "systemd service should disable transparent huge pages for the Go heap"
  grep -Fqx 'StandardOutput=journal' "$FLUX_AGENT_SYSTEMD_SERVICE_FILE" || \
    fail "systemd service should send agent output to the journal instead of /dev/null"
)

test_install_script_bootstraps_bash_for_alpine() (
  set -euo pipefail

  local shebang
  shebang=$(head -n 1 "$ROOT_DIR/install.sh")
  assert_equals "#!/bin/sh" "$shebang" "install.sh should start with Alpine's default shell"

  grep -Fq 'apk add --no-cache bash' "$ROOT_DIR/install.sh" || \
    fail "install.sh should bootstrap Bash through apk on Alpine"
)

test_install_flux_agent_uses_openrc() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  local temp_root
  temp_root=$(mktemp -d)
  INSTALL_DIR="$temp_root/flux_agent"
  FLUX_AGENT_OPENRC_SERVICE_FILE="$temp_root/init.d/flux_agent"
  SERVICE_MANAGER="openrc"
  SERVER_ADDR="panel.example.com:443"
  SECRET="secret"
  DOWNLOAD_URL="https://example.com/gost"

  local rc_service_calls=""
  local rc_update_calls=""

  ask_proxy_config() { :; }
  ensure_download_url_initialized() { :; }
  get_config_params() { :; }
  check_and_install_tcpkill() { :; }
  cleanup_legacy_gost_installation() { :; }
  verify_downloaded_binary() { :; }
  curl() {
    local output=""
    while [[ $# -gt 0 ]]; do
      if [[ "$1" == "-o" ]]; then
        output="$2"
        shift 2
        continue
      fi
      shift
    done

    cat > "$output" <<'EOF'
#!/bin/sh
echo "new version"
EOF
    chmod +x "$output"
  }
  rc-service() {
    rc_service_calls+=$'\n'"$*"
    if [[ "$2" == "status" ]]; then
      echo "status: started"
    fi
    return 0
  }
  rc-update() {
    rc_update_calls+=$'\n'"$*"
    return 0
  }

  install_flux_agent >/dev/null

  [[ -x "$FLUX_AGENT_OPENRC_SERVICE_FILE" ]] || fail "OpenRC service file should be executable"
  grep -Fq '#!/sbin/openrc-run' "$FLUX_AGENT_OPENRC_SERVICE_FILE" || \
    fail "OpenRC service should use openrc-run"
  grep -Fq "command=\"$INSTALL_DIR/flux_agent\"" "$FLUX_AGENT_OPENRC_SERVICE_FILE" || \
    fail "OpenRC service should launch the installed flux_agent binary"
  grep -Fq 'supervisor=supervise-daemon' "$FLUX_AGENT_OPENRC_SERVICE_FILE" || \
    fail "OpenRC service should be supervised by supervise-daemon so crashes are restarted"
  grep -Fq 'respawn_max=0' "$FLUX_AGENT_OPENRC_SERVICE_FILE" || \
    fail "OpenRC service should respawn without limit"
  grep -Fq 'output_log="/var/log/flux_agent.log"' "$FLUX_AGENT_OPENRC_SERVICE_FILE" || \
    fail "OpenRC service should keep agent output in a log file instead of /dev/null"
  if command -v openrc-run >/dev/null 2>&1; then
    "$FLUX_AGENT_OPENRC_SERVICE_FILE" describe >/dev/null 2>&1
  fi
  [[ "$rc_update_calls" == *"add flux_agent default"* ]] || \
    fail "OpenRC install should enable flux_agent in the default runlevel"
  [[ "$rc_service_calls" == *"start"* ]] || fail "OpenRC install should start flux_agent"
  [[ "$rc_service_calls" == *"status"* ]] || fail "OpenRC install should verify flux_agent status"
)

test_remove_flux_agent_service_uses_openrc() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  local temp_root
  temp_root=$(mktemp -d)
  SERVICE_MANAGER="openrc"
  FLUX_AGENT_OPENRC_SERVICE_FILE="$temp_root/init.d/flux_agent"
  mkdir -p "$(dirname "$FLUX_AGENT_OPENRC_SERVICE_FILE")"
  : > "$FLUX_AGENT_OPENRC_SERVICE_FILE"

  local rc_service_calls=""
  local rc_update_calls=""
  rc-service() {
    rc_service_calls+=$'\n'"$*"
    return 0
  }
  rc-update() {
    rc_update_calls+=$'\n'"$*"
    return 0
  }

  stop_flux_agent_service
  disable_flux_agent_service
  remove_flux_agent_service

  [[ "$rc_service_calls" == *"stop"* ]] || fail "OpenRC uninstall should stop flux_agent"
  [[ "$rc_update_calls" == *"del flux_agent default"* ]] || \
    fail "OpenRC uninstall should remove flux_agent from the default runlevel"
  [[ ! -e "$FLUX_AGENT_OPENRC_SERVICE_FILE" ]] || fail "OpenRC uninstall should remove its service file"
)

test_cleanup_legacy_gost_installation_removes_service_and_binary() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  LEGACY_GOST_BINARY=$(mktemp)
  LEGACY_GOST_SERVICE_FILE_ETC=$(mktemp)
  LEGACY_GOST_SERVICE_FILE_LIB=$(mktemp -u)
  LEGACY_GOST_SERVICE_FILE_USR_LIB=$(mktemp -u)
  LEGACY_GOST_CONFIG_DIR=$(mktemp -d)
  SERVICE_MANAGER="systemd"
  cat > "$LEGACY_GOST_SERVICE_FILE_ETC" <<EOF
[Unit]
Description=Gost Proxy Service

[Service]
WorkingDirectory=$LEGACY_GOST_CONFIG_DIR
ExecStart=$LEGACY_GOST_CONFIG_DIR/gost
EOF
  : > "$LEGACY_GOST_CONFIG_DIR/config.json"
  : > "$LEGACY_GOST_CONFIG_DIR/gost.json"

  local systemctl_calls=""

  systemctl() {
    systemctl_calls+=$'\n'"$*"
    if [[ "$1" == "list-units" ]]; then
      printf 'gost.service loaded active running\n'
    fi
    return 0
  }

  cleanup_legacy_gost_installation >/dev/null

  if [[ -e "$LEGACY_GOST_BINARY" ]]; then
    fail "cleanup_legacy_gost_installation should remove the legacy gost binary"
  fi
  if [[ -e "$LEGACY_GOST_SERVICE_FILE_ETC" ]]; then
    fail "cleanup_legacy_gost_installation should remove the legacy gost service file"
  fi
  [[ "$systemctl_calls" == *"stop gost"* ]] || fail "cleanup_legacy_gost_installation should stop the legacy gost service"
  [[ "$systemctl_calls" == *"disable gost"* ]] || fail "cleanup_legacy_gost_installation should disable the legacy gost service"
  [[ "$systemctl_calls" == *"daemon-reload"* ]] || fail "cleanup_legacy_gost_installation should reload systemd after removing the legacy service"
)

test_cleanup_legacy_gost_installation_preserves_unrelated_gost() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  LEGACY_GOST_BINARY=$(mktemp)
  LEGACY_GOST_SERVICE_FILE_ETC=$(mktemp)
  LEGACY_GOST_SERVICE_FILE_LIB=$(mktemp -u)
  LEGACY_GOST_SERVICE_FILE_USR_LIB=$(mktemp -u)
  LEGACY_GOST_CONFIG_DIR=$(mktemp -d)
  SERVICE_MANAGER="systemd"
  cat > "$LEGACY_GOST_SERVICE_FILE_ETC" <<'EOF'
[Unit]
Description=Unrelated Gost Service

[Service]
WorkingDirectory=/srv/custom-gost
ExecStart=/usr/local/bin/gost -C /srv/custom-gost/gost.yaml
EOF

  local systemctl_calls=""

  systemctl() {
    systemctl_calls+=$'\n'"$*"
    if [[ "$1" == "list-units" ]]; then
      printf 'gost.service loaded active running\n'
    fi
    return 0
  }

  cleanup_legacy_gost_installation >/dev/null

  [[ -e "$LEGACY_GOST_BINARY" ]] || fail "cleanup_legacy_gost_installation should preserve unrelated gost binaries"
  [[ -e "$LEGACY_GOST_SERVICE_FILE_ETC" ]] || fail "cleanup_legacy_gost_installation should preserve unrelated gost service files"
  [[ "$systemctl_calls" != *"stop gost"* ]] || fail "cleanup_legacy_gost_installation should not stop unrelated gost services"
  [[ "$systemctl_calls" != *"disable gost"* ]] || fail "cleanup_legacy_gost_installation should not disable unrelated gost services"
)

test_cleanup_legacy_gost_installation_skips_systemd_on_openrc() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  LEGACY_GOST_SERVICE_FILE_ETC=$(mktemp)
  LEGACY_GOST_SERVICE_FILE_LIB=$(mktemp -u)
  LEGACY_GOST_SERVICE_FILE_USR_LIB=$(mktemp -u)
  LEGACY_GOST_CONFIG_DIR=$(mktemp -d)
  SERVICE_MANAGER="openrc"
  cat > "$LEGACY_GOST_SERVICE_FILE_ETC" <<EOF
[Unit]
WorkingDirectory=$LEGACY_GOST_CONFIG_DIR
ExecStart=$LEGACY_GOST_CONFIG_DIR/gost
EOF
  : > "$LEGACY_GOST_CONFIG_DIR/config.json"
  : > "$LEGACY_GOST_CONFIG_DIR/gost.json"

  local systemctl_calls=""
  systemctl() {
    systemctl_calls+=$'\n'"$*"
    return 1
  }

  cleanup_legacy_gost_installation >/dev/null

  [[ -z "$systemctl_calls" ]] || fail "OpenRC cleanup should not invoke systemctl"
  [[ ! -e "$LEGACY_GOST_SERVICE_FILE_ETC" ]] || fail "OpenRC cleanup should still remove the legacy service file"
)

test_install_script_accepts_proxy_url_env_without_prompt() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  PROXY_ENABLED=""
  PROXY_URL="mirror.example.com"

  ask_proxy_config >/dev/null < <(printf '\n\n')

  assert_equals "true" "$PROXY_ENABLED" "install.sh should treat PROXY_URL as enabling the proxy"
  assert_equals "mirror.example.com" "$PROXY_URL" "install.sh should preserve PROXY_URL when provided via env"
)

test_panel_install_script_is_valid_and_defaults_to_direct() (
  set -euo pipefail
  bash -n "$ROOT_DIR/panel_install.sh" || fail "panel_install.sh must parse"
  local tmp
  tmp=$(mktemp)
  sed '/^# 执行主函数$/,$d' "$ROOT_DIR/panel_install.sh" > "$tmp"
  PROXY_URL=""
  # shellcheck disable=SC1090
  source "$tmp"
  rm -f "$tmp"
  assert_equals "https://github.com/x/y.git" "$(maybe_proxy_url https://github.com/x/y.git)" "panel_install.sh should download directly by default"
  PROXY_URL="mirror.example.com/"
  assert_equals "https://mirror.example.com/https://github.com/x/y.git" "$(maybe_proxy_url https://github.com/x/y.git)" "panel_install.sh should normalize PROXY_URL"
  [[ "$FLVX_REPO" == *"catlemoncat/FLVX-Plus"* ]] || fail "panel_install.sh must clone this project"
)

test_get_architecture_rejects_unknown_arch() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  uname() { echo "mips64"; }

  local rc="0" out
  out=$(get_architecture 2>&1) || rc="$?"
  assert_equals "1" "$rc" "get_architecture must fail for unsupported architectures instead of defaulting to amd64"
  [[ "$out" == *"amd64"* && "$out" == *"arm64"* ]] || fail "unsupported-architecture error should list the supported ones"

  rc="0"
  RESOLVED_VERSION="v-test"
  build_download_url >/dev/null 2>&1 || rc="$?"
  assert_equals "1" "$rc" "build_download_url must propagate the architecture failure"
)

test_checksum_url_is_direct_github_even_with_proxy() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  DOWNLOAD_BASE_URL=""
  CHECKSUM_URL=""
  PROXY_ENABLED="true"
  PROXY_URL="https://mirror.example.com"
  RESOLVED_VERSION="v-test"
  DOWNLOAD_URL=$(maybe_proxy_url "$(build_download_url)")

  [[ "$DOWNLOAD_URL" == https://mirror.example.com/https://github.com/* ]] || fail "binary download should go through the proxy when enabled"
  assert_equals \
    "$(build_download_url).sha256" \
    "$(resolve_checksum_url)" \
    "GitHub-mode checksum must be fetched directly from github.com, never through PROXY_URL"

  CHECKSUM_URL="https://example.com/custom.sha256"
  assert_equals "https://example.com/custom.sha256" "$(resolve_checksum_url)" "explicit CHECKSUM_URL must win"

  CHECKSUM_URL=""
  DOWNLOAD_BASE_URL="http://panel.example.com/api/v1/public/agent"
  DOWNLOAD_URL=$(build_download_url)
  assert_equals "${DOWNLOAD_URL}.sha256" "$(resolve_checksum_url)" "panel mode keeps <DOWNLOAD_URL>.sha256"
)

test_verify_downloaded_binary_fails_without_checksum_in_github_mode() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  DOWNLOAD_BASE_URL=""
  CHECKSUM_URL=""
  PROXY_ENABLED="false"
  RESOLVED_VERSION="v-test"
  DOWNLOAD_URL=$(build_download_url)

  local file
  file=$(mktemp)
  echo "binary" > "$file"

  curl() { return 22; }

  local rc="0"
  verify_downloaded_binary "$file" >/dev/null 2>&1 || rc="$?"
  assert_equals "1" "$rc" "GitHub mode must abort when the checksum cannot be fetched"
  [[ ! -e "$file" ]] || fail "verify_downloaded_binary should discard the unverified download"
)

test_verify_downloaded_binary_accepts_matching_checksum() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  DOWNLOAD_BASE_URL=""
  CHECKSUM_URL=""
  PROXY_ENABLED="true"
  PROXY_URL="https://mirror.example.com"
  RESOLVED_VERSION="v-test"
  DOWNLOAD_URL=$(maybe_proxy_url "$(build_download_url)")

  local file
  file=$(mktemp)
  echo "binary" > "$file"

  # curl runs inside $(...) so record the requested URL in a file, not a variable
  local requested_file
  requested_file=$(mktemp)
  curl() {
    printf '%s' "${*: -1}" > "$requested_file"
    sha256sum "$file"
  }

  verify_downloaded_binary "$file" >/dev/null
  [[ "$(cat "$requested_file")" == https://github.com/* ]] || fail "checksum must be requested directly from github.com (got: $(cat "$requested_file"))"
  [[ -f "$file" ]] || fail "verified download must be kept"

  curl() { echo "0000000000000000000000000000000000000000000000000000000000000000  gost-amd64"; }
  local rc="0"
  verify_downloaded_binary "$file" >/dev/null 2>&1 || rc="$?"
  assert_equals "1" "$rc" "mismatching checksum must fail"
  [[ ! -e "$file" ]] || fail "mismatching download must be removed"
)

test_ask_proxy_config_never_prompts_without_tty() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  PROXY_ENABLED=""
  PROXY_URL=""
  stdin_is_tty() { return 1; }

  # stdin has data a prompt would happily consume; a non-interactive run must not read it
  ask_proxy_config >/dev/null < <(printf 'y\nmirror.example.com\n')

  assert_equals "false" "$PROXY_ENABLED" "non-interactive runs must default to direct download"
  assert_equals "" "$PROXY_URL" "non-interactive runs must not pick up a proxy from stdin"
)

test_install_flux_agent_rolls_back_when_new_service_fails() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  SERVICE_MANAGER="systemd"
  INSTALL_DIR=$(mktemp -d)
  FLUX_AGENT_SYSTEMD_SERVICE_FILE="$INSTALL_DIR/flux_agent.service"
  printf '#!/bin/bash\necho "old version"\n' > "$INSTALL_DIR/flux_agent"
  chmod +x "$INSTALL_DIR/flux_agent"
  printf '{"addr":"old.example.com","secret":"old-secret"}\n' > "$INSTALL_DIR/config.json"
  printf 'old service\n' > "$FLUX_AGENT_SYSTEMD_SERVICE_FILE"
  SERVER_ADDR="new.example.com:443"
  SECRET="new-secret"
  DOWNLOAD_URL="https://example.com/gost"

  ask_proxy_config() { :; }
  ensure_download_url_initialized() { :; }
  get_config_params() { :; }
  check_and_install_tcpkill() { :; }
  cleanup_legacy_gost_installation() { :; }
  verify_downloaded_binary() { :; }
  curl() {
    local output=""
    while [[ $# -gt 0 ]]; do
      if [[ "$1" == "-o" ]]; then output="$2"; shift 2; continue; fi
      shift
    done
    printf '#!/bin/bash\necho "new version"\n' > "$output"
    chmod +x "$output"
  }
  local systemctl_calls=""
  systemctl() { systemctl_calls+=$'\n'"$*"; return 0; }
  # the new binary never becomes active; the restored one does
  local wait_calls=0
  wait_flux_agent_active() {
    wait_calls=$((wait_calls + 1))
    [[ "$(cat "$INSTALL_DIR/flux_agent")" == *"old version"* ]]
  }

  local rc="0"
  install_flux_agent >/dev/null 2>&1 || rc="$?"

  assert_equals "1" "$rc" "install_flux_agent must fail when the new service does not start"
  [[ "$(cat "$INSTALL_DIR/flux_agent")" == *"old version"* ]] || fail "old binary must be restored"
  assert_equals '{"addr":"old.example.com","secret":"old-secret"}' "$(cat "$INSTALL_DIR/config.json")" "old config.json must be restored"
  assert_equals "old service" "$(cat "$FLUX_AGENT_SYSTEMD_SERVICE_FILE")" "old service file must be restored"
  [[ ! -e "$INSTALL_DIR/.install-backup" ]] || fail "backup directory should be cleaned up after rollback"
  [[ "$systemctl_calls" == *"start flux_agent"* ]] || fail "rollback should start the restored service"
  [[ "$wait_calls" -ge 2 ]] || fail "rollback should verify the restored service is active"
)

test_main_propagates_install_failure_and_keeps_script() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  SERVER_ADDR="panel.example.com:443"
  SECRET="secret"
  require_root() { :; }
  install_flux_agent() { return 3; }
  delete_self() { fail "main must not delete the script when the operation failed"; }

  local rc="0"
  ( main >/dev/null 2>&1 ) || rc="$?"
  assert_equals "3" "$rc" "main must propagate the installer exit code"
)

test_main_requires_root() (
  set -euo pipefail
  load_script_without_main "$ROOT_DIR/install.sh"

  SERVER_ADDR="panel.example.com:443"
  SECRET="secret"
  require_root() { return 1; }
  install_flux_agent() { fail "main must not install without root"; }

  local rc="0"
  ( main >/dev/null 2>&1 ) || rc="$?"
  assert_equals "1" "$rc" "main must exit 1 when not running as root"
)

test_install_script_respects_disabled_proxy
test_install_script_asks_for_proxy_config
test_install_script_recomputes_download_url_after_prompt
test_update_flux_agent_asks_for_proxy_config
test_update_flux_agent_skips_proxy_prompt_when_not_installed
test_install_flux_agent_preserves_legacy_gost_when_download_fails
test_update_flux_agent_preserves_legacy_gost_when_download_fails
test_install_flux_agent_writes_json_safe_config
test_install_script_bootstraps_bash_for_alpine
test_install_flux_agent_uses_openrc
test_remove_flux_agent_service_uses_openrc
test_cleanup_legacy_gost_installation_removes_service_and_binary
test_cleanup_legacy_gost_installation_preserves_unrelated_gost
test_cleanup_legacy_gost_installation_skips_systemd_on_openrc
test_install_script_accepts_proxy_url_env_without_prompt
test_panel_install_script_is_valid_and_defaults_to_direct
test_install_script_defaults_to_direct_download
test_get_architecture_rejects_unknown_arch
test_checksum_url_is_direct_github_even_with_proxy
test_verify_downloaded_binary_fails_without_checksum_in_github_mode
test_verify_downloaded_binary_accepts_matching_checksum
test_ask_proxy_config_never_prompts_without_tty
test_install_flux_agent_rolls_back_when_new_service_fails
test_main_propagates_install_failure_and_keeps_script
test_main_requires_root

echo "install script tests passed"
