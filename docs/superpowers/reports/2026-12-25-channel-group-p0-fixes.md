# 渠道分组 P0 修复：账号/识别码 channel_id 兼容与线索通知分组选路

- 日期：2026-12-25
- 基线：`feat/channel-group-architecture@0d871cb1d`
- 分支：`fix/channel-group-p0`
- 工作树：`/Users/xiaofang/worktrees/hivemtk-channel-group-agent-p0`
- 代码提交：`3e3deb354`

## 修复内容

### P0-1 渠道账号 / 识别码 `channel_id` 兼容字段

- 新增 `service/channel_group_lookup.go`：每次请求批量读取 `channel_groups` 一次并建立 `code -> id` 映射，缺失/仓储不可用时回退 0，避免列表 N+1。
- `ChannelAccountOption`（`ListOptions`、`Get`、`Create`、`AvailableAccounts`）与 `ChannelAccountDetail`（`GetDetail`、`ListManaged`、管理面详情）均按 `group_code` 回填 `channel_id = channel_groups.id`。
- `ChannelIdentifyCodeView`（识别码 `List` 与账号轮转 `rotateAccount`）同样按 `group_code` 返回 `channel_id = channel_groups.id`；`group_code` 仍为主口径。
- 新增 `channel_group_test.go` 断言覆盖创建/列表/详情/管理列表/管理详情/识别码列表与轮转，并验证账号迁移 `group_code` 后 `channel_id` 跟随变化。
- 新增 `controller/channel_account_channel_id_test.go`，通过真实 HTTP 响应校验 `/api/channel-accounts`、`/options`、`/managed`、`/:id`、更新后详情及 `/api/identify-codes`、轮转接口的 `channel_id` 与 `channel_groups.id` 一致。
- 前端无需修改：`NotifyRoutes.vue` 与 `channelCatalog` 原本就以 `channel_id` 对齐 `/api/channels` 返回的 `channel_groups.id`；既有 `user-web/tests/unit/lead_notify_routes.test.js` 也采用该契约。本轮未改前端，且工作树无 `user-web/node_modules`，未执行 vitest。

### P0-2 线索通知路由 canonical `group_code` 选路

- `service/lead_notify.go` 新增 `canonicalLeadNotifyGroupCode`（先经 `repository.LeadNotifySourceChannelCode` 处理别名，再用 `channelgroup.LegacyChannelGroupCode` 归一（两者为历史符号，现已随旧渠道码下线）），`selectLeadNotifyRoutes` 对来源渠道与路由 `group_code` 两侧统一按 canonical group 比较，并保持返回路由原始 `group_code` 不被改写。
- `resolveLeadNotifyAccountID` 的会话历史快捷路径也改为比较 canonical group，避免 `douyin` 与 `sagex` 失配。
- `repository/message_hub_group_scope.go` 的 `resolvedGroupCode` 复用来源别名归一，使 `抖音` 等中文别名查询也能命中规范分组行。
- 修复 `recordAudit` 未写入 `LeadNotifyDelivery.GroupCode` 的问题：审计记录同时写入 `Channel` 与 `GroupCode`，与 outbox/投递历史的 `group_code` 查询口径一致。
- 通知类型、发送适配器与 `LeadNotifySourceChannelCode` 的旧平台码语义未改动。
- 新增 `service/lead_notify_route_group_match_test.go` 覆盖：
  - `douyin`、`xiaohongshu`、`personal_wx`、`qq` 来源 + `route.group_code=sagex` 命中；
  - `weixin`、`wechat` 来源 + `route.group_code=wechat_official` 命中；
  - `wecom`、`feishu`、`telegram`、`wecomcs` 回归命中；
  - 不同分组不误命中、内存中旧展示名 `抖音` 路由仍可匹配。
- 更新 `lead_route_delivery_policy_test.go`：过时断言改为实际规范值 `sagex`，夹具补充通用适配器账号新增的 `GroupCode` 必填字段，并保留中文别名查询兼容断言。

## 验证

- `gofmt -l` 受影响文件：无输出。
- `go build ./...`：通过。
- `go vet ./internal/service ./internal/repository ./internal/controller ./internal/router`：通过。
- `go test -p 1 ./internal/service -run 'TestChannel|TestSelectLeadNotify|TestExternalChannels|TestNotifyRoute' -count=1`：通过。
- `go test -p 1 ./internal/service -run 'TestChannelGroupIDBackfillAcrossAccountManagementAndIdentifyViews' -count=1`：包含于上条并通过。
- `go test -p 1 ./internal/repository -run 'TestChannelGroup|TestLeadNotifySenderOptions|TestLeadMiningNotify|TestLeadNotify' -count=1`：通过。
- `go test -p 1 ./internal/controller -run 'TestChannelAccountAndIdentifyResponsesExposeChannelGroupID|TestChannelGroupController' -count=1 -v`：通过。
- `go test -p 1 ./internal/router -run 'TestLeadNotifySenderOptions|TestChannelBusWiring|TestSourceGuard' -count=1`：通过。
- `go test -p 1 ./internal/router -run 'TestWeComApplicationManagement|TestWeComCSAccountConfiguration' -count=1`：通过。
- `go test -p 1 -tags integration ./internal/service -run 'TestLeadRouteDeliveryPolicy' -count=1 -v`：通过（12 个测试函数/子用例全部 PASS）。
- `go test -p 1 -tags integration ./internal/service -run 'TestLeadNotify|TestLeadRoute|TestLeadMiningNotify' -count=1`：通过。
- 静态门：
  - `bash scripts/check-architecture.sh`：通过。
  - `python3 scripts/check-error-leak.py user-server`：通过（存量 814 处/172 文件，新增 0）。
  - `bash user-server/scripts/check-gorm-only.sh`：通过（业务包 0 处）。
- 说明：`go test ./internal/service` 全量默认 600s 超时（仓库历史记录该包全量约 771s），本轮未完成全包回归；与本次改动相关的定向 service/repository/controller/router 测试均已通过。

## 遗留 / 说明

- 全包 `go test -tags integration ./internal/service` 在基线即存在 4 个历史测试文件编译失败（与本次 P0 无关，未改动）：
  - `customer_journey_identity_test.go`（引用已移除的 `Platform` 字段）；
  - `customer_profile_recovery_policy_test.go`（引用 `MessageHub.Platform`）；
  - `outbound_sender_qq_receipts_test.go`（引用 `MessageHub.Platform` / `ReplyMessageBatchIdentity.Platform`）；
  - `customer_profile_recovery_concurrency_test.go`（引用不存在的 `storeProfileMessage` / `newProfileRecoveryFixture`）。
  集成/线索通知用例验证时仅在本地临时移出上述 4 个文件并在命令结束后恢复，仓库内未做改动。
- 后续 P1 建议：统一线索 `source_channel` 的写入口径（当前 `Clue.SourceChannel` 仍保留原始平台值，展示/适配层可继续依赖旧值；仅在路由归属与历史作用域比较处做 canonical 归一即可）。
