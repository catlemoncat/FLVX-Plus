#!/usr/bin/env bash
# FLVX Plus 面板一键安装脚本（Docker Compose，从本仓库源码构建）
#
#   curl -fsSL https://raw.githubusercontent.com/catlemoncat/FLVX-Plus/main/panel_install.sh -o panel_install.sh
#   bash panel_install.sh            交互式菜单：安装 / 更新 / 状态 / 日志 / 备份 / 卸载
#   bash panel_install.sh install    直接安装（无交互）
#   bash panel_install.sh update     拉取最新代码并重建
#
# 可用环境变量：
#   FLVX_REPO       仓库地址，默认 https://github.com/catlemoncat/FLVX-Plus.git
#   FLVX_BRANCH     分支或标签，默认 main
#   FLVX_DIR        安装目录，默认 /opt/flvx-plus
#   PROXY_URL       自己的 GitHub 加速前缀（例如 https://mirror.example.com），默认直连
#   LOW_MEMORY=1    低内存模式：使用随仓库发布的预编译前端/Agent（见 DEPLOY.md「低内存服务器」）
#
# 脚本只做三件事：确保 Docker 可用、把源码放到 FLVX_DIR、调用仓库自带的 deploy.sh。
# 面板启动后节点安装脚本与 Agent 二进制由面板自托管分发，不依赖 GitHub 或第三方镜像。
set -euo pipefail

FLVX_REPO="${FLVX_REPO:-https://github.com/catlemoncat/FLVX-Plus.git}"
FLVX_BRANCH="${FLVX_BRANCH:-main}"
FLVX_DIR="${FLVX_DIR:-/opt/flvx-plus}"
PROXY_URL="${PROXY_URL:-}"
LOW_MEMORY="${LOW_MEMORY:-}"

c_green() { printf '\033[32m%s\033[0m\n' "$*"; }
c_yellow() { printf '\033[33m%s\033[0m\n' "$*"; }
c_red() { printf '\033[31m%s\033[0m\n' "$*" >&2; }
die() { c_red "错误：$*"; exit 1; }

# 前缀式加速：<proxy>/https://github.com/...；未设置 PROXY_URL 时原样返回（默认直连）
maybe_proxy_url() {
  local url="$1" proxy="${PROXY_URL:-}"
  if [[ -z "$proxy" ]]; then
    echo "$url"
    return
  fi
  if [[ "$proxy" != http://* && "$proxy" != https://* ]]; then
    proxy="https://$proxy"
  fi
  echo "${proxy%/}/${url}"
}

need_root() {
  if [[ "$(id -u)" -ne 0 ]]; then
    if command -v sudo >/dev/null 2>&1; then
      SUDO="sudo"
    else
      die "请以 root 运行（或安装 sudo）"
    fi
  else
    SUDO=""
  fi
}

install_pkg() {
  # $@ = 包名；按发行版选择包管理器
  if command -v apt-get >/dev/null 2>&1; then
    $SUDO apt-get update -y >/dev/null && $SUDO apt-get install -y "$@"
  elif command -v dnf >/dev/null 2>&1; then
    $SUDO dnf install -y "$@"
  elif command -v yum >/dev/null 2>&1; then
    $SUDO yum install -y "$@"
  elif command -v apk >/dev/null 2>&1; then
    $SUDO apk add --no-cache "$@"
  elif command -v pacman >/dev/null 2>&1; then
    $SUDO pacman -Sy --noconfirm "$@"
  else
    die "无法识别包管理器，请手动安装：$*"
  fi
}

ensure_tools() {
  local missing=()
  command -v git >/dev/null 2>&1 || missing+=(git)
  command -v curl >/dev/null 2>&1 || missing+=(curl)
  if (( ${#missing[@]} )); then
    c_yellow "安装缺少的工具：${missing[*]}"
    install_pkg "${missing[@]}"
  fi
}

ensure_docker() {
  if ! command -v docker >/dev/null 2>&1; then
    c_yellow "未检测到 Docker，正在通过官方脚本安装（get.docker.com）..."
    curl -fsSL "$(maybe_proxy_url https://get.docker.com)" -o /tmp/get-docker.sh || curl -fsSL https://get.docker.com -o /tmp/get-docker.sh
    $SUDO sh /tmp/get-docker.sh
    rm -f /tmp/get-docker.sh
  fi
  if ! $SUDO docker info >/dev/null 2>&1; then
    c_yellow "启动 Docker 服务..."
    if command -v systemctl >/dev/null 2>&1; then
      $SUDO systemctl enable --now docker || true
    elif command -v service >/dev/null 2>&1; then
      $SUDO service docker start || true
    elif command -v rc-service >/dev/null 2>&1; then
      $SUDO rc-update add docker default >/dev/null 2>&1 || true
      $SUDO rc-service docker start || true
    fi
    sleep 3
    $SUDO docker info >/dev/null 2>&1 || die "Docker 未能启动，请检查 docker 服务状态"
  fi
  if ! $SUDO docker compose version >/dev/null 2>&1 && ! command -v docker-compose >/dev/null 2>&1; then
    c_yellow "安装 Docker Compose 插件..."
    install_pkg docker-compose-plugin || install_pkg docker-compose || die "无法安装 Docker Compose"
  fi
  c_green "Docker 就绪：$($SUDO docker --version)"
}

fetch_source() {
  local repo
  repo="$(maybe_proxy_url "$FLVX_REPO")"
  if [[ -d "$FLVX_DIR/.git" ]]; then
    c_green "更新源码 $FLVX_DIR ..."
    (cd "$FLVX_DIR" && $SUDO git fetch --depth 1 origin "$FLVX_BRANCH" && $SUDO git checkout -q FETCH_HEAD -B "$FLVX_BRANCH") \
      || c_yellow "git 更新失败，继续使用现有代码"
  elif [[ -e "$FLVX_DIR" ]] && [[ -n "$(ls -A "$FLVX_DIR" 2>/dev/null)" ]]; then
    die "$FLVX_DIR 已存在且不是本项目的 git 仓库，请清空或通过 FLVX_DIR 指定其他目录"
  else
    c_green "下载源码到 $FLVX_DIR ..."
    $SUDO git clone --depth 1 --branch "$FLVX_BRANCH" "$repo" "$FLVX_DIR"
  fi
  [[ -f "$FLVX_DIR/deploy.sh" ]] || die "源码不完整：缺少 deploy.sh"
}

apply_low_memory() {
  [[ "$LOW_MEMORY" == "1" ]] || return 0
  local env="$FLVX_DIR/.env"
  [[ -f "$env" ]] || $SUDO cp "$FLVX_DIR/.env.example" "$env"
  grep -q '^FLVX_FRONTEND_DOCKERFILE=' "$env" || echo 'FLVX_FRONTEND_DOCKERFILE=Dockerfile.prebuilt' | $SUDO tee -a "$env" >/dev/null
  grep -q '^FLVX_PLUS_AGENT_PREBUILT=' "$env" || echo 'FLVX_PLUS_AGENT_PREBUILT=1' | $SUDO tee -a "$env" >/dev/null
  c_yellow "低内存模式：需要 vite-frontend/dist 与 ./agent 预编译产物已放入 $FLVX_DIR（见 DEPLOY.md）"
}

run_deploy() { (cd "$FLVX_DIR" && $SUDO env PROXY_URL="$PROXY_URL" bash deploy.sh "$@"); }

cmd_install() {
  need_root; ensure_tools; ensure_docker; fetch_source; apply_low_memory
  run_deploy install
}

cmd_update() {
  need_root; ensure_tools; ensure_docker
  [[ -d "$FLVX_DIR" ]] || die "未找到安装目录 $FLVX_DIR，请先安装"
  fetch_source; apply_low_memory
  run_deploy update
}

cmd_uninstall() {
  need_root
  [[ -d "$FLVX_DIR" ]] || die "未找到安装目录 $FLVX_DIR"
  c_yellow "将停止并删除容器。数据卷 flvx_plus_data 和 $FLVX_DIR（含 .env 密钥与备份）会保留。"
  read -r -p "确认卸载? (y/N): " ans || ans=""
  [[ "$ans" =~ ^[Yy]$ ]] || { echo "已取消"; return 0; }
  run_deploy stop
  c_green "已卸载。彻底删除数据：docker volume rm flvx_plus_data && rm -rf $FLVX_DIR"
}

show_menu() {
  echo "==============================================="
  echo "        FLVX Plus 面板一键部署"
  echo "  仓库：$FLVX_REPO ($FLVX_BRANCH)"
  echo "  目录：$FLVX_DIR"
  echo "==============================================="
  echo "1. 安装（或重新部署）"
  echo "2. 更新到最新代码"
  echo "3. 查看状态"
  echo "4. 查看日志"
  echo "5. 备份数据库"
  echo "6. 卸载（保留数据）"
  echo "0. 退出"
  echo "==============================================="
}

main_menu() {
  local choice
  while true; do
    show_menu
    read -r -p "请选择 (0-6): " choice || exit 0
    case "$choice" in
      1) cmd_install; exit 0 ;;
      2) cmd_update; exit 0 ;;
      3) need_root; run_deploy status; exit 0 ;;
      4) need_root; run_deploy logs; exit 0 ;;
      5) need_root; run_deploy backup; exit 0 ;;
      6) cmd_uninstall; exit 0 ;;
      0) exit 0 ;;
      *) echo "无效选项"; echo ;;
    esac
  done
}

# 执行主函数
case "${1:-}" in
  install) cmd_install ;;
  update|upgrade) cmd_update ;;
  status) need_root; run_deploy status ;;
  logs) need_root; run_deploy logs ;;
  backup) need_root; run_deploy backup ;;
  uninstall) cmd_uninstall ;;
  -h|--help|help) sed -n '2,17p' "$0" | sed 's/^# \{0,1\}//' ;;
  "") main_menu ;;
  *) die "未知命令：$1（bash panel_install.sh help 查看用法）" ;;
esac
