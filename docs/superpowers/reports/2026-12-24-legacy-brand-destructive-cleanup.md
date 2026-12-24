# 旧品牌破坏性清理收尾记录

- 日期：2026-12-24
- 分支：`feat/legacy-backend-cleanup`
- 工作树：`/Users/xiaofang/worktrees/hivemtk-legacy-backend-wt`
- 基线提交：`b991810e6`（`feat/legacy-brand-cleanup` 合入基线）

## 历史基线已完成（b991810e6 及更早）

1. 仓储分组作用域改为只按 `group_code` 过滤：移除 `message_hub_group_scope.go` 中 `platform`/`channel`/`channel_type` 旧列回退，更新仓储调用点为 `groupCodeScope`、`groupCodeScopeWithAlias`、`groupCodeScopeSQL`、`groupCodeScopeSQLWithAlias`、`groupCodeScopeWithEmpty`。集成域保留规范化平台编码（`normalizedIntegrationGroupCode` / `integrationGroupCodeScope`）。
2. 新增破坏性迁移 `v3.205.0`（`v3_205_0_legacy_brand_schema_drop_migration.go`）：
   - 回填 `channel_event_audits` / `channel_interactions` 的 `group_code`，重建唯一索引为 `(tenant_id, group_code, account_id, ...)`，删除旧 `channel` 列；
   - 删除旧品牌遗留表 `personal_wechat_accounts`、`channel_identify_codes`；
   - 兜底转换并删除历史枚举类型 `channel_type_enum`、`platform_type_enum`；
   - 修正集成域未映射 `platform` 对应的 `group_code`。
3. 事件证据模型、仓储、服务与测试改用 `GroupCode`，同步更新历史迁移对旧列的兼容，并新增 `v3.205.0` 幂等/破坏性迁移测试。
4. 曾记录一批旧品牌列、旧品牌表与旧前端模块保留清单；本轮继续对其中的 57 个旧列完成破坏性删除。

## 本轮新增完成

### 1. `v3.206.0` 旧品牌列破坏性迁移

- 新增 `user-server/internal/migration/migrations/v3_206_0_legacy_brand_columns_drop_migration.go` 及测试，注册到 `initial_schema.go`。
- 对 57 张表的旧列逐一执行：确保 `group_code` 存在 → 从旧列回填 `group_code` → 非集成域按 `channelgroup.LegacyChannelGroupCode` 归一、集成域保留规范化平台编码 → 补建 `group_code` 索引 → 重建涉及旧列的约束/索引 → `DROP COLUMN IF EXISTS` 旧列。
- 迁移目标覆盖：
  - 渠道/消息域：`channel_accounts.channel_id`、`message_hub.platform`、`inbox_conversations.platform`、`webhook_events.platform`、`channel_agent_bindings.channel_type`、`bridge_accounts.channel`、`platform_channel_accounts.platform`、`reach_delayed_outbound.platform`、`ai_reply_recovery.platform`、`reply_message_scopes.platform`、`conversation_memberships.platform`、`conversation_message_dispositions.platform`、`message_tombstones.platform`、`message_trace.channel`、`profile_batches.platform`、`reach_deferred_outbound.channel`、`customer_sessions.platform`、`lead_mining_judgements.platform`、`lead_mining_notify_routes.channel`、`agent_quality_policies.platform`、`agent_quality_receipts.platform`、`profile_tag_evidence.platform`、`profile_tag_suggestions.platform`、`profile_tag_vocabulary.platform`、`reply_group_grants.platform`、`reply_dispatch_decisions.platform`、`customer_channels.channel`、`reach_pipelines.channel`、`reach_jobs.channel`、`llm_session_states.platform`、`platform_accounts.platform`、`after_sales.platform`、`channel_route_rules.channel`、`contact_consent_events.channel_scope`、`contact_preferences.channel`、`customer_do_not_contact.channel`、`customer_profile_tasks.platform`、`user_blacklist.platform`、`bridge_selector_health.channel`、`supply_chain_notification_events.channel`、`business_account_authorizations.channel`、`profile_subject_progress.platform`、`agent_quality_samples.platform`、`customer_profile_runs.platform`、`lead_demand_evidence.platform`、`lead_analysis_scopes.platform`、`reach_compliance_log.channel`、`bridge_follow_events.channel`。
  - 集成/通知域（保留平台/通知通道编码，不归一为 custom）：`integration_accounts.platform`、`sync_logs.platform`、`external_customers.platform`、`external_orders.platform`、`external_products.platform`、`integration_templates.platform`、`tenant_notify_senders.channel`、`lead_notice_events.channel`、`lead_notify_outbox.channel`。
- 历史迁移（v3.18 / v3.18.1 等）补齐缺列兼容，避免在已删旧列库上重跑失败；同步更新 `v3.82` 平台消息 ID 迁移与消息表结构脚本/回滚脚本中的列名。
- `Down` 为空操作：按用户授权不考虑备份与回滚，本迁移不可逆。

### 2. 业务代码统一使用 `group_code` 与分组/账号能力字段

- `model` 侧所有相关 `BeforeSave` 改为无旧列回退：普通业务表用规范化分组编码（旧渠道码映射到分组码），通知/集成域表保留规范化集成平台编码。
- 通知链路（`LeadNoticeEvent`、`LeadNotifyOutbox`、`LeadNotifyDelivery`、`TenantNotifySender`）统一使用 `integrationGroupCodeScope` / 集成平台作用域，`in_app`/`telegram` 等不再被误映射为 `custom`。
- 能力与账号解析：
  - `capregistry.CapabilityProductMatches` 支持请求侧/存储侧 canonical 与 legacy 分组的对称兼容；
  - 显式出站账号校验仅在请求通道映射到已知分组时做分组不匹配拒绝，未知通道交由能力层返回 `unknown_capability`；
  - `ChannelResolver` 仅按 `group_code` 判定归属，`ResolveTrusted` 增加账号分组与解析分组一致性检查；
  - 桥接身份解析按 group-only SageX 规则处理 `qq`/`personal_wx`/`wecom_listener` 等平台频道与 SageX 频道。
- 入站/出站兼容：
  - `IncomingContext` 增加 `SourceChannel`，原始平台在入站链路保留用于客户身份/OneID 派生与会话稳定 ID，仓储写入仍使用规范化 `GroupCode`；
  - `persistMessage` 在原始平台与规范分组不同时写入 `Extra["source_channel"]`，个人微信、线索、画像、客户 360、供货链来源权限统一通过 `messageSourcePlatform` 读取原始平台；
  - 会话稳定 ID 继续使用原始来源平台，仓储 `group_code` 使用规范分组；`faqHasPriorAnswer` 按规范化分组比较会话归属；
  - 出站 `bridgeOutboundExtra` 与静默时段来源 turn 计算使用规范化分组，保证与入站 trace turn 一致；
  - `historyToEvent`/`ToEvent` 保留原始来源平台 `GroupCode` 到入站管线，由 `persistMessage` 统一归一化并落 `source_channel`。
- 仓储与接口修复：
  - `BridgeSelectorHealth` 服务层按规范化分组过滤/回显，修掉旧平台上报与规范行不匹配返回空的问题；
  - 全局渠道预设写入（`channels.tenant_id=0`）改为显式保留 0，避免 GORM 默认值把全局模板写成租户 1 导致渠道目录为空；
  - 企微/微信客服账号更新允许在托管分组内更新策略，仍拒绝改分组或改为非 `dm` 类型；
  - `CustomerChannel`、未核验订单计数、出站/回放/通知/客户来源等链路均已切换分组语义并补齐测试夹具。
- 全仓测试夹具与断言按 `group_code` 分组语义更新，保留旧入口与旧字段接收场景测试。

### 3. 本轮验证命令与结果（测试库 8217 / `user_db_test`，独立 `GOCACHE`）

- `go test -p 1 -count=1 ./internal/service`：PASS（725.497s）
- `go test -p 1 -count=1 ./internal/model ./internal/migration/migrations ./internal/repository ./internal/controller ./internal/monitor ./internal/bridge ./internal/channelgw ./internal/router ./internal/pkg/db ./internal/capregistry ./internal/channelcaps ./internal/pkg/tenant`：全部 PASS（model 5.688s / migrations 42.874s / repository 114.498s / controller 82.054s / monitor 1.141s / bridge 7.406s / channelgw 6.015s / router 36.403s / pkg/db 112.275s / capregistry 0.018s / channelcaps 0.012s / pkg/tenant 0.353s）
- `go build ./...`、`go vet ./...`、`go test -run '^$' ./...`：PASS（全包编译通过）
- `gofmt -l`（全部修改/新增 Go 文件）无输出，`git diff --check` 通过；本轮新增代码无说明性注释（并移除 `v3.18`/`v3.18.1` 新增注释与 `proactive_reach.go` 字段注释）。

## 本轮未完成项（精确范围）

### 仍保留的旧品牌入口与兼容层

- 品牌目录：`channels` 表、`model.Channel`、`ChannelRepository`、`ChannelMasterService`、`ChannelController`、`ChannelService`/`ChannelCatalogService`、`ChannelResolver` 及 `/api/channels` 等旧入口仍保留可达，未删除。
- 品牌账号表与模型：`wecom_accounts`、`feishu_accounts`、`telegram_accounts`、`whatsapp_accounts`、`whatsapp_cloud_accounts`、`dingtalk_app_accounts`、`qq_accounts`、`wechat_accounts`、`slack_accounts`、`onebot_accounts`、`wecombot_accounts`、`wecom_cs_accounts`、`custom_accounts` 等，以及对应 `model/wecom.go`、`model/feishu.go`、`model/whatsapp_account.go`、`model/im_platforms.go`、`model/dingtalk_app_account.go`、`model/wechat_account.go` 与相关服务/仓储仍在使用。
- 品牌业务表：`whatsapp_message_templates`、`whatsapp_sessions`、`whatsapp_drafts`、`whatsapp_jobs`、`whatsapp_job_details`、`whatsapp_message_queues`、`whatsapp_queue_statuses`、`whatsapp_group_messages`、`whatsapp_messages`、`feishu_messages`、`feishu_customers`、`wecom_messages`、`wecom_customers`、`wecom_groups`、`wecom_group_members`、`wecom_tags`、`telegram_group_gates`、`telegram_group_members`、`douyin_cards`、`douyin_card_activities`、`kuaishou_cards`、`kuaishou_card_activities`、`xiaohongshu_cards`、`xiaohongshu_card_activities`、`xianyu_cards`、`xianyu_card_activities`、`tiktok_cards`、`tiktok_card_activities`、`community_groups`、`community_members`、`community_messages`。
- 协议/DTO 仍接收旧品牌字段与旧渠道入参（用于入口兼容与旧客户端）；内部核心路由/策略已使用 `group_code` 与账号/分组能力字段，但旧字段解析/响应映射兼容层尚未移除。
- 旧前端未挂路由历史模块仍存在：`user-web/src/views/feishu/FeishuAccount.vue`、`user-web/src/views/telegram/{account,gate}.vue`、`user-web/src/views/whatsapp/*`、`user-web/src/views/whatsappBot/*`、`user-web/src/views/whatsappCloud/WhatsappCloudAccount.vue`、`user-web/src/views/wecomAccount/*`、`user-web/src/views/{douyinCard,kuaishouCard,xiaohongshuCard,xianyuCard,tiktokCard}/*`，以及对应 API 文件与单测。
- 存量数据与旧品牌业务表尚未做删除或彻底迁移；部分旧表/旧模型字段仍服务历史品牌功能。
- `v3.206.0` 的 `Down` 不提供回滚（用户明确不考虑备份/破坏性清理），删除后的旧列只能从备份或上游迁移重建恢复。
