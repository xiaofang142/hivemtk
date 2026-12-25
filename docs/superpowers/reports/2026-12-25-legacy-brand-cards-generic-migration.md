# 渠道分组整改：旧品牌卡片表收敛为通用卡片模型

- 日期：2026-12-25
- 基线：`feat/channel-group-architecture@eb4b36d15`
- 分支：`feat/legacy-remaining-tables`
- 工作树：`/Users/xiaofang/worktrees/hivemtk-legacy-remaining-wt`

## 本轮已完成

1. 新增 `model.Card` 与 `model.CardActivity`（表 `cards` / `card_activities`）：
   - 以 `(platform, id)` 为复合主键，按平台保留旧表主键，旧公开分享/埋点路径中的卡片 ID 语义不变。
   - `BeforeCreate` 校验平台并在平台内以事务级咨询锁分配下一个 ID，跨租户计数使用系统作用域。
   - 旧品牌类型名保留为类型别名，服务层/DTO/控制器调用面不变；原独立品牌模型文件与表名映射已删除。
2. 新增并注册迁移 `v3.209.0`（`LegacyBrandCardTablesMigration`）：
   - 创建/确保 `cards`、`card_activities`。
   - 逐表复制 `douyin_*`、`kuaishou_*`、`xiaohongshu_*`、`xianyu_*`、`tiktok_*` 卡片与活动数据：`action -> activity_type`、`ip -> ip_address`、TikTok 字符串 `user_id -> external_user_id`，缺失列按默认值补齐。
   - 复制完成后删除 10 张旧品牌卡片/活动表；重复执行幂等。
3. 仓储与读侧改造：
   - 五个卡片仓储与统计仓储全部按 `platform` 过滤并写入平台标识；活动写入补齐平台。
   - `IntegrationReachAdapter.cardTemplateByID` 统一读 `cards` 并按平台过滤；`system_stats` 卡片总数改读 `cards`。
   - `PublicPlatformIDTenant` 中间件按 `platform + id` 反查租户；`/share/{douyin,kuaishou,xiaohongshu,xianyu}/:id` 与 `/api/xianyu/:id/*` 公开路由保持可访问。
   - 种子数据清理/写入 `cards` 并按平台隔离。
4. 测试与夹具：
   - 新增 `v3_209_0_legacy_brand_card_tables_migration_test.go`（迁移复制字段、旧表删除、幂等、nil fail-closed、注册元数据）与 `model/card_test.go`。
   - 卡片相关 model/repository/service/controller/app/seed 测试夹具改为显式平台并适配通用表；既有旧模型 TableName 测试随旧模型删除。
   - 修正 `TestSendCard_DeliversCardShortLinkToBridgeOutbox` 测试账号隔离，避免多平台共用同组 `message_hub` 行造成误判。

## 本轮未完成项与评估

### 1. 旧 `channels` 品牌目录链路

- 仍保留 `channels` 表、`model.Channel`、`repository.ChannelRepository`、`ChannelMasterService`、`ChannelService`、`ChannelCatalogService`、`ChannelResolver` 旧渠道主数据读取与 `/api/channels*` 路由。
- 原因：141 个测试文件仍引用 `model.Channel`，47 个测试文件依赖渠道主数据服务/仓储；前端渠道页、`/api/channels/catalog`、租户开关与账号路径仍依赖该链路。`channel_accounts.channel_id` 列为兼容历史数据在旧代码中仍有读取。完整删除需先以 `channel_groups` + `group_code` 重写渠道主数据服务、账号解析兼容口和全部测试夹具，风险高，本轮未做机械替换。
- 当前旧 `/api/channels*` 路径保持可达，未引入 404。

### 2. 旧品牌账号表与模型

- 仍保留 `wecom_accounts`、`feishu_accounts`、`telegram_accounts`、`whatsapp_cloud_accounts`、`dingtalk_app_accounts`、`qq_accounts`、`wechat_accounts`、`slack_accounts`、`onebot_accounts`、`wecombot_accounts`、`wecom_cs_accounts`、`custom_accounts` 及对应模型。
- 原因：这些表被平台映射（`platform_channel_account.go`）、凭据映射、webhook/出站/轮询/健康检查、`channel_overview`、主动触达与种子数据直接读写；其中部分读取位于受保护通知文件链路（`notification_channel_registry.go` / `employee_notify.go` 未改动）。现有 `channel_accounts` + `system_config_kv` 凭据 KV 可作为基础，但尚未完成通用适配器账号/凭据表落地、存量回填与全链路切换，因此未提前删除旧表。
- 旧账号入口与旧回调路径保持原样可达。

### 3. 卡片兼容面

- 旧品牌卡片物理表与独立 GORM 模型已删除；保留 `DouyinCard` 等类型别名作为服务接口/DTO 兼容层。若要继续删除旧类型名，需要同步改造 `service/cards` 接口、控制器 DTO 转换、`seed` 与约 30 个测试文件，属于下一批类型层清理。
- 历史迁移 `unmultitenant_migration.go` / `v3_80_0_file_url_sign_migration.go` 中的旧表名清单保留为历史版本语义（前者失败忽略、后者按表存在性跳过）；全迁移链已验证通过。

### 4. 通知域与群管控表

- 未触碰受保护文件 `internal/service/notification_channel_registry.go`、`internal/service/employee_notify.go`。
- `telegram_group_gates`、`telegram_group_members` 及受保护通知链路依赖保留，待通知分支合入后统一处理。

## 验证

- `go build ./...` 通过。
- `go vet ./...` 通过。
- `go test ./internal/model -run Card`
- `go test ./internal/repository -run 'Card|Xianyu|Xiaohongshu|Kuaishou|Douyin|Tiktok'`
- `go test ./internal/service/cards`
- `go test ./internal/controller -run 'Card|Xianyu|Xiaohongshu|Kuaishou|Douyin|Tiktok'`
- `go test ./internal/app -run 'ReachCard|SendCard|Card'`
- `go test ./internal/integration`
- `go test ./internal/middleware`
- `go test ./internal/router`
- `go test ./internal/pkg/db`
- `go test ./internal/migration/migrations`（含 `TestFullMigrationChainUpThenRollback`、`TestRegisterMigrations_NoDuplicateVersions`、v3.208.0 与 v3.209.0 迁移用例）
- 既有基线遗留失败：`internal/app` 的 `TestListAccounts_BridgeChannelJudgesOnlineByLastSyncNotStickyColumn` 在基线 `eb4b36d15` 同样失败（`ListAccounts("douyin")` 混入 `kuaishou` 账号，属旧渠道账号清单口径遗留），本轮未改动该链路。
