# 渠道分组运行时归一收尾

- 日期：2026-12-25
- 基线：`1d4025cee`（`feat/channel-group-architecture` 已合并集成测试修复）
- 分支：`fix/channel-group-runtime-normalization`
- 工作树：`/Users/xiaofang/worktrees/hivemtk-channel-group-agent-runtime-normalization`
- 代码/测试提交：`c8576ff42`
- 范围：运行时 `GroupCode` 归一、协议原始平台保留、channelcaps 规范分组别名解析及测试；未修改禁止归属文件（`internal/pkg/channelgroup/*`、`internal/model/channel_group_code.go`、`internal/service/channel_group.go`、`internal/service/channel_group_runtime.go`、`internal/service/channel_account_resolver.go`、`internal/repository/channel_group.go`、`internal/controller/channel_group.go`、`internal/router/**`、`user-web/**`、`internal/service/lead_notify.go`、`internal/repository/lead_mining_notify_route.go`），未 push。

## 缺陷根因与修复

### 1. `internal/service/webhook_outbound.go` 已知缺陷

- 新增 `runtime_group_normalization.go` 统一辅助：
  - `sameServiceGroupCode`：比较前经 `normalizeServiceGroupCode` 归一；
  - `canonicalOutboundSource`：出站入口把内存 `MessageHub.GroupCode` 归一为规范分组，同时保留/补齐 `Extra["source_channel"]` 记录原始平台（旧别名不丢）；
  - `delayedReplayChannel`：延迟记录 DB `GroupCode` 保持规范分组，重放时从 `HubExtra["source_channel"]` 还原兼容的原始平台通道（缺失时回退规范分组），保留协议层 sender 选择/渲染/内容哈希语义；
  - `quietHoursProbeSourceMatches`：统一 quiet-hours probe 身份判断。
- 修复 `quietHoursSourceTurn` 后的 probe 分支：`hubMsg.GroupCode`（规范分组如 `sagex`）与 Webhook `channel`（`qq`/`douyin`）不再直接判不等，`qq`/`wechat`/`weixin`/`douyin` 与 `sagex`/`wechat_official` 正常匹配。
- 修复延迟出站 correlation 校验 `existing.GroupCode != string(channel)`：按规范分组比较，避免已有静默任务被误判为“同一逻辑回复已有延迟任务，禁止重复投递”。
- 修复延迟重放校验 `replay.GroupCode != string(channel)`：按规范分组比较，兼容重放时使用原始平台通道。
- 所有 `MessageHub`/`DelayedOutboundReply`/审计/重复占位/失败轨迹写入统一写规范 `GroupCode`（`newDelayedOutboundRecord`、`sendClaimedDelayedReply` 构造源、重复审计行、桥接重复占位行、`PushSendFailureTrace`、`DeliverOutbound` 等）；原始平台继续留在 `source_channel`/协议字段（`MsgID`、`ContentHashMsgID`、`ChannelError.Channel`、sender 通道等）。
- `BusinessTurnID` 在 `webhook_outbound.go` 与 `webhook_ai.go` 改为规范分组，保证 quiet-hours/turn 身份与持久化入站行一致。
- 修复重放结算上下文被 `weComSettlementContext` 覆盖变量导致 cleanup defer 中 `enqueueSendRetry` 使用已取消 ctx（日志 `context canceled`）的问题：结算使用独立 `settlementCtx`，原 ctx 保留给 cleanup。

### 2. 同类运行时模式全仓修复

- `outbound_lifecycle.go`：prepare 前用 `canonicalOutboundSource` 归一来源分组并保留 `source_channel`，出站行 `GroupCode` 写规范分组，`turn_id` 由规范分组派生。
- `webhook.go`：`WebhookEvent.GroupCode` 显式写规范分组（与模型 Hook 一致）。
- `outbound_impl_bridge.go`、`bridge_outbound.go`、`office_hours.go`、`bridge_follow.go`、`douyin_lead_miner.go`、`inbox_ingress_persist.go`：写库分组统一规范分组；历史落库补 `source_channel`。
- `inbox_ingress_outbound.go`：`DeliverOutbound` 入口归一 `GroupCode`；ACK 追踪 `GroupCode` 写规范分组。
- `inbox.go`、`inbox_reply_outbound.go`：会话回复目标/会话校验与 inbox upsert 使用规范分组比较；`ResolveCustomerSessionReplyTarget` 不再受旧别名写入口径影响。
- `inbox_ingress_persist_visibility.go`：`llm_session_id` 派生使用规范分组，与持久化 hub/outbound 会话作用域一致。
- `supply_chain_ingress.go`、`supply_chain_draft_persistence.go`：事件原始 `GroupCode` 与规范 hub/证据分组按归一后比较（`wechat`→`wechat_official` 等不再误拒）。
- `unified_message_reader.go`、`message_history_reader.go`：查询分组归一，hub 匹配及 duplicate 兼容比较按规范分组。
- `auto_reply.go`、`lead_discovery.go`、`lead_react_task.go`：分组比较归一。
- `channelcaps/channelcaps.go`：`manifestFor` 对规范分组别名做回退解析（如 `wechat_official`/`weixin` 解析到 `wechat` manifest，`sagex` 等直接命中，未知渠道仍保持 unknown），修复规范分组出站/延迟重放 `RenderForChannel` 与格式/上限读取失败；原 manifest 注册表与文档不变。
- 保持不归一的字段：`WebhookChannel`、`Channel`、bridge/channelbus 协议名、error channel 规则映射、`MsgID` 前缀/内容哈希、展示路径。

## 新增/更新测试

新增 `internal/service/channel_group_runtime_normalization_test.go`（使用真实 PostgreSQL 测试库与规范 `GroupCode` 夹具）：

- `TestChannelGroupRuntimeNormalization_OutboundCanonicalGroup`：`qq`/`douyin`→`sagex`、`wechat`/`weixin`→`wechat_official`、`wecom`/`wecomcs`/`feishu`/`telegram` 回归；断言持久化 `GroupCode` 规范、`turn_id` 一致、旧别名保留 `source_channel`。
- `TestChannelGroupRuntimeNormalization_DelayedReplayCanonicalGroup`：以上 8 类渠道的延迟任务 DB `GroupCode` 规范、重放通道还原原始平台（`weixin`→`wechat`）、重放后原 canonical 行状态 `sent` 且只投递一次。
- `TestChannelGroupRuntimeNormalization_QuietHoursIdentity`：quiet-hours probe 身份判断（`qq`/`douyin`/`wechat`/`weixin` 与规范 hub 匹配、错误分组/账号拒绝）；`newDelayedOutboundRecord` 规范分组与 `source_channel`；已有静默延迟任务 correlation 校验（修复 line 990 误拒）；AI 回复补偿持久化规范 `GroupCode`。
- `TestChannelGroupRuntimeNormalization_ChannelCapsAlias`：`wechat_official`/`weixin` 出站渲染与能力读取；未知渠道仍拒绝。
- `TestChannelGroupRuntimeNormalization_SupplyChainEventHubGroupMatches`：`event.GroupCode=wechat` 匹配已存 `hub.GroupCode=wechat_official`。
- `TestChannelGroupRuntimeNormalization_ReadersAcceptLegacyGroup`：统一/历史消息读取以原始查询分组匹配规范 hub、duplicate 兼容。

## 验证命令与结果

测试库环境：`POSTGRES_TEST_HOST=127.0.0.1 POSTGRES_TEST_USER=admin POSTGRES_TEST_PORT=8217 POSTGRES_TEST_DBNAME=user_db_test`（密码取自 `docker inspect mtk-postgres-test`，未打印）；`GOCACHE=/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/go-build-channelgroup`、`GOMAXPROCS=2`、`-p 1`。

- `gofmt -l` 变更文件：无输出；`git diff --check`：通过。
- `go build ./...`：通过。
- `go vet ./internal/channelcaps ./internal/service`：通过。
- 静态门禁：
  - `bash scripts/check-architecture.sh`：通过；
  - `python3 scripts/check-error-leak.py user-server`：通过（新增 0）；
  - `bash user-server/scripts/check-gorm-only.sh`：通过（业务包 0 处 `.Exec(`/`.Raw(`）。
- 集成编译：`go test -p 1 -tags integration -run '^$' ./...`：通过（无 `FAIL`/build error）。
- 定向服务测试（最终代码）：
  - `go test -p 1 -count=1 ./internal/service -run '^(TestChannelGroupRuntimeNormalization_|TestOutboundLifecycleParity_|TestQuietReplay_|TestSendRetry_|TestDelayedReplay|TestInboxIngress_ReplyClaimFailureSchedulesRecoveryWithoutGeneration)'`：通过（`ok hivemtk-user/internal/service 7.921s`）。
  - `go test -p 1 -count=1 ./internal/service -run '^(TestChannelGroupRuntimeNormalization_|TestOutboundLifecycleParity_|TestQuietReplay_|TestSendRetry_|TestDelayedReplay|TestOutboundSender|TestOutboundCapability|TestOutboundRender|TestBridgeFollowService_|TestBridgeFollowFlush|TestInboxReply|TestFAIM01|TestHubIngress|TestSupplyChainIngress|TestUnifiedMessage|TestMessageHistory|TestOutboundLifecycle|TestRecoverStuckDelayedOutbound|TestDispatchDueDelayedOutbound|TestEnqueueDelayedOutbound|TestScheduleAIReplyRecovery)'`：通过（`ok hivemtk-user/internal/service 9.979s`）。
  - 较广相关面：`go test -p 1 -count=1 ./internal/channelcaps ./internal/service -run '^(Test(InboxIngress|SupplyChain|UnifiedMessage|MessageHistory|AutoReply|LeadDiscovery|OfficeHours|SalesEngine|BridgeOutbound|InboxService|InboxList|InboxUpsert|InboxResolve|InboxScope|InboxReplySource|ChannelGroupRuntimeNormalization|WebhookGroup|WebhookAI|LeadReact|BridgeFollow|ChannelCard|CardInteraction|ChannelCaps|WebhookEvents|WebhookRecovery))'`：通过（`ok hivemtk-user/internal/service 135.261s`）；`go test -p 1 -count=1 ./internal/channelcaps`：通过。
- 集成用例：`go test -p 1 -count=1 -tags integration ./internal/service -run '^TestQQOutboundReceipts'`：通过（`ok hivemtk-user/internal/service 1.943s`）。

## 未修复 / 冲突提示

- 未触及并行任务归属文件；合并时注意 `channelcaps` 新增的规范分组别名解析（`manifestFor`）与 P1/P2 对渠道目录/能力表的调整保持一致。
- 残留设计问题（不在本轮禁止修改文件范围内，未改动）：`WebhookEvent.GroupCode` 由模型 Hook 规范化为分组码后，恢复扫描器按 `evt.GroupCode` 还原 `webhookJob.channel` 时，对 `sagex`/`wechat_official` 等原始平台与规范分组多对一的渠道无法还原原始平台（例如 `qq` 与 `douyin` 都落 `sagex`），需要事件表增加原始平台字段或在入站事件中保存原始通道；本轮未新增 schema，记录为后续项。
- 既有测试环境现象：单独运行 `TestSendOutbound_DingTalk_UsesSessionWebhook` / `TestSendOutbound_DingTalk_MsExpiryTimestampSends` 时因测试 DB 未建 `reach_delayed_outbound` 表在基线与本轮均失败（与本次改动无关，已用基线 stash 对照确认）；本轮相关广泛面与定向测试不受影响。
- 本轮未改 `internal/repository`、`internal/controller`、`internal/router`，除集成编译与 `TestQQOutboundReceipts` 外未重复运行其全量测试套件。
