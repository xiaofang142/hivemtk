# 延迟出站核销验证

## 本地 PostgreSQL

- 基线 `6e4aac85c` 加载新增回归测试，预期匿名访问返回 401，实际返回 404，确认路由未注册。
- `go test -p 1 -count=1 ./internal/router` 通过。新增用例通过实际路由与 PostgreSQL 验证管理员权限、双租户读取和写入隔离、分页、回执元数据最小化、非法结论、重复请求、已发送核销及确认未发后重新排期。人为约束拒绝写审计日志时返回 500，原行继续保留为 `unknown`，成功请求逐笔记录操作者与凭证。
- `go test -p 1 -count=1 ./internal/repository -run '^TestDelayedOutbound'` 和 `go test -p 1 -count=1 ./internal/service -run '^Test(EnqueueDelayedOutbound|DispatchDueDelayedOutbound|ReplayDelayedOutbound|RecoverStuckDelayedOutbound|DelayedReplay)'` 均通过。`go vet -p 1 ./...`、`go build -p 1 ./...` 和五层 import 边界检查通过。
- 扩大服务测试筛选后，`TestSendOutbound_DelayedReplayNoRetry` 的负对照得到 0 行重试记录，预期 1 行；在未修改的 `6e4aac85c` 上单独运行同一用例，复现同样结果。此项保留在全量回归台账。

## 生产边界

本轮验证使用合成队列与凭证。生产审计发现的 110 条记录仍待渠道证据；未执行线上核销或重发。发布门禁另行记录。
