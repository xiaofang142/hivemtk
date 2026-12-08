# 消息总线与四链路（唯一权威文档）

> 适用范围：SageX、Bridge、Webhook、WebEmbed 四条入站链路，以及统一消息总线、
> 统一收件箱、出站 outbox。本文取代此前所有消息总线/渠道接入/桥接架构类文档。
> 最后核对：2026-12-01，基于 `master` 当前代码。

---

## 1. 分层与职责

```
客户端（各自前端，不统一）
  SageX Android / Bridge 浏览器扩展 / Webhook 平台回调 / WebEmbed 聊天窗
        │
        ▼
接入层（统一到 channelbus gateway；Webhook 用中间件适配器包裹）
  POST /api/channelbus/gateway
  POST /api/webhook/:channel/:account_id
  POST /api/chat/public/sessions/:session_id/messages
        │
        ▼
服务层（单入口）
  InboxIngressService.HandleIngressMessage / HandleIngressBatch
  NormalizeInboundContract
        │
        ▼
消息总线（唯一落点）
  message_hub  →  inbox_conversations
        │
        ▼
出站
  GET /api/channelbus/outbox  +  POST /api/channelbus/outbox/ack
```

原则：

- 客户端协议可以不同，服务端只认 `channelgw.IngestMessage`。
- 入站只有一个语义入口：`InboxIngressService.HandleIngressMessage`。
- 消息只有一个权威落点：`message_hub`；收件箱只有一个视图：`inbox_conversations`。
- 出站只有一种客户端传输：HTTP outbox 轮询 + ack；SSE/WS 传输已退役。

---

## 2. 四链路

### 2.1 SageX

| 项 | 值 |
|---|---|
| 入口 | `POST /api/channelbus/gateway` |
| 鉴权 | `X-Channel-Identify-Code` / `?identify_code=` / body `identify_code` |
| 信封 | `action=report`、`schema_version=hivemtk.channel.v1` |
| 消息 | `channelgw.IngestMessage` |
| 回执 | `acks[]`（accepted/duplicate/retry/rejected）+ `truncated`/`dropped_event_ids` |
| 下行 | 不承担 |

### 2.2 Bridge 扩展

| 项 | 值 |
|---|---|
| 上报 | `POST /api/channelbus/gateway` |
| 下行 | `GET /api/channelbus/outbox?channel=&account_id=&limit=` |
| ack | `POST /api/channelbus/outbox/ack`（delivered/failed/unknown） |
| 鉴权 | `X-Channel-Identify-Code` |
| 幂等 | 缺 `event_id` 时服务端按内容哈希补 `mh:<hash>#<n>` |

### 2.3 Webhook

| 项 | 值 |
|---|---|
| 入口 | `POST /api/webhook/:channel/:account_id`、`POST /api/webhook/:channel` |
| 鉴权 | `?identify_code=` 或 `X-Channel-Identify-Code` |
| 适配 | `webhookInboundAdapters` 注册表，按渠道解析原生报文 |
| 队列 | `webhook_events`（接收 → 异步处理 → 重试） |
| 入栈 | 适配器产出 `channelgw.IngestMessage` 后调统一 ingress |
| 回执 | `WebhookIngestAck{event_id, status, reason, schema_version}` |

### 2.4 WebEmbed

| 项 | 值 |
|---|---|
| 入口 | `POST /api/chat/public/sessions/:session_id/messages` |
| 鉴权 | 识别码 + `X-Chat-Visitor-Id` + `X-Chat-Visitor-Token` |
| 入栈 | `VisitorChatService.reportToMessageBus` → 统一 ingress |
| 下行 | 前端每 3s 轮询 `GET /api/chat/public/sessions/:session_id/messages`，按 `id` 增量追加 |
| 历史 | `session_messages` 为聊天窗视图，`message_hub(platform=web_embed)` 为总线视图 |

---

## 3. 统一入站契约

`channelgw.IngestMessage` 关键字段：

`event_id, channel, account_id, conversation_id, conversation_key, client_seq,
occurred_at, sender_id, sender_name, sender_type, sender_avatar, content,
msg_type, media_url, timestamp, is_group, group_id, group_name,
content_hash, direction, history, extra`

收敛点：

- `NormalizeInboundContract`：补 `account_namespace/sender_type/occurred_at`，不查库。
- `normalizeHubBeforePersist`：直落库路径补 `Platform/Direction/MsgType/Visibility/Extra`。
- `channelgwMessageToEvent`：`IngestMessage → model.MessageEvent`，复用 `ToEventFull`。

---

## 4. 存储

| 表 | 职责 | 状态 |
|---|---|---|
| `message_hub` | 全渠道消息权威落点；唯一索引 `(platform,account_id,msg_id,conversation_id,direction)` | 唯一消息落点 |
| `inbox_conversations` | 统一收件箱；唯一索引 `(platform,account_id,customer_id)` | 统一收件箱 |
| `session_messages` | WebEmbed 聊天窗历史（已读/送达/离线） | WebEmbed 视图 |
| `webhook_events` | Webhook durable 队列与处理状态 | 队列，非消息落点 |

---

## 5. 模块地图

| 层 | 目录/文件 |
|---|---|
| 接入 | `internal/router/router.go`、`chat_routes.go`、`controller/webhook.go`、`controller/chat_public.go` |
| Bridge | `internal/bridge/handler_http.go`、`online.go`、`account_repo.go`、`tenant_binding.go` |
| 渠道协议 | `internal/channelgw/protocol.go`、`normalize.go`、`pipeline.go`、`registry.go` |
| Webhook | `internal/service/webhook.go`、`webhook_adapters.go`、`webhook_channel_*.go`、`webhook_outbound.go` |
| WebEmbed | `internal/service/chat_visitor.go`、`message_hub_web_embed.go` |
| 入栈 | `internal/service/inbox_ingress*.go`、`inbound_contract.go`、`message_hub_contract.go` |
| 收件箱 | `internal/service/inbox.go`、`internal/repository/message_hub_inbox*.go` |
| 前端 Bridge | `hivemtk-bridge/src/core/http-ingest.js`、`uplink.js`、`downlink.js`、`polling-loop.js` |
| 前端 WebEmbed | `user-web/src/views/chat/embed/ChatWindow.vue` |

---

## 6. 测试

| 范围 | 命令 |
|---|---|
| Go 编译/静态 | `cd user-server && go build ./... && go vet ./...` |
| Bridge/渠道 | `POSTGRES_TEST_PORT=8217 POSTGRES_TEST_PASSWORD=... go test ./internal/bridge/... ./internal/channelgw/...` |
| Service/入栈 | 同上 `./internal/service/...` |
| 前端 Bridge | `cd hivemtk-bridge && npm test && npm run build` |
| 前端 WebEmbed | `cd user-web && npm run build` |
| 端到端 | 扩展上报 gateway 200；outbox 认领/ack；Webhook 12 渠道入栈；WebEmbed 轮询收消息 |

---

## 7. 运维要点

- 识别码（`X-Channel-Identify-Code` / `?identify_code=`）是账号级凭据：唯一权威记录在
  `channel_accounts.identify_code`；重置后旧码仅保留短暂在途窗口
  （`CHANNEL_IDENTIFY_GRACE_SECONDS`，默认 60s），无长期兼容。
- 旧 `X-Bridge-Token` / `bridge_token` / `BRIDGE_INGEST_TOKEN` 已全部退役，不再读取。
- 识别码是账号级凭据：解析失败/歧义一律 fail-closed，不回落默认租户。
- `account_namespace=channel`：内部统一用 `channel_accounts.id` 作为账号键。
- 出站认领以 `message_hub` 行状态 + `claimed_at` 为准，不再依赖进程内 SSE 总线。
- `unified_messages` / `unified_replies` 已删除（迁移 `111_drop_unified_messages.sql`）。
- 历史审计/研究文档已删除；以本文为唯一事实源。
