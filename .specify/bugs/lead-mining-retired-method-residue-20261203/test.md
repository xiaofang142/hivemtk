# Bug Verification: 退役方法残留与持久周期迁移

- **Slug**: lead-mining-retired-method-residue-20261203
- **Tested**: 2026-12-03
- **Assessment**: ./assessment.md
- **Fix**: ./fix.md
- **Result**: partial

## Summary

退役方法引用造成的生产 service 编译阻断已消除，独立暂存版本和最终工作树的持久周期定向测试均通过。整体构建、标准包回归与真实路由仍受其他基线不一致阻断。

## Checks Performed

证据目录：`../lead-workbench-fallback-evidence-20261203/`，相对于施工工作树根目录。

| Check | Command / Action | Result | Notes |
|-------|------------------|--------|-------|
| 原生产编译复现 | `GOMAXPROCS=2 go build -p 1 ./internal/service` | pass | `backend-service-build-confirmed.log` |
| 独立依赖提交验证 | Go overlay 映射暂存版本，全部现役生产文件 + 9个指定测试文件 | pass | `retired-method-staged-command.json`、`retired-method-staged-overlay.json`、`retired-method-staged-tests.log`，exit 0 |
| 最终工作树验证 | 全部现役生产文件 + 10个指定测试文件 | pass | `backend-focused-p1-final-command.json`、`backend-focused-p1-final.log`，exit 0 |
| 队列与持久回执 | P1队列补扫、重复回放、失败不消费、归档关联、Recovery背压游标 | pass | 真实测试 Postgres 127.0.0.1:8217，凭据安全读取且未输出 |
| 原 SageX 规范化 | 保留 `TestP1SageXNormalizedArrayEvents` | not-run | 移到 `lead_mining_sagex_test.go`，仍缺旧生产接口；未作为通过用例 |
| 完整 build / router | `go build -p 1 ./...` / router导出测试 | fail | bridge 的 IngestMessage、IngestAck 字段缺失；不再报退役方法缺符号 |
| 标准 Service test / 全仓vet | 常规包检查 | fail | SageX上传接口、triggerSmartOrchestrator旧返回值、bindOutboundTenantContext等缺符号；vet另报channelgw测试依赖缺失的消息时间与历史Extra字段 |
| 分层与格式 | 分层、architecture、goroutine、gorm、gofmt、diff 检查 | pass | 不跨层、无新增裸协程或业务SQL |
| MenuRouteAudit | 当前代码 `make audit-rbac-surface` | not-run | router尚不能编译，未建立伪造轮次目录 |
| 完整 audit | `make audit` | fail | `audit-second.log`：A5 缺真实 MenuRouteAudit 产物 |

## Output Excerpts

最终工作树：`TestP1DurableQueueFullRecoversPersistedMessages`、`TestP1DurableJudgementWriteFailureDoesNotConsume`、`TestP1DurableArchiveRetainsAssociations`、`TestLeadAnalysisRecovery_QueueBackpressureRetainsCursor` 均 PASS，最终 `ok command-line-arguments 3.445s`。

独立暂存验证：`PASS`、`ok command-line-arguments 4.459s`；它保留旧配置合并函数与旧配置断言，未依赖后续工作台修复。

交付前重跑的失败证据：`backend-build-handoff.log`、`backend-service-package-handoff.log`、`backend-vet-handoff.log`、`router-runtime-handoff.log`，四条均 exit 1，属于编译阻断，没有测试断言运行失败或缺密码门禁。

## Residual Risks

独立暂存验证和最终工作树都采用文件白名单，不能替代整个标准包。完整后端失败尚未排除，跨模块协议修复由主控集成处理。

## Recommendation

交付最小退役清理及迁移测试，整体结果保持 partial；其他协议与测试接口恢复后再补标准包、路由和完整 audit，不恢复已退役接口。
