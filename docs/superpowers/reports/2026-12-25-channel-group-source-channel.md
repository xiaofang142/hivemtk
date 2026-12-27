# 渠道分组整改 P1：source_channel / SourceChannel 值域统一

- 日期：2026-12-25
- 分支：`fix/channel-group-p1-source-channel`
- 工作树：`/Users/xiaofang/worktrees/hivemtk-channel-group-agent-p1-source`
- 基线：`0d871cb1d`
- 代码提交：`884180939`（`fix(channel-group): 统一来源渠道值域归一与迁移`）
- 范围：`customers.source_channel` / `clues.source_channel` 写入与读取口径统一；未修改 P0 通知选路文件、分组治理文件与前端适配器禁止文件。

## 方案与边界

采用“保留原始来源平台，业务比较/统计/过滤/路由统一经分组归一”策略：

- 新增共享包 `user-server/internal/pkg/sourcechannel`：
  - `Normalize`：把历史品牌别名归一为规范来源平台码（`xhs`→`xiaohongshu`、`weixin`→`wechat`、`wx_personal`/`wechat_personal`/`personal_wechat`→`personal_wx`、`wecom_cs`/`qywx`/`wechat_work`/`work_weixin`/`wework`→`wecom`、`tg`→`telegram`、`lark`→`feishu`、`tmall`/`taobao_web`/`qianniu`→`taobao` 等），同时接受常见中文别名；已知分组码保留，未知码仅做小写去空白，空值保持为空。
  - `GroupCode`：`douyin`/`xiaohongshu`/`xhs`/`personal_wx`/`qq`/`kuaishou` 等→`sagex`；`wechat`/`weixin`/`wechat_official`→`wechat_official`；`wecom`/`wecom_cs`/`qywx`→`wecom`；`wecomcs`→`wecomcs`；`custom`→`custom`；`web_embed`→`web`；空值→空串；未知值保留归一后的原值。
  - `Matches`、`IsKnown`、`IsPersonalWechat`、`IsWebVisitor`、`GroupMembers`（返回同组全部历史拼写/规范码，用于线索列表过滤 SQL）。
- 保留 `source_channel` 存原始平台用于展示、归因、个人微信/网页访客身份、客户来源修复和 OneID 派生；不新增 `source_platform` 列，不丢失历史数据。
- 模型层新增 `user-server/internal/model/source_channel.go`：`Customer.BeforeSave`、`Clue.BeforeSave` 调用 `sourcechannel.Normalize`，补齐原 `model/channel_group_code.go` 未覆盖的 `SourceChannel` 钩子。
- 迁移 `v3.214.0`（`v3_214_0_source_channel_normalize_migration.go`，注册于 `initial_schema.go`）幂等扫描 `customers.source_channel` / `clues.source_channel` 非空值并归一已知历史别名；保留 `NULL`、空串、`custom`、已知分组码与未知来源语义（未知来源仅小写去空白），不改写其他表。

## 代码修改摘要

### 写入侧统一

- `service/lead_analysis_archive.go`：线索归档、通知入参、线索分析新建/补全客户统一使用 `messageSourcePlatform(hub)`（归一后的原始平台；无原始平台时回退分组码），OneID 派生与 `applyLeadMiningIdentity` 同步使用该平台。
- `service/profile_tag_evidence.go`、`service/customer_profile.go`、`service/inbox.go`：新建/补全客户统一写入归一后的原始平台。
- `service/crm_customer.go`、`service/customer_import_job.go`（`applyCustomerRecord`）、`service/clue_archive.go`、`service/lead_clue_archive.go`、`service/crm_inbound_origin.go`、`service/smart_cs_orchestrator.go`、`service/webhook_ai.go`、`service/lead_mining_notify_external.go`：CRM 保存、CSV/JSON 导入、线索归档、来源补全、会话上下文、网页回调、外发补全写入前统一 `sourcechannel.Normalize`。
- `service/lead_mining.go`：`leadMiningUnifiedIDFor` / `applyLeadMiningIdentity` 先经 `normalizeCustomerOriginChannel` 归一平台，兼容 `weixin`/`wechat_official`/`xhs`/`wecom_cs` 等历史值。
- `service/customer_orders.go`：外部订单来源平台写入/查询前归一为 `sourcechannel.Normalize`。

### 读取/比较/过滤/统计统一

- `service/customer_origin.go`：`customerOriginPlatformAllowed` 改用 `sourcechannel.Matches`；`normalizeCustomerOriginChannel` 委托共享包，并把 `wechat_official` 映射回 `wechat` 身份平台、`web_embed` 映射为 `web`。
- `service/personal_wechat_identity.go`、`service/web_visitor_identity.go`：`messageSourcePlatform` 归一原始平台/分组回退；个人微信、网页访客判断委托共享包。
- `service/customer_360.go`、`service/customer_360_messages.go`、`service/customer_opportunities.go`、`service/lead_analysis_opportunity.go`、`service/business_scope.go`：来源渠道筛选、客户 360 会话/消息归属、商机身份匹配、业务账号授权 `GroupCode` 与原始 `SourceChannel` 比较全部改为 `sourcechannel.Matches`。
- `service/lead_mining_notify_external.go`、`service/lead_analysis_archive.go`：身份派生与客户来源补齐使用归一后的平台。
- `repository/clue_query.go`：线索列表 `source_channel` 过滤改为按组归一并匹配同组全部历史拼写（`LOWER(BTRIM(source_channel)) IN ?`）。
- `repository/clue.go`：`by_channel` 统计先取原始来源分布，再按 `sourcechannel.GroupCode` 合并聚合后按总量降序取前 20，空值继续记为 `unknown`。
- `repository/customer_origin.go`、`repository/message_hub_create_identity.go`、`repository/supply_chain_query_data.go`、新增 `repository/source_channel_scope.go`：按客户 `source_channel` 查询/回查 `message_hub.group_code` 时统一经 `sourcechannel.Normalize` + `channelgroup.LegacyChannelGroupCode`（兼容 `wecom_cs`、`wework`、中文别名及未知来源回退 `custom` 的历史消息分组）。
- `service/lead_notify_content.go`、`service/supply_chain_notification_full_content.go`：通知/联动文案中的来源渠道按归一别名显示中文名。

### 前端

- `user-web/src/stores/channelCatalog.js`：
  - `channelLabel` 支持旧品牌码中文标签（`douyin`→抖音、`xiaohongshu`/`xhs`→小红书、`personal_wx`→个人微信、`wechat`/`weixin`→微信公众号、`wecom_cs`→企业微信、`wecomcs`→企业微信客服、`custom`→通用回调等）、分组码内置中文回退与动态分组名称优先显示；未知码保持原样。
  - `accountOptions` 支持旧品牌原始来源按分组合并匹配账号（如 `douyin`/`xhs` 匹配 `sagex` 分组账号）。
- `user-web/src/views/clue/Statistics.vue`：来源渠道饼图标签经 `channelCatalog.channelLabel` 展示，后端返回分组码时显示中文/分组名。
- 测试更新与新增：
  - 新增 `tests/unit/channel_catalog_legacy_source_labels.test.js`。
  - `analytics_time_windows.test.js` 的 `channelLabel` mock 由固定常量改为直通/已知分组映射（统计页现在会调用真实 `channelLabel`）。
  - `customer360_search_isolation.test.js` 时间线旧断言 `qq - 客户/我方` 更新为 `QQ - 客户/我方`（旧来源码归一后的中文展示预期）。

## 测试与验证

环境：`POSTGRES_TEST_USER=admin`、`POSTGRES_TEST_PORT=8217`、`POSTGRES_TEST_DBNAME=user_db_test`（密码从 `docker inspect mtk-postgres-test` 读取，未输出）；`GOCACHE=/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/go-build-channelgroup`；重 Go 任务 `GOMAXPROCS=2`、`-p 1`。

- 编译与静态检查（最终提交文件树）：
  - `gofmt -l`：无输出；`git diff --check`：通过。
  - `go build ./...`：通过。
  - `go vet ./internal/pkg/sourcechannel ./internal/model ./internal/repository ./internal/service ./internal/migration/migrations ./internal/controller ./internal/router`：通过。
- 新增/受影响定向 Go 测试：通过
  - 包：`internal/pkg/sourcechannel`、`internal/model`、`internal/repository`、`internal/service`、`internal/migration/migrations`
  - 覆盖：`Normalize`/`GroupCode`/`Matches`/`GroupMembers`（`douyin`/`xiaohongshu`/`xhs`/`personal_wx`/`qq`)→`sagex`、`wechat`/`weixin`→`wechat_official`、`wecom_cs`→`wecom`、`wecomcs`、`custom`、空值/未知值；模型 BeforeSave 钩子；迁移幂等/旧值/空值/NULL/nil；线索过滤与统计分组；CRM/导入/画像/线索分析/业务授权/通知展示归一。
- 全量包验证（最终代码提交前一轮全量 + 最后微调后受影响定向复测）：
  - `internal/pkg/sourcechannel`、`internal/model`、`internal/repository`、`internal/controller`、`internal/router`：通过（repository 340.853s、controller 220.719s、router 68.787s，机器并发负载下耗时偏长）
  - `internal/migration/migrations`：通过（136.735s，含 `v3.214.0` 与全链路迁移用例）
  - `internal/service`：全量通过（1770.509s，高负载下运行）；最终少量比较逻辑调整后定向复测通过（`Test(SourceChannel|ClueSourceChannel|BusinessAccountScope|CustomerOrders|Customer360GroupHistory|Customer360PrivateHistory|Customer360Message|LeadAnalysis|CustomerImport|CustomerOrigin|CustomerCommerce|ProfileEvidence|LeadManualArchive)`：sourcechannel 0.012s / model 0.624s / repository 16.839s / service 58.015s）
- `-tags integration`：
  - 可编译包 `internal/model`、`internal/repository`、`internal/controller`、`internal/router`、`internal/migration/migrations` 的 `-tags integration -run '^$'` 编译检查通过。
  - `internal/service` 在 `-tags integration` 下基线已有非本任务文件编译错误：`customer_journey_identity_test.go` 等仍引用已删除字段 `Platform`（`model.CustomerSession`/`model.MessageHub`/`repository.LeadAnalysisIdentity`/`LeadJudgeContext`），提交前该文件未在本分支改动；因此无法运行带 integration 标签的 service 用例（非标签全量 service 已通过）。该项为基线存量阻塞，需由集成测试修复子任务处理后补跑。
- 静态门禁：
  - `bash scripts/check-architecture.sh`：通过。
  - `python3 scripts/check-error-leak.py user-server`：通过（新增 0）。
  - `bash user-server/scripts/check-gorm-only.sh`：通过（业务包 0 处 `.Exec(`/`.Raw(`）。
- 前端（临时 symlink 主仓 `node_modules`，未提交）：
  - 相关 30 个 vitest 文件（含新增 `channel_catalog_legacy_source_labels.test.js`、统计页/Customer360/CRM/渠道下拉等）全部通过（418 个用例；`customer360_search_isolation.test.js` 更新预期后复跑通过）。
  - `npm run i18n:check`：通过。
  - `npm run build`：通过（高负载下 1m41s）。

## 与并行子任务合并注意点

- P0 通知选路子任务文件（`service/lead_notify.go`、`repository/lead_mining_notify_route.go`）本分支未修改。本分支线索分析归档开始把 `clue.SourceChannel` 写为归一后的原始平台（如 `douyin`/`xiaohongshu`/`wechat`/`weixin`/`wecom_cs`）；合并后需确认 P0 的 `LeadNotifySourceChannelCode`（历史符号，现已随旧渠道码下线）/通知路由按 `sourcechannel.GroupCode` 把原始平台归一到通知路由分组，避免路由仍按原始平台字面量匹配（可直接复用 `internal/pkg/sourcechannel`）。
- 分组治理子任务文件（`model/channel_group_code.go`、`pkg/channelgroup/channelgroup.go`、`service/channel_group*.go`、`repository/channel_group.go`、`controller/channel_group.go`）本分支未修改。本分支新增独立文件 `model/source_channel.go` 提供 `Customer`/`Clue` 的 `BeforeSave`；若分组治理分支也在 `model/channel_group_code.go` 为同类型新增 `BeforeSave`，合并时需去重并保留 `sourcechannel.Normalize` 行为。`internal/pkg/sourcechannel` 依赖 `channelgroup` 现有映射（`wecom_cs`→`wecom`、`wecomcs`→`wecomcs`、`wechat`/`weixin`→`wechat_official`）；若其调整旧码映射需同步 `sourcechannel` 与新测试。
- 前端禁止文件（`channels/*.vue`、`ChannelAccess.vue` 等）未修改；仅改 `stores/channelCatalog.js`、`views/clue/Statistics.vue` 与对应测试。
- 兼容边界：`source_channel` 历史已存的规范分组码（如 `sagex`）无法还原原始品牌，保留并按分组显示；未知来源值在 `source_channel` 中保留（不强制归 `custom`），但回查 `message_hub.group_code` 时沿用 `channelgroup` 默认 `custom` 兜底。
- 剩余项：仅上述 `-tags integration` 下 `internal/service` 基线存量测试文件引用已删字段导致无法编译/运行；无本任务范围内未处理的功能缺陷。
