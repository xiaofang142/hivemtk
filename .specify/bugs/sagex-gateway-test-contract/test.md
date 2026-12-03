# Bug Verification: SageX 上传测试迁移

- **Slug**: sagex-gateway-test-contract
- **Tested**: 2026-12-03
- **Assessment**: [assessment.md](assessment.md)
- **Fix**: [fix.md](fix.md)
- **Result**: partial

## Summary

退役上传测试已移除，现役 gateway 的七条回归通过。标准 Service 编译已不再报 SageX 退役符号，但被独立的账号策略与显式命名空间生产回退阻塞；整项仍未验收。

## Checks Performed

| Check | Command / Action | Result | Notes |
|---|---|---|---|
| 生产构建 | `GOMAXPROCS=2 go build -p 1 ./...` | pass | 同步 master 后 exit 0 |
| gateway 回归 | `GOMAXPROCS=2 go test -p 1 -count=1 -v -run '^TestGateway(Report_\|SageX)' ./internal/bridge` | pass | 七条主用例，1.406s，真实测试 PG 127.0.0.1:8217 |
| 标准 Service 编译 | `GOMAXPROCS=2 go test -p 1 -count=1 -run '^$' ./internal/service` | fail | bool 交接契约及 shouldTriggerAIForUnifiedIngress 缺失；未修改对应断言 |

## Output Excerpts

```text
--- PASS: TestGatewayReport_RejectsNonCanonicalSchemaBeforeIngress
--- PASS: TestGatewaySageXReport_DuplicateEventsUsePersistedInboxIdentity
--- PASS: TestGatewaySageXReport_ContentUsesCurrentInboxPolicy
PASS
ok hivemtk-user/internal/bridge 1.406s
```

完整证据在工作区相邻 `lead-workbench-fallback-evidence-20261203/sagex-gateway-test-final-2.log`、`service-after-upload-migration-compile.log`、`backend-master-synced-build.log`。fixture 补全时第一次误写反馈模型名称造成编译失败，已改为现役 FeedbackRecordORM；失败日志保留。

## Residual Risks

本轮未验证 Android 采集、通知数组接入或真实 AI 生成。未知方向下的无 AI 回复不能替代 SageX 来源抑制的正反对照测试。空文本和旧多图占位按当前策略保留原文，未恢复旧过滤策略。

## Recommendation

可独立审查本次测试迁移；继续修复已复现的账号策略生产回退后运行标准包及整项集成。
