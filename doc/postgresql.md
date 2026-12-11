# PostgreSQL 数据库指南

FLVX 默认使用 SQLite 作为数据库，同时也内置了对 PostgreSQL 的完整支持。本文档介绍如何使用 PostgreSQL 部署面板、从 SQLite 迁移以及日常维护。

## 一、SQLite 与 PostgreSQL 对比

| 特性 | SQLite | PostgreSQL |
|------|--------|------------|
| **部署复杂度** | 零配置，开箱即用 | 需要额外的数据库服务 |
| **并发性能** | 适合小规模单机使用 | 支持高并发读写 |
| **数据规模** | 适合中小规模数据 | 适合大规模数据 |
| **备份与恢复** | 直接复制文件 | 支持逻辑备份与物理备份 |
| **高可用** | 不支持 | 支持主从复制、流复制 |

**建议**：如果你只是个人使用或小团队使用，SQLite 完全够用。如果节点多，推荐使用 PostgreSQL。

---

## 二、环境变量说明

以下环境变量用于配置数据库连接，在 `.env` 文件或 Docker Compose `environment` 中设置。

### 后端服务 (backend) 使用

| 变量名 | 说明 | 默认值 | 示例 |
|--------|------|--------|------|
| `DB_TYPE` | 数据库类型，`sqlite` 或 `postgres` | `sqlite` | `postgres` |
| `DATABASE_URL` | PostgreSQL 连接字符串（仅 `DB_TYPE=postgres` 时必填） | 空 | `postgres://flux_panel:密码@postgres:5432/flux_panel?sslmode=disable` |
| `DB_PATH` | SQLite 数据库文件路径（仅 `DB_TYPE=sqlite` 时使用） | `/app/data/gost.db` | `/app/data/gost.db` |

### PostgreSQL 容器使用（仅发布镜像版 `docker-compose-v4.yml` / `docker-compose-v6.yml`）

| 变量名 | 说明 | 默认值 |
|--------|------|--------|
| `POSTGRES_DB` | 数据库名称 | `flux_panel` |
| `POSTGRES_USER` | 数据库用户名 | `flux_panel` |
| `POSTGRES_PASSWORD` | 数据库密码 | **无默认值，必须在 `.env` 中设置** |

> 从源码构建的 `docker-compose.yml`（`deploy.sh`）不包含 PostgreSQL 容器：它只通过 `DB_TYPE` / `DATABASE_URL` 连接你自己准备的 PostgreSQL（第五节）。

---

## 三、全新部署（PostgreSQL）

默认使用 SQLite，只需改两项环境变量即可切换到 PostgreSQL。

### 方式 A：`deploy.sh` 一键部署（从源码构建，推荐）

`bash deploy.sh` 首次运行会生成 `.env`。在 `.env` 中设置：

```dotenv
DB_TYPE=postgres
DATABASE_URL=postgres://flux_panel:你的强密码@数据库地址:5432/flux_panel?sslmode=disable
```

PostgreSQL 需自行准备（见第五节「独立 PostgreSQL」），然后：

```bash
bash deploy.sh restart     # 只改了 .env：重建容器使之生效
# 或
bash deploy.sh update      # 同时拉代码、备份并重新构建
```

### 方式 B：发布镜像版 Compose（`docker-compose-v4.yml` / `docker-compose-v6.yml`）

这两个文件随 GitHub Release 发布，自带 `postgres` 服务。在同目录 `.env` 中写入：

```dotenv
# 基础配置
JWT_SECRET=替换为你的密钥
BACKEND_PORT=6365
FRONTEND_PORT=6366

# PostgreSQL 配置
DB_TYPE=postgres
DATABASE_URL=postgres://flux_panel:替换为强密码@postgres:5432/flux_panel?sslmode=disable

POSTGRES_DB=flux_panel
POSTGRES_USER=flux_panel
POSTGRES_PASSWORD=替换为强密码
```

> ⚠️ `DATABASE_URL` 中的密码必须与 `POSTGRES_PASSWORD` 保持一致；`POSTGRES_PASSWORD` 没有默认值，未设置时 `docker compose` 会直接报错。

```bash
docker compose -f docker-compose-v4.yml up -d
```

### 3. 验证

```bash
# 检查所有容器是否正常运行
docker ps

# 查看后端日志，确认连接 PostgreSQL 成功
docker logs flvx-plus-backend

# 查看 PostgreSQL 容器状态
docker logs flvx-plus-postgres
```

---

## 四、从 SQLite 迁移到 PostgreSQL

如果你已经在使用 SQLite 并且希望迁移到 PostgreSQL，请按照以下步骤操作。没有「一键迁移」菜单：`panel_install.sh` / `deploy.sh` 只负责部署与更新，迁移数据需要手动用 `pgloader`。

下面以 `deploy.sh` 部署（数据卷 `flvx_plus_data`，后端容器 `flvx-plus-backend`）为例；发布镜像版 Compose 的数据卷名为 `sqlite_data`，网络名为 `gost-network`，请对应替换。

### 1. 备份 SQLite 数据

```bash
# deploy.sh 部署：自带备份命令（会先停后端保证文件一致，再自动拉起）
bash deploy.sh backup                      # 备份到 ./backups/flvx-data-时间.tar.gz

# 发布镜像版 Compose：
docker compose stop backend
docker run --rm -v sqlite_data:/data -v "$(pwd)":/backup alpine sh -c "cp /data/gost.db /backup/gost.db.bak"
```

### 2. 配置 PostgreSQL 环境变量

在 `.env` 中写入 `DB_TYPE=postgres` 与 `DATABASE_URL`（参考上方"环境变量说明"）。**先不要重启后端**，等数据导入完成再重启。

### 3. 准备 PostgreSQL

- `deploy.sh` 部署：按第五节准备一个外部 PostgreSQL（可以是宿主机上的服务，也可以是你自己 `docker run` 的容器），并在 `DATABASE_URL` 中填写它的地址。
- 发布镜像版 Compose：仅启动自带的 PostgreSQL：

```bash
docker compose up -d postgres
```

等待 PostgreSQL 完全就绪：

```bash
# 检查 PostgreSQL 健康状态
docker inspect --format='{{.State.Health.Status}}' flvx-plus-postgres
# 输出 "healthy" 表示就绪
```

### 4. 使用 pgloader 迁移数据

```bash
# deploy.sh 部署：SQLite 在卷 flvx_plus_data，PostgreSQL 地址写在 DATABASE_URL 里
source .env
docker run --rm --network host \
  -v flvx_plus_data:/sqlite:ro \
  dimitri/pgloader:latest \
  pgloader /sqlite/gost.db "$DATABASE_URL"

# 发布镜像版 Compose：SQLite 在卷 sqlite_data，PostgreSQL 容器在 gost-network 内
source .env
docker run --rm \
  --network gost-network \
  -v sqlite_data:/sqlite:ro \
  dimitri/pgloader:latest \
  pgloader /sqlite/gost.db "postgresql://${POSTGRES_USER}:${POSTGRES_PASSWORD}@postgres:5432/${POSTGRES_DB}"
```

> 📌 建议直接从 `.env` 读取连接信息，避免手填密码导致认证失败。

### 5. 重启服务使 `.env` 生效

```bash
bash deploy.sh restart                    # deploy.sh 部署
# 或（发布镜像版 Compose）
docker compose up -d --force-recreate
```

### 6. 验证迁移

登录面板后，检查以下数据是否完整：
- 用户列表和权限
- 节点信息和状态
- 隧道配置
- 转发规则
- 流量统计数据

---

## 五、独立 PostgreSQL（非 Docker）

如果你不想使用 Docker Compose 中自带的 PostgreSQL 容器，也可以连接外部的 PostgreSQL 实例。

### 1. 准备 PostgreSQL

在目标 PostgreSQL 服务器上创建数据库和用户：

```sql
CREATE USER flux_panel WITH PASSWORD '你的强密码';
CREATE DATABASE flux_panel OWNER flux_panel;
```

### 2. 配置连接

修改 `.env` 文件，将 `DATABASE_URL` 指向外部 PostgreSQL，然后 `bash deploy.sh restart`（发布镜像版：`docker compose up -d --force-recreate`）：

```bash
DB_TYPE=postgres
DATABASE_URL=postgres://flux_panel:你的强密码@数据库地址:5432/flux_panel?sslmode=disable
```

> 📌 如果 PostgreSQL 在远程服务器且启用了 SSL，请将 `sslmode=disable` 改为 `sslmode=require` 或 `sslmode=verify-full`。
> 📌 后端容器内访问宿主机上的 PostgreSQL 时，地址不能写 `localhost`；Linux 上可用 `172.17.0.1`（docker0 网桥）或让 PostgreSQL 监听宿主机内网 IP。

### 3. 停用内置 PostgreSQL 容器（仅发布镜像版 Compose）

发布镜像版 Compose 使用外部 PostgreSQL 时，可以只启动面板的两个服务：

```bash
docker compose up -d backend frontend
```

---

## 六、数据备份与恢复

### 逻辑备份（pg_dump）

```bash
# 备份（在 Docker 环境下）
docker exec flvx-plus-postgres pg_dump -U flux_panel flux_panel > backup_$(date +%Y%m%d_%H%M%S).sql

# 恢复
docker exec -i flvx-plus-postgres psql -U flux_panel flux_panel < backup_20260101_120000.sql
```

### 定时备份（cron）

创建备份脚本 `/opt/flvx/backup.sh`：

```bash
#!/bin/bash
BACKUP_DIR="/opt/flvx/backups"
mkdir -p "$BACKUP_DIR"
docker exec flvx-plus-postgres pg_dump -U flux_panel flux_panel | gzip > "$BACKUP_DIR/flvx_$(date +%Y%m%d_%H%M%S).sql.gz"
# 清理 30 天前的备份
find "$BACKUP_DIR" -name "flvx_*.sql.gz" -mtime +30 -delete
```

添加 cron 任务（每天凌晨 3 点执行）：

```bash
chmod +x /opt/flvx/backup.sh
echo "0 3 * * * /opt/flvx/backup.sh" | crontab -
```

---

## 七、常见问题

### Q: 切换到 PostgreSQL 后启动失败，提示连接被拒绝？

**A**: 
1. 确认 PostgreSQL 容器已启动并处于 `healthy` 状态：`docker ps`。
2. 确认 `DATABASE_URL` 中的主机名、端口、用户名、密码正确。
3. 在 Docker Compose 环境下，主机名应为 `postgres`（服务名），而非 `localhost`。

### Q: pgloader 迁移时报错？

**A**: 
1. 确认 PostgreSQL 容器已完全就绪（状态为 `healthy`）。
2. 确认 `--network gost-network` 参数正确，使 pgloader 容器与 PostgreSQL 在同一网络中。
3. 如果数据库已有表结构，pgloader 可能会报冲突。可以先清空目标数据库后重试。

### Q: 如何查看当前使用的数据库类型？

**A**: 查看后端容器的 `DB_TYPE` 环境变量：

```bash
docker exec flvx-plus-backend printenv DB_TYPE
```

### Q: 可以同时使用 SQLite 和 PostgreSQL 吗？

**A**: 不可以。`DB_TYPE` 只能设置为 `sqlite` 或 `postgres` 之一。后端启动时根据此配置连接对应的数据库。

### Q: `bash deploy.sh backup` 会备份 PostgreSQL 吗？

**A**: 不会。`deploy.sh backup` / `restore` 只处理 SQLite 数据卷 `flvx_plus_data`；使用 PostgreSQL 时请按第六节用 `pg_dump` 自行备份。

### Q: PostgreSQL 数据存储在哪里？

**A**: 使用发布镜像版 Compose 自带的 PostgreSQL 时，数据存储在名为 `postgres_data` 的 Docker Volume 中。可以通过以下命令查看：

```bash
docker volume inspect postgres_data
```
