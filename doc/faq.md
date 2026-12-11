# 常见问题 (FAQ)

### Q1: 安装脚本提示 "Docker command not found"？
**A**: 请确保您的系统已安装 Docker 和 Docker Compose。
- Ubuntu/Debian 安装 Docker: `curl -fsSL https://get.docker.com | bash`

### Q2: 面板无法访问 (Connection Refused)？
**A**:
1. 检查防火墙是否放行了前端端口（默认 `6366`）。
2. 检查容器是否正常运行: `docker ps`。
3. 查看容器日志: `docker logs flvx-plus-backend` 或 `docker logs flvx-plus-frontend`。

### Q3: 节点显示离线？
**A**:
1. 检查节点服务器与面板服务器之间的网络连通性。
2. 确认在节点端安装时输入的 **面板地址** 和 **密钥** 是否正确。
3. 检查节点端服务状态: `systemctl status flux_agent`。
4. 查看节点端日志: `journalctl -u flux_agent -f`。

### Q4: 只有 TCP 能通，UDP 不通？
**A**: 请检查服务器防火墙和安全组（AWS/阿里云/腾讯云等）是否同时放行了对应端口的 **TCP 和 UDP** 协议。

### Q5: IPv6 无法使用？
**A**: 从源码部署（deploy.sh）默认只用 IPv4 网络。需要容器内 IPv6 时，在 `/etc/docker/daemon.json` 开启 `"ipv6": true` 并分配 `fixed-cidr-v6`，重启 Docker 后 `bash deploy.sh restart`。

### Q6: 如何切换到 PostgreSQL？
**A**: 在 `.env` 文件中设置 `DB_TYPE=postgres` 与 `DATABASE_URL`，然后 `bash deploy.sh restart`（发布镜像版 Compose：`docker compose up -d --force-recreate`，并让 `DATABASE_URL` 与 `POSTGRES_*` 保持一致；`POSTGRES_PASSWORD` 没有默认值，需要自己设置）。详见 [PostgreSQL 数据库指南](./postgresql.md)。

### Q7: 从 SQLite 迁移到 PostgreSQL 后数据丢失？
**A**:
1. 确认迁移前已备份 SQLite 文件（`gost.db.bak`）。
2. 确认 `pgloader` 命令执行成功，检查其输出是否有报错。
3. 确认 `.env` 中 `DATABASE_URL` 的密码与 `POSTGRES_PASSWORD` 一致。
4. 详细迁移步骤参考 [PostgreSQL 数据库指南 - 从 SQLite 迁移](./postgresql.md)。

### Q8: PostgreSQL 容器启动失败？
**A**:
1. 检查 `POSTGRES_PASSWORD` 是否已设置（不能为空）。
2. 查看容器日志：`docker logs flvx-plus-postgres`。
3. 如果是首次启动后修改了密码，需要删除旧的数据卷重新初始化：`docker volume rm postgres_data`。

### Q9: nftables 节点重装系统后面板连不上，提示 SSH 主机密钥不匹配？
**A**: 面板在首次连接时记录节点的 SSH 主机密钥，之后密钥变化的连接会被拒绝（trust-on-first-use）。确认是你自己重装了节点后，重新保存该节点的 SSH 配置并勾选「重置主机密钥」（或改一下主机 / 端口），面板会重新记录新密钥。

### Q10: 更换了 `FLVX_PLUS_NOTIFICATION_KEY` 之后 nftables 节点全部无法连接？
**A**: 该密钥除通知配置外，还用于加密 nftables 节点的 SSH 密码 / 私钥 / 口令。更换或删除密钥后旧密文无法解密，节点会不可达；改回原密钥，或逐个重新保存这些节点的 SSH 配置（重新输入凭证）即可。生成后请把 `.env` 一并备份，不要随意更换。
