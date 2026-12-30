# 日志/过程表保留与自动清理方案

> 状态：已实施（代码、迁移、测试）
> 更新时间：2026-12-30
> 范围：`user-server` 的日志/过程表保留清理（当前 15 张表接入规格，其中 8 张已获自动删除批准）

## 1. 背景与目标

2026-12-17 首次梳理线上 `user_db` 时，`trace_events`、`geo_crawler_visits`、`lead_analysis_cycles`、`message_trace`、`lead_mining_judgements` 五张表体积较大，原保留任务因未批准、调度不触发、默认值未补齐而没有实际清理。

2026-12-30 二次审核补充处理：

- `llm_routing_logs`（原 90 天规格但未批准）纳入自动删除批准范围，保留 90 天。
- `agent_quality_receipts` 接入自动清理，保留 30 天，覆盖消息旅程最长 30 天读窗口与质量周样本。
- `lead_analysis_receipts` 接入自动清理，保留 7 天，但仅删除 `state IN ('consumed','review')` 的过期行；`pending`、`frozen` 永不自动删除。
- `message_trace` 移除遗留重复索引 `idx_mt_channel`；保留模型生成的 `idx_message_trace_group_code`。
- 为两张新收据表增加 `(tenant_id, created_at)` 索引，支撑逐租户清理。
- `message_hub` 自动保留链路继续保护 `direction = 'inbound' AND is_read = false` 未读消息与活跃会话最后一条消息，不改变自动删除契约；历史旧未读消息如需处理走单独的数据治理流程，不纳入自动清理。

当前已获自动删除批准的 8 张表：

| 表 | 时间列 | 默认保留 | 附加保护 |
|---|---|---:|---|
| `trace_events` | `timestamp` | 7 天 | 无 |
| `geo_crawler_visits` | `created_at` | 7 天 | 清理含软删行 |
| `lead_analysis_cycles` | `created_at` | 7 天 | 无 |
| `message_trace` | `created_at` | 7 天 | 无 |
| `lead_mining_judgements` | `created_at` | 7 天 | 无 |
| `llm_routing_logs` | `created_at` | 90 天 | 无 |
| `agent_quality_receipts` | `created_at` | 30 天 | 无 |
| `lead_analysis_receipts` | `created_at` | 7 天 | 仅删除 `state IN ('consumed','review')` |

其余 7 张已注册表（`api_logs`、`tool_call_audits`、`feature_flag_eval_logs`、`layer_decision_logs`、`handoff_decisions`、`platform_llm_usage_records`、`operation_logs`）保持 `AutomaticDeletionApproved: false`，清理时返回 `未获明确业务准删契约，保留历史记录`。

## 2. 统一清理框架

- `RetentionCleaner` 按 `tenant.Fanout` 逐租户执行，要求每个租户上下文绑定且非 system scope。
- 每批最多 1000 行，单表单轮最多 50000 行；单轮未清完的积压下一轮续跑。
- 清理任务启动后延迟 2 分钟首次补跑，之后每小时执行一次；同一任务串行执行不重叠。
- `Stop` 通过 context 取消当前轮；取消后未删完的数据下一轮继续。
- `RetentionSpec` 支持 `AutomaticDeletionApproved`、`Enabled`、`DryRun`、`Count`、`Delete`；未显式批准的表不会被删除。

## 3. 实现改动

### 3.1 保留规则与参数种子

- `internal/service/retention_cleanup_tables.go`
  - 现有 13 个 spec 中 `llm_routing_logs` 设置 `AutomaticDeletionApproved: true`。
  - 新增 `agent_quality_receipts` spec：`DefaultDays: 30`、`AutomaticDeletionApproved: true`，读取 `retention.agent_quality_receipts_days`。
  - 新增 `lead_analysis_receipts` spec：`DefaultDays: 7`、`AutomaticDeletionApproved: true`，读取 `retention.lead_analysis_receipts_days`。
  - 规格总数 15，所有 `Days` 闭包保持同一行字面键调用 `GlobalConfigParam().GetInt`，满足配置读取点门禁。
- `internal/service/config_param_seeds.go`
  - 新增 `retention.agent_quality_receipts_days`（默认 30、int、1–3650、步长 1、分类“日志清理”）。
  - 新增 `retention.lead_analysis_receipts_days`（默认 7、int、1–3650、步长 1、分类“日志清理”）。
  - retention 参数种子共 25 个，与 `TestRetentionSeeds_MatchSpecsParity` 对齐。

### 3.2 删除逻辑

`internal/repository/retention_cleanup.go` 的 `DeleteBeforeBatch`：

- 白名单新增 `AgentQualityReceipt`，使用通用单主键 `id` 路径。
- 新增 `LeadAnalysisReceipt` 专用 GORM 路径：
  - 先按 `tenant_id`、`created_at < cutoff`、`state IN ('consumed','review')` 选出最多 `batchLimit` 个复合主键（`hub_id, module`）。
  - 再通过 GORM 删除这些键，并再次带上租户、状态、时间与显式 `tenant_id` 谓词，避免并发状态变更误删。
  - 不使用原始 SQL，满足多租户 GORM 访问门禁。
- 所有路径先校验模型白名单、时间列、隔离租户上下文、context 错误与 batch 上限，非法输入在 SQL 前拒绝。

### 3.3 迁移

新增迁移 `v3.227.0`（`v3_227_0_retention_receipts_indexes_migration.go`，已在 `migrations/initial_schema.go` 注册）：

```sql
CREATE INDEX IF NOT EXISTS idx_agent_quality_receipts_tenant_created_at
  ON agent_quality_receipts (tenant_id, created_at);
CREATE INDEX IF NOT EXISTS idx_lead_analysis_receipts_tenant_created_at
  ON lead_analysis_receipts (tenant_id, created_at);
DROP INDEX IF EXISTS idx_mt_channel;
```

`idx_mt_channel` 是旧遗留索引，与模型 `MessageTrace.GroupCode` 生成的 `idx_message_trace_group_code` 完全重复，删除以降低写入与空间开销。

## 4. 读写影响与边界行为

- `geo_crawler_visits`：7 天保留，30 天统计窗口实际只能看到最近 7 天；软删行同步物理删除。
- `lead_analysis_cycles`：7 天整行物理删除，不区分状态；超时 `running` 正常由调度器标记失败。
- `message_trace`：7 天后整行不可查；30 天打码/90 天清空正文旧任务继续幂等运行。重复索引 `idx_mt_channel` 删除后查询仍走 `idx_message_trace_group_code`。
- `lead_mining_judgements`：7 天后历史判定/反馈不可回看。
- `trace_events`：只保留最近 7 天，旧 `trace_id` 查询返回 `trace not found` 属预期。
- `llm_routing_logs`：保留 90 天，覆盖现有有界报表读取窗口；历史月度报表现从 daily 聚合层回看。
- `agent_quality_receipts`：保留 30 天，覆盖消息旅程 30 天窗口与周质量样本；超期收据不可回查。
- `lead_analysis_receipts`：仅删除过期 `consumed`/`review`；`pending` 等待成批、`frozen` 绑定活跃 cycle 的数据不会自动删除。
- `message_hub`：自动归档保留链路不在本次改动范围，继续保护未读入站消息与活跃会话最后消息；旧未读治理不属于自动保留策略。

## 5. 空间回收

- 稳态每小时删除小批量过期数据，autovacuum 复用页面；首次积压清理后文件不会立即等比例缩小。
- 2026-12-30 生产核查后，在低峰窗口对 `message_trace` 等大表执行 `VACUUM (FULL, ANALYZE)` 或 `pg_repack` 回收空闲空间；`VACUUM FULL` 持排他锁，不放在自动任务内。
- `message_trace` 的重复索引删除需在低峰执行，可与索引迁移一起完成。

## 6. 配置、应急与回滚

- 保留天数通过参数中心调整，无需重启（读取有缓存）；紧急止血可将对应 `retention.<表>_days` 调大或关闭清理任务。
- 根因修复或回滚版本可停止自动删除；已删除的过期日志按策略可丢弃，不需要回补。
- 已批准日志表通过编译期 `AutomaticDeletionApproved` 控制；消息归档表另有 `message_retention_enabled` 与 `message_retention_dry_run`。

## 7. 测试与验收

- 单元/集成测试（`user-server`）：
  - `TestRetentionTableSpecs_RegisteredTables` 断言 15 个 spec、8 张批准表及新增表默认值与开关。
  - `TestRetentionSeeds_MatchSpecsParity` 断言 25 个 retention 种子与默认值。
  - `TestRetentionClosure_OnlyApprovedTablesDeleteExpiredRecords` 断言 8 张批准表过期行删除、其余 7 张保留并返回 skipped。
  - `TestRetentionCleaner_NineTables_TTLBoundaryAndIdempotent`、`TestRetentionCleaner_NineTables_TenantScopeNegative` 覆盖 15 表 TTL 边界、租户隔离与幂等。
  - `TestDeleteBeforeBatch_LeadAnalysisReceiptsPreservePendingAndFrozen` 覆盖 `pending`/`frozen` 永不被删、`consumed`/`review` 分批清理、cutoff 边界与跨租户隔离。
  - `TestDeleteBeforeBatch_AgentQualityReceiptsTTLAndTenantIsolation` 覆盖 30 天边界与租户隔离。
  - repository safety integration 测试覆盖白名单、主键、租户谓词、批大小封顶与 SQL 前拒绝不安全入参。
  - `scripts/check-config-param-readpoints.py`、migration metadata 与 GORM-only 检查通过。
- 线上验收 SQL（发布后）：

```sql
SELECT count(*) AS old_rows FROM geo_crawler_visits WHERE created_at < now() - interval '7 days';
SELECT count(*) AS old_rows FROM lead_analysis_cycles WHERE created_at < now() - interval '7 days';
SELECT count(*) AS old_rows FROM message_trace WHERE created_at < now() - interval '7 days';
SELECT count(*) AS old_rows FROM lead_mining_judgements WHERE created_at < now() - interval '7 days';
SELECT count(*) AS old_rows FROM trace_events WHERE timestamp < now() - interval '7 days';
SELECT count(*) AS old_rows FROM llm_routing_logs WHERE created_at < now() - interval '90 days';
SELECT count(*) AS old_rows FROM agent_quality_receipts WHERE created_at < now() - interval '30 days';
SELECT count(*) AS old_rows FROM lead_analysis_receipts
 WHERE state IN ('consumed','review') AND created_at < now() - interval '7 days';

SELECT indexname FROM pg_indexes WHERE indexname IN (
  'idx_trace_events_tenant_timestamp',
  'idx_geo_crawler_visits_tenant_created_at',
  'idx_lead_analysis_cycles_tenant_created_at',
  'idx_mt_tenant_created',
  'idx_lmj_tenant_created',
  'idx_agent_quality_receipts_tenant_created_at',
  'idx_lead_analysis_receipts_tenant_created_at'
);
SELECT indexname FROM pg_indexes WHERE tablename = 'message_trace' AND indexname = 'idx_mt_channel';
SELECT param_group, key, param_value, default_value FROM config_params WHERE param_group = 'retention' ORDER BY key;
```

同时检查 `user-server` 日志中的 `[retention_cleanup_cron]` 与 `[retention_cleanup]` 记录。

## 8. 发布步骤

1. 合并代码、迁移、测试与设计文档；
2. 发布 `user-server`，确认迁移 `v3.227.0` 执行并创建两张收据表索引、删除 `idx_mt_channel`；
3. 通过参数中心/数据库确认新增 `retention.agent_quality_receipts_days = 30`、`retention.lead_analysis_receipts_days = 7`；
4. 等待启动后约 2 分钟首跑及后续每小时轮次，核对日志与验收 SQL；`lead_analysis_receipts` 首次积压约 9 万行，受每轮预算限制需多轮清理；
5. 低峰执行大表 `VACUUM (FULL, ANALYZE)` 回收空间，并记录前后表大小与数据库大小。

## 9. 已执行的线上操作记录

- 2026-12-17：`trace_events` 3,262,234 行执行 `TRUNCATE TABLE trace_events;`，表大小 2783 MB → 96 KB，数据库 7569 MB → 4808 MB。
- 2026-12-30：二次审核保留策略补齐并发布 `f8d64190b`；生产执行 `v3.227.0`（两张收据索引建立、`idx_mt_channel` 删除）、37 张 `geo_*` 表非租户 18 数据清理（713,005 行，租户 18 完好）、`message_hub` 历史入站未读保留决策与 `VACUUM (FULL, ANALYZE)` 回收，数据库 4,725 MB → 2,425 MB；详见 `docs/operations/PROD_TOPOLOGY_CHANGES.md`。
- 2026-12-30 后续轮次：第二轮自动保留清理 `lead_analysis_receipts` 45,442 行（剩余过期 16 行），其余表继续按窗口清理；批次 3 `VACUUM (FULL, ANALYZE)` 后数据库 2,641 MB。观察到删除过期 `lead_analysis_receipts` 后恢复扫描会把 `message_hub` 中缺少收据的旧入站消息重新纳入分析（`recoveryQuery` 的 `receipt.hub_id IS NULL` 条件），导致删除后短时出现 `lead_analysis_cycles`/`lead_mining_judgements` 新增与 TOAST 回升（首轮删除后 16:45 起新增 5,048 条 cycle，表 479 MB → 646 MB）。这是“7 天硬删除收据 + 保留历史 `message_hub`”组合的副作用，本轮按已批准口径保留，不擅自改动；后续需产品决策归档/tombstone 收据或限制恢复扫描窗口，详见 `docs/operations/PROD_TOPOLOGY_CHANGES.md` 对应记录。
