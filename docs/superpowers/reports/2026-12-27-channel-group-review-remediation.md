# 2026-12-27 渠道分组二次审核修复与 SageX 私信出站恢复报告

## 范围与提交

- 代码提交：`fe3a0601b2d9a542c0f4153f4bc027cae0a2a6aa fix(channel-group): repair review findings and SageX private reply delivery`（39 files，+261/-324），父提交 `9c2d9a134`，已推送 `upstream/master` 与 `gitee-upstream/master`。
- 生产部署：线上 SHA `fe3a0601b2d9a542c0f4153f4bc027cae0a2a6aa`，部署时间 `2026-12-27 10:37:42 +08`，二进制 sha256 `79147358224310c1cacf1e8dc622abcf78b9964e9c1f9888e28cbda6833cdbc0`，回滚点 `/www/wwwroot/hivemtk/user-server/user-server.bak-20261227-103633`。

## 修复明细

1. 合并门禁 P0：`scripts/check-enum-consistency.sh` 将 `platform_type_enum ↔ ChannelTypeXxx` 改为退役契约检查，验证 047 历史定义、`v3.204.0` 清理迁移保留两个旧枚举、`v3.205.0` 保留 `DROP TYPE IF EXISTS`，并禁止生产 model 重新出现 `ChannelType`/`platform_type_enum`/`channel_type_enum`；`scripts/test_check_enum_consistency.py` 增加清理/丢弃迁移夹具与 4 项反向用例，共 11 tests。
2. personal-wx 全量回归：`internal/service/customer_360.go` 的 `findCustomerByUnifiedSuffix` 移除 `personal_wx` 裸键合成匹配，避免 `同名甲` 被误配到 `personal_wx:同名甲`；保留 `lm:` 统一 ID 与带账号会话解析。
3. SageX 私信出站：`internal/bridge/tenant_binding.go` 对 SageX 组保留合法同组原始渠道（空/`sagex-` 返回 unresolved，跨组 mismatch）；`internal/bridge/handler_http.go` 的 outbox `platform` 优先从 `extra.source_channel` 归一取得原始投递渠道，否则回退 `group_code`，满足 bridge extension 的 claim/ack 原始渠道校验；入站 `source_channel` 随 gateway raw 渠道保留，AI 私信可由服务端写 `delivery_route=channelbus` 并清除 SageX 标记。
4. 审核 P1/P2：恢复历史报告/计划/运维文档中的精确迁移文件名与符号并标注现行 `group_code` 契约，修正 catalog/PROD Swagger 历史矛盾；删除零引用函数/事件与冗余分支；补 `sourcechannel` 别名用例；绑定写路径统一 `sourcechannel.GroupCode` 归一；删除 `logistics.track` 无效 `channel_type` 种子参数。

## 验证证据

- Go：`gofmt -l ./internal` 无输出；`go build ./...`、`go vet ./...` 通过；全量 `go test ./... -timeout 30m -count=1` RC 0（`/tmp/go_full_final.log`，`internal/service 600.595s`）。
- 门禁：`bash scripts/check-enum-consistency.sh` RC 0（仅既有 `intent_major_enum` warning）；`python3 scripts/test_check_enum_consistency.py` 11 tests OK。
- 前端：`npx vitest run` 302/303 文件通过，唯一 `tests/unit/xcrm_search.test.js` 为网络超时 mock 波动，单独重跑 12 tests PASS；`npm run build` RC 0。
- 静态审计：`make audit` 仅外部 worktree `/Users/xiaofang/worktrees/hivemtk-channel-group-wt` 的 8204 dev server 默认口令探针 RED（PID 24593，未触碰），其余门禁通过（UNMATCHED 0/1214）。
- 最终树 `git diff --check` RC 0。

## 生产核验

- 部署：`deploy/deploy-api.sh --skip-tests`（基于完整验证证据）成功，`DEPLOY_RC:0`，镜像 `sha256:2a1bcd5e582390bec9ee63a1d5777cf8029a3de01e67a6c5472427370c02eb39`，容器启动 `2026-12-27T02:37:28.370111737Z`，schema 指纹保持 `a516d2ebb1fa8fb9d59dd60d5e48601ad8844924e3a8cba122e7ac6e6f9e0240`，默认口令探针 GREEN（401），容器内/公网健康 ok，`deploy/.api-deploy-state.json` 已同步。
- 迁移：`migration_records` 252/252 completed。
- 入站（部署后至 2026-12-27 10:43 +08）：新增 `message_hub` 26 条全为 `group_code=sagex`；账号 11 `extra.source_channel=qq` 23 条、账号 13 `extra.source_channel=xiaohongshu` 3 条，原始渠道保留生效。该窗口消息均为群聊 `is_group=t`，尚未产生新的私信 AI 出站，后续需继续用新私信流量观察 `delivery_route=channelbus` 与 outbox raw platform。
- 历史 pending：`sagex-out-%` 无 `source_channel` 且无 `channelbus` 路由共 28 条（账号 11=1、13=12、57=15；账号 57 为无 bridge 客户端的 QA 账号）保持 pending，未回填或重放真实客户消息。
- 窗口业务指标（10:37–10:43 +08）：`bridge_lead_tasks` completed 9、`lead_mining_judgements` 4（matched/is_clue 0、degraded 0）、`customer_profile_tasks` completed 1、`clues` 新增 0；其余智能体任务窗口无新行（入站均为群聊），待后续流量持续监督。
