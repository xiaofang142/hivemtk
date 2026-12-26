# 渠道分组整改收尾：生产数据迁移验证与旧债清理

- 日期：2026-12-25
- 分支：`feat/channel-group-architecture`
- 范围：`user-server/`、`user-web/`、`docs/`

## 结论

1. 已用生产库快照在本地真实 PostgreSQL 完成整链迁移验证：`v3.196.0`–`v3.220.0` 全部通过，生产旧账号、通知路由、群控/健康数据均保留并进入通用表。
2. `channel_code` / `ChannelCode` 已从生产运行代码和前端源码彻底移除，统一为 `group_code` / `GroupCode`；旧品牌/旧渠道管理接口与 `/api/channels*` 路由整体删除，仅真实外部回调和协议实现保留。
3. 运行时不再做旧别名兜底；历史别名映射仅保留在迁移包内，用于把旧库真实数据规范化为 canonical `group_code`。

## 生产快照迁移验证

验证方式：从 `mtk-prod` 的 `mtk-postgres` 导出 `user_db` 快照，恢复到本地测试容器独立库后执行迁移链，不触碰线上库。

快照起始状态：`migration_records` 最新版本 `v3.195.0`，旧品牌表仍有真实数据（`channels` 29、`feishu_accounts` 2、`wecom_accounts` 3、`wecom_cs_accounts` 2、`telegram_accounts` 1、`platform_accounts` 1、`channel_accounts` 35、`lead_mining_notify_routes` 11 等）。

### 发现并修复的迁移缺陷

生产快照首次运行在 `v3.206.0` 失败：

- 现象：重建唯一索引 `uk_bridge_sel_health` 失败（SQLSTATE 23505）。
- 根因：多个旧 bridge 渠道（如 `douyin`、`bilibili`）归一为同一 `group_code=sagex` 后，旧唯一键冲突；原实现仅在 `CREATE UNIQUE INDEX` 失败后尝试去重，但 PostgreSQL 事务已因语句失败进入 aborted 状态，后续去重无法执行。
- 修复：在创建唯一索引前先执行 `prepareLegacyUniqueIndexRows`；对 `bridge_selector_health` 的冲突行执行数据保留合并（`attempts`/`hits` 求和、起止时间取最小/最大、保留最小 id），对其余简单唯一索引在创建前预检重复并明确报错，避免事务静默回滚或丢行。
- 测试：更新 `v3_206_0_legacy_brand_columns_drop_migration_test.go` 覆盖旧 `channel` 唯一索引与合并结果。

### 迁移完成后的数据核对

- `migration_records` 已包含 `v3.196.0`–`v3.220.0`。
- `channel_accounts`：35 行全部保留，`group_code` 无空值；`sagex` 19、`web` 6、`wecom` 3、`feishu` 2、`wecomcs` 2、`whatsapp` 2、`telegram` 1。
- `channel_groups`：16 个全局分组（`tenant_id=0`），含全部种子和 `custom`。
- `adapter_accounts`：8 行全部保留（`feishu` 2、`wecom` 3、`wecomcs` 2、`telegram` 1）；`adapter_account_health` 2 行。
- `group_gate_policies` 1 行、`group_gate_members` 0 行。
- `bridge_selector_health`：冲突行由 13 行合并为 4 行，`attempts`/`hits` 求和与原始数据一致（如租户 18 sagex conversationList：71216/71202；messageItem：1017938/952847）。
- `lead_mining_notify_routes`：11 行全部保留，迁移后 `group_code` 为 `custom` 3、`sagex` 8。
- 旧品牌表/旧卡片表/旧 `channels` 已删除；`platform_accounts` 保留（销售驾驶舱仍依赖该通用表）。

生产发布口径：不直接在旧进程仍运行时对线上库单独执行破坏性迁移；应由新版本发布流程在启动时自动执行整链迁移（脚本已通过生产快照验证）。发布前已保留线上快照用于回滚边界判断。

## 运行时代码旧债清理

### 彻底移除 `channel_code` / `ChannelCode`

- 生产 Go 代码与前端源码 `channel_code|ChannelCode|channelCode` 命中为 0。
- DTO、中间件视图、控制器、服务、接口参数中的 `ChannelID` / `ChannelCode` 字段已删除；渠道账号、分组目录、识别码轮换统一使用 `group_code`：
  - `GET /api/channel-groups/catalog`
  - `POST /api/identify-codes/rotate-for-account`（body `account_id`）
- 供应链绑定、线索通知、来源渠道统计等字段统一为 `GroupCode` / `group_code`。
- 运行时移除旧别名兜底：`channelgroup` 仅保留 canonical 分组常量/种子/能力；`sourcechannel` 以显式来源→分组映射给出 canonical 分组；模型保存钩子在持久化边界做显式 canonical 归一；不再用旧别名匹配权限/能力/选路。
- `model/channel_group_code.go`、`capregistry`、`channelcaps`、`bridge`、`channelgw`、`service`、`repository`、`cmd/seed` 均改用 canonical 分组；历史别名表移入 `internal/migration/migrations/legacy_channel_group_code.go`，仅迁移使用。

### 删除旧品牌管理接口与兼容入口

已删除路由、控制器、服务与 DTO：

- 旧品牌账号/群控/健康管理 API：`/api/feishu/accounts*`、`/api/wecom/accounts*`、`/api/wecom/cs-accounts*`、`/api/wecom/health/*`、`/api/telegram/accounts*`、`/api/telegram/gates*`、`/api/whatsapp-cloud/accounts*`、`/api/dingtalk-app/accounts*`、`/api/qq/accounts*`、`/api/wechat/accounts*`、`/api/platform-accounts*` 及其服务/控制器（如 `feishu_account.go`、`wecom.go`、`wecom_health.go`、`telegram_account.go`、`telegram_gate.go`、`whatsapp_cloud_account.go`、`dingtalk_app_account.go`、`qq_account.go`、`wechat.go` 管理段、`platform_account.go`、`platform_account_link.go`、`channel_overview.go` 等）。
- 旧渠道兼容读取接口：`/api/channels`、`/api/channels/options`、`/api/channels/catalog`、`/api/channels/:id`、`/api/channels/:id/tenant-enabled`、`ChannelCompatController`、`controller/channel_group_compat.go`、`channel_overview_routes.go`、旧 edition 兼容接口。
- 前端对应旧 API、旧 store 别名表与旧字段调用全部迁移为 `group_code`；`account-manage.vue`、`identify-code-manage.vue`、`leads/NotifyRoutes.vue`、`channel-manage.vue`、`channelCatalog` store/API 已改造。
- 保留真实运行时边界：`/api/webhook/*`、`/api/channelbus/*`、`/api/chat/public/*`、协议发送/工厂实现及 webhook 处理代码；`router/platform_routes.go` 仅保留微信 webhook 与 TikTok 等非旧管理接口。

### 合并 master 版本控制移除

- 合入主分支 `73334a723 refactor: remove channel edition control` 及后续 `df1d57611`，完整采用删除 `pkg/edition`、`tenant_edition*`、渠道 edition 门控与相关测试的结果；渠道分组 canonical 规则与相关测试适配无 edition 行为。
- 合并后 `go build ./...`、`go vet ./...`、`go test -run '^$' ./...` 全仓通过；capregistry/channelcaps 文档 golden 重新生成一致。
- 测试专用标识符中残留的 `channelCode` 命名已统一改为 `groupCode`；仅历史迁移 `v3_116_0_channel_code_unify.go` 保留其历史命名。

## 验证记录

- 生产快照整链迁移：PASS（`v3.195.0` → `v3.220.0`），生产快照数据核对如上。
- `v3.206`/`v3.197`/`v3.198` 迁移定向回归：PASS；`internal/migration/migrations` 全量包测试 PASS（41.479s）。
- 后端包测试（合入 master 后）：`repository`、`model`、`middleware`、`router`、`bridge`、`channelgw`、`capregistry`、`channelcaps` 全部 PASS；`controller` 全量包测试 PASS（73.074s），`TestWebhookCallbackPlatformIDsStayDistinct` 已修复（`platformAccountChannels` 恢复协议通道集合且不再将 `douyin` 归入平台命名空间），定向复测含 QQ fullchain PASS。
- 静态门禁全部 PASS：`check-architecture.sh`、`check-error-leak.py`、`check-gorm-only.sh`、`check-md-links-offline.py`、`check_im_touchpoints.py`、`check_model_migration.py`、`check-doc-consistency.sh`。
- 前端：`npm test -- --run` 3199 通过 + 唯一 flaky `xcrm_search.test.js` 单文件复测 12/12 通过；`npm run i18n:check` PASS；`npm run build` PASS。
- 后端 `internal/service` 全量回归 PASS（696.998s）；失败用例修复为离线回扫 canonical `isBridgeChannel` 匹配、分组创建拒绝协议别名、通知通道 canonical 归一，并将相关夹具更新为 canonical 期待（不再测试旧别名兜底）。
- 最终代码 HEAD：`82bc07071`；`go build ./...`、`go vet ./...`、`go test -run '^$' ./...` 全部 PASS。

## 生产迁移与发布最终结果（2026-12-26）

- 生产已迁移完成并上线：`8779ec065 fix(db): 兼容迁移前六列 message_hub 唯一索引启动升级`，线上二进制 sha256 `2814a2a7e7f254d26affffc3c462e42d0d6ce6fd7f33dfddb5d8346c08d891dd`，`go version -m` revision `8779ec0656774228c3dc39f966ba2e2559313176`、modified=false。
- 生产 `migration_records` 共 247 行全部 completed，其中渠道分组迁移 `v3.196.0–v3.220.0`（实际 18 个版本：v3.196.0、v3.197.0、v3.198.0、v3.199.0、v3.200.0、v3.204.0–v3.215.0、v3.220.0）全部完成。
- `channel_accounts` 35 行 canonical 分组分布：sagex 19、web 6、wecom 3、feishu 2、wecomcs 2、whatsapp 2、telegram 1；`adapter_accounts` 8、`adapter_account_health` 2、`group_gate_policies` 1、`bridge_selector_health` 4、`lead_mining_notify_routes` 11；旧 `channels`、旧品牌卡片/通道表已不存在；`message_hub` 134,798 行已迁至 `group_code` 且 `platform` 列已删除。
- 发布故障闭环：启动期 `postMigrateMessageHubUniqueIndex` 不识别生产旧六列 platform 索引导致 panic，已补兼容形状并加回归测试；第四轮发布健康检查因遗留远端 pg_dump 访问锁在 60 秒内未完成迁移而停机，终止 dump 后容器启动完成全部迁移，容器与公网 `/api/health` 均 ok，默认口令探针 GREEN（公开 seed 口令 401）。
- 台账：`docs/operations/PROD_TOPOLOGY_CHANGES.md` 已登记发布与迁移记录；`deploy/.api-deploy-state.json` 已更新至 `8779ec0656774228c3dc39f966ba2e2559313176`，回滚点 `/www/wwwroot/hivemtk/user-server/user-server.bak-20261226-001309`，当前 message_hub schema 指纹 `a516d2ebb1fa8fb9d59dd60d5e48601ad8844924e3a8cba122e7ac6e6f9e0240`。

## 深度审计收口（2026-12-26）

- 检查并清理了上一轮遗漏：`msg_hourly_summary` 旧 `platform` 列与别名值、`inbox_assignments.platform`、`platform_accounts` 运行时/种子/驾驶舱依赖、遗留备份/废弃表、14 个旧命名索引、过期 e2e 脚本 `deep_platform_account.sh`。
- 新增并注册迁移 `v3.221.0`，本地从生产快照（迁移前 2026-12-25 dump 与迁移后 live dump）分别复演完整 AutoMigrate + versioned migrations 均通过；完整记录与生产核验见 `docs/operations/PROD_TOPOLOGY_CHANGES.md` 的 2026-12-26 章节。
- 生产已发布 `1f81a12e9`，v3.221.0 已完成，248 条迁移记录全部 completed，健康检查与默认口令探针 GREEN。

## 二轮深度审计与修复（2026-12-26）

- 修复 bridge 分组码资格丢失：`leadMiningGroupCapable` 兼容 canonical 分组能力，`bridgeLeadEventEligible` 对 `event.GroupCode=sagex` 不再误判；新增 `TestBridgeLeadEventEligible_AcceptsCanonicalGroupCode`、`TestLeadMiningGroupCapabilityProjection`。
- 修复 bridge 任务积压：`BridgeLeadWorker` 每租户每 pass 处理 100 条，新增 `TestBridgeLeadWorker_DrainsBoundBatchPerPass`；生产 `bridge_lead_tasks` pending 从 92,786 持续下降，新入站 `bridge_lead_eligible=true`。
- 新增迁移 `v3.222.0` 完成 lead/reply scope canonical 重键与去重（289/108 行、重复 0）、修正 `inbox_assignments.group_code=wecomcs`；修复 `IsolateCycleByID` 缺失 cycle 时 active failure 自动 resolved，旧日志洪泛消失。
- 验证：本地 clone 重演哈希全部校验通过且幂等；`go build ./...`、`go vet ./...`、`make test-go-fast`、部署预检 `make test-go`、前端 vitest/build 及静态门禁均通过。
- 生产已发布 `c5db40ac5`（v3.222.0 迁移 completed，249/249 迁移记录完成，0 failed），容器与公网健康检查 ok、默认口令探针 GREEN；完整发布记录见 `docs/operations/PROD_TOPOLOGY_CHANGES.md` 同名章节，台账 `deploy/.api-deploy-state.json` 已更新。

## 第四轮清债与线上发布（2026-12-26）

- 完成 `sourcechannel.Equal`/`GroupMatches` 调用点审计、`normalizeServiceGroupCode` 单源化、分组能力默认值单源化与 `v3.223.0` 能力补齐迁移；删除 `resolveTenantLegacy`、`webhookAccountGroupByChannel` 与 bridge 过宽分组回落。
- Reach 拆分为原始投递渠道 `channel` 与 canonical 分组 `group_code`，新增 `v3.224.0`；前端 Reach 编辑器/列表改用 11 个投递渠道选项；`ReachSendRequest` 显式校验 channel/group_code，缺失拒绝。
- Swagger、`docs/verification/api-list.md` 全量重生成；i18n 模板动态键识别 + 41 条死词条清理后棘轮通过。
- 验证：`internal/service` 全量 715.092s PASS、迁移全链路回滚 PASS、前端 3200 测试 + Reach 契约 38/38 + build PASS；发布 `b4b4c48a7`，`v3.223.0`/`v3.224.0` completed（251/251），生产 `/api/health` ok、默认口令探针 GREEN、前端 buildId `b4b4c48a7-1798288838312` 上线；发布台账见 `docs/operations/PROD_TOPOLOGY_CHANGES.md`。

## 第五轮审计清债与线上发布（2026-12-27）

- 后端审计子智能体与服务/契约子智能体只读复核：无活动 `channel_code`/`ChannelCode` 非迁移代码，旧 `/api/channels*` 等管理端点无注册；本轮修复真债务后提交 `cd615c424`。
- 绑定契约：去除 `channel_type` 与 `group_code` 双字段兜底，前后端统一 `group_code` canonical；`ValidateBridgeOutboundCapabilityPreflight` 对 `direct_api` 已知分组放行，桥接渠道仍按能力格校验。
- 迁移与 Reach：迁移别名表委托 `sourcechannel` 单源；Reach 工具桥按原始 `Channel` 分发并补齐 jd/bilibili/weibo/personal_wx 与生产 fallback 装配；合规策略/计数/审计日志、限流表、会话技能、DNC/ContactConsent 统一 canonical/归一化口径；新增 `v3.225.0` 归档空 channel active pipeline、取消空 channel 活跃 job。
- 文档脚本：活文档与回归脚本移除已删旧品牌/旧 channels 路由，改指 `/api/adapter-accounts` 与 `/api/channel-groups`；历史报告保留。
- 验证：全量 Go 回归 RC 0（`/tmp/go_full_v3225_final.log`，含 service 全量约 715s）、迁移全链路 PASS、前端 303 文件/3200 测试与 build PASS、gofmt/build/vet PASS；`make audit` 仅外部 worktree 本地 8204 dev server 默认口令探针 RED（未触碰）。
- 生产发布与核验：`cd615c424` 部署成功（容器启动 `2026-12-26T17:31:26Z`，回滚点 `user-server.bak-20261227-012932`），前端 buildId `cd615c424-1798306228375` 上线；`v3.225.0` completed（252/252），生产空 channel pipeline 已归档、仅 id10 wecom active，`/api/health` ok、默认口令探针 GREEN、鉴权路由探针符合预期。
- 剩余待决观测（非本轮代码债务）：DNC/同意按 canonical group 隔离（同组平台共享，待产品确认）；`sourcechannel.GroupCode` 未知透传与 `channelgw.GroupCodeOf` 空串双标准；resolver/runtime 缺分组行默认能力回落；通知/集成表保留 raw 平台领域词汇。生产历史 pending 由 OutboxReclaimSweep 7 天回收，账号57 无 bridge 客户端导致 pending 属预期；供应链模型 `merchant-sensenova-t18` 仍有间歇超时需持续监督。
