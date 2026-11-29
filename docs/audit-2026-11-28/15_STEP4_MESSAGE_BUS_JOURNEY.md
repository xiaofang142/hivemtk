# 15_STEP4_MESSAGE_BUS_JOURNEY — 用户消息/消息总线全链路实测

- 时间：2026-11-29 12:44–14:00
- 后端：`user-server` `bin/user-server-deep.exe`（13:52 构建，含本轮修复）
- 渠道：TikTok（`/api/channelbus/ingest`）+ 网页客服（`/api/chat/public/*`）
- 夹具：`channel_accounts.id=1`（tiktok，identify_code 已生成，`auto_reply_agent_id=27`、`lead_mining_agent_id=26`、`owner_user_ids=["2"]`）
- 凭证：identify_code 仅从数据库读入脚本变量，未出现在日志/产物

## 1. 总览（实测链路）

```text
TikTok 扩展/桥接
  └─ POST /api/channelbus/ingest (X-Channel-Identify-Code)
       ├─ 401 无效/缺失识别码（无副作用）
       ├─ 400 账号/渠道与识别码不一致（无副作用）
       ├─ message_hub 入站行 + inbox_conversations 会话
       ├─ customers 建档（unified_id=tiktok:<sender>）
       ├─ AI 编排（账号 auto_reply_agent_id=27）
       ├─ lead_mining_judgements → clues → lead_notify_outbox(recipient=2)
       ├─ message_hub 出站行（AI/人工）
       ├─ GET /api/channelbus/outbox（认领）
       └─ POST /api/channelbus/outbox/ack → delivered
```

网页客服：

```text
POST /api/chat/public/sessions (X-Chat-App-Key)
  └─ POST /api/chat/public/sessions/:id/messages (visitor_token)
       ├─ session_messages 用户消息
       ├─ message_hub 入站镜像
       ├─ inbox_conversations 统一收件箱
       └─ AI 回复写 session_messages；收件箱线程合并展示
```

## 2. 用例与结果

### 2.1 鉴权/边界

| 用例 | 请求 | 结果 | 判定 |
|---|---|---|---|
| T1 无效识别码 | `POST /api/channelbus/ingest` + `X-Channel-Identify-Code: invalid-e2e-code` | **401** `UNAUTHORIZED_2001 账号识别码无效` | PASS |
| T2 缺失识别码 | 同上，无头 | **401** `缺少 X-Channel-Identify-Code` | PASS |
| T3 识别码账号与 body 不一致 | code=账号1，body `account_id=2` | **400** `ingest account scope mismatch`；`message_hub` 无新增 | PASS |
| T4 渠道不支持 | code=账号1，body `channel=telegram` | **400** `unsupported bridge channel`；无新增 | PASS |
| T5 重复事件 | 同 `event_id` 重发 | **200** `duplicate:true`，reason `msg_id already exists in DB; idempotent skip`；message_hub 仍 2 行、inbox 仍 1 行 | PASS |

### 2.2 TikTok 首条消息（msg1）

请求：`conversation_id=e2e-20261129-msg1`、`event_id=e2e-20261129-evt1`、内容「你好，我想了解企业版报价，预算5万，今天能安排顾问联系我吗？」

| 环节 | 证据 | 判定 |
|---|---|---|
| 入站响应 | 200 `accepted:true, ai_handled:true`，`session_id=tiktok:1:e2e-20261129-msg1` | PASS |
| message_hub | id=292，direction=inbound，content 正确，status=received | PASS |
| 统一收件箱 | id=136，platform=tiktok，account_id=1，customer_id=e2e-customer-20261129，status=unread→open | PASS |
| 客户建档 | `customers.id=e7181a74-...`，`unified_id=tiktok:e2e-customer-20261129`，name=E2E测试客户 | PASS |
| AI 回复 | id=293，direction=outbound，is_ai_reply=true，content 为报价/登记手机号引导；耗时约 76s | PASS（延迟见风险） |
| 线索判定 | `lead_mining_judgements.judgement_id=lmj_1795927453627285500`，matched=true，is_clue=true，clue_type=需求线索，intent_score=92 | PASS |
| 线索入库 | `clues.id=4316106b-...`，source_account_id=1，account=tiktok:e2e-customer-20261129，lead_role=demand，status=new | PASS |
| 线索通知 | `lead_notify_outbox.id=12`，recipient=2，status=delivered，delivered_at=2026-11-29 12:44:54 | PASS |
| 出站认领 | `GET /api/channelbus/outbox` 返回 msg_id=`tiktok-out-out-b69d...`，is_ai_reply=true | PASS |
| 出站 ACK | `POST /api/channelbus/outbox/ack` → 200 `acked_items_count=1`；message_hub.status=delivered | PASS |
| 收件箱线程 | 修复后 `GET /api/inbox/conversations/136/messages` total=**2**（客户 1 + AI 1），无重复 | PASS（本轮修复） |

### 2.3 人工回复（同一会话）

| 环节 | 证据 | 判定 |
|---|---|---|
| cs01 回复 | `POST /api/inbox/conversations/136/reply` 200，`delivery_status=platform_confirmed`，message id=3704，sender=agent/cs01 | PASS |
| 会话接管 | session=218，handler 转人工（由 reply 路径 takeover） | PASS |
| message_hub | id=298，direction=outbound，is_ai_reply=false，status=pending | PASS |
| 收件箱预览 | last_message_from=staff，last_message_preview=人工回复正文 | PASS |
| 出站认领/ACK | outbox 返回 1 条；ack 200；message_hub.status=delivered | PASS |

### 2.4 网页客服（第二渠道）

| 用例 | 结果 | 判定 |
|---|---|---|
| 打开会话 | `POST /api/chat/public/sessions` 200，`session_id=sess_1795928088870600300_d81b3433`，返回 visitor_token（未记录） | PASS |
| 第一条消息（inline 参数） | 消息正文落库为 U+FFFD 乱码；`ai_replied=false`，耗时 60.0s | **ENV ARTIFACT + AI 超时**：同一请求改用 UTF-8 文件体后正文正确，乱码是 Windows shell 参数编码，不是服务端转码；60s 无回复是模型延迟/请求超时 |
| 第二条消息（UTF-8 文件体） | 正文正确落库；`ai_replied=true`，AI 回复 id=3701，耗时 26.0s | PASS |
| 统一总线 | message_hub id=294/295，platform=web_embed，account_id=chat_channel_id，conversation_id=session_id | PASS |
| 统一收件箱 | id=137，platform=web_embed，last_message_from=ai，预览为 AI 回复 | PASS |
| 收件箱线程合并 | session AI 回复 + hub 两条入站合并为 3 条，sender_type/source 正确 | PASS |

### 2.5 第二条 TikTok 会话（账号级智能体修复后）

请求：`conversation_id=e2e-20261129-msg2`，内容「我想采购企业版 100 个席位，请安排销售顾问今天联系我。」

| 环节 | 证据 | 判定 |
|---|---|---|
| 入站 | 200 accepted，message_hub id=296 | PASS |
| AI 回复 | id=297，is_ai_reply=true，`ai_agent=seed-deploy-consult-01`，`extra.agent_id=seed-deploy-consult-01` | PASS（本轮修复） |
| 线索 | `clues.id=158f589e-...`，intent_score=95 | PASS |
| 通知 | `lead_notify_outbox.id=13`，recipient=2，delivered | PASS |
| 出站 ACK | outbox 1 条 → ack 200 → status=delivered | PASS |

> 修复前同一账号 `ai_agent=unknown`（msg1 id=293），因为只读 `channel_agent_bindings`，未读 `channel_accounts.auto_reply_agent_id`。

## 3. 本轮发现并修复的问题

### 3.1 收件箱 AI 回复重复（ACK 后）

- 现象：同一 AI 回复在 `GET /api/inbox/conversations/136/messages` 出现两次（hub id=293 + session id=3698）。
- 根因：`user-server/internal/service/inbox.go::GetMessagesByConversation` 的 `isHubEcho` 只比较 `message_hub.sent_at` 与 `session_messages.created_at`；出站 ACK 会把 `sent_at` 改写为送达时间（12:48:09），而 AI 落库在 12:45:29，差值 >2s，去重失效。
- 修复：`isHubEcho` 同时比较 `created_at`（不可变）与 `sent_at`，任一在 ±2s 内即视为同一句。
- 测试：新增 `TestGetMessagesByConversation_DedupesAIEchoAfterAck`（RED：total=3；GREEN：total=2），既有 `TestGetMessagesByConversation_MergesAISessionMessages` 保持 PASS。

### 3.2 账号配置的客服智能体不生效

- 现象：`channel_accounts.auto_reply_agent_id=27`，但实际出站 `ai_agent=unknown`，推理未使用账号配置的智能体。
- 根因：`user-server/internal/service/ai_agent.go::ChannelAgentBindingService.LoadAgentForChannel` 只读 `channel_agent_bindings`；账号 1 没有该表行，返回 nil，调用方回退默认 agent。
- 修复：路由优先级改为 `chat_id 精确绑定 → channel_accounts.auto_reply_agent_id → account 级 binding（历史兼容）`；新增 `loadAccountAutoReplyAgent`，按 `tenant.WriteTenantID + repo.GetByID` 取账号，校验启用与 AgentID。
- 测试：新增 `TestChannelBinding_LoadAgentForChannel_AccountAutoReplyAgentFallback`（RED：nil；GREEN：AgentID=27 fixture）。
- 实测：msg2 出站 `ai_agent=seed-deploy-consult-01`（agent 27 的 AgentCode）。

## 4. 未修复/待观察

| 编号 | 现象 | 影响 | 状态 |
|---|---|---|---|
| O-1 | `[lead-discovery] 共享上下文会话归属不明确`（读/写交叉引用均失败） | 自动回复侧与线索侧备注交叉引用缺失，不影响线索落库 | OPEN；日志证据 12:44/13:53 两次 |
| O-2 | 同一会话产生多条 `lead_mining_judgements`（msg2 出现 5 条） | 重复 LLM 判定/成本；clue 仍 upsert 为 1 条 | OPEN；尾判重放机制，需去重策略 |
| O-3 | 网页首条消息 60s 无 AI 回复（`ai_replied=false`） | 用户首条消息可能无响应；第二条触发成功 | OPEN；与免费 LLM 延迟/请求超时相关，需观察生产模型 SLA |
| O-4 | AI 首次回复耗时 76–93s | 用户体验差；桥接请求 `expect_reply` 实际异步 | OPEN；免费模型限制，非逻辑错误 |
| O-5 | `channels` 表全局行 `tenant_id=0`，仓储按租户查 id=13 报 record not found | 日志噪声；当前渠道目录/账号功能正常 | OPEN；非本轮引入 |

## 5. 测试与构建

| 命令 | 结果 |
|---|---|
| `go build ./...` | **PASS** |
| `go test ./internal/service -run 'TestCRMAccountRulePairAllowsWrite\|TestNormalizeAssignToUser\|TestGetMessagesByConversation\|TestChannelBinding_LoadAgentForChannel\|TestInboxReplyDelayedStatus'` | **PASS** |
| `go test ./internal/repository -run 'TestLookupRowOwner\|TestListCustomerPageByAccounts\|TestClueQuery_ScopesBySourceAccountIDs'` | **PASS** |
| `go test ./internal/controller -run 'TestCustomerRecordEndpoints_EnforceCRMPermission\|TestInbox'` | **PASS** |
| `go test ./internal/service`（全量） | 见 `16_TEST_STATUS.md` / 后台日志；本轮修复前失败项为 inbox 分配夹具缺 `system_users`，已补 seed 后目标用例 PASS |

## 6. 判定

- TikTok 入站 → 会话/客户 → AI → 线索 → 通知 → 出站 → ACK：**PASS**
- 网页客服 → 会话 → AI → 统一收件箱：**PASS（第二条消息；首条 AI 超时 OPEN）**
- 鉴权/身份不一致/重复投递：**PASS**
- 工作人员人工回复 → 出站 → ACK：**PASS**
- 账号级智能体绑定：**FIXED + 实测 PASS**
- 收件箱线程去重：**FIXED + 实测 PASS**
- 遗留：O-1～O-5 已列明，不阻塞主链路。
