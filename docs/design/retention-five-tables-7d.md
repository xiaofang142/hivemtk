# 五张日志/过程表保留 7 天并自动清理设计方案

> 状态：已实施（代码、迁移、测试）
> 范围：`user-server` 的 `geo_crawler_visits`、`lead_analysis_cycles`、`message_trace`、`lead_mining_judgements`、`trace_events`
> 数据口径：按各表时间列保留最近 7 天；时间列早于 `now() - interval '7 days'` 的行由保留清理任务物理删除

## 1. 背景与线上现状

2026-12-17 对线上 `user_db` 的检查结果（`mtk-postgres`，端口 8202）：

| 表 | 大小 | 行数 | 时间列 | 线上时间范围 | 超过 7 天的行 |
|---|---:|---:|---|---|---:|
| `trace_events` | 2783 MB | 3,262,234（已 TRUNCATE） | `timestamp` | 2026-10-22 ~ 2026-12-17 | 已清空 |
| `geo_crawler_visits` | 693 MB | 2,480,346 | `created_at` | 2026-10-20 ~ 2026-12-17 | 2,018,916 |
| `lead_analysis_cycles` | 646 MB | 26,586 | `created_at` | 2026-12-11 ~ 2026-12-17 | 0 |
| `message_trace` | 513 MB | 469,480 | `created_at` | 2026-12-11 ~ 2026-12-17 | 0 |
| `lead_mining_judgements` | 374 MB | 23,908 | `created_at` | 2026-12-11 ~ 2026-12-17 | 0 |

五张表均无外键引用。`trace_events` 已于 2026-12-17 执行 `TRUNCATE`（见第 8 节）。

## 2. 现有保留框架为何未清理

1. `internal/service/retention_cleanup.go` 的 `cleanOne` 在 `RetentionSpec.AutomaticDeletionApproved == false` 时跳过并返回 `未获明确业务准删契约，保留历史记录`；原 `retentionTableSpecs()` 中 9 张表均未打开该开关。
2. `RetentionCleanupTask.run` 使用 `time.NewTicker(24 * time.Hour)`，启动后不补跑；线上发布/重启频繁，任务长期没有触发机会。
3. 原 `trace_events_days` 默认值 30，其余四张表未注册保留规则。

## 3. 目标与口径

- 五张表统一保留 7 天，共享现有 `RetentionCleaner`、`RetentionCleanupTask` 和配置中心。
- 只有这五张表打开 `AutomaticDeletionApproved: true`；其余 8 张已注册表仍保持跳过，不扩大删除范围。
- 按租户隔离删除（`tenant.Fanout` + 租户上下文校验），每批最多 1000 行，单表单轮最多删除 50000 行，未清完的积压下一轮续跑。
- 清理任务启动后延迟 2 分钟首次补跑，之后每小时执行一次；同一任务串行执行不重叠。
- `Stop` 通过 context 取消当前轮；取消后未删完的数据下一轮继续。

## 4. 实现改动

### 4.1 保留规则与配置

- `internal/service/retention_cleanup_tables.go`
  - 五张表 spec 均设置 `DefaultDays: 7`、`AutomaticDeletionApproved: true`，`Days` 通过 `GlobalConfigParam().GetInt(ctx, "retention", "<key>", 7)` 读取。
  - `trace_events` 时间列为 `timestamp`，其余四张为 `created_at`。
  - 配置键：
    - `retention.trace_events_days`
    - `retention.geo_crawler_visits_days`
    - `retention.lead_analysis_cycles_days`
    - `retention.message_trace_days`
    - `retention.lead_mining_judgements_days`
- `internal/service/config_param_seeds.go`
  - 新增上述 4 个新键种子，`trace_events_days` 默认值由 30 改为 7；5 个键均为 int、单位天、范围 1–3650、步长 1，默认值 7，分类“日志清理”。
  - 线上发布后需显式核对/同步 `config_params.param_value = 7`（种子不会覆盖已有值，新键由种子初始化）。

### 4.2 删除逻辑

`internal/repository/retention_cleanup.go` 的 `DeleteBeforeBatch`：

- 白名单新增 `MessageTrace`、`LeadMiningJudgement`、`GeoVisitor`（`geomodel.GeoCrawlerVisit`）、`LeadAnalysisCycle`。
- 按模型选择主键列：`lead_analysis_cycles` 使用 `cycle_id`，其余使用 `id`。
- 候选查询与删除均使用 `Unscoped()`；`geo_crawler_visits` 带 `gorm.DeletedAt`，软删行同样按 `created_at` 物理清除。
- 仍强制租户上下文 bound 且非 system scope，`batchLimit` 封顶 1000。

`internal/service/retention_cleanup.go` 的 `cleanOne` 增加 `maxRows` 预算（`retentionMaxRowsPerRun = 50000`），每个租户循环时按剩余预算收紧批大小，跨租户共享本轮预算。

### 4.3 调度

`internal/service/retention_cleanup_cron.go` 的 `RetentionCleanupTask` 新增 `initialDelay`（默认 2 分钟）与 `runInterval`（默认 1 小时）；`run` 使用 timer 先延迟首跑，再按周期重置，串行执行并响应 `ctx.Done` / `stopCh`。

### 4.4 索引迁移

新增迁移 `v3.163.0`（`v3_163_0_retention_five_tables_index_migration.go`，已在 `initial_schema.go` 注册），以 `CREATE INDEX IF NOT EXISTS` 创建 5 个组合索引：

```sql
CREATE INDEX IF NOT EXISTS idx_trace_events_tenant_timestamp
  ON trace_events (tenant_id, timestamp);
CREATE INDEX IF NOT EXISTS idx_geo_crawler_visits_tenant_created_at
  ON geo_crawler_visits (tenant_id, created_at);
CREATE INDEX IF NOT EXISTS idx_lead_analysis_cycles_tenant_created_at
  ON lead_analysis_cycles (tenant_id, created_at);
CREATE INDEX IF NOT EXISTS idx_mt_tenant_created
  ON message_trace (tenant_id, created_at);
CREATE INDEX IF NOT EXISTS idx_lmj_tenant_created
  ON lead_mining_judgements (tenant_id, created_at);
```

## 5. 读写影响与边界行为

- `geo_crawler_visits`
  - `internal/geo/service/decision_analytics.go` 的 `GetCrawlerStats` 调用 `StatsByDomain(ctx, 30, ...)`、`ActiveDomains(ctx, 30)`、`TotalVisits(ctx, 1)`；7 天保留后，30 天统计窗口实际只能看到最近 7 天数据，界面口径应按 7 天理解或后续调整文案。
  - 清理同时清除软删行。
- `lead_analysis_cycles`
  - 按 `created_at` 物理删除，不区分状态；正常终态为 `completed`/`failed`/`isolated`，`running` 超过 `leadCycleMaxAge`（1 小时）会被调度器标记失败，`effects_pending` 属待完成效果，超过 7 天仍未完成属异常残留，同样随窗口删除。
- `message_trace`
  - 7 天后整行不可查，历史链路/质量抽样回看仅限最近 7 天。
  - 既有 `message_trace_cleanup_cron.go`（30 天打码 PII、90 天清空正文）保留不动；7 天整行删除后该任务对存量基本冗余，不影响其幂等执行。
- `lead_mining_judgements`
  - 7 天后历史判定、反馈与质量看板不可回看。
- `trace_events`
  - `ListRecentTraces` / `QueryTrace` 只查近期数据，超过 7 天的 `trace_id` 返回 `trace not found` 属预期。
- `message_retention_tables.go` 的消息归档保留链路（`message_hub` 等，默认关闭）不在本次改动范围内。

## 6. 空间回收

- 稳态每小时删除小批量过期数据，autovacuum 复用页面；首次积压（尤其 `geo_crawler_visits` 约 200 万行）清理后文件不会立即等比例缩小。
- 建议低峰执行 `VACUUM (ANALYZE)` 相关表；若需立即缩小文件，在维护窗口执行 `VACUUM FULL` 或 `pg_repack`（持锁，不在自动任务内做）。
- 单轮 5 万行上限下，`geo_crawler_visits` 的 200 万行积压约需 40 轮（约 40 小时）清完；后续增量每轮即可消化。

## 7. 配置、应急与回滚

- 保留天数通过参数中心调整，无需重启（读取有缓存）；紧急止血可将对应 `retention.<表>_days` 调大（例如 30/365），下一轮按新窗口执行。
- 根因修复或回滚版本可停止自动删除；已删除的过期日志按策略可丢弃，不需要回补。
- 当前五张表未提供单独 `enabled` 开关，保留现有 `AutomaticDeletionApproved` 编译期开关控制。

## 8. 测试与验收

- 单元/集成测试（`user-server`）：
  - `TestRetentionTableSpecs_RegisteredTables` 断言 13 个 spec、五表 `DefaultDays == 7` 且 `AutomaticDeletionApproved == true`。
  - `TestRetentionClosure_OnlyApprovedTablesDeleteExpiredRecords` 断言五表过期行删除、其余 8 表仍保留并返回 skipped。
  - `TestRetentionCleaner_NineTables_TTLBoundaryAndIdempotent`、`TestRetentionCleaner_NineTables_TenantScopeNegative` 覆盖 13 表 TTL 边界、租户隔离与幂等。
  - `TestRetentionCleaner_GeoSoftDeletedRowsArePhysicallyDeleted` 覆盖软删行物理删除。
  - `TestRetentionCleaner_MaxRowsPerRunBudget` 覆盖单轮 50000 行预算跨轮续跑。
  - `TestRetentionCleanupTask_InitialDelayThenIntervalAndStop` 覆盖延迟首跑、周期触发与 Stop。
  - `TestRetentionSeeds_MatchSpecsParity` 覆盖 20 个 retention 种子与默认值 7。
  - repository safety integration 测试覆盖 13 模型白名单、主键与租户谓词、批大小封顶。
  - `scripts/check-config-param-readpoints.py`、migration metadata 测试通过。
- 线上验收 SQL（发布后）：

```sql
SELECT count(*) AS old_rows FROM geo_crawler_visits WHERE created_at < now() - interval '7 days';
SELECT count(*) AS old_rows FROM lead_analysis_cycles WHERE created_at < now() - interval '7 days';
SELECT count(*) AS old_rows FROM message_trace WHERE created_at < now() - interval '7 days';
SELECT count(*) AS old_rows FROM lead_mining_judgements WHERE created_at < now() - interval '7 days';
SELECT count(*) AS old_rows FROM trace_events WHERE timestamp < now() - interval '7 days';

SELECT min(created_at), max(created_at), count(*) FROM geo_crawler_visits;
SELECT pg_size_pretty(pg_total_relation_size('geo_crawler_visits'));
SELECT indexname FROM pg_indexes WHERE indexname IN (
  'idx_trace_events_tenant_timestamp',
  'idx_geo_crawler_visits_tenant_created_at',
  'idx_lead_analysis_cycles_tenant_created_at',
  'idx_mt_tenant_created',
  'idx_lmj_tenant_created'
);
SELECT param_group, key, param_value, default_value FROM config_params WHERE param_group = 'retention';
```

同时检查 `user-server` 日志中的 `[retention_cleanup_cron]` 与 `[retention_cleanup]` 记录。

## 9. 发布步骤

1. 合并代码、迁移、测试与设计文档；
2. 发布 `user-server`，确认迁移 `v3.163.0` 执行并创建 5 个索引；
3. 通过参数中心/数据库确认线上 5 个 `retention.*_days` 的 `param_value = 7`；
4. 等待启动后约 2 分钟首跑及后续每小时轮次，核对日志与验收 SQL；
5. 观察 `geo_crawler_visits` 积压清理进度（约 40 轮）及其他四表增量清理与表大小变化。

## 10. 已执行的线上操作记录（2026-12-17）

- 目标：`101.35.252.112` 的 `mtk-postgres`（`user_db`，端口 8202）
- 操作前检查：`trace_events` 无外键、无触发器，3,262,234 行，总大小 2783 MB
- 操作：`TRUNCATE TABLE trace_events;`
- 操作后验证：剩余 0 行，表大小 96 KB，`user_db` 从 7569 MB 降为 4808 MB，服务器根分区可用从 11G 增至 14G
