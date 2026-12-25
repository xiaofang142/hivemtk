# 渠道分组整改：移除旧 channels 品牌目录链路

- 日期：2026-12-25
- 基线：`feat/channel-group-architecture@c1d12034e`
- 分支：`feat/channel-group-remove-channels`
- 工作树：`/Users/xiaofang/worktrees/hivemtk-channel-group-agent-channels`

## 本轮完成

1. 删除旧渠道目录主数据链路：
   - 删除 `model.Channel`、`repository.ChannelRepository`、`repository.ChannelPresetStateRepository`、`service.ChannelMasterService`、`service.ChannelService`、`service.ChannelCatalogService`、`service.ChannelResolver`、`service.ChannelStatusService/ChannelStatusReader`、`controller.ChannelController`。
   - 新增 `service.ChannelAccountResolver`、`service.ChannelDirectoryService`，`ChannelGroupService` 承接分组目录、租户启停状态与旧 `channel_id -> channel_groups.id` 兼容解析。
   - `channel_groups` + `group_code` 成为账号归属与展示来源；`ChannelGroupStateRepository` 复用 `system_config_kv` 保存租户级分组启停状态（键前缀 `channel_group_enabled:`）。
   - `ChannelAccountRepository` 移除旧 `channel_id` 读写路径，改为 `DeleteByGroup` / `SetIdentifyCodeByGroup`；账号列表过滤只使用 `GroupCode`。
   - 渠道目录 `/api/channels/catalog` 变为分组目录 + 分组下账号，返回 `group_code` 并保留 `channel_id = channel_groups.id` 兼容展示。

2. 保留旧入口可达：
   - `/api/channels`、`/api/channels/options`、`/api/channels/:id` 由 `ChannelCompatController` 返回分组兼容数据（`ChannelOption` 形态）。
   - `/api/channels/catalog`、`/api/channels/:id/tenant-enabled`、`/api/channels/edition`、`/api/channels/overview`、`/api/channels/customer/:customer_id` 保持可达。
   - 旧 `POST/PUT/DELETE /api/channels*` 返回 200 通用兼容响应，不再创建旧品牌渠道行。
   - `/api/channel-accounts`、`/api/channel-groups`、`/api/identify-codes` 及旧 `channel_id` 查询/请求字段保持兼容。

3. 迁移 `v3.211.0`（`DropChannelsTableMigration`）：
   - 已注册到 `initial_schema.go`；幂等、nil 入参 fail-closed、Down 为 no-op。
   - 回填 `channel_accounts.group_code`：优先按残余 `channel_id -> channels.code` 映射到分组编码，无映射/缺失置 `custom`，并归一已知旧别名（不覆盖表驱动自定义分组编码）。
   - 迁移 `channel_preset:<legacy>` 租户状态到 `channel_group_enabled:<group>`（多旧码归并同组按启用 OR 聚合，不覆盖已有新键），随后清除旧键。
   - 删除 `channel_accounts.channel_id` 旧列（若存在）、清理相关迁移审计行、`DROP TABLE channels CASCADE` 及遗留序列。
   - 历史迁移 `v3.164.0` / `v3.196.0` 移除对 `model.Channel` 的依赖并加缺表守卫，保证全新库全链路可执行。

4. 测试与夹具：
   - 受影响 service/repository/controller/router/bridge/app/channelgw/migration 测试全部迁移到 `model.ChannelGroup` / `group_code` 夹具。
   - 新增 `v3.211.0` 迁移测试，覆盖注册元数据、nil fail-closed、旧列/旧表迁移与删除、租户状态迁移、幂等重跑。
   - 清理 `channel_master_delete_test.go` 等旧链路专属用例，并重写分组服务/目录/解析器/状态闸门覆盖。

## 验证

- `go build ./...` 通过。
- `go vet ./internal/service ./internal/controller ./internal/router ./internal/repository ./internal/bridge ./internal/migration/migrations ./internal/app ./internal/channelgw ./internal/channelcaps ./internal/pkg/db` 通过。
- `go test -run '^$' ./...` 全包测试编译通过。
- `go test ./internal/service` 全量通过（771.0s）。
- `go test ./internal/repository` 全量通过（141.8s）。
- `go test ./internal/controller ./internal/router ./internal/bridge ./internal/app ./internal/channelgw ./internal/channelcaps` 全量通过（controller 82.8s / router 36.8s / bridge 7.0s / app 12.0s / channelgw 6.0s / channelcaps 0.01s）。
- `go test ./internal/migration/migrations ./internal/migration ./internal/pkg/db ./internal/model` 通过（migrations 46.0s，含 `TestFullMigrationChainUpThenRollback` 与 v3.211.0 用例）。
- 前端未改动；`user-web` `npm run build` 通过（buildId `c1d12034e-1798169557353`）。
- 迁移 static 门：`user-server/scripts/check-gorm-only.sh` 旧渠道 raw 用法已消除；剩余 2 处 `internal/model/card.go` 为基线已有。

## 剩余项 / 基线遗留

- `scripts/check-architecture.sh` 的 AUD-05 错误为基线既有（`employee_notify.go` 原始错误回显与已删除 controller 的陈旧 baseline 条目），在基线 c1d12034e 同样失败；本轮未新增该错误，且已消除原有 `fixedAccountGroupService` 命名告警。
- `user-server/scripts/check-gorm-only.sh` 仍报基线已有的 `internal/model/card.go` 2 处 advisory lock `.Exec`；本轮已删除旧 `repository/channel.go` 的 `.Raw` 一处。
