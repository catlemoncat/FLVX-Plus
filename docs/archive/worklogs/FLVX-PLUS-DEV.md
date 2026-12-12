# FLVX Plus · 第二阶段开发说明（开发源码，不可直接用于生产）

基线：用户上传 flvx-main.zip，commit f357b30500ef99a6cf45d18f0c8a1e1881826b57，2026-11-15 快照。

## 已完成

- 新主题「深海蓝 · 运维工作台」接入原有主题注册机制。保留默认/赛博朋克主题及原来的存储选择，设置→主题设置中手动选用；亮暗主题均可切换。新增主题不要求商业授权，不改变站名、Logo、Favicon、版权脚标授权。保留 LICENSE、LICENSE-APACHE、NOTICE。
- 仪表盘中文标题与指标样式调整，原有数据、卡片和操作均保留。
- 隧道管理中新增「链路容量规划」，默认收起，读取已有页面中的隧道和节点列表，不新增请求、不写库、不下发配置。按实际拓扑显示入口/每一跳中转/出口（端口转发仅入口），用户填写各节点同方向可用 Mbps 和最终目标带宽，计算各跳理想总量、最小瓶颈。未知不假设，重复节点去重并提示跨跳共享；离线需填写 0。仅为乐观上界，不代表真实吞吐或已开通聚合；不强制域名。
- 将第一阶段 8 种独立调度策略的 Go 代码和测试纳入 go-backend/internal/plus/scheduler。这个包尚未连接生产转发调用链，不能声称实际转发已支持新增策略。

## 源码审计结论

| 模块 | 上游现状 | 后续动作 |
|---|---|---|
| 商业版 | internal/license/keygen.go、handler/handler.go、jobs.go、config_access.go、前端 config/site.ts 与 pages/config.tsx。白标授权控制 app_name/app_logo/app_favicon/hide_footer_brand | 不伪造授权或解锁受保护品牌功能；新模块独立实现并保留版权 |
| 多节点隧道 | pages/tunnel.tsx 已包含 inNodeId、chainNodes、outNodeId | 保留结构，优先复用而非另建业务模型 |
| 调度 | GOST x/selector 已有 round/fifo/rand 等，rand 支持 metadata weight；handler/mutations.go 构建链时尚需验证权重配置贯通 | 后续增量字段和端到端测试后再启用 |
| 最优出口 | handler/tunnel_best_exit.go 已实现延迟/丢包评分和切换 | 复用，不另建低延迟引擎 |
| 内核转发 | internal/runtime/nftables 已存在 | 保留并验证策略/流量计量支持范围 |
| 续费与监控 | 原页面/API 已有相关能力 | 补充流量成本和容量数据，不重复开发 |

## 不变项与边界

无现有 API 修改，无数据库迁移，无原有转发、Agent、登录、权限、配额或商业验证逻辑修改。新 UI 仅为增量功能；还没有完整应用构建及回归验证，不能承诺所有原有功能均已验证。没有操作用户生产环境。源码包排除上游压缩包内的预编译 go-backend/cmd/paneld/paneld 文件，避免误用旧二进制；请从源码构建。其他上游安装/更新脚本原样保留，其中可能指向上游官方镜像；不能用其安装本修改版。正式分叉构建、镜像命名、升级隔离仍待完成。

## 测试

`bash plus-tests/test-capacity.sh`：6 个容量逻辑测试，使用 tsc 和 Node 内置测试工具，无第三方依赖。

`cd go-backend/internal/plus/scheduler && GO111MODULE=off GOTOOLCHAIN=local go test -race -v .`：独立调度单元测试（本地 Go 1.23.2 只用于隔离测试，不用于发布）。

完整测试结果见 `plus-tests/results.txt`。上游完整编译需要 Go 1.26.10+（排除上游列出的不安全版本），Node 22.23.4+/24.22.1+/26.12.1+ 对应分支及 pnpm 10.28.1。当前环境网络不可用，无法安装完整依赖。不要降低上游规定的安全版本以求编译通过。

在有依赖和正确版本的隔离开发机执行：

```bash
(cd go-backend && go test ./...)
(cd go-gost && go test ./...)
(cd go-gost/x && go test ./...)
(cd vite-frontend && corepack pnpm install --frozen-lockfile && corepack pnpm run build)
```

## 下阶段验收顺序

1. 正确工具链下通过上游基线/本分支编译、契约测试、UI 浏览器回归。
2. 在现有 chain 节点结构增加可选权重，确认持久化→API→下发→GOST metadata→Agent 实际连接分配；旧配置默认行为保持不变。nftables 需要分别验证，不支持时明确禁止或提示。
3. 连接级调度先加权，再引入健康状态、计数和流量配额；任何未知/过期数据须显式处理，逐步启用，已建立连接不迁移。
4. 增加地址池/专线管理与可选 DNS API，保留 IP 入口；使用前核实服务商和业务合规要求。DNS 变更需审计、手动确认与回滚。
5. 流量与成本调度、拓扑编辑器、探针与告警、独立镜像构建、数据库升级回滚和压力测试。旧业务不强制启用新模块。
