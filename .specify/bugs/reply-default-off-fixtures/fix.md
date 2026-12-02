# Bug Fix: 回复默认关闭后的四组回归夹具

- Slug: reply-default-off-fixtures
- Fixed: 2026-12-02
- Assessment: ./assessment.md
- Status: applied

## Summary

四个测试文件显式提供 canonical 回复授权、真实 Agent 和一致的租户及命名空间。没有修改生产门禁或共享 outbound-only 夹具。

## Changes

| File | Change |
|---|---|
| `webhook_batchk_nonqq_trigger_test.go` | 三个平台映射至真实 canonical 回复账号，装配绑定服务，贯穿租户上下文 |
| `webhook_tggate_trigger_test.go` | 普通私聊和 /start 共享有效回复授权，保留触发 1/0 对照 |
| `webhook_tg_group_quiet_test.go` | 五个控制腿具有真实群回复授权、明确平台 namespace 和完整 hub 账号身份 |
| `webhook_ai_result_test.go` | 新账号显式绑定真实 Agent；FAQ 的 AgentID 和生成上下文一致 |

## Tests Added or Updated

四组现有测试、14 个子例全部通过，原有触发归属、人工接管、NO_REPLY、重生成审计和门控互锁断言均保留。

## Local Verification

`go test ./internal/service -run '^(TestBatchK_NonQQHomeChannelsTriggerAIExactlyOnce|TestTGGroupSpeakerVerifiedTransportAtHandleJob|TestTGGateHandledSuppressesSalesTrigger|TestWebhookAIResult_RecreatedAnswerUsesSafeExit)$' -count=1 -timeout=2m -v`：通过，10.206s。

日志：`/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/029-reply-followup-targeted.log`。

完整 service 回归已启动，最终状态由 test.md 记录。此前 56/56 和 race detector 证据继续沿用，不为重新取证单独重复运行。

## Deviations from Assessment

无。此次是旧夹具迁移，没有发现需要修改生产代码的根因。
