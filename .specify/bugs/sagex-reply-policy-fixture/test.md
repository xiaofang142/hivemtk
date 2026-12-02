# Bug Verification: SageX 抑制测试的回复授权夹具

- **Slug**: sagex-reply-policy-fixture
- **Tested**: 2026-12-02T13:19:38+08:00
- **Assessment**: [assessment.md](./assessment.md)
- **Fix**: [fix.md](./fix.md)
- **Result**: verified
- **Source commit**: 6360c9e10a302c71d2ab4c833752f73f6d8256f5

## Summary

qq 和 personal_wx 的正对照均已满足真实 canonical 回复授权，原始“正对照账号未启用自动回复”失败不再复现。两个平台都保留普通消息触发一次、SageX 通知不追加触发、后续普通消息累计触发两次，以及同租户、同账号、同渠道解析断言。

单独运行两个子例通过，0.248s；最终完整 service 回归为 5571 个顶层测试通过、0 失败、10 跳过，377.768s，exit=0。本修复没有修改生产门禁。

## Checks Performed

| Check | Command / Action | Result | Notes |
|---|---|---|---|
| 原始复现 | 完整 service 的 `029-reply-followup-service-isolated.jsonl` | reproduced | 两个平台在正对照 Enabled 断言失败 |
| 修改后的测试 | `go test -p 2 ./internal/service -run '^TestInboxTriggerAI_SageXNotificationSuppressedWithEnabledAccountControl$' -count=1 -timeout=2m -v` | pass | qq、personal_wx 两个子例通过，0.248s |
| 完整 service | `GOMAXPROCS=2 go test -p 1 ./internal/service -count=1 -timeout=30m -json` | pass | 5571 通过、0 失败、10 跳过，377.768s，exit=0 |
| 构建 | `go build -p 2 ./...` | pass | 最终 service 运行前已完成，exit=0 |
| 静态分析 | `go vet -p 2 ./...` | pass | 最终 service 运行前已完成，exit=0 |
| 分层、架构、Goroutine、GORM | 四项仓库静态门 | pass | 均 exit=0，命令见四组夹具验收报告 |

最终完整 service 使用 GOMAXPROCS=2、-p 1、本轮独立 GOCACHE 和专用测试库 `127.0.0.1:8217/user_db_test`。凭据经 POSTGRES_TEST_* 私下注入，POSTGRES_TEST_DSN 为空。未改动测试环境或跳过条件来获取绿色。

## Output Excerpts

```text
--- PASS: TestInboxTriggerAI_SageXNotificationSuppressedWithEnabledAccountControl
    --- PASS: TestInboxTriggerAI_SageXNotificationSuppressedWithEnabledAccountControl/qq
    --- PASS: TestInboxTriggerAI_SageXNotificationSuppressedWithEnabledAccountControl/personal_wx
ok  hivemtk-user/internal/service  0.248s
Action=pass Package=hivemtk-user/internal/service Elapsed=377.768
Top-level: pass=5571 fail=0 skip=10
Go service exit status: 0
```

最终全量日志也明确记录 SageX 顶层测试 pass。启动及结束 HEAD 均为 `c7e15afdc44c5ccc5c4e3e036041416184cbb4eb`，并保存共享工作区在途修改清单及源码哈希；运行期间已记录的 service/repository 源文件没有变化。

证据目录：`/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/`。

- `029-reply-followup-sagex-green.log`
- `029-reply-followup-service-coordinated.jsonl`
- `029-reply-followup-service-coordinated.manifest.json`
- `029-reply-followup-service-coordinated.summary.json`

## Residual Risks

10 个用例按原有条件跳过，不计作通过。跳过明细、构建与静态门证据、Graphify 缺失模块限制，以及测试结束后其他会话新增的未覆盖修改，统一记录在[四组夹具验收报告](../reply-default-off-fixtures/test.md)。最终绿色结论对应保存的共享工作区快照，不代表线上验收或其他会话后续修改的验证。

## Recommendation

关闭 SageX 回复授权夹具缺陷。源码修改已定向提交为 6360c9e10；本次补齐实际验收记录，不修改其他会话文件，不推送或发布。
