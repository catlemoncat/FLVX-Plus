# FLVX Plus 部署与上传指南

本仓库自带「从源码构建」的 Docker 一键部署：`docker-compose.yml` + `deploy.sh`。
面板数据（SQLite）存放在 Docker 卷 `flvx_plus_data` 中，重建、更新容器都不会丢失。

## 一、服务器要求

- Linux x86_64 / arm64，1 核 1 GB 内存以上（首次构建前端时内存建议 ≥ 2 GB，或先加 swap）
- Docker **23+**（自带 Buildx，`deploy.sh` 用它交叉编译 amd64 / arm64 的节点 Agent；Docker 20.10 也可以，但需另装 `docker-buildx-plugin`），以及 Docker Compose v2（`docker compose`）或 `docker-compose`
  - 没有 Docker 时：`curl -fsSL https://get.docker.com | sh`
- 能访问 Docker Hub（构建时会拉取 `golang`、`node`、`nginx`、`debian` 基础镜像）以及 Go / npm 依赖源

## 二、一键部署

最省事的方式（自动装 Docker、克隆源码到 `/opt/flvx-plus`、执行 `deploy.sh`）：

```bash
curl -fsSL https://raw.githubusercontent.com/catlemoncat/FLVX-Plus/main/panel_install.sh -o panel_install.sh && bash panel_install.sh
```

可用环境变量：`FLVX_DIR`（安装目录）、`FLVX_BRANCH`（分支 / 标签）、`PROXY_URL`（自己的 GitHub 加速前缀，默认直连；只用于 `git clone` 本仓库并写入 `.env` 的 `FLVX_GITHUB_PROXY_URL` / `FLVX_GITHUB_PROXY_ENABLED`，不加速 Docker Hub、Go 模块或 npm）、`LOW_MEMORY=1`（低内存模式，见七点五）。再次运行脚本可进入菜单：安装 / 更新 / 状态 / 日志 / 备份 / 卸载。更新时 `git fetch` 失败会直接中止，不会用旧代码重建。

或者手动：

```bash
git clone https://github.com/catlemoncat/FLVX-Plus.git flvx-plus
cd flvx-plus
bash deploy.sh
```

`deploy.sh` 会：

1. 检查 Docker 与 Compose；
2. 第一次运行时把 `.env.example` 复制为 `.env`，并生成 `JWT_SECRET`、`FLVX_PLUS_TOTP_KEY`、`FLVX_PLUS_NOTIFICATION_KEY` 三个随机密钥（已有的不会覆盖）；
3. 自动填入 `PANEL_URL=http://本机IP:6366`；
4. 构建前后端镜像、启动容器，等待后端健康检查通过；
5. 打印访问地址。

默认账号 / 密码：`admin_user` / `admin_user`，**首次登录后立即修改**。

登录后可以：

- 在「系统设置 → 品牌设置」改站点名称、上传导航 Logo 和浏览器标签图标（登录页同步显示）；
- 点顶栏「外观」切换 浅色 / 经典 / 深色 / 跟随系统。

防火墙 / 云安全组需要放行：

| 端口 | 用途 |
|------|------|
| 6366 | 面板网页（`PANEL_PORT`） |
| 6365 | 后端 API，节点 agent 连接用（`BACKEND_PORT`）；只在本机反代时可设 `BACKEND_BIND=127.0.0.1` |

## 三、常用命令

```bash
bash deploy.sh status     # 运行状态
bash deploy.sh logs       # 实时日志（Ctrl+C 退出）
bash deploy.sh restart    # 修改 .env 后重启生效
bash deploy.sh update     # git pull + 自动备份 + 重新构建 + 重启（数据保留）
bash deploy.sh backup     # 备份数据库到 ./backups/flvx-data-时间.tar.gz
bash deploy.sh restore backups/flvx-data-xxxx.tar.gz   # 从备份恢复（覆盖当前数据）
bash deploy.sh stop       # 停止（数据保留）
```

不想用脚本也可以手动：

```bash
cp .env.example .env      # 填好 JWT_SECRET 等密钥
docker compose up -d --build
```

## 四、配置说明（`.env`）

| 变量 | 说明 |
|------|------|
| `PANEL_PORT` / `PANEL_BIND` | 面板网页端口和监听地址 |
| `BACKEND_PORT` / `BACKEND_BIND` | 后端端口和监听地址 |
| `PANEL_URL` | 面板实际访问地址。使用通行密钥（Passkey）登录时必须与浏览器地址栏完全一致，例如 `https://panel.example.com` |
| `JWT_SECRET` | 登录令牌签名密钥，更换后所有人需重新登录 |
| `FLVX_PLUS_TOTP_KEY` | 两步验证加密密钥，**更换会导致已绑定的两步验证和恢复码失效** |
| `FLVX_PLUS_NOTIFICATION_KEY` | 通知配置加密密钥；设置后也加密 nftables 节点的 SSH 密码 / 私钥 / 口令（已有明文继续可用）。**更换或删除后这些节点会不可达，直到重新保存其 SSH 配置** |
| `DB_TYPE` / `DATABASE_URL` | 默认 SQLite；使用外部 PostgreSQL 时设 `DB_TYPE=postgres` 并填写连接串 |
| `FLVX_VERSION` | 可选。后端上报的版本号与前端页面显示的版本（前端构建参数 `VITE_APP_VERSION`）；留空时 `deploy.sh` 取 `git describe --tags --always`，没有 git 则为 `dev` |
| 其他 `FLVX_PLUS_*` | Telegram 通知、DNS 发布、DNS 健康检查等可选功能，留空即关闭 |

**`.env` 里有密钥，请单独备份，不要上传到 GitHub**（已在 `.gitignore` 中排除）。

## 五、HTTPS / 域名（可选）

推荐在宿主机用 Nginx / Caddy 反向代理到 `127.0.0.1:6366`，并把 `.env` 中的 `PANEL_BIND` 改为 `127.0.0.1`、`PANEL_URL` 改为 `https://你的域名`，然后 `bash deploy.sh restart`。

Caddy 示例：

```
panel.example.com {
    reverse_proxy 127.0.0.1:6366
}
```

Nginx 需要额外允许 WebSocket（`/system-info`）：

```nginx
location / {
    proxy_pass http://127.0.0.1:6366;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
}
```

## 六、节点（agent）

节点安装命令由面板「节点管理 → 安装」生成：面板自托管 `install.sh` 与 Agent 二进制（`bash deploy.sh` 安装/更新时自动构建到 `./agent`，也可手动 `bash deploy.sh agent`），节点从面板下载并强制校验 SHA256，不再依赖上游 GitHub 或第三方加速代理。节点上线后即可在「节点管理」和「链路画布」中看到。

两个容易踩坑的前提：

- **面板与节点的时钟必须大致同步（误差 5 分钟以内）。** 面板下发给节点的每条命令都带时间戳并做防重放校验，时钟偏差超过 5 分钟时节点会拒绝执行，表现为"节点在线但下发配置一直失败"。请在面板服务器和每台节点上启用 NTP（Ubuntu/Debian：`timedatectl set-ntp true`；检查：`timedatectl` 看到 `System clock synchronized: yes`）。
- **面板经反向代理 / 域名访问时建议填写 `FLVX_PLUS_AGENT_BASE_URL`。** 未填写时按「网站配置 → 面板地址」推导：地址写成 `https://panel.example.com`（或端口为 443）用 https，其余用 http。经 Cloudflare、Nginx 等反代到别的端口，或内外网地址不同的部署，请在 `.env` 写明节点实际能访问到的地址（例如 `FLVX_PLUS_AGENT_BASE_URL=https://panel.example.com`），然后 `bash deploy.sh update`。

节点升级时 Agent 会先检查自己能否写入安装目录、是否运行在 systemd / OpenRC 之下，再开始下载；下载有 15 分钟与 512 MB 上限，校验通过后才替换，新版本 3 秒内没进入运行状态会自动换回旧版本。

`install.sh` 本身必须以 root 运行，只支持 x86_64 / aarch64（其他架构直接报错而不是装错文件）；它在替换前备份旧二进制、`config.json` 与服务文件，新服务起不来就整体恢复并以非零退出码结束，脚本文件保留以便重试。systemd 下 Agent 日志进 journal（`journalctl -u flux_agent`），Alpine/OpenRC 下由 `supervise-daemon` 守护并自动重启，日志在 `/var/log/flux_agent.log`。

## 七、GitHub 发布源与加速

节点默认完全由面板分发，不访问 GitHub。`.env` 中与 GitHub 相关的三项只在「`FLVX_PLUS_AGENT_DIR` 留空改用 GitHub Releases 分发 Agent」或「面板一键升级」时生效：

| 变量 | 说明 |
|------|------|
| `FLVX_GITHUB_REPO` | 发布源仓库，默认 `catlemoncat/FLVX-Plus`。校验值（`gost-<arch>.sha256`、`docker-compose-v4/v6.yml.sha256`）始终直接从 github.com 取，取不到即拒绝升级 |
| `FLVX_GITHUB_PROXY_URL` | 自己部署的前缀式加速代理，如 `https://mirror.example.com`（下载地址变为 `<代理>/https://github.com/...`）。gh-proxy 一类实现只放行 `github.com/<仓库>/releases|archive|blob|raw` 与 `raw.githubusercontent.com`，`api.github.com` 请求永远直连 |
| `FLVX_GITHUB_PROXY_ENABLED` | 默认 `false`。也可在面板「系统设置 → GitHub 加速」里改，面板设置优先 |

发布新版本：推送 `v*` 标签，`.github/workflows/release.yml` 先校验版本号并运行全部测试，再构建 Agent、安装脚本、Compose 文件及每个文件的 `.sha256`，发布 Release（带 `-` 后缀的版本标记为预发布，不更新 `:latest` 镜像），同时推送 `ghcr.io/catlemoncat/flvx-plus-backend|frontend` 镜像。

项目以 GPL-3.0 发布，沿用上游的 `LICENSE-APACHE` / `go-gost/LICENSE`（MIT）/ `NOTICE`，再分发时请保留。`.gitignore` 已排除 `.env`、`*.db`、`backups/`、`agent/`、`node_modules/`、`dist/`，提交前 `git status` 核对一遍即可。

## 七点二、发布镜像版 Compose（`docker-compose-v4.yml` / `docker-compose-v6.yml`）

这两个文件随每个 GitHub Release 发布（并附 `.sha256`），直接使用 `ghcr.io/catlemoncat/flvx-plus-*` 镜像而不在本机构建，也是面板内「系统设置 → 系统升级」（自升级）所使用的部署形态：自升级会从 github.com 下载目标版本的 compose 文件与 `.sha256` 校验后替换本地 `docker-compose.yml`，再 `docker compose up -d`。`-v6` 版本额外启用容器网络的 IPv6。

```bash
mkdir -p /opt/flvx-plus && cd /opt/flvx-plus
curl -fsSLO https://github.com/catlemoncat/FLVX-Plus/releases/latest/download/docker-compose-v4.yml
curl -fsSLO https://github.com/catlemoncat/FLVX-Plus/releases/latest/download/docker-compose-v4.yml.sha256
sha256sum -c docker-compose-v4.yml.sha256 && mv docker-compose-v4.yml docker-compose.yml
cat > .env <<EOF
JWT_SECRET=$(openssl rand -hex 32)
FLVX_PLUS_TOTP_KEY=$(openssl rand -base64 32)
FLVX_PLUS_NOTIFICATION_KEY=$(openssl rand -base64 32)
POSTGRES_PASSWORD=$(openssl rand -hex 16)
EOF
chmod 600 .env
docker compose up -d
```

`.env` 说明：

| 变量 | 说明 |
|------|------|
| `JWT_SECRET` | **必填**，缺失时 compose 直接报错 |
| `POSTGRES_PASSWORD` | **必填**（没有默认密码）。只用 SQLite 时也要给自带的 `postgres` 服务一个随机值，或改用 `docker compose up -d backend frontend` 不启动它 |
| `BACKEND_PORT` / `FRONTEND_PORT` | 默认 `6365` / `6366`，与源码构建版一致 |
| `FLUX_VERSION` | 镜像标签，默认 `latest`；自升级会改写它 |
| `FLVX_PLUS_TOTP_KEY` / `FLVX_PLUS_NOTIFICATION_KEY` | 两步验证 / 通知配置的加密密钥，同第四节 |
| `FLVX_GITHUB_REPO` / `FLVX_GITHUB_PROXY_URL` / `FLVX_GITHUB_PROXY_ENABLED` | 同第七节 |
| `PANEL_RUN_AS_ROOT` | 默认 `0`，见下 |

**docker.sock 与 root 的权衡。** 面板自升级需要在容器里操作宿主机 Docker，因此 compose 文件把 `/var/run/docker.sock` 挂进后端容器。镜像启动后默认会降权为非 root 用户 `paneld`，此时它**无法**使用这个 socket：面板的「系统升级」页面会提示不可用（原因里有 docker socket 相关字样），其余功能不受影响，这是安全默认值。要启用自升级，在 `.env` 设置 `PANEL_RUN_AS_ROOT=1` 并 `docker compose up -d --force-recreate`——这意味着后端进程以 root 运行且持有 docker.sock，任何能控制该进程的人都等同于拿到宿主机 root；只在信任全部面板管理员、且确实需要在网页里一键升级时开启。完全不想暴露 socket 时删掉那一行挂载即可，之后升级改为手动 `docker compose pull && docker compose up -d`。

自升级在替换前会比较当前 compose 与新 compose，除镜像标签和 `FLUX_VERSION` 外任何差异（环境变量、挂载、端口）都会被拒绝并要求手动升级；因此从旧版 compose 文件（没有上述新变量）升级到本版本时，需要手动替换一次 compose 文件并补齐 `.env`，之后的版本才能在面板内升级。

## 七点五、低内存服务器（1 核 / 512 MB 及以下）

这类机器上 `pnpm run build` 会因 Node 内存不足被杀（日志里是 `JavaScript heap out of memory`，退出码 134/137），交叉编译 Agent 也极慢。做法是在自己的电脑上编译，服务器只负责打包和运行：

1. 开发机上编译前端和 Agent（需要 Node 22+/pnpm 和 Go 1.26.10+）：

   ```bash
   (cd vite-frontend && pnpm install && pnpm run build)          # 生成 vite-frontend/dist
   mkdir -p agent && VER=plus-local-$(date -u +%Y%m%d%H%M%S)
   (cd go-gost && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w -X main.version=$VER" -o ../agent/gost-amd64 .)
   (cd go-gost && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w -X main.version=$VER" -o ../agent/gost-arm64 .)
   (cd agent && sha256sum gost-amd64 > gost-amd64.sha256 && sha256sum gost-arm64 > gost-arm64.sha256)
   cp install.sh agent/ && printf '%s\n' "$VER" > agent/VERSION
   ```

   Windows 上用 PowerShell 设置 `$env:GOOS` / `$env:GOARCH` 后执行同样的 `go build`，校验文件用 `Get-FileHash` 生成（格式与 `sha256sum` 相同：`<小写哈希>  gost-amd64`）。

2. 把整个仓库连同 `vite-frontend/dist/` 和 `agent/` 上传到服务器（`node_modules/` 不用传）。

3. 服务器上先执行一次 `bash deploy.sh`，它会生成 `.env`；然后在 `.env` 里加上：

   ```dotenv
   FLVX_FRONTEND_DOCKERFILE=Dockerfile.prebuilt
   FLVX_PLUS_AGENT_PREBUILT=1
   ```

   再执行 `bash deploy.sh`（或 `bash deploy.sh update`）。前端镜像只是把 `dist/` 放进 nginx，几秒就好；Agent 直接用 `./agent` 里的现成文件。后端镜像仍在服务器上编译，1 核机器大约需要 30–60 分钟，建议先确认有 2 GB 以上 swap。

以后每次更新代码，在开发机重新执行第 1 步，再上传，再 `bash deploy.sh update`。

## 八、常见问题

- **构建时报 `pnpm install --frozen-lockfile` 失败**：修改过 `vite-frontend/package.json` 后需要在本地运行 `pnpm install` 更新 `pnpm-lock.yaml` 再提交。
- **前端构建被杀（exit 134 / 137，`JavaScript heap out of memory`）**：内存不足。加 2 GB swap 后重试；1 核 512 MB 的机器请按「七点五、低内存服务器」在开发机编译。
- **`$'\r': command not found`**：脚本被转成了 Windows 换行。仓库的 `.gitattributes` 已强制 `.sh` 使用 LF，重新 `git clone` 即可；或执行 `sed -i 's/\r$//' deploy.sh`。
- **面板里「检查更新 / 一键升级」提示由部署脚本管理**：这是有意的，防止上游镜像覆盖本版本；请用 `bash deploy.sh update` 更新。
- **节点显示在线，但新增/修改转发一直失败，节点日志出现"时间戳超出允许范围"或"重放"字样**：面板与节点时钟相差超过 5 分钟，请按「六、节点」启用 NTP。
- **节点安装/升级命令里的面板地址不对（内网 IP、http 而不是 https、端口不对）**：在 `.env` 填写 `FLVX_PLUS_AGENT_BASE_URL` 后 `bash deploy.sh update`；或把「网站配置 → 面板地址」写成带 `https://` 的完整地址。
- **节点升级提示「无权写入安装目录」**：Agent 不是以 root 由 systemd / OpenRC 管理的（例如手动前台启动）。用安装脚本重新安装为系统服务后再升级。
- **节点升级提示「无法从 GitHub 获取校验值，已拒绝升级」，或 `install.sh` 报「无法获取校验文件」**：只在退回 GitHub Releases 分发时出现，说明面板 / 节点连不上 github.com（校验文件不走加速代理）或该版本没有发布 `.sha256`。恢复 `FLVX_PLUS_AGENT_DIR=/app/agent` 用面板自托管分发即可。
- **`bash deploy.sh restore` 提示备份文件无效**：恢复前会先检查压缩包能解开且包含 `gost.db`，不符合不会动现有数据。恢复分两步：解压到临时目录失败时现有数据不变；只有解压成功后才清空旧数据搬入新数据，这一步再失败请用 `./backups/` 中恢复前自动生成的备份重新 `restore`。
- **发布镜像版面板的「系统升级」提示 docker socket 不可用**：后端默认以非 root 运行，见「七点二」中 `PANEL_RUN_AS_ROOT` 的说明。
- **nftables 节点重装后连不上，提示 SSH 主机密钥不匹配**：面板首次连接时记录节点主机密钥（trust-on-first-use），之后不一致即拒绝。确认是自己重装后，重新保存该节点的 SSH 配置并勾选「重置主机密钥」（或改主机 / 端口）即可重新记录。
- **「隐藏页脚品牌」开关没有效果**：该选项属于商业白标授权功能，仅在授权有效（`is_commercial`）时生效，这是有意的，不是 bug。
