# 渠道分组（channel_code → group_code）整改剩余 TODO

- 日期：2026-12-25
- 主分支：`feat/channel-group-architecture`
- 当前主工作树 HEAD：`4c99f76b9`（最终 service 全量回归进行中；全部子任务 worktree/分支已清理）
- 说明：所有并行子任务均已合并到主工作树，主分支统一复测。

## 已完成

- [x] A–E 五路分组架构主体迁移、`v3.196.0`–`v3.213.0` 迁移
- [x] 旧品牌表/旧渠道目录 `channels` / 旧卡片表 / 品牌账号表删除
- [x] 通知通用化（`notify_identities` / `sender_bindings`）
- [x] 适配器凭据统一 API `/api/adapter-accounts` + 前端 `/channels/adapters` 页面
- [x] P0-1：渠道账号/识别码接口 `channel_id` 回填 `channel_groups.id`
- [x] P0-2：线索通知路由 canonical `group_code` 匹配修复
- [x] 旧文档/e2e/路由清单/验证脚本清理（已合并 `docs/channel-group-e2e-cleanup`）

## 已完成并合并

- [x] **通知旧字段兼容移除**（`fix/remove-legacy-notify-fields` → `ae436eeff`；合并后夹具修正 `3e645aeb5`）
  - 移除旧 `WeComUserID/FeishuOpenID/TelegramChatID` 与旧 sender 字段/query/镜像写
  - 新增 `v3.220.0`：回填 JSONB 后 DROP 旧列；全链路迁移测试通过
- [x] **P1 `source_channel` 统一**（`fix/channel-group-p1-source-channel` → `e940dfa9e`）
  - 新增 `internal/pkg/sourcechannel` 与 `model/source_channel.go`
  - 新增 `v3.214.0` 来源别名归一迁移；前后端读写/统计/展示统一；sourcechannel/model/repository/迁移全链路测试通过
- [x] **integration 测试残留修复**（`fix/channel-group-integration-tests` → `1d4025cee`）
  - 修复 4 个 service integration 测试旧字段/夹具
  - `go test -p 1 -tags integration -run '^$' ./...` 全仓编译通过；service/controller integration 用例通过
- [x] **P2 兼容债务清理**（`fix/channel-group-p2-cleanup` → `90bf63534`）
  - 删除 `/api/whatsapp/*`、`/api/community/*`、`/api/bridge/token/*`、`/api/channels/edition`、`/api/channels` 空写、旧企微批量空壳
  - 删除社区死页/路由/菜单/API/i18n/tour 与旧 `channelAccount` 写方法
  - backend build/vet、controller/router/middleware/model 测试通过；前端定向 82 用例、i18n、build 通过

- [x] **P1 分组治理**（`fix/channel-group-p1-governance` → merge `5f846a04d`，迁移 `v3.215.0`）
  - 租户级分组启停运行时闭环、管理端启停 UI/API（`PUT /api/channel-groups/:group_code/tenant-enabled`，旧接口兼容委托）、权限/菜单能力映射、全局自定义分组 CRUD、模型 `GroupCode` Hook 覆盖、能力矩阵 DB 真值源、移除旧能力特判分叉
  - service 全量（918.909s）、repository（170.564s）、migration（41.290s）、model/controller/router/channelgw/bridge/app、前端治理测试与 build 通过
- [x] **运行时 `group_code` 比较/写入一致性**（`fix/channel-group-runtime-normalization` → merge `0831d7bda`）
  - 修复 `webhook_outbound.go` 等原始 `string(channel)` 对比/写入 canonical `MessageHub.GroupCode`（`qq`/`wechat`/`douyin` 等）
  - 覆盖 outbound lifecycle、queues、inbox、bridge、supply chain、channelcaps 等；新增真实 PG 归一测试；修复 WeCom 结算 context 覆盖问题
  - 合并后修复 `DeliverOutbound` 拒绝前不修改入参（`2c2ec55a0`）

## 已完成的迁移/收尾加固

- [x] **P1-4 历史迁移加固**（`fix/channel-group-migration-hardening` → merge `a73b6d558`）
  - `channel_groups` 全局 `tenant_id` 统一 `0`（模型默认值/保存钩子/仓储创建/迁移回填）
  - `v3.211.0`：旧 `channels` 租户自定义渠道行迁为 `channel_groups` 自定义分组，账号优先指向自定义组，未知/空兜底 `custom`，跨租户同 code 合并并审计
  - `v3.212.0` / `v3.213.0`：回填冲突检测，冲突 fail-closed 保留旧表与目标行，不再静默 `DO NOTHING + DROP`
  - `v3.206.0`：空/NULL `group_code` 兜底 `custom`
  - 迁移全链路测试、model/repository/service 定向、静态门禁通过
- [x] **Router 生产装配集成测试夹具**：`inbox_policy_acceptance_test.go` 补回复/线索智能体夹具；`TestInboxPolicyRouterAcceptance_ProductionAssembly`、`TestXCRMProductionSchemaAndHTTP` 通过（`db76a67b4`）
- [x] **全量 service 暴露的回归修复**（`4c99f76b9`）
  - 移除 `NewAdapterAccountServiceWithDB(*gorm.DB)` 违规句柄形参，改为仓储/服务依赖注入，恢复 `TestArchServiceNoNewGormDB`
  - `TestBridgeObservation_EnqueueStartsAfterPersistence` 使用 canonical 分组夹具
  - `leadReactFrozenScope` 兼容旧分组别名归一比较，修复 `TestFrozenReactResolver_*`
- [ ] **最终验证**（进行中）
  - 迁移全量、model/controller/router/channelgw/bridge/app/integrations 定向已通过
  - 前端全量 3202/3203 通过 + 唯一 flaky `xcrm_search.test.js` 单文件 12/12 通过；i18n/build 通过
  - 静态门禁全通过
  - `internal/service` 最终全量复跑进行中（前一次 967.683s 暴露的三类问题已修复，定向复测通过）

## 评估后保留的兼容边界（不再作为未处理缺陷）

- [x] **旧品牌管理 API** 保留为兼容边界：`/api/feishu/accounts*`、`/api/wecom/accounts*`、`/api/wecom/cs-accounts*`、`/api/wecom/health/*`、`/api/telegram/accounts*`、`/api/telegram/gates*`、`/api/whatsapp-cloud/accounts*`、`/api/dingtalk-app/accounts*`、`/api/qq/accounts*`、`/api/wechat/accounts*|send`、`/api/platform-accounts*`
  - 新 UI 统一走 `/api/adapter-accounts`；旧接口仍为功能接口（包含大量协议校验/外部脚本/协议回归），不是空壳；其余非通用 API 分组（WhatsApp/DingTalk/QQ/WeChat 等）当前仍需旧管理接口配置。
- [x] **`/api/channels` 读路径与活跃路径名**保留为现行/兼容 API（GET/list/options/:id/catalog/tenant-enabled/overview/customer）；前端迁移到 `channel-groups/options` 属于后续命名优化，不影响当前正确性。
- [x] **DTO 命名兼容**：`ChannelCatalogItem.ChannelCode`、`SupplyChain*ChannelCode` 等继续承载 `group_code` 兼容字段，避免破坏前端/外部契约。
- [x] **`channel_accounts.type` 与分组 direction**：`type` 是会话形态兼容字段，direction 控制分组能力/出站；不新增破坏性耦合校验。
- [x] **`group_gate_policies` / `group_gate_members`**：当前为 Telegram 群控协议专用语义，表已通用化迁移；不强行添加无使用方的分组字段。
- [x] **旧路由书签重定向**：保留前端 SPA 重定向（含 `/community*` → `/inbox/list`）；旧纯空壳后端路由已删除。

## 已知外部工具限制

- [ ] `user-server/docs/swagger.*` 未重生成：本机 `swag init` 在 Go 1.27 toolchain 下报 `math/rand/v2` 解析错误；需修复/升级 swag 工具链后重跑生成。当前可通过 `swag` 兼容版本或 Go 1.25 工具链另行处理，不属于渠道分组运行逻辑缺陷。
- [ ] `docs/verification/api-list.md` 保持历史清单头说明，未全量重生成（`gen_api_list.py` 既有绝对路径守卫问题）。
