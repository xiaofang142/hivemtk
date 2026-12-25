# 渠道分组架构整改最终交付记录

- 日期：2026-12-25
- 分支：`feat/channel-group-architecture`
- 工作树：`/Users/xiaofang/worktrees/hivemtk-channel-group-wt`
- 代码收口提交：`9f7df0871`（随后仅追加本交付记录）

## 已完成合并

| 提交 | 内容 |
| --- | --- |
| `64ed8ee33` | 合并 `feat/channel-group-brand-accounts-cleanup`：12 张品牌账号表收敛为 `adapter_accounts` / `adapter_account_health`，迁移 `v3.212.0`；Telegram 群控表收敛为 `group_gate_policies` / `group_gate_members`，迁移 `v3.213.0`；移除卡片旧模型别名与 `service/cards_compat.go` |
| `7d2c92914` | 合并 `feat/channel-group-remove-channels`：移除 `model.Channel`、旧渠道目录仓储/服务/控制器/解析器，迁移 `v3.211.0` 删除 `channels` 表、`channel_accounts.channel_id` 与序列并迁移启停状态，旧 `/api/channels*` 保留兼容响应 |
| `9f7df0871` | 收敛合并残留：移除 `module_tables.go` 的 `channels` 表登记与过期 `migrate.go` 注释；模型工具函数改为包级函数；删除无调用仓储访问器；模型 advisory lock 改为 GORM API；修复控制器错误回显并清理错误回显陈旧基线 |
| `82d4b742f` | 合并 `feat/legacy-remaining-tables`：卡片模型收敛为 `Card` / `CardActivity`，迁移 `v3.210.0` 回填并删除 10 张旧品牌卡片表 |
| `f1b2f8476` | 合并 `feat/channel-group-notify-generic`：通知身份与发送绑定改为分组能力配置驱动，迁移 `v3.209.0`，保留旧通知字段边界兼容 |
| `eb4b36d15` | 合并前端残余品牌清理与旧品牌表删除 `v3.208.0` |
| `c1d12034e` | 修复桥接账号清单测试按分组隔离验证 |

## 兼容边界保留

- 旧回调路径、旧 `/api/channelbus*`、旧 `/api/channels*`、旧 `/api/whatsapp/*`、旧 `/api/community/*`、旧 `/api/wecom*` 入口保持可达，不返回 404。
- `adapter_accounts.config` JSONB 保留协议字段名（如 `corp_id`、`bot_token`）以兼容旧入口与协议载荷；数据库表名/列名已通用化。
- `service/cards` 与 DTO 中平台专用适配类型名保留用于旧卡片接口；模型别名与服务兼容别名层已删除。
- 历史迁移文件保留旧表名以支持旧版本升级路径；`v3.208.0`–`v3.213.0` 之后不再创建旧品牌表。

## 最终验证

测试库环境：`POSTGRES_TEST_USER=admin`、`POSTGRES_TEST_PORT=8217`、`POSTGRES_TEST_DBNAME=user_db_test`（密码从 `docker inspect mtk-postgres-test` 环境读取，不打印）；独立 GOCACHE。

- `go build ./...`：通过
- `go vet ./...`：通过
- `go test -run '^$' ./...`：全仓测试编译通过
- `go test -p 1 -count=1 ./internal/migration/migrations`：通过（43.317s，含全链路迁移、`v3.208.0`–`v3.213.0` 迁移用例）
- `go test -p 1 -count=1 ./internal/model`：通过
- `go test -p 1 -count=1 ./internal/repository ./internal/controller ./internal/router ./internal/app ./internal/bridge ./internal/channelgw ./internal/channelcaps ./internal/pkg/db ./internal/service/cards ./internal/integration ./internal/monitor ./internal/capregistry ./internal/pkg/tenant ./internal/health ./cmd/seed ./cmd/api`：全部通过
- `go test -p 1 -count=1 -timeout 30m ./internal/service`：最终 HEAD 通过（692.643s；合并后上一版同包全量亦通过 894.210s）
- 前端：`npm test -- --run` 300 文件 / 3183 用例全部通过；`npm run i18n:check` 通过；`npm run build` 通过
- 静态门禁：
  - `bash scripts/check-architecture.sh`：通过
  - `python3 scripts/check-error-leak.py user-server`：通过，新增 0
  - `bash user-server/scripts/check-gorm-only.sh`：通过（业务包 0 处）
- 已清理全部已合并子任务 worktree 与分支，仅保留主整改工作树及他人未合并工作树；主工作树提交后 clean。

## 未解决项

- 无本整改范围内未处理功能缺陷或遗留品牌模型/表；上述兼容边界均为旧入口/旧协议迁移期所需保留。
