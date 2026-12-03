# Bug Verification: 平台代理开关环境覆盖

- **Slug**: lead-workbench-release-proxy-env-20261203
- **Tested**: 2026-12-03
- **Assessment**: ./assessment.md
- **Fix**: ./fix.md
- **Result**: partial

## Summary

该未登记键根因已由环境覆盖门实测消除。完整 audit 仍受真实菜单路由审计缺产物阻断，发布依赖整体保持 partial。

## Checks Performed

| Check | Command / Action | Result | Notes |
|-------|------------------|--------|-------|
| 原覆盖门复现 | `python3 scripts/check-env-coverage.py` | pass | 红0、未文档化0、基线陈旧0 |
| 安全键与读点覆盖 | `python3 scripts/check-env-example-coverage.py` | pass | 必查5键全部在样例，Getenv读点无新漂移 |
| 改动边界 | `2172f4b9a` 差异审核 | pass | 仅默认关闭值登记，无真实环境或生产逻辑修改 |
| 完整 audit | `make audit` | fail | 环境覆盖已通过，后续 A5 缺真实 MenuRouteAudit；见外部 `audit-second.log` |
| 菜单路由导出 | `make audit-rbac-surface` | not-run | 当前router依赖仍不可编译，未造审计产物 |

## Output Excerpts

`check-env-coverage.py`：`红 0（未文档化 0 · 基线陈旧 0）`。

`check-env-example-coverage.py`：`OK（必查键 5 全在 example；Getenv 读点棘轮无新漂移）`。

## Residual Risks

没有重新验证代理协议行为，因为本根因只登记既有读取键。覆盖门通过不能据此声称整体发布门通过。

## Recommendation

接收独立环境登记提交；主控恢复真实路由编译后补审计产物与完整 audit，再判发布依赖整体验收。
