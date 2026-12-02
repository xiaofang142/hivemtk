# 已退役统一消息残留验证

- 当前结论：partial
- 日期：2026-12-03

## 定向验证

| 验证 | 结果 | 证据 |
| --- | --- | --- |
| 退役符号引用检查 | PASS | `rg -n 'retryWithBackoff|ToUnifiedMessage|dispatchToUnified|model\.UnifiedMessage' user-server`：无匹配 |
| 格式检查 | PASS | `gofmt -d user-server/internal/service/webhook_ai.go user-server/internal/service/outbound_lifecycle_parity_test.go`：无输出 |
| whitespace 检查 | PASS | `git diff --check`：退出 0 |
| 全仓 Go build | BLOCKED | `GOMAXPROCS=2 go build -p 1 ./...`：当前只报 `lead_mining.go` 中缺失的 `historyFetcher`、`persistLocks`、`resolveCustomerForHub`、`judgementRepo`、`strictJudgement` 字段/方法；不再报旧统一消息 retry 符号 |
| Service 测试编译 | BLOCKED | `GOMAXPROCS=2 go test -p 1 ./internal/service -run '^$' -count=1`：仍受 SageX 旧测试类型、上述 lead-mining 缺失声明、`account_message_gate_entry_test.go` 返回值契约不一致和 `lead_mining_p1_closure_test.go` 旧字段阻断；不再报 `ToUnifiedMessage`、`dispatchToUnified` 或 `model.UnifiedMessage` |

本轮范围的源码和测试 fixture 均已移除退役符号；由于独立 service 包编译阻断仍在，不能据此宣称 Go 包级构建或测试通过。
