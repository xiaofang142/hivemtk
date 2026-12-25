# 渠道分组整改：遗留品牌表与旧批量模块清理记录

- 日期：2026-12-25
- 基线：`feat/channel-group-architecture@47ad6d39a`
- 分支：`feat/channel-group-legacy-tables-removal`
- 工作树：`/Users/xiaofang/worktrees/hivemtk-channel-group-agent-legacytables`

## 本轮已完成

1. 新增幂等破坏性迁移 `v3.208.0`（`user-server/internal/migration/migrations/v3_208_0_legacy_brand_tables_drop_migration.go`）并注册到 `initial_schema.go`：
   - 删除社群表：`community_groups`、`community_members`、`community_messages`。
   - 删除旧 WhatsApp 批量模块表：`whatsapp_accounts`、`whatsapp_sessions`、`whatsapp_drafts`、`whatsapp_jobs`、`whatsapp_job_details`、`whatsapp_message_templates`、`whatsapp_message_queues`、`whatsapp_message_queue`、`whatsapp_queue_statuses`、`whatsapp_group_messages`、`whatsapp_messages`。
   - 删除品牌业务遗留表：`wechat_messages`、`feishu_customers`、`feishu_messages`、`wecom_customers`、`wecom_groups`、`wecom_group_members`、`wecom_messages`、`wecom_tags`。
   - 同步清理历史渠道枚举类型 `channel_type_enum`、`platform_type_enum` 与 `channel_migration_audits` 中对应遗留表审计行。
2. 删除对应模型/仓储/服务/控制器/测试夹具，并同步从 `allModels()`、`module_tables.go` 移除：
   - 社群删除 `model/community.go`、`repository/community.go`、`service/community.go`、`controller/community.go`、`dto/community.go` 及相关测试。
   - 旧 WhatsApp 批量模块删除 `model/whatsapp_*`、`repository/whatsapp*.go`、`repository/message_queue.go`、`service/whatsapp{,_provider,_confirmed,_template}.go`、`service/message_queue.go`、`controller/whatsapp{,_group_messaging}.go` 及相关测试。
   - `WeComCustomer`、`WeComGroup`、`WeComGroupMember`、`WeComMessage`、`WeComTag`、`FeishuCustomer`、`FeishuMessage`、`WechatMessage` 模型与专属仓储/落库路径删除；企业微信旧客户/群/消息/标签管理端点改为通用空列表/同步响应，消息统一走消息中台。
   - `proactive_reach_repo.FindActiveAccountID` 的 WhatsApp 账号查找改读 `whatsapp_cloud_accounts.status=1`。
   - `v3.153.0` 历史迁移在 `wecom_messages` 不存在时跳过历史回填，保证全新部署迁移链可执行。
3. 旧入口 URL/API 保持可达不返回 404：
   - 新增 `user-server/internal/router/legacy_brand_compat.go`，`/api/whatsapp/*` 旧批量端点与 `/api/community/*` 旧社群端点统一返回通用 200 响应（写接口仍保留原管理员鉴权组）。
   - `wecom` 旧客户/群/消息/标签端点返回通用空数据响应。
4. 迁移与兼容路由测试：
   - 新增 `v3_208_0_legacy_brand_tables_drop_migration_test.go`（注册、删表、删枚举、清审计、二次执行幂等、nil 入参 fail-closed）。
   - 新增 `internal/router/legacy_brand_compat_test.go`（旧路径均返回 200 通用响应）。

## 本轮未完成项（需后续批次继续）

### 仍保留的旧品牌目录与核心服务

- `channels` 表与 `model/channel.go`、`repository/channel.go`、`service/channel_master.go`、`service/channel.go`、`service/channel_catalog.go`、`service/channel_resolver.go`、`controller/channel.go`、`controller/channel_catalog.go`、`router/channel_routes.go` 中 `/api/channels*` 路由。
- 现有 141 个测试文件引用 `model.Channel`，47 个测试文件依赖 `ChannelMasterService`/`ChannelRepository`/`ChannelResolver`/`ChannelCatalogService` 等；需整体改写为 `channel_groups` + `group_code` 夹具后再删除，避免一次性破坏核心渠道链路。

### 仍保留的旧品牌账号表与模型

- `wecom_accounts`、`feishu_accounts`、`telegram_accounts`、`whatsapp_cloud_accounts`、`dingtalk_app_accounts`、`qq_accounts`、`wechat_accounts`、`slack_accounts`、`onebot_accounts`、`wecombot_accounts`、`wecom_cs_accounts`、`custom_accounts`，以及 `model/wecom.go`（剩余 `WeComAccount`）、`model/feishu.go`、`model/im_platforms.go`、`model/dingtalk_app_account.go`、`model/wechat_account.go`。
- 这些账号表被 `platform_channel_account.go` 映射、webhook/出站/轮询/健康检查、`channel_overview`、`proactive_reach_repo` 与通知发送方选择直接读写；需先落通用适配器账号/凭据配置结构，再迁移凭据与外部账号 ID 并改所有协议适配器引用。

### 仍保留的旧品牌业务表与受保护依赖

- 卡片表与模型：`douyin_cards`/`douyin_card_activities`、`kuaishou_cards`/`kuaishou_card_activities`、`xiaohongshu_cards`/`xiaohongshu_card_activities`、`xianyu_cards`/`xianyu_card_activities`、`tiktok_cards`/`tiktok_card_activities` 及对应 controller/service/repository/DTO/测试与 `reach.card.*` 接线。
- Telegram 群管控表 `telegram_group_gates`、`telegram_group_members`：`internal/service/employee_notify_identity_options.go` 与 `repository/employee_notify.go` 仍通过模型读取；且受保护文件 `internal/service/notification_channel_registry.go`、`internal/service/employee_notify.go`、`internal/controller/employee_notify.go` 属其他子智能体范围，需跨任务协同改造。
- `repository/feishu.go` 的 `FeishuMessageRepository` 仍保留为空装配占位类型（无表无模型无落库），因为受保护文件 `internal/service/notification_channel_registry.go` 调用 `repository.NewFeishuMessageRepository()` 与 `NewFeishuIntegrationService` 签名；待该受保护文件迁移到通用通知发送端口后可一并删除。
