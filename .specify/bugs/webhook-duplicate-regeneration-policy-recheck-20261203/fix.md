# Bug Fix: duplicate 重生成策略复核

- **Slug**: webhook-duplicate-regeneration-policy-recheck-20261203
- **Date**: 2026-12-03
- **Status**: static implementation complete; Go verification pending resource handoff

## Changes

`user-server/internal/service/webhook_ai_result.go` 在 `deliverAIResult` 每轮结果进入群隐私、人工锁或 `sendOutbound` 前，按原 `webhookMessagePolicyScope` 重新解析账号回复策略。生产路径携带非空 `req.agent` 时，策略必须保持 Enabled，且当前 canonical `AgentID` 必须等于本轮生成所使用的 `req.agent.AgentID`；策略关闭、身份变化或策略上下文缺失均安全退出，不进入授权或 sender。复核后的 context 继续承载租户、追踪和出站上下文。

`user-server/internal/service/webhook_ai_duplicate_policy_test.go` 新增两条真实 PG 回归：duplicate 后关闭私聊策略、duplicate 后替换 canonical agent。测试先用真实 `deliverAIResult` 触发首个 duplicate，再改变真实 `ChannelAccount`，并以真实 `capregistry.AuthorizeBridgeSubmission` 为授权边界计数；要求重生成前已经过授权与一次实际 sender，策略变更后授权及 sender 调用次数均不再增加，且无 pending 出站行。

保留原四入口 gate、群聊隐私、人工接管、锁确认、租户传播和已有安全出口断言；未恢复退役 API，未修改 F1 的 repository、migration、deploy 文件，也未触碰未验证的 channelgw 协议补丁。

## Static Validation

`gofmt` 和静态空白检查通过。当前 Go/测试 PG 由 F1 独占，本轮未启动 Go 命令；新回归未运行，不能声称编译、RED 或 GREEN 通过。
