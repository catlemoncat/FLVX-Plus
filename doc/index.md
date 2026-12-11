# FLVX Plus 文档

**FLVX Plus** 是基于 [go-gost](https://github.com/go-gost/gost) 的流量转发管理面板，分叉自 FLVX 并重做了界面、部署和发布方式。

- 仓库：<https://github.com/catlemoncat/FLVX-Plus>
- 部署指南：[DEPLOY.md](https://github.com/catlemoncat/FLVX-Plus/blob/main/DEPLOY.md)（Docker 一键部署、HTTPS、低内存、GitHub 加速）
- 使用指南：[usage.md](./usage.md)
- PostgreSQL：[postgresql.md](./postgresql.md)
- 常见问题：[faq.md](./faq.md)
- API Skill：[ai-skill.md](./ai-skill.md)

## 核心特性

- TCP / UDP 端口转发与多跳隧道转发，多目标加权、链路画布
- 用户 / 隧道两级配额、单向或双向计费、限速、分组权限
- 节点实时监控、告警、到期与续费、成本预测
- 数据备份与恢复（JSON 导出 / 导入）
- 节点安装脚本与 Agent 由面板自托管分发并强制校验
