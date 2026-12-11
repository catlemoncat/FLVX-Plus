# FLVX Plus Stage 17 — 独立发布候选版

## 基线与变更
从用户已有 Stage 16 完整源码包解压。保留现有业务表单、账号/权限、恢复码、端口、Agent 协议及原商业授权机制。本轮新增的配置使用既有配置存储，不增加数据库字段。不对生产机器、DNS 账户或 Telegram 账户执行真实操作。

| 目标 | 本轮完成 | 尚未完成 |
|---|---|---|
| DNSPod | 腾讯云 API v3 TC3 签名、查询及新增 A/AAAA、原发布预览/确认、40 秒进程内索引冷却、前端切换供应商 | 真实账户联调、运营商分线路/权重、DNSPod 健康摘除、跨进程锁 |
| 通知中心 | 管理员配置 Telegram、AES-GCM 存储、测试发送、30秒限频、每节点独立阈值/继承全局、监控与后台共享规则 | 真实送达、完整 GORM 联调、Webhook/企业微信 |
| 动态调权 | 可选每分钟后台观察计算和监控界面，复用现有实时指标及手工配额；默认关闭 | 自动将权重下发到 GOST、已有连接无损热更新的端到端验证 |
| 个性化 | 管理员保存共享名称和 PNG 图标，登录/管理/手机导航显示；图像服务器端校验并重新编码 | 替换原产品品牌或 Favicon 属于原白标设置，本轮未修改其授权逻辑 |
| 发布系统 | 本地版本化后端和前端镜像构建、Agent 二进制构建、独立 SQLite 安装、备份、更新、恢复到新卷、禁止独立实例调用原上游更新 | Docker 构建及实际启动、完整升级/回滚演练、远程 Agent 发布、PostgreSQL、生产验收 |

## 测试
`bash plus-tests/test-plus.sh` 实际执行通过：135 个 Go PASS 记录（含跨脚本重复验证），36 个前端逻辑测试，总计 171 次测试执行通过。新增真实回环 HTTP 测试使用实际处理器、JWT 中间件和测试仓储；不代表完整 GORM 主控。DNSPod 与 Telegram 测试使用本地 HTTP 服务，不访问真实凭证或域名。350 个真实回环 TCP 加权连接全部成功，5:2 随机分配为 249:101；并执行已有 UDP、SQLite 并发恢复码和权限测试。12 个前端修改文件 TypeScript transpileModule 语法检查通过，未执行 React 全页构建及类型检查。发布脚本通过 Bash 语法与 Compose YAML 结构检查，但 Docker 不存在，无法执行实际安装、备份和恢复。

完整构建实际失败：`go: go.mod requires go >= 1.26.10 (running go 1.23.2; GOTOOLCHAIN=local)`。本地 Node 22.16.0，缺 pnpm/Docker，不降级项目依赖。完整 Agent、面板、数据库迁移及生产安全验收未完成。日志位于 `plus-tests/stage17-*`。本次最后加入的独立发布上游升级拦截仅源码检查，未通过完整后端测试。

**2026-12-06 交付后复核更新**：已用 Go 1.26.10 / pnpm 10.28 完成 `go build`（linux/amd64）、`go vet`、`go test ./...`、`tsc --noEmit` 和 `vite build`，全部通过；期间发现并修复了改密后同一毫秒登录被误判为 TOTP 失败的后端缺陷，以及两处测试/前端问题。详见 `FLVX-PLUS-RC17-REVIEW.md`。Docker 相关演练仍未进行。

## 使用与限制
详见 `release/README.md`。通知、TOTP 和 JWT 密钥必须持久备份。DNSPod 写入索引冷却非分布式，主控重启后先核对控制台。全部自动调权只观察、不下发，不能声称已实现长连接无损自动调权。共享工作区标识对所有访问登录页的用户公开，勿填写敏感信息。备份包含敏感数据且未自动加密；回滚恢复历史快照，会丢失之后的变更，并不恢复外部 DNS 或 Agent 实际状态。仅限新建专用测试实例，不得用原上游脚本覆盖现有生产面板。

参考官方文档：
- https://cloud.tencent.com/document/api/1427/56166
- https://cloud.tencent.com/document/product/1427/56180
- https://cloud.tencent.com/document/product/1689/108880
