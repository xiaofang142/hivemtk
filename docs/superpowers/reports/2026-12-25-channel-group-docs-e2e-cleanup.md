# 渠道分组整改 P2：文档与验证脚本清理记录

- 日期：2026-12-25
- 分支：`docs/channel-group-e2e-cleanup`
- 工作树：`/Users/xiaofang/worktrees/hivemtk-channel-group-agent-docs-e2e`
- 基线：`feat/channel-group-architecture@0d871cb1d`
- 提交：
  - `48a84bcbe` `test(e2e): 对齐渠道分组架构与当前有效端点`
  - `559dd62da` `chore(scripts): 对齐渠道分组静态门禁与回归脚本`
- 约束：未修改 `user-server/internal/**`、`user-web/src/**`、`user-web/tests/unit/**`、`user-server/internal/migration/**`、主工作树或其他 worktree；未 push。

## 一、E2E 脚本与路由基线

### 已清理/重写

- 删除 `user-server/tests/e2e/_dbg_whatsapp.sh`：旧 `/api/whatsapp/*` 调试残留，对应业务表已删除。
- 删除 `user-server/tests/e2e/deep_community.sh`：只测试 `/api/community/*` 空兼容响应及已删除的 `community_*` 表；社区路由与死页由并行任务清理，不再作为业务回归。
- 重写 `user-server/tests/e2e/deep_whatsapp.sh`：改为验证 `channel-groups/options` 含 `whatsapp`、`/api/whatsapp-cloud/accounts` CRUD、`adapter_accounts`（`group_code='whatsapp'`，`config->>'phone_number_id'`）、关联 `channel_accounts` / `identify_code` 与按分组过滤，清理时同时删除平台账号和渠道账号。
- 重写 `user-server/tests/e2e/flow_whatsapp.sh`：当前链路为平台账号创建 → 关联渠道账号与识别码 → `POST /api/identify-codes/:id/rotate-for-account` 重置识别码 → 平台账号更新 → 删除清理；不再断言已删除的 `whatsapp_drafts` / `whatsapp_jobs` / `whatsapp_templates`。
- 重写 `user-server/tests/e2e/deep_wecom.sh`：改为验证 `wecom` 分组存在、`/api/wecom/health/accounts`、`/api/wecom/accounts` CRUD、`adapter_accounts`（`group_code='wecom'`，`config->>'corp_id'/'webhook_path'`）、关联 `channel_accounts`/识别码与 `/api/identify-codes`；移除对 `/api/wecom/customers|groups|tags|messages` 空兼容桩及 `wecom_accounts` 表的断言。
- 更新 `user-server/tests/e2e/deep_security.sh`：Staff 越权矩阵由旧 WhatsApp/社区接口改到 `/api/whatsapp-cloud/accounts*`、`/api/channel-accounts/:id/authorizations`、`/api/channel-route-rules*`；Staff 可读列表改为 `/api/channel-groups`、`/api/channel-accounts`。
- 更新 `user-server/tests/e2e/e2e_full_test.sh`、`e2e_full_test.py`、`e2e_full_test_v3.sh`：
  - 渠道管理段改测 `/api/channel-groups*`、`/api/channel-accounts*`、`/api/identify-codes`、`/api/channels/catalog|overview` 与真实平台账号列表（`whatsapp-cloud`、`telegram`、`feishu`、`wecom`、`wechat`、`dingtalk-app`、`qq`）；
  - 移除已删/计划删除的 `/api/telegram/channels`、`/api/feishu/customers`、`/api/feishu/messages`、`/api/community/*`、旧 `/api/whatsapp/*`、旧 `wecom` 空兼容业务路由及不存在的 `/api/tiktok/accounts`、`/api/douyin/accounts`。

### 路由/探针清单

- `user-server/tests/e2e/routes_user.tsv`：删除 39 条旧 `/api/whatsapp/*`（25 条）与 `/api/community/*`（14 条）基线；新增 43 条当前真实渠道路由（`/api/channels*`、`/api/channel-groups*`、`/api/channel-accounts*`、`/api/identify-codes*`、`/api/channel-route-rules*`、`/api/conversation-context`、当前平台账号列表）。
- 结果：757 行全部命中当前注册路由；`/api/` 覆盖 746 条，高于门槛 738。`TestE2EInventoryMatchesLiveRoutes` 通过。
- `user-server/tests/e2e/probe_result.tsv`：删除 39 条旧 `/api/whatsapp/*`、`/api/community/*` 的探测结果记录。因共享本地服务/数据库未在本轮重跑 `probe_endpoints.sh`，新增的 43 条路由暂无探测结果行，待下一次统一探针运行回填，未伪造结果。

## 二、scripts/ 验证脚本

- `scripts/check_im_touchpoints.py`：适配渠道分组架构，改为解析 `service/webhook_adapters.go` 的 `webhookInboundAdapters`/分组适配器映射与 `service/webhook.go` 的 `webhookAccountGroupByChannel`；补充当前桥接分组豁免（`sagex`、`wecom_listener`）和 QQ 分组出站豁免。运行通过：常量 21、manifest 32、sender 11、入站 12、账号分组 12、client 包 8。
- `scripts/regression_test.sh`：删除已不存在的 `/api/channels/bind` 与旧 `customer_channels` 清理步骤；改为当前渠道分组架构只读回归（登录后检查 channel-groups/options、channel-accounts/options|managed、identify-codes、channels/catalog、channelbus/capabilities 与核心分组编码）。脚本保留可执行权限。
- `scripts/api_verify_full.py` 已检索：仅引用仍存在的 `customer_channels` 表，未发现旧品牌路由/已删表断言，未修改；`py_compile` 通过。
- 未在本地对上述依赖真实服务/数据库的脚本执行端到端运行：本地 8204 服务与数据库为共享状态，本轮只做语法与静态校验，避免写入共享环境；需在隔离环境按脚本环境变量运行。

## 三、当前有效文档更新

- `docs/architecture/UNIFIED_CHANNEL_MESSAGE_BUS.md`：保留 2026-11-27 复核版历史结论，新增 2026-12-25 架构校正说明；将 `DB channels.code`/`model.Channel*`/旧渠道码兼容等过时表述校正为 `channel_groups`+`group_code`、`adapter_accounts`、`channel_accounts.identify_code`+`prev_code` 在途窗口，并新增 `channel_groups`/`adapter_accounts` 数据表说明。
- `docs/architecture/CODE_ARCHITECTURE.md`：渠道接入地图更新为 `channel_groups`、`channel_accounts`、`adapter_accounts`。
- `docs/architecture/SaaS_MULTI_TENANT.md`：租户解析入口表更新为识别码解析、`channel_accounts`/`channel_groups` 与 HTTP 访客聊天，移除不存在的 `websocket/visitor_handler.go` 与 `channel_id → channel` 旧描述。
- `docs/TROUBLESHOOTING.md`：旧 `whatsapp_jobs` 排障节改为 `message_hub` 出站状态排查；`telegram_accounts.webhook_secret` 改为 `adapter_accounts`；`telegram_group_gates`/`telegram_group_members` 更新为 `group_gate_policies`/`group_gate_members`；`channel_accounts.last_sync_at` 改为 `bridge_accounts.last_sync_at`（平台适配器对应 `adapter_accounts.last_sync_at`）。
- `docs/handbook/QUICKSTART-FOR-HUMANS.md`：清理旧品牌管理路径与页面说明，统一指向 `/channels/accounts`、`/channels/manage` 与当前平台账号接口；移除旧 WhatsApp 草稿/群发/模板页面与社区管理入口文案；修正旧 `X-Channel-Identify-Code` 已退役的误写为 `X-Bridge-Token`。
- `docs/architecture/2026-12-14-wecomcs-protocol.md`、`docs/architecture/2026-12-15-wecom-application.md`：当前入口路径指向 `/channels/accounts`（说明旧路径重定向）；修复两处已失效的 Markdown 链接（已删除的 `wecom_channel_accounts.test.js` 与 `wecomcs_columns.go`），历史验收结果正文未改写。
- `docs/verification/api-list.md`：暂未全量重生成；在文件头注明该表来源为前端 API 封装，仍可能保留 `/api/whatsapp/*`、`/api/community/*` 旧封装，业务以 channel-groups/accounts/identify-codes 为准。
- 未改写历史记录：`docs/superpowers/reports/2026-12-*`、`docs/verification/**` 历史验收材料、`docs/operations/PROD_TOPOLOGY_CHANGES.md`、`docs/architecture/adr/ADR-016-telegram-group-gate-policy.md` 保持原样。

## 四、验证结果

- `bash -n`：`deep_whatsapp.sh`、`flow_whatsapp.sh`、`deep_wecom.sh`、`deep_security.sh`、`e2e_full_test.sh`、`e2e_full_test_v3.sh`、`scripts/regression_test.sh` 全部通过。
- `python3 -m py_compile`：`e2e_full_test.py`、`check_im_touchpoints.py`、`api_verify_full.py` 全部通过。
- `python3 scripts/check_im_touchpoints.py`：通过。
- `python3 scripts/check_model_migration.py`：通过（GORM 模型 484，已注册 519）。
- `bash scripts/check-doc-consistency.sh`：通过。
- `python3 scripts/check-md-links-offline.py .`：通过（扫描 435 个 md，断链 0 处）。
- `go test ./internal/router -run TestE2EInventoryMatchesLiveRoutes -count=1`：通过（清单 757 行全部命中，覆盖 746，未覆盖 1531）。
- `git diff --check`：通过。
- 未运行：`probe_endpoints.sh`、`deep_whatsapp.sh`、`flow_whatsapp.sh`、`deep_wecom.sh`、`deep_security.sh`、`e2e_full_test*.sh/.py`、`scripts/regression_test.sh` 的真实 HTTP/DB 跑测（依赖共享服务、数据库口令或会创建测试数据，见上文说明）。

## 五、交接与未处理项

1. `user-web/src/api/community.js`、`user-web/src/api/whatsapp.js` 等旧前端封装及 `user-web/src/router/modules/community.js` 仍在基线中，导致 `docs/verification/api-list.md` 若按前端源码重生成仍会列出旧路径；待并行前端清理完成后再重建该清单。`scripts/gen_api_list.py` 存在既有路径守卫问题（`safe_resolve` 收到绝对路径 `OUT` 会抛错），本轮未改该脚本。
2. `user-server/internal/channelgw/normalize.go` 顶部注释仍提到「与 DB channels.code 一致」，属于 `internal/**` 范围，未修改；代码行为当前使用 `Registry.Name`、分组编码和消息渠道常量。
3. 生成的 `user-server/docs/swagger.yaml`、`docs.go` 由内部注解生成，仍保留 `/api/channels*` 旧 schema；兼容路由当前仍可达，待并行任务删除兼容路由后统一重生成。
4. `/api/whatsapp/*`、`/api/community/*` 兼容路由在基线仍注册；本轮清单与脚本已按最终删除后的目标状态编写，`routes_user.tsv` 不再包含它们。并行任务删除这些路由后无需回填清单；如测试或探针需要，重新运行 `probe_endpoints.sh` 回填 `probe_result.tsv`。
5. `scripts/check_im_touchpoints.py` 中 `NO_ACCOUNT_TABLE_OK` 之外新增了 `sagex`/`wecom_listener` 到非 webhook 渠道豁免、`qq` 到桥接出站/账号分组豁免；这些是当前分组适配与桥接出站现状的静态口径，若后续把 QQ/桥接分组纳入统一 sender 注册可再收紧。
