# Bug Verification: ChannelBus 出站清单遗漏 commit

- **Slug**: channelbus-outbox-inventory
- **Tested**: 2026-12-03
- **Assessment**: [assessment.md](assessment.md)
- **Fix**: [fix.md](fix.md)
- **Result**: verified

Go 测试使用专用 PostgreSQL 测试端口 8217 和 `GOMAXPROCS=2`。命令从 `user-server` 执行。

| Check | Command | Result |
| --- | --- | --- |
| 补表前复现 | `go test -p 1 -count=1 ./internal/router -run '^TestE2EInventoryMatchesLiveRoutes$'` | exit 1，仅报 `清单缺少 ChannelBus 出站路由：POST /api/channelbus/outbox/commit` |
| 补表后路由回归 | `go test -p 1 -count=1 ./internal/router/...` | exit 0，12.138s |
| HTTP 契约及往返 | `go test -p 1 -count=1 ./internal/controller -run '^TestBridgeOutboundCommit_'` | 2 项顶层测试通过；覆盖许可、拒绝、非法请求、旧版请求和无凭证 |
| 客户端集成 | `go test -p 1 -count=1 -tags=integration ./internal/controller -run '^TestBridgeOutboundAcceptance_'` | 3 项顶层测试通过，2,048 次合成执行、许可、ACK 各对应一次；覆盖许可响应丢失、ACK 响应丢失、预检失败和进程中断 |
| 构建与静态检查 | `go build -p 1 ./...`；`go vet -p 1 ./internal/router/...`；`python3 scripts/check-layer-boundary.py`（仓库根） | exit 0，跨层违规 0 |

`make audit` 在基线已登记的另一份 webhook 修复报告中发现三条未入库的日志链接；`86881a0e2` 的 Git 索引中同样不存在其目标。该结果与本次测试和清单的改动独立。生产版本配对和设备送达继续由对应审计项验证。
