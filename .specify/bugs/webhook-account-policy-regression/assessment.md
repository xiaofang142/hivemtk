# Bug Assessment: Webhook 账号策略与 AI 交接回退

- **Slug**: webhook-account-policy-regression
- **Created**: 2026-12-03
- **Source**: 用户纠错及 bridge-sagex-dependency-diagnosis-20261203.md §5
- **Verdict**: valid
- **Severity**: high

## Report

用户明确要求保留四入口禁用策略断言，恢复现有账号策略、canonical agent、锁交接、顺序派发及 namespace 传播；不得整文件回滚或恢复退役统一消息入口。

## Symptom and Reproduction

`GOMAXPROCS=2 go test -p 1 -count=1 -run '^$' ./internal/service` 已真实复现 bool 交接契约及 shouldTriggerAIForUnifiedIngress 缺失，日志为相邻证据目录的 `service-after-upload-migration-compile.log`。现有生产文件四入口均不调用 accountReplyContext，loadAgentForChannel 也不消费其决策；提前返回不释放处理锁，正常退出释放不带账号/渠道作用域。运行时验证在编译边界恢复后执行，尚不声称行为复现完成。

## Suspected Code Paths

- `user-server/internal/service/webhook_ai.go`：四个入口、agent 选择、namespace、生成派发与锁释放。
- `user-server/internal/service/account_message_gate.go`：仍存在的有效策略/身份决策。
- `user-server/internal/service/ai_order_dispatch.go`：仍存在的顺序派发边界。
- `user-server/internal/service/account_message_gate_entry_test.go`：有效四入口拒绝及 canonical agent 断言。
- `user-server/internal/service/webhook_ai_unified_ingress_test.go`：显式账号命名空间断言。
- `user-server/internal/service/webhook_ai_lock_release_test.go`：现有缓存缺失时跳过，需变成必执行。

## Root Cause Hypothesis

置信度高。f380 合并从不同父版本取了有效测试与旧生产实现。已逐段阅读全文及 c6756b54d 参考版本；后续 a6 清理有效，必须保留。顺序元数据 ClientSeq 在 newInboundHubMessage 也丢失，若只接派发函数仍会绕过队列，需成套恢复该边界所需字段。

## Proposed Remediation

先最小恢复编译契约，再直接运行未削弱的现有测试观察行为失败。按失败恢复四入口策略、canonical agent 选择和生成前后重验、显式 namespace、取消隔离、bool 交接及作用域完整的锁释放。恢复自然顺序在权威 hub 上的字段，验证真实入口进入现存队列。不恢复 retryWithBackoff、ToUnifiedMessage、dispatchToUnified 或旧群策略定义。

**Files likely to change**:

- `user-server/internal/service/webhook_ai.go`
- `user-server/internal/service/webhook_ai_lock_release_test.go`
- `user-server/internal/service/webhook_ai_unified_ingress_test.go`
- `user-server/internal/service/webhook_ai_handoff_test.go`

**Tests to add or update**:

- 原四入口禁用策略和 canonical agent 测试保持原断言执行。
- 使用测试自有 MemoryCache，验证系统公告、策略禁用、缺编排器、无有效 agent 的提前释放，并保留不同租户/渠道/账号的同会话锁。
- 真实 TriggerInboundAI 交接至现存队列：生成前锁保留、请求取消不传入任务、出队时策略变化拒绝并释放锁。
- 生成时 canonical agent 与排队期间变更不匹配时拒绝。
- namespace 为空、非法及零账号不得进入。

## Risks & Considerations

只恢复本模块发布必需保护，不扩新渠道设计。不调用真实 LLM 或外发消息；队列测试在策略重验处拒绝。标准包与真实本地 API/UI 仍须另行验证；本根因不覆盖出站源租户传播或 channelgw 后续失败。

## Open Questions

无。保留 b943 DTO 修复、a6 退役清理和主仓其他会话文件。
