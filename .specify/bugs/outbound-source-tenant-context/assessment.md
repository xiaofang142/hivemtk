# Bug Assessment: 出站源消息租户未绑定执行上下文

- **Slug**: outbound-source-tenant-context
- **Created**: 2026-12-03
- **Source**: 用户要求补源消息经真实 sendOutbound 传播到授权边界的回归
- **Verdict**: valid
- **Severity**: high

## Report

源消息具有明确 TenantID、调用 context 未绑定租户时，sendOutbound 应让账号解析与能力授权读取同一源租户。租户冲突和全部缺失必须继续拒绝，不得通过默认租户猜测或跳过能力门。

## Symptom and Reproduction

真实 sendOutbound 在校验冲突后只给局部 tenantID 赋值，传给 resolveOutboundAccount 与 authorizeOutboundSubmission 的 ctx 没有绑定该值。现有 authorizeNewOutboundRow 测试只覆盖显式 context，无法证明本入口传播。

以真实测试库 127.0.0.1:8217 的启用桥接账号，构造 TenantID=42 的源消息与 context.Background()，调用 sendOutbound。在本地注入的能力授权器读取 tenant.FromContext，校验收到 42 后主动拒绝，使测试止于授权边界，不触发外发。

## Suspected Code Paths

- `user-server/internal/service/webhook_outbound.go`：sendOutbound 选定源租户后的 context 缺口。
- `user-server/internal/service/channel_dispatch.go`：ResolveExplicitOutboundAccount 使用传入 ctx 查询真实账号。
- `user-server/internal/service/outbound_capability.go`：authorizeBridgeReplySubmit 委托授权器时使用 ctx。
- `user-server/internal/service/outbound_tenant_binding_test.go`：现有显式授权测试。

## Root Cause Hypothesis

置信度高。局部 tenantID 与执行 ctx 分离，账号解析即使使用显式谓词通过，后续能力授权仍见不到租户。不能以预先绑定 ctx 的测试替代本入口回归。

## Proposed Remediation

选定租户并拒绝冲突后，缺租户立即 fail-closed；将确定的非零租户通过 tenant.WithTenantID 绑定到原 ctx，保留原取消、追踪和业务值，再执行账号解析及授权。

**Files likely to change**:

- `user-server/internal/service/webhook_outbound.go`
- `user-server/internal/service/outbound_tenant_binding_test.go`

**Tests to add or update**:

- 源消息独有租户、context 独有租户及双方一致，均经真实 sendOutbound 到授权器，验证租户和原 context 值。
- 双方租户冲突、双方均缺租户，在授权和 sender 前拒绝。
- 保留现有显式授权的缺租户、system scope 和冲突断言。

## Risks & Considerations

测试仅在本地注入拒绝型授权器，不创建能力生产证据，不启用 fake/debug，不调用外部网络。无须修改 F1 repository 或 F2 迁移文件；本测试在 canonical 持久化之前结束，不能据此声称 F1 已解决或完整发送成功。标准包及 UI 验收仍单独进行。

## Open Questions

无。自动选用本 slug，未覆盖既有 assessment；本仓未注册 extensions.yml hook。
