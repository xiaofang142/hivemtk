# 网关群消息 AI 策略验证

- 当前结论：partial
- 日期：2026-12-03

## 定向验证

| 验证 | 结果 | 证据 |
| --- | --- | --- |
| RED：仅测试文件、实现前 | FAIL（预期） | `GOMAXPROCS=2 go test -p 1 internal/service/gateway_group_ai_policy_test.go`：`undefined: gatewayGroupAIAllowed` |
| 策略测试 | PASS | `GOMAXPROCS=2 go test -v -count=1 internal/service/gateway_group_ai_policy.go internal/service/gateway_group_ai_policy_test.go`：17 个策略场景全部 PASS，零失败 |
| 策略 vet | PASS | `GOMAXPROCS=2 go vet internal/service/gateway_group_ai_policy.go internal/service/gateway_group_ai_policy_test.go`：退出 0，无输出 |
| 本地 master 定向回归 | PASS | 提交 `2a1c18ddda878c75f9d8bb2154cd32e239598da9` 合入本地 `master` 后，`GOMAXPROCS=2 go test -v -count=1 internal/service/gateway_group_ai_policy.go internal/service/gateway_group_ai_policy_test.go`：17 个策略场景全部 PASS，零失败 |
| 分层边界 | PASS | `python3 scripts/check-layer-boundary.py`：扫描 1,873 个非测试 Go 文件，违规 0、新增 0 |
| whitespace 检查 | PASS | `git diff --check`：退出 0 |
| Markdown 链接检查 | PASS | `python3 scripts/check-md-links-offline.py .`：扫描 270 个 Markdown 文件，断链 0 处 |
| 全仓 Go build | BLOCKED | `GOMAXPROCS=2 go build -p 1 ./...`：失败于既有 service 包缺失声明，详见下方 |

## Service 包集成阻断

`GOMAXPROCS=2 go test -p 1 ./internal/service -run '^TestGatewayGroupAIAllowed$' -count=1` 在编译阶段失败，策略测试没有执行。测试编译错误包括缺失 `SageXEventReceiptStore`、`SageXIngress`、`Service.historyFetcher`、`Service.persistLocks`、`Service.resolveCustomerForHub`、`Service.judgementRepo`、`Service.strictJudgement`、`WebhookService.ToUnifiedMessage` 和 `WebhookService.dispatchToUnified`。`GOMAXPROCS=2 go build -p 1 ./...` 也在 service 包失败，包含 lead-mining 缺失字段/方法以及 webhook 的 `retryDelaysFor`、`ToUnifiedMessage` 和 `dispatchToUnified`。本轮缺失的 `gatewayGroupAIAllowed` 不再出现在编译错误中。完整 service 包构建和回归未通过，不能将定向测试结果当作包级验收。

## 范围边界

未运行真实客户、消息发送或部署。实现已提交为 `2a1c18ddda878c75f9d8bb2154cd32e239598da9`，并已快进合入本地 `master`；未推送。主分支定向回归已通过，但完整 service 编译仍被上述独立缺失声明阻断，因此本模块仅完成定向验收，未宣称完整 service 包通过。
