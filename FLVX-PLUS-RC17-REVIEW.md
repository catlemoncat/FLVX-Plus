# FLVX Plus RC17 — 交付后复核与修复记录

复核日期：2026-12-06。对象：`FLVX-Plus-final-delivery-RC17.zip`（SHA256SUMS 全部核对一致，1397 个源码文件）。

交付说明中承认 Stage 1–17 从未做过整体编译、类型检查和全量后端测试（开发环境 Go 1.23.2、无 pnpm、无 Docker）。本次复核在离线环境用符合 `go.mod` 要求的 Go 1.26.10、pnpm 10.28 和 Node 24 把这些步骤补齐，并修复发现的缺陷。

## 本次验证通过的项目

| 项目 | 命令 | 结果 |
|---|---|---|
| 后端编译（目标平台） | `GOOS=linux GOARCH=amd64 go build ./...` | 通过 |
| 后端静态检查 | `go vet ./...` | 通过 |
| 后端全量测试 | `go test ./...` | 全部通过（见下文 Windows 说明） |
| 前端依赖 | `pnpm install --frozen-lockfile`（离线） | 通过，lockfile 与 package.json 一致 |
| 前端类型检查 | `tsc --noEmit`（strict / noUnusedLocals / noUnusedParameters） | 0 错误 |
| 前端打包 | `vite build` | 通过 |
| 发布脚本与 compose | 人工审阅 `release/manage.sh`、`release/compose.yml`、`Dockerfile.*`、`nginx.conf` | 未发现缺陷 |

Windows 说明：`internal/panelupgrade` 原先直接调用 `syscall.Flock`（仅 Linux），导致后端在 Windows 上无法 `go build ./...`。第二轮（端到端测试）把文件锁拆到 `lock_unix.go`（`//go:build !windows`，行为与原来完全一致）和 `lock_windows.go`（直接返回"panel upgrades require a Linux/Docker host"，即在 Windows 上面板升级一律拒绝执行，fail closed）。现在后端在 Windows、Linux 上都能编译和 vet。`internal/panelupgrade` 与 `runtime/nftables` 的部分测试依赖 Linux（目录 fsync、`flock`、`sh`、Docker），在 Windows 上失败属预期，在 Linux CI 上应正常；其余全部包在 Windows 上测试通过。

端到端业务测试的过程、结果和第二轮修复见 `FLVX-PLUS-RC17-E2E.md`。

## 发现并修复的缺陷

### 1. 改密 / 撤销会话后同一毫秒内登录失败（后端，真实缺陷）

**现象**：`tests/contract/TestPlusAssetPlanContract` 在真实路由 + 真实 SQLite 下失败，改密后立即登录返回
`登录验证失败：请检查动态验证码或恢复码后重新尝试`，而该账号根本没有启用 TOTP。

**原因**：`handler.login`、`passkeyLoginFinish` 都要求 `issueAt(ms) > user.PasswordChangedAt`，否则直接按 TOTP 失败处理。而改密、启用/关闭 TOTP、恢复码重置、"撤销全部会话"都把 `password_changed_at` 写成 `time.Now()` 的毫秒值。当登录请求与这些写入落在同一毫秒（自动化客户端、前端连续请求、或时钟粒度较粗的系统），登录就会被误拒，且错误提示指向 TOTP，误导用户。原来的旧密码重散列分支（`PlusRehashLogin` 之后 `issueAt = updatedAt+1`）也有同样的"现在还没到那一毫秒就报错"的问题，只是被 bcrypt 耗时掩盖。

**修复**（`go-backend/internal/http/handler/`）：
- 新增 `plus_login_cutoff.go`：`plusLoginIssueTime(now, cutoff)` 返回严格晚于截止点的签发时间；若差距在 500 ms 以内就等到那一毫秒再签发，超过则视为时钟偏移/恢复备份，继续拒绝（fail closed）。
- `handler.go` 登录流程和 `passkey.go` 通行密钥登录改用该函数；截止点异常时返回新的提示 `账号状态刚刚变更，请稍后重新登录`，不再冒充 TOTP 错误。
- `plus_totp.go` 的 `plusRecoveryReset` 改为接收调用方的签发时间，与截止点校验保持一致。
- 安全性不变：JWT 的 `iat_ms` 依旧严格大于 `password_changed_at`，中间件的吊销判断未改；等待上限 500 ms，远期截止点不等待。

**新增测试**：
- `handler/plus_login_cutoff_test.go`：三个单元测试（已过截止点、同毫秒等待、远期拒绝且不等待）。
- `tests/contract/plus_login_cutoff_contract_test.go`：真实路由回归测试——截止点在未来 40 ms 时登录成功且签发的 token 能通过中间件；改密后立刻登录成功、旧 token 保持吊销；截止点在未来 30 s 时登录失败且不等待。

### 2. nftables handler 测试未关闭 SQLite（测试卫生）

`handler/nftables_runtime_test.go` 的 fixture 打开仓储后没有 `Close`，在 Windows 上 `t.TempDir()` 清理时报"文件被占用"，导致 40 余个测试被标记失败。加上 `t.Cleanup(r.Close)` 后全部通过；Linux 上原本不受影响。

### 3. 告警阈值面板读取失败后永久显示"正在读取配置…"（前端）

`vite-frontend/src/pages/node/plus-alert-thresholds.tsx` 初始 GET 没有 `catch`，网络异常时既不显示错误也无法重试，面板一直停在加载态。现在失败会显示错误并提供"重新读取配置"按钮。

## 复核中确认无问题的点

- 全部 Plus handler 与 `plus/*` 包、`repo`、`auth.Claims`、`model.User/Node/NodeMetric` 的签名互相一致；`jobsWG.Add(12)` 与后台 goroutine 数量一致；`dnsMonitor` 为 nil 时安全。
- 中间件 `requiresAdmin` 覆盖全部 Plus 管理接口；`/api/v1/public/plus-workspace` 正确跳过鉴权。
- `repo.IsPlusPrivateConfigKey` 阻止通过通用配置接口读写 Plus 私有键（contract 测试覆盖）。
- `FLVX_PLUS_RELEASE_MANAGED=1` 时上游自升级接口被拒绝。
- `go.sum` 覆盖 `go.mod`；`pnpm-lock.yaml` importers 与 `package.json` 一致。

## 仍未验证（需要 Linux + Docker 环境）

- `release/manage.sh` 的 build / install / backup / update / rollback 实际演练，以及 compose 启动。
- Agent 二进制在真实节点上的下发与连接。
- PostgreSQL 契约测试（`FLVX_POSTGRES_TEST_DSN`）。
- DNSPod / Cloudflare / Telegram 的真实账户联调。

## 复核过程留下的生成物

`vite-frontend/node_modules/` 与 `vite-frontend/dist/` 是本次构建生成的，重新打包交付时应排除。
