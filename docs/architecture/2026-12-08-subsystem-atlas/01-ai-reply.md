# AI 回复链：架构逻辑图与数据流向控制图

- 代码基线：`hivemtk-user` HEAD `54e55a826c693e682e5db5fd8d35d9e056e97bbb`（工作树干净）
- 范围：客户消息进入后，从入站落库、防抖合并、策略门、有序生成、智能体编排、答案校验，到出站渲染、canonical 生命周期、官方发送器或桥接 outbox 的完整链路
- 不在范围：LLM 推理内部（模型、提示词工程细节）、管理端人工回复入口、知识库摄取
- 证据类型：静态代码阅读（函数级），未在本轮执行端到端动态验收。图是“控制流与数据流”的说明，不是测试通过证明

---

## 1. 一句话职责与边界

AI 回复链负责回答一个问题：**一条已经落库的客户消息，在满足全部策略与资源约束后，如何得到一条经过校验的 AI 答案，并最终变成一条可追踪、可重试、不可重复的对外发送记录。**

它有三个明确边界：

1. **入口不做 AI 决策**：入站服务只做幂等、持久化、登记与触发；真正的策略判断在触发层和编排层。
2. **生成与发送分离**：编排器产出答案并保存“AI 建议/出站消息”，发送出口由 `deliverAIResult` 和 `sendOutbound` 单独把关。
3. **“已处理”不等于“已回复”，更不等于“客户已收到”**：各层成功语义不同，见 §7。

---

## 2. 架构逻辑图

```mermaid
flowchart TB
  subgraph ENTRY["入口层"]
    WX["官方渠道回调<br/>wecom/feishu/telegram/<br/>whatsapp/qq/personal_wx/..."]
    BR["桥接入口<br/>POST /api/channelbus/gateway"]
    SX["SageX 客户端<br/>真实平台仍为 qq / personal_wx"]
    PL["平台 API / 管理端<br/>兼容旁路"]
  end

  subgraph INGRESS["入站与持久化"]
    II["InboxIngressService.HandleIngressMessage"]
    IDEM["msg_id 幂等<br/>findIngressEvent"]
    LOCK["人工锁会话"]
    INT["interceptInbound<br/>self echo / 去重"]
    FRAG["碎片检测<br/>errInboundFragmentDropped"]
    PERSIST["message_hub 落库<br/>persistMessageWithLeadEligibility"]
    REG["registerReplyMessage<br/>回复批次登记"]
    URF["新客未关注登记<br/>maybeRegisterNewUserUnfollowed"]
    UNREPLIED["HasUnrepliedCustomerMessage<br/>5 分钟窗口"]
  end

  subgraph TRIGGER["触发与合并"]
    DEB["triggerAIWithDebounce<br/>自适应窗口 / 最多 20 条 / 最长 30s<br/>SETNX gate + AfterFunc 内存定时器"]
    TFE["triggerAIForEvent"]
    POLICY["ResolveChannelAutoReplyPolicy<br/>账号必填 / 自动回复开关 /<br/>群开关 / @ 或 opt-in"]
    BATCH["claimReplyMessageBatch<br/>阈值 + scope 行锁 + lease"]
    MARK["markAIProcessingWithOwnership<br/>会话级 SETNX"]
    TIA["TriggerInboundAI"]
  end

  subgraph GATE["AI 触发的硬门"]
    DUP["eventID 重复"]
    SYS["平台系统通知"]
    SW["渠道 AI 开关"]
    BIND["桥接渠道需绑定智能体"]
    RATE["allowRate<br/>channel:account"]
    TG["TG 群成员未验证"]
  end

  subgraph ORDER["有序生成"]
    OD["dispatchAIGenerationInOrder<br/>client_seq > 0 时每会话串行<br/>队列 256，满则退化并发"]
    RAG["runAIGeneration"]
    SEM["replySem<br/>普通 5s / 商机 30s"]
    TO["AI timeout ≥ 60s<br/>默认 180s"]
    RETRY["最多 webhookMaxRetries"]
  end

  subgraph ORCH["SmartCSOrchestrator.HandleIncomingWithAgent"]
    SES["findOrCreateSession<br/>群: group:gid|sender<br/>私聊: session / oneID / userID / upsert"]
    CUS["ensureCustomerForSession<br/>IdentifyOrCreate best effort"]
    SAVE["saveInboundMessage<br/>5s 重复检查"]
    LEDGER["处置台账登记"]
    HUMAN["人工接管分支<br/>坐席在线或已有人工回复"]
    MAXC["maxAIConsecutive 上限"]
    EMO["紧急 / 投诉情绪"]
    KW["显式转人工关键词"]
    SEAT["坐席智能体覆盖渠道绑定"]
    FAQ["FAQ fastpath<br/>阈值命中直接返回<br/>noFastpath: 入参 / 非安全 / 已有历史答案"]
    ENG["engine.HandleWithAgent"]
    FALL["降级链<br/>L1 engine.Handle<br/>L2 规则 ai_fallback<br/>L3 转人工"]
    OUTGATE["答案出口门<br/>置信度 / definiteAnswer /<br/>knownIntent / safeIntent / 转人工"]
    GROUPGATE["CheckGroupReplyGate<br/>群输出硬门"]
    SAVEAI["saveOutboundMessage<br/>保存 AI 出站行"]
    CACHE["queueAnswerCacheWrite"]
    DRAFT["orderDraftProduce<br/>异步 10s"]
  end

  subgraph DELIVER["答案交付"]
    DAR["deliverAIResult<br/>最多 2 轮"]
    PROC["recordDecision<br/>NodeAIResult"]
    REPOL["重解析 reply policy<br/>enabled + AgentID 一致"]
    HLOCK["ConfirmHumanLockBeforeSend<br/>被接管则静默放弃"]
    DUPCHK["duplicate 且首轮<br/>NoFastpath 重生成一次"]
  end

  subgraph SEND["出站与发送"]
    SO["sendOutbound"]
    RDUPE["rejectDuplicateDeliveredReply<br/>同会话同文案已 delivered / pending"]
    ACC["resolveOutboundAccount<br/>+ authorizeOutboundSubmission"]
    RENDER["RenderForChannel<br/>只渲染一次"]
    CLAIM["agent_runtime.ClaimReply(eventID)"]
    LC["outboundLifecycle.Begin<br/>canonical pending 行"]
    CONSUME["replyBatch.consume"]
    QH["quiet hours<br/>enqueueDelayedOutbound"]
    SEL["outboundSenderFor<br/>官方 sender"]
    BRIDGE["桥接 outbox<br/>本地不可达 / 冲突检查"]
    PUSH["sender.Send"]
    SETTLE["outboundLifecycle.Settle<br/>pending / sent / send_failed / unknown"]
    RETRYQ["enqueueSendRetry 可重试失败"]
    RECHECK["RecheckUnrepliedAndTrigger<br/>异步补偿"]
  end

  subgraph EXIT["对外出口"]
    OFF["官方平台发送器"]
    OB["bridge outbox<br/>pending → inflight → committing → delivered"]
    CLIENT["deliver_outbox.py 或浏览器扩展<br/>真实客户端应用执行发送"]
    CUST["客户收到"]
  end

  WX --> II
  BR --> II
  SX --> BR
  PL --> II
  II --> IDEM
  IDEM --> LOCK
  LOCK -->|"人工锁: 只落库"| PERSIST
  LOCK -->|"无人工锁"| INT
  INT -->|"self echo: 丢弃"| PERSIST
  INT -->|"正常"| FRAG
  FRAG -->|"碎片: 按已处理返回"| REG
  FRAG -->|"完整"| PERSIST
  PERSIST --> REG
  REG --> URF
  URF --> UNREPLIED
  UNREPLIED -->|"有未回复且在窗口"| DEB
  UNREPLIED -->|"无未回复 / 超窗口"| PERSIST
  DEB --> TFE
  TFE --> POLICY
  POLICY --> BATCH
  BATCH --> MARK
  MARK --> TIA
  TIA --> DUP
  DUP -->|"重复"| PERSIST
  DUP -->|"新"| SYS
  SYS -->|"系统通知"| PERSIST
  SYS -->|"普通消息"| SW
  SW -->|"关闭"| PERSIST
  SW -->|"开启"| BIND
  BIND -->|"未绑定"| PERSIST
  BIND -->|"已绑定 / 不要求"| RATE
  RATE -->|"限流"| PERSIST
  RATE -->|"通过"| TG
  TG -->|"未验证"| PERSIST
  TG -->|"通过"| OD
  OD --> RAG
  RAG --> SEM
  SEM --> TO
  TO --> RETRY
  RETRY --> SES
  ORCH --> SES
  SES --> CUS
  CUS --> SAVE
  SAVE --> LEDGER
  LEDGER --> HUMAN
  HUMAN -->|"人工"| DAR
  HUMAN -->|"AI"| MAXC
  MAXC -->|"超限: 转人工"| DAR
  MAXC --> EMO
  EMO -->|"需转人工"| DAR
  EMO --> KW
  KW -->|"命中"| DAR
  KW --> SEAT
  SEAT --> FAQ
  FAQ -->|"命中"| SAVEAI
  FAQ -->|"未命中 / 记账失败"| ENG
  ENG -->|"失败"| FALL
  FALL -->|"仍失败"| DAR
  ENG -->|"成功"| OUTGATE
  OUTGATE -->|"转人工 / 低置信"| DAR
  OUTGATE -->|"通过"| GROUPGATE
  GROUPGATE -->|"未过: 不外发"| DAR
  GROUPGATE -->|"通过"| SAVEAI
  SAVEAI --> CACHE
  SAVEAI --> DRAFT
  SAVEAI --> DAR
  DAR --> PROC
  PROC --> REPOL
  REPOL --> HLOCK
  HLOCK -->|"被接管"| PERSIST
  HLOCK -->|"可发送"| SO
  DAR -->|"duplicate 首轮"| DUPCHK
  DUPCHK --> SO
  SO --> RDUPE
  RDUPE -->|"重复"| PERSIST
  RDUPE -->|"新"| ACC
  ACC --> RENDER
  RENDER --> CLAIM
  CLAIM -->|"claim 失败"| PERSIST
  CLAIM -->|"成功"| LC
  LC --> CONSUME
  CONSUME -->|"失败"| SETTLE
  CONSUME --> QH
  QH -->|"静默时段"| RETRYQ
  QH -->|"可发"| SEL
  SEL --> BRIDGE
  SEL --> PUSH
  BRIDGE --> OB
  PUSH --> SETTLE
  SETTLE -->|"pending 且可重试"| RETRYQ
  SETTLE -->|"settled"| RECHECK
  OFF --> CUST
  OB --> CLIENT
  CLIENT --> CUST
```

---

## 3. 端到端数据流向控制图

下图把同一条消息的时序展开。`alt` 分支只列会改变走向的硬门，省略纯日志分支。

```mermaid
sequenceDiagram
  autonumber
  participant C as 客户客户端
  participant G as 渠道网关 / 桥接
  participant I as InboxIngress
  participant D as Debounce
  participant T as Trigger
  participant Q as 会话有序队列
  participant R as runAIGeneration
  participant O as SmartCSOrchestrator
  participant E as AgentEngine
  participant L as deliverAIResult
  participant S as sendOutbound
  participant P as 官方发送器 / 桥接 outbox

  C->>G: 发送消息
  G->>I: webhook 或 channelbus gateway
  I->>I: msg_id 幂等 / 人工锁 / self echo / 碎片
  I->>I: message_hub 落库 + 回复批次登记
  alt 有未回复客户消息且在 5 分钟窗口
    I->>D: triggerAIWithDebounce
    D->>D: 自适应窗口 / pending 列表 / SETNX gate
    D->>T: 窗口到期后合并触发
  else 已回复 / 超窗口
    I-->>G: 200，不触发 AI
  end
  T->>T: 自动回复策略 / 账号 / 群 opt-in
  T->>T: claimReplyMessageBatch + markAIProcessing
  T->>T: TriggerInboundAI 硬门
  alt 渠道开关关闭 / 未绑定 / 限流 / TG 成员未验证 / 重复
    T-->>G: 200，不生成
  else 通过
    T->>Q: dispatchAIGenerationInOrder
    Q->>R: 每会话串行 runAIGeneration
    R->>R: verifyReplyAgent + replySem + timeout
    R->>O: HandleIncomingWithAgent
    O->>O: 会话 / 客户 / 入站消息 / 台账 / 人工接管
    O->>O: 情绪 / 关键词 / 坐席覆盖 / FAQ fastpath
    alt FAQ 命中
      O-->>R: 缓存答案
    else 需要 LLM
      O->>E: HandleWithAgent
      alt 成功
        E-->>O: answer + intent + confidence
      else 失败
        O->>E: L1 Handle 重试
        O->>O: L2 规则 ai_fallback
        O->>O: L3 兜底转人工
      end
    end
    O->>O: 出口门 + 群输出硬门 + 保存 AI 出站行
    O-->>R: result
    R->>L: deliverAIResult
    L->>L: 决策记录 / 策略复核 / 群门 / 人工锁
    alt NO_REPLY / 无答案 / 被人工接管 / 群不允许
      L-->>R: 放弃发送
    else 可发送
      L->>S: sendOutbound
    end
  end
  S->>S: 重复话术 / 账号 / 渲染 / ClaimReply
  S->>S: lifecycle.Begin canonical pending
  S->>S: replyBatch.consume / quiet hours
  alt 静默时段
    S->>S: enqueueDelayedOutbound
  else 立即发送
    S->>P: sender.Send
    P-->>S: Sent / Queued / 错误
    S->>S: lifecycle.Settle
  end
  alt 桥接 outbox
    P->>P: 客户端认领 inflight
    P->>P: commit 提交 committing
    P->>C: 真实客户端发送
    C-->>P: ack delivered
    P->>S: 回执栅栏确认
  else 官方发送器
    P->>C: 平台代发
  end
```

---

## 4. 出站状态机

### 4.1 canonical 出站行（`outboundLifecycle`）

```mermaid
stateDiagram-v2
  [*] --> pending: Begin 创建 canonical 行
  pending --> sent: Settle 且 sender 确认已发送
  pending --> pending: Settle 且可重试
  pending --> send_failed: Settle 且不可重试
  pending --> unknown: Settle 且结果不确定
  unknown --> [*]: 禁止自动重发，需人工核对
  send_failed --> [*]: 记录失败，人工或补偿处理
  sent --> [*]: 成功
```

`unknown` 的含义不是“失败”，而是“可能已经发出去”。自动重发会造成重复打扰，所以链路选择停下并留证据。

### 4.2 桥接三段式协议（protocol 4）

```mermaid
stateDiagram-v2
  [*] --> pending
  pending --> inflight: GET /outbox 认领<br/>写 claimed_at，租期 30s
  inflight --> committing: POST /outbox/commit<br/>取得发送权
  inflight --> failed: 客户端明确报告失败
  committing --> delivered: gateway action=ack<br/>且 7 字段完整复述
  committing --> unknown: 超时未回执
  inflight --> inflight: 重复拉取刷新 claimed_at
  delivered --> [*]
  failed --> [*]
  unknown --> [*]: 不自动重试
```

关键不变量：

- **inflight 不能直接 ack delivered**：服务端只接受 `committing`，这是防止“没发出去却标成功”的乐观锁。
- **回执必须完整复述本次认领的 7 个字段**：不完整的 ACK 判 `stale_claim`。
- **每次拉取都会刷新 `claimed_at`**：拉取与提交必须在同一次运行内完成。
- **空正文占位行跳过**：投出去客户会收到空消息。
- **抖音 / 小红书是 browser 模式**：脚本只输出待发清单，不伪造 delivered。

---

## 5. 控制门清单

| # | 控制点 | 位置 | 判定 | 不通过时的行为 |
|---|---|---|---|---|
| 1 | 入站幂等 | `HandleIngressMessage` | `(platform,account_id,msg_id,conversation_id,direction)` 已有记录 | 判重复，但仍登记回复批次 |
| 2 | 人工接管锁 | `HandleIngressMessage` | 会话是否被人工锁定 | 只落库、登记、疑似新客，绕过 AI |
| 3 | self echo / 去重 | `interceptInbound` | 是否自己发出的回声 / 重复 | 拦截后返回（非 self echo 仍落库） |
| 4 | 碎片 | `persistMessageWithLeadEligibility` | 碎片检测 | `errInboundFragmentDropped` 按已处理返回，不重试 |
| 5 | 未回复窗口 | `HasUnrepliedCustomerMessage` | 最后一条是客户消息且 5 分钟内 | 已回复或超窗口则不触发 AI |
| 6 | 防抖门 | `triggerAIWithDebounce` | 窗口 / 条数 / SETNX / 静默首条 | 合并等待或立即触发；缓存异常时立即触发 |
| 7 | 自动回复策略 | `ResolveChannelAutoReplyPolicy` | 是否允许；账号必须存在 | 跳过，不回落 default 账号 |
| 8 | 群 AI 许可 | `gatewayGroupAIAllowed` | 被 @ 或账号群开关 opt-in | 跳过 |
| 9 | 回复批次 | `claimReplyMessageBatch` | 达阈值且无活跃批次 | 未达阈值跳过；claim 出错不门控 |
| 10 | 会话处理所有权 | `markAIProcessingWithOwnership` | 会话级 SETNX | 未抢到则释放批次并跳过；缓存失败放行 |
| 11 | 渠道 AI 开关 | `TriggerInboundAI` | `channelHasAIAgentSwitch` + 账号开关 | 关闭则跳过 |
| 12 | 智能体绑定 | `TriggerInboundAI` | 桥接渠道且策略要求时必须已绑定 | 未绑定跳过 |
| 13 | 限流 | `allowRate` | `channel:account` 速率 | 超限跳过 |
| 14 | TG 群成员 | `tgGate.MemberUnverified` | 是否已验证 | 未验证跳过 |
| 15 | 生成前置 Agent 一致性 | `runAIGeneration` | 当前 reply policy / AgentID 与上下文一致 | 不一致放弃 |
| 16 | 并发信号量 | `replySem` | 普通 5s / 商机 30s | 超时或取消放弃，依赖下一条入站重试 |
| 17 | AI 超时 | `runAIGeneration` | ≥60s，默认 180s | 超时放弃 |
| 18 | 人工接管（生成中） | `maxAIConsecutive` / 情绪 / 关键词 | 是否应转人工 | 转人工分支 |
| 19 | 群输出硬门 | `CheckGroupReplyGate` | 群回复是否允许 | 未过则 `AIReplied=false`、清空回复、不外发 |
| 20 | 答案出口门 | 编排器 | 置信度 / definiteAnswer / knownIntent / safeIntent | 低置信转人工或不下结论 |
| 21 | 交付前策略复核 | `deliverAIResult` | reply policy 仍 enabled 且 AgentID 一致 | 直接退出 |
| 22 | 交付前人工锁 | `ConfirmHumanLockBeforeSend` | 会话是否已被接管 | 被接管则静默放弃（防抢答） |
| 23 | 重复话术 | `rejectDuplicateDeliveredReply` | 同会话同文案已 delivered / pending | 写 duplicate 审计，返回不可重试错误 |
| 24 | 回复认领 | `ClaimReply(eventID)` | 该事件是否已被认领 | 失败视为重复，返回 |
| 25 | 出站幂等 | `outboundLifecycle.Begin` | canonical 行是否已 sent / delivered / unknown | 已终态直接处理；unknown 禁止自动重发 |
| 26 | 账号授权 | `authorizeOutboundSubmission` | 账号是否有提交权限 | 不可重试失败 |
| 27 | 渲染 | `RenderForChannel` | 只渲染一次 | 卡片降级文本，overflow 打点 |
| 28 | 静默时段 | `enqueueDelayedOutbound` | 是否在 quiet hours | 延迟发送，保存最终 canonical 正文 |
| 29 | 桥接冲突 | `FindConflictingOutboundReply` | 同会话同文案是否已在桥接队列 | 查询失败按可重试入队；重复则写审计并拒绝 |

---

## 6. 失败与恢复边界

| 失败点 | 内存 / 持久 | 恢复方式 | 是否会丢 |
|---|---|---|---|
| 防抖定时器 | 内存 `AfterFunc` | 进程重启后 timer 消失 | 会：pending 列表若只在 Redis，可被下一次入站或恢复扫描再触发；timer 本身不持久 |
| AI 有序队列 | 内存 channel（每会话 256） | 队列满退化为并发，不丢 | 不丢，但可能乱序 |
| AI 生成失败 | 请求内 | `webhookMaxRetries`；仍失败依赖下一条入站或 `RecheckUnrepliedAndTrigger` | 可能延迟回复 |
| 出站可重试失败 | 持久 `enqueueSendRetry` / 延迟出站表 | 30s ticker、token 租约 | 不丢；`unknown` 不自动重发 |
| 桥接未 commit | 持久 outbox `inflight` | 租约超时后可被重新认领 | 不丢，但可能重复认领，靠 commit 栅栏防重复 delivered |
| 桥接 committing 超时 | 持久 outbox `committing` | 转 `unknown`，禁止自动重试 | 不丢，但可能停住等人工 |
| 回复批次 lease | 持久 scope 行 + lease token | lease 到期后可重新 claim | 不丢 |
| AI processing 标记 | Redis SETNX | 进程退出后未释放会阻塞同会话 | 可能短期卡住；缓存异常时 fail-open |
| EventBus 事件 | 内存队列 1024 | 无持久 ACK，满即丢 | 会丢；它是旁路，不承担主链可靠消费 |

---

## 7. 成功点语义（不要混用）

| 成功点 | 代码含义 | 不代表 |
|---|---|---|
| 入站上报 ACK | 渠道回调已 200 | AI 已处理、已回复 |
| `QueuedForAI` | 已进入防抖 / 触发链 | 已生成答案 |
| `ai_replied` | 编排器产出了可外发答案并保存 AI 出站行 | 已发送、已送达 |
| `answer_accepted` | `deliverAIResult` 接受了答案 | 客户已收到 |
| canonical `sent` | 发送器接受了出站请求 | 平台已送达（尤其桥接渠道） |
| 桥接 `delivered` | 客户端应用执行后回执并过 ACK 栅栏 | 客户已阅读 |
| 延迟表 `sent` | 延迟任务已交给发送器 | 同上 |

---

## 8. 代码索引

| 层 | 文件 | 关键函数 |
|---|---|---|
| 入站 | `user-server/internal/service/inbox_ingress.go` | `HandleIngressMessage`、`triggerAIForEvent`、`RecheckUnrepliedAndTrigger`、`markAIProcessingWithOwnership`、`withIngestLock` |
| 入站落库 | `user-server/internal/service/inbox_ingress_persist.go` | `persistMessageWithLeadEligibility`、`markTrustedLeadAnalysis` |
| 防抖 | `user-server/internal/service/ai_debounce.go` | `triggerAIWithDebounce` |
| 有序队列 | `user-server/internal/service/ai_order_dispatch.go` | `dispatchAIGenerationInOrder` |
| AI 触发 | `user-server/internal/service/webhook_ai.go` | `shouldTriggerAI`、`triggerAIForEvent` 上游、`TriggerInboundAI`、`triggerSmartOrchestrator`、`runAIGeneration` |
| 答案交付 | `user-server/internal/service/webhook_ai_result.go` | `deliverAIResult` |
| 编排 | `user-server/internal/service/smart_cs_orchestrator.go` | `HandleIncomingWithAgent` |
| 出站 | `user-server/internal/service/webhook_outbound.go` | `sendOutbound` |
| 出站生命周期 | `user-server/internal/service/outbound_lifecycle.go` | `Begin`、`Settle` |
| 批次 | `user-server/internal/service/inbox_reply_message_batch.go` | `registerReplyMessage`、`claimReplyMessageBatch`、`consume` |
| 桥接口 | `user-server/internal/service/inbox_ingress_outbound.go` | `ClaimPendingOutbound`、`AckOutboundDeliveredDetailedFenced`、`ReconcileUnknownOutbound` |
| 桥接下行客户端 | `scripts/bridge/deliver_outbox.py` | pull → commit → ack |
| 路由 | `user-server/internal/router/channelbus_wiring_test.go` 固定断言 | `GET /api/channelbus/outbox`、`POST /outbox/commit`、`POST /outbox/ack`、`POST /gateway` |

---

## 9. 自检对照清单

写这份图时逐项回对代码，结论如下：

- [x] 入站幂等键是 `(platform,account_id,msg_id,conversation_id,direction)`，不是单独 `msg_id`；`client_seq` 冲突会顺延而不是丢消息（提交 `8ec80b079`）
- [x] 人工锁会话在入站处就绕过 AI，而不是等到生成后再判断
- [x] 防抖最多 20 条、最长 30 秒，按 `client_seq` 排序；定时器在内存，不持久
- [x] `triggerAIForEvent` 缺 `account_id` 时直接跳过，禁止回落 default 账号
- `triggerAIForEvent` 的账号门与群门顺序：先策略、账号、自动回复，再群 opt-in 与 @ 判断，然后批次与处理所有权
- [x] 有序队列只在 `client_seq > 0` 时启用；队列满退化为并发，选择“宁可乱序不丢”
- [x] `replySem` 普通 5 秒、商机 30 秒；AI 超时最低 60 秒、默认 180 秒
- [x] 编排器在 engine 失败时有 L1/L2/L3 三级降级，而不是直接失败
- [x] 群输出硬门在保存 AI 出站行之前；未过门时不保存、不外发
- [x] `deliverAIResult` 在发送前重新确认 reply policy 与人工锁
- [x] `sendOutbound` 的 canonical 状态只有 `pending / sent / send_failed / unknown`
- [x] 桥接协议是三段式，`inflight` 直接 ack `delivered` 会被拒绝
- [ ] 未验证：各渠道 sender 的 `Sent` 与 `Queued` 具体实现差异（需要按渠道逐个读 sender）
- [ ] 未验证：quiet hours 的时区来源与跨天边界（读配置解析处再确认）
- [ ] 未验证：`webhookMaxRetries` 的实际默认值与总耗时上界（读配置默认值再确认）
- [ ] 未动态验收：整链在真实渠道上的端到端时延与成功率

> 说明：勾选项表示“已在代码中对照”，不表示测试通过；未勾选项是下一轮需要补的证据。
