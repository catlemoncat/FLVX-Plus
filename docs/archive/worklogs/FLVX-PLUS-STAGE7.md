# FLVX Plus Stage 7 — 多入口 DNS 发布

## 本轮功能

- 保留 Stage 6 全部代码，在隧道管理加入可折叠的「多入口 DNS 发布」卡片。可选参考现有隧道入口及节点 IP，手工核对后加入待发布列表；支持 1–16 个 IPv4/IPv6 地址和 60–86400 秒 TTL。不会修改 FLVX 节点、隧道、转发配置及客户数据。
- Cloudflare API 适配器已实现 GET 列表（精确名称及分页）和 POST 新建 DNS-only A/AAAA 记录。仅添加缺失记录，不调用更新、删除 API；根域名、通配符、非配置区域的域名及常见私网/保留 IP 均拒绝。地址语法校验并不证明公网可达或用户拥有地址。原有记录 TTL 不会被更新。存在未选择旧 A/AAAA 地址、代理记录、重复地址、CNAME 或 NS 记录时拒绝发布。其他 DNS 记录不修改。
- 发布前重新读取记录并比较 SHA-256 快照；要求手动输入完整域名。单主控同进程禁止并发发布，外部操作者/多主控仍可能产生竞争。外部 API 不是事务，部分成功或超时时应重新预览，不自动删除已写入记录。快照用于检测变更，不是身份认证。JWT 和管理员权限仍由原系统强制执行。
- DNS 令牌仅在主控进程环境配置，不经前端、URL、数据库和逻辑备份。HTTP 客户端固定官方 API 地址、限制超时和响应大小、禁止重定向，错误信息不返回供应商响应体。部署者应保护环境变量文件、容器检查权限及进程访问权限；不要将令牌提交 Git。
- 新接口 `POST /api/v1/tunnel/dns-publish/preview` 和 `POST /api/v1/tunnel/dns-publish/apply`。请求体限 16 KiB，拒绝额外 JSON、非预期字段；返回沿用 FLVX code/msg/data/ts 格式。

## 启用方法（独立测试机）

默认不启用，原 IP 入口不受影响。先在 Cloudflare 上建立专门用于测试的 DNS 区域或子域名，创建只允许该区域 DNS Edit 的 API Token（需能读取及新增 DNS 记录），确认该区域的 Zone ID 和完整域名。在受支持的独立测试环境的 `.env.plus` 配置：

```
FLVX_PLUS_DNS_ZONE_ID=<32位十六进制 Zone ID>
FLVX_PLUS_DNS_ZONE_NAME=example.com
FLVX_PLUS_DNS_TOKEN=<限定区域权限的 Token>
```

`example.com` 仅为示例，不要使用未经授权的域名。`chmod 600 .env.plus` 并避免把它提供给他人。`compose.plus-dev.yml` 已将上述可选变量映射到主控。普通部署需在主控进程设置环境变量后重启。此开发版尚未构建或启动完整面板，不应用于生产环境。先用自己的测试子域名、实际可达且已授权的节点，验证相同监听端口与协议。确认云厂商的接入、备案及业务资质要求，DNS 解析不构成豁免。不能通过 DNS 发布获得单连接聚合；缓存、客户端选择等也会影响并发分配。

## 验证结果（实际执行）

- `bash plus-tests/test-plus.sh` 成功：75 个顶层测试（58 Go + 17 Node/TS），Go 使用 race 检测。相比 Stage 6 新增 7 个 DNS 测试。
- DNS 模块：输入规范、预览与重复发布、过期快照及冲突、部分失败、Cloudflare 模拟服务 4 次真实本地 HTTP、分页及供应商失败、JWT 权限的 9 次真实本地 HTTP。未请求真实 Cloudflare，也未修改公网 DNS；测试 IP 仅是模拟输入。
- 原有真实回环 TCP 350 次的权重选择回归，5:2 实际 252:98；仍非完整 Agent 吞吐量测试。
- 2 个 TSX 修改文件通过 TypeScript transpileModule 语法检查，不等于完整类型检查、构建或浏览器交互验收。
- 尝试执行完整 handler 包测试，仍被 Go 版本阻断（本地 1.23.2，源码要求 >=1.26.10）；Node 22.16.0，pnpm、Docker 未安装。没有完整面板运行结果，没有真实数据库或 Agent 联调。
- 日志：`plus-tests/stage7-regression.log`、`stage7-dns.log`、`stage7-syntax.log`、`stage7-build.log`。

## 不在本轮完成范围内

DNSPod/阿里云 DNS、后台自动健康检查和故障摘除、DNS 自动恢复及跨进程互斥均未实现。NAT 拨号/监听地址分离与实际专线转发、多地址自动选路、成本实时调度、可编辑拓扑、统一告警、全站品牌、TOTP/会话撤销和正式构建部署验收仍待完成。未改动商业授权、数据库 schema 或 Agent 协议；未操作生产服务。旧安装脚本可能拉取原版上游镜像，不可直接用于覆盖生产面板。

## 官方 API 参考

- https://developers.cloudflare.com/api/resources/dns/subresources/records/methods/list/
- https://developers.cloudflare.com/api/resources/dns/subresources/records/methods/create/
- https://developers.cloudflare.com/dns/manage-dns-records/reference/ttl/
