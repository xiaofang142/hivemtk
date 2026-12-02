# Fix: 已退役统一消息路径残留

## 实施

- 从 `user-server/internal/service/webhook_ai.go` 删除唯一引用已退役 `ToUnifiedMessage` 与 `dispatchToUnified` 的无调用者 `retryWithBackoff`。
- 从 `user-server/internal/service/outbound_lifecycle_parity_test.go` 的迁移 fixture 移除已删除的 `model.UnifiedMessage`。
- 不恢复已退役模型、repository 或旧消息分发链路，不改动当前出站行为。

## 范围

只修改上述两个 Go 文件；剩余全仓编译阻断属于其他缺失声明，本模块不以恢复或填充那些声明绕过。
