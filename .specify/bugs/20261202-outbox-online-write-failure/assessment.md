# Outbox 在线状态持久化失败处理

## 复现和根因

候选 `6b0d9e24b` 的 lint 报告显示 `GetBridgeOutbox` 未处理 `touchBridgeAccountOnline` 的错误。当前 `af4834820` 仍存在该调用。该函数在仓储未装配、身份缺失、TouchLastSync 或首次 Upsert 失败时返回错误；outbox 忽略后仍继续认领。heartbeat 入口已对同一错误返回 503。

## 修复边界

- `user-server/internal/bridge/handler_http.go`：仅修正 outbox 在线位写入失败分支，在任何认领前返回 503，并记录现有错误指标。
- `user-server/internal/bridge/outbox_online_persistence_test.go`：新增真实 PostgreSQL 回归，验证写入失败、仓储未装配和成功路径，失败不得改变待发行的状态、认领时间或次数。
- 本目录 `fix.md`、`test.md`：记录实际结果与剩余门禁。

## 协作和风险

`handler_http.go` 已有其他会话的安装身份、请求体上限修改。本轮保存编辑前版本，只暂存本轮差异，不提交其他修改。503 让客户端按失败重试，避免在线状态未保存却已消费认领租约。保持原有身份校验顺序，禁止把未验证账号写入在线表。既有无凭证探测 heartbeat 行为不变。

## 验证

先在修复前执行新增失败回归，确认响应错误或待发记录发生变化；随后修复并执行该包真实 PG 测试、build、vet 和 lint。此项通过不能替代精确已提交候选的全量发布门禁。
