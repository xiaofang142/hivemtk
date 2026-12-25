# 渠道分组整改：品牌账号表收敛与残留清理记录

- 日期：2026-12-25
- 分支：`feat/channel-group-brand-accounts-cleanup`
- 基线：`feat/channel-group-architecture@c1d12034e`
- 工作树：`/Users/xiaofang/worktrees/hivemtk-channel-group-agent-accounts`

## 已完成

1. 新增通用适配器账号模型 `model.AdapterAccount`（表 `adapter_accounts`，复合主键 `(group_code, id)`），覆盖账号凭据、webhook、轮询锁、同步游标、运行态健康/配额等字段；协议配置集中存入 `config jsonb`，通用状态与配额列保留为数据库列。
2. 新增通用仓储 `repository.AdapterAccountRepository` 与通用健康度仓储 `repository.AdapterAccountHealthRepository`，替换原十二张品牌账号仓储和健康度仓库。
3. 新增破坏性幂等迁移 `v3.212.0`（`AdapterAccountsMigration`），注册到 `initial_schema.go`：
   - 将 `wecom_accounts`、`feishu_accounts`、`telegram_accounts`、`whatsapp_cloud_accounts`、`dingtalk_app_accounts`、`qq_accounts`、`wechat_accounts`、`slack_accounts`、`onebot_accounts`、`wecombot_accounts`、`wecom_cs_accounts`、`custom_accounts` 全量回填到 `adapter_accounts`，保留原 ID 与所有旧列 JSON 数据，逐列处理旧类型/空值/兼容别名（`open_kf_id`、`cursor_updated`、公众号/钉钉 `agent_id`、公众号字符串状态）。
   - 将 `wecom_account_health` 回填到 `adapter_account_health`（`Platform` 收敛为 `group_code`），重置序列。
   - 回填完成后删除旧表，重复执行幂等；创建公众号 `(tenant_id, app_id)` 表达唯一索引。
   - 新增迁移测试覆盖数据保留、字段映射、旧表删除、幂等、nil 入参。
4. 平台映射 `platform_channel_accounts`、租户解析、webhook 旧入口、账号总览、主动触达、通知发送方选项、健康度、轮询锁、凭证读取全部切换到 `adapter_accounts` / `adapter_account_health`，旧回调路径与载荷兼容保留。
5. 群控表清理：`TelegramGroupGate`/`TelegramGroupMember` 泛化为 `GroupGatePolicy`/`GroupGateMember`（表 `group_gate_policies`/`group_gate_members`），新增幂等迁移 `v3.213.0` 回填并删除 `telegram_group_gates`/`telegram_group_members`，同步更新通知域与测试。
6. 卡片残留清理：删除 `model.Card` 类型别名（`DouyinCard`/`KuaishouCard`/`XiaohongshuCard`/`XianyuCard`/`TikTokCard` 及活动别名）并全仓替换为 `Card`/`CardActivity`；删除 `service/cards_compat.go` 服务兼容别名层，路由与测试改用 `service/cards` 包。
7. 移除已无调用的 `repository.FeishuMessageRepository` 占位与 `pkg/db/wecomcs_columns.go` 旧表列修复逻辑。
8. 前端保留旧账号接口响应字段：微信公众号列表恢复原 `status` 字符串与既有字段形状，不暴露通用模型扩展字段。

## 残留说明

- `model.AdapterAccount` 的 `config` JSONB 仍以协议适配器内部字段名保存凭据与协议配置（例如 `corp_id`、`bot_token` 等），以保持旧入口与回调兼容；数据库表名/列名已无品牌命名。
- 卡片平台专用服务/DTO 文件名及类型名（`DouyinCardService`、`*CardRequest` 等）仍保留在 `service/cards` 与 `dto` 内，属于旧卡片接口的适配实现；模型别名与服务兼容别名已删除。
- 历史迁移文件仍保留旧表名以支持从旧版本升级的迁移链；`v3.212.0` / `v3.213.0` 之后新库不再创建旧表。
- 未触碰 `channels` 主数据目录域（`model/channel.go`、`repository/channel.go`、`service/channel_master.go` 等）。

## 验证命令与结果（测试库 8217 / user_db_test，独立 GOCACHE）

- `go build -p 1 ./...`：PASS
- `go vet ./...`：PASS
- `go test -p 1 -count=1 -timeout 30m ./internal/service`：PASS（711.394s）
- `go test -p 1 -count=1 -timeout 30m ./internal/model ./internal/repository ./internal/controller ./internal/router ./internal/app ./internal/migration/migrations ./internal/pkg/db ./internal/bridge ./internal/channelgw ./internal/monitor ./internal/capregistry ./internal/channelcaps ./internal/pkg/tenant ./internal/service/cards ./internal/aiagent/agent/tooluse ./internal/integration ./cmd/seed ./internal/reach/card/template ./internal/pkg/cron ./internal/health ./cmd/api`：全部 PASS
  - 含 `internal/migration/migrations` 全链路 `TestFullMigrationChainUpThenRollback`、`v3.212.0`、`v3.213.0` 迁移测试
- 前端：`npm run build` PASS；`npm test` 首次 3182/3183 通过，1 项 `tests/unit/xcrm_search.test.js` 失败为偶发（单文件复跑 12/12 PASS）；前端未改动。
