# Bug Assessment: 回复默认关闭后的四组回归夹具

- Slug: reply-default-off-fixtures
- Created: 2026-12-02
- Source: 用户要求继续完成 029 回复门禁相关回归
- Verdict: valid
- Severity: medium

## Report

修复 BatchK 三渠道触发、TG 发言人搬运正对照、TG 私聊触发和重复答案重生成四子例，保留默认关闭、真实 canonical 绑定和回复/线索独立性。DispatchDouyin 由可信入站会话负责。

## Symptom and Reproduction

已有实际失败证据为 `/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/029-reply-remaining-failures.log`。四组测试在共享主线 `d3b867499` 中的相关夹具仍未迁移；不重复运行此前已通过的 56 项来重新取得证据。

## Suspected Code Paths

- `user-server/internal/service/account_message_gate.go`: `Decide` 要求显式租户、权威命名空间、启用的 canonical 回复开关和正数 AutoReplyAgentID。
- `user-server/internal/service/webhook_ai.go`: `triggerSalesEngine` 发布计数事件前检查策略，`runAIGeneration` 检查传入 Agent 与 canonical 绑定一致。
- 四个目标测试文件均已逐文件全文阅读，初始 git 状态均为空，SHA256 记录在 `029-reply-followup-ownership.json`。

## Root Cause Hypothesis

置信度高。BatchK 和 TG 私聊夹具只有平台账号 AIAgentEnabled，缺少 canonical 回复策略、绑定以及显式租户上下文。TG 发言人测试的计数器控制腿另缺权威命名空间和账号身份。重生成测试另外创建了只支持出站身份的账号，却使用 AgentID=99 的手工上下文；该账号没有回复授权或对应绑定。原门禁按设计在真实被测分支之前拒绝，因此原有正对照不成立。

## Proposed Remediation

只修改四个测试文件：为各测试独立重建策略表，使用已有显式 opt-in 回复夹具、真实 Agent 及 canonical 平台映射；贯穿同一租户上下文；直接调用的控制腿提供权威 namespace 和完整账号身份。重生成测试 FAQ 与生成过程共用真实绑定 Agent。保持原有正负断言、门控互锁、隐私门和默认关闭行为。

## Files likely to change

- `user-server/internal/service/webhook_batchk_nonqq_trigger_test.go`
- `user-server/internal/service/webhook_tg_group_quiet_test.go`
- `user-server/internal/service/webhook_tggate_trigger_test.go`
- `user-server/internal/service/webhook_ai_result_test.go`

## Tests to update and verification

先仅运行四组目标测试及同文件相关边界；通过后运行完整 `go test ./internal/service -count=1`，依据实际结果继续收敛本次门禁相关失败。构建和静态检查保存真实输出；逐次检查并行文件归属后定向提交。

## Risks & Considerations

不改生产门禁、共享 outbound 播种器、`lead_analysis*`、DispatchDouyin 或其他会话在途文件；不推送、不发布。新发现必须先定位根因和归属，不能降低断言或绕过默认关闭以获得绿色。
