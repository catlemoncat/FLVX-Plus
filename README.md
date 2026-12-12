# FLVX Plus

基于 Go + React 的流量转发管理面板：面板端（`go-backend` + `vite-frontend`）统一管理节点、隧道、转发规则、用户与配额，节点端 Agent（`go-gost`，GOST 分叉）按面板下发的配置执行 TCP/UDP 转发并回报流量。

FLVX Plus 在上游 FLVX 的基础上重做了界面与部署方式，并把节点安装、Agent 分发、版本发布全部收回到本仓库自己手里：**不依赖上游仓库，也不依赖任何第三方 GitHub 加速站**。

> 仓库：<https://github.com/catlemoncat/FLVX-Plus> · 许可证：GPL-3.0（见 [LICENSE](LICENSE)）；继承自 flux-panel 的组件保留 Apache-2.0 声明，`go-gost/` 分叉自 go-gost/gost 与 go-gost/x（MIT，见 [go-gost/LICENSE](go-gost/LICENSE)），详见 [NOTICE](NOTICE)

## 功能

**转发与隧道**

- TCP / UDP 端口转发与隧道转发，入口 / 中转 / 出口多跳链路
- 多目标地址：轮询、随机、加权（`weighted:5,2`），隧道中转跳 / 出口组支持加权随机
- 隧道可视化编辑与「链路画布」拓扑视图，节点、隧道、规则一张图看清
- 转发规则与隧道的批量启停、批量下发、修改隧道 / 迁移规则

**账号、配额与计费**

- 用户 / 隧道两级流量配额，单向或双向计费，到期与重置周期
- 用户分组、隧道分组与分组权限；按用户 × 隧道的限速规则
- 节点到期时间、续费周期自动推进（按月末对齐，不漂移）、成本与流量预测

**运维**

- 节点实时监控（WebSocket，后台标签页自动暂停轮询）、告警中心与事件历史
- **数据备份与恢复**：系统设置 → 数据备份与恢复，可按类别（用户、节点、隧道、规则、权限、限速、分组、系统配置）导出 / 导入 JSON；导入在单个事务内完成，导入的用户会被强制重新登录
- 面板自托管 Agent 分发：安装脚本、`gost-amd64` / `gost-arm64` 及 SHA256 校验值都由面板自己提供，节点下载后强制校验
- 节点一键升级 / 回滚：升级前检查权限与服务管理器，下载限时限量，校验通过后再替换；新版本起不来自动回滚到旧版本

**安全与品牌**

- TOTP 两步验证、通行密钥（Passkey）登录、Cloudflare Turnstile 验证码、防暴力登录、服务端会话撤销
- 面板到节点的命令带时间戳并防重放；节点与面板的鉴权密钥走请求头而不是 URL
- 自定义站点名称、Logo、浅色 / 深色 / 跟随系统外观

## 快速部署（Docker 一键）

要求：Linux x86_64 / arm64，1 核 1 GB 以上（首次构建前端建议 ≥ 2 GB 或先加 swap），Docker **23+**（自带 Buildx，用于交叉编译 Agent；20.10 需另装 `docker-buildx-plugin`）与 Compose v2，能访问 Docker Hub。

```bash
curl -fsSL https://raw.githubusercontent.com/catlemoncat/FLVX-Plus/main/panel_install.sh -o panel_install.sh && bash panel_install.sh
```

脚本会：安装缺少的 `git` / `curl` / Docker / Compose → 把源码克隆到 `/opt/flvx-plus` → 执行仓库自带的 `deploy.sh`（生成 `.env` 与随机密钥、从源码构建前后端镜像、构建两种架构的 Agent 并交给面板分发、启动并等待健康检查）。

完成后访问 `http://服务器IP:6366`，默认账号 / 密码 `admin_user` / `admin_user`，**首次登录立即修改**。

也可以手动：

```bash
git clone https://github.com/catlemoncat/FLVX-Plus.git flvx-plus
cd flvx-plus
bash deploy.sh
```

常用命令（在 `/opt/flvx-plus` 或你的克隆目录执行）：

| 命令 | 作用 |
|------|------|
| `bash deploy.sh status` / `logs` / `restart` / `stop` | 状态、日志、重启、停止（数据保留） |
| `bash deploy.sh update` | `git pull` + 自动备份 + 重新构建 + 重启 |
| `bash deploy.sh backup` | 备份数据库到 `./backups/` |
| `bash deploy.sh restore backups/xxx.tar.gz` | 从备份恢复（先校验压缩包并自动备份当前数据） |
| `bash deploy.sh agent [版本号]` | 重新构建节点 Agent 到 `./agent`，面板无需重启即可分发 |
| `bash panel_install.sh update` | 一键脚本的更新入口（等价于拉代码后 `deploy.sh update`） |

需要放行的端口：`6366`（面板网页）与 `6365`（后端 API，节点连接用）。HTTPS 域名、反向代理、PostgreSQL、`.env` 各项说明见 **[DEPLOY.md](DEPLOY.md)**。

### 低内存服务器（1 核 / 512 MB）

在开发机编译好前端 `vite-frontend/dist/` 和 Agent 产物 `agent/`，上传后在 `.env` 加上

```dotenv
FLVX_FRONTEND_DOCKERFILE=Dockerfile.prebuilt
FLVX_PLUS_AGENT_PREBUILT=1
```

再执行 `bash deploy.sh`（一键脚本可用 `LOW_MEMORY=1 bash panel_install.sh install`）。完整步骤见 [DEPLOY.md「低内存服务器」](DEPLOY.md#七点五低内存服务器1-核--512-mb-及以下)。

## 节点（Agent）安装

1. 面板「节点管理 → 添加节点」，保存后点「安装」，复制生成的命令。
2. 在节点服务器（Debian / Ubuntu / CentOS 等 systemd 系统，或 Alpine / OpenRC）以 root 执行。

命令形如：

```bash
curl -fsSL http://面板地址/api/v1/public/agent/install.sh -o ./install.sh && head -c 2 ./install.sh | grep -q '^#!' && chmod +x ./install.sh && \
PROXY_ENABLED=false DOWNLOAD_BASE_URL=http://面板地址/api/v1/public/agent VERSION=<版本> ./install.sh -a <面板地址> -s <节点密钥>
```

安装脚本从**面板**下载 `gost-<arch>` 与 `.sha256`，校验文件取不到或不匹配即中止（没有校验值就不安装，任何模式下都一样）；安装 / 更新都先下载、校验、冒烟测试，再停旧服务替换，新版本起不来会自动恢复旧二进制、旧配置并拉起旧服务，脚本以非零退出码结束。节点上线后在「节点管理」和「链路画布」中可见；面板里的「升级节点」同样只分发本面板构建的版本。

两个前提：

- **面板与节点时钟误差 5 分钟以内**（启用 NTP：`timedatectl set-ntp true`），否则节点会拒绝带时间戳的命令。
- **面板经反向代理 / 域名访问时**，在 `.env` 填写节点实际能访问的地址 `FLVX_PLUS_AGENT_BASE_URL=https://panel.example.com`。未填写时按「网站配置 → 面板地址」推导：带 `https://` 前缀或端口 443 用 https，否则 http。

## GitHub 发布源与加速（可选）

默认情况下节点不访问 GitHub。只有两种场景会用到本仓库的 GitHub Releases：

1. `.env` 里把 `FLVX_PLUS_AGENT_DIR` 设为空，让节点改从 Releases 下载 Agent；
2. 使用「系统设置 → 系统升级」的面板一键升级（基于发布镜像的安装方式）。

这两种场景都只会访问 **本仓库**（`FLVX_GITHUB_REPO`，默认 `catlemoncat/FLVX-Plus`）。校验值始终**直接从 github.com** 获取，绝不经过加速代理：面板升级节点时如此，`install.sh` 在 GitHub 模式下也会自己拼出 `https://github.com/<仓库>/releases/download/<版本>/gost-<arch>.sha256` 直连下载，取不到或不匹配就中止；面板自升级同样直连下载 `docker-compose-v4/v6.yml.sha256` 校验 compose 文件。加速代理只用来传二进制。

如果服务器访问 GitHub 困难，可以配置**自己部署的**前缀式加速代理（例如基于 gh-proxy 自建；注意 gh-proxy 只放行 `github.com/<仓库>/releases|archive|blob|raw` 与 `raw.githubusercontent.com`，`api.github.com` 永远直连）：

- `.env`：`FLVX_GITHUB_PROXY_URL=https://mirror.example.com`、`FLVX_GITHUB_PROXY_ENABLED=true`；
- 或登录面板后在「系统设置 → GitHub 加速」开启并填写地址。

加速默认关闭，没有内置任何第三方地址。`install.sh` 接受 `PROXY_URL=https://mirror.example.com`（只加速二进制下载）；`panel_install.sh` 的 `PROXY_URL` 只用于 `git clone` 本仓库，并写入 `.env` 的 `FLVX_GITHUB_PROXY_URL` / `FLVX_GITHUB_PROXY_ENABLED` 供面板使用——它不能加速 Docker Hub、Go 模块或 npm 依赖，`deploy.sh` 也不读取它。

## 发布新版本

推送标签即可触发 [`.github/workflows/release.yml`](.github/workflows/release.yml)：

```bash
git tag v2.6.0 && git push origin v2.6.0
```

工作流先校验版本号（必须形如 `v1.2.3` 或 `v1.2.3-rc1`，带 `-` 的视为预发布，不会覆盖 `:latest` 镜像），再运行后端 / Agent / 前端的构建与测试；通过后构建 `gost-amd64` / `gost-arm64`、固定版本号的 `install.sh`、`panel_install.sh`、`docker-compose-v4/v6.yml`，并为每个文件发布一份 `<文件名>.sha256`（`sha256sum` 格式）到 GitHub Release，同时把面板镜像推送到 `ghcr.io/catlemoncat/flvx-plus-backend` 与 `flvx-plus-frontend`。第三方 Action 均按 commit SHA 固定。每次 push / PR 还会运行 [`ci-build.yml`](.github/workflows/ci-build.yml)（Go 构建 + `-race` 测试 + govulncheck、前端 lint / 测试 / 构建、ShellCheck、安装脚本回归、Alpine OpenRC 生命周期测试）；依赖更新由 [Dependabot](.github/dependabot.yml) 每周检查。

## 开发

| 目录 | 说明 |
|------|------|
| `go-backend/` | 面板后端（Go，net/http + GORM，SQLite / PostgreSQL） |
| `vite-frontend/` | 面板前端（React 18 + TypeScript + Vite + Tailwind） |
| `go-gost/` | 节点 Agent（GOST 分叉），`go-gost/x` 为协议模块 |
| `deploy.sh` / `docker-compose.yml` | 从源码构建的 Docker 一键部署 |
| `panel_install.sh` / `install.sh` | 面板一键安装脚本 / 节点安装脚本 |
| `release/` | 独立实例发布脚本（`release/manage.sh`，多版本并存、备份回滚） |

构建环境：Go **1.26.10+**（Go 1.27 需 1.27.3+），Node.js **22.23.4**（`.node-version`），pnpm 10.28.1。

```bash
(cd go-backend && go test -race ./...)
(cd go-gost && go test ./... && cd x && go test ./...)
(cd vite-frontend && pnpm install && pnpm run lint && pnpm test && pnpm run build)
bash test-install-scripts-proxy.sh
shellcheck -S warning install.sh panel_install.sh deploy.sh release/manage.sh
```

约定见 [AGENTS.md](AGENTS.md)；版本变更记录见 [FLVX-PLUS-UI-REDESIGN.md](FLVX-PLUS-UI-REDESIGN.md)；安全更新说明见 [docs/security](docs/security/2026-10-runtime-updates.md)；历史工作日志与编号计划归档在 [docs/archive](docs/archive/README.md)。

## 来源与许可

- 本项目分叉自 [FLVX](https://github.com/Sagit-chu/flvx)（GPL-3.0），FLVX 又源于 [flux-panel](https://github.com/bqlpfy/flux-panel)（Apache-2.0）；`go-gost/` 分叉自 [go-gost/gost](https://github.com/go-gost/gost) 与 [go-gost/x](https://github.com/go-gost/x)（MIT，原文见 [go-gost/LICENSE](go-gost/LICENSE)）。
- 本仓库整体以 **GPL-3.0** 发布，保留上游的 `LICENSE-APACHE`、`go-gost/LICENSE` 与 `NOTICE`。再分发时请一并保留。

## 免责声明

本项目仅供学习、研究与合法合规的网络运维使用。使用者须自行确保其使用行为符合所在地法律法规，并自行承担配置不当、滥用或违法使用带来的全部风险与责任；作者不提供任何形式的担保。禁止将本项目用于任何未经授权的网络访问或攻击行为。
