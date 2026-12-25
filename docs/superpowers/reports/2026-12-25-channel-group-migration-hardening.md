# 渠道分组历史迁移加固交付报告

- 日期：2026-12-25
- 基线：`2c2ec55a0`
- 分支：`fix/channel-group-migration-hardening`
- 工作树：`/Users/xiaofang/worktrees/hivemtk-channel-group-agent-migration-hardening`
- 代码提交：`e24ddb6f3`（本报告随文档提交单独入库）
- 范围：仅修改本次迁移加固相关生产代码、迁移测试、定向服务测试与本报告；未改动主工作树及其他 worktree，未 push。

## 一、修改摘要

### 1. `channel_groups` 全局目录 `tenant_id=0` 语义收敛

- `user-server/internal/model/channel_group.go`：
  - `TenantID` 标签由 `default:1` 调整为 `default:0`；
  - `BeforeSave` 强制 `TenantID=0`，覆盖种子、自定义分组创建与更新入口。
- `user-server/internal/repository/channel_group.go`：`Create` 入口同样强制 `group.TenantID=0`。
- 新增 `user-server/internal/migration/migrations/channel_group_migration_helpers.go`：
  - `ensureGlobalChannelGroupCatalog` 幂等执行 `ALTER TABLE channel_groups ALTER COLUMN tenant_id SET DEFAULT 0`，并将既有 `tenant_id<>0` 行更新为 `0`（仅更新 `tenant_id`，保留名称、方向、能力、启停、排序、备注等其它字段）。
- `v3_196_0`、`v3_211_0`、`v3_215_0` 在 AutoMigrate 后、种子/治理前调用上述归一，避免旧库列默认值 `1` 继续把种子写成非全局行；`v3_215_0` 同时作为既有行归一入口，无需新增 `v3.216.0`。
- 测试更新：
  - `v3_196_0` 断言全部种子与实际落库行 `tenant_id=0`，并验证自定义组创建后落库为 `0`；
  - `v3_215_0` 预置 `tenant_id=77` 历史行，断言迁移后归一并保留字段，同时断言列默认值为 `0`；
  - `v3_211_0` 预置历史非零租户既有分组，断言治理后归零且保留字段；
  - `internal/service/channel_group_governance_test.go` 断言管理端创建的自定义分组实际落库 `tenant_id=0`。

### 2. `v3.211.0` 保留旧 `channels` 租户自定义渠道并回填账号

- 核对旧 `channels` 模型（`git show 0d871cb1d^:user-server/internal/model/channel.go` 与 `migrations/088_channels.sql`）确认旧列为 `id/tenant_id/name/code/type/enabled/remark/created_at/updated_at`，不存在 `sort_order`；迁移动态读取实际存在列，`remark`、`sort_order`、时间戳缺失时使用安全默认值。
- 在 DROP `channels` 前新增自定义渠道迁移：
  - 已知规范码和旧品牌/平台别名仍按 `channelgroup.ResolveLegacyChannelGroupCode` 归一（如 `douyin -> sagex`、`weixin -> wechat_official`、`wecom_listener -> sagex`）；
  - 未命中别名且 `channel_groups` 中不存在的旧 code 规范化（小写去空格）后插入为全局自定义分组；
  - 字段映射：保留 `name`、`remark`、`enabled`、`sort_order`（若存在）；`direction=both`（旧 `type` 为 `dm/group` 会话形态而非新方向语义，不误映射为 inbound/outbound）、`outbound_path=direct_api`、`mine_mode=direct`、`transports=["http"]`、`capabilities={"webhook":true,"legacy_channel_type":"<旧type>"}`；
  - 若多个旧渠道行（跨租户或大小写/空格归一后）落到同一自定义 code，合并为单个全局分组；元数据确定性地优先 `tenant_id=0`、否则最小 `id` 的代表行，并在 `channel_migration_audits` 写入 `artifact_kind='legacy_channel_duplicate'`、`artifact_name=<code>` 的审计记录（含来源 channel_id/tenant_id/code 列表）；
  - `channel_accounts.group_code` 回填优先按 `channel_id -> 旧 channels 行 -> 新组 code` 映射，且会把旧版本 `v3_196.0` 已兜底写成 `custom` 的账号恢复为自定义组 code，解决“账号退化为 custom”；缺失渠道、空 code 等仍兜底 `custom`；
  - 既有非空别名（`wecom_listener`、`weixin` 等）和 `channel_groups` 中已有自定义编码继续归一/保留；
  - `channel_preset:<customcode>` 按归一后的分组 code 生成 `channel_group_enabled:<group_code>`，并删除旧键；
  - `channels` 表不存在时跳过旧渠道迁移，账号空值兜底 `custom`、幂等重跑不报错。

### 3. `v3.212.0` / `v3.213.0` 冲突 fail-closed

- `v3.212.0`：
  - 写入 `adapter_accounts` 前检查旧表与目标表 `(group_code, id)` 冲突；写入 `adapter_account_health` 前检查旧 `wecom_account_health` 与目标表 `id` 冲突；
  - 移除 `ON CONFLICT ... DO NOTHING`，改为先检测、冲突即返回明确错误；迁移整体处于事务内，出错时旧表、旧表数据及目标既有行全部保留（不执行 DROP）；
  - 无冲突时正常插入、删旧表，二次 Up（旧表已不存在）幂等通过。
- `v3.213.0`：
  - 写入前检查 `telegram_group_gates -> group_gate_policies`、`telegram_group_members -> group_gate_members` 的 `id` 主键冲突以及业务唯一键冲突（策略 `account_id+chat_id`，成员 `account_id+chat_id+user_id`）；
  - 移除 `ON CONFLICT (id) DO NOTHING`，冲突 fail-closed，事务回滚保留旧表与目标行；二次 Up 幂等。
- 测试覆盖：预置冲突目标行时 Up 返回错误且旧表/目标行保留、事务内其它旧表迁移回滚；移除冲突后迁移成功并删旧表；二次重跑幂等；nil 迁移/DB/context fail-closed。

### 4. `v3.206.0` 空 `group_code` 兜底

- 在 `dropLegacyBrandColumn` 的回填/归一之后、DROP 旧列之前，对全部 target 表（含 `integration=true` 表）统一执行 `group_code IS NULL OR BTRIM(group_code)='' -> 'custom'`；旧列已不存在的重跑路径同样兜底。
- 不覆盖已有非空 `group_code`，原有别名映射、集成平台小写归一逻辑保持不变。
- 测试补充：旧品牌列 NULL 且 `group_code=''` 的 `message_hub`、`bridge_accounts`、`integration_accounts`、`contact_preferences`、`reply_dispatch_decisions` 行均落为 `custom`；已有非空 `telegram` 保持不变；旧列已删除后再运行迁移，新出现的空 `group_code` 行仍兜底为 `custom`。

### 5. 迁移版本顺序与 Down

- `initial_schema.go` 注册顺序保持 `v3.214.0`（source_channel 归一）→ `v3.215.0`（分组治理）→ `v3.220.0`（通知旧列 drop）；`TestRegisterMigrations_NoDuplicateVersions` 通过，当前迁移总数 243、末位 `v3.220.0`。
- 全链路迁移测试通过；上述破坏性迁移 `Down` 仍为 no-op（不回滚已归一数据或已删除旧表/旧列）。

## 二、升级与运维要求（破坏性迁移不可逆）

本批迁移包含不可逆的破坏性变更（`v3.206.0` 删除旧品牌列、`v3.211.0` 删除 `channels`/`channel_id`、`v3.212.0`/`v3.213.0` 收敛旧表并 DROP、`v3.220.0` 删除通知旧列等）：

1. 升级前必须完成数据库全量备份（至少涵盖 `channel_groups`、`channel_accounts`、`adapter_accounts*`、`group_gate_*`、`system_config_kv`、`channel_migration_audits` 及所有涉及旧表/旧列）并验证可恢复。
2. 建议停机或维护窗口升级，停止写入流量后再执行迁移，避免迁移窗口内并发创建旧渠道/旧账号数据造成丢失或冲突；迁移期间不要混跑旧版本实例。
3. 迁移为事务内执行；`v3.212.0`/`v3.213.0` 遇到目标冲突会 fail-closed 回滚并保留旧表，需人工核对冲突行后删除/合并目标拦截行再重跑；不会静默丢数据。
4. `Down` 为 no-op，无法回滚已删除的旧表/旧列与已归一的数据；回退唯一途径是使用升级前备份恢复。

## 三、验证记录

测试库环境：`POSTGRES_TEST_HOST=127.0.0.1`、`POSTGRES_TEST_USER=admin`、`POSTGRES_TEST_PORT=8217`、`POSTGRES_TEST_DBNAME=user_db_test`，密码从 `docker inspect mtk-postgres-test` 环境读取（未打印）；`GOCACHE=/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/go-build-channelgroup`，`GOMAXPROCS=2`，`-p 1`。

- 格式：`gofmt -l user-server/internal/model user-server/internal/repository user-server/internal/service user-server/internal/migration/migrations` 无输出。
- 全仓构建：`cd user-server && go build ./...` 通过。
- 静态检查：`go vet ./internal/model ./internal/repository ./internal/migration/migrations ./internal/service` 通过。
- 全迁移测试：`go test -p 1 -count=1 -timeout 15m ./internal/migration/migrations` 通过（`ok hivemtk-user/internal/migration/migrations 44.283s`，含全链路 `TestFullMigrationChainUpThenRollback`、注册唯一性、迁移元数据及各单迁移测试）。
- 模型包：`go test -p 1 -count=1 -timeout 10m ./internal/model` 通过（`ok 2.253s`）。
- 仓储定向：`go test -p 1 -count=1 -timeout 10m ./internal/repository -run '^(TestChannelGroup|TestChannelAccount|TestCreateChannelAccount|TestChannelAccountManageRepository|TestChannelAccountQueries|TestEditionChannelAccount|TestPlatformChannelAccount|TestClueSourceChannel|TestSupplyChain.*ChannelAccount|TestCRMAccountSourceReferences)'` 通过（`ok 3.096s`）。
- 服务定向：`go test -p 1 -count=1 -timeout 15m ./internal/service -run '^(TestChannelGroup|TestChannelAccount|TestSourceChannel|TestChannelCatalog|TestResolveConversationContextID|TestFAIM01|TestSelectLeadNotifyRoutes|TestBusinessAccountScope|TestValidateChannelGroupProvisioning|TestValidateChannelAccountSaveTextLengths|TestChannelRouteRule)'` 通过（`ok 3.501s`）。
- 静态门禁：
  - `bash scripts/check-architecture.sh` 通过；
  - `python3 scripts/check-error-leak.py user-server` 通过（存量 813/171，新增 0）；
  - `bash user-server/scripts/check-gorm-only.sh` 通过（业务包 0 处）。
- 补充实测（非本任务验收范围）：`-tags integration ./internal/router` 的 `TestInboxPolicyRouterAcceptance_ProductionAssembly` 已能通过生产迁移全局分组 `tenant_id=0` 前置断言，但后续在“启用自动回复前请选择智能体”校验处失败；该断言/夹具缺口为基线既有（本分支未改 channel account 策略校验），`TestInboxPolicySageXUploaderAcceptance` 因未设置 `SAGEX_UPLOADER_ACCEPTANCE=1` 按设计跳过。

## 四、未解决项

- 本任务清单（`tenant_id` 归零、旧 channels 自定义保留、`v3.212.0`/`v3.213.0` 冲突 fail-closed、`v3.206.0` 空分组兜底、版本顺序与 Down 说明）范围内无剩余未解决项。
- 外部既有项：上述 router integration `TestInboxPolicyRouterAcceptance_ProductionAssembly` 需在后续独立任务中为夹具补充智能体绑定/更新断言，与本迁移加固分支无关；本分支未修改该测试以免弱化原有策略校验。
