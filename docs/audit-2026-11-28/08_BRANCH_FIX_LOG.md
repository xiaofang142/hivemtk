# 08_BRANCH_FIX_LOG — 主线/支线修复闭环（R2）

> 工作区另有并行「深审计」改动（`channel_account.go`、`channel_master.go`、`chat_visitor.go`、`smart_cs_orchestrator.go`、`lead_history_scope.go` 等）。本轮在重启后统一验证；下表只列本 Agent 直接实施并能给出 RED→GREEN 的修复。

## R2-F01 识别码解析：租户账号 + 全局预设渠道

| 项 | 内容 |
|---|---|
| 复现 | 配好 TikTok 账号与识别码后 `POST /api/channelbus/ingest` → **404** `该渠道账号尚未归属任何租户` |
| 根因 | `user-server/internal/service/channel_resolver.go` `resolveAccountChannel()` 只 `GetByID(ctx, acc.TenantID, channelID)`；`channels.tenant_id=0`（EnsurePresets 全局模板）→ nil → `ErrChannelIdentityInvalid` |
| RED | 新增 `TestChannelResolver_IdentifyCodeResolvesGlobalPresetChannel`：`got=<nil> err=渠道身份主数据不一致` |
| 补丁 | 租户行查不到时回退 `tenant.WithSystemScope + ChannelGlobalTenantID`；接受 `ch.TenantID==0`；并抽出 `ChannelForAccount()` 供其他调用方统一使用 |
| GREEN | 单测 PASS；真实上报 **200 accepted**；同链路 `lead_history_scope` 改用 `ChannelForAccount` |
| 回归 | `router` 全绿；service 目标用例全绿 |

## R2-F02 AI 回复在收件箱不可见 + 跨源重复

| 项 | 内容 |
|---|---|
| 复现 | 客户消息可见、AI 回复只在 `session_messages`；收件箱线程只显示客户一条 |
| 根因 | `user-server/internal/service/inbox.go` `GetMessagesByConversation()` 只按 `conv.ConversationID` 查 session_messages；AI 会话键是 `sess_<platform>_<account>_<oneID>` |
| RED | 新增 `TestGetMessagesByConversation_MergesAISessionMessages`：`total=1 len=1`，AI 回复缺失；补客户消息后 `total=3`（重复） |
| 补丁 | ① 增加 `sessionRepo.GetByUserID` 找真实 session_id；② 增加 `inboxAISessionID` 兜底；③ 合并后按「同发送者+同内容+≤2s」去重 hub/session 客户消息 |
| GREEN | 单测 `total=2` 含 AI；真实线程 5 条：客户 1 + AI 1 + 人工 3，无重复 |
| 回归 | `TestGetMessagesByConversation*` 全绿 |

## R2-F03 离线模式 Agent 上下文降级

| 项 | 内容 |
|---|---|
| 复现 | 入站触发日志 `[Orchestrator] 统一上下文快照构建失败，降级到有限历史路径` / `上下文租户范围无效` |
| 根因 | `agent_context_wiring.go:buildIncomingContextView` 要求 ctx 已绑定租户；`TENANT_MODE=off` 桥接 ctx 未绑定 |
| RED | 新增 `TestBuildIncomingContextViewOffModeDefaultsTenant`：`err=上下文租户范围无效` |
| 补丁 | off 模式回落 `DefaultTenantID` 并写入 ctx；on 模式未绑定仍 fail-closed |
| GREEN | 新测 + 既有 5 条上下文测试全绿；重启后日志 0 条该错误 |

## R2-F04 客户 360 来源归因空白

| 项 | 内容 |
|---|---|
| 复现 | 客户 360 详情 `来源账号/来源会话/首次触达/末次触达 = -`，尽管 `customers` 行有这些值 |
| 根因 | `customer_360.go:resolveCustomerForSessions` 只按 phone/email 关联；渠道客户只有 user_id |
| RED | 新增 `TestCustomer360_ResolveCustomerForSessionsFallsBackToUnifiedID`：`got=<nil>` |
| 补丁 | phone/email 为空时按 `user_id`、`one_id`、`platform:user_id`、`platform:one_id` 查 `GetByUnifiedID` |
| GREEN | 单测 PASS；真实 API 输出 `source_account_id=1, source_conversation_id=audit-lead-1, first/last_touch=2026-11-28 14:56:13` |

## R2-F05 收件箱人工回复 404「客服会话不存在」

| 项 | 内容 |
|---|---|
| 复现 | `POST /api/inbox/conversations/39/reply` → 404 |
| 根因 | `controller/inbox_reply.go` 只用 `conv.ConversationID` 查 customer_sessions |
| 补丁 | 新增 `service.InboxSessionIDCandidates()`（原始 conversation_id + AI 稳定键），控制器逐个尝试 |
| GREEN | 同请求 **200**，session_messages 写入 agent 回复；线程可见 |

## R2-F06/F07 外发渠道全局模板回退（409/停用误判）

| 项 | 内容 |
|---|---|
| 复现 | 回复 200 但 `explicit outbound channel 13 not found or disabled by edition`；修复后 `explicit outbound account 1 not runnable: 渠道已停用` |
| 根因 1 | `channel_dispatch.go:ResolveExplicitOutboundAccount` 只按租户查渠道 |
| 根因 2 | `channel_status.go:channelStatusReader.ChannelByID` 只按租户查渠道 |
| 补丁 | 两处均加 `tenant.WithSystemScope + ChannelGlobalTenantID` 回退 |
| GREEN | 错误推进到能力层 `capability_mapping_missing`（配置缺口，见 UNRESOLVED） |

## R2-F08 导览遮罩无“跳过”

| 项 | 内容 |
|---|---|
| 复现 | 每个新页面导览弹窗拦截第一次点击，只有上一步/下一步/× |
| 补丁 | `useOnboarding.ts` 增加 `onPopoverRender` 注入“跳过导览”按钮（destroy 走 onDestroyed 记已看过）；九语种补 `setup.onboarding.skip` |
| GREEN | `onboarding_driverHooks` 10/10；`i18n:coverage` 九语种 100% |

## R2-F09 触达 Pipeline Steps 解析失败

| 项 | 内容 |
|---|---|
| 复现 | 服务日志反复 `[reach_pipeline] 解析 Steps 失败: json: cannot unmarshal object into .0 of type string` |
| 根因 | `cmd/seed/seed_reach.go:pipelineStep()` 返回 map；领取逻辑按 `[]string` 反序列化 |
| 补丁 | `pipelineStep` 改为返回字符串 `"<order>.<name>:<action>"`；重跑 `--module=reach` |
| GREEN | 日志无新解析错误；UI 6 Pipeline/21 任务/成功 4/失败 5 |

## R2-F10 GEO 配置乱码（数据修复）

- DB `geo_config` 行本身是损坏中文（`generation_note=regression`），非渲染问题；用 `PUT /api/geo/config` 写入正常中文并回读验证。**非代码补丁**。

## 并行改动验证（非本 Agent 实施）

| 项 | 验证 |
|---|---|
| `ensureCustomerFromHub`（入站建 customers 档案） | 新消息后 `customers` 行含 unified_id/source_* 非空 |
| `LeadHistoryScope` 全局渠道回退 | `TestLeadHistoryScopeGlobalPresetChannel` PASS |
| 收件箱出站预览 `RecordOutbound` | 代码存在；本轮未触发成功外发，未验证 |

## 回归

| 命令 | 结果 |
|---|---|
| `go build ./...` | EXIT=0 |
| `go test ./internal/router` | `ok 31.8s` |
| `go test ./internal/service -run 'TestGetMessagesByConversation\|TestCustomer360\|TestCustomerList\|TestChannelResolver\|TestLeadHistoryScopeGlobalPresetChannel\|TestBuildIncomingContextView'` | `ok 4.6s` |
| `go test ./cmd/seed` | 通过（seed 变更后重跑） |
| `npm test`（全量） | 152 文件通过（exit 0） |
| `npm run i18n:coverage` | 九语种 100% |
| ego-browser UI | 配置/收件箱/客户360/RBAC/通知/GEO/触达/统计均按上述观察 |

## 未闭合

| 项 | 状态 | 原因 |
|---|---|---|
| AC-R16 人工回复外发 | **UNRESOLVED** | `capability_mapping_missing`：账号缺少 `capability_source_bindings`/merchant_connection 证据行；需在业务账号授权/能力矩阵完成配置，不能默认放行 |
| AC-R17 线索入库 | **UNREACHABLE** | 本地无 LLM；高意向消息未完成判定，`clues` 无新行 |
| 真实 LLM 语义质量 | **UNREACHABLE** | 本地 llama.cpp 未部署，公网 api.llm7.io 不可达 |
| 真实渠道送达 | **UNREACHABLE** | 无扩展/平台凭证 |
