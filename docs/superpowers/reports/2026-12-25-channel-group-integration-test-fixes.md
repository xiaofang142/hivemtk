# 渠道分组集成测试收尾修复

- 日期：2026-12-25
- 基线：`feat/channel-group-architecture@3258c6d27`
- 分支：`fix/channel-group-integration-tests`
- 工作树：`/Users/xiaofang/worktrees/hivemtk-channel-group-agent-integration`
- 测试修复提交：`4adc4ab5d`
- 范围：仅修改带 `//go:build integration` 的测试文件与本报告；未修改生产代码、`user-web/**` 或其他 worktree；未 push。

## 改动摘要

### 1. `user-server/internal/service/customer_journey_identity_test.go`

- 按当前分组架构把 `CustomerSession.Platform`、`MessageHub.Platform`、`repository.LeadAnalysisIdentity.Platform`、`LeadJudgeContext.Platform`、`message.Platform` 全部迁移为 `GroupCode`。
- 保留访客档案共享、旧 Web 别名兼容、租户/账号隔离、冲突账号不覆盖、冲突租户不写入等全部断言。

### 2. `user-server/internal/service/customer_profile_recovery_policy_test.go`

- 测试消息夹具改为 `GroupCode: "qq"`，并在 `Extra` 中补充 `source_channel: "qq"`：`MessageHub.BeforeSave` 会把 `group_code` 归一为规范分组 `sagex`，渠道身份解析依赖 `source_channel` 保留 QQ 来源语义，测试继续验证客户 `QQOpenID` 归属。
- 恢复夹具显式配置 `account.GroupCode = "qq"` 及单聊/群聊画像阈值为 `1`，符合当前 `Enqueue` 先执行账号策略与阈值门禁的行为。
- `recoverDueProfiles` 改用 `latestRun` 读取游标，覆盖群聊按 `sender` 分片后的 `profile-group:sender:<sender>` 会话键。
- `TestCustomerProfileRecovery_RestartAfterRunKeepsModelSelection` 改为通过当前画像批次仓储 `ClaimBatchHub` 领取任务并直接执行 `processProfileHub` 模拟中断，再验证恢复后任务完成、尝试次数为 2 且保留 `requested_model/model/model_fallback_reason`，不弱化原有模型选择断言。

### 3. `user-server/internal/service/customer_profile_recovery_concurrency_test.go`

- 画像夹具补充 `GroupCode: "qq"` 与阈值 `1`。
- `TestCustomerProfileRecovery_ClaimsOnlyAvailableSlots` 按当前画像批次调度语义校验：
  - 初始最多占用 8 个槽位，10 条任务中 8 条 `processing`、2 条 `pending`，同会话后续消息 `follower` 保持 `pending` 且 0 次尝试；
  - 释放一个判定槽位后保持 8 条处理中，新增 1 条完成、剩余 1 条待处理；
  - 取消上下文后全部处理中任务转为 `retry` 且尝试 1 次，剩余待处理任务仍为 `pending` 0 次，恢复函数返回 `context.Canceled`。

### 4. `user-server/internal/service/outbound_sender_qq_receipts_test.go`

- 消息与批次身份统一使用 `GroupCode`；查询出站/重试队列时使用 `source.GroupCode`（经模型 `BeforeSave` 归一后的规范分组 `sagex`），不再硬编码旧渠道码 `qq`。
- 隔离账号补齐 `AdapterAccount.GroupCode = "sagex"`（当前复合主键与 `NewAdapterAccountRepository("sagex")` 查询口径）。
- `ChannelAccount` 夹具补充 `auto_reply_agent_id` 与 `private_reply_enabled`，满足当前出站队列资格判定中的 AI 回复批次与自动回复授权条件。
- `turn_id` 在入站消息落库归一后按当前 `source.GroupCode` 计算并回写，保持与生产 `BusinessTurnID` 口径一致。
- QQ 桥接、原生回执、分块回执、重试抑制、ACK 终态与幂等断言全部保留。

### 5. `user-server/internal/controller/channel_account_policy_acceptance_test.go`

- 新建账号默认阈值断言更新为当前生产默认值：群回复 20、群线索 20、私聊回复 2、私聊线索 2。
- 测试库表清单新增 `model.AIAgent{}` 并为租户 1 播种回复/线索发现智能体；账号创建/更新载荷携带 `auto_reply_agent_id`、`lead_mining_agent_id`，满足当前“启用自动回复/线索挖掘前必须绑定对应类型智能体”的校验，同时保留独立开关、阈值校验与鉴权隔离断言。

## 验证命令与结果

测试库环境变量（密码来自 `docker inspect mtk-postgres-test`，不打印）：`POSTGRES_TEST_HOST=127.0.0.1`、`POSTGRES_TEST_USER=admin`、`POSTGRES_TEST_PORT=8217`、`POSTGRES_TEST_DBNAME=user_db_test`；`GOCACHE=/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/go-build-channelgroup`、`GOMAXPROCS=2`、`-p 1`。

- 格式检查：`gofmt -l` 上述 5 个测试文件无输出。
- 全仓 integration 编译：
  - `go test -p 1 -tags integration -run '^$' ./...`
  - 结果：通过（无 `FAIL` / `[build failed]`）。
- `./internal/service` 全部 integration 用例：
  - 命令：`go test -p 1 -count=1 -tags integration ./internal/service -run '^(TestCustomerJourneyIdentity|TestCustomerJourneyTags|TestCustomerProfileRecovery|TestLeadManualArchive|TestLeadRouteDeliveryPolicy|TestLeadRuleBinding|TestLeadVerdictRetry|TestQQOutboundReceipts|TestQQPassiveAnchorHydration|TestSystemUserService_)'`
  - 结果：`ok hivemtk-user/internal/service 53.165s`。
- `./internal/controller` 全部 integration 用例：
  - 命令：`go test -p 1 -count=1 -tags integration ./internal/controller -run '^(TestChannelAccountPolicyAcceptance_|TestInboxInboundAcceptance|TestBridgeOutboundAcceptance_)'`
  - 结果：`ok hivemtk-user/internal/controller 27.911s`。
- `./internal/repository` 全部 integration 用例：
  - 命令：`go test -p 1 -count=1 -tags integration ./internal/repository -run '^TestRetentionDeleteSafety_'`
  - 结果：`ok hivemtk-user/internal/repository 4.153s`（首次与 controller 同命令执行时通过，后续无改动）。
- `./internal/router` integration 用例：
  - 命令：`go test -p 1 -count=1 -tags integration ./internal/router -run '^(TestInboxPolicyRouterAcceptance_|TestXCRMProductionSchemaAndHTTP|TestInboxPolicySageXUploaderAcceptance|TestInboxPolicyBridgeHTTPAcceptance|TestSystemUserAdminFormPersistence)'`
  - 结果：`TestSystemUserAdminFormPersistence` 通过；`TestInboxPolicyBridgeHTTPAcceptance`、`TestInboxPolicyRouterAcceptance_BrowserFixture`、`TestInboxPolicySageXUploaderAcceptance` 按环境变量门禁跳过；`TestInboxPolicyRouterAcceptance_ProductionAssembly` 与 `TestXCRMProductionSchemaAndHTTP` 失败，原因见下节生产代码缺陷，非测试夹具/编译问题。
  - 单独验证通过/跳过：`go test -p 1 -count=1 -v -tags integration ./internal/router -run '^(TestSystemUserAdminFormPersistence|TestInboxPolicySageXUploaderAcceptance|TestInboxPolicyBridgeHTTPAcceptance|TestInboxPolicyRouterAcceptance_BrowserFixture)$'` → `TestSystemUserAdminFormPersistence` PASS，其余 SKIP。

## 发现但未修改的生产代码缺陷 / 遗留

### 1. 生产迁移播种的全局 `channel_groups` 行被写成 `tenant_id=1`

- 位置：
  - `user-server/internal/model/channel_group.go:6`：`TenantID uint gorm:"not null;default:1;index"`
  - `user-server/internal/migration/migrations/v3_196_0_channel_group_architecture_migration.go:75`：播种时显式赋值 `TenantID: 0`
- 现象：GORM 对带 `default:1` 标签的零值字段会使用数据库默认值，实际插入 `tenant_id=1`。在当前测试库 slot 中实测 `select code, tenant_id from channel_groups where code='sagex'` 返回 `sagex|1`。
- 影响：`internal/router/inbox_policy_acceptance_test.go:112` 与 `internal/router/inbox_sagex_acceptance_test.go:74` 均断言生产迁移创建的是 `tenant_id=0` 的全局规范分组，因此上述两个 router 集成测试在迁移完成后即失败；`internal/repository/channel_getbycode_tenant_test.go` 也明确要求存在 `tenant_id=0` 的全局分组语义。
- 建议修复（本轮未改，属生产代码）：为全局分组调整 `ChannelGroup.TenantID` 默认值/指针语义，或在播种时显式写入 `tenant_id=0`（例如 raw SQL / `Select("*")` 或修改模型标签默认值为 0）。
- 证据：`user-server/internal/service/...`、controller、repository 集成测试均通过；router 仅上述两个用例因该迁移行断言失败，日志见本次会话 `/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/router-integration.log`。

### 2. 待确认的渠道原始码与规范分组比较不一致（未修改）

- 位置：`user-server/internal/service/webhook_outbound.go:894` 使用 `string(channel)`（如 `"qq"`）计算 `BusinessTurnID`，`:900` 使用 `hubMsg.GroupCode != string(channel)` 比较；而持久化的 `MessageHub.GroupCode` 会被 `user-server/internal/model/channel_group_code.go:34` 的 `BeforeSave` 归一为规范分组（如 `"sagex"`）。同文件 `:211` 的 `quietHoursSourceTurn` 又使用 `source.GroupCode`。
- 本轮 QQ 集成测试通过调整夹具 `turn_id` 计算时机规避了测试侧不一致，未改动生产代码；建议与 `source_channel` / 通知 legacy 分支一并确认该路径在真实 QQ 入站行上的 `claimID` 与 quiet-hours 判定口径。
