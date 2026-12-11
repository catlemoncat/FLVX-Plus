# 安装部署指南

完整说明见仓库根目录的 [DEPLOY.md](../DEPLOY.md)，这里只列最短路径。

## 一、面板端

```bash
curl -fsSL https://raw.githubusercontent.com/catlemoncat/FLVX-Plus/main/panel_install.sh -o panel_install.sh && bash panel_install.sh
```

脚本会安装缺少的 Docker / Compose，把源码放到 `/opt/flvx-plus` 并执行 `deploy.sh`。完成后访问 `http://<服务器IP>:6366`，默认账号 / 密码 `admin_user` / `admin_user`，首次登录请立即修改。

维护：在 `/opt/flvx-plus` 执行 `bash deploy.sh status | logs | update | backup | restore <文件> | stop`，或再次运行 `bash panel_install.sh` 使用菜单。

## 二、节点端

1. 面板「节点管理 → 添加节点」，保存后点「安装」复制命令。
2. 在节点服务器以 root 执行该命令。脚本从面板下载 Agent 与 SHA256 校验值，校验失败即中止；Alpine 使用 OpenRC，其余发行版使用 systemd。

验证：`systemctl status flux_agent`（Alpine：`rc-service flux_agent status`），面板「节点管理」中状态为在线。

注意：面板与节点时钟误差需在 5 分钟内；面板经 HTTPS 反代时在 `.env` 填写 `FLVX_PLUS_AGENT_BASE_URL`。

## 三、HTTPS 反向代理（可选）

Caddy：

```caddyfile
panel.example.com {
    reverse_proxy 127.0.0.1:6366
}
```

然后把 `.env` 的 `PANEL_BIND` 改为 `127.0.0.1`、`PANEL_URL` 改为 `https://panel.example.com`，执行 `bash deploy.sh restart`。Nginx 配置见 DEPLOY.md「HTTPS / 域名」。
