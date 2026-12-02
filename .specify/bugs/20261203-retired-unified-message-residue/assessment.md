# Bug Assessment: 已退役统一消息路径残留

- Slug: 20261203-retired-unified-message-residue
- Created: 2026-12-03
- Verdict: valid
- Severity: high

## Report and Reproduction

服务包编译仍引用已移除的 `WebhookService.ToUnifiedMessage`、`dispatchToUnified` 以及 `model.UnifiedMessage`。重构 `ab9d65fa4` 退役统一消息模型和重试路径后，当前分支遗留了 `retryWithBackoff` 函数及出站生命周期测试的旧模型迁移 fixture，导致服务包无法编译。

## Root Cause

`retryWithBackoff` 在仓库中没有调用者，却引用已删除的统一消息转换/分发 API；`outbound_lifecycle_parity_test.go` 的数据库 fixture 仍注册已删除的 `model.UnifiedMessage`。这是退役模块后的孤立引用残留，不是需要恢复旧模块功能。

## Proposed Remediation

删除无调用者的旧重试函数，并从测试数据库迁移 fixture 移除已不存在的统一消息模型；保持当前四通道消息生命周期实现不变。
