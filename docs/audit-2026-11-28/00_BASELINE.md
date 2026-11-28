# 00_BASELINE — HiveMtk 用户端基线确认

- 审计对象：`hivemtk/`（用户端仓库，Go 1.26 后端 + Vue 3 工作台）
- 仓库提交：`46aa8411be2d81db8ab8707aaaef866e8d56446f`（2026-11-28 08:12:47 +0800）
- 前端构建号：`46aa8411b-1795831382980`（`user-web/dist/version.json`）
- 工作树：`git status --short` 空（审计开始时无未提交改动）
- 时间：2026-11-28 09:55–10:20 CST

## 1. 项目类型与包管理器

| 层 | 证据 | 结论 |
|---|---|---|
| 后端 | `user-server/go.mod:1` `module hivemtk-user`、`go 1.26.0` | Go module；本机 go1.27.0 可用 |
| 前端 | `user-web/package.json:1` `hivemtk-user-web`、`"type":"module"` | npm + Vite 8 + Vue 3 |
| 数据库 | `hivemtk/.env` `DB_PORT=8202`、`REDIS_PORT=8203`；`docs/LOCAL-ENV.md` | 便携 PostgreSQL 16.10 + Redis 8.10.3（非 Docker） |
| 编排 | `Makefile:119` `db-up: docker compose up -d` | 有 Docker 目标，但本机无 Docker（`docs/LOCAL-ENV.md` 硬约束） |

## 2. PRODUCT_ENTRY 探测

| 证据 | 内容 |
|---|---|
| `README.md:140-160` | 「5 分钟跑起来」：`make dev` → `http://localhost:8204`；`cd user-web && npm run dev` → `http://localhost:8211` |
| `user-web/vite.config.js:334-348` | `server.port = 8211`；`/api` 代理到 `http://localhost:8204` |
| `user-server/internal/config/ports.go:13` | `DefaultListenPort = "8204"` |
| `user-server/cmd/api/main.go:125` | `utils.LoadDotEnv(".env")`，需在仓库根启动二进制才会加载 `.env` |

**判定**：产品入口为用户端工作台 `http://127.0.0.1:8211/#/login`，后端 API `http://127.0.0.1:8204`。依据为 README Quick Start + Vite 端口/代理配置 + `ports.go` 单一端口源。

## 3. TEST_CMD 探测

| 范围 | 命令 | 证据 |
|---|---|---|
| 前端单测 | `cd user-web && npm test` | `package.json` `"test":"vitest run"`；`vitest.config.js` include `tests/unit/**` |
| 前端 E2E | `cd user-web && npm run test:e2e` | `package.json` `"test:e2e":"playwright test"`；`playwright.config.js` baseURL 8211 |
| 后端 | `cd user-server && go test ./... -count=1 -p 1 -timeout 1800s` | `Makefile:514` `test-go` |
| 后端快测库 | 测试库固定 8217 | `user-server/internal/pkg/testutil/testdb.go:151-173`；`Makefile:571` |

本机无 Docker，`test-db-fast-up` 不可用；本次用便携实例 `C:\Users\xiaohp\hivemtk-runtime\pgdata-test` 在 8217 启动，并以
`POSTGRES_TEST_HOST=127.0.0.1 POSTGRES_TEST_PORT=8217 POSTGRES_TEST_USER=admin POSTGRES_TEST_PASSWORD=<.env POSTGRES_PASSWORD>` 注入。

## 4. 基线测试原始输出

### 4.1 前端全量单测（PASS）

```
> hivemtk-user-web@0.0.0 test
> vitest run

 Test Files  152 passed (152)
      Tests  1370 passed (1370)
   Start at  10:03:03
   Duration  551.87s (transform 30.23s, setup 0ms, import 609.92s, tests 409.30s, environment 490.53s)
```

退出码 0。日志：`audit-web-vitest.log`（仓库根，未入库）。

### 4.2 后端 `internal/router`（首次：环境失败）

未导出测试库口令时，171 处用例统一失败（节选）：

```
--- FAIL: TestSSORoute_Callback_MissingCode (0.00s)
    sso_routes_test.go:308: 测试库配置未通过安全门（未发起任何连接）：test password is missing; set POSTGRES_TEST_PASSWORD or POSTGRES_PASSWORD
FAIL	hivemtk-user/internal/router	8.937s
```

按 `CLAUDE.md` 口径（环境失败不是代码缺陷）补 8217 测试库后重跑。

### 4.3 后端 `internal/router`（第二次：代码/契约失败）

```
--- FAIL: TestSetup_SelectedBridgeRoutesRegisteredExactlyOnce (0.10s)
    bridge_assembly_routes_test.go:54: GET /api/channelbus/selector-health 注册 0 次，期望恰好 1 次
    bridge_assembly_routes_test.go:85: 旧路径 /api/bridge/selector-health 仍被注册（要求删除，不保留兼容）
--- FAIL: TestChatPublicMessageContentNotMasked (0.28s)
    chat_public_body_integrity_test.go:97: 发消息回 HTTP 500:
--- FAIL: TestRBACMenuGrants_TreeAndCapabilityFollowRoleGrants (0.42s)
    menu_grant_e2e_test.go:211: admin 菜单树与注册表全量不一致：树=...（仅 119 个 key）
--- FAIL: TestRouterSetup_NoBridgeRepoConstructionLeft (0.00s)
    message_routes_assembly_test.go:54: router.go 里 repository.NewMessageHubRepositoryWithDB( 残留 1 次，期望 0：已迁 app/bridge_wiring.go
--- FAIL: TestRouteGuardChain_AnonymousSurfaceIsExactlyTheAllowlist (0.32s)
    route_policy_gate_test.go:298: 有 10 条 live 路由链上没有身份守卫，却不在匿名清单里：[POST /api/channelbus/gateway ... GET /api/channelbus/ws ...]
--- FAIL: TestAnnotationsMatchLiveRoutes (3.12s)
    route_surface_consistency_test.go:278: 接口注解声明了路由表里不存在的端点（1/1346 条）：
          ..\..\internal\controller\bridge_selector_health.go:95 宣称 GET /api/channelbus/selector-health，路由表里没有
FAIL	hivemtk-user/internal/router	34.536s
```

**基线判定：后端 router 包 RED（6 项既有失败，均可独立复现）**，前端全量 GREEN。此 RED 为审计前既有状态，不是本轮改动引入；作为 STAGE 1 风险输入与 STAGE 2 机器类 AC 候选。

## 5. 线上可达性清单（只读）

| 目标 | 方式 | 结果（2026-11-28 10:05 CST） |
|---|---|---|
| `https://xapptool.cn/` | `curl -I` | HTTP 200，nginx，`Last-Modified: Thu, 26 Nov 2026 12:02:29 GMT` |
| `https://work.xapptool.cn/` | `curl -o /dev/null` | HTTP 200（用户端工作台首页） |
| `https://work.xapptool.cn/api/health` | `curl` | 200 `{"code":0,"message":"ok","data":{"status":"ok"}}` |
| `https://work.xapptool.cn/healthz` | `curl` | 200 |
| `https://work.xapptool.cn/version.json` | `curl` | `buildId=a0725250e-1795785173858`，`buildTime=2026-11-27T13:13:00.825Z` |
| `https://xapptool.cn/api/health` | `curl` | 返回 user-web 的 HTML（该域 `/api` 未反代到 user-server，nginx SPA 回落） |
| 线上登录后接口 / UI | — | **UNREACHABLE**：无线上账号，按 R10 不尝试猜测或使用凭证 |
| `http://101.35.252.112:8204/healthz` | `curl` | 连接超时（12s）——API 未直接暴露公网 |

**DRIFT-01（线上 vs 本地版本）**：线上 `a0725250e`（11-27 13:13 构建）落后本地 `46aa8411b`（11-28 01:51 构建）；线上缺失本地最新 2 个提交（`15b78ca5e`、`46aa8411b`）。线上样本只用于结构与可用性对照，不用于证明本地新行为。

## 6. 本地运行环境与观察能力

已拉起（审计开始时 8202/8203/8204/8211 均无监听）：

| 服务 | 进程/端口 | 状态 |
|---|---|---|
| PostgreSQL 16.10（user_db） | 8217 测试库 + 8202 业务库 | 8217 `admin` 登录成功；8202 `hivemtk_app` 登录成功 |
| Redis 8.10.3 | 8203 | LISTENING |
| user-server（本轮源码构建） | 127.0.0.1:8204 | 启动成功；`GET /healthz` 200 |
| user-web Vite | 127.0.0.1:8211 | `VITE v8.3.5 ready`；登录页 HTTP 200 |

`GET /health` 原始响应（本地）：

```json
{"code":50301,"message":"service degraded","data":{"checks":{
 "database":{"error":"","status":"ok"},
 "embedding":{"error":"embedding unreachable: Get \"https://caiosiq-bge-m3-embeddings-v3.hf.space\": context deadline exceeded","status":"down"},
 "inference":{"error":"no healthy LLM provider","status":"down"},
 "redis":{"error":"","status":"ok"}},"status":"degraded"}}
```

外网推理端点探测：`https://caiosiq-bge-m3-embeddings-v3.hf.space` 12s 超时（HTTP 000）。本地未部署 llama.cpp 推理栈（`docs/LOCAL-ENV.md` 硬约束）。

**观察手段（实际可观察）**：

| 手段 | 能力 | 证据 |
|---|---|---|
| Playwright Chromium 1228 | 导航、点击/输入、aria snapshot、截图、网络响应 | `%LOCALAPPDATA%\ms-playwright\chromium-1228`；已成功截取登录页 |
| 登录页 aria 快照 | 文案、可交互元素 | `heading "欢迎登录系统"` / `textbox "用户名"` / `textbox "密码"` / `button "登录"` |
| curl + HttpOnly Cookie 会话 | 直接校验 API 状态码与 JSON 结构 | admin 登录 200；`/api/menus` 200 |
| 数据库只读查询 | 核对写入结果/种子数据 | `psql` 已连 8202/8217 |
| 服务端日志 | 启动、迁移、路由注册、运行时错误 | `audit-server.log` |
| 前端/后端测试 | vitest、go test、Playwright | 见 §4 |

## 7. 已知不可达区域（进入 STAGE 3 前的显式清单）

| 区域 | 分类 | 原因与尝试证据 |
|---|---|---|
| 线上登录后 UI/业务接口 | UNREACHABLE | 无线上凭证；`work.xapptool.cn/api/health` 仅匿名面可达。R10 禁止猜测/复用他方凭证 |
| LLM 生成 / Embedding / Rerank 相关验收 | UNREACHABLE（本地） | 本地 `/health` inference/embedding=down；HF 端点 12s 超时；本机按 `docs/LOCAL-ENV.md` 不部署推理栈 |
| 真实渠道收发（抖音/企微/WhatsApp 等） | UNREACHABLE | 需真实账号/浏览器扩展登录态，本机未配置 |
| 完整后端 `go test ./...` | DEFERRED | 2451 个 `*_test.go`，Makefile 注释实测约 30 分钟且需专用测试库；基线先跑与用户旅程最相关的 `internal/router`，STAGE 4 按影响包补跑 |
| 前端 E2E 全量 17 个 spec | DEFERRED | 需真实后端与种子数据；STAGE 3 按旅程定向执行并保留证据 |

## 8. 环境复现命令（本轮实际使用）

```bash
# 业务库/测试库
pg_ctl -D C:/Users/xiaohp/hivemtk-runtime/pgdata-user -o "-p 8202" start
pg_ctl -D C:/Users/xiaohp/hivemtk-runtime/pgdata-test -o "-p 8217" start
# Redis（配置含 requirepass，落在便携运行目录，不入库）
redis-server.exe redis-local.conf
# 后端（仓库根启动以加载 .env）
./user-server/bin/user-server-audit
# 前端
cd user-web && npm run dev
```

## 9. 基线结论

1. 用户端可本地完整启动，前端全量单测绿色（1370/1370），具备真实 UI 走查条件。
2. 后端 `internal/router` 存在 6 项既有 RED，其中 3 项指向同一组「channelbus 路由 / 注解 / 匿名清单」契约未收口，1 项为 RBAC 菜单与模块闸测试隔离失效，1 项公开聊天 500，1 项装配残留。
3. 线上仅匿名面可读，且版本落后本地 2 个提交；线上认证后行为本轮不可验证（UNREACHABLE，非 PASS）。
4. AI 生成链路因外部推理端点不可达处于 degraded，涉及生成的验收必须标 UNREACHABLE 或改用降级/纯检索路径。
