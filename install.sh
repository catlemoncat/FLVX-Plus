#!/bin/sh
# shellcheck shell=bash

# Alpine 默认不带 Bash。先用系统自带的 /bin/sh 安装/切换到 Bash，
# 后续主体继续使用 Bash 语法，避免要求用户手动准备运行环境。
if [ -z "${BASH_VERSION:-}" ]; then
  if command -v bash >/dev/null 2>&1; then
    exec bash "$0" "$@"
  fi

  if [ -f /etc/alpine-release ] && command -v apk >/dev/null 2>&1; then
    if [ "$(id -u)" -eq 0 ]; then
      apk add --no-cache bash
    elif command -v sudo >/dev/null 2>&1; then
      sudo apk add --no-cache bash
    elif command -v doas >/dev/null 2>&1; then
      doas apk add --no-cache bash
    else
      echo "❌ Alpine 安装需要 root 权限，或已配置 sudo/doas。" >&2
      exit 1
    fi

    exec bash "$0" "$@"
  fi

  echo "❌ 此安装脚本需要 Bash。" >&2
  exit 1
fi

# 管道中任一命令失败即视为失败；脚本其余部分依赖显式的返回值检查而不是 set -e。
set -o pipefail

# GitHub repo used for release downloads
REPO="${REPO:-catlemoncat/FLVX-Plus}"

# 固定版本号（Release 构建时自动填充，留空则获取最新版）
PINNED_VERSION=""

# 获取系统架构：只发布 amd64 / arm64 两种二进制，其他架构必须明确报错而不是装错文件。
get_architecture() {
    local machine
    machine=$(uname -m)
    case $machine in
        x86_64|amd64)
            echo "amd64"
            ;;
        aarch64|arm64)
            echo "arm64"
            ;;
        *)
            echo "❌ 不支持的系统架构: $machine（仅支持 x86_64/amd64 与 aarch64/arm64）" >&2
            return 1
            ;;
    esac
}

require_root() {
  if [[ ${EUID:-$(id -u)} -ne 0 ]]; then
    echo "❌ 请以 root 运行此脚本（安装目录、服务管理器都需要 root 权限）。" >&2
    return 1
  fi
}

# 标准输入是否为终端；非交互运行（面板下发、CI、管道）时不得弹出任何提示阻塞等待。
stdin_is_tty() {
  [[ -t 0 ]]
}

# 安装目录
INSTALL_DIR="/etc/flux_agent"
FLUX_AGENT_SYSTEMD_SERVICE_FILE="/etc/systemd/system/flux_agent.service"
FLUX_AGENT_OPENRC_SERVICE_FILE="/etc/init.d/flux_agent"
LEGACY_GOST_BINARY="/usr/local/bin/gost"
LEGACY_GOST_CONFIG_DIR="/etc/gost"
LEGACY_GOST_SERVICE_FILE_ETC="/etc/systemd/system/gost.service"
LEGACY_GOST_SERVICE_FILE_LIB="/lib/systemd/system/gost.service"
LEGACY_GOST_SERVICE_FILE_USR_LIB="/usr/lib/systemd/system/gost.service"
SERVICE_MANAGER="${SERVICE_MANAGER:-}"

# 镜像加速配置（可由面板传入或交互式询问）
PROXY_ENABLED="${PROXY_ENABLED:-}"
PROXY_URL="${PROXY_URL:-}"

# 面板自托管分发（FLVX Plus）：设置后所有下载都指向该地址（<base>/gost-<arch>、
# <base>/gost-<arch>.sha256、<base>/VERSION），不再访问 GitHub 或任何镜像，且校验失败即中止。
DOWNLOAD_BASE_URL="${DOWNLOAD_BASE_URL:-}"
# 可选：显式指定校验文件地址；默认使用 <DOWNLOAD_URL>.sha256
CHECKSUM_URL="${CHECKSUM_URL:-}"

ensure_alpine_runtime_dependencies() {
  [[ -f /etc/alpine-release ]] || return 0

  local missing_packages=()
  local privileged_command=""

  command -v curl >/dev/null 2>&1 || missing_packages+=(curl)
  [[ -f /etc/ssl/certs/ca-certificates.crt ]] || missing_packages+=(ca-certificates)

  if [[ ${#missing_packages[@]} -eq 0 ]]; then
    return 0
  fi

  if [[ $EUID -ne 0 ]]; then
    if command -v sudo >/dev/null 2>&1; then
      privileged_command="sudo"
    elif command -v doas >/dev/null 2>&1; then
      privileged_command="doas"
    else
      echo "❌ Alpine 安装需要 root 权限，或已配置 sudo/doas 来安装依赖: ${missing_packages[*]}。" >&2
      return 1
    fi
  fi

  echo "📦 Alpine 缺少运行依赖，正在安装: ${missing_packages[*]}"
  if [[ -n "$privileged_command" ]]; then
    "$privileged_command" apk add --no-cache "${missing_packages[@]}"
  else
    apk add --no-cache "${missing_packages[@]}"
  fi
}

# GitHub 下载加速（可选，默认关闭）。只有显式提供 PROXY_URL（或交互式输入）时才经代理下载：
# 节点不应依赖任何第三方镜像站。代理格式为前缀式：<proxy>/https://github.com/...
maybe_proxy_url() {
  local url="$1"

  if [[ -n "$DOWNLOAD_BASE_URL" || "$PROXY_ENABLED" != "true" || -z "${PROXY_URL:-}" ]]; then
    echo "$url"
    return
  fi

  local proxy="$PROXY_URL"

  if [[ "$proxy" == https://* || "$proxy" == http://* ]]; then
    proxy="${proxy%/}"
  else
    proxy="https://${proxy%/}"
  fi

  echo "${proxy}/${url}"
}

ask_proxy_config() {
  if [[ -n "$DOWNLOAD_BASE_URL" ]]; then
    PROXY_ENABLED="false"
    return
  fi
  if [[ -n "$PROXY_ENABLED" ]]; then
    return
  fi

  if [[ -n "$PROXY_URL" ]]; then
    PROXY_ENABLED="true"
    return
  fi

  # 非交互运行（面板下发命令、CI、输入被重定向）时不询问，默认直连 GitHub。
  if ! stdin_is_tty; then
    PROXY_ENABLED="false"
    return
  fi

  echo ""
  echo "==============================================="
  echo "           GitHub 加速配置（可选）"
  echo "==============================================="
  if ! read -r -p "是否通过自己的加速代理下载 GitHub 文件? (y/N): " proxy_choice; then
    proxy_choice=""
  fi
  case "$proxy_choice" in
    [Yy]|[Yy][Ee][Ss])
      if ! read -r -p "请输入加速地址 (例如 https://mirror.example.com): " input_url; then
        input_url=""
      fi
      if [[ -z "$input_url" ]]; then
        PROXY_ENABLED="false"
        echo "未填写加速地址，将直连 GitHub"
      else
        PROXY_ENABLED="true"
        PROXY_URL="$input_url"
        echo "已开启加速: $PROXY_URL"
      fi
      ;;
    *)
      PROXY_ENABLED="false"
      echo "直连 GitHub 下载"
      ;;
  esac
  echo "==============================================="
}

resolve_latest_release_tag() {
  local effective_url tag api_tag latest_url api_url

  latest_url="https://github.com/${REPO}/releases/latest"
  api_url="https://api.github.com/repos/${REPO}/releases/latest"

  # releases/latest 页面可以走前缀代理（gh-proxy 白名单内）
  effective_url=$(curl -fsSL -o /dev/null -w '%{url_effective}' -L "$(maybe_proxy_url "$latest_url")" 2>/dev/null || true)
  tag="${effective_url##*/}"
  if [[ -n "$tag" && "$tag" != "latest" ]]; then
    echo "$tag"
    return 0
  fi

  # api.github.com 不在前缀代理（gh-proxy）的白名单内，必须直连
  api_tag=$(curl -fsSL "$api_url" 2>/dev/null | grep -m1 '"tag_name"' | sed -E 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/' || true)
  if [[ -n "$api_tag" ]]; then
    echo "$api_tag"
    return 0
  fi

  return 1
}

resolve_version() {
  if [[ -n "${VERSION:-}" ]]; then
    echo "$VERSION"
    return 0
  fi
  if [[ -n "${FLUX_VERSION:-}" ]]; then
    echo "$FLUX_VERSION"
    return 0
  fi
  if [[ -n "${PINNED_VERSION:-}" ]]; then
    echo "$PINNED_VERSION"
    return 0
  fi

  if [[ -n "$DOWNLOAD_BASE_URL" ]]; then
    local panel_tag
    panel_tag=$(curl -fsSL "${DOWNLOAD_BASE_URL%/}/VERSION" 2>/dev/null | head -n1 | tr -d '[:space:]' || true)
    if [[ -n "$panel_tag" ]]; then
      echo "$panel_tag"
      return 0
    fi
    echo "❌ 无法从面板获取 Agent 版本（${DOWNLOAD_BASE_URL%/}/VERSION）。请确认面板已执行 release/manage.sh agent。" >&2
    return 1
  fi

  if resolve_latest_release_tag; then
    return 0
  fi

  echo "❌ 无法获取最新版本号。你可以手动指定版本，例如：VERSION=<版本号> ./install.sh" >&2
  return 1
}

# 构建（未经代理的）下载地址
build_download_url() {
    local ARCH
    ARCH=$(get_architecture) || return 1
    if [[ -n "$DOWNLOAD_BASE_URL" ]]; then
        echo "${DOWNLOAD_BASE_URL%/}/gost-${ARCH}"
        return
    fi
    echo "https://github.com/${REPO}/releases/download/${RESOLVED_VERSION:-}/gost-${ARCH}"
}

# 校验文件地址：显式 CHECKSUM_URL 优先。GitHub 模式下校验文件固定直连 github.com
# （根据 REPO/版本/架构重新拼接，绝不经过 PROXY_URL）：加速站只能替我们传二进制，不能替我们决定校验值。
# 面板自托管模式与外部直接指定 DOWNLOAD_URL 时沿用 <DOWNLOAD_URL>.sha256。
resolve_checksum_url() {
  if [[ -n "$CHECKSUM_URL" ]]; then
    echo "$CHECKSUM_URL"
    return 0
  fi
  if [[ -z "$DOWNLOAD_BASE_URL" && -n "${RESOLVED_VERSION:-}" ]]; then
    local direct
    direct=$(build_download_url) || return 1
    echo "${direct}.sha256"
    return 0
  fi
  echo "${DOWNLOAD_URL}.sha256"
}

# 校验下载的二进制。无论面板自托管还是 GitHub 模式，校验文件缺失、格式无效或不匹配都立即中止：
# 没有校验值就不安装。
verify_downloaded_binary() {
  local file="$1"
  local checksum_url record expected actual

  checksum_url=$(resolve_checksum_url) || { rm -f "$file"; return 1; }

  record=$(curl -fsSL "$checksum_url" 2>/dev/null | head -n1 | tr -d '\r' || true)
  if [[ -z "$record" ]]; then
    echo "❌ 无法获取校验文件: $checksum_url" >&2
    if [[ -z "$DOWNLOAD_BASE_URL" ]]; then
      echo "   GitHub 模式下校验文件直接从 github.com 获取；请确认该版本已发布 gost-<arch>.sha256，或改用面板自托管分发。" >&2
    fi
    rm -f "$file"
    return 1
  fi

  expected="${record:0:64}"
  if [[ ! "$expected" =~ ^[0-9a-fA-F]{64}$ ]]; then
    echo "❌ 校验文件格式无效: $checksum_url" >&2
    rm -f "$file"
    return 1
  fi

  if command -v sha256sum >/dev/null 2>&1; then
    actual=$(sha256sum "$file" | cut -c1-64)
  elif command -v shasum >/dev/null 2>&1; then
    actual=$(shasum -a 256 "$file" | cut -c1-64)
  else
    echo "❌ 缺少 sha256sum/shasum，无法校验下载文件" >&2
    rm -f "$file"
    return 1
  fi

  if [[ "${expected,,}" != "${actual,,}" ]]; then
    echo "❌ SHA256 校验失败: 期望 $expected，实际 $actual" >&2
    rm -f "$file"
    return 1
  fi
  echo "✅ SHA256 校验通过"
}

ensure_download_url_initialized() {
  ensure_alpine_runtime_dependencies || return 1

  if [[ -n "${DOWNLOAD_URL:-}" ]]; then
    return 0
  fi

  RESOLVED_VERSION=$(resolve_version) || return 1
  local direct_url
  direct_url=$(build_download_url) || return 1
  DOWNLOAD_URL=$(maybe_proxy_url "$direct_url")
}



# 启动前冒烟测试：校验通过但架构不匹配（exec format error）或无法启动的二进制不得替换正在运行的 Agent。
smoke_test_binary() {
  local file="$1"
  chmod +x "$file" 2>/dev/null || true
  if ! "$file" -V >/dev/null 2>&1; then
    echo "❌ 下载的 flux_agent 无法在本机运行（架构不匹配或文件损坏），已放弃替换。" >&2
    rm -f "$file"
    return 1
  fi
}

# 等待服务进入运行状态（最多约 10 秒）
wait_flux_agent_active() {
  local i
  for i in 1 2 3 4 5 6 7 8 9 10; do
    if flux_agent_service_is_active; then
      return 0
    fi
    sleep 1
  done
  flux_agent_service_is_active
}

# 显示菜单
show_menu() {
  echo "==============================================="
  echo "              管理脚本"
  echo "==============================================="
  echo "请选择操作："
  echo "1. 安装"
  echo "2. 更新"  
  echo "3. 卸载"
  echo "4. 退出"
  echo "==============================================="
}

# 删除脚本自身
delete_self() {
  echo ""
  echo "🗑️ 操作已完成，正在清理脚本文件..."
  SCRIPT_PATH="$(readlink -f "$0" 2>/dev/null || realpath "$0" 2>/dev/null || echo "$0")"
  sleep 1
  rm -f "$SCRIPT_PATH" && echo "✅ 脚本文件已删除" || echo "❌ 删除脚本文件失败"
}

# 检查并安装 tcpkill
check_and_install_tcpkill() {
  # 检查 tcpkill 是否已安装
  if command -v tcpkill &> /dev/null; then
    return 0
  fi
  
  # 检测操作系统类型
  OS_TYPE=$(uname -s)
  
  # 检查是否需要 sudo
  if [[ $EUID -ne 0 ]]; then
    SUDO_CMD="sudo"
  else
    SUDO_CMD=""
  fi
  
  if [[ "$OS_TYPE" == "Darwin" ]]; then
    if command -v brew &> /dev/null; then
      brew install dsniff &> /dev/null
    fi
    return 0
  fi
  
  # 检测 Linux 发行版并安装对应的包
  if [ -f /etc/os-release ]; then
    . /etc/os-release
    DISTRO=$ID
  elif [ -f /etc/redhat-release ]; then
    DISTRO="rhel"
  elif [ -f /etc/debian_version ]; then
    DISTRO="debian"
  else
    return 0
  fi
  
  case $DISTRO in
    ubuntu|debian)
      $SUDO_CMD apt update &> /dev/null
      $SUDO_CMD apt install -y dsniff &> /dev/null
      ;;
    centos|rhel|fedora)
      if command -v dnf &> /dev/null; then
        $SUDO_CMD dnf install -y dsniff &> /dev/null
      elif command -v yum &> /dev/null; then
        $SUDO_CMD yum install -y dsniff &> /dev/null
      fi
      ;;
    alpine)
      $SUDO_CMD apk add --no-cache dsniff &> /dev/null
      ;;
    arch|manjaro)
      $SUDO_CMD pacman -S --noconfirm dsniff &> /dev/null
      ;;
    opensuse*|sles)
      $SUDO_CMD zypper install -y dsniff &> /dev/null
      ;;
    gentoo)
      $SUDO_CMD emerge --ask=n net-analyzer/dsniff &> /dev/null
      ;;
    void)
      $SUDO_CMD xbps-install -Sy dsniff &> /dev/null
      ;;
  esac
  
  return 0
}

json_escape() {
  local value="$1"
  value=${value//\\/\\\\}
  value=${value//\"/\\\"}
  value=${value//$'\n'/\\n}
  value=${value//$'\r'/\\r}
  value=${value//$'\t'/\\t}
  printf '%s' "$value"
}

# config.json 含节点密钥：先以 0600 创建空文件再写入内容，避免内容曾以默认权限落盘。
write_flux_agent_config() {
  local path="$1"
  ( umask 077 && : > "$path" ) || return 1
  chmod 600 "$path" || return 1
  printf '{\n  "addr": "%s",\n  "secret": "%s"\n}\n' \
    "$(json_escape "$SERVER_ADDR")" \
    "$(json_escape "$SECRET")" > "$path"
}

ensure_service_manager() {
  if [[ -n "$SERVICE_MANAGER" ]]; then
    case "$SERVICE_MANAGER" in
      systemd|openrc)
        return 0
        ;;
      *)
        echo "❌ 不支持的服务管理器: $SERVICE_MANAGER" >&2
        return 1
        ;;
    esac
  fi

  # Alpine uses OpenRC even if a systemctl compatibility command happens to be installed.
  if [[ -f /etc/alpine-release ]]; then
    if command -v rc-service >/dev/null 2>&1 && command -v rc-update >/dev/null 2>&1; then
      SERVICE_MANAGER="openrc"
      return 0
    fi
  elif command -v systemctl >/dev/null 2>&1 && [[ -d /run/systemd/system ]]; then
    SERVICE_MANAGER="systemd"
    return 0
  elif command -v rc-service >/dev/null 2>&1 && command -v rc-update >/dev/null 2>&1; then
    SERVICE_MANAGER="openrc"
    return 0
  fi

  echo "❌ 未检测到受支持的服务管理器（systemd 或 OpenRC）。" >&2
  return 1
}

flux_agent_service_exists() {
  ensure_service_manager || return 1

  case "$SERVICE_MANAGER" in
    systemd)
      [[ -f "$FLUX_AGENT_SYSTEMD_SERVICE_FILE" ]] || \
        systemctl list-units --full -all 2>/dev/null | grep -Fq "flux_agent.service"
      ;;
    openrc)
      [[ -f "$FLUX_AGENT_OPENRC_SERVICE_FILE" ]]
      ;;
  esac
}

stop_flux_agent_service() {
  ensure_service_manager || return 1

  case "$SERVICE_MANAGER" in
    systemd)
      systemctl stop flux_agent 2>/dev/null || true
      ;;
    openrc)
      rc-service flux_agent stop 2>/dev/null || true
      ;;
  esac
}

disable_flux_agent_service() {
  ensure_service_manager || return 1

  case "$SERVICE_MANAGER" in
    systemd)
      systemctl disable flux_agent 2>/dev/null || true
      ;;
    openrc)
      rc-update del flux_agent default 2>/dev/null || true
      ;;
  esac
}

write_flux_agent_service() {
  ensure_service_manager || return 1

  case "$SERVICE_MANAGER" in
    systemd)
      mkdir -p "$(dirname "$FLUX_AGENT_SYSTEMD_SERVICE_FILE")" || return 1
      # 日志进 journal（journalctl -u flux_agent），排障时才有东西可看
      cat > "$FLUX_AGENT_SYSTEMD_SERVICE_FILE" <<EOF || return 1
[Unit]
Description=Flux_agent Proxy Service
After=network.target

[Service]
WorkingDirectory=$INSTALL_DIR
ExecStart=$INSTALL_DIR/flux_agent
Environment=GODEBUG=disablethp=1
Restart=on-failure
RestartSec=5
StandardOutput=journal
StandardError=journal

[Install]
WantedBy=multi-user.target
EOF
      ;;
    openrc)
      mkdir -p "$(dirname "$FLUX_AGENT_OPENRC_SERVICE_FILE")" || return 1
      # supervise-daemon 负责守护与崩溃重启（respawn_max=0 表示不限次数），日志落到 /var/log/flux_agent.log
      cat > "$FLUX_AGENT_OPENRC_SERVICE_FILE" <<EOF || return 1
#!/sbin/openrc-run

name="flux_agent"
description="Flux_agent Proxy Service"
supervisor=supervise-daemon
command="$INSTALL_DIR/flux_agent"
directory="$INSTALL_DIR"
respawn_delay=5
respawn_max=0
output_log="/var/log/flux_agent.log"
error_log="/var/log/flux_agent.log"

depend() {
  need net
}
EOF
      chmod +x "$FLUX_AGENT_OPENRC_SERVICE_FILE" || return 1
      ;;
  esac
}

enable_and_start_flux_agent_service() {
  ensure_service_manager || return 1

  case "$SERVICE_MANAGER" in
    systemd)
      systemctl daemon-reload || return 1
      systemctl enable flux_agent || return 1
      systemctl start flux_agent || return 1
      ;;
    openrc)
      rc-update add flux_agent default || return 1
      rc-service flux_agent start || return 1
      ;;
  esac
}

start_flux_agent_service() {
  ensure_service_manager || return 1

  case "$SERVICE_MANAGER" in
    systemd)
      systemctl start flux_agent
      ;;
    openrc)
      rc-service flux_agent start
      ;;
  esac
}

flux_agent_service_is_active() {
  ensure_service_manager || return 1

  case "$SERVICE_MANAGER" in
    systemd)
      systemctl is-active --quiet flux_agent
      ;;
    openrc)
      rc-service flux_agent status >/dev/null 2>&1
      ;;
  esac
}

flux_agent_service_status() {
  ensure_service_manager || return 1

  case "$SERVICE_MANAGER" in
    systemd)
      systemctl is-active flux_agent 2>/dev/null || true
      ;;
    openrc)
      rc-service flux_agent status 2>/dev/null || true
      ;;
  esac
}

remove_flux_agent_service() {
  ensure_service_manager || return 1

  case "$SERVICE_MANAGER" in
    systemd)
      rm -f "$FLUX_AGENT_SYSTEMD_SERVICE_FILE"
      systemctl daemon-reload 2>/dev/null || true
      ;;
    openrc)
      rm -f "$FLUX_AGENT_OPENRC_SERVICE_FILE"
      ;;
  esac
}

flux_agent_service_status_hint() {
  ensure_service_manager || return 1

  case "$SERVICE_MANAGER" in
    systemd)
      echo "systemctl status flux_agent --no-pager"
      ;;
    openrc)
      echo "rc-service flux_agent status"
      ;;
  esac
}

cleanup_legacy_gost_installation() {
  local matched_service_files=()
  local service_file=""
  local removed_service_file="0"

  for service_file in "$LEGACY_GOST_SERVICE_FILE_ETC" "$LEGACY_GOST_SERVICE_FILE_LIB" "$LEGACY_GOST_SERVICE_FILE_USR_LIB"; do
    if [[ ! -f "$service_file" ]]; then
      continue
    fi
    if ! grep -Fq "WorkingDirectory=$LEGACY_GOST_CONFIG_DIR" "$service_file"; then
      continue
    fi
    if grep -Fq "ExecStart=$LEGACY_GOST_CONFIG_DIR/gost" "$service_file" || \
      (grep -Fq "ExecStart=$LEGACY_GOST_BINARY" "$service_file" && [[ -f "$LEGACY_GOST_CONFIG_DIR/config.json" && -f "$LEGACY_GOST_CONFIG_DIR/gost.json" ]]); then
      matched_service_files+=("$service_file")
    fi
  done

  if [[ ${#matched_service_files[@]} -eq 0 ]]; then
    return 0
  fi

  if [[ "$SERVICE_MANAGER" == "systemd" ]] && \
    systemctl list-units --full -all 2>/dev/null | grep -Fq "gost.service"; then
    systemctl stop gost 2>/dev/null || true
    systemctl disable gost 2>/dev/null || true
  fi

  for service_file in "${matched_service_files[@]}"; do
    if [[ -f "$service_file" ]]; then
      rm -f "$service_file"
      removed_service_file="1"
    fi
  done

  if [[ -f "$LEGACY_GOST_BINARY" ]]; then
    rm -f "$LEGACY_GOST_BINARY"
  fi
  if [[ -f "$LEGACY_GOST_CONFIG_DIR/gost" ]]; then
    rm -f "$LEGACY_GOST_CONFIG_DIR/gost"
  fi

  if [[ "$removed_service_file" == "1" && "$SERVICE_MANAGER" == "systemd" ]]; then
    systemctl daemon-reload 2>/dev/null || true
  fi
}


# 获取用户输入的配置参数
get_config_params() {
  if [[ -z "$SERVER_ADDR" || -z "$SECRET" ]]; then
    echo "请输入配置参数："
    
    if [[ -z "$SERVER_ADDR" ]]; then
      read -p "服务器地址: " SERVER_ADDR
    fi
    
    if [[ -z "$SECRET" ]]; then
      read -p "密钥: " SECRET
    fi
    
    if [[ -z "$SERVER_ADDR" || -z "$SECRET" ]]; then
      echo "❌ 参数不完整，操作取消。"
      exit 1
    fi
  fi
}

# 解析命令行参数
while getopts "a:s:" opt; do
  case $opt in
    a) SERVER_ADDR="$OPTARG" ;;
    s) SECRET="$OPTARG" ;;
    *) echo "❌ 无效参数"; exit 1 ;;
  esac
done

current_service_file() {
  case "$SERVICE_MANAGER" in
    systemd) echo "$FLUX_AGENT_SYSTEMD_SERVICE_FILE" ;;
    openrc) echo "$FLUX_AGENT_OPENRC_SERVICE_FILE" ;;
  esac
}

# 安装/重装前把现有二进制、config.json 与服务文件备份到 $INSTALL_DIR/.install-backup，
# 新服务起不来时由 rollback_install 整体恢复。
backup_existing_install() {
  local backup_dir="$1" service_file
  rm -rf "$backup_dir"
  mkdir -p "$backup_dir" || { echo "❌ 无法创建备份目录: $backup_dir" >&2; return 1; }
  chmod 700 "$backup_dir" 2>/dev/null || true
  if [[ -f "$INSTALL_DIR/flux_agent" ]]; then
    cp -p "$INSTALL_DIR/flux_agent" "$backup_dir/flux_agent" || { echo "❌ 备份现有 flux_agent 失败" >&2; return 1; }
  fi
  if [[ -f "$INSTALL_DIR/config.json" ]]; then
    cp -p "$INSTALL_DIR/config.json" "$backup_dir/config.json" || { echo "❌ 备份现有 config.json 失败" >&2; return 1; }
  fi
  service_file=$(current_service_file)
  if [[ -n "$service_file" && -f "$service_file" ]]; then
    cp -p "$service_file" "$backup_dir/service" || { echo "❌ 备份现有服务文件失败" >&2; return 1; }
  fi
}

# 恢复 backup_existing_install 的备份并重新拉起旧服务；无论成功与否都返回 1 让调用方以失败退出。
rollback_install() {
  local backup_dir="$1" had_service="$2" service_file
  echo "↩️ 正在恢复安装前的 Agent..." >&2
  stop_flux_agent_service || true

  if [[ -f "$backup_dir/flux_agent" ]]; then
    mv -f "$backup_dir/flux_agent" "$INSTALL_DIR/flux_agent" && chmod +x "$INSTALL_DIR/flux_agent" \
      || echo "❌ 恢复旧 flux_agent 失败，备份仍在 $backup_dir" >&2
  else
    rm -f "$INSTALL_DIR/flux_agent"
  fi
  if [[ -f "$backup_dir/config.json" ]]; then
    mv -f "$backup_dir/config.json" "$INSTALL_DIR/config.json" && chmod 600 "$INSTALL_DIR/config.json" \
      || echo "❌ 恢复旧 config.json 失败，备份仍在 $backup_dir" >&2
  fi
  service_file=$(current_service_file)
  if [[ -f "$backup_dir/service" && -n "$service_file" ]]; then
    mv -f "$backup_dir/service" "$service_file" || echo "❌ 恢复旧服务文件失败" >&2
    if [[ "$SERVICE_MANAGER" == "openrc" ]]; then
      chmod +x "$service_file" 2>/dev/null || true
    else
      systemctl daemon-reload 2>/dev/null || true
    fi
  fi
  rmdir "$backup_dir" 2>/dev/null || true

  if [[ "$had_service" == "1" && -f "$INSTALL_DIR/flux_agent" ]]; then
    enable_and_start_flux_agent_service || true
    if wait_flux_agent_active; then
      echo "↩️ 已回滚到安装前的版本并恢复运行。" >&2
    else
      echo "❌ 回滚后服务仍未运行，请检查：" >&2
      flux_agent_service_status_hint
    fi
  fi
  return 1
}

# 安装功能
install_flux_agent() {
  echo "🚀 开始安装 flux_agent..."

  ask_proxy_config
  ensure_download_url_initialized || return 1

  get_config_params

  # 检查并安装 tcpkill
  check_and_install_tcpkill
  ensure_service_manager || return 1

  mkdir -p "$INSTALL_DIR" || { echo "❌ 无法创建安装目录: $INSTALL_DIR" >&2; return 1; }

  local tmp_binary="$INSTALL_DIR/flux_agent.new"
  local backup_dir="$INSTALL_DIR/.install-backup"
  local had_service=0

  # 先下载并校验，再停旧服务：下载失败或校验不通过时（面板暂时不可达、产物未发布），
  # 原有 Agent 必须继续运行，否则节点会就此离线。
  echo "⬇️ 下载 flux_agent 中..."
  rm -f "$tmp_binary"
  if ! curl -fL "$DOWNLOAD_URL" -o "$tmp_binary" || [[ ! -s "$tmp_binary" ]]; then
    rm -f "$tmp_binary"
    echo "❌ 下载失败，请检查网络或下载链接。" >&2
    return 1
  fi
  verify_downloaded_binary "$tmp_binary" || return 1
  smoke_test_binary "$tmp_binary" || return 1

  # 备份现有安装（二进制、配置、服务文件），之后任何一步失败都整体回滚
  backup_existing_install "$backup_dir" || { rm -f "$tmp_binary"; return 1; }

  # 停止并禁用已有服务
  if flux_agent_service_exists; then
    had_service=1
    echo "🔍 检测到已存在的flux_agent服务"
    stop_flux_agent_service
    echo "🛑 停止服务"
    disable_flux_agent_service
    echo "🚫 禁用自启"
  fi

  cleanup_legacy_gost_installation
  if ! mv -f "$tmp_binary" "$INSTALL_DIR/flux_agent" || ! chmod +x "$INSTALL_DIR/flux_agent"; then
    echo "❌ 安装 flux_agent 二进制失败" >&2
    rm -f "$tmp_binary"
    rollback_install "$backup_dir" "$had_service"
    return 1
  fi
  echo "✅ 下载完成"

  # 打印版本
  echo "🔎 flux_agent 版本：$("$INSTALL_DIR/flux_agent" -V 2>/dev/null || echo 未知)"

  # 写入 config.json (安装时总是创建新的)
  CONFIG_FILE="$INSTALL_DIR/config.json"
  echo "📄 创建新配置: config.json"
  if ! write_flux_agent_config "$CONFIG_FILE"; then
    echo "❌ 写入 $CONFIG_FILE 失败" >&2
    rollback_install "$backup_dir" "$had_service"
    return 1
  fi

  # 写入 gost.json
  GOST_CONFIG="$INSTALL_DIR/gost.json"
  if [[ -f "$GOST_CONFIG" ]]; then
    echo "⏭️ 跳过配置文件: gost.json (已存在)"
  else
    echo "📄 创建新配置: gost.json"
    if ! ( umask 077 && printf '{}\n' > "$GOST_CONFIG" ); then
      echo "❌ 写入 $GOST_CONFIG 失败" >&2
      rollback_install "$backup_dir" "$had_service"
      return 1
    fi
  fi

  # 加强权限
  chmod 600 "$INSTALL_DIR"/*.json || { echo "❌ 设置配置文件权限失败" >&2; rollback_install "$backup_dir" "$had_service"; return 1; }

  # 创建 systemd 或 OpenRC 服务
  if ! write_flux_agent_service; then
    echo "❌ 写入服务文件失败" >&2
    rollback_install "$backup_dir" "$had_service"
    return 1
  fi

  # 启动服务（命令本身失败也继续做状态检查，由状态检查决定是否回滚）
  enable_and_start_flux_agent_service || echo "⚠️ 启用/启动服务的命令返回失败，正在确认服务状态..." >&2

  # 检查状态
  echo "🔄 检查服务状态..."
  if wait_flux_agent_active; then
    rm -rf "$backup_dir"
    echo "✅ 安装完成，flux_agent服务已启动并设置为开机启动。"
    echo "📁 配置目录: $INSTALL_DIR"
    echo "🔧 服务状态: $(flux_agent_service_status)"
    return 0
  fi

  echo "❌ flux_agent 服务启动失败。请执行以下命令查看原因：" >&2
  flux_agent_service_status_hint >&2
  rollback_install "$backup_dir" "$had_service"
  return 1
}

# 更新功能
update_flux_agent() {
  echo "🔄 开始更新 flux_agent..."
  
  if [[ ! -d "$INSTALL_DIR" ]]; then
    echo "❌ flux_agent 未安装，请先选择安装。"
    return 1
  fi

  ask_proxy_config
  ensure_download_url_initialized || return 1
  
  echo "📥 使用下载地址: $DOWNLOAD_URL"
  
  # 检查并安装 tcpkill
  check_and_install_tcpkill
  ensure_service_manager || return 1
  
  # 先下载新版本
  echo "⬇️ 下载最新版本..."
  rm -f "$INSTALL_DIR/flux_agent.new"
  if ! curl -fL "$DOWNLOAD_URL" -o "$INSTALL_DIR/flux_agent.new" || [[ ! -s "$INSTALL_DIR/flux_agent.new" ]]; then
    rm -f "$INSTALL_DIR/flux_agent.new"
    echo "❌ 下载失败。"
    return 1
  fi
  verify_downloaded_binary "$INSTALL_DIR/flux_agent.new" || return 1
  smoke_test_binary "$INSTALL_DIR/flux_agent.new" || return 1
  cleanup_legacy_gost_installation

  # 停止服务
  if flux_agent_service_exists; then
    echo "🛑 停止 flux_agent 服务..."
    stop_flux_agent_service
  fi

  # 替换文件，保留旧版本用于回滚
  if [[ -f "$INSTALL_DIR/flux_agent" ]]; then
    if ! mv -f "$INSTALL_DIR/flux_agent" "$INSTALL_DIR/flux_agent.old"; then
      echo "❌ 无法备份旧版本 flux_agent，已放弃更新。" >&2
      rm -f "$INSTALL_DIR/flux_agent.new"
      start_flux_agent_service || true
      return 1
    fi
  fi
  if ! mv "$INSTALL_DIR/flux_agent.new" "$INSTALL_DIR/flux_agent" || ! chmod +x "$INSTALL_DIR/flux_agent"; then
    echo "❌ 替换 flux_agent 失败，正在恢复旧版本..." >&2
    rm -f "$INSTALL_DIR/flux_agent.new"
    if [[ -f "$INSTALL_DIR/flux_agent.old" ]]; then
      mv -f "$INSTALL_DIR/flux_agent.old" "$INSTALL_DIR/flux_agent" && chmod +x "$INSTALL_DIR/flux_agent"
    fi
    start_flux_agent_service || true
    return 1
  fi

  # 打印版本
  echo "🔎 新版本：$("$INSTALL_DIR/flux_agent" -V 2>/dev/null || echo 未知)"

  # 重启服务
  echo "🔄 重启服务..."
  start_flux_agent_service || true

  if ! wait_flux_agent_active; then
    echo "❌ 新版本启动失败，正在回滚到旧版本..." >&2
    if [[ -f "$INSTALL_DIR/flux_agent.old" ]]; then
      stop_flux_agent_service || true
      mv -f "$INSTALL_DIR/flux_agent.old" "$INSTALL_DIR/flux_agent" || echo "❌ 恢复旧版本文件失败" >&2
      chmod +x "$INSTALL_DIR/flux_agent" || true
      start_flux_agent_service || true
      if wait_flux_agent_active; then
        echo "↩️ 已回滚到旧版本并恢复运行。" >&2
      else
        echo "❌ 回滚后服务仍未运行，请检查：" >&2
        flux_agent_service_status_hint
      fi
    fi
    return 1
  fi

  echo "✅ 更新完成，服务已重新启动。"
}

# 卸载功能
uninstall_flux_agent() {
  echo "🗑️ 开始卸载 flux_agent..."
  ensure_service_manager || return 1
  
  read -r -p "确认卸载 flux_agent 吗？此操作将删除所有相关文件 (y/N): " confirm || confirm=""
  if [[ "$confirm" != "y" && "$confirm" != "Y" ]]; then
    echo "❌ 取消卸载"
    return 0
  fi

  # 停止并禁用服务
  if flux_agent_service_exists; then
    echo "🛑 停止并禁用服务..."
    stop_flux_agent_service
    disable_flux_agent_service
  fi

  # 删除服务文件
  if [[ -f "$FLUX_AGENT_SYSTEMD_SERVICE_FILE" || -f "$FLUX_AGENT_OPENRC_SERVICE_FILE" ]]; then
    remove_flux_agent_service
    echo "🧹 删除服务文件"
  fi

  # 删除安装目录
  if [[ -d "$INSTALL_DIR" ]]; then
    rm -rf "$INSTALL_DIR"
    echo "🧹 删除安装目录: $INSTALL_DIR"
  fi

  echo "✅ 卸载完成"
}

# 操作成功才删除脚本并以 0 退出；失败时保留脚本便于重试，并把非零退出码传给调用方（面板/CI 据此判断结果）。
finish() {
  local rc="$1"
  if [[ "$rc" -eq 0 ]]; then
    delete_self
    exit 0
  fi
  echo "❌ 操作失败（退出码 $rc），脚本已保留以便排查后重试。" >&2
  exit "$rc"
}

# 主逻辑
main() {
  # 安装、更新、卸载都要写系统目录并操作服务管理器，统一要求 root
  require_root || exit 1

  # 如果提供了命令行参数，直接执行安装
  if [[ -n "$SERVER_ADDR" && -n "$SECRET" ]]; then
    local rc=0
    install_flux_agent || rc=$?
    finish "$rc"
  fi

  # 显示交互式菜单
  while true; do
    show_menu
    read -r -p "请输入选项 (1-4): " choice || { echo ""; echo "👋 退出脚本"; exit 0; }

    local rc=0
    case $choice in
      1)
        install_flux_agent || rc=$?
        finish "$rc"
        ;;
      2)
        update_flux_agent || rc=$?
        finish "$rc"
        ;;
      3)
        uninstall_flux_agent || rc=$?
        finish "$rc"
        ;;
      4)
        echo "👋 退出脚本"
        delete_self
        exit 0
        ;;
      *)
        echo "❌ 无效选项，请输入 1-4"
        echo ""
        ;;
    esac
  done
}

# 执行主函数
main
