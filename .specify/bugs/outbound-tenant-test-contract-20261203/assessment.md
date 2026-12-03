# Bug Assessment: 出站租户测试仍调用退役绑定函数

- **Slug**: outbound-tenant-test-contract-20261203
- **Created**: 2026-12-03
- **Source**: 第1项标准 Service 编译依赖
- **Verdict**: valid
- **Severity**: medium

## Symptom and Reproduction

`GOMAXPROCS=2 go test -p 1 -count=1 -run '^$' ./internal/service` 报 `outbound_tenant_binding_test.go:27: undefined: bindOutboundTenantContext`。

## Root Cause

旧测试依赖 `4e0ed62fe` 引入的租户补绑函数；当前源码没有该函数和生产调用。现役出站写入边界 `authorizeNewOutboundRow` 先检查显式租户上下文、拒绝系统 scope 和行租户不一致，再把同一 ctx 交给能力授权器。恢复旧补绑函数会改变当前显式租户边界，不能只为编译复活它。

## Proposed Remediation

仅修改 `user-server/internal/service/outbound_tenant_binding_test.go`：用现役 `tenant.WithTenantID` 建立显式上下文，调用现役 `authorizeNewOutboundRow`，验证授权器收到同一租户和精确渠道/账号/消息类型。保留无租户拒绝，并增加系统 scope 与租户不一致的边界断言，确保拒绝发生在能力授权器前。

不修改生产源码、不绕过真实能力证据、不改变发送或持久化行为；注入授权回调仅为隔离测试的现有接口，不构成生产能力证明。

## Verification

全部现役 Service 生产文件加本测试文件定向执行；随后标准 Service 包重编译。其他旧上传和返回契约错误单独处理。
