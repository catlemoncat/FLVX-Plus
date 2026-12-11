# FLVX Plus — 前端界面重设计说明

目标：把原来的「毛玻璃 + 壁纸」风格换成干净、易读的「实色运维控制台」风格。浅色和深色模式都支持，桌面端和手机端（H5）都已适配。

## v2：按原型 FLVX-Plus-preview.html 调整

v2 的改动会覆盖下面 v1 表格里的配色和侧边栏描述。

- **配色**：
  - 主色 `#176bde`，背景 `#f4f6fa`，文字 `#142238`，次要文字 `#65758a`，分隔线 `#e5eaf0`。
  - 深色模式：背景 `#0d1624`，卡片 `#142235`。
  - 辅色为青绿 `#0a9d8a`。
  - 去掉了背景光晕。
- **侧边栏**：
  - 深海军蓝 `#101e32`，选中项 `#24446c`。
  - 菜单分为三组：工作台、高级网络、运营管理。
  - 底部只显示版本号。
- **顶栏**：
  - 白色，高 68px。
  - 左侧是面包屑（例如「高级网络 > 链路画布」），右侧是「切换主题」按钮。
- **去掉来源**：侧边栏底部和登录页的「Powered by FLVX」GitHub 链接已删除。版本号和更新提示保留。
- **链路画布**（新增页面 `/topology`，在菜单「高级网络 → 链路画布」，仅管理员可见）：
  - **数据来源**：
    - 根据转发规则、隧道、节点自动生成。
    - 每 30 秒同步一次，也可以手动刷新。
    - 新增、暂停或删除转发后，画布会跟着变化。
  - **路径**：每条规则展开为：入口节点 → 中转节点… → 出口节点 → 目标地址（端口转发是入口 → 目标）。
  - **连线标签**：
    - 显示隧道名；端口转发显示「直转」，出口到目标显示「落地」。
    - 有隧道质量数据时，会附上延迟，例如「IX · 4ms」。
  - **连线状态**：运行中是青色流动虚线，已暂停是灰色虚线，节点离线或探测异常是红色。
  - **待命节点**：没有加入任何链路的节点，显示在「未加入链路的待命节点」分隔线下方。
  - **交互**：
    - 拖动空白处平移，滚轮缩放。
    - 可以拖动节点，位置保存在浏览器里；「重置布局」恢复自动排列。
    - 点击右侧的规则或画布上的节点，会高亮相关链路，其余变暗。
  - **代码**：
    - `pages/topology.tsx` 是页面。
    - `pages/topology/graph.ts` 是纯函数，负责建图和分层布局。
    - 没有引入新依赖。

### v2.1 优化

- **生产构建开启压缩和 tree-shaking**：
  - 前端产物从约 4.6 MB 降到约 1.9 MB，PWA 预缓存也从 4675 KiB 降到 1925 KiB。
  - 需要排查问题时，用 `FLVX_DEBUG_BUILD=1` 构建，可得到未压缩、带 sourcemap 的版本。
  - PWA 主题色同步改为新主色 `#176bde`。
- **手机端画布入口**：在「我的 → 管理菜单」第一项和 H5 顶栏的画布图标都可以进入。
- **连线按质量着色**：
  - 延迟 ≥ 150ms 或丢包 ≥ 5% 的运行中链路显示为黄色，流动变慢。
  - 有丢包时，标签附带「丢包 x%」。
  - 鼠标悬停在标签上，可以看到延迟、丢包、经过的规则数。
  - 阈值定义在 `pages/topology/graph.ts` 的 `SLOW_LATENCY_MS` 和 `SLOW_LOSS_PERCENT`。
- **登录页**：移除了多余的 `min-h-[86vh]`。

### v2.2 画布可操作 + 流量

- **从画布直接操作**：
  - 点击**节点**：显示 IP、版本、流量；「编辑节点」会跳到节点页，并打开该节点的编辑弹窗。
  - 点击**连线**（线或标签都可以）：显示状态、延迟、丢包、流量，以及经过的隧道。每条隧道都可以一键「诊断」或「编辑」。
  - 点击右侧**规则**：显示「暂停/恢复」（在画布内完成）、「诊断」「编辑」（跳到规则页并打开对应弹窗）。
- **深链**：
  - 格式为 `/forward|/tunnel|/node?focus=<id>&action=edit|diagnose`，节点页只支持 `edit`。
  - 实现在 `hooks/useFocusAction.ts`。
  - 目标页加载完数据后会自动打开弹窗，然后清掉参数，刷新页面不会重复打开。
- **流量**：
  - 连线粗细按经过规则的累计流量（对数比例）变化。
  - 实时速率由两次同步之间的流量差算出，同步间隔改为 15 秒。显示在：
    - 连线标签
    - 节点卡片
    - 规则列表
    - 顶部「实时速率」
  - 打开画布后的第一次同步只能作为基准，所以会先显示「采样中」。
- **其他**：
  - 箭头大小固定，不随线宽放大。
  - 窗口宽度小于 1500px 时隐藏图例，避免遮挡缩放按钮。

### v2.6 自有发布源、一键安装、二轮审计修复（2026-12-11）

**发布与分发全部收回本仓库**

- 后端新增 `release_source.go`：GitHub 发布源改为 `FLVX_GITHUB_REPO`（默认 `catlemoncat/FLVX-Plus`），加速代理 `FLVX_GITHUB_PROXY_URL` / `FLVX_GITHUB_PROXY_ENABLED` **默认关闭、无内置第三方地址**；面板「GitHub 加速」设置优先，开启但未填地址视为关闭。移除所有 `Sagit-chu/*`、`gcode.hostcentral.cc` 硬编码。
- `install.sh`：仓库指向本项目，`maybe_proxy_url` 只在显式提供 `PROXY_URL` 时走代理，交互默认直连；`curl` 退出码不再被忽略；下载 → 校验 → **冒烟测试（`-V`）** → 停服务 → 保留 `flux_agent.old` → 替换 → 启动后 10 秒内未运行自动回滚。
- `panel_install.sh` 重写为本项目的一键安装：安装缺失的 git/curl/Docker/Compose → 克隆到 `/opt/flvx-plus` → 调用 `deploy.sh`；支持 `FLVX_DIR` / `FLVX_BRANCH` / `PROXY_URL` / `LOW_MEMORY=1` 与菜单（安装 / 更新 / 状态 / 日志 / 备份 / 卸载）。
- 新增 `.github/workflows/release.yml`：推送 `v*` 标签构建 amd64/arm64 Agent + `.sha256` + 固定版本号的 `install.sh` + Compose 文件发布到 Release，并推送 `ghcr.io/catlemoncat/flvx-plus-backend|frontend` 多架构镜像。`docker-compose-v4/v6.yml`、`panelupgrade` 校验的镜像名、默认容器名（`flvx-plus-backend`）、部署目录（`/opt/flvx-plus`）同步改为本项目。
- 前端 `VITE_GITHUB_REPO`、版本页脚回退地址、`doc/`、`mkdocs.yml`、`skills/flvx-api/package.json`、`NOTICE` 全部指向本仓库；删除上游发布工作流副本与 issue 模板。README 重写。

**Agent 升级链路**

- 面板：`fetchGithubAgentChecksums` 失败不再返回 nil（那会让 Agent 信任镜像站提供的校验文件），而是**拒绝升级**并说明原因；GitHub 分发路径同样校验版本号格式；批量升级去重节点 ID。
- 面板：`plusAgentBaseURL` 读取「网站配置 → 面板地址」中的 `https://` 前缀（`panelAddressScheme`），不再只认 443 端口；`FLVX_PLUS_AGENT_BASE_URL` 仍优先。
- Agent：升级前 `preflightAgentUpgrade` 检查安装目录可写（非 root 直接给出明确错误）并提前解析服务管理器；重启脚本在 `start` 后等待 3 秒检查 `is-active` / `status`，失败则换回 `.old` 并重启（退出码 70），避免节点因坏二进制长期离线。

**第二轮独立逻辑审计修复**

- 后端：节点重连竞争——旧连接清理只在**没有新会话接管**时才写 `status=0`、广播离线；待答命令按连接归属失败（`pendingRequest.conn`），不会误杀新连接上刚下发的命令。
- 后端：本地运行时重部署改为三态结果（成功 / 可重试 / 永久失败）；永久失败（端口已被占、目标不存在）不再每 30 秒重放整个节点，可重试失败最多 10 次。
- 后端：续费周期 `advanceByMonths` 按目标月末对齐并从原锚点逐步计算（1/31 → 2/28 → 3/31，不再漂到 3/3）；写回带 `expiry_time = 旧值` 条件，管理员手改不会被覆盖。
- 后端：备份导入不再覆盖节点在线状态 `status`（在线节点导入后被标离线会抑制重连重部署）。
- 前端：公开品牌配置缓存加代际计数，`invalidatePublicBrandConfigs()` 在品牌保存、配置导入、退出登录时调用，进行中的旧请求结果不再写入缓存；节点监控图表加请求序号防止切换节点后旧响应覆盖；备份导入时管理员选择的类别优先于文件内的 `types` 字段，导入系统配置后自动重载页面与站点配置；`use-node-realtime` 手动重连前清理挂起的重连定时器。
- `deploy.sh`：`restore` 先校验压缩包含 `gost.db`、自动备份当前数据、解压到临时目录成功后再替换；`ensure_agent` 在子 shell 中构建，Agent 构建失败不再中断面板部署；预编译模式缺 arm64 产物给出警告；修正发布顺序注释。
- 新增测试：`release_source_test.go`（默认发布源、代理默认关闭、scheme 推导、校验值取不到即拒绝）、`renewal_cycle_test.go`（月末对齐）；安装脚本回归测试改为校验「默认直连、显式开启代理、`panel_install.sh` 指向本项目」。

**验证**：`go build/vet/test`（handler、ws、repo 通过；panelupgrade 与 socket 的 Windows 专有失败同 v2.5）、`go-gost/x` service/api/socket 通过（socket 仅 Windows 无 /bin/sh 的 3 个用例失败）、`tsc --noEmit`、`vite build`、`bash test-install-scripts-proxy.sh` 全部通过；重启脚本在 Git Bash 下用假服务管理器验证了健康 / 失败回滚两条路径。真实 Linux 节点的升级 / 回滚仍待线上验证。

### v2.5 审计修复、低内存部署、备份兼容验证

对 v2.4 做了一轮代码审计（后端、Agent、脚本、前端），把确认的问题全部修掉，并用真实数据库备份验证了导入兼容性。

- **后端（`go-backend`）**
  - 命令 `requestId` 改为 `节点ID_纳秒_进程内自增序号`（`internal/ws/server.go`）：同一节点在同一时钟刻度内下发两条命令时不再撞号，Agent 的防重放也不会误拒第二条命令（契约测试偶发失败的根因）。
  - 节点续费周期按面板本地时区（`TZ`，默认 Asia/Shanghai）计算（`repository_mutations.go` `advanceByMonths`）：按 UTC 计算会把"每月 1 日 00:00"归到上月，锚点逐周期后移。
  - 节点上线/重试时的节点查询区分"节点已删除"和"数据库瞬时错误"（`upgrade.go`、`control_plane.go`）：瞬时错误最多重试 5 次，不再让刚重启的 Agent 空着没有转发。
  - 批量升级接口改用统一的 `decodeJSON`（限制请求体大小、拒绝未知字段）。
  - Agent 产物 `VERSION` 改为白名单校验 `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`；下发 Agent 二进制时解除 2 分钟写超时，慢链路节点不会下载到一半被切断（`plus_agent_release.go`）。
  - 单项配置更新允许把 Cloudflare 密钥清空（`handler.go`）。
  - 流量上报去重：Agent 每批带 `X-Flvx-Flow-Batch`，面板按（节点，批次）记 15 分钟（`acceptFlowUploadBatch`），响应丢失后的重传只计一次；没有该头的旧 Agent 行为不变。
  - 删除无调用的 `GetLastStatisticsFlowTotal`。
- **Agent（`go-gost/x`）**
  - 批量配置回滚先 `Close()` 当前服务再注销并等待 500ms 后恢复旧服务（`api/config_service.go`）：原来旧服务因端口仍被占用而起不来，流量走在一个已注销、不计费的服务上。
  - 流量上报改为"同一批数据重试到被确认为止"（`service/global_traffic_manager.go`）：重试批次 ID 与内容不变，新流量进入下一批；恢复了 v2.4 被删掉的基线测试并新增批次测试。
  - 旧版 `?secret=` URL 鉴权只在面板明确返回 HTTP 4xx 时才回退（`socket/websocket_reporter.go`）；网络错误、5xx 不再把密钥写进 URL。
  - 自升级下载：专用 HTTP 客户端（整体 15 分钟、响应头 30 秒超时），大小上限 512 MiB，校验文件单独 30 秒超时（`socket/upgrade_http.go`）。
  - 防重放表满 20000 条时淘汰最早到期的十分之一，而不是整表清空（`socket/replay_guard.go`）。
  - 修正 `upgrade_test.go` 中的数据竞争（`atomic.Bool`）。
- **脚本**
  - `install.sh`：先下载并校验新二进制，再停旧服务；`curl` 加 `-f`，HTTP 错误页不再被当成二进制写入。
  - `deploy.sh` / `release/manage.sh` 发布 Agent 产物时先换 `.sha256` 再换二进制，最后换 `VERSION`。
  - 低内存服务器支持（见 `DEPLOY.md` 七点五）：`vite-frontend/Dockerfile.prebuilt`（只打包本机已构建的 `dist/`）、`FLVX_FRONTEND_DOCKERFILE`、`FLVX_PLUS_AGENT_PREBUILT=1`（使用本机交叉编译好的 `./agent` 产物）。
- **前端（`vite-frontend/src`）**
  - 新增 `hooks/use-visible-interval.ts`：页面不可见时暂停轮询，回到前台立即刷新一次。应用到节点监控（5 s / 15 s）、告警总览、持续告警历史、监控页、节点页轮询回退。
  - 公开品牌配置请求去重（`config/site.ts`）：同一时刻的并发调用共享一次请求，结果缓存 15 秒；`getCachedConfigs` 也合并并发调用。
  - 节点页实时 WebSocket 构造失败（URL 非法、混合内容被拦）时立即切到轮询并稍后重试（`use-node-realtime.ts`）。
  - `nginx.conf` 访问日志改用去掉查询串的 `$request_uri`，既不记录 `?secret=`，又保留真实的 SPA 路由。
- **文档**：`DEPLOY.md` 新增节点时钟同步（NTP，误差 5 分钟内）与 `FLVX_PLUS_AGENT_BASE_URL` 的说明和对应常见问题。
- **验证**：后端 `go build`/`go vet`/`go test ./...` 通过（`internal/panelupgrade`、`internal/runtime/nftables` 两个包在 Windows 上因依赖 Linux shell 一直失败，在未改动的服务器代码树上同样失败，与本轮无关）；Agent `service`/`api` 通过，`socket` 仅剩 3 个 Windows 专有失败（同样在未改动代码树上失败）；前端 `tsc --noEmit` 与 `vite build` 通过。
- **备份导入兼容**：用一份真实的 FLVX 导出（1 用户、10 节点、12 隧道、70 转发、8 配置）导入全新实例：节点（含密钥、到期时间、续费周期）、隧道（含多跳链路、探测目标、IP 偏好）、转发（含多节点端口、流量计数）、配置全部一致，再导出与原备份逐项相同（导出只多出空的 `connectIp/dialIp/dialPort/listenIp` 字段）。导入用户会用备份里的管理员替换 ID 为 1 的当前管理员，旧账号与所有已登录会话随即失效；备份里的 `ip` 配置仍指向旧面板地址，导入后必须在「系统设置」改成新面板的后端地址，节点才能上报。

### v2.4 全浅色主题、外观切换、自定义品牌

- **全浅色主题「浅色 · 清爽」**（`themes/light-clean`）：白色侧栏、浅灰画布。侧栏颜色从写死值改为 CSS 变量（`--sidebar-*`，定义在 `styles/globals.css`），其他主题也可以覆盖。链路画布保持深色网络图风格。
- **外观切换菜单**（`components/appearance-menu.tsx`）：电脑端顶栏「外观」按钮、手机端顶部图标，可选：
  - 浅色：全浅色界面；
  - 经典：深蓝侧栏 + 浅色内容区（原默认）；
  - 深色；
  - 跟随系统。
  选择保存在浏览器本地，刷新后保持。系统设置页的「主题设置」也能选「浅色 · 清爽」。
- **自定义品牌**（站点名称、导航 Logo、浏览器标签图标）：
  - 在「系统设置 → 品牌设置」中修改，管理员即可使用，不再需要上游 FLVX 商业授权（本项目为 GPLv3，允许修改）。
  - 隐藏页面底部 FLVX 版权信息仍需上游商业授权，原作者署名默认保留。
  - 站点名称最多 32 个字符，不能含 `<`、`>` 或换行；未设置时（数据库初始值 `flux`）显示「FLVX」。
  - 保存后侧栏、手机顶栏、标签页标题和图标立即更新，登录页通过公开配置接口同步显示。
  - 后端：`brandKeyRequiresLicense` 只拦截 `hide_footer_brand`；测试 `TestPublicBrandConfigUsesOwnBrandWithoutCommercialLicense`、`TestConfigUpdateBrandWithoutCommercialLicense`。
### v2.3 大规模、共享布局、普通用户、可视化隧道编辑、颜色统一、一键部署

- **大规模可读性**（`pages/topology.tsx`、`pages/topology/graph.ts`）：
  - 同一个节点后面的目标地址超过 4 个时，只画流量最大的 3 个，其余折叠成「+N 个目标」卡片；点开可查看全部地址并「在画布上展开」，顶部「收起目标」可恢复。
  - 右下角**小地图**：显示全部卡片和当前视野，点击或拖动可快速移动视图（手机宽度下隐藏）。
  - 顶部**筛选**：按隧道、按用户（仅管理员）。筛选时不显示待命节点，统计数字也只算筛选结果。
  - **拖动性能**：拖动和平移每帧最多更新一次（requestAnimationFrame）；节点卡片、连线、标签改为 memo 组件，位置没变的卡片复用同一个 Box 对象，拖动时只重绘被拖的卡片和相连的连线。
- **布局保存到服务器**：
  - 新接口 `POST /api/v1/topology/layout/get`、`/api/v1/topology/layout/save`（`go-backend/internal/http/handler/plus_topology.go`），存于 `vite_config` 表。
  - 管理员共用一份（`plus_topology_layout:admin`），普通用户各自一份（`plus_topology_layout:user:<id>`）；这些 key 不在公开配置白名单里。
  - 校验：最多 2000 条、key ≤ 300 字符、坐标必须是有限数且绝对值 ≤ 1e6，请求体 ≤ 512 KB。
  - 前端拖动结束 0.8 秒后保存；服务器不可用时退回本机 localStorage，顶部显示「布局仅保存在本机」。服务器还没有布局时，会把本机旧布局迁移上去。
- **普通用户也能用画布**：
  - 新接口 `POST /api/v1/topology/graph` 一次返回画布数据：管理员拿全部；普通用户只拿**自己的**规则、这些规则经过的隧道（只有名称/类型/状态/节点 ID）和节点（只有名称/状态），质量数据去掉了节点 IP 和原始错误信息。单元测试 `plus_topology_test.go` 检查不会泄露 IP、版本和别人的规则。
  - 菜单、手机端顶部按钮、「我的」页都对普通用户显示「链路画布」；普通用户看不到编辑节点、诊断/编辑隧道等管理员操作，节点卡片不显示 IP。
- **隧道表单里的可视化编辑**（`pages/tunnel/components/topology-editor.tsx`、`topology-inspector.tsx`、`pages/tunnel/topology.ts`）：
  - 与链路画布同一风格：入口 → 中转… → 出口 → 目标，按列排布，连线带流动动画。
  - 可以添加/删除节点、拖动节点到其他阶段或调整顺序（触屏用卡片右上角的拖动柄，也支持键盘方向键）、添加/删除/调整中转跳；点卡片查看协议、策略、权重、NAT 等详情。
  - 改动只是草稿，与下方表单同步，点「更新」才会保存。
- **全站颜色统一**：旧的蓝/靛/紫色写死值改成主题色 token（primary / secondary / default / content1），补齐了深色模式下缺失的 `dark:hover:` 背景；修复了深色模式下 Toast 一直是白底的问题。图表的多色数据序列保持不变。
- **Docker 一键部署 + GitHub**：根目录新增 `docker-compose.yml`、`deploy.sh`、`.env.example`、`DEPLOY.md`、`.gitattributes`、`go-backend/.dockerignore`；`.gitignore` 不再忽略自身，并排除 `.env.*`、备份和测试输出。详见 [DEPLOY.md](DEPLOY.md)。

## 设计要点（v1）

| 项目 | 之前 | 现在 |
|------|------|------|
| 背景 | 风景壁纸 `/images/bg-*.jpg` | 中性灰底（`--background`），顶部有一层很淡的靛蓝/青色光晕 |
| 卡片 / 弹窗 | 半透明渐变 + `backdrop-filter` 模糊 + 24px 圆角 | 实色 `bg-content1`、1px 边框、细阴影、12px 圆角 |
| 主色 | 蓝 `#2563eb` | 靛蓝 `#4f46e5`；辅色改为青 `#0891b2` |
| 按钮 | solid 实际上是 10% 淡色 + 模糊，主按钮不突出 | solid 是真正的实色；flat 是可读的浅色底；「新增」类按钮统一为实色主按钮并带 + 图标 |
| 标签（Chip） | `color="default"` 会错误地显示成实心蓝色；flat 变体无效 | 每种颜色 × 变体（solid / flat / light / bordered / dot）都有独立配色 |
| 侧边栏 | 悬浮的半透明圆角面板 | 贴边实色侧栏、lucide 图标、选中项靛蓝底色 + 左侧指示条，底部有明暗模式切换和折叠按钮 |
| 表格 | 透明表头、大写字母、白色半透明悬停 | 浅灰表头、细分隔线、中性色悬停 |
| 输入框 | 灰底 | 白底，聚焦时边框变主色并带 3px 浅色光圈 |
| 卡片网格 | 最多 5 列，名称经常被截断 | 1 / 2 / 3 列（≥1700px 时 4 列），名称可读，悬停时显示完整名称 |

## 顺带修复的问题

1. **深色模式下 `dark:` 样式不生效**：Tailwind v4 的 `dark:` 默认跟随系统的 `prefers-color-scheme`，而应用是在 `<html>` 上切换 `.dark` 类。`globals.css` 里加了 `@custom-variant dark (&:where(.dark, .dark *));`，现在所有 `dark:` 样式都跟随应用内的切换。
2. **退出登录后白屏**：退出后要刷新页面才能看到登录页。原因是路由切换动画（`AnimatePresence mode="wait"`）在等待旧页面的退出动画，而旧页面此时已经变成了重定向，退出动画永远结束不了。现在会话失效时会整页跳转到 `/`。用原始版本的布局也能复现这个问题，所以它在重设计之前就存在。
3. **`bg-content2` 等颜色类未定义**：多个 Plus 面板用到的 `content2/3/4`、`default`、`*-950` 没有映射到 Tailwind，所以这些面板没有背景色。现在都已补上。
4. **没写颜色的 `border` 显示成深色线**：Tailwind v4 中不写颜色的 `border` 默认使用 `currentColor`。现在在 base 层把默认边框色设为 `--border`。

## 改动的文件（`vite-frontend/src/`）

- 设计变量：
  - `styles/globals.css`：新的颜色变量、`surface` 工具类、滚动条样式、背景、深色模式变体。
  - `styles/tailwind-theme.pcss`：新增 content2-4、default、sidebar、`*-950`、`*-foreground` 的映射。
- 主题：`themes/default/index.ts`。默认主题不再重复定义变量，直接使用 `globals.css` 里的。
- 基础组件：
  - `components/ui/`：`card.tsx`、`button.tsx`、`dialog.tsx`、`input.tsx`
  - `shadcn-bridge/heroui/`：`button.tsx`、`chip.tsx`、`input.tsx`、`table.tsx`、`navbar.tsx`
- 布局：
  - `layouts/admin.tsx`：新侧边栏，增加明暗切换。
  - `layouts/h5.tsx`：新顶栏，增加明暗切换。
  - `layouts/h5-simple.tsx`
- 页面：
  - 用实色样式替换原来的毛玻璃 class：`dashboard`、`forward`、`tunnel`、`node`、`user`、`group`、`limit`、`monitor`、`config`、`node/monitor-view`、`node/tunnel-monitor-view`、`dashboard/components/*`。
  - 登录页 `index.tsx`：配色改为靛蓝。
- `App.tsx`：修复退出登录后的白屏。

## 兼容性

- 主题系统没有改动：「运维控制台」「赛博朋克」等主题仍然可以在设置里切换。用户自定义的背景（`has-custom-bg`）和 `theme` 背景（`has-theme-bg`）也照常生效。
- 只改了界面，没有改 API 和业务逻辑。
- 构建：`tsc --noEmit` 和 `vite build` 都通过。

## 验证方式

在本地的 E2E 环境（panel 与 fake agents）里，用浏览器逐页检查了以下内容：

- 浅色模式下的页面：仪表盘、转发规则、隧道、节点、用户、监控、设置、登录页。
- 深色模式下的页面：仪表盘、转发规则、节点、「新增节点」弹窗。
- 手机宽度（375px）下的 H5 布局，浅色和深色两种模式。
- 退出登录 → 回到登录页 → 重新登录。
