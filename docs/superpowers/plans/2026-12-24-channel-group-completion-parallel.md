# 分组编码整改收尾并行计划

- 日期：2026-12-24
- 基线：`feat/channel-group-architecture@23f54421a`
- 目标：完成剩余 repository 分组作用域化、无 GroupCode 模型迁移、webhook/通知/AI 去品牌分支、前端品牌清理、数据库最终清理迁移及全量回归。
- 协作方式：五个子智能体分别在独立工作树/分支开发，不改动主工作树；每项完成后由主会话按依赖顺序集成验证。

## 子任务 A：后端剩余 repository 与 v3.200.0 模型迁移

- 范围：`user-server/internal/model/`、`user-server/internal/repository/`、`user-server/internal/migration/migrations/v3_200_0_*.go` 及测试。
- 内容：
  1. 为剩余无 `group_code` 表补充模型字段、BeforeSave 钩子和 `v3.200.0` 迁移，目标包括 `reply_group_grants`、`customer_channels`、`lead_notice_events`、`lead_notify_outbox`、`integration_templates`、`reach_pipelines`、`reach_jobs`、`llm_sessions`、`llm_usage_daily`、`platform_accounts`、`after_sales`、`channel_route_rules`、`contact_consents`、`customer_do_not_contacts`、`customer_profile_tasks`、`user_blacklists`、`bridge_selector_health`、`supply_chain_notification_events`、`business_account_authorizations`、`customer_commerce` 相关表。
  2. 将剩余 repository 查询从旧 `platform`/`channel`/`channel_type` 条件改为 `messageHubGroupScope` / `legacyColumnGroupScope` / `messageHubGroupScopeWithAlias` / `messageHubGroupScopeSQL`；保留旧品牌隔离与旧列兼容。
  3. 注册新迁移并补迁移测试、定向 repository 测试。
- 出口：`go build ./...`、`go vet`、迁移测试、repository 定向测试 PASS；独立分支提交。

## 子任务 B：webhook / 通知 / AI 剩余品牌分支下沉

- 范围：`user-server/internal/service/webhook*.go`、通知/线索/AI 策略相关 service、对应测试。
- 内容：用 `group_code`、分组能力与账号配置替代剩余品牌 switch；保留旧入口/旧协议字段边界兼容；补回调、handleJob、解析、verify、通知路由、AI 策略测试。
- 出口：相关 service/controller 测试 PASS；独立分支提交。

## 子任务 C：前端品牌清理

- 范围：`user-web/src/constants/channel.js`、`components/ChannelSelect.vue`、`views/channels/`、品牌专属页面/API/i18n、路由兼容。
- 内容：移除品牌选项/别名/映射与品牌专用前端分支，改为表驱动分组/能力/账号通用模型；保留旧路由地址可访问并兼容旧 API；补前端测试与 eslint。
- 出口：相关 vitest 与 eslint 通过；独立分支提交。

## 子任务 D：数据库旧品牌列/表/枚举最终清理迁移

- 范围：`user-server/internal/migration/migrations/v3_204_0_*`、迁移测试。
- 内容：盘点并一次性迁移旧品牌表/列/枚举数据到分组/账号配置结构，提供幂等、可回滚说明的最终清理迁移；不破坏仍在使用的业务数据；登记注册表并测试。
- 出口：迁移测试 PASS；独立分支提交。

## 子任务 E：全量回归、端到端与基线失败处理

- 范围：`user-server/internal/service/channels_delivery_fix_test.go` fixture、全量回归脚本/记录。
- 内容：修复 `TestDispatchFeishu_DecryptsEncryptedEvent` fixture 缺 `platform_channel_accounts` 表问题；补充关键旧入口与分组链路 e2e；执行构建、vet、相关全量测试并输出证据。
- 出口：全量回归通过或明确记录外部阻塞；独立分支提交。

## 集成顺序

1. A 模型与迁移
2. B 后端分支
3. C 前端
4. D 数据清理迁移
5. E 回归与修复

每个子任务在独立 worktree 完成并提交，主会话逐项检查差异后合并，解决冲突并重新运行受影响测试，最终统一推送/报告。
