# 渠道分组（channel_code → group_code）整改剩余 TODO

- 日期：2026-12-25
- 主分支：`feat/channel-group-architecture`
- 当前主工作树 HEAD：`3258c6d27`（主干已合并：适配器凭据 UI、P0 修复、文档/e2e 清理）
- 说明：并行子任务在独立 worktree/分支开发，完成后由主会话统一合并、解决冲突、全量复测。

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

## 后台运行中（独立工作树/分支）

- [ ] **P1 分组治理**
  - 分支：`fix/channel-group-p1-governance`
  - 内容：租户级分组启停运行时闭环、管理端启停 UI/API、权限/菜单能力映射、自定义分组 CRUD、模型 `GroupCode` Hook 覆盖、能力矩阵 DB 真值源、`legacyChannelGroupCapabilityOverrides` 归一分叉
- [ ] **运行时 `group_code` 比较/写入一致性**
  - 分支：`fix/channel-group-runtime-normalization`
  - 内容：修复 `webhook_outbound.go` 等使用原始 `string(channel)` 对比/写入 canonical `MessageHub.GroupCode`（如 `qq`/`wechat` vs `sagex`/`wechat_official`）；补真实 DB 夹具与 integration 回归

## 待处理 TODO（未派发，按依赖顺序执行）

### P1-4 历史迁移加固（依赖分组治理分支先确定 `channel_groups` 自定义分组 schema）

- [ ] 旧 `channels` 表租户自定义行（`tenant_id <> 0` 或非种子 code）在 `v3.211.0` DROP 前迁移/保留策略：
  - 明确是否迁移为 `channel_groups` 自定义行（保留名称/备注/排序/启用状态）或租户级自定义分组表；
  - 账号 `group_code` 不再全部退化为 `custom`。
- [ ] `v3.212.0` 品牌账号表回填冲突保护：当前 `ON CONFLICT (group_code,id) DO NOTHING` 后直接 DROP 旧表，冲突行会静默丢失；改为冲突可见/合并/保留审计记录，不能无告警删数据。
- [ ] `v3.213.0` 群控表回填冲突保护：同 `v3.212.0` 的 `DO NOTHING + DROP` 风险，增加冲突处理/审计与测试。
- [ ] `channel_groups` 种子 `tenant_id`：本地全新库实际落库为 `1` 而非迁移构造的 `0`（GORM `default:1` 影响）；明确全局目录语义并修正 model tag/迁移/测试，避免后续租户过滤漏全局组。
- [ ] `v3.206.0` 空 `group_code` 旧行兜底：旧品牌列为空的行可能残留在 `group_code=''`，补回填 `custom` 或明确非法值拒绝；检查迁移测试。
- [ ] 破坏性迁移不可回滚/混合部署风险文档补全（备份、停机升级要求、不可逆清单）。
- [ ] 检查 `v3.209.0` 通知旧列回填与新 `v3.220.0` drop 迁移链路幂等/历史升级链全通过。

### P1/P2 其余清理

- [ ] 旧品牌管理 API 最终下线决策/执行（待统一 `/api/adapter-accounts` 稳定并经确认）：
  - `/api/feishu/accounts*`
  - `/api/wecom/accounts*`、`/api/wecom/cs-accounts*`、`/api/wecom/health/*`、`/api/wecom/customers|groups|messages|tags`
  - `/api/telegram/accounts*`、`/api/telegram/gates*`
  - `/api/whatsapp-cloud/accounts*`、`/api/dingtalk-app/accounts*`、`/api/qq/accounts*`、`/api/wechat/accounts*|send`、`/api/platform-accounts*`
  - 删除前确认外部脚本/客户端调用、权限与协议校验能力已迁入通用 API；保留真实 webhook 回调与协议发送服务。
- [x] `internal/middleware/module_route_patterns.go` / `subscription_guard.go` 等旧 `/api/community/*`、`/api/whatsapp/*` 模块归属规则随 P2 清理同步移除
- [x] 删除/收口旧 `ChannelEditionController` 引用与 `edition` 兼容测试
- [ ] 统一 `/api/channels` 读路径与前端 store：评估将 `GET /api/channels`（`channelAccountApi.listChannels`）迁移到 `/api/channel-groups/options`，再删除 `/api/channels*` 读取兼容面。
- [ ] `/api/channels/catalog`、`/api/channels/:id/tenant-enabled` 是否改名为 `/api/channel-groups/...` 并同步前后端；或明确保留为现行 API。
- [ ] 旧命名/DTO 债务：`ChannelCatalogItem.ChannelCode` 实际承载 `group_code`、`SupplyChainAccountBinding.ChannelCode` 等按 `GroupCode` 命名收敛。
- [ ] `channel_accounts.type`（dm/group/single/cs 等）与 `channel_groups.direction` 的方向兼容性校验评估。
- [ ] `group_gate_policies` / `group_gate_members` 泛化后是否仍隐含 Telegram 语义（无 `group_code`）；评估是否补通用分组归属或明确协议专用。
- [ ] `source_channel` 迁移/统一已完成，后续在总回归中复核 P0-2 通知选路与 source 侧最终一致。
- [ ] `scripts/` 中旧生成物/清单：`user-server/docs/swagger.*` 旧 `/api/channels*` schema 重生成；`docs/verification/api-list.md` 全量重生成评估；`gen_api_list.py` 既有绝对路径守卫问题；`swag init` 在 Go 1.27 下错误待解决。
- [ ] 清理内部残留注释（已由主会话顺手修：`channelgw/normalize.go`、`service/inbound_contract.go`、`service/platform_account_linker.go`；其余搜索 `channels.code`/`model.Channel`/`channel_preset` 逐项核对）。
- [x] 清理 `user-web/src/api/channelAccount.js` 死写方法；保留旧路由书签重定向。
- [ ] 合并完成后跑最终全量验证：
  - `go build ./...`、`go vet ./...`
  - `go test -p 1 ./internal/service ./internal/repository ./internal/controller ./internal/router ./internal/model ./internal/migration/migrations`（`-tags integration` 编译+可运行用例）
  - 前端 `npm test -- --run`、`npm run i18n:check`、`npm run build`
  - `scripts/check-architecture.sh`、`scripts/check-error-leak.py`、`check-gorm-only.sh`、`check-md-links-offline.py .`
  - 清理已完成 worktree/分支，保留主工作树及他人未合并工作树。
