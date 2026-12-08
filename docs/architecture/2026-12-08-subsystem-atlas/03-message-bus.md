# 消息总线：架构逻辑图与数据流向控制图

- 代码基线：`hivemtk-user` HEAD `54e55a826c693e682e5db5fd8d35d9e056e97bbb`（工作树干净）
- 范围：入站 HTTP 入口、消息持久化、AI 触发主链、canonical 出站、官方发送器与桥接 outbox、回执栅栏、内存事件总线、兼容消息流、恢复扫描
- 不在范围：具体渠道 SDK 内部、管理端页面交互、线索判定内部（见 `02-lead-discovery.md`）、AI 编排内部（见 `01-ai-reply.md`）
- 证据类型：静态代码阅读；交付语义部分引用了同仓已有的 `docs/architecture/2026-12-06-message-flow/01-message-bus.md`（研究基线 `e82fb9d1`）并对照当前 HEAD 做了增量核对

---

## 1. 一句话职责与边界

消息总线回答的问题是：**一条消息如何从外部渠道进入系统、被可靠地持久化、交给 AI 或业务处理，并把回复安全地送出去，同时在任何一段失败时仍然知道“它到底走到哪了”。**

这里必须先破除一个常见误解：**“消息总线”在本仓不是一个组件，而是三套并存的东西。**

| 套件 | 本质 | 是否主链 | 可靠性 |
|---|---|---|---|
| 持久消息主链 | `message_hub` / 收件箱 / canonical 出站行 + 桥接 outbox | 是 | 数据库持久化，可重试、可核对 |
| `event.EventBus` | 进程内发布订阅，2 worker、1024 队列 | 否，旁路 | 内存，满即丢，无持久 ACK |
| `MessageHubService` 消息流 | 实例内按 partition 的 `hubStream` + 订阅者 | 兼容/旧入口 | 内存队列，进程退出即断 |

把三套混成一张图，就会得出错误的可靠性结论。下面的图用不同子图明确区分。

---

## 2. 架构逻辑图

```mermaid
flowchart TB
  subgraph SOURCES["消息来源"]
    OFF["官方渠道回调<br/>wecom / feishu / telegram /<br/>whatsapp / qq / personal_wx /<br/>douyin / xiaohongshu ..."]
    BRG["桥接客户端<br/>POST /api/channelbus/gateway<br/>X-Channel-Identify-Code"]
    SAGEX["SageX 客户端<br/>真实平台仍为 qq 或 personal_wx"]
    API["平台 API / 管理端 / 集成"]
  end

  subgraph HTTP["HTTP 与路由层"]
    ROUTER["gin router.Setup<br/>app.InitEventBus 在装配阶段"]
    GUARD["桥接闸门<br/>渠道识别码 / 来源白名单"]
    INGRESS["InboxIngressService.HandleIngress"]
    BUSROUTES["/api/channelbus<br/>GET /outbox<br/>POST /outbox/commit<br/>POST /outbox/ack<br/>POST /gateway"]
  end

  subgraph PERSIST["持久消息主链（主链）"]
    IDEM["幂等<br/>(platform,account_id,msg_id,conversation_id,direction)"]
    HUB[("message_hub<br/>入站 / 出站 / canonical")]
    INBOX[("收件箱 / 会话 / 回复批次")]
    SEQ["client_seq 冲突顺延<br/>唯一索引 uk_mh_client_seq"]
    LEADQ["线索资格标记<br/>analysis_eligible"]
    AI["AI 触发链<br/>防抖 → 策略 → 批次 → 有序生成"]
    OUT["sendOutbound<br/>渲染 / ClaimReply / 生命周期"]
    CANON[("canonical 出站行<br/>pending / sent / send_failed / unknown")]
    RETRY[("延迟出站 / 发送重试表")]
    DELAY["quiet hours 延迟<br/>30s ticker + token 租约"]
  end

  subgraph EXIT["对外发送出口"]
    SENDER["官方发送器<br/>outboundSenderFor"]
    OUTBOX[("bridge outbox<br/>pending → inflight → committing →<br/>delivered / failed / unknown")]
    CLIENT["deliver_outbox.py 或浏览器扩展<br/>真实客户端消费"]
    CUST["客户收到"]
  end

  subgraph ACK["回执与核对"]
    FENCE["ACK 栅栏<br/>7 字段复述 / committing 才可 delivered"]
    STALE["stale_claim<br/>租约过期或状态不符"]
    RECON["ReconcileUnknownOutbound<br/>人工核对 unknown"]
    RECLAIM["出站认领回收<br/>2min"]
  end

  subgraph EVENTBUS["旁路一：event.EventBus（内存，非主链）"]
    EB["event.New(2, 1024)<br/>普通队列 + critical 队列"]
    EBSUB["订阅表<br/>InitEventBus 注册 operation.log"]
    EBMAIN["main.registerEventSubscribers<br/>customer.message.received → agent_runtime（默认关）<br/>knowledge.document.changed → 索引器<br/>customer.message.received → 地理会话链同步"]
    EBDROP["队列满即丢<br/>Publish 无持久 ACK"]
    EBORDER["启动顺序<br/>main 订阅早于 router.Setup 的 InitEventBus<br/>→ GetGlobalBus 为 nil，订阅被跳过"]
  end

  subgraph HUBSTREAM["旁路二：MessageHubService 实例内消息流"]
    MHS["Push / PushBatch<br/>Normalize + 幂等 + 落库"]
    STREAM["按 partition 的 hubStream<br/>内存队列"]
    SUBSCRIBERS["MessageSubscriber<br/>坐席实时视图 / 会话镜像"]
    WEBEMBED["web_embed 出站直投<br/>无认领方，落库后直接投递"]
  end

  OFF --> ROUTER
  BRG --> ROUTER
  SAGEX --> BRG
  API --> ROUTER
  ROUTER --> GUARD
  GUARD --> INGRESS
  INGRESS --> IDEM
  IDEM --> HUB
  HUB --> SEQ
  SEQ --> INBOX
  INBOX --> LEADQ
  INBOX --> AI
  AI --> OUT
  OUT --> CANON
  OUT --> RETRY
  RETRY --> DELAY
  DELAY --> OUT
  OUT --> SENDER
  OUT --> OUTBOX
  SENDER --> CUST
  OUTBOX --> CLIENT
  CLIENT --> CUST
  OUTBOX --> FENCE
  FENCE -->|"不完整 / 非 committing"| STALE
  OUTBOX --> RECLAIM
  CANON --> RECON
  ROUTER --> EB
  EB --> EBSUB
  EB --> EBMAIN
  EB --> EBDROP
  EBMAIN -.->|"标准启动顺序下被跳过"| EBORDER
  API --> MHS
  MHS --> STREAM
  STREAM --> SUBSCRIBERS
  MHS --> WEBEMBED
  BRG --> BUSROUTES
  BUSROUTES --> OUTBOX
```

---

## 3. 端到端数据流向控制图

```mermaid
sequenceDiagram
  autonumber
  participant C as 客户
  participant CH as 渠道客户端 / 扩展
  participant H as HTTP 入站
  participant I as InboxIngress
  participant DB as message_hub
  participant AI as AI 触发与编排
  participant O as sendOutbound
  participant E as 官方发送器
  participant B as 桥接 outbox
  participant D as deliver_outbox.py / 浏览器

  C->>CH: 发送消息
  CH->>H: webhook 或 /api/channelbus/gateway
  H->>H: 桥接闸门 / 渠道识别码
  H->>I: HandleIngress
  I->>I: 幂等 / 人工锁 / self echo / 碎片 / 窗口
  I->>DB: 落库入站消息 + 回复批次登记
  I->>AI: 满足条件时 triggerAIWithDebounce
  AI->>AI: 策略 / 账号 / 群 / 限流 / 绑定 / 成员门
  AI->>AI: 有序生成 → 编排 → 答案门
  AI->>O: deliverAIResult 接受答案
  O->>O: 人工锁 / 重复话术 / ClaimReply
  O->>DB: lifecycle.Begin 写 canonical pending
  O->>O: replyBatch.consume / quiet hours
  alt 官方发送器
    O->>E: sender.Send
    E-->>O: Sent / Queued / 错误
    E->>C: 平台代发
  else 桥接渠道
    O->>B: 入桥接 outbox（pending）
    D->>B: GET /outbox 认领（inflight，30s 租约）
    D->>B: POST /outbox/commit（committing）
    D->>CH: 真实客户端发送
    CH->>C: 消息到达
    D->>B: POST /outbox/ack（delivered，7 字段复述）
    B-->>O: 回执栅栏确认
  end
  O->>DB: lifecycle.Settle（sent / pending / send_failed / unknown）
  alt 可重试失败
    O->>O: enqueueSendRetry / 延迟出站
  else 结果不确定
    O->>DB: unknown，禁止自动重发
  end
```

---

## 4. 状态与语义

### 4.1 canonical 出站行

```mermaid
stateDiagram-v2
  [*] --> pending: Begin
  pending --> sent: 发送器确认
  pending --> pending: 可重试
  pending --> send_failed: 不可重试
  pending --> unknown: 结果不确定
  unknown --> [*]: 人工核对，禁止自动重发
  sent --> [*]
  send_failed --> [*]
```

### 4.2 桥接协议（protocol 4）

```mermaid
stateDiagram-v2
  [*] --> pending
  pending --> inflight: GET /outbox<br/>认领，claimed_at，租期 30s
  inflight --> committing: POST /outbox/commit
  inflight --> failed: 明确失败
  committing --> delivered: ACK 且 7 字段一致
  committing --> unknown: 超时
  inflight --> inflight: 重复拉取刷新 claimed_at
  delivered --> [*]
  failed --> [*]
  unknown --> [*]: 不自动重试
```

**为什么必须 commit**：`AckOutboundClaim` 只接受 `committing`。`inflight` 直接 ack `delivered` 会被拒绝并判 `stale_claim`。这是防“没发出去却标成功”的乐观锁，不是多余步骤。

**为什么 unknown 不自动重发**：unknown 表示“可能已经发出去”。自动重发会造成客户收到重复消息；正确做法是停下、留证据、人工核对。

### 4.3 三层成功语义

| 成功点 | 含义 | 不代表 |
|---|---|---|
| HTTP 200 / ACK | 渠道上报已被接收 | 已落库、已分析、已回复 |
| `message_hub` 行存在 | 已持久化 | AI 已处理 |
| `ai_replied` / `answer_accepted` | 已产出并接受答案 | 已发送 |
| canonical `sent` | 发送器接受请求 | 平台已送达 |
| 桥接 `delivered` | 客户端执行后回执并过栅栏 | 客户已阅读 |
| 延迟表 `sent` | 延迟任务已交给发送器 | 客户已收到 |
| 通知 `delivered` | 通知渠道已投递 | 员工已读 |

---

## 5. 控制门清单

| # | 控制点 | 位置 | 作用 |
|---|---|---|---|
| 1 | 渠道身份 | 桥接闸门 `X-Channel-Identify-Code` | 拒绝伪造来源；不是用户登录态 |
| 2 | 入站幂等 | `HandleIngress` | 同平台、消息、会话、方向只处理一次 |
| 3 | 人工锁 | `HandleIngress` | 人工接管时 AI 不抢答 |
| 4 | self echo / 去重 | `interceptInbound` | 防止自己发出的消息回流成客户消息 |
| 5 | 碎片 | `persistMessageWithLeadEligibility` | 丢弃碎片，不重试 |
| 6 | 未回复窗口 | `HasUnrepliedCustomerMessage` | 只对 5 分钟内、最后一条是客户的消息触发 AI |
| 7 | 自动回复策略 | `ResolveChannelAutoReplyPolicy` | 账号、群、opt-in 三重判断 |
| 8 | 回复批次 | `claimReplyMessageBatch` | 阈值与 lease |
| 9 | AI 处理所有权 | `markAIProcessingWithOwnership` | 会话级互斥 |
| 10 | 渠道 AI 开关 / 绑定 / 限流 / TG 成员 | `TriggerInboundAI` | 四项硬门 |
| 11 | 重复话术 | `rejectDuplicateDeliveredReply` | 同会话同文案已 delivered/pending 时拒绝 |
| 12 | 事件认领 | `ClaimReply(eventID)` | 防同一事件重复发送 |
| 13 | 出站幂等 | `outboundLifecycle.Begin` | canonical 行已终态时不再发 |
| 14 | 账号授权 | `authorizeOutboundSubmission` | 提交权限 |
| 15 | 静默时段 | `enqueueDelayedOutbound` | 延迟发送 |
| 16 | 桥接认领租约 | `ClaimPendingOutbound` | 30 秒租期，过期可重认领 |
| 17 | 提交栅栏 | `Commit` | 只有 committing 才有发送权 |
| 18 | ACK 栅栏 | `AckOutboundDeliveredDetailedFenced` | 7 字段复述 + 状态校验 |
| 19 | unknown 隔离 | `ReconcileUnknownOutbound` | 人工核对，不自动重发 |
| 20 | EventBus 容量 | `Publish` | 队列满丢弃，无持久化 |

---

## 6. 恢复边界

| 场景 | 恢复机制 | 边界 / 缺口 |
|---|---|---|
| 通用 webhook 入站丢失 | durable event 扫描 | 只覆盖有 durable event 的通用入口 |
| 微信专用回调 | 先 200 再异步 Ingress | 无同链 scanner；200 之后失败无法从回调重放 |
| 防抖定时器丢失 | 下一次入站 / 补偿触发 | timer 在内存，进程重启即消失 |
| AI 有序队列 | 队列满退化并发 | 不丢，但可能乱序 |
| AI 生成失败 | 下一条入站 + `RecheckUnrepliedAndTrigger` | 有补触发预算，不是无限补偿 |
| 延迟出站 | 30s ticker + token 租约 | unknown 不自动重发 |
| 桥接 inflight 未 commit | 租约过期后重新认领 | 可能重复认领，靠 commit 栅栏防重复 delivered |
| 桥接 committing 超时 | 转 unknown | 停下等人工，不自动重试 |
| 出站认领卡死 | 2 分钟回收 | 只回收超时项 |
| EventBus 事件 | 无 | 内存队列，满即丢，不承担可靠消费 |
| MessageHubService 消息流 | 无 | 内存流，进程退出即断 |

**结论**：主链的可靠性来自数据库与显式状态机，不来自 `EventBus`。任何“发个事件就一定会被消费”的假设都是错的。

---

## 7. 内存事件总线的启动顺序问题

这是本次对照代码时确认的一个结构性缺口，值得单独说明：

```mermaid
sequenceDiagram
  autonumber
  participant M as cmd/api/main.go
  participant R as router.Setup
  participant A as app.InitEventBus
  participant E as event.GetGlobalBus

  M->>M: registerEventSubscribers()（main.go:765）
  M->>E: GetGlobalBus()
  E-->>M: nil（尚未初始化）
  M->>M: 打警告，跳过全部订阅
  M->>R: router.Setup（main.go:831）
  R->>A: InitEventBus（router.go:186）
  A->>A: event.New(2, 1024)
  A->>A: 订阅 operation.log
  A->>E: SetGlobalBus(bus)
```

在当前 HEAD 的标准 `cmd/api` 启动路径下：

- `event.GetGlobalBus()` 在未初始化时返回 `nil`（`internal/event/bus.go`），`registerEventSubscribers` 因此打警告并跳过；
- 被跳过的不只是默认关闭的 agent runtime 订阅，还包括 `knowledge.document.changed → rag.IncrementalIndexer` 和 `customer.message.received → geo inbox chain sync`；
- `InitEventBus` 之后实际明确注册的订阅只有 `operation.log`。

这说明：**标准启动路径下，EventBus 的业务订阅并不生效**。它不影响同步主链（主链不走总线），但任何依赖这些订阅做增量索引或会话链同步的功能都会静默不工作。修复方向是让总线初始化早于订阅注册（或让订阅延迟到总线创建之后），并以测试固定顺序。

---

## 8. 代码索引

| 主题 | 文件 | 关键位置 |
|---|---|---|
| 入站总入口 | `user-server/internal/service/inbox_ingress.go` | `HandleIngress`、`triggerAIForEvent`、`RecheckUnrepliedAndTrigger` |
| 入站持久化 | `user-server/internal/service/inbox_ingress_persist.go` | `persistMessageWithLeadEligibility` |
| AI 链 | `user-server/internal/service/webhook_ai.go` | `TriggerInboundAI`、`runAIGeneration` |
| 出站 | `user-server/internal/service/webhook_outbound.go` | `sendOutbound` |
| 出站生命周期 | `user-server/internal/service/outbound_lifecycle.go` | `Begin`、`Settle` |
| 桥接口服务 | `user-server/internal/service/inbox_ingress_outbound.go` | `ClaimPendingOutbound`、`AckOutboundDeliveredDetailedFenced`、`ReconcileUnknownOutbound` |
| 桥接路由 | `user-server/internal/router/` | `/api/channelbus/gateway`、`/outbox`、`/outbox/commit`、`/outbox/ack` |
| 桥接下行客户端 | `scripts/bridge/deliver_outbox.py` | pull → commit → ack |
| 事件总线实现 | `user-server/internal/event/bus.go` | `New`、`Publish`、`Subscribe`、`MarkCritical`、`GetGlobalBus` |
| 事件总线装配 | `user-server/internal/app/event_bus.go` | `InitEventBus` |
| 启动顺序 | `user-server/cmd/api/main.go` | `registerEventSubscribers()` :765、`router.Setup` :831 |
| 兼容消息流 | `user-server/internal/service/message_hub.go` | `MessageHubService.Push`、`hubStream`、`MessageSubscriber` |

---

## 9. 自检对照清单

- [x] 主链不是 EventBus；EventBus 是内存旁路，满了就丢
- [x] `InitEventBus` 创建 2 worker、1024 队列，并注册 `operation.log`
- [x] 标准 `cmd/api` 启动时 `registerEventSubscribers` 早于 `InitEventBus`，因此业务订阅被跳过（本 HEAD 静态核对）
- [x] 桥接路由是 `/api/channelbus/gateway`、`GET /outbox`、`POST /outbox/commit`、`POST /outbox/ack`
- [x] 桥接身份靠渠道识别码，不是用户登录态
- [x] canonical 出站状态是 `pending / sent / send_failed / unknown`
- [x] 桥接协议是三段式，`inflight` 不能直接 ack `delivered`
- [x] `unknown` 不自动重发
- [x] `MessageHubService.Push` 先落库，再进实例内 `hubStream`，并通知订阅者；`web_embed` 出站直接投递
- [x] `client_seq` 冲突改为顺延落库（提交 `8ec80b079`），幂等仍由平台消息身份决定
- [ ] 未验证：微信专用回调“先 200 后异步”之后的具体失败可见性
- [ ] 未验证：各官方渠道 sender 的 `Sent` / `Queued` 实现差异
- [ ] 未验证：桥接 registry 当前渠道清单与 15 渠道说法的增量（`54e55a826` 刚拆分过 bridge 扩展）
- [ ] 未动态验收：真实桥接客户端的端到端 delivered 比例（仓库记录微信 `personal_wx` 实测 45 条，属既有证据，不是本轮复测）

> 勾选表示已在代码中对照，不表示测试通过。
