# FLVX Plus 独立实例管理（release/manage.sh）

> `release/manage.sh` 管理**一台 Docker 主机上的一个独立面板实例**：本地构建带标签的镜像、新建专用 SQLite 数据卷、面板自托管 Agent 分发、更新前自动快照、失败后按快照回滚。
> 根目录 `deploy.sh` + `docker-compose.yml` 是面向单机的一键源码构建路径，功能相同但没有多版本镜像与快照回滚；
> `compose.plus-dev.yml` 仅供开发/测试。三条路径都通过 `FLVX_PLUS_AGENT_DIR` 自托管 Agent 分发。

脚本只会**新建**自己的专用实例（容器项目 `flvx-plus-release`、带 `flvx.plus.release=1` 标签的数据卷），不会接管或修改已有的 FLVX 面板、数据库、容器或 Agent。需要 Linux、Docker Engine + Compose v2、OpenSSL、`flock`、足够磁盘空间和联网构建环境；以具有 Docker 权限的用户执行。所有 `PLUS_*` / `FLVX_PLUS_*` 环境变量在脚本启动时会被清空，配置只来自 `runtime.env`。

```
bash release/manage.sh build stage17-test
bash release/manage.sh agent 2.4.0-plus.1
bash release/manage.sh install stage17-test
bash release/manage.sh status
```

**Agent 分发由面板自托管。** `agent [VERSION]` 用 Docker（需要 BuildKit/buildx，Docker 23+ 默认）交叉编译 linux/amd64 与 linux/arm64，生成 `gost-<arch>`、`gost-<arch>.sha256`、`install.sh`、`VERSION`，按「校验文件 → 二进制 → VERSION」的顺序替换到状态目录的 `agent/`；后端以只读方式挂载该目录并在 `/api/v1/public/agent/<文件名>` 提供下载（文件名白名单，无需鉴权）。此时：节点安装命令指向面板自身并带 `DOWNLOAD_BASE_URL`，`install.sh` 强制校验 SHA256；节点升级 / 批量升级下载面板自身的二进制，校验值由面板从本地文件内联下发；版本列表只显示本地发布版本，不访问 GitHub。未执行 `agent` 时安装与升级接口会明确报错，不会退回到上游源。`PLUS_AGENT_BASE_URL` 用于节点无法通过网站配置中的面板地址以 HTTP 访问面板的情形（例如面板经 HTTPS 域名反代）。

主控和前端默认仅绑定 `127.0.0.1:16365`、`127.0.0.1:18080`，对外提供服务需要自行配置反向代理与 HTTPS。浏览器请用 `http://localhost:18080` 访问：WebAuthn/Passkey 的 RPID 取自 `PLUS_WEBAUTHN_ORIGIN`（默认 `http://localhost:18080`），用 `127.0.0.1` 或其他主机名访问时 Passkey 注册与登录会失败；改用其他地址前先在 runtime.env 中同步修改该变量并重建后端。安装时生成独立的 JWT、TOTP 和通知加密密钥；首次登录需修改默认密码。设置保存在 `~/.local/share/flvx-plus-release/runtime.env`（可用 `PLUS_STATE_DIR` 指定其他绝对路径，但每台 Docker 主机只允许一个本脚本管理的项目，并以 `flock` 互斥）。编辑其中的配置后，用 `bash release/manage.sh down && bash release/manage.sh start` 重建；勿调用面板内的「系统升级」（release 镜像不含 docker CLI，`FLVX_PLUS_RELEASE_MANAGED=1` 已禁用该功能）。

```
bash release/manage.sh backup
bash release/manage.sh build stage18-test
bash release/manage.sh update stage18-test
bash release/manage.sh rollback /absolute/path/to/backup --confirm-restore
bash release/manage.sh logs backend
bash release/manage.sh down            # 停止，保留数据卷/配置/备份
bash release/manage.sh start
bash release/manage.sh uninstall --confirm-delete-data   # 删除容器、数据卷、runtime.env、agent 产物与 backups/
```

`build TAG` 要求标签未被使用（不允许覆盖已有镜像标签）。`update` 先自动 `backup`，只有在新版本成功启动后才把元数据切到新 tag；失败时元数据回退到旧 tag，并提示用快照回滚（卷可能已被新版本迁移，不要直接用旧 tag 重启）。容器均配置 `restart: unless-stopped`、日志轮转（20m × 3）与 30s 优雅停止；主机重启后自动拉起。

`agent` 需要 Docker Buildx（Docker 23+ 自带；旧版本安装 `docker-buildx-plugin`），脚本会先检测。

**数据库。** 默认 SQLite，数据在脚本创建的专用卷中。也可以在 runtime.env 中设置 `PLUS_DB_TYPE=postgres` 与 `PLUS_DATABASE_URL=postgres://...` 连接外部 PostgreSQL（脚本不会为你启动 PostgreSQL 容器）。注意 `backup` / `rollback` **只快照 SQLite 数据卷和配置文件**：使用 PostgreSQL 时数据库备份与回滚需自行负责（`pg_dump`）。

**备份与回滚的边界。** 备份期间会短暂停止后端，以复制完整 SQLite 数据目录、runtime.env、release.env 并记录 SHA256 校验和；备份含账号、节点密钥、TOTP、DNS/Telegram 凭证等敏感数据，应在主机外再做加密备份，文件权限不等于加密。恢复时使用快照里记录的旧镜像标签与**新建**数据卷，当前数据卷保留以供排查；回滚会失去备份之后的数据变更，且不回滚外部 DNS、Telegram、远端 Agent 的实际状态。不支持分布式部署和零停机回滚，升级失败需人工确认后回滚。镜像只在本地构建，不发布到镜像仓库；旧镜像和备份都需妥善保留。

后端容器以非 root 用户 `paneld` 运行（入口脚本在首次启动时修正 `/app/data` 的属主）。release 镜像以 `WITH_DOCKER_CLI=0` 构建，不含 docker CLI，也不挂载 docker.sock。

`FLVX_PLUS_DNSPOD_ZONE` 为实际托管域名，`FLVX_PLUS_DNSPOD_SECRET_ID` / `FLVX_PLUS_DNSPOD_SECRET_KEY` 为限制权限的腾讯云凭证。只允许管理已配置区域的完整子域名；默认线路新增 A/AAAA，拒绝已有分线路/权重/停用/监控记录。不支持 DNSPod 自动故障切换。每次写入后至少 40 秒再查询；冷却保护仅限单进程，主控重启后应手动等待并核对控制台。使用域名需符合备案及业务资质要求。

通知设置在监控页面，保存密钥使用 `FLVX_PLUS_NOTIFICATION_KEY`，旧环境变量设置仍可作为默认来源。测试发送有 30 秒限频。关闭并保存会清除配置中的凭证。服务端启动时的全局 `FLVX_PLUS_ALERTS_MODE=off` 仍然优先停止后台告警。独立节点规则继承全局规则，按节点 ID 和创建时间隔离。

后台权重观察可在 runtime.env 中填写单行 JSON（示例仅供实验，真实 ID 和容量需替换）：
```
FLVX_PLUS_WEIGHT_OBSERVE='{"groups":[{"name":"lab","request":{"policy":"quota","members":[{"nodeId":1,"capacityMbps":200},{"nodeId":2,"capacityMbps":500}]}}]}'
```
每 60 秒计算推荐，不修改隧道或 Agent。它不是正式自动动态调权，不能证明已有长连接在未来热更新时不被中断。

共享工作区标识在网站配置中设置，所有设备看到同一名称与 PNG 图标；这是新增附加标识，保留原产品名称、Logo、Favicon、版权和授权规则。
