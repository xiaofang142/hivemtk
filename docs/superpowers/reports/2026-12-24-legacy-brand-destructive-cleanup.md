# 旧品牌破坏性清理收尾记录

- 日期：2026-12-24
- 分支：`feat/legacy-brand-cleanup`
- 工作树：`/Users/xiaofang/worktrees/hivemtk-legacy-brand-wt`
- 基线：`feat/channel-group-architecture@2e7edb260`

## 本轮已完成

1. 仓储分组作用域改为只按 `group_code` 过滤：移除 `message_hub_group_scope.go` 中 `platform`/`channel`/`channel_type` 旧列回退，更新全部仓储调用点为 `groupCodeScope`、`groupCodeScopeWithAlias`、`groupCodeScopeSQL`、`groupCodeScopeSQLWithAlias`、`groupCodeScopeWithEmpty`。集成域的平台编码不是渠道品牌，保留未映射平台自身的规范化编码（`normalizedIntegrationGroupCode` / `integrationGroupCodeScope`）。
2. 新增破坏性迁移 `v3.205.0`（`user-server/internal/migration/migrations/v3_205_0_legacy_brand_schema_drop_migration.go`，已注册到 `initial_schema.go`）：
   - 回填 `channel_event_audits` / `channel_interactions` 的 `group_code`，重建唯一索引为 `(tenant_id, group_code, account_id, ...)`，删除旧 `channel` 列；
   - 删除旧品牌遗留表 `personal_wechat_accounts`、`channel_identify_codes`；
   - 兜底转换并删除历史枚举类型 `channel_type_enum`、`platform_type_enum`；
   - 修正集成域未映射 `platform` 对应的 `group_code`（不再全部落到 `custom`）。
3. 事件证据模型、仓储、服务与测试改用 `GroupCode`；同步更新 `migrations/068/069/070` 与 `v3.199` 历史迁移对已删除旧列的兼容；新增 `v3.205.0` 幂等/破坏性迁移测试。

## 本轮未完成项（精确范围）

### 仍保留的旧品牌列

以下旧列仍在模型、仓储查询、服务或测试中被读写，因此未在本轮删除：

`channel_accounts.channel_id`、`message_hub.platform`、`inbox_conversations.platform`、`webhook_events.platform`、`channel_agent_bindings.channel_type`、`bridge_accounts.channel`、`platform_channel_accounts.platform`、`reach_delayed_outbound.platform`、`ai_reply_recovery.platform`、`reply_message_scopes.platform`、`conversation_memberships.platform`、`conversation_message_dispositions.platform`、`message_tombstones.platform`、`message_trace.channel`、`profile_batches.platform`、`integration_accounts.platform`、`sync_logs.platform`、`external_customers.platform`、`external_orders.platform`、`external_products.platform`、`reach_deferred_outbound.channel`、`tenant_notify_senders.channel`、`customer_sessions.platform`、`lead_mining_judgements.platform`、`lead_mining_notify_routes.channel`、`agent_quality_policies.platform`、`agent_quality_receipts.platform`、`profile_tag_evidence.platform`、`profile_tag_suggestions.platform`、`profile_tag_vocabulary.platform`、`reply_group_grants.platform`、`reply_dispatch_decisions.platform`、`customer_channels.channel`、`lead_notice_events.channel`、`lead_notify_outbox.channel`、`integration_templates.platform`、`reach_pipelines.channel`、`reach_jobs.channel`、`llm_session_states.platform`、`platform_accounts.platform`、`after_sales.platform`、`channel_route_rules.channel`、`contact_consent_events.channel_scope`、`contact_preferences.channel`、`customer_do_not_contact.channel`、`customer_profile_tasks.platform`、`user_blacklist.platform`、`bridge_selector_health.channel`、`supply_chain_notification_events.channel`、`business_account_authorizations.channel`。

原因：对应模型仍保留旧字段并广泛参与服务、DTO、测试与前后端契约；删除这些列需要同步改造约 50 张表的写入方与协议响应。部分仓储 SQL 仍有基于旧 `platform`/`channel` 列的关联条件（例如 `outbound_delivery_policy.go`、`delayed_outbound_delivery_policy.go`、`message_hub_inbox_conversation_query.go`、`bridge_offline_replay_repo.go`、`ai_reply_recovery.go`、`dialogue_memory.go`、`message_hub_inbox_syncgap.go`、`platform_channel_account.go`）。

### 仍保留的旧品牌表与对应代码

- 品牌目录：`channels` 表、`model.Channel`、`ChannelRepository`、`ChannelMasterService`、`ChannelController`、`ChannelService`/`ChannelCatalogService`、`ChannelResolver` 及相关路由 `/api/channels`。
- 品牌账号表：`wecom_accounts`、`feishu_accounts`、`telegram_accounts`、`whatsapp_accounts`、`whatsapp_cloud_accounts`、`dingtalk_app_accounts`、`qq_accounts`、`wechat_accounts`、`slack_accounts`、`onebot_accounts`、`wecombot_accounts`、`wecom_cs_accounts`、`custom_accounts` 等；对应 `model/wecom.go`、`model/feishu.go`、`model/whatsapp_account.go`、`model/im_platforms.go`、`model/dingtalk_app_account.go`、`model/wechat_account.go` 及 `service/webhook.go`、`repository/platform_channel_account.go`、`service/channel_account_credential.go`、`service/telegram_gate.go`、`service/telegram_polling.go` 等。
- 品牌业务表：`whatsapp_message_templates`、`whatsapp_sessions`、`whatsapp_drafts`、`whatsapp_jobs`、`whatsapp_job_details`、`whatsapp_message_queues`、`whatsapp_queue_statuses`、`whatsapp_group_messages`、`whatsapp_messages`、`feishu_messages`、`feishu_customers`、`wecom_messages`、`wecom_customers`、`wecom_groups`、`wecom_group_members`、`wecom_tags`、`telegram_group_gates`、`telegram_group_members`、`douyin_cards`、`douyin_card_activities`、`kuaishou_cards`、`kuaishou_card_activities`、`xiaohongshu_cards`、`xiaohongshu_card_activities`、`xianyu_cards`、`xianyu_card_activities`、`tiktok_cards`、`tiktok_card_activities`、`community_groups`、`community_members`、`community_messages`。
- 旧前端未挂路由历史模块仍存在：`user-web/src/views/feishu/FeishuAccount.vue`、`user-web/src/views/telegram/{account,gate}.vue`、`user-web/src/views/whatsapp/*`、`user-web/src/views/whatsappBot/*`、`user-web/src/views/whatsappCloud/WhatsappCloudAccount.vue`、`user-web/src/views/wecomAccount/*`、`user-web/src/views/{douyinCard,kuaishouCard,xiaohongshuCard,xianyuCard,tiktokCard}/*`，以及 `user-web/src/api/{feishu,telegram,whatsapp,whatsappCloud,wecomAccount,wecomcsAccount,douyinCard,kuaishouCard,xiaohongshuCard,xianyuCard,tiktokCard}.js`；路由模块已重定向到 `/channels/accounts` 与消息中心，但这些页面/API 文件及对应单测仍被保留。
- 大量测试与夹具仍通过旧字段/旧表构造数据（如 `user-server/internal/controller/webhook_im_platforms_fullchain_test.go` 之外的大多品牌适配测试、`user-server/internal/repository/integration_test.go` 的 `platform` 字段、`user-server/internal/service/*channel*_test.go` 等），需在后续迁移到 `group_code`/账号映射/分组能力模型时同步改写。

## 验证命令与结果（测试库 8217 / user_db_test，独立 GOCACHE）

- `go build ./...`：PASS
- `go vet ./internal/repository ./internal/service ./internal/controller ./internal/model ./internal/migration/migrations ./cmd/...`：PASS
- `python3 scripts/check-layer-boundary.py`：PASS（跨层违规 0，新增 0）
- `go test -p 1 -count=1 -timeout 15m ./internal/repository`：PASS（234.240s）
- `go test -p 1 -count=1 -timeout 15m ./internal/migration/migrations`：PASS（90.185s，含 `TestFullMigrationChainUpThenRollback`）
- `go test -p 1 -count=1 -timeout 15m ./internal/controller`：PASS（126.435s）
- `go test -p 1 -count=1 -timeout 5m ./internal/model`：PASS（2.945s）
- `go test -p 1 -count=1 -timeout 40m ./internal/service`：PASS（1036.056s）
- `go test -p 1 -run '^$' ./...`：PASS（全部包编译通过）
