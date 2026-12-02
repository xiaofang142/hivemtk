# Bug Test: duplicate 重生成策略复核

- **Slug**: webhook-duplicate-regeneration-policy-recheck-20261203
- **Date**: 2026-12-03
- **Assessment**: [assessment.md](assessment.md)
- **Fix**: [fix.md](fix.md)
- **Result**: not-run (resource handoff)

## Test Cases

| Case | Intended evidence | Status |
| --- | --- | --- |
| duplicate → policy disabled | 真实 `deliverAIResult` 首轮 duplicate 后更新 `ChannelAccount.private_reply_enabled=false`；重生成前已观察到首轮授权和一次 sender，之后两者调用数不增加，pending 出站为 0 | not-run |
| duplicate → canonical agent changed | 真实首轮 duplicate 后创建新 `AIAgent` 并更新 `ChannelAccount.auto_reply_agent_id`；重生成前已观察到首轮授权和一次 sender，之后两者调用数不增加，pending 出站为 0 | not-run |

测试使用真实测试 PG 夹具、真实 canonical 出站生命周期和真实 `capregistry.AuthorizeBridgeSubmission`，不是仅 mock `sendOutbound`。Go/8217 当前由 F1 子智能体独占，依用户指令未启动 `go test`，也未伪造 RED/GREEN 或退出码。

## Remaining Command

待 F1 明确归还资源后，串行执行：

```sh
cd user-server
GOMAXPROCS=2 go test -p 1 -count=1 -run '^TestDeliverAIResult_DuplicateRegenerationRechecksReplyPolicy$' ./internal/service
```

随后按实际结果补充真实退出码、日志路径及是否进入 sender/授权边界；在此之前本 bug 仅完成 assess 与静态 fix，整体模块保持 partial。
