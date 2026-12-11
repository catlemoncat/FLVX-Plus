#!/usr/bin/env bash
# FLVX Plus 一键部署脚本（Docker Compose，从源码构建）
#
#   bash deploy.sh            首次安装 / 启动（自动生成 .env 和密钥）
#   bash deploy.sh update     更新代码后重新构建并重启（数据保留）
#   bash deploy.sh status     查看运行状态
#   bash deploy.sh logs       查看日志（Ctrl+C 退出）
#   bash deploy.sh restart    重启
#   bash deploy.sh stop       停止（数据保留）
#   bash deploy.sh backup     备份数据库到 ./backups
#   bash deploy.sh restore <备份文件.tar.gz>   从备份恢复（会覆盖当前数据）
#   bash deploy.sh agent [版本号]   重新构建节点 Agent（amd64+arm64）到 ./agent，由面板自托管分发
#
# 需要：Docker 23+（含 Buildx，用于交叉编译 Agent）和 Docker Compose v2（docker compose）或 docker-compose。
set -euo pipefail

cd "$(dirname "$0")"

ENV_FILE=".env"
DATA_VOLUME="flvx_plus_data"
BACKEND_CONTAINER="flvx-plus-backend"
BACKEND_IMAGE="flvx-plus/backend:local"
AGENT_DIR="agent"

c_green() { printf '\033[32m%s\033[0m\n' "$*"; }
c_yellow() { printf '\033[33m%s\033[0m\n' "$*"; }
c_red() { printf '\033[31m%s\033[0m\n' "$*" >&2; }
die() { c_red "错误：$*"; exit 1; }

# ---------------------------------------------------------------- 环境检查

need_docker() {
  command -v docker >/dev/null 2>&1 || die "未找到 docker。安装方法：curl -fsSL https://get.docker.com | sh"
  docker info >/dev/null 2>&1 || die "无法连接 Docker（服务未启动，或当前用户没有权限；可尝试 sudo bash deploy.sh）"
  if docker compose version >/dev/null 2>&1; then
    COMPOSE=(docker compose)
  elif command -v docker-compose >/dev/null 2>&1; then
    COMPOSE=(docker-compose)
  else
    die "未找到 Docker Compose（docker compose 插件或 docker-compose）"
  fi
}

# 前端镜像的构建参数：VITE_APP_VERSION 取 .env 的 FLVX_VERSION，其次 git describe，再次 dev。
# 作为环境变量导出给 docker compose，由 docker-compose.yml 的 build.args 读取。
export_frontend_build_args() {
  local ver
  ver="$(get_env FLVX_VERSION)"
  if [ -z "$ver" ] && [ -d .git ] && command -v git >/dev/null 2>&1; then
    ver="$(git describe --tags --always 2>/dev/null || true)"
  fi
  export VITE_APP_VERSION="${ver:-dev}"
  local repo
  repo="$(get_env FLVX_GITHUB_REPO)"; repo="${repo:-catlemoncat/FLVX-Plus}"; repo="${repo#https://github.com/}"
  export VITE_GITHUB_REPO="${VITE_GITHUB_REPO:-https://github.com/$repo}"
}

compose() { export_frontend_build_args; "${COMPOSE[@]}" --env-file "$ENV_FILE" "$@"; }

# ---------------------------------------------------------------- .env 与密钥

rand_hex() {
  if command -v openssl >/dev/null 2>&1; then openssl rand -hex 32
  else head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n'; fi
}

rand_b64() {
  if command -v openssl >/dev/null 2>&1; then openssl rand -base64 32
  else head -c 32 /dev/urandom | base64 | tr -d '\n'; fi
}

get_env() {
  local key="$1"
  [ -f "$ENV_FILE" ] || return 0
  grep -E "^${key}=" "$ENV_FILE" | tail -n1 | cut -d= -f2- || true
}

# 用 awk 改写，避免 base64 里的 / + = 被 sed 误解析
set_env() {
  local key="$1" value="$2" tmp
  tmp="$(mktemp)"
  if grep -qE "^${key}=" "$ENV_FILE"; then
    awk -v k="$key" -v v="$value" 'BEGIN{FS=OFS="="} $1==k {print k "=" v; next} {print}' "$ENV_FILE" >"$tmp"
  else
    cat "$ENV_FILE" >"$tmp"
    printf '%s=%s\n' "$key" "$value" >>"$tmp"
  fi
  cat "$tmp" >"$ENV_FILE"
  rm -f "$tmp"
}

detect_ip() {
  local ip=""
  ip="$(hostname -I 2>/dev/null | awk '{print $1}')" || true
  if [ -z "$ip" ] && command -v ip >/dev/null 2>&1; then
    ip="$(ip route get 1.1.1.1 2>/dev/null | awk '{for (i=1;i<=NF;i++) if ($i=="src") {print $(i+1); exit}}')" || true
  fi
  printf '%s' "${ip:-127.0.0.1}"
}

prepare_env() {
  if [ ! -f "$ENV_FILE" ]; then
    [ -f .env.example ] || die "缺少 .env.example"
    cp .env.example "$ENV_FILE"
    chmod 600 "$ENV_FILE" 2>/dev/null || true
    c_green "已创建 $ENV_FILE"
  fi

  local generated=0
  if [ -z "$(get_env JWT_SECRET)" ]; then set_env JWT_SECRET "$(rand_hex)"; generated=1; fi
  if [ -z "$(get_env FLVX_PLUS_TOTP_KEY)" ]; then set_env FLVX_PLUS_TOTP_KEY "$(rand_b64)"; generated=1; fi
  if [ -z "$(get_env FLVX_PLUS_NOTIFICATION_KEY)" ]; then set_env FLVX_PLUS_NOTIFICATION_KEY "$(rand_b64)"; generated=1; fi
  if [ "$generated" = 1 ]; then
    c_yellow "已在 $ENV_FILE 中生成随机密钥。请妥善备份该文件，丢失 TOTP 密钥会导致两步验证失效。"
  fi

  if [ -z "$(get_env PANEL_URL)" ]; then
    local port; port="$(get_env PANEL_PORT)"; port="${port:-6366}"
    set_env PANEL_URL "http://$(detect_ip):${port}"
    c_yellow "PANEL_URL 自动设为 $(get_env PANEL_URL)；使用域名或公网 IP 访问时请在 $ENV_FILE 修改后执行 bash deploy.sh restart"
  fi
}

# ---------------------------------------------------------------- 节点 Agent 自托管产物

# 用 release/Dockerfile.agent 交叉编译 linux/amd64 + linux/arm64，产物放到 ./agent：
#   install.sh  VERSION  gost-amd64  gost-amd64.sha256  gost-arm64  gost-arm64.sha256
# 后端以只读方式挂载该目录（FLVX_PLUS_AGENT_DIR=/app/agent），在 /api/v1/public/agent/ 提供下载。
build_agent() {
  local ver="${1:-}" tmp arch
  if [ -z "$ver" ]; then
    ver="$(get_env FLVX_VERSION)"; ver="${ver:-plus-local}"
    ver="${ver}-$(date -u +%Y%m%d%H%M%S)"
  fi
  printf '%s' "$ver" | grep -Eq '^[a-z0-9][a-z0-9._-]{0,63}$' || die "Agent 版本号只能包含小写字母、数字、. _ -（当前：$ver）"
  docker buildx version >/dev/null 2>&1 || die "构建 Agent 需要 Docker Buildx（Docker 23+ 自带；旧版本请安装 docker-buildx-plugin）。如暂不需要面板分发 Agent，可在 $ENV_FILE 设置 FLVX_PLUS_AGENT_DIR= 退回上游分发"
  [ -f release/Dockerfile.agent ] || die "缺少 release/Dockerfile.agent"
  [ -f install.sh ] || die "缺少 install.sh"
  mkdir -p "$AGENT_DIR"
  tmp="$(mktemp -d "./.agent.tmp.XXXXXX")"
  for arch in amd64 arm64; do
    c_green "构建 Agent linux/$arch ..."
    if ! docker build --platform "linux/$arch" --build-arg "AGENT_VERSION=$ver" -f release/Dockerfile.agent --output "type=local,dest=$tmp" go-gost; then
      rm -rf "$tmp"; die "Agent linux/$arch 构建失败"
    fi
    [ -s "$tmp/gost-$arch" ] || { rm -rf "$tmp"; die "Agent 产物 gost-$arch 缺失"; }
    (cd "$tmp" && sha256sum "gost-$arch" > "gost-$arch.sha256")
  done
  cp install.sh "$tmp/install.sh"; printf '%s\n' "$ver" > "$tmp/VERSION"
  chmod 755 "$tmp"/gost-amd64 "$tmp"/gost-arm64 "$tmp/install.sh"; chmod 644 "$tmp"/*.sha256 "$tmp/VERSION"
  # 先换校验值，再换二进制，VERSION 最后替换；目录本身保持不动（bind mount 跟随 inode）。
  # 两个文件无法原子替换：换文件的一瞬间 .sha256 与二进制可能短暂不配对，此时下发的升级/安装
  # 会校验失败并中止（不会装上错误文件），重试即可；VERSION 最后替换保证新版本号出现时产物已就位。
  local f
  for f in "$tmp"/gost-*.sha256 "$tmp"/gost-amd64 "$tmp"/gost-arm64 "$tmp/install.sh" "$tmp/VERSION"; do mv -f "$f" "$AGENT_DIR/$(basename "$f")"; done
  rmdir "$tmp"
  c_green "Agent $ver 已发布到 ./$AGENT_DIR，运行中的面板无需重启即可分发"
}

# install/update 时自动构建；失败只告警，不阻塞面板启动
ensure_agent() {
  if [ "$(get_env FLVX_PLUS_AGENT_DIR)" = "" ] && grep -qE '^FLVX_PLUS_AGENT_DIR=' "$ENV_FILE"; then
    c_yellow "FLVX_PLUS_AGENT_DIR 为空：节点将从 GitHub Releases（$(get_env FLVX_GITHUB_REPO)）下载 Agent，面板会直连 github.com 取校验值"
    return 0
  fi
  # 低内存服务器：Agent 在开发机交叉编译后随代码一起上传到 ./agent，不在服务器上构建
  if [ "$(get_env FLVX_PLUS_AGENT_PREBUILT)" = "1" ] && [ -z "${1:-}" ]; then
    if [ -s "$AGENT_DIR/VERSION" ] && [ -s "$AGENT_DIR/gost-amd64" ] && [ -s "$AGENT_DIR/gost-amd64.sha256" ] && [ -s "$AGENT_DIR/install.sh" ]; then
      c_green "使用预编译的 Agent 产物 ./$AGENT_DIR（版本 $(tr -d '\r\n' <"$AGENT_DIR/VERSION")），跳过服务器端构建"
      if [ ! -s "$AGENT_DIR/gost-arm64" ] || [ ! -s "$AGENT_DIR/gost-arm64.sha256" ]; then
        c_yellow "./$AGENT_DIR 缺少 gost-arm64 / gost-arm64.sha256：arm64 节点将无法安装或升级"
      fi
    else
      c_yellow "FLVX_PLUS_AGENT_PREBUILT=1 但 ./$AGENT_DIR 缺少产物（需要 VERSION、install.sh、gost-amd64、gost-amd64.sha256）：面板的「安装节点」会报错，直到补齐产物或执行 bash deploy.sh agent"
    fi
    return 0
  fi
  # 子 shell：build_agent 内部的 die/exit 只结束子 shell，不中断面板部署
  if ( build_agent "${1:-}" ); then return 0; fi
  c_yellow "Agent 产物构建失败：面板的「安装节点 / 升级节点」会报错，直到执行 bash deploy.sh agent 成功，或在 $ENV_FILE 设置 FLVX_PLUS_AGENT_DIR= 退回 GitHub Releases 分发"
  return 0
}

# ---------------------------------------------------------------- 动作

wait_healthy() {
  printf '等待后端就绪'
  local status
  for _ in $(seq 1 60); do
    status="$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$BACKEND_CONTAINER" 2>/dev/null || echo missing)"
    case "$status" in
      healthy) echo; c_green "后端已就绪"; return 0 ;;
      unhealthy|exited|dead) echo; c_red "后端状态：$status"; compose logs --tail 50 backend; return 1 ;;
    esac
    printf '.'; sleep 3
  done
  echo; c_red "等待超时，请执行 bash deploy.sh logs 查看原因"; return 1
}

show_access() {
  local url port backend_port
  url="$(get_env PANEL_URL)"; port="$(get_env PANEL_PORT)"; backend_port="$(get_env BACKEND_PORT)"
  echo
  c_green "================ FLVX Plus 已启动 ================"
  echo "  面板地址：${url:-http://服务器IP:${port:-6366}}"
  echo "  默认账号：admin_user   默认密码：admin_user（首次登录后请立即修改）"
  echo "  查看状态：bash deploy.sh status    查看日志：bash deploy.sh logs"
  echo "  备份数据：bash deploy.sh backup    更新版本：bash deploy.sh update"
  echo "  节点 Agent 由面板分发（./agent）：重新构建 bash deploy.sh agent"
  echo "  防火墙需放行面板端口 ${port:-6366}，以及节点连接用的后端端口 ${backend_port:-6365}"
  c_green "=================================================="
}

cmd_install() {
  need_docker
  prepare_env
  c_green "构建镜像（首次需要几分钟）..."
  compose build
  mkdir -p "$AGENT_DIR"
  compose up -d
  wait_healthy
  ensure_agent
  show_access
}

cmd_update() {
  need_docker
  prepare_env
  if [ -d .git ] && command -v git >/dev/null 2>&1; then
    c_green "拉取最新代码..."
    git pull --ff-only || c_yellow "git pull 失败，继续使用当前代码构建"
  fi
  c_green "更新前自动备份..."
  cmd_backup_inner || c_yellow "备份失败（可能是首次部署），继续更新"
  compose build --pull
  mkdir -p "$AGENT_DIR"
  compose up -d
  wait_healthy
  ensure_agent
  docker image prune -f >/dev/null 2>&1 || true
  show_access
}

cmd_backup_inner() {
  docker volume inspect "$DATA_VOLUME" >/dev/null 2>&1 || return 1
  docker image inspect "$BACKEND_IMAGE" >/dev/null 2>&1 || return 1
  mkdir -p backups
  local name was_running=0
  name="flvx-data-$(date +%Y%m%d-%H%M%S).tar.gz"
  if [ "$(docker inspect -f '{{.State.Running}}' "$BACKEND_CONTAINER" 2>/dev/null || echo false)" = "true" ]; then
    was_running=1
    compose stop backend >/dev/null
  fi
  # 停掉后端再打包，保证 SQLite 文件一致
  docker run --rm -v "$DATA_VOLUME":/data:ro -v "$PWD/backups":/backup --entrypoint tar \
    "$BACKEND_IMAGE" czf "/backup/$name" -C /data . || { [ "$was_running" = 1 ] && compose start backend >/dev/null; return 1; }
  if [ "$was_running" = 1 ]; then compose start backend >/dev/null; fi
  c_green "已备份到 backups/$name"
}

cmd_backup() {
  need_docker
  [ -f "$ENV_FILE" ] || die "还没有部署过（缺少 $ENV_FILE）"
  cmd_backup_inner || die "备份失败：数据卷或镜像不存在"
}

cmd_restore() {
  local file="${1:-}"
  [ -n "$file" ] && [ -f "$file" ] || die "用法：bash deploy.sh restore backups/flvx-data-xxxx.tar.gz"
  need_docker
  [ -f "$ENV_FILE" ] || die "缺少 $ENV_FILE（恢复需要原来的密钥文件）"
  docker image inspect "$BACKEND_IMAGE" >/dev/null 2>&1 || die "后端镜像不存在，请先执行 bash deploy.sh"
  local dir file_name
  dir="$(cd "$(dirname "$file")" && pwd)"; file_name="$(basename "$file")"
  # 先验证压缩包完整且确实是面板数据，再碰现有数据
  docker run --rm --network none -v "$dir":/backup:ro --entrypoint sh "$BACKEND_IMAGE" \
    -c "tar tzf /backup/$file_name | grep -qx './gost.db'" \
    || die "备份文件无效或不完整（应包含 gost.db）：$file"
  c_yellow "将用 $file 覆盖当前数据（会先自动备份当前数据到 ./backups）。10 秒内按 Ctrl+C 取消..."
  sleep 10
  cmd_backup_inner || c_yellow "当前数据备份失败（可能是首次部署），继续恢复"
  compose stop backend >/dev/null 2>&1 || true
  docker volume create "$DATA_VOLUME" >/dev/null
  # 第一步：只解压到临时目录并检查，失败时现有数据完全不动
  docker run --rm --network none -v "$DATA_VOLUME":/data -v "$dir":/backup:ro --entrypoint sh "$BACKEND_IMAGE" \
    -ec "rm -rf /data/.restore && mkdir /data/.restore && tar xzf /backup/$file_name -C /data/.restore && test -s /data/.restore/gost.db" \
    || { compose up -d >/dev/null 2>&1 || true; die "备份解压失败，现有数据未改动（已重新启动面板）"; }
  # 第二步：清空旧数据并搬入新数据。用 find … -exec mv 逐个移动（busybox 兼容），没有隐藏文件时也不会报错；
  # 走到这一步后旧数据已被删除，若失败只能从 ./backups 里刚生成的备份恢复。
  docker run --rm --network none -v "$DATA_VOLUME":/data --entrypoint sh "$BACKEND_IMAGE" \
    -ec "find /data -mindepth 1 -maxdepth 1 ! -name .restore -exec rm -rf {} + \
      && find /data/.restore -mindepth 1 -maxdepth 1 -exec mv {} /data/ \; \
      && rmdir /data/.restore" \
    || { compose up -d >/dev/null 2>&1 || true; die "恢复中途失败：旧数据已被清除，请用 ./backups 中更新前自动生成的备份重新执行 restore"; }
  compose up -d
  wait_healthy
  c_green "恢复完成"
}

case "${1:-install}" in
  install|start|up) cmd_install ;;
  update|upgrade) cmd_update ;;
  status|ps) need_docker; compose ps ;;
  logs) need_docker; compose logs -f --tail 200 ;;
  restart) need_docker; prepare_env; compose up -d --force-recreate; wait_healthy; show_access ;;
  stop|down) need_docker; compose down; c_green "已停止（数据卷 $DATA_VOLUME 保留）" ;;
  backup) cmd_backup ;;
  restore) cmd_restore "${2:-}" ;;
  agent) need_docker; [ -f "$ENV_FILE" ] || die "还没有部署过（缺少 $ENV_FILE）"; build_agent "${2:-}" ;;
  -h|--help|help) sed -n '2,14p' "$0" | sed 's/^# \{0,1\}//' ;;
  *) die "未知命令：$1（bash deploy.sh help 查看用法）" ;;
esac
