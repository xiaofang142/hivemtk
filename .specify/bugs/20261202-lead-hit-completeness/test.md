# 验证记录

## 修复前

2026-12-02 08:34:46–08:34:53+08:00，真实 PostgreSQL 回归退出 1。混合批次中的两条 `Complete=false` 记录，在调用者对象和重新读取的数据库记录中均变成 `true`，共四项预期断言失败。该结果确认了 GORM 默认值替换问题。

## 修复后

2026-12-02 08:37:53–08:39:35+08:00，独立副本仅包含本轮模型和测试修改及此前已验证的桥接助手清理：

- 两项新仓储回归通过，无失败或跳过。覆盖混合布尔值、调用者对象、持久化值、生成 ID、时间戳和租户隔离。
- 升级回归从旧的 `default=true` 开始，执行当前模型的 `AutoMigrate` 后验证默认值为 `false`，已有 `true` 记录保持不变。
- model 包 501 项顶层、545 项含子测试通过。
- lead 仓储 15 项测试通过。
- lead 服务 113 项顶层、183 项含子测试通过。
- model 和 repository 范围 lint、全量 build、全量 vet、分层检查、GORM-only 和裸 goroutine 检查均退出 0。

首次 GREEN 执行因测试夹具误用 `tenant.SystemScope` 未编译，已改为现有 API `tenant.WithSystemScope`；该次日志单独归档，不计入有效 RED 或 GREEN。

证据位于仓外生产监督目录的 `lead-hit-completeness/`，包括原始 RED、夹具编译错误、GREEN 和完整验证结果。本项验证不替代完整发布门禁，也不代表生产历史数据已修复或本轮已上线。
