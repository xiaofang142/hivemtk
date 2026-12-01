# Bug Assessment: 历史转换器将未知发生时间填成现在

- 日期：2026-12-02
- 来源：用户要求的二次需求审核，自动生成 slug。
- 判定：valid，严重度 medium。

## 事实与根因

HistoryToEvent 对 timestamp=0 使用 time.Now。NormalizeInboundContract 随后将 Timestamp 复制为 OccurredAt，现有历史映射又将其持久化。缺失发生时间被伪装成当前发生时间，影响自然排序。原来的 service 测试直接构造 MessageEvent，未覆盖网关转换，因此不能证明真实入口缺时保持 NULL。

这段转换早于 f2259，历史字段持久化来自已部署的 3b8356683；本项是组合行为缺口，不归因于 bridge 布尔投影。

## 修复边界

转换器在缺少本轮时间戳时保持 time.Time 零值，不继承父帧时间；提供时间时逐字保留毫秒值。接收时间仍可由入站层生成，未知 OccurredAt 仍保持 NULL。不修改已有生产记录，不根据扫描时间推测气泡真实时间。

## 验证方向

新增转换器零时、显式时间单元测试，以及 HistoryToEvent→PersistBridgeHistory 的真实 PG 回归。将原“缺时回退现在”的旧断言调整为符合缺值不伪造契约，并保留发送者、方向、去重和不触发 AI 的回归。
