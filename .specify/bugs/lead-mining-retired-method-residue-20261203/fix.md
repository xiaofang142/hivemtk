# Bug Fix: 清除退役线索方法并迁移持久周期测试

- **Slug**: lead-mining-retired-method-residue-20261203
- **Fixed**: 2026-12-03
- **Assessment**: ./assessment.md
- **Status**: partial

## Summary

删除没有生产调用者且引用已退役字段的三个方法及专用适配函数。旧 P1 夹具迁移到现役持久分析周期，保留 SageX 规范化和真实证据引用用例。

## Changes

| File | Change | Notes |
|------|--------|-------|
| `user-server/internal/service/lead_mining.go` | modified | 删除 fetchHistory、persistLead、recordLeadMiningJudgement、targetChannelAccountOf；保留 loadHistoryHubs、现役周期及事务路径 |
| `user-server/internal/service/lead_mining_p1_closure_test.go` | modified | 替换 pending/tail/strictJudgement 旧夹具，验证持久队列补扫、重复回放、写入失败不消费和归档关联 |
| `user-server/internal/service/lead_mining_sagex_test.go` | added | 原 SageX 数组规范化用例独立保留，断言行为未删除 |

上述文件逐文件完整审核，人工清理说明性注释并 gofmt。没有补旧服务字段、旧身份转调或统一消息接口，未改动主仓在途微信测试。

## Tests Added or Updated

- `TestP1DurableQueueFullRecoversPersistedMessages`：队列丢失的唤醒由持久消息补扫，遵守背压游标并精确消费。
- `TestP1DurableReplayDoesNotRepeatCompletedCycle`：重建仓储后重复消息不重复判定。
- `TestP1DurableJudgementWriteFailureDoesNotConsume`：判定入库失败保留 frozen 回执，重试使用同一周期 ID。
- `TestP1DurableArchiveRetainsAssociations`：保留客户、画像、真实消息、hit、归档时间及群信息。
- `TestP1EvidenceSnapshotReferences` 与 `TestP1SageXNormalizedArrayEvents` 保留。

## Local Verification

证据目录：`../lead-workbench-fallback-evidence-20261203/`，相对于施工工作树根目录。

- service 生产包 build exit 0：`backend-service-build-confirmed.log`。
- 最终工作树的持久周期/P1/恢复定向测试 exit 0：`backend-focused-p1-final.log`；精确生产文件与测试白名单在同名 command JSON。
- 独立依赖提交通过 Go overlay 验证暂存版本：使用暂存的退役清理与 P1 迁移，其他配置文件映射回暂存旧版，排除尚未提交的新配置文件。具体结果见 `test.md` 与 `retired-method-staged-tests.log`，不以最终工作树结果代替独立提交验证。
- 分层、架构、goroutine、gorm 检查通过，`git diff --check` 无错误。

## Deviations from Assessment

service 生产编译恢复后，完整 build 在 bridge 暴露 `IngestMessage.ClientSource`、`SourcePackage`、`IngestAck.Code` 缺失。标准 Service 测试还受 SageX 上传接口、账号闸门旧返回值和 outbound 绑定缺符号阻断。

SageX 用例从 P1 文件移到独立文件，保留标准包测试中的编译阻断，未把该用例计入通过的定向验证。工作台配置函数的删除及 P1 对应配置断言随工作台根因另行提交。

## Follow-ups

主控处理桥接/SageX等基线不一致后，补标准包回归和真实路由审计。`MenuRouteAudit` 未生成，完整 audit 仍不能验收；未改门禁、未伪造审计目录、未发布。
