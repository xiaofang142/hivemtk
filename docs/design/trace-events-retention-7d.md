# trace_events 保留 7 天设计方案

> 状态：设计稿（未实施）
> 范围：`user-server` 的 `trace_events` 表（全链路追踪事件）
> 数据口径：按事件时刻 `timestamp` 保留最近 7 天；`timestamp < now() - interval '7 days'` 的行可删除

## 1. 背景与现状

2026-12-17 对线上 `user_db` 的检查结果：

- 数据库总大小 7569 MB，`trace_events` 单表 2783 MB（326 万行），占整库约 37%。
- 表结构总量：堆 1618 MB + 索引 1162 MB，即平均每行约 850 字节（含索引）。
- 数据时间范围 2026-10-22 至 2026-12-17，最近每天写入约 5–7 万行。
- 其中 tenant 18（`hivemtk`）占 309 万行，`http` 173.6 万行、`llm` 152.3 万行。
- 2026-12-17 已通过 `TRUNCATE TABLE trace_events` 清空全部数据，表体积降为 96 KB，`user_db` 降为 4808 MB。

写入路径：`internal/aiagent/llm/trace_sink.go` 的 `DBTraceSink` 每 500 ms 或每 128 条批量写入 `trace_events`。
读取路径：`internal/aiagent/llm/trace_query.go` 的 `ListRecentTraces`（最近 N 条，默认 50、上限 500）与 `QueryTrace`（按 `trace_id` 精确查详情）。

## 2. 现有保留框架为何没有清理

仓库里已经有保留清理框架，并且注册了 `trace_events`，但线上从未生效，根因有三处：

1. **未打开自动删除批准开关**
   - `internal/service/retention_cleanup.go` 的 `cleanOne` 在 `spec.AutomaticDeletionApproved == false` 时直接跳过并返回 `未获明确业务准删契约，保留历史记录`。
   - `internal/service/retention_cleanup_tables.go` 的 `retentionTableSpecs()` 中，9 张表的 `RetentionSpec` 都没有设置 `AutomaticDeletionApproved: true`。
   - 因此 `trace_events`（以及同列表其他表）即使到了保留期也不会删任何一行。
2. **调度器首次执行要等满 24 小时**
   - `internal/service/retention_cleanup_cron.go` 的 `RetentionCleanupTask.run` 使用 `time.NewTicker(24 * time.Hour)`，启动后不立即执行。
   - 线上 `user-server` 发布/重启较频繁，进程存活通常不足 24 小时，清理根本没有触发机会。
3. **保留天数默认值不是 7 天**
   - `retentionTableSpecs()` 中 `trace_events_days` 兜底值为 30，配置种子默认值也是 30，线上 `config_params` 当前 `param_value = 30`。
4. **即使触发，删除粒度与空间回收方式也需改进**
   - `DeleteBeforeBatch` 每批删除 1000 行并无上限循环，3 万行以上的积压会产生大量小事务与 WAL；PostgreSQL 普通 `DELETE` 不会立刻缩小表文件，只依赖 autovacuum 复用页面。
   - 当前只有 `tenant_id` 单列索引与 `timestamp` 单列索引，缺少 `(tenant_id, timestamp)` 组合索引，按租户 + 时间窗口反复取 1000 行在积压时效率一般。

## 3. 目标与口径

- **保留窗口**：`timestamp >= now() - interval '7 days'` 的行保留，早于该时刻的行删除。
- **生效时延**：清理任务每 1 小时运行一次，并在进程启动后做一次补跑，因此实际保留窗口为 7 天到 7 天 + 最多 1 小时。
- **多租户隔离**：沿用现有 `tenant.Fanout` + 租户上下文，逐租户删除，禁止跨租户无上下文操作。
- **负载约束**：单次删除批大小 1000 行；单表单轮设置最大删除行数或时间预算，未清完的积压下一轮继续，避免一次性长事务影响业务写入。
- **空间预期**：按当前写入量估算约 5–6 万行/天、约 50 MB/天（含索引），稳定状态下 7 天数据约 35–40 万行、400 MB 左右；清理后页面由 autovacuum 复用，表文件大小应在 0.5 GB 量级以内波动。

## 4. 方案选型

### 方案 A：复用现有保留框架（推荐，第一阶段实施）

改动小、风险低、与现有配置中心和审计方式一致，适合当前每天 5–7 万行的量级。

### 方案 B：按时间范围原生分区（长期演进）

把 `trace_events` 改为按 `timestamp` RANGE 分区（按天或按周），后台任务提前建未来分区，过期分区直接 `DROP TABLE`，空间立即回收且无 dead tuple 膨胀。代价：

- 主键必须包含分区键（`(id, timestamp)`），`idx_trace_events_span_id` 唯一约束也需把 `timestamp` 纳入或调整为普通索引；
- 需要迁移脚本、分区维护任务，并验证 GORM `Create(map)` / 查询在分区表上的行为；
- 当前表已清空，是迁移成本最低的时机，但仍比方案 A 复杂。

建议：先实施方案 A；若后续日均写入达到 50 万行以上，或要求表文件严格锁定在固定上限，再迁移方案 B。

## 5. 方案 A 详细设计

### 5.1 代码改动清单

| 文件 | 改动 |
|---|---|
| `internal/service/retention_cleanup_tables.go` | `trace_events` spec 增加 `AutomaticDeletionApproved: true`；`DefaultDays` 改为 `7`；`GetInt(ctx, "retention", "trace_events_days", 7)` 兜底值改为 `7`（必须与字面键同一行，保持配置读取点门禁可识别）；更新文件内窗口说明。 |
| `internal/service/config_param_seeds.go` | `retention.trace_events_days` 的 `DefaultValue` 从 `"30"` 改为 `"7"`，更新描述中的默认值与保留含义。 |
| `internal/service/retention_cleanup_cron.go` | 启动后增加首次补跑（延迟 1–5 分钟，避免影响启动）；周期从 24 小时调整为 1 小时；保留 `RunOnce` / `Stop` 接口与 panic 保护。 |
| `internal/service/retention_cleanup_tables_test.go` | 同步默认值断言 `"trace_events_days": "7"`，增加 `trace_events` 的 `AutomaticDeletionApproved == true` 与 `DefaultDays == 7` 断言。 |
| `internal/service/retention_cleanup_test.go`（必要时） | 覆盖按时间窗口分批删除、租户隔离、超时取消与启动补跑路径。 |
| `internal/migration/migrations/` 新增迁移 | 增加组合索引 `CREATE INDEX IF NOT EXISTS idx_trace_events_tenant_timestamp ON trace_events (tenant_id, timestamp);`（可选同时清理完全冗余索引，见 5.4）。 |

线上配置同步：发布包含新种子的版本后，把 `config_params` 中 `retention.trace_events_days` 的 `param_value` 从 `30` 更新为 `7`（通过管理端参数中心或受控配置同步；种子升级不自动覆盖已有 `param_value` 时需显式执行）。

### 5.2 删除逻辑

沿用 `RetentionCleanupRepo.DeleteBeforeBatch`：

- 过滤条件：`tenant_id = ? AND timestamp < ?`；
- 每批先选 `LIMIT 1000` 的 `id`，再按 `id IN (...)` 物理删除（`Unscoped()`）；
- 循环直到本租户本轮返回行数小于 1000。

建议在此基础上增加单轮上限，例如 `maxRowsPerRun = 50000` 或 `maxDuration = 5min`（按单表单租户计算），超出后记录剩余量并在下一小时继续。稳态下每小时约 2–3 千行，远低于上限，不影响实时写入。

清理使用 `nowFn().AddDate(0, 0, -7)` 生成 cutoff；边界使用严格小于，避免同一时刻的边界行反复处理。`timestamp` 为 `timestamptz`，时区由数据库统一处理。

### 5.3 调度设计

`RetentionCleanupTask` 调整：

1. `Start` 后先等待一个启动延迟（如 2 分钟），执行一次 `RunOnce`，用于补跑进程停机期间到期的数据；
2. 之后每小时（`time.NewTicker(time.Hour)`）执行一次；
3. 同一任务内串行执行，上一轮未结束时下一 tick 直接跳过或等待，禁止并发两轮同时删同一张表；
4. 每轮逐表记录结果日志：表名、租户、删除行数、跳过原因、错误；保留现有 `retention_cleanup_cron` 前缀便于日志检索；
5. `Stop` 时通过 context 取消当前轮，未删完的下轮继续。

由于 `RetentionCleanupTask` 是共享的，其他 8 张表仍因 `AutomaticDeletionApproved == false` 保持跳过状态；本次只给 `trace_events` 打开批准开关，不改变其他表的删除行为。

### 5.4 索引设计

必要新增：

```sql
CREATE INDEX IF NOT EXISTS idx_trace_events_tenant_timestamp
  ON trace_events (tenant_id, timestamp);
```

让按租户 + `timestamp < cutoff` 的选批走索引范围扫描。

可选精简（需评估读路径后实施，不与本次强绑定）：

- `idx_trace_events_parent` 与 `idx_trace_events_parent_span_id` 基本重复；
- `idx_trace_events_trace` (`trace_id, timestamp`) 与 `idx_trace_events_trace_id` (`trace_id`) 前缀重复；
- `idx_trace_events_tenant_id` 与唯一索引 `idx_trace_events_span_id (tenant_id, span_id)` 前缀重复。

精简索引可降低写入与磁盘占用，但需确认没有依赖特定索引提示或统计。

### 5.5 空间回收

- 稳态按小时删除小批量数据，autovacuum 会复用页面，表文件大小通常稳定在最近 7 天数据量附近，可能因页面碎片略高；
- 建议为该表设置更积极的 autovacuum 参数（如 `autovacuum_vacuum_scale_factor=0.05`、`autovacuum_vacuum_threshold=1000`），或由运维每周低峰执行一次 `VACUUM (ANALYZE) trace_events`（普通 VACUUM 不锁表，只回收可复用空间）；
- 若需要把文件实际缩小（例如历史积压清理后），在低峰执行 `pg_repack` 或 `VACUUM FULL`（会持锁），不在自动任务里做；
- 本次已 `TRUNCATE`，没有历史积压，方案 A 上线后只处理增量数据。

### 5.6 写入侧与读侧影响

- 写入侧 `DBTraceSink` 无需改动，表仍为普通表，列与索引保持兼容；
- 读侧 `ListRecentTraces` / `QueryTrace` 只展示近期数据，7 天窗口不改变接口行为；超过 7 天的 `trace_id` 查询将返回 `trace not found`，属于预期效果；
- 监控面板最近 trace 列表仍保留默认 50 条，不受影响。

### 5.7 配置与开关

- 保留天数：`retention.trace_events_days`（int，1–3650，默认 7）；
- 紧急关闭方式：把 `retention.trace_events_days` 调大（例如 30/365），下一轮清理按新窗口执行；若需完全停止删除，回退版本或把天数调到超过业务容忍上限（当前配置无单独 enabled 开关，可在后续迭代补充 `retention.trace_events_enabled`，默认 true）；
- 变更保留天数无需重启，参数中心读取有 60s 缓存。

### 5.8 测试与验收

单元测试：

- `trace_events` spec 的 `AutomaticDeletionApproved == true`、`DefaultDays == 7`、种子默认值为 `"7"`；
- `cleanOne` 对超过 7 天的数据按 1000 行分批删除，7 天内数据保留，边界时刻不被误删；
- 多租户测试：仅删除目标租户过期行，不影响其他租户；
- 调度测试：启动补跑触发一次、周期触发正常、`Stop` 可取消；
- 配置读取点门禁脚本 `scripts/check-config-param-readpoints.py` 通过。

集成/线上验收（发布后执行）：

```sql
-- 1) 超过 7 天的行数应为 0
SELECT count(*) AS old_rows
FROM trace_events
WHERE timestamp < now() - interval '7 days';

-- 2) 数据时间范围应落在最近 7 天内
SELECT min(timestamp), max(timestamp), count(*)
FROM trace_events;

-- 3) 表大小应稳定
SELECT pg_size_pretty(pg_total_relation_size('trace_events'));
```

并检查 `user-server` 日志中存在 `retention_cleanup_cron` 的执行记录与删除行数。

### 5.9 发布步骤

1. 合入代码改动与迁移，运行相关单测与配置读取点门禁；
2. 执行发布，部署含新配置种子的 `user-server`；
3. 确认线上 `config_params.retention.trace_events_days = 7`（若不是则通过参数中心改为 7）；
4. 等待首次补跑（启动后约 2 分钟）或下一小时轮次，核对日志与 SQL 验收结果；
5. 连续观察 2–3 天，确认每日新增行数、表大小与清理耗时符合预期。

## 6. 风险与回滚

| 风险 | 缓解 |
|---|---|
| 清理任务影响业务写入 | 单批 1000 行、单轮上限/时间预算、每小时执行、租户串行；清理仅删日志表，无外键/触发器依赖。 |
| 首次补跑删除量大 | 当前已清空，无存量积压；上限控制 + 下一轮续跑。 |
| 调度器并发 | 同一任务内串行执行，tick 重叠跳过。 |
| 多租户上下文缺失 | 沿用 `tenant.Fanout` 与 `cleanOne` 的隔离校验，缺失上下文直接报错不删。 |
| 误删近期数据 | 过滤条件严格使用 `timestamp < now() - 7d`，增加单测覆盖边界；可通过参数调大天数止血。 |
| 文件大小不回落 | autovacuum 复用页面 + 必要时低峰 `VACUUM (ANALYZE)`；严格上限需求转方案 B 分区。 |

回滚：把 `retention.trace_events_days` 调回更大值或回退版本即可停止按 7 天删除；已删除的过期追踪数据按原策略本就是可丢弃日志，不需要数据回补。

## 7. 已执行的线上操作记录（2026-12-17）

- 目标：`101.35.252.112` 的 `mtk-postgres`（`user_db`，端口 8202）
- 操作前检查：`trace_events` 无外键、无触发器，3,262,234 行，总大小 2783 MB
- 操作：`TRUNCATE TABLE trace_events;`
- 操作后验证：剩余 0 行，表大小 96 KB，`user_db` 从 7569 MB 降为 4808 MB，服务器根分区可用从 11G 增至 14G
