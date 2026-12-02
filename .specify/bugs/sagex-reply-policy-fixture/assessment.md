# Bug Assessment: SageX 抑制测试的回复授权夹具

- Slug: sagex-reply-policy-fixture
- Created: 2026-12-02
- Source: 029 完整 service 回归
- Verdict: valid
- Severity: medium

## Report and Reproduction

完整 `go test -p 2 ./internal/service -count=1 -timeout=30m -json` 实际运行 488.982s，5557 个顶层测试通过、11 个失败、5 个跳过。`TestInboxTriggerAI_SageXNotificationSuppressedWithEnabledAccountControl` 的 qq 和 personal_wx 均在第 42 行失败：正对照账号未启用自动回复。

证据：`029-reply-followup-service-isolated.jsonl`、`029-reply-followup-service-failures.log`，位于本轮 opencode 临时目录。

## Suspected Code Paths

- `user-server/internal/service/inbox_ingress_sagex_test.go`：旧测试只写入 AutoReplyAgentID=91，未创建 Agent、未开启 PrivateReplyEnabled，且 Enabled 调用没有 scope、三个事件没有 namespace。
- `user-server/internal/service/auto_reply.go`：Enabled 必须收到恰好一个与 platform/accountID 一致的显式 scope。
- `user-server/internal/service/account_message_gate.go`：回复门禁要求真实 canonical 身份、独立的私聊回复开关及绑定。
- `user-server/internal/service/inbox_ingress.go`：同步 trigger 从事件 extra 提取 namespace，SageX 通知提前返回。

## Root Cause

置信度高。测试正对照依赖已废弃的隐式开启和无 namespace 调用。门禁的拒绝符合默认关闭要求，失败发生于 SageX 抑制分支之前。

目标测试文件已完整阅读（74 行），git staged/unstaged 均为空，SHA256 为 `05d22cdfd7034a5753839e41c771fe96da52aeeb32d90e1dd5a920fa875ec8db`。

## Proposed Remediation

仅迁移测试夹具：迁移 AIAgent 表，用现有 seedCanonicalReplyPolicy 创建真实 Agent 并显式只开启私聊回复；Enabled 传入 channel namespace 的 scope，三个事件都携带同一 namespace。删除该文件两行说明性注释，不改行为断言。

## Files likely to change

- `user-server/internal/service/inbox_ingress_sagex_test.go`

## Tests to update and verification

保留 qq/personal_wx 两个子例中普通事件触发一次、SageX 不追加触发、后续普通事件累计两次的原有断言。先定向验证该测试，再与全量中剩余失败一起验证当前主线，最后运行完整 service。

## Risks & Considerations

不修改生产门禁、共享 outbound-only 播种器、lead_analysis*、DispatchDouyin 或并行会话在途文件。不降低断言、不绕过隐私门、不推送或发布。其余 10 个顶层失败涉及 ACK/租约或可信入站，需对照其他会话新提交验证，不能据旧日志修改其文件。
