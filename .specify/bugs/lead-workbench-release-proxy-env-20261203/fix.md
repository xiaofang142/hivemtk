# Bug Fix: 登记默认关闭的平台代理上下文开关

- **Slug**: lead-workbench-release-proxy-env-20261203
- **Fixed**: 2026-12-03
- **Assessment**: ./assessment.md
- **Status**: applied

## Summary

在环境样例登记已有生产读取键 `LLM_PROXY_CONTEXT_V2_ENABLED=false`，消除覆盖门的未登记键。没有修改真实环境或协议行为。

## Changes

| File | Change | Notes |
|------|--------|-------|
| `.env-example` | modified | 登记默认关闭值，定向提交 `2172f4b9a` |

## Tests Added or Updated

未添加镜像实现的测试；沿用现有默认关闭和显式开启用例，以及两道环境覆盖门。

## Local Verification

`python3 scripts/check-env-coverage.py` 与 `python3 scripts/check-env-example-coverage.py` 通过，未文档化键0。完整 audit 已越过此根因，停在 `check-battery-identity.py` A5 缺真实菜单路由审计产物，见外部证据目录 `audit-second.log`。

## Deviations from Assessment

无。独立桥接降级开关登记 `fa26c8366` 不属于本根因；后续实际 router Setup 仍受生产编译阻断，未造空目录绕过 A5。

## Follow-ups

真实路由能够编译后，由主控运行 `make audit-rbac-surface` 生成真实审计，再验完整 audit。未推送或发布。
