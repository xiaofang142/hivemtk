# 渠道分组（channel_code → group_code）整改最终 TODO

- 日期：2026-12-25
- 分支：`feat/channel-group-architecture`
- 工作树：`/Users/xiaofang/worktrees/hivemtk-channel-group-wt`
- 基线 HEAD：`82bc07071`（已合入 `master` 的 edition 版本控制移除，全部改动已提交）

## 一、架构主体（已完成并合并）

- [x] A–E 五路分组架构主体迁移、`v3.196.0`–`v3.220.0` 迁移
- [x] 旧 `channels` 渠道目录、旧品牌账号表、旧卡片表的模型/服务/仓储/表结构删除
- [x] 适配器凭据统一 `adapter_accounts`、`adapter_account_health` 与 `/api/adapter-accounts`
- [x] 通知通用化 `notify_identities` / `sender_bindings`，`v3.220.0` 与旧通知列删除
- [x] 分组治理：租户启停、自定义分组 CRUD、能力矩阵 DB 真值源、权限/菜单能力路径
- [x] P0 `channel_accounts.group_code` 回填、canonical 通知选路、`source_channel` 统一（`v3.214.0`）
- [x] 运行时 `group_code` 归一与持久化一致性修复（bridge、outbound、supply chain、notify、capability）
- [x] 交付前 `internal/service` 全量回归通过

## 二、生产数据迁移与破坏性历史迁移加固（第三轮已完成）

- [x] `channel_groups` 全局 `tenant_id=0`（模型默认、Hook、种子、迁移统一）
- [x] `v3.211.0`：旧 `channels` 租户自定义行迁为 `channel_groups` 自定义分组并保留到 `channel_accounts.group_code`；跨租户冲突合并/审计；之后删除旧 `channels` 与 `channel_accounts.channel_id`
- [x] `v3.212.0`：12 张旧品牌账号表迁入 `adapter_accounts`，旧健康表迁入 `adapter_account_health`，兼容 `open_kf_id → open_kfid`、`wechat_accounts.status → lifecycle_status`、钉钉 `agent_id` 保留到 config/agent_key
- [x] `v3.213.0`：旧 Telegram 群控表迁入 `group_gate_policies` / `group_gate_members`
- [x] `v3.206.0` 唯一索引合并：`bridge_selector_health` 多旧平台映射同 `sagex` 时按租户/字段合并（次数、命中求和，时间取极值，保留最小 ID）后再建唯一索引，不再因创建失败后事务中止而丢迁移
- [x] 迁移前唯一索引冲突预检（简单唯一键冲突在 `CREATE UNIQUE INDEX` 前 fail-closed，避免 PostgreSQL 事务中止）
- [x] `v3.214.0` 来源渠道归一、`v3.215.0` 分组治理、`v3.220.0` 通知旧列删除已进入全链路
- [x] 真实生产快照验证：从 `mtk-prod` 拉取 `user_db`（629M），恢复到本地临时库 `user_db_prodclone_20261225`，全链路跑通到 `v3.220.0`
  - `channel_accounts` 35 行：0 空 `group_code`，分布 `sagex 19 / web 6 / wecom 3 / feishu 2 / wecomcs 2 / whatsapp 2 / telegram 1`
  - `channel_groups` 16 行全部 `tenant_id=0`
  - `adapter_accounts` 8 行（飞书 2、Telegram 1、企微 3、企微客服 2），`adapter_account_health` 2 行，`group_gate_policies` 1 行
  - `bridge_selector_health` 13 行合并为 4 行，次数/命中求和一致
  - `lead_mining_notify_routes` 11 行保留，旧列已删除
  - 旧品牌表/卡片表已确认不存在，`migration_records` 包含 `v3.196.0`–`v3.220.0`
- [x] 未在旧二进制运行时直接对生产库执行破坏性迁移；生产上线须由新二进制部署后执行（快照验证已通过）

## 三、彻底移除 `channel_code` 与旧兼容面（第三轮已完成）

- [x] 运行时彻底移除旧品牌别名兜底：`pkg/channelgroup` 不再导出 legacy 解析；旧别名映射仅存在于迁移包 `internal/migration/migrations/legacy_channel_group_code.go`
- [x] `sourcechannel`、`bridge`、`channelgw`、`repository`、`service`、`model` 持久化边界统一 canonical `group_code`；模型 Hook 写入统一归一
- [x] 删除 DTO/API/前端中的 `channel_id`、`channel_code` 字段与旧兼容分支；渠道账号/管理接口只接受 `group_code`
- [x] 来源渠道：保留 `source_channel` 的展示值与 `sourcechannel` 领域映射，不再经旧品牌分组别名表兜底
- [x] 旧品牌管理 API 与控制器/服务/测试整体删除：
  - `/api/feishu/accounts*`
  - `/api/wecom/accounts*`
  - `/api/wecom/cs-accounts*`
  - `/api/wecom/health/*`
  - `/api/telegram/accounts*`、`/api/telegram/gates*`
  - `/api/whatsapp-cloud/accounts*`
  - `/api/dingtalk-app/accounts*`
  - `/api/qq/accounts*`
  - `/api/wechat/accounts*`、`/api/wechat/send`
  - `/api/platform-accounts*`
  - 以及旧 `/api/channels*` 读/管理兼容端点
- [x] 真实外部入口保留：`/api/webhook/*`（含微信公众号回调）、`/api/channelbus/*`、`/api/chat/public/*`
- [x] 前端 API/Store/页面迁移：`channelCatalog` 只保留 canonical 分组字段；账号管理、识别码、线索通知路由页面改用 `group_code`；旧 `channelById`/`allChannels`/`listChannels` 依赖移除
- [x] 新 canonical 入口：
  - `GET /api/channel-groups/catalog`
  - `POST /api/identify-codes/rotate-for-account`（body `{"account_id": ...}`）
- [x] 菜单能力映射、路由守卫测试、前端单测/夹具同步移除旧接口与旧字段
- [x] `rg channel_code|ChannelCode|channelCode` 在生产 Go 源码与 `user-web/src` 为 0；旧迁移文件仅保留迁移所需的历史表名/列名

## 四、验证待收尾

- [x] 后端包测试：repository/model/middleware/router/bridge/channelgw/capregistry/channelcaps 全部 PASS；controller `TestWebhookCallbackPlatformIDsStayDistinct` 修复后定向复测通过
- [x] 后端 `internal/service` 全量测试（`ok hivemtk-user/internal/service 696.998s`）
- [x] `internal/controller` 与 `internal/migration/migrations` 全量包测试 PASS（`controller 73.074s`、`migrations 41.479s`）
- [x] `go build ./...`、`go vet ./...`、`go test -run '^$' ./...`
- [x] 前端 `npm test -- --run` 3199 通过 + 唯一 flaky `xcrm_search.test.js` 单文件复测 12/12 通过；`npm run i18n:check`、`npm run build` PASS
- [x] 静态门禁：`check-architecture.sh`、`check-error-leak.py`、`check-gorm-only.sh`、`check-md-links-offline.py`、`check_im_touchpoints.py`、`check_model_migration.py`、`check-doc-consistency.sh` 全部 PASS
- [x] 更新最终交付报告并提交全部变更

## 五、第四轮清债与收口（已完成）

- [x] `sourcechannel.Equal/GroupMatches` 语义拆分并逐调用点审计；重复分组归一合并为 `normalizeServiceGroupCode`
- [x] 分组能力默认值单源化并新增 `v3.223.0` 迁移补齐生产能力键
- [x] 删除 `channel_account_resolver` 旧租户回落与 `webhookAccountGroupByChannel`；`isBridgeChannel`/`webhookPeerIsBridgeIngress` 去除过宽分组回落
- [x] Reach `channel`（原始投递渠道）与 `group_code`（canonical 分组）分离，新增 `v3.224.0` 迁移，前端 Reach 渠道选择与后端契约对齐
- [x] `user-server/docs/swagger.*` 用 `GOTOOLCHAIN=local swag init -g cmd/api/main.go -o ./docs --parseDependency --parseInternal` 重生成；`docs/verification/api-list.md` 用 `scripts/gen_api_list.py --reset` 全量重生成
- [x] i18n 扫描器支持模板动态键前缀，清理 41 条死词条，`make audit` 全部静态门禁通过（外部 worktree 8204 dev server 的默认口令探针除外）
- [x] `internal/service` 全量回归 715.092s PASS；迁移全量含 full-chain rollback PASS；前端 vitest 3200 通过、build PASS
- [x] 生产发布 `b4b4c48a7`，`v3.223.0`/`v3.224.0` completed，前端 buildId `b4b4c48a7-1798288838312` 已上线
