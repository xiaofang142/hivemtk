# 渠道分组整改：平台应用凭据配置 UI 与统一 adapter_accounts API

- 日期：2026-12-25
- 分支：`feat/channel-group-adapter-ui`
- 工作树：`/Users/xiaofang/worktrees/hivemtk-channel-group-agent-adapter-ui`
- 基线：`feat/channel-group-architecture@0d871cb1d`
- 提交：
  - `72b113311` `feat(channel): 新增统一平台应用凭据 API 与测试`
  - `a2ffa1489` `feat(user-web): 新增平台应用凭据配置页并接入统一 API`
  - 本报告随最终 docs 提交追加

## 改动范围

### 后端：统一平台应用凭据 API

新增 `user-server/internal/service/adapter_account.go`、`user-server/internal/controller/adapter_account.go`，路由挂在 `setupChannelRoutes` 的租户管理员组（`AdminAuthMiddleware`，与旧品牌账号 API 的管理员口径一致），统一读写 `adapter_accounts`，覆盖 `feishu`、`wecom`、`wecomcs`、`telegram` 四个分组。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/adapter-accounts` | 列表，支持 `group_code`、`keyword`、`status`、`page`、`page_size` |
| POST | `/api/adapter-accounts` | 创建，body 按 `group_code` 提交对应协议字段 |
| GET | `/api/adapter-accounts/{group_code}/{id}` | 详情 |
| PUT | `/api/adapter-accounts/{group_code}/{id}` | 更新，凭据留空或提交当前掩码表示保持不变 |
| DELETE | `/api/adapter-accounts/{group_code}/{id}` | 删除并停用关联渠道账号、清理平台映射与通知引用 |
| PUT | `/api/adapter-accounts/{group_code}/{id}/status` | 启停（`status` 仅允许 0/1） |
| GET | `/api/adapter-accounts/{group_code}/{id}/status` | 状态视图 |
| POST | `/api/adapter-accounts/{group_code}/{id}/test-send` | 按分组测试发送（飞书/企微/Telegram） |
| POST | `/api/adapter-accounts/{group_code}/{id}/refresh-token` | 按分组刷新令牌（飞书/企微） |
| POST | `/api/adapter-accounts/{group_code}/{id}/register-webhook` | Telegram Webhook 注册 |

关键实现与兼容边界：

- 复用现有 `FeishuService` / `FeishuIntegrationService`、`WeComService`、`WeComCSAccountService`、`TelegramService`、`PlatformAccountLinker` 的校验与副作用，不改变旧品牌接口响应形状：
  - 飞书创建校验 `app_id` / `app_secret`，创建后调用 `PlatformAccountLinker.LinkOnCreate` 生成关联 `channel_accounts` 与 `platform_channel_accounts`，删除时停用渠道账号并清理映射/通知引用。
  - 企微校验 `corp_id`、`agent_id`、凭据、`callback_token`、`encoding_aes_key`、Webhook/智能体组合关系，并保留原 `validateWeComConfiguration` 与令牌失效逻辑；为统一 API 在 `CreateAccountRequest` 增补可选 `account_name` / `OwnerUserID`，不破坏旧请求缺省行为。
  - 企微客服复用外部账号校验、`(corp_id, open_kfid)` 去重与 `CreateLinked` 关联；`WeComCSAccountUpdate` 增补可选 `account_name`（旧接口字段为增量兼容）；统一 API 同时接受 `token`/`aes_key`（前端字段）与旧别名 `callback_token`/`encoding_aes_key`。
  - Telegram 校验 Bot Token、复用创建时的 getMe/webhook 推断/自动注册/polling 降级逻辑，租户上下文显式透传；`register-webhook` 校验 https 与本系统回调路径并补识别码，失败状态落库。
- 统一出参只返回 `*_masked` 凭据掩码（不返回 `app_secret`、`corp_secret`、`bot_token` 等明文字段），并在详情/列表返回关联 `channel_account_id`、`identify_code`、`callback_path`（Telegram 含带识别码的 `webhook_url`）。
- 所有查询与写入强制绑定 `tenantID` 上下文并双重校验行归属；跨租户读/改/删返回 404，无租户上下文返回 403。
- 旧路由 `/api/feishu/accounts*`、`/api/wecom/accounts*`、`/api/wecom/cs-accounts*`、`/api/telegram/accounts*` 原样保留且仍可用；旧品牌字段/协议与旧回调路径未删除。
- 控制器错误统一映射（400 配置无效/不支持分组或动作、403 租户不可用、404 不存在、409 冲突、502 上游渠道失败），未把 `err.Error()` 写入错误响应。

### 前端：平台应用凭据配置页

- 新增 `user-web/src/api/adapterAccount.js`：所有操作统一请求 `/api/adapter-accounts*`，不调用 `/api/feishu|wecom|wecomcs|telegram` 品牌接口。
- 新增 `user-web/src/views/channels/adapter-account-manage.vue`：
  - 列表按分组展示应用、平台标识、状态、Webhook/AI 开关、关联渠道账号 ID、识别码与回调复制。
  - 动态表单按 `group_code` 切换字段，字段名与后端对齐：飞书 `account_name/app_id/app_secret/verification_token/encrypt_key/webhook_enabled/ai_agent_enabled`；企微 `account_name/corp_id/corp_secret/agent_id/agent_secret/callback_token/encoding_aes_key/webhook_enabled/ai_agent_enabled`；企微客服 `account_name/corp_id/secret/open_kfid/token/aes_key/status/ai_agent_enabled`；Telegram `account_name/bot_token/bot_username/webhook_url/webhook_secret/webhook_enabled/ai_agent_enabled/status`。
  - 编辑先调用详情接口回填非凭据字段；凭据字段不回显明文，显示 `*_masked` 提示，留空不提交（保持原值），填写才提交新值。
  - 支持创建、编辑、删除、启停、测试发送弹窗、刷新令牌、Telegram 注册 Webhook、复制回调。
  - 页面说明平台应用凭据与渠道业务账号为两层，并提供跳转渠道账号页入口。
- 入口：
  - `src/router/modules/channels.js` 新增 `/channels/adapters`（`requiresAdmin: true`）。
  - `src/views/channels/index.vue` 在既有 4 个 tab 之外新增管理员可见「平台应用」tab（`grantPath: '/channels/accounts'`，沿用渠道菜单授权口径），既有 tab 路由与可见性逻辑保持不变。
  - `ChannelAccess.vue` 为 `feishu/wecom/wecomcs/telegram` 分组卡片增加「配置平台应用凭据」入口按钮。
  - `account-manage.vue` 为管理员显示「平台应用凭据」链接与分层提示。
  - `pageTours.ts` 新增 `/channels/adapters` 导览；`navigationGuide.en/zh.json` 补充对应九/双语兜底词条。
  - 新增 `adapterAccounts` i18n 命名空间（9 个 locale 文件：`ar/de/en/es/fr/ja/pt/ru/zh`），键集合完全对齐并在 `resources.json` 登记。
  - 菜单权限沿用既有 `channels` 容器与 `channelAccount` 菜单授权口径（`/channels/adapters` 与 `/channels/access` 一样作为渠道页管理员 tab，不新增后端菜单节点，保持既有渠道菜单三项结构不变）。
- 旧 URL 重定向表 `legacyRedirects.js` 未改动（仍指向 `/channels/accounts`），避免扩大旧兼容入口改动面。

### 测试

- 后端新增：
  - `user-server/internal/controller/adapter_account_test.go`：覆盖飞书完整生命周期（创建/列表/详情/更新/掩码与留空保留/启停/校验/删除关联清理/跨租户隔离）、企微校验与刷新令牌（mock HTTP）、企微客服 mock 外部校验/冲突/更新/删除/不支持动作、Telegram 种子数据生命周期/权限/无租户 403/参数校验/删除清理。
  - `user-server/internal/service/adapter_account_test.go`：覆盖 Telegram 创建自动填充与关联、Webhook 注册带识别码、留空/掩码保留、删除清理、跨租户与不支持分组/动作。
- 前端新增/更新：
  - `tests/unit/api_adapterAccount.test.js`：统一 API URL/参数/HTTP 方法，并静态断言客户端/页面不调用品牌 `/api/feishu|wecom|wecomcs|telegram` 接口。
  - `tests/unit/adapter_account_manage.test.js`：列表/筛选/动态字段/创建 payload/企微客服 `token/aes_key` 字段名/编辑回填与掩码提示/留空不提交/行操作/复制回调/加载失败。
  - 更新 `channels_module.test.js`（平台应用 tab 管理员可见、非管理员隐藏、深链渲染）、`channel_group_access.test.js`（分组卡片入口跳转）、`channel_semantics.test.js`（账号页管理员入口与分层提示）。

## 验证结果

测试库环境：`POSTGRES_TEST_USER=admin POSTGRES_TEST_PORT=8217 POSTGRES_TEST_DBNAME=user_db_test`（密码从 `docker inspect mtk-postgres-test` 读取，未打印）；`GOCACHE=/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/go-build-channelgroup`；重任务 `-p 1`、`GOMAXPROCS=2`。

- `gofmt -l <改动 Go 文件>`：无输出
- `go build -p 1 ./...`：PASS
- `go vet -p 1 ./internal/service ./internal/controller ./internal/router ./internal/model ./internal/middleware`：PASS
- `go test -p 1 -count=1 ./internal/controller ./internal/model ./internal/middleware`：PASS（controller 89.747s，model 3.749s，middleware 3.175s）
- `go test -p 1 -count=1 ./internal/router`：PASS（36.121s，含路由注解/守卫链、旧品牌账号与 wecomcs 路由回归）
- `go test -p 1 -count=1 ./internal/service -run 'TestAdapterAccountService|TestPlatformAccountLinker|TestWeComService|TestE2E_Telegram_AccountCreateAndGet|TestWeComCSPrivateAccountDefaults'`：PASS（1.119s）
- 全量 `go test -p 1 -count=1 ./internal/service` 尝试运行 1200s 被环境超时 SIGTERM 截断（无失败输出，未取得完整读数）；受影响 service 子集与全部 controller/router/model/middleware 用例已实跑通过。
- `npm test -- --run`：301/302 文件、3198/3199 用例通过；唯一失败为既有偶发 `tests/unit/xcrm_search.test.js` 网络超时用例，单文件复跑 12/12 通过
- `npm run i18n:check`：PASS（`ar/de/en/es/fr/ja/pt/ru/zh` 全部对齐，总缺失 0）
- `npm run build`：PASS（vite build + PWA 生成）
- `bash scripts/check-architecture.sh`：PASS
- `python3 scripts/check-error-leak.py user-server`：PASS（新增 0）
- `bash user-server/scripts/check-gorm-only.sh`：PASS（业务包 0 处 `.Exec(`/`.Raw(`）

## 兼容边界与未解决项

- 旧品牌账号 API 与旧回调路径继续可达，旧品牌接口返回字段/形状未被统一 API 替换；本任务未删除任何旧兼容入口。
- `wecom` 旧创建/更新接口新增可选 `account_name` 支持（缺省空值保持旧行为）；`wecomcs` 旧更新接口新增可选 `account_name`（旧请求不带时行为不变）。
- 统一 API 的凭据编辑语义为「留空/掩码保持原值」，因此不支持通过统一 API 清空凭据字段（与现有多数旧品牌接口的凭据保留策略一致）；如需清空需走删除重建或后续单独设计。
- 非中文/英文的 7 个新 locale 文件先保证 9 语言键集合完全对齐，值使用英文文案；未发现功能阻塞或未解决缺陷。
