# FLVX Plus Stage 8 — DNS 健康检查与受控故障切换

## 已实现

- 在现有隧道页增加折叠式健康监控：运行模式、固定入口、TCP 握手耗时、连续成功/失败次数、解析读取状态及最近检查时间。展开后每 30 秒读取主控状态；过期、读取失败和写入未确认的 DNS 状态不作为实时结论。`POST /api/v1/tunnel/dns-health/status` 仅管理员可读，不能触发任意地址探测或写入 DNS。
- 主控在原有后台任务生命周期中启动和停止独立监控器。默认关闭，观察模式只读，active 模式显式启用后才允许修改指定子域名。使用环境变量限定 2–16 个公网 IP、共同 TCP 端口、60–3600 秒 TTL；探测并发且每个连接超时 3 秒，不发送业务数据，不能验证 UDP、端到端转发、各地运营商可达性或应用层健康。
- 每 30 秒探测一次，连续成功/失败 3 次才稳定改变状态。进程重启清空探测计数并重新观察。每轮最多执行一次 DNS 写入，优先恢复稳定且本轮可达的缺失地址；只有同地址族的另一稳定健康地址已发布时才尝试摘除故障地址。所有入口异常时保留已有解析；如果最初就没有记录，也不会凭空创建故障记录。
- Cloudflare DNS 创建及删除 API：只管理专用子域名上与固定候选列表一致、DNS-only 且 comment 匹配实例标记的记录。发现未纳管、代理、重复、非候选地址、CNAME/NS 冲突时停止操作；不修改其他记录。删除前重新读取并比较记录；使用现有进程内发布锁；active 域名禁止原手动发布接口写入。DNS API 不提供此处所需的原子比较并删除，多主控和外部操作者仍可能竞争，必须独占专用域名。comment 是归属标记而非授权凭证。写入超时/失败不尝试逆向回滚，下轮重新读取。状态读失败时显示待核对。
- 未改变数据库 schema、Agent 协议、现有节点/转发规则、账号、商业授权或生产配置；旧版手动 DNS 发布和 IP 直连保留。

## 测试环境启用（仅独立测试服务器）

在 Stage 7 DNS Zone/Token 配置的基础上，先以观察模式验证实际入口端口。以下 IP 和域名为占位符，换成自己已授权的真实测试地址，不能用第三方公共服务做探测目标。

```dotenv
FLVX_PLUS_DNS_HEALTH_MODE=observe
FLVX_PLUS_DNS_HEALTH_NAME=health-test.example.com
FLVX_PLUS_DNS_HEALTH_IPS=<已授权入口IP1>,<已授权入口IP2>
FLVX_PLUS_DNS_HEALTH_PORT=30000
FLVX_PLUS_DNS_HEALTH_TTL=300
FLVX_PLUS_DNS_HEALTH_OWNER=
```

确认两个入口运行同一授权测试服务，端口一致；观察至少三个周期，验证主控探测结果与实际业务一致。若需试验自动管理，选**空白专用测试子域名**，设置唯一标记（`openssl rand -hex 16`），将 mode 改为 `active` 后重启测试主控。保留此标记，不要与其他主控共用；不要手工给生产记录加标记。所有旧的无归属解析不会被接管。环境文件应保护访问权限；Token 不经 UI，不应提交 Git。观察模式可使用只读 DNS Token，但手动发布及自动模式需要 DNS Edit。停用时把 mode 改为 `off` 后重启，已有 DNS 记录不会被清空。需要人工回滚时先停用控制器，再在 DNS 服务商确认记录及归属后处理。实际切换受探测位置、探测间隔、单轮写入限额、供应商 API、TTL 和客户端缓存影响；不是 90 秒内必然恢复，也不能迁移旧连接。禁止直接在生产使用未完成全量验收的开发版。

## 实际验证结果

- `bash plus-tests/test-plus.sh`：83 个顶层测试全部通过（66 Go + 17 Node/TS），Go race 检测已启用。其中新增 8 个测试：连续故障摘除/恢复及全故障保留、观察及非归属记录保护、地址族最后一条记录保护及供应商失败、配置漂移及重启、真实本地 TCP 握手和闭端口、配置与状态接口权限、Cloudflare DELETE 模拟 HTTP 请求、禁止手动写入自动管理的域名。
- 新增测试的调度状态采用注入的探测结果，不是整套 Agent 故障实测；真实 TCP 测试仅连接回环服务；Cloudflare 调用使用本地 HTTP 模拟，不调用真实账号，不改公网 DNS。原权限中间件及 DNS JWT 测试仍在回归套件内；新增状态接口测试为注入的管理员判定，不代表全主控路由已编译验证。
- 权重配置回归：350 次真实本地 TCP 连接，原 GOST 随机权重选择器结果 247:103（设置 5:2）。不是完整 Agent 吞吐测试。
- 两个 TSX 文件通过 TypeScript transpileModule 语法检查；尚未进行完整前端类型检查、构建或真实浏览器验收。
- 尝试完整 handler 包测试，Go 1.23.2 不符合源码 >=1.26.10 要求；Node 22.16.0，pnpm 和 Docker 缺失。没有完整面板启动、真实 Cloudflare、真实数据库、Agent 全链路联调结果。
- 日志：`plus-tests/stage8-health.log`、`stage8-regression.log`、`stage8-syntax.log`、`stage8-build.log`。

## 后续未完成

DNSPod、NAT 拨号/监听分离、多节点地址池自动选路、实际转发引擎的动态流量调度、可编辑拓扑、统一告警、全站品牌、TOTP/会话撤销、独立镜像和正式升级回滚。商业授权保持原样。当前版本不能部署到生产环境，旧安装脚本可能拉取上游原版镜像。

## 官方 API 参考

- https://developers.cloudflare.com/api/resources/dns/subresources/records/methods/create/
- https://developers.cloudflare.com/api/resources/dns/subresources/records/methods/delete/
