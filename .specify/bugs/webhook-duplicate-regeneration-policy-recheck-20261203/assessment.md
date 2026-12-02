# Bug Assessment: duplicate 重生成缺少策略复核

- **Slug**: webhook-duplicate-regeneration-policy-recheck-20261203
- **Date**: 2026-12-03
- **Verdict**: valid
- **Severity**: important

## Symptom and Evidence

固定只读审查报告 `webhook-policy-tenant-independent-review-20261203.md` 已核对提交 `f250b28` 与 `e488bc1`：`runAIGeneration` 在首次生成后会校验账号回复策略和 canonical agent，但 `deliverAIResult` 在首次出站被判定为 duplicate 后调用一次重生成，第二轮循环没有再次解析策略或核对 agent。

## Root Cause

`user-server/internal/service/webhook_ai_result.go` 的 duplicate 分支把重生成结果重新赋给 `result` 后直接回到循环顶部。现有安全出口只复核群隐私、人工锁和结果形态；账号策略与 canonical agent 的最后一道校验停在 `webhook_ai.go` 初次调用 `deliverAIResult` 之前。因此策略关闭或 `AutoReplyAgentID` 改变发生在首次校验之后时，第二个结果仍可进入 `sendOutbound`。

现有安全出口测试覆盖 duplicate、重生成错误、空结果和人工接管，但没有在 duplicate→重生成窗口改变账号策略；`TestWebhookAIReplyPolicy_RecheckedBeforeDispatch` 覆盖普通生成时序，不经过 duplicate 分支。两者交叉后留下真实出站边界缺口。

## Remediation and Scope

只修改 `webhook_ai_result.go` 及其现有回归测试，新增独立 bug 阶段报告。每次循环在任何可能出站的结果分支前，以同一 `webhookMessagePolicyScope` 重新调用 `accountReplyContext`；要求决策 `Enabled` 且 canonical `AgentID` 与 `req.agent.AgentID` 相同。复核返回的 context 继续传给结果出口和 `sendOutbound`，策略拒绝或身份变化立即记录安全出口并返回。

为保持现有直接安全出口单测的最小契约，仅对生产交付携带的非空 agent 执行该策略复核；生产 `runAIGeneration` 始终传入已校验的 agent。既有四入口 gate、群聊隐私、人工锁和租户/授权边界断言不删除、不放宽，不恢复退役 API，不改 F1 的 repository、migration、deploy 文件。

新增两条真实回归：duplicate 后策略关闭、duplicate 后 canonical agent 改变。两条都通过真实 `deliverAIResult`、真实测试 PG、真实 `sendOutbound` 生命周期和真实能力授权器（测试仅统计授权调用并委托真实实现），断言第一次 duplicate 会经过授权，第二轮不再进入授权或 sender，且不生成新的 pending 出站行。

## Validation Boundary

Go 与测试 PG 当前由 F1 子智能体独占。本轮完成静态调用路径确认和回归用例编写，但未运行修前 RED 或修后 GREEN。Go 定向回归、build/vet 及整包验收须待 F1 明确归还资源后串行执行；静态检查不能替代行为验证。
