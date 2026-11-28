# 04_FIX_LOG — 修复闭环

- 环境：本地 PG 8202（业务）/8217（测试）、Redis 8203、user-server 8204、Vite 8211
- 基线：`internal/router` 6 项 RED；修复后 **router 全绿**（`audit-go-router5.log`，EXIT=0）
- 约束：每条先有可复现 RED，再有最小补丁，再 GREEN；未放宽任何断言（F-06/F-07 属测试隔离/符号识别修正，单独注明）
- 代码改动：9 个文件 +169/-19；新增 1 个测试文件

## F-01 | AC-09 + AC-10 | 收件箱"有预览、无消息"

| 项 | 内容 |
|---|---|
| S1 复现 | admin → 工作台 → 收件箱 → 点第 1/2 条会话：`msgRows=0`「该会话暂无消息」；`GET /api/inbox/conversations/29/messages` 修复前 `list=[] total=0`（修复后 20/49） |
| S2 根因 | `user-server/cmd/seed/seed_reach.go` `buildInboxConversations()` 生成 `ConversationID=seed-conv-N`、`AccountID=seed-account-N`、`LastMessageID=i+1`、`LastMessagePreview="最近消息预览 #N"`，与 `session_messages.session_id=seed-sess-XXXX` / `message_hub.account_id=seed-*-acc-01` 完全对不上；查询侧 `user-server/internal/service/inbox.go:838` 两路都查不到。**症状在收件箱，根因在种子数据契约** |
| S3 RED | 新增 `user-server/cmd/seed/seed_inbox_messages_test.go`：15 条会话全部不在 `ctx.SessionIDs`、`LastMessageID` 非 0。原始输出：`第 1 条收件箱会话 ConversationID="seed-conv-1" 不在已播种客服会话中...`；`--- FAIL: TestInboxSeedConversationsReferenceSeededSessions` |
| S4 补丁 | `seed_reach.go`：① 会话 ID 取 `ctx.SessionIDs[i%len]`；② `LastMessageID=0`；③ 新增 `hydrateInboxFromSessions()` 用真实 `session_messages` 回填 `total_count/unread_count/last_message_preview/last_message_at/last_message_from`；④ Clean 条件改为 `account_id LIKE 'seed-account-%'`，避免预览被真实内容覆盖后清不掉 |
| S5 验证 | 新测试 `--- PASS`；`go test ./cmd/seed` 全绿；重跑 seed（成功 9/失败 2，失败为既有 users/ai_agents 幂等项，不影响收件箱）；UI 复验 `msgRows=49`；API `conv 29 total=49, messages=20`；客户360 20 行、系统用户 10 行无回归 |
| S6 记录 | 根因：`cmd/seed/seed_reach.go:buildInboxConversations`；补丁：会话 ID 对齐 + 摘要回填；回归：收件箱/客户/系统用户；线上：未改线上，无法验证（UNREACHABLE） |

## F-02 | AC-21 + AC-25 | 未开通模块的菜单/接口/深链不同口径

| 项 | 内容 |
|---|---|
| S1 复现 | `/api/modules/my` owned=23/24（缺 browser-automation）、`/api/menus` 246/258；但 cs01/staff01 `GET /api/browser-automation/tasks` 修复前 **HTTP 200 + code 0**；admin 深链 `/#/browser-automation/tasks` 完整加载任务页 |
| S2 根因 | `user-server/internal/middleware/module_gate.go:GuardModulePath()` 中 `if enabled \|\| !tenant.IsMultiTenant() { 放行 }` 在 `TENANT_MODE=off` 时整体短路。模块补充件已把 `/api/browser-automation/**` 映射到 `browser-automation`（`internal/middleware/module_route_supplement.go`），但 off 模式从不看判定结果。对照 `service/module_catalog.go:offlineGiftModuleRows()` 明确排除 browser-automation（"保持不可购不可用"）。前端 admin `canAccessPath` 的 `allAccess` 放行深链是第二层，但后端 4301 后由 `utils/request.js` 统一引导到模块市场 |
| S3 RED | 新增 `internal/middleware/module_gate_test.go:TestGuardModulePath_OffModeRejectsUnownedPaidModule`：`off 模式下未开通的买断模块被放行：菜单没有、接口可用（AC-21 口径不一致）`；`--- FAIL` |
| S4 补丁 | 删除 off 模式短路，仅按 `checker.IsEnabled(ctx, owner)` 判定；更新注释说明"off ≠ 全部买断模块白送"，保留 checker 未装配时的 fail-open（避免整站不可用） |
| S5 验证 | 新测试 PASS；`internal/middleware` 除 3 个 Windows TempDir 清理 flake 外全绿；router 全绿；运行时 cs01/admin `/api/browser-automation/tasks` → body **code 4301**；admin 深链 → 自动跳 `/module-market?highlight=browser-automation`；系统用户/客户360/知识库页面无回归 |
| S6 记录 | 根因：`middleware/module_gate.go:GuardModulePath`；补丁：删除租户形态短路；回归：所有模块闸路由 + 菜单；线上：未改线上 |

## F-03 | AC-22 | channelbus 选择器健康读侧路径漂移

| 项 | 内容 |
|---|---|
| S1 复现 | `GET /api/channelbus/selector-health` → **405**；`GET /api/bridge/selector-health` → **200**；基线测试 `TestSetup_SelectedBridgeRoutesRegisteredExactlyOnce` / `TestAnnotationsMatchLiveRoutes` 红 |
| S2 根因 | `user-server/internal/router/router.go:856` 仍注册旧路径 `auth.GET("/bridge/selector-health")`；控制器注解 `internal/controller/bridge_selector_health.go:95` 已声明 canonical `/api/channelbus/selector-health` |
| S3 RED | 既有测试原始输出：`GET /api/channelbus/selector-health 注册 0 次，期望恰好 1 次`；`旧路径 /api/bridge/selector-health 仍被注册`；`宣称 GET /api/channelbus/selector-health，路由表里没有` |
| S4 补丁 | `router.go` 改为 `auth.GET("/channelbus/selector-health", ...)`；不保留旧别名 |
| S5 验证 | 两个测试 `--- PASS`；curl canonical=200、legacy=404；无前端调用方（grep 0 命中） |
| S6 记录 | 根因：`router.go:856`；补丁：路径归一；回归：router 全包；线上：未改线上 |

## F-04 | 基线 RED（新增严重问题）| 公开客服消息接口 panic 500

| 项 | 内容 |
|---|---|
| S1 复现 | 基线 `TestChatPublicMessageContentNotMasked` 稳定失败：`发消息回 HTTP 500:`；完整栈：`assignment to entry in nil map` → `service/inbox_ingress_route.go:30 (*InboxIngressService).resolveRoute: event.Extra["tenant_id"]=...` ← `VisitorChatService.reportToMessageBus` ← `ChatPublicController.SendMessage` |
| S2 根因 | 网页客服构造的 `model.MessageEvent` 不带 `Extra`（nil map），`resolveRoute` 直接写 key。线上表现：客服 Widget 访客发消息 500（核心链路） |
| S3 RED | 既有测试（无需新增）；原始输出见上，含 `mapassign_faststr: panic(errNilAssign)` |
| S4 补丁 | `service/inbox_ingress_route.go`：写前 `if event.Extra == nil { event.Extra = map[string]any{} }` |
| S5 验证 | 测试 PASS；真实运行：公开会话 open=200，发消息 **200**（`time=2.06s`），DB `session_messages` 新增 2 条；AI 降级回复不影响落库 |
| S6 记录 | 根因：`service/inbox_ingress_route.go:resolveRoute`；补丁：nil map 初始化；回归：`go test ./internal/service -run 'Test.*(Inbox\|Visitor\|Route)'` 全绿；线上：未改线上 |

## F-05 | 基线 RED | router.go 残留桥接仓储构造

| 项 | 内容 |
|---|---|
| S1 复现 | `TestRouterSetup_NoBridgeRepoConstructionLeft`：`router.go 里 repository.NewMessageHubRepositoryWithDB( 残留 1 次，期望 0` |
| S2 根因 | 线索判定链在 `router.go:435` 直接构造 message_hub 仓储；源形状守卫要求桥接仓储构造收口到 `app/bridge_wiring.go` |
| S3 RED | 既有测试（原始输出如上） |
| S4 补丁 | `app/bridge_wiring.go` 新增 `NewUnifiedMessageReader(gormDB)`；router 改为 `service.NewConversationContextBuilder(app.NewUnifiedMessageReader(gormDB))` |
| S5 验证 | 该测试 PASS；router 全包 PASS；app 包测试 PASS |
| S6 记录 | 根因：`router.go` 装配位置；补丁：构造迁入 app；回归：线索判定装配；线上：无行为变化 |

## F-06 | 基线 RED | 匿名面守卫符号漂移（测试识别修正）

| 项 | 内容 |
|---|---|
| S1 复现 | `TestRouteGuardChain_AnonymousSurfaceIsExactlyTheAllowlist`：10 条 `/api/channelbus/*` 被列为"无身份守卫" |
| S2 根因 | `BridgeIngressGuard()` 委派给 `bridgeIngressGuard(...)` 闭包，gin 记录的 handler 名是后者（首字母小写）；测试 `identityGuards` 只认 `"BridgeIngressGuard"` |
| S3 RED | 既有测试（10 条路由列表） |
| S4 补丁 | **测试识别修正**：`identityGuards` 增加 `"bridgeIngressGuard"`（同一道门，未放宽任何断言；守卫仍必须存在） |
| S5 验证 | 测试 PASS：`链上带身份守卫 2083 条；匿名可达且已登记理由 123 条` |
| S6 记录 | 根因：守卫符号名与门禁词表不一致；补丁：词表补小写符号；回归：router 全包；线上：无行为变化 |

## F-07 | 基线 RED | RBAC 菜单测试被模块闸空镜像污染（测试隔离修正）

| 项 | 内容 |
|---|---|
| S1 复现 | `TestRBACMenuGrants_TreeAndCapabilityFollowRoleGrants`：admin 树仅 119 key，registry 258 |
| S2 根因 | 2026-11-27 菜单闸改为按请求租户读 DB 镜像；测试只 `model.SetModuleEnabledFilter(nil)`（旧全局快照），DB 无 `tenant_modules` 行 ⇒ 只剩基础模块 |
| S3 RED | 既有测试（原始输出：`admin 菜单树与注册表全量不一致...`） |
| S4 补丁 | **测试隔离修正**：`seatEngine` 建 `TenantModule` 表；测试按 `ModuleCatalogMeta` 落 24 条 active 行并 `NewModuleGateService().Invalidate()`；断言未改 |
| S5 验证 | 测试 PASS；router 全包 PASS |
| S6 记录 | 根因：测试 setup 未跟上 11-27 架构；补丁：测试铺模块行；回归：router 全包；线上：无行为变化 |

## 回归汇总

| 命令 | 结果 |
|---|---|
| `go build ./...` | EXIT=0 |
| `go test ./internal/router`（8217） | **ok 31.0s / 60.3s 两次全绿**（基线 6 红 → 0 红） |
| `go test ./cmd/seed` | ok 2.3s（含新增用例） |
| `go test ./internal/app` | ok 55.2s |
| `go test ./internal/middleware` | 仅 3 个 Windows `TempDir RemoveAll` 文件占用 flake（子用例全 PASS），与本次改动无关；其余全绿 |
| `go test ./internal/service -run 'Test.*(Inbox\|Visitor\|Route)'` | ok 56.1s |
| 前端 `npm test` | 基线 152 文件 / 1370 用例全绿；本阶段未改前端代码 |
| UI 回归 | 收件箱 49 条消息、客户360 20 行、系统用户 10 行、知识库/FAQ 正常、模块市场引导页正常 |

## 未在本次修复范围（显式承接）

| 项 | 状态 | 原因 |
|---|---|---|
| seed users/ai_agents 幂等失败（duplicate admin / channel binding） | 已知，未修 | 与 AC 无关；seed 仍完成 9/11 模块，核心演示数据已重建 |
| `internal/service` 全量套件 | 已跑，2 项失败 | 718.4s；`TestSendOutbound_CardlessChannelFallbackLogsOnce` 可独立复现（hubMsg=nil 时日志仍带 conversation_id，与本次改动无关的既有缺陷）；`TestReplayLease_InvalidExecutionCannotCreateOutbound` 单跑 PASS、全量偶发（顺序/全局状态 flake）。受影响命名子集 `Test.*(Inbox\|Visitor\|Route)` 全绿 |
| 线上认证后行为 | UNREACHABLE | 无线上凭证；只做匿名只读复核 |
| 3 个 middleware Windows 清理 flake | FLAKY | Windows 文件句柄释放时序；子用例均 PASS，重跑仍偶发 |
