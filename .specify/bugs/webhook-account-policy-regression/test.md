# Bug Verification: Webhook 账号策略与 AI 交接回退

- **Slug**: webhook-account-policy-regression
- **Tested**: 2026-12-03
- **Assessment**: [assessment.md](assessment.md)
- **Fix**: [fix.md](fix.md)
- **Result**: partial

## Summary

原四入口禁用策略、canonical agent、顺序交接与作用域锁释放已完成 RED/GREEN。标准 Service/bridge/channelgw 回归未通过，整项仍不满足验收；没有修改原账号策略断言或放宽门禁。

## Checks Performed

| Check | Command / Action | Result | Notes |
|---|---|---|---|
| 原症状复现 | 最小恢复编译边界后运行原四入口与 canonical agent 测试 | pass | 四入口未读策略；agent 错误绑定查询 panic，见 runtime-red 日志 |
| 新增行为复现 | 真实 TriggerInboundAI、runAIGeneration 与四种早退 | pass | 修前真实复现未交接、未重验 agent 和锁未释放 |
| 定向回归 | `GOMAXPROCS=2 go test -p 1 -count=1 -v -run '^(TestAccountMessageGate_|TestShouldTriggerAIForUnifiedIngress_|TestTriggerInboundAI_(ReleasesProcessingLock|HandsLock)|TestRunAIGeneration_RejectsChanged|TestDispatchAIGenerationInOrder|TestNewInboundHubMessage|TestNewIncomingContext)' ./internal/service` | pass | 局部 dispatcher 快照调整后复验：0.054s，exit 0 |
| 生产构建 | `GOMAXPROCS=2 go build -p 1 ./...` | pass | exit 0 |
| 静态检查 | `GOMAXPROCS=2 go vet -p 1 ./...` | fail | channelgw 测试仍引用缺失的协议字段 |
| 标准包回归 | `GOMAXPROCS=2 go test -p 1 -count=1 ./internal/service/ ./internal/bridge/... ./internal/channelgw/...` | fail | Service 多处失败且总运行达 600s；bridge 历史时间失败；channelgw 编译失败 |
| 分层与架构 | `python3 scripts/check-layer-boundary.py`、`bash scripts/check-architecture.sh` | pass | 1874 个生产文件跨层 0；架构四条既有 warning |
| 并发与 GORM | `bash user-server/scripts/check_naked_goroutine.sh`、`bash user-server/scripts/check-gorm-only.sh` | pass | 裸 goroutine 0 hit，GORM 门通过 |
| 异步全局读取 | `python3 scripts/check-async-global-read.py` | pass | 201 个 package，站点 0，基线 0 |
| 全量 audit | `make audit` | fail | A5：MenuRouteAudit 缺真实轮次产物；未伪造目录或删除豁免 |

## Output Excerpts

```text
account-policy-build exit 0
account-policy-vet exit 1
internal/channelgw/contract_consistency_test.go:53:35: unknown field OccurredAt in struct literal of type IngestMessage
internal/channelgw/protocol_extra_test.go:273:3: unknown field Extra in struct literal of type HistoryItem
account-policy-standard-regression exit 1
FAIL hivemtk-user/internal/service 600.112s
FAIL hivemtk-user/internal/bridge 11.751s
FAIL hivemtk-user/internal/channelgw [build failed]
```

完整证据在相邻 `lead-workbench-fallback-evidence-20261203/`：`webhook-account-policy-runtime-red.log`、`webhook-ai-handoff-runtime-red.log`、`webhook-account-policy-runtime-green.log`、`webhook-account-policy-fixture-green.log`、`account-policy-standard-results.json`、`account-policy-standard-regression.log` 和 `account-policy-audit-after-fixture.log`。

## Residual Risks

- 标准回归中策略重验正例走到 canonical 持久化后遇 F1 的 SQLSTATE 42P10；F1 归另一施工者，未重叠编辑 repository 或迁移文件。群聊正例另有 `group_context_unverified`，仍保留拒绝和原测试断言。
- Service 标准回归还暴露 lead analysis 依赖夹具、固定输入预算、旧 sender 夹具等失败，不能全部归为账号策略根因之外；应按实际调用链继续分段核实。
- bridge 历史缺时间被填成当前时刻，channelgw 协议字段缺失，均待必要依赖修复。
- 源消息租户经 sendOutbound 到能力授权器的传播尚未验证；显式授权单测不代表真实发送入口。
- 本地 API/UI 保存刷新未闭环；F3 仅保留既存风险记录。本轮没有发布，以上不能表述为生产已故障。

## Recommendation

账号保护的定向修复可供主控审查，整项保持 partial。继续在指定分支分段处理源租户传播与必要契约依赖，取得标准验证及本地 API/UI 真实证据后再交整项验收；不自行合主、推送或发布。
