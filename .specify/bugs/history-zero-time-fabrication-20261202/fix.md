# Bug Fix: 历史发生时间缺失保持未知

- 日期：2026-12-02
- 评估：./assessment.md
- 状态：已实施，最终提交门禁见独立 test.md。

## 修改

- `channelgw/protocol.go` 的 `HistoryToEvent` 仅在历史项显式提供毫秒时间时构造 Timestamp；缺失时保持零值，不使用 time.Now 或父帧时间。
- 新增 `protocol_history_time_test.go` 验证缺失时间不继承父帧、显式毫秒精度不变。
- 新增 `protocol_history_persist_test.go` 覆盖真实转换器到 `PersistBridgeHistory` 的 PG 调用链：未知 OccurredAt 必须为 NULL，SentAt 仍体现接收时间；提供时间必须原样保存，方向和状态不变。

## 失败优先与证据

修改前，纯转换缺时断言及转换到 PG 的缺时断言均失败，实际发生时间被填入当时现在；显式时间反例通过。最小实现后这三项顶层回归全部通过且无跳过，见 `second-review-regressions-red.log` 与 `second-review-regressions-final.log`。

证据目录：`/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/msg/`。

## 计划偏差与边界

完整复读当前 `protocol_test.go` 后未发现评估中预期的旧“缺时回退现在”断言，因此未修改该文件，而增加独立入口回归。测试最初放在 service 包引入 channelgw 导致循环依赖，已在验证根因前移动到网关包，保持现有依赖方向。

不修改发生时间排序规则，不推造气泡实际时间，不回写已有行；不改变身份、方向、去重、AI 和 SSE 行为。此问题来自既有转换器与已部署 3b8356683 字段映射的组合，不归因于 f2259cc80 的 bridge 投影修复。
