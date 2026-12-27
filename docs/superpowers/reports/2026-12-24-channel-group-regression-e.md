# 子任务 E 回归与基线失败修复记录

- 日期：2026-12-24
- 基线：`feat/channel-group-architecture@8ead78ff1`
- 工作树：`/Users/xiaofang/worktrees/hivemtk-channel-group-agent-e`
- 分支：`feat/channel-group-regression-e`
- 数据库：本地 `mtk-postgres-test`（端口 8217，`user_db_test`），独立 `GOCACHE`

## 已修复失败

1. `TestDispatchFeishu_DecryptsEncryptedEvent` 夹具缺表
   - 原因：`dispatchFeishu` 经 `InboxIngressService` 持久化时查询 `platform_channel_accounts` 并写入 `agent_quality_receipts`；原夹具仅建 `FeishuAccount`/`MessageHub`/`InboxConversation`，报 42P01。
   - 修复：在 `user-server/internal/service/channels_delivery_fix_test.go` 补齐 `PlatformChannelAccount`、`AgentQualityReceipt`、`FeedbackRecordORM`、`DelayedOutboundReply`。
   - 验证：单用例与其余定向用例通过，日志无缺表告警。

2. `TestFAIM01_AcceptedWithoutReceipt/platform_confirmed`
   - 原因：分组能力接入后 `channelgw` init 设置 `bridgeOutboxGroups=sagex`，`setupBridgeOutboxForTest` 只替换渠道集合未隔离分组集合，导致被排除的 `douyin` 仍被判定为桥接出站。
   - 修复：`user-server/internal/service/webhook_outbound_b5_bridge_test.go` 的测试夹具同步切换/还原分组集合。

3. `TestWebhookRoute_IdentifyCodeIdentity/off|on` wrong_channel 等
   - 原因：`ResolvedAccountMatchesWebhookChannel` 在账号已有 `ChannelCode` 字段（历史字段，现已更名为 `GroupCode`）时，精确渠道失配后仍回落分组匹配，`tiktok` 账号被 `douyin` 入口接受。
   - 修复：`user-server/internal/service/channel_resolver.go` 中账号存在 `ChannelCode` 时仅按精确渠道匹配；仅分组账号才按分组匹配。补充回归表项 `legacy channel rejects same-group mismatch`。

4. `repository` 四项 `agent_quality_receipts.group_code` 不存在（SQLSTATE 42703）
   - 原因：`AgentQualityReceipt` 与 `ProfileTagReceipt` 共用 `agent_quality_receipts`，前者模型缺 `GroupCode` 字段与 BeforeSave；进程级 AutoMigrate 先建前者后导致后续用例缺列。
   - 修复：`user-server/internal/model/agent_quality_receipt.go` 补 `GroupCode` 字段，`user-server/internal/model/channel_group_code.go` 补 `AgentQualityReceipt.BeforeSave`。

5. `TestEveryModelTableHasModuleOwner` 缺 `channel_groups` 归属
   - 修复：`user-server/internal/model/module_tables.go` 将 `channel_groups` 登记到 core 表集合。

6. `TestEvaluateSupplyChainMatchIgnoresBudgetPhraseInHardConstraints` 时间边界失败
   - 原因：夹具 seller `ValidUntil=2026-12-24 00:00 UTC`，用例使用 `time.Now()`，在当天运行被判定过期。
   - 修复：`user-server/internal/service/supply_chain_match_evaluation_test.go` 改用同文件固定时间 `supplyChainMatchTestNow()`。定向复测 PASS。

## 基线未修失败（不属于本任务改动范围）

- `internal/migration/migrations`：`TestReachTablesMigration_UpBuildsModelReadableTables`
  - `reach_delayed_outbound` 由 v3.26.0 迁移建表后缺 model 列 `group_code`（模型已含分组编码，v3.26.0 迁移建表/补列未同步）。
- `internal/migration/migrations`：`TestFullMigrationChainUpThenRollback`
  - `v3.197.0/渠道路由分组列` 查询 `channel_agent_bindings.channel_type` 时与 `''` 比较触发 `invalid input value for enum channel_type_enum: "" (SQLSTATE 22P02)`。

以上均为基线已有迁移缺陷，按任务约定未修改无关迁移来掩盖。

## 验证命令与结果

- `go build ./...`：PASS
- `go vet ./internal/service ./internal/controller ./internal/repository ./internal/bridge ./internal/channelgw ./internal/model ./internal/migration/migrations`：PASS
- 定向修复用例（service/controller/repository/model）：PASS（`targeted-fixes.log`）
- 全量回归 `go test -p 1 -count=1 -timeout 60m ./internal/service ./internal/controller ./internal/repository ./internal/bridge ./internal/channelgw ./internal/model ./internal/migration/migrations`：
  - `internal/service`：1074.909s，仅剩 `TestEvaluateSupplyChainMatchIgnoresBudgetPhraseInHardConstraints` 失败（测试用 `time.Now()` 撞上夹具 `ValidUntil=2026-12-24 00:00 UTC` 的时间边界，属基线时间依赖失败；已改为固定夹具时间 `supplyChainMatchTestNow()` 并定向复测 PASS）。
  - `internal/controller`：PASS（89.626s）
  - `internal/repository`：PASS（227.451s）
  - `internal/bridge`：PASS（18.313s）
  - `internal/channelgw`：PASS（12.945s）
  - `internal/model`：PASS（3.234s）
  - `internal/migration/migrations`：FAIL（91.031s），仅上述两条基线迁移失败，未修改无关迁移。

## 前端验证

- `npm test`（vitest run）：PASS，Test Files 316 passed (316)，Tests 3406 passed (3406)，耗时 346.97s。
- `npm run build`：PASS，`built in 5.10s`，PWA 生成完成，退出码 0。
- 运行环境：工作树 `user-web/node_modules` 临时 symlink 指向主仓 `user-web/node_modules`，未提交；构建/测试未产生可提交文件改动。
