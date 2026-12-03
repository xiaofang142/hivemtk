# Bug Fix: ChannelBus 出站清单遗漏 commit

- **Slug**: channelbus-outbox-inventory
- **Fixed**: 2026-12-03
- **Assessment**: [assessment.md](assessment.md)
- **Status**: applied

`user-server/tests/e2e/routes_user.tsv` 在领取与 ACK 之间登记 `POST /api/channelbus/outbox/commit`。`TestE2EInventoryMatchesLiveRoutes` 增加三条出站路由的成员断言，保留原有的已注册校验、去重和总量下界。

补表前的新断言只报缺少 `POST /api/channelbus/outbox/commit`。补表后完整路由包、出站 HTTP 契约、合成客户端集成和 Go 构建通过。业务路由未修改。
