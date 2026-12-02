# Bug Assessment: 网关群消息 AI 触发策略

- Slug: 20261203-gateway-group-ai-policy
- Created: 2026-12-03
- Verdict: valid
- Severity: high

## Report and Reproduction

`InboxIngressService.triggerAIForEvent` 调用 `gatewayGroupAIAllowed`，而当前服务源码没有该函数。`GOMAXPROCS=2 go test -p 1 ./internal/service -run '^TestGatewayGroupAIAllowed$' -count=1` 在编译阶段失败，包含 `undefined: gatewayGroupAIAllowed`；测试未执行。相同编译还被其他缺失声明阻断。

现有 `TestGatewayGroupAIAllowed` 定义安全契约：私聊及无 gateway 标记的官方 webhook 不受影响；gateway 群消息默认拒绝，只有 mention 或显式 opt-in 才允许，包括 `personal_wx`、QQ 和飞书。

## Root Cause

当前 `inbox_ingress.go` 保留策略调用与回归用例，但服务包没有对应实现。历史版本 `f3801d1d5^1` 含该策略实现；合并结果 `f3801d1d5` 不含实现，形成未定义引用。共享 `channelHasAIAgentSwitch` 还用于其他 AI 触发判断，其渠道集合不能为此策略扩宽；现有用例明确要求 PersonalWX 网关群默认拒绝。

## Proposed Remediation

将 gateway 群消息策略实现为独立、无渠道开关耦合的函数：非群聊或非 gateway 入口放行，gateway 群消息必须由 `ctx.mentioned`、`ctx.at_me` 或 `ctx.group_ai_enabled` 的布尔真值或字符串 `true` 显式启用。移除不参与决策的渠道参数，并将策略用例分离到可独立编译的测试文件，使该模块可在服务包其他编译错误修复前单独验证。

## Files likely to change

- `user-server/internal/service/inbox_ingress.go`
- `user-server/internal/service/webhook_ai_unified_ingress_test.go`
- `user-server/internal/service/gateway_group_ai_policy.go` (new)
- `user-server/internal/service/gateway_group_ai_policy_test.go` (new)
- `.specify/bugs/20261203-gateway-group-ai-policy/fix.md`
- `.specify/bugs/20261203-gateway-group-ai-policy/test.md`

## Tests to add or update

保留当前策略表覆盖的私聊、桥接群、官方 webhook、QQ/飞书 gateway 群、mention bool/string、`at_me` 与 opt-in。先以独立源码文件和专属测试验证策略，再重新运行 service 定向测试并记录仍然阻断的独立编译错误；不扩展 `channelHasAIAgentSwitch`。

## Risks & Considerations

不能改变 `triggerSalesEngine` 使用的账号级 AI 开关语义。策略通过显式 `ingress_entry=gateway` 限定，不影响官方 webhook。未修复同一 service 包中的其他编译错误，也不以部分模块测试宣称完整 service 回归通过。
