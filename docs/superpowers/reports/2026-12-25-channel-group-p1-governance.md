# 渠道分组整改 P1 治理收尾报告

- 日期：2026-12-25
- 基线：`0d871cb1d`
- 分支：`fix/channel-group-p1-governance`
- 工作树：`/Users/xiaofang/worktrees/hivemtk-channel-group-agent-p1-group`

## 完成范围

### P1-1 租户级分组启停闭环

- 运行时统一有效启用判定：`channelGroupEffectiveEnabled` 按「全局 `channel_groups.enabled` AND 租户级 `channel_group_enabled:<group_code>`（未配置默认 true）」判定；无租户上下文或 `system scope` 时按全局规则；状态仓储故障上抛，脏值按停用处理。
- 接入调用面：`ChannelAccountResolver.GroupEnabled`、`ResolveByIdentifyCode`、`ResolveByAccountRef`、`AccountPlatformMatches`、`ResolveTrusted`、`ChannelDispatchService` 的 `channelRowStatusGate`/显式出站校验、`ChannelGroupService.ResolveAccountGroup`/`IsEnabledForTenant`/列表/详情，以及 `platform_channel_account` 的 `Resolve`/`Synchronize` 租户启用判定。
- 新增管理员接口 `PUT /api/channel-groups/:group_code/tenant-enabled`（请求 `{enabled}`），旧 `PUT /api/channels/:id/tenant-enabled` 保留并委托同一服务，两个写接口均挂 `AdminAuthMiddleware`；写操作记录审计动作。
- `GET /api/channel-groups`、`/options`、`/:group_code` 返回租户生效后的 `enabled`。
- 前端 `channel-manage.vue` 新增租户级启用/停用开关（非管理员只读），成功后刷新分组列表、分组 options store 与渠道目录 store。
- 测试覆盖：租户 A/B 隔离、resolver 拒绝/放行、平台映射出站/入站仓储解析、全局停用优先、system scope/无租户规则、旧路由兼容与管理员鉴权、前端开关刷新。

### P1-2 表驱动分组管理与编码归一

- 管理员级分组 CRUD：`POST /api/channel-groups`、`PUT /api/channel-groups/:group_code`（兼容 `PUT /api/channel-groups` 请求体带 `group_code`）、`DELETE /api/channel-groups/:group_code`；内置种子分组禁止删除，使用中的分组禁止删除，删除时清理该分组租户状态键；校验编码格式、保留字、字段枚举与能力 JSON；控制器记录审计。
- 扩展 `ChannelGroupRepository`：`Create` / `Update` / `Delete` / `CountChannelAccounts`；`ChannelGroupStateRepository` 新增 `Clear`。
- 新增迁移 `v3.215.0`（原分支为 `v3.214.0`，合并时因 `v3.214.0` 已由来源渠道统一迁移占用而改号；已注册 `initial_schema.go`）：补齐分组种子，按 `channel_groups` 表归一 `channel_accounts.group_code`（空值兜底 `custom`、旧品牌别名归一、表内自定义编码保留、未知旧码兜底 `custom`），幂等可重跑。
- 模型归一：`normalizedChannelGroupCode` 改为结合数据库表判定，保留合法自定义编码、旧别名归一、未知旧码兜底 `custom`、空值保留为空并由写入口校验兜底；集成/电商外部表继续使用 `normalizedIntegrationGroupCode` 仅做小写去空格以保留 `taobao`/`pdd` 等外部平台编码（不误映射为 `sagex`）。补齐遗漏的持久化模型 Hook（`AdapterAccountHealth`、`AgentQualitySample`、`BridgeFollowEvent`、`ChannelEventAudit`、`ChannelInteraction`、`CustomerProfileRun`、`LeadAnalysisScope`、`LeadDemandEvidence`、`ProfileSubjectProgress`、`ReachComplianceLog`、`ReplyDispatchDecision`）及事件结构的 Hook。
- 前端 `channel-manage.vue` 新增新增/编辑/删除分组管理与能力 JSON 校验。
- 测试覆盖：服务 CRUD/自定义编码落库、模型 DB 保留自定义码、迁移归一与幂等、控制器与路由权限、前端 CRUD。

### P1-5/P1-6 能力矩阵 DB 真值源与 legacy 归一路径

- 新增能力快照缓存：从 `channel_groups` 表读取 `capabilities` 覆盖内置默认能力（静态 `groupBusinessCapabilities` 与初始 seed 保留为缺失/不可用回退）；未设键回退默认，显式 `true/false` 生效，删除行/显式回退后刷新。
- 缓存通过模型/仓储分组写操作版本号自动失效，另提供 `RefreshChannelGroupCapabilities` 显式刷新；分组 CRUD 后同步刷新；通知外部渠道枚举与员工通知发送方清理校验改用能力真值查询（表/行缺失回退 seed）。
- `channelHasGroupCapability`/`webhookCapability`/`groupHasCapability` 统一先归一为分组编码再判定，移除 `legacyChannelGroupCapabilityOverrides` 分叉；`qq`、`wecom_listener` 与 `sagex` 两条路径结果一致。QQ 入站双触发保护改为 `webhook.go` 显式渠道守卫（含 publish_customer_only/owns_inbound_ai_trigger 两个分支），保持单次触发语义。
- 出站分组编码解析改为通用 `channelgroup.Normalize`，兼容自定义编码。
- 测试覆盖：DB 能力覆盖默认/显式 false/新增能力、直接 DB 更新自动生效、删除分组能力消失、DB 不可用回退 seed、`qq`/`wecom_listener` 与 `sagex` 一致性、QQ 双触发用例保留。

### P1-7 权限与菜单

- `MenuCapabilitySupplement` 登记 `/api/channel-groups`、`/api/channel-groups/*` 归属 `channelAccount`/`channelIdentifyCode`/`channelManage`，与 `/api/channels*` 口径一致；写接口走管理员中间件。
- 补齐 `menu_capability_policy_test.go` 渠道分组路径断言与路由守卫链测试。

## 验证

测试库环境：`POSTGRES_TEST_USER=admin`、`POSTGRES_TEST_PORT=8217`、`POSTGRES_TEST_DBNAME=user_db_test`（密码从 `docker inspect mtk-postgres-test` 读取，不打印）；独立 `GOCACHE=/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/go-build-channelgroup`，GOMAXPROCS=2。

- `go build ./...`：通过
- `go vet ./internal/service ./internal/controller ./internal/repository ./internal/router ./internal/model ./internal/migration/migrations ./internal/bridge ./internal/channelgw`：通过
- `go test -p 1 -count=1 ./internal/model ./internal/controller ./internal/channelgw ./internal/bridge ./internal/app`：通过（model 1.107s / controller 79.168s / channelgw 6.663s / bridge 6.597s / app 13.489s）
- `go test -p 1 -count=1 ./internal/router`：通过（36.880s，含路由守卫链/能力表/管理员鉴权测试）
- `go test -p 1 -count=1 -timeout 15m ./internal/migration/migrations`：通过（41.290s，含 v3.214.0 来源渠道归一、v3.215.0 分组治理迁移测试与全链路迁移）
- `go test -p 1 -count=1 -run 'TestChannel|TestWebhookGroup|TestWebhookBatchK|TestOutbound|TestNotification|TestRecoveryEvent|TestNormalizeServiceGroupCode|TestParseEnabledState|TestAccountPlatformMatches' ./internal/service`：通过（200.130s）
- `go test -p 1 -count=1 -timeout 30m ./internal/service`：通过（918.909s，全量 service 包）
- `go test -p 1 -count=1 -timeout 30m ./internal/repository`：通过（170.564s，全量 repository 包）
- `go test -p 1 -count=1 -tags integration -run '^$' ./internal/controller ./internal/repository ./internal/router ./internal/model ./internal/migration/migrations`：编译通过；`./internal/service` 的 `-tags integration` 编译失败为基线遗留（`customer_journey_identity_test.go` 仍引用已删除的 `CustomerSession.Platform`/`MessageHub.Platform`/`LeadAnalysisIdentity.Platform` 字段，非本轮改动）
- 前端：`npx vitest run tests/unit/channel*.test.js` 9 文件 / 68 用例通过；`npm run i18n:check` 通过（0 缺失）；`npm run build` 通过（buildId `0d871cb1d-1798186471192`）
- 静态门禁：
  - `bash scripts/check-architecture.sh`：通过
  - `python3 scripts/check-error-leak.py user-server`：通过（AUD-05 新增 0）
  - `bash user-server/scripts/check-gorm-only.sh`：通过（业务包 0 处）

## 遗留与边界说明

- `channelgw/registry.go` 的协议渠道注册表仍以初始 seed 做启动装配（用于桥接协议传输/出站路径 parity）；运行时启停、能力矩阵与分组管理已走 DB 真值源，自定义分组通过表驱动 API/账号/解析器生效。自定义分组若声明 `bridge_outbox` 仍需对应协议适配器注册，本次不新增第三方协议适配器。
- 非持久化事件结构（`InboundMessage`、`MessageEvent`、`SupplyChainContextMessage`、`AgentQualitySampleCandidate`）也补齐了同名归一 Hook，但其实际链路仍在服务入口经 `normalizeServiceGroupCode` 归一。
- 未触碰并行子任务文件：`internal/service/channel_account.go`、`internal/service/channel_identify.go`、`internal/service/lead_notify.go`、`internal/repository/lead_mining_notify_route.go`、渠道 UI 的 `index.vue`/`ChannelAccess.vue`/`account-manage.vue`/`identify-code-manage.vue`；`internal/router/channel_routes.go` 仅追加/收敛 channel-groups 路由与旧 tenant-enabled 路由的管理员挂载，未改 `/api/channel-accounts` 段。

