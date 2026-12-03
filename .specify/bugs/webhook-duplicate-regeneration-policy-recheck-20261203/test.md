# Bug Test: duplicate 重生成策略复核

- **Slug**: webhook-duplicate-regeneration-policy-recheck-20261203
- **Date**: 2026-12-03
- **Assessment**: [assessment.md](assessment.md)
- **Fix**: [fix.md](fix.md)
- **Result**: PASS (targeted regression; static implementation is verified for the two requested transitions)

## Test Cases

| Case | Intended evidence | Status |
| --- | --- | --- |
| duplicate → policy disabled | 真实 `deliverAIResult` 首轮 sender 已入队后由测试 transport 通过真实 `Fail` 边界报告 duplicate，再更新 `ChannelAccount.private_reply_enabled=false`；重生成前已观察到首轮授权和一次 sender，之后两者调用数不增加，pending 出站为 0 | PASS |
| duplicate → canonical agent changed | 真实首轮 sender 已入队后由测试 transport 通过真实 `Fail` 边界报告 duplicate，再创建新 `AIAgent` 并更新 `ChannelAccount.auto_reply_agent_id`；重生成前已观察到首轮授权和一次 sender，之后两者调用数不增加，pending 出站为 0 | PASS |

测试使用真实测试 PG 夹具、真实 canonical 出站生命周期和真实 `capregistry.AuthorizeBridgeSubmission`，不是仅 mock `sendOutbound`。测试 transport 只模拟“首轮 sender 已完成桥接入队后报告 duplicate”的返回时序，实际 `deliverAIResult`、授权器、sender 和生命周期仍执行。

## First Run Evidence

```text
Command: GOMAXPROCS=2 go test -p 1 -parallel 1 -count=1 -run '^TestDeliverAIResult_DuplicateRegenerationRechecksReplyPolicy$' ./internal/service
Exit code: 1
```

认证预检实际命令为 `GOMAXPROCS=2 go test -p 1 -parallel 1 -count=1 -run '^TestTestDBAuthenticationPreflight$' ./internal/pkg/testutil`，exit 0。回归第一手错误为：`there is no unique or exclusion constraint matching the ON CONFLICT specification (SQLSTATE 42P10)`，随后 `policy_disabled` 报实际重生成次数为 0；`canonical_agent_changed` 报 `idx_ai_agents_agent_code` 重复键。错误源于本测试夹具未建立与当前 repository `ON CONFLICT` 目标匹配的五列 canonical 出站唯一索引，且跨子测试使用了固定 agent code；未修改 repository、migration 或其他测试。

第一次夹具修正后按相同安全凭据重跑仍为 exit 1；第一手错误改为 `align canonical outbound session: ERROR: relation "session_messages" does not exist (SQLSTATE 42P01)`，两个子用例均未进入 duplicate 重生成。该次日志见 [`evidence/duplicate-policy-go-test-rerun2.log`](evidence/duplicate-policy-go-test-rerun2.log)。补齐 session fixture 后，第二次重跑已进入 duplicate 重生成，暴露出 duplicate sender 并不返回正常入队回执的行为；该次日志见 [`evidence/duplicate-policy-go-test-rerun3.log`](evidence/duplicate-policy-go-test-rerun3.log)。此前测试尝试用 sender spy 合成 duplicate 错误，已改为预置同键 delivered 行并走真实 bridge duplicate 审计分支；不将前述失败轮计为 GREEN。

## Remaining Command

修正本测试夹具后，在相同 8217 资源上串行重新执行：

```sh
cd user-server
GOMAXPROCS=2 go test -p 1 -parallel 1 -count=1 -run '^TestDeliverAIResult_DuplicateRegenerationRechecksReplyPolicy$' ./internal/service
```

## Final Run Evidence

测试数据库认证预检和指定回归均使用 8217 专用快测库凭据；口令从 `mtk-postgres-test` 容器内读取，仅以环境变量传递，没有落盘或打印。预检命令 exit 0，完整日志见 [`evidence/testdb-auth-preflight-rerun5.log`](evidence/testdb-auth-preflight-rerun5.log)。

```text
Command: GOMAXPROCS=2 go test -p 1 -parallel 1 -count=1 -run '^TestDeliverAIResult_DuplicateRegenerationRechecksReplyPolicy$' ./internal/service
Result: ok hivemtk-user/internal/service 0.842s
Exit code: 0
Log: evidence/duplicate-policy-go-test-rerun5.log
```

该命令完整执行两个子用例。日志中的第二轮 `reply policy no longer permits delivery` 证明关闭策略用例在第二轮出口被拦截；测试断言两个场景均仅有首轮授权与 sender 调用，且没有 regenerated pending 出站。此前四次 fixture/断言迭代失败保留在 evidence 日志中，不计作通过；最终 rerun5 为通过结果。未运行 RED（未暂时移除生产 gate），所以不能声称完成 RED/GREEN cycle。全仓 build/vet 也未在此项中执行；F1 报告的 lead_mining baseline 编译错误仍独立记录。
