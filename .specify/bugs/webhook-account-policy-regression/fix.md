# Bug Fix: Webhook 账号策略与 AI 交接回退

- **Slug**: webhook-account-policy-regression
- **Fixed**: 2026-12-03
- **Assessment**: [assessment.md](assessment.md)
- **Status**: applied

## Summary

恢复四个现役入口的账号策略与 canonical agent 决策，恢复生成前后重验、显式 namespace、顺序派发和 bool 锁交接。保留退役清理，不恢复旧统一消息或上传入口。

## Changes

| File | Change | Notes |
|---|---|---|
| `user-server/internal/service/webhook_ai.go` | modified | 四入口门禁、canonical agent、取消隔离、顺序元数据与锁作用域 |
| `user-server/internal/service/webhook_ai_lock_release_test.go` | modified | 自有 MemoryCache 必执行，四种早退与租户/渠道/账号隔离 |
| `user-server/internal/service/webhook_ai_unified_ingress_test.go` | modified | 保留显式 namespace 断言并增加零账号拒绝 |
| `user-server/internal/service/webhook_ai_handoff_test.go` | added | 真实入口进入顺序队列，交接期间保留锁，策略/agent 变化拒绝 |

## Tests Added or Updated

原 `TestAccountMessageGate_WebhookEntriesRejectDisabledPolicy` 的四入口断言及 canonical agent 测试未改动。先只补 bool 与缺失 namespace 方法的编译边界，运行后四入口均未解析策略，canonical agent 进入错误绑定查询并 panic；独立运行新增用例复现交接缺失、agent 不重验及四种早退遗留锁。

新增交接用例调用真实 `TriggerInboundAI`，观察现存派发器队列；取消原请求后运行队列任务，由策略重验拒绝并确认释放锁。不会调用真实 LLM 或外发消息。agent 变化测试覆盖入队后和获取推理信号量后的两次重验。

## Local Verification

- `GOMAXPROCS=2 go test -p 1 -count=1 -v -run '^(TestAccountMessageGate_|TestShouldTriggerAIForUnifiedIngress_|TestTriggerInboundAI_(ReleasesProcessingLock|HandsLock)|TestRunAIGeneration_RejectsChanged|TestDispatchAIGenerationInOrder|TestNewInboundHubMessage|TestNewIncomingContext)' ./internal/service`：PASS，局部 dispatcher 调整后复验 0.054s。
- `python3 scripts/check-layer-boundary.py`：扫描 1874 个生产文件，跨层 0。
- `bash scripts/check-architecture.sh`：通过，四条既有 interface warning，未修改对应文件。
- `bash user-server/scripts/check_naked_goroutine.sh`：0 hit。
- `bash user-server/scripts/check-gorm-only.sh`：0 hit。
- `GOMAXPROCS=2 go build -p 1 ./...`：exit 0。
- vet 与标准 Service/bridge/channelgw 回归：exit 1，详细失败和验收边界见 [test.md](test.md)。定向 PASS 不替代标准包验收。

证据位于相邻 `lead-workbench-fallback-evidence-20261203/`：`webhook-account-policy-runtime-red.log`、`webhook-ai-handoff-runtime-red.log`、`webhook-account-policy-runtime-green.log`。

## Deviations from Assessment

无。只按逐段审查的历史契约恢复现役调用；未复制历史 `gatewayGroupAIAllowed`，未恢复 `ToUnifiedMessage`、`retryWithBackoff`、`dispatchToUnified` 或旧 helper 名称。

## Follow-ups

整项尚未验收；按用户既定范围继续独立验证源消息租户传播及本地 API/UI 保存刷新链路。当前分支仅交主控审查，不合主、不推送、不发布。
