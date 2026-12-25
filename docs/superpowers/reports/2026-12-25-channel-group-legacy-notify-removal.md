# 渠道分组整改：员工通知旧品牌身份与发送绑定兼容清理记录

- 日期：2026-12-25
- 分支：`fix/remove-legacy-notify-fields`
- 基线：`0d871cb1d`（`feat/channel-group-architecture`）
- 工作树：`/Users/xiaofang/worktrees/hivemtk-channel-group-agent-notify-legacy`
- 代码提交：`b8a3c5034`（`refactor(notify): 移除员工通知旧品牌身份与发送绑定兼容字段`）

## 改动摘要

1. 模型层移除旧品牌列字段，仅保留通用 JSONB 存储：
   - `model/system_user.go` 删除 `WeComUserID` / `FeishuOpenID` / `TelegramChatID`，保留 `NotifyIdentities`（`notify_identities` jsonb）。
   - `model/employee_notify.go` 删除 `WeComSenderID` / `FeishuSenderID` / `TelegramSenderID`，保留 `SenderBindings`（`sender_bindings` jsonb）。
   - `model/notification_identity.go` 删除全部旧品牌字段回退/镜像 helper，`SystemUserNotifyIdentities` / `SystemUserNotifyIdentity` / `SetSystemUserNotifyIdentity` / `EmployeeNotifySenderBindings` / `EmployeeNotifySenderBinding` / `SetEmployeeNotifySenderBinding` 只读写通用 JSONB。
2. 服务与接口层移除旧字段兼容：
   - `service/employee_notify.go` 移除 `UpdateEmployeeNotifySettingsRequest` 中 `wecom_user_id` / `feishu_open_id` / `telegram_chat_id` / `wecom_sender_id` / `feishu_sender_id` / `telegram_sender_id`，以及 `UpdateTenantNotifySettingsRequest` 的旧品牌 `wecom` / `feishu` / `telegram` 顶层字段；通用 `notify_identities` / `sender_bindings` 保留。
   - `service/system_user.go` 创建/更新请求移除旧响应/请求品牌身份字段；`service/system_user_notify_identity.go` 仅接收通用 `notify_identities`。
   - `controller/employee_notify.go` 移除 `wecom_sender_id` / `feishu_sender_id` / `telegram_sender_id` query 解析，保留通用 `sender_bindings` JSON 参数；错误文案保持通用，不回显底层 `err.Error()`。
   - `repository/employee_notify.go` upsert 更新列移除三个旧 sender 列，保留 `sender_bindings` 与租户隔离、发送绑定清理逻辑。
   - 供应链及 ACL 通知身份读取（`repository/supply_chain_owner_notify.go`、`repository/supply_chain_account_group.go`、`router/supply_chain_source_acl.go`）全部改为 `model.SystemUserNotifyIdentity` 读取通用身份。
3. 新增破坏性幂等迁移 `v3.220.0`（`LegacyNotifyFieldsDropMigration`），注册到 `initial_schema.go`：
   - nil 迁移 / nil DB / nil context fail-closed。
   - 在 DROP 前确保 JSONB 目标列存在，并按 `v3.209.0` 口径把 `system_users.wecom_user_id` / `feishu_open_id` / `telegram_chat_id`、`employee_notify_preferences.wecom_sender_id` / `feishu_sender_id` / `telegram_sender_id` 中尚未存在于 JSONB 的值补回（已有 key 不覆盖），随后 `DROP COLUMN IF EXISTS`。
   - 缺表/缺列幂等；清理 `channel_migration_audits` 中相关历史迁移审计行；重复执行幂等。
   - 历史迁移 `v3.209.0` 保留且可用于旧库升级链；`v3.160.0` 增加旧列存在性守卫，避免新库（模型已无旧列）升级链因 UPDATE 缺列中断，旧库行为不变。
4. 测试与前端核对：
   - 更新 model/service/controller/repository/router/migration 测试，移除旧字段构造与断言，改为验证通用 `notify_identities` / `sender_bindings` 正常持久化与清理。
   - 明确断言旧字段不再返回、不再被接受：controller 旧 query 参数被忽略、旧请求字段被忽略；system_user 管理接口旧品牌请求字段被忽略；DTO 反射与 JSON 反序列化断言无旧品牌字段；model 断言不存在旧字段声明。
   - 迁移测试覆盖旧列数据补回、已有 JSONB key 不覆盖、缺列幂等、缺表幂等、二次执行幂等、nil fail-closed、DROP 后列不存在、相关审计行清理与注册元数据；`v3.160.0` / `v3.209.0` 历史迁移测试改为显式构造旧列模拟旧库。
   - 前端 `user-web/src` 当前无员工/线索通知旧品牌字段调用，仅保留客户导入域的 `telegram_chat_id` 客户身份字段，与本次清理无关。

## 验证结果

测试库环境：`POSTGRES_TEST_USER=admin`、`POSTGRES_TEST_PORT=8217`、`POSTGRES_TEST_DBNAME=user_db_test`（密码从 `docker inspect mtk-postgres-test` 读取，未打印）；独立 GOCACHE。

- `gofmt -l internal cmd`：无输出（格式通过）
- `go build -p 1 ./...`：PASS
- `go test -p 1 -run '^$' -overlay=... ./internal/model ./internal/controller ./internal/repository ./internal/router ./internal/service ./internal/migration/migrations`：PASS（受影响包测试编译；service 包使用 overlay 处理禁止修改文件，见下节）
- `go test -p 1 -run '^$' -overlay=... ./...`：PASS（全仓测试编译通过）
- `go test -p 1 -count=1 -timeout 15m ./internal/migration/migrations`：PASS（168.381s，含全链路 `TestFullMigrationChainUpThenRollback`、`v3.220.0`、`v3.209.0`、`v3.160.0` 用例）
- `go test -p 1 -count=1 -timeout 15m ./internal/model ./internal/controller`：PASS（1.000s / 135.382s）
- `go test -p 1 -count=1 -timeout 20m ./internal/repository -run 'Test(ClearSenderReferences|SupplyChain(AccountGroup|AgentScopeSync|ConfigRepository|NotificationDetailRepository|NotificationPublication))'`：PASS（142.671s）
- `go test -p 1 -count=1 -timeout 20m ./internal/router -run 'TestSupplyChainACLRoutes'`：PASS（84.328s）
- `go test -p 1 -count=1 -timeout 15m -tags integration ./internal/router -run 'TestSystemUserAdminFormPersistence'`：PASS（4.135s）
- `go test -p 1 -count=1 -timeout 15m -overlay=... ./internal/service -run 'Test(EmployeeNotify|Notification|SystemUser|LeadNotifyRouteReadiness|TenantNotify|UpdateUserSettings)'`：PASS（59.845s）
- `go test -p 1 -count=1 -timeout 30m -overlay=... ./internal/service -run 'Test(GetIdentityOptions|GetSelfIdentityOptions|LeadNotifyDurable|SCAcceptance|SupplyChainProductionChannelTransport|SupplyChainProductionNotificationVisibilityAuthorizer|SupplyChainProductionAdapters)'`：PASS（85.156s）
- `go test -p 1 -count=1 -timeout 30m -overlay=... ./internal/service -run 'Test(SupplyChainOutboxDispatcher|SupplyChainMatchProductionAccessAuthorizer)'`：PASS（191.717s）
- `go test -p 1 -count=1 -timeout 15m -overlay=... ./internal/service -run '^TestLeadNotifyDurableExternalCluePathUsesSameOutbox$'`：PASS（0.885s）
- `go vet -p 1 -overlay=... ./internal/model ./internal/controller ./internal/repository ./internal/router ./internal/service ./internal/migration/migrations`：PASS
- `bash scripts/check-architecture.sh`：PASS
- `python3 scripts/check-error-leak.py user-server`：PASS（新增 0）
- `bash user-server/scripts/check-gorm-only.sh`：PASS（业务包 0 处）

## 遗留与合并提示

1. 并行任务禁止修改文件 `user-server/internal/service/channel_group_ingress_test.go` 仍有两处旧字段构造（第 165 行 `SystemUser{WeComUserID/FeishuOpenID/TelegramChatID}`、第 184 行 `EmployeeNotifyPreference{WeComSenderID/FeishuSenderID/TelegramSenderID}`）。本任务遵守限制未改该文件，因此本分支单独编译 `internal/service` 测试会因该文件失败；验证时使用 `-overlay` 指向仓库外临时补丁副本（改为 `NotifyIdentities: model.JSONMap{...}` / `SenderBindings: model.JSONUintMap{...}`），仓库内文件保持未动。集成协调方合并 `p1-group`（其工作树已修改该文件）时需一并合入这两处字段替换（或在该文件归属任务中完成）。
2. `user-server/internal/service/lead_route_delivery_policy_test.go` 与并行 `p0` 任务有重叠：`p0` 修复了 `AdapterAccount.GroupCode` 及路由分组断言，并把该文件合入主工作树 `3258c6d27`；该文件在合并后仍保留四处对旧列 `feishu_open_id` / `wecom_user_id` 的直接 Update。本分支基于 `0d871cb1d` 已将四处改为合并写 `notify_identities` JSONB（`updateLeadRouteUserNotifyIdentity`），合并时请保留主干 `p0` 的 GroupCode/路由断言，同时采纳本分支的 JSONB 身份更新 helper；本分支单独以 `-tags integration` 运行该文件会因缺少 `p0` 生产侧路由修复而失败（与本次通知旧字段清理无关）。
3. `user-server/internal/migration/migrations/initial_schema.go` 仅在注册表末尾追加了 `v3.220.0`；若并行任务也修改该注册表（新增 `v3.214`–`v3.219`），按版本顺序并列保留即可，无需改动其他迁移文件。
4. 未变更任何禁止修改文件；未 push。
