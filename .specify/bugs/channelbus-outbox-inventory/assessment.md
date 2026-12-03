# Bug Assessment: ChannelBus 出站清单遗漏 commit

- **Slug**: channelbus-outbox-inventory
- **Created**: 2026-12-03
- **Source**: 五仓审计 X07
- **Verdict**: valid
- **Severity**: medium

## Symptom

已注册的 `POST /api/channelbus/outbox/commit` 不在用户端 E2E 路由清单中。删除领取、发送许可或确认路由中的任意一项，应使清单校验失败。

## Reproduction

以 `86881a0e2` 为基线，比较 `internal/router/router.go` 的 ChannelBus 注册与 `tests/e2e/routes_user.tsv`。在现有 `TestE2EInventoryMatchesLiveRoutes` 增加三条出站路由的清单成员断言，保留现有 TSV，运行该测试。

## Root Cause

`user-server/internal/router/route_surface_consistency_test.go` 只校验清单行对应真实路由、防重复和覆盖总量下界。单条关键路由遗漏不必然触发总量下界。

## Proposed Remediation

- `user-server/internal/router/route_surface_consistency_test.go` 校验领取、发送许可和确认均在清单内。
- `user-server/tests/e2e/routes_user.tsv` 增加 commit，使用既有 `user` 标签和 `POST` 方法。
- 定向运行路由、出站及 ChannelBus 契约测试；合入主分支后复跑。

## Risks & Considerations

范围为测试清单；许可的真实业务状态转换由现有隔离测试验证。未覆盖生产部署或真实客户端送达。
