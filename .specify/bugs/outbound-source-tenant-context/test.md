# Bug Test: 出站源消息租户传播

- **Slug**: outbound-source-tenant-context
- **Date**: 2026-12-03
- **Verdict**: focused pass; overall task partial

## Command

```sh
GOMAXPROCS=2 go test -p 1 -count=1 -v -run '^(TestSendOutbound_BindsSourceTenantBeforeAccountAndCapabilityChecks|TestAuthorizeNewOutboundRow_PreservesExplicitTenantForCapabilityCheck)$' ./internal/service
```

执行前检查 Go 进程，凭据安全读取主仓 .env，POSTGRES_TEST_HOST=127.0.0.1、POSTGRES_TEST_PORT=8217，清除 POSTGRES_TEST_DSN。

## Results

- 真实 sendOutbound：多租户 off/on 各验证 source_only、context_only、matching、conflict、missing，十项均通过。
- 三种有效租户组合经真实账号解析到授权边界，授权器收到 tenant 42，原 context 值及 deadline 保留；拒绝 reason 为 test_authorization_boundary，sender 为零调用。
- 缺租户和冲突在授权前拒绝；既有显式授权测试的四种拒绝情况通过。
- 输出：PASS，`ok hivemtk-user/internal/service 0.523s`，exit 0。

## Limits

授权器为本地拒绝型测试替身，未构造生产能力证据。验证止于授权边界，不经过 canonical 持久化或 sender，不证明 F1 唯一键兼容已修复。channelgw 编译契约、标准 service/bridge 回归、router audit 及本地 UI 另行验收。
