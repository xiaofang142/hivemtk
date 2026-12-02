# Bug Fix: 出站源消息租户绑定

- **Slug**: outbound-source-tenant-context
- **Date**: 2026-12-03
- **Status**: fixed, focused regression passed

## Root Cause

sendOutbound 只选定局部 tenantID，未把源消息的明确租户写入原执行 context。多租户关闭时授权器收到 0；开启时真实账号查询先被租户回调拒绝。RED 日志两种模式的 source_only 均失败，其他八种情况通过。

## Changes

逐文件完整审查 webhook_outbound.go 与 outbound_tenant_binding_test.go。在既有租户冲突校验后，缺租户立即拒绝；确定的非零租户通过 tenant.WithTenantID 绑定原 context 后，再解析账号并执行能力授权。原 context 值和 deadline 保留。未改动 F1/F2 施工文件或出站持久化契约。

测试使用真实 PostgreSQL 账号，经真实 sendOutbound 到拒绝型授权器；不生成能力证据，不触发持久化或外发。现有显式授权的缺租户、零租户、system scope 和租户不一致断言保留。

## Validation

RED：`../lead-workbench-fallback-evidence-20261203/outbound-source-tenant-red.log`，exit 1，service 0.638s。

GREEN：`../lead-workbench-fallback-evidence-20261203/outbound-source-tenant-green.log`，exit 0，service 0.523s。

标准包、vet、audit 及本地 UI 闭环仍待单独验收；本提交不代表完整发送成功。
