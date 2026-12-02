# Bug Fix: 出站租户测试对齐显式授权边界

- **Slug**: outbound-tenant-test-contract-20261203
- **Fixed**: 2026-12-03
- **Assessment**: ./assessment.md
- **Status**: applied

## Summary

完整审核测试与 `outbound_delivery.go` 后，将旧补绑测试迁到现役 `authorizeNewOutboundRow`。生产代码未改。

## Changes

用显式租户上下文验证能力授权回调收到 tenant=42 和精确的渠道、账号、消息类型及非零时间。无租户、零租户、系统 scope、行租户不匹配必须在回调之前拒绝，并断言具体拒绝原因。不恢复退役的 `bindOutboundTenantContext`。

## Local Verification

由 `go list -json ./internal/service` 的 `GoFiles` 选择当前平台生效的全部生产文件，再加本测试文件运行 `GOMAXPROCS=2 go test -p 1 -count=1 -v`。主用例和 4 个拒绝子用例 PASS，`ok command-line-arguments 0.027s`。

第一次文件列表误含 Windows 源码，Go 在 setup 阶段拒绝；随后用 Go 自身的文件选择结果纠正，未修改构建约束。

## Deviations from Assessment

无。标准 Service 包仍有其他已知测试编译阻断；本次通过仅证明定向边界行为，不是标准包通过，也不是真实外发能力证明。
