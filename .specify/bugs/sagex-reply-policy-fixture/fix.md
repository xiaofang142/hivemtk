# Bug Fix: SageX 抑制测试的回复授权夹具

- Slug: sagex-reply-policy-fixture
- Fixed: 2026-12-02
- Assessment: ./assessment.md
- Status: applied

## Summary

仅修改 `user-server/internal/service/inbox_ingress_sagex_test.go`，使两个平台的普通消息正对照满足实际 canonical 回复策略。生产门禁没有变化。

## Changes

| File | Change |
|---|---|
| `inbox_ingress_sagex_test.go` | 迁移 AIAgent 表；通过已有显式 opt-in helper 创建并加载真实绑定 Agent；仅开启私聊回复；Enabled 及三个事件共用 channel namespace；移除两行说明性注释 |

## Tests Updated

qq/personal_wx 均保留三个连续行为断言：普通消息触发一次，SageX 通知不触发，后续普通消息累计触发两次。账号解析的同租户、同账号、同渠道断言保持不变。

## Local Verification

- `go test -p 2 ./internal/service -run '^TestInboxTriggerAI_SageXNotificationSuppressedWithEnabledAccountControl$' -count=1 -timeout=2m -v`：exit=0，两个子例通过，0.248s。证据 `029-reply-followup-sagex-green.log`。
- 对完整 service 上次失败的 11 个顶层用例定向复验：4 个通过、7 个仍失败，0.820s。证据 `029-reply-followup-remaining-current.log`。通过的另外三个为可信入站群范围及桥接 commit/recovery 用例，由其他会话修改。
- 剩余七个均使用新 claim 后旧式 ACK 接口。仓储 legacyOutboundAckPredicate 拒绝新 claim 的旧 ACK，导致 ACK 数为零，unknown 测试实际未确认成功；与回复授权门禁无调用依赖。相关生产文件有其他会话在途修改，未编辑。

以上证据位于 `/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/`。完整 service 的最终结果另记 test.md；不得把定向通过写成全量通过。

## Deviations from Assessment

无。
