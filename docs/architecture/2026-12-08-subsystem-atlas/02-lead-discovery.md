# 线索发掘链：架构逻辑图与数据流向控制图

- 代码基线：`hivemtk-user` HEAD `54e55a826c693e682e5db5fd8d35d9e056e97bbb`（工作树干净）
- 范围：客户消息落库后的线索资格标记、入队、持久分析周期、上下文冻结、三路检测、ReAct 取证、判定与校验、归档/商机副作用、线索通知 outbox 与投递
- 不在范围：线索管理页面、旧线索导入、通知渠道自身的账号配置
- 证据类型：静态代码阅读（函数级），未在本轮执行端到端动态验收

---

## 1. 一句话职责与边界

线索发掘链回答的问题是：**一条客户消息，是否值得作为线索、以什么证据和分数判定、判定结果如何幂等地变成客户标签、线索记录和商机，并在不重复打扰的前提下通知到负责人。**

它不是“关键词命中即线索”。真正的判定是一个有租约、有心跳、有冻结快照、有证据完整性要求、可降级但降级即拒绝的流水线。

三个边界：

1. **资格在入口标记，判定在周期内完成**：入口只写 `analysis_eligible` 与账号，不在入站请求里跑 LLM。
2. **周期是持久状态机**：`Register → Claim（阈值 + 租约）→ Complete → 副作用`；进程崩溃后靠 `Release/Abandon` 与 PendingEffects 收敛。
3. **判定与副作用分离**：`Complete` 先落判定记录，归档、商机、通知是之后可重放的幂等副作用。

---

## 2. 架构逻辑图

```mermaid
flowchart TB
  subgraph ENTRY["入站与资格"]
    MSG["客户消息已落库<br/>inbox_ingress_persist"]
    TRUST["markTrustedLeadAnalysis<br/>trustedLive / inbound / 非 AI /<br/>客户发送人 / 方向可信 / 非 notice /<br/>非跳过 / 内容与 ID 完整 /<br/>account 非 default / visibility 已知 /<br/>非桥接历史 / 非 untrusted/backfill /<br/>时间窗口内"]
    GATE["账号消息门<br/>Decide(AccountMessageLead)"]
    EXTRA["hub.Extra<br/>analysis_eligible=true<br/>analysis_account_id"]
    PROC["LeadDiscovery.Process<br/>注入 scope"]
    SHARED["ConversationContext CAS<br/>群成员角色三轴回填 / 链路备注"]
    ENQ["LeadMining.Enqueue<br/>仅 inbound 非 AI 文本"]
    BRIDGE["ProcessBridgeLead<br/>桥接线索任务"]
  end

  subgraph QUEUE["内存队列与工作池"]
    Q["queue 容量 8192<br/>满则丢弃新消息并告警"]
    QF["enqueueFresh<br/>满则挤掉最老一条"]
    W["4 个 worker<br/>RECOVER 循环"]
    SCOPE["系统租户取行<br/>tenant.OnlyTenant"]
  end

  subgraph CYCLE["持久分析周期 lead_analysis_cycle"]
    PC["processCycle<br/>校验租户 / hub / inbound 非 AI 文本"]
    PE["PendingEffects 补做<br/>上次 Complete 后未完成的副作用"]
    RES["解析规则与配置<br/>LeadRuleService.Resolve<br/>configResolver.Resolve"]
    REG["cycleRepo.Register(identity, hubID)"]
    CLAIM["Claim(identity, threshold, lease, policyJSON)<br/>未达阈值或已有活跃周期则返回 nil"]
    LEASE["lease 10min<br/>heartbeat 30s<br/>retry 5min<br/>edition retry 30s<br/>upstream retry 15min"]
    FROZEN["冻结 policy 复核<br/>AgentID 一致 / Config 与 Rule 非空"]
    SNAP["反序列化 SnapshotJSON"]
    HB["心跳 goroutine<br/>Renew 30s<br/>失败取消主 ctx"]
  end

  subgraph CONTEXT["上下文冻结 lead_analysis_context"]
    BLD["buildLeadAnalysisContext<br/>校验 identity / namespace /<br/>CycleMessageIDs 规范十进制去重 /<br/>逐行范围与可见性校验"]
    CURR["当前消息 = CycleMessageIDs 最后一条"]
    IDENT["DeriveScopeIdentity<br/>LLMConversationID / ScopeHash / BusLLMSessionID"]
    PAYLOAD["每行编码<br/>hub:id / source id / text / sender /<br/>direction / sent_at / 低信任元数据"]
    VIEW["ContextView<br/>Current + Recent + Provenance + Participants"]
    ATTACH["attachLeadSharedContext<br/>同租户才接受<br/>群成员角色统计"]
  end

  subgraph JUDGE["判定编排 lead_analysis_budget"]
    SPLIT["按字节预算分块<br/>不可截断"]
    DET["三路检测并行<br/>keyword / semantic / llm"]
    HITS["validateLeadAnalysisHits<br/>证据完整 / 命中只引用本块 /<br/>任一路 incomplete 或 degraded 即拒绝"]
    CHUNK["judgeLeadAnalysisChunk<br/>ReAct 取证 + 系统提示 + Judge"]
    MERGE["两两归并树<br/>父 summary = 两子节点 JSON<br/>digest = hash(子 digest)<br/>每层再判定"]
    COVER["coverage manifest<br/>每块 message_ids + digest"]
    FINAL["最终 jctx 重置为全量<br/>附加 frozen_chunk_coverage"]
  end

  subgraph REACT["ReAct 取证 lead_react"]
    R1["最多 3 轮<br/>总预算默认 90s"]
    TOOL["只读工具白名单<br/>query_customer_360<br/>query_historical_leads"]
    LEDGER["Ledger Plan / Settle<br/>成功 confirmed / 失败 unknown"]
    OBS["观测截断<br/>每条 2000 runes / 总 4000"]
    DEG["超轮 / 超时 / 非法响应 /<br/>未知工具 / 工具失败<br/>→ typed degraded"]
  end

  subgraph VALIDATE["判定校验"]
    V1["非 nil / 非 Degraded"]
    V2["score 0..100"]
    V3["Reason 非空"]
    V4["Confidence 0..1 且有限"]
    V5["ReAct 非降级"]
    V6["EvidenceComplete"]
  end

  subgraph COMMIT["提交与副作用"]
    POST["完成后再次 gate.Decide<br/>仍启用 / AgentID 相同 / Account.ID 不变"]
    REC["leadCycleJudgementRecord<br/>LeadMiningJudgement + result JSON"]
    COMPLETE["cycleRepo.Complete(record, resultJSON)"]
    APPLY["applyLeadCycleResult"]
    ELIG["leadSideEffectsEligible<br/>IsLead / score >= min / 非 Degraded /<br/>证据完整 / ReAct 非降级"]
    BELOW["ApplyEffect below_threshold<br/>空操作 + FinishEffects"]
    ARCH["archiveLeadCycle<br/>幂等副作用"]
    OPP["convertLeadCycleOpportunity<br/>幂等副作用"]
    FIN["FinishEffects"]
  end

  subgraph ARCHIVE["归档与商机"]
    CUST["resolveLeadCycleCustomer<br/>私聊 platform+sender<br/>群聊 tenant+platform+account+group<br/>查不到则创建"]
    TAGS["合并标签写客户"]
    ACC["lead:<canonicalAccount>:<br/>leadDemandKey(platform, sender, role)"]
    FIND["FindByTypeAndAccount"]
    STATUS["classifyLeadStatus<br/>高分且证据完整 → new<br/>否则 candidate"]
    CLUE["构造 Clue<br/>score / is_opportunity / evidence /<br/>owner / group / source hit ids"]
    UPSERT["新建 Create<br/>已有 UpdateByID + promoteStatus 只升不降"]
    NOTIFY_CHECK{"新建且 new<br/>或 candidate 被提升?"}
    CONV["ConvertFromClue<br/>同 account 校验"}
  end

  subgraph NOTIFY["通知 outbox lead_notify"]
    ENQOWNER["EnqueueOwner / NotifyOwner"]
    ROUTES["ListByChannelAccount<br/>按账号渠道过滤去重"]
    FALL["fallbackAccountRoute<br/>账号 → 渠道 → 租户"]
    RECIP["收件人 = route.NotifyUserIDs<br/>空则账号 OwnerUserIDs"]
    TYPES["通知类型<br/>空则默认 in_app"]
    CARD["buildLeadNotifyCard<br/>标题 / 正文 / 短链"]
    MASK["maskLeadNotifySummary<br/>手机号 / 邮箱 / 微信号"]
    OUTBOX["LeadNotifyOutbox<br/>幂等键 tenant+clue+event+recipient+type"]
    WORKER["LeadNotifyWorker<br/>每 5s RunOnce"]
    CLAIMN["ReclaimStaleSending 5min<br/>ClaimDueForUpdate 100"]
    AUTH["authorizeItem"]
    SENDER["sender.Send<br/>in_app / telegram / feishu / wecom"]
    MARK["MarkDelivered<br/>markClueNotified 只推 candidate/new"]
    RETRY["retry / ScheduleRetry 退避<br/>或 exhausted"]
    RECEIPT["receipt_unknown<br/>送达但状态写失败"]
  end

  subgraph RECOVERY["恢复"]
    RLOOP["recoverLeadLoop 每 10s"]
    LATEST["RecoveryLatest 64<br/>enqueueFresh"]
    PAGE["RecoveryPage 256<br/>系统作用域分页"]
    BRW["BridgeLeadWorker<br/>durable bridge_lead_task<br/>单租户单执行 / 1min claim / 20s 处理"]
  end

  MSG --> TRUST
  TRUST --> GATE
  GATE -->|"启用且拿到 Account"| EXTRA
  EXTRA --> PROC
  GATE -->|"未启用 / 出错"| ENQ
  PROC --> SHARED
  SHARED --> ENQ
  BRIDGE --> PROC
  ENQ --> Q
  Q --> W
  W --> SCOPE
  SCOPE --> PC
  PC --> PE
  PE --> RES
  RES --> REG
  REG --> CLAIM
  CLAIM -->|"未达阈值 / 活跃"| W
  CLAIM -->|"获得周期"| LEASE
  LEASE --> FROZEN
  FROZEN --> SNAP
  SNAP --> BLD
  SNAP --> HB
  BLD --> CURR
  BLD --> IDENT
  BLD --> PAYLOAD
  PAYLOAD --> VIEW
  VIEW --> ATTACH
  ATTACH --> SPLIT
  SPLIT --> DET
  DET --> HITS
  HITS --> CHUNK
  CHUNK --> R1
  R1 --> TOOL
  TOOL --> LEDGER
  LEDGER --> OBS
  OBS -->|"降级"| DEG
  CHUNK --> MERGE
  MERGE --> COVER
  COVER --> FINAL
  FINAL --> V1
  V1 --> V2
  V2 --> V3
  V3 --> V4
  V4 --> V5
  V5 --> V6
  V6 -->|"通过"| POST
  V6 -->|"失败"| W
  POST -->|"策略已变"| W
  POST --> REC
  REC --> COMPLETE
  COMPLETE --> APPLY
  APPLY --> ELIG
  ELIG -->|"不满足"| BELOW
  ELIG -->|"满足"| ARCH
  ARCH --> OPP
  OPP --> FIN
  ARCH --> CUST
  CUST --> TAGS
  TAGS --> ACC
  ACC --> FIND
  FIND --> STATUS
  STATUS --> CLUE
  CLUE --> UPSERT
  UPSERT --> NOTIFY_CHECK
  NOTIFY_CHECK -->|"是"| ENQOWNER
  NOTIFY_CHECK -->|"否"| FIN
  ENQOWNER --> ROUTES
  ROUTES -->|"无"| FALL
  ROUTES --> RECIP
  FALL --> RECIP
  RECIP --> TYPES
  TYPES --> CARD
  CARD --> MASK
  MASK --> OUTBOX
  OUTBOX --> WORKER
  WORKER --> CLAIMN
  CLAIMN --> AUTH
  AUTH -->|"通过"| SENDER
  AUTH -->|"拒绝"| RETRY
  SENDER --> MARK
  SENDER -->|"失败"| RETRY
  SENDER -->|"状态写失败"| RECEIPT
  RLOOP --> LATEST
  RLOOP --> PAGE
  LATEST --> QF
  PAGE --> Q
  BRW --> PROC
```

---

## 3. 端到端数据流向控制图

```mermaid
sequenceDiagram
  autonumber
  participant M as 客户消息
  participant I as InboxIngress
  participant G as 账号消息门
  participant Q as 线索队列
  participant W as Worker
  participant C as 分析周期
  participant D as 三路检测
  participant X as ReAct
  participant J as Judge
  participant A as 归档副作用
  participant N as 通知 outbox
  participant S as 通知发送

  M->>I: 已落库
  I->>G: Decide(AccountMessageLead)
  alt 启用且 Account 有效
    G-->>I: scope + Account
    I->>I: hub.Extra 标记 eligible
    I->>Q: Enqueue
  else 未启用 / 出错
    G-->>I: 拒绝
    I->>Q: 仍入队（周期内再判）
  end
  Q->>W: 取消息 ID
  W->>W: 系统作用域取行 + 租户绑定
  W->>C: processCycle
  C->>C: 先补 PendingEffects
  C->>C: 解析规则 / 配置
  C->>C: Register + Claim（阈值 + 10min 租约）
  alt 未达阈值 / 已有活跃周期
    C-->>W: 返回 nil
  else 获得周期
    C->>C: 复核冻结 policy
    C->>C: 构建冻结快照上下文
    C->>C: 启动 30s 心跳
    C->>C: 按字节预算分块
    loop 每块
      C->>D: 并行 keyword / semantic / llm
      D-->>C: 三路证据
      C->>C: 校验证据完整性与引用范围
      C->>X: ReAct 只读取证（≤3 轮，90s）
      X-->>C: evidence / degraded
      C->>J: 分块判定
      J-->>C: 分块结果
    end
    C->>C: 两两归并 + coverage manifest
    C->>J: 根节点最终判定
    J-->>C: 判定 JSON
    C->>C: 校验 score / reason / confidence / 非降级
    alt 校验失败或心跳失败
      C-->>W: Release（5min 或 30s/15min）
    else 通过
      C->>C: 完成后再查策略是否仍一致
      alt 策略已变
        C-->>W: Abandon
      else 一致
        C->>C: Complete 落判定记录
        C->>A: applyLeadCycleResult
        alt 证据/分数不足
          A->>A: below_threshold + FinishEffects
        else 足额
          A->>A: archive（客户、标签、Clue）
          A->>A: opportunity 转换
          A->>N: EnqueueOwner（仅新建 new 或 candidate 被提升）
          N->>N: 路由 / 收件人 / 卡片 / PII 掩码 / 幂等 outbox
        end
      end
    end
  end
  N->>S: Worker 每 5s 拉取到期项
  S->>S: claim token + authorize + send
  alt 成功
    S->>S: 投递历史 + MarkDelivered + 推进线索状态
  else 可达失败
    S->>S: retry 退避或 exhausted
  else 已送达但状态写失败
    S->>S: receipt_unknown
  end
```

---

## 4. 周期与线索状态机

### 4.1 分析周期

```mermaid
stateDiagram-v2
  [*] --> registered: Register(identity, hubID)
  registered --> claimed: Claim 成功<br/>阈值达标 + 无活跃周期<br/>lease 10min
  registered --> [*]: 未达阈值 / 已有活跃周期
  claimed --> heartbeat: 每 30s Renew
  heartbeat --> claimed: Renew 成功
  heartbeat --> abandoned: Renew 失败<br/>取消主 ctx
  claimed --> completed: 判定通过 + Complete
  claimed --> released: 可重试错误<br/>retryAfter 5min / 30s / 15min
  claimed --> abandoned: 策略变化 / 不可重试
  completed --> effects_pending: 副作用未完成
  effects_pending --> completed: PendingEffects 补做
  completed --> [*]
  released --> [*]: 下一轮可重新 Claim
  abandoned --> [*]
```

### 4.2 线索状态（只升不降）

```mermaid
stateDiagram-v2
  [*] --> candidate: 判定为线索但未达高分/证据不完整
  candidate --> new: 高分且证据完整
  new --> notified: 通知已真实送达
  candidate --> notified: 通知已送达且状态被提升
  notified --> following
  following --> qualified
  qualified --> converted
  converted --> won
  new --> ignored: 终态
  candidate --> invalid: 终态
  following --> lost: 终态
```

优先级：`candidate(0) < new(1) < notified(2) < following(3) < qualified(4) < converted/won(5) < ignored/invalid/lost(6，终态)`。未知状态按 `new` 处理；更新只升不降。

### 4.3 通知 outbox

```mermaid
stateDiagram-v2
  [*] --> pending: Enqueue（幂等键）
  pending --> sending: ClaimByIDForDelivery<br/>claim token
  sending --> delivered: sender 成功 + 历史写入 + 状态更新
  sending --> receipt_unknown: 已送达但状态/历史写失败
  sending --> retry: 失败且 attempts < max
  retry --> pending: ScheduleRetry 退避
  sending --> exhausted: attempts >= max
  sending --> authorization_denied: 权限拒绝
  delivered --> [*]
  receipt_unknown --> [*]
  exhausted --> [*]
  authorization_denied --> [*]
```

---

## 5. 控制门清单

| # | 控制点 | 位置 | 判定 | 不通过时 |
|---|---|---|---|---|
| 1 | 线索资格 | `markTrustedLeadAnalysis` | trustedLive、非 notice、inbound、非 AI、客户发送人、方向可信、非跳过、内容/ID 完整、account 非 default、visibility 已知、非桥接历史、非 untrusted/backfill、时间窗口 | 不写 `analysis_eligible` |
| 2 | 账号消息门 | `Decide(AccountMessageLead)` | 账号策略是否启用 | 入口拒绝；周期内未启用直接返回 |
| 3 | 版本未确认 | `processCycle` | 账号未命中且版本未确认 | `errLeadAnalysisEditionPending`，30 秒后可重试 |
| 4 | 规则/配置 | `Resolve` + `Resolve` | 是否禁用 | 返回，不建周期 |
| 5 | 阈值与互斥 | `Claim` | 达阈值且无活跃周期 | 返回 nil |
| 6 | 冻结策略一致 | 周期内 | AgentID 与当前一致、Config/Rule 非空 | Abandon |
| 7 | 快照范围 | `buildLeadAnalysisContext` | 同租户、平台、账号、群、可见性、方向、未删除 | 构建失败，周期不判定 |
| 8 | 证据完整性 | `validateLeadAnalysisHits` | 三路均完整且未降级、命中只引用本块 | 拒绝该块 |
| 9 | ReAct 降级 | `runLeadReactLoop` | 轮数、超时、响应、工具、参数、预算 | typed degraded，判定失败 |
| 10 | 判定结果 | 周期内 | 非 nil、非 Degraded、score 0..100、Reason 非空、Confidence 有限、ReAct 非降级 | Release |
| 11 | 心跳 | 周期内 | 30 秒 Renew | 取消主 ctx，Abandon |
| 12 | 完成后策略复核 | 周期内 | 仍启用、AgentID 相同、Account.ID 不变 | 不提交结果 |
| 13 | 副作用资格 | `leadSideEffectsEligible` | IsLead、score ≥ min、非 Degraded、证据完整、ReAct 非降级 | `below_threshold` 空操作 |
| 14 | 客户解析 | `resolveLeadCycleCustomer` | 私聊/群聊身份键 | 查不到则创建 |
| 15 | 线索去重 | `FindByTypeAndAccount` | 同 account | 已有则更新并只升不降 |
| 16 | 通知触发 | 归档后 | 新建且 new，或 candidate 被提升 | 不发通知 |
| 17 | 通知路由 | `selectLeadNotifyRoutes` | 账号/渠道匹配；无则三级 fallback | 写 `no_route` 审计并报错 |
| 18 | 收件人 | 路由 + 账号 owner | 非空且为合法用户 ID | 写 `no_recipient` |
| 19 | 发送账号 | 路由 / target 前缀 | 外部渠道必须有账号 | 写 `no_target` |
| 20 | 通知幂等 | `IdempotencyKey` | tenant+clue+event+recipient+type | 已存在则按状态决定成功/继续/报错 |
| 21 | 通知权限 | `authorizeItem` | 模块门 | `authorization_denied` + exhausted |
| 22 | 回执状态 | `MarkDelivered` | 历史与状态是否写成功 | 写失败转 `receipt_unknown` |
| 23 | 桥接线索任务 | `BridgeLeadWorker` | 租约、权限、hub 时间 | `unknown/skipped`，unknown 不自动重放 |

---

## 6. 失败、降级与恢复

| 失败点 | 持久性 | 行为 | 是否丢 |
|---|---|---|---|
| 内存队列满 | 内存 | 丢弃新消息并告警；恢复扫描用 `enqueueFresh` 挤最老 | 入口消息仍在 `message_hub`，可由恢复扫描补 |
| Worker 崩溃 | 内存 | `recoverLeadLoop` 每 10s 补最新 64 + 分页 256 | 不丢，延迟处理 |
| 判定失败 | 周期持久 | `Release(retryAfter)`：默认 5min，版本 30s，上游 15min | 不丢，重试 |
| 心跳失败 | 租约持久 | 取消主 ctx，`Abandon` | 本周期放弃，可重建 |
| 进程崩溃 | 租约持久 | 10 分钟后租约过期，可重新 Claim | 不丢，但可能重复判定（幂等副作用兜底） |
| `Complete` 后副作用失败 | `PendingEffects` 持久 | 下一轮先补做 | 不丢 |
| 通知发送失败 | outbox 持久 | 退避重试，超过上限 exhausted | 不丢，但可能停在 exhausted |
| 通知已送达、状态写失败 | outbox 持久 | `receipt_unknown`，不盲目重发 | 可能重复通知的窗口被显式标记 |
| 桥接任务 unknown | `bridge_lead_task` 持久 | 不自动重放 | 需要人工确认 |
| ReAct 降级 | 请求内 | 判定失败而不是带降级证据通过 | 不产生低质量线索 |

设计取向：**宁可重试或停下，也不带着不完整证据产出线索**。`EvidenceComplete` 是硬条件，不是提示。

---

## 7. 代码索引

| 主题 | 文件 | 关键函数 |
|---|---|---|
| 入站资格 | `user-server/internal/service/inbox_ingress_persist.go` | `markTrustedLeadAnalysis` |
| 桥接入口 | `user-server/internal/service/inbox_ingress.go` | `ProcessBridgeLead` |
| 发现与入队 | `user-server/internal/service/lead_discovery.go` | `Process` |
| 队列与 worker | `user-server/internal/service/lead_mining.go` | `Enqueue`、`enqueueFresh`、`NewLeadMiningService`、`recoverLeadLoop` |
| 分析周期 | `user-server/internal/service/lead_analysis_cycle.go` | `processCycle`、`Claim`、`Complete`、`Release`、`Abandon` |
| 上下文 | `user-server/internal/service/lead_analysis_context.go` | `buildLeadAnalysisContext`、`attachLeadSharedContext` |
| 预算与分块 | `user-server/internal/service/lead_analysis_budget.go` | `judgeLeadAnalysisContext`、`judgeLeadAnalysisChunk`、`splitLeadAnalysisContext` |
| 三路检测 | `user-server/internal/service/lead_detect.go` | `LeadDetectionService.Run` |
| ReAct | `user-server/internal/service/lead_react.go` | `runLeadReactLoop` |
| 判定器 | `user-server/internal/service/lead_judge_context.go` | `dispatcherJudge.JudgeWithContext` |
| 归档 | `user-server/internal/service/lead_analysis_archive.go` | `applyLeadCycleResult`、`archiveLeadCycle`、`promoteStatus` |
| 商机 | `user-server/internal/service/lead_analysis_opportunity.go` | `convertLeadCycleOpportunity` |
| 通知编排 | `user-server/internal/service/lead_notify.go` | `EnqueueOwner`、`notifyOwner`、`enqueueAndAttempt`、`processClaimed`、`LeadNotifyWorker.RunOnce` |
| 通知运行时 | `user-server/internal/app/lead_notify_runtime_wiring.go` | `InitLeadNotifyRuntime` |
| 恢复 | `user-server/internal/service/lead_analysis_recovery.go` | `recoverLeadMessages` |
| 桥接任务 | `user-server/internal/service/bridge_lead_worker.go` | `RunTenant`、`Start` |
| 规则/配置 API | `user-server/internal/router/content_routes.go`、`lead_routes.go` | `/manage/lead-mining-agents` 为规则唯一写入口 |

---

## 8. 自检对照清单

- [x] 入口只标记资格，不在入站请求内跑判定；`LEAD_MINING_DISABLED` 时不写资格标记
- [x] 队列容量 8192、4 个 worker；普通入队满丢弃，恢复路径挤最老
- [x] 周期有 10 分钟租约与 30 秒心跳；心跳失败会取消主判定
- [x] `Claim` 同时做阈值判断与互斥，避免同账号会话并发判定
- [x] 判定前冻结 policy 与快照；上下文逐行做租户、平台、账号、群、方向、可见性校验
- [x] 长上下文按字节预算分块，不可截断；块结果用两两归并树收敛，并保留 coverage manifest
- [x] 三路检测并行，任一路 incomplete/degraded 即拒绝该块
- [x] ReAct 只允许两个只读工具，观测有截断，降级是 typed outcome
- [x] 判定必须非降级、分数在 0..100、理由非空、置信度有限
- [x] `Complete` 之后才做归档、商机、通知；`PendingEffects` 可补做
- [x] 线索状态只升不降；通知只在新建 `new` 或 `candidate` 被提升时发
- [x] 通知 outbox 有幂等键、claim token、权限门、退避与 `receipt_unknown`
- [x] `in_app`、`telegram`、`feishu`、`wecom` 各有明确 sender；wecom 走应用消息而不是外部联系人
- [x] 桥接线索任务 unknown 不自动重放
- [ ] 未验证：`classifyLeadStatus` 的“高分”具体阈值来源（配置默认值）
- [ ] 未验证：`promoteStatus` 对终态的精确短路条件（逐分支再读）
- [ ] 未验证：通知路由“按渠道去重”时多渠道同账号的取舍顺序
- [ ] 未动态验收：真实模型下三路检测与 ReAct 的时延分布、token 成本
- [ ] 未动态验收：outbox 在进程重启、重复 claim 下的最终一致性

> 勾选表示已在代码中对照，不表示测试通过；未勾选项是下一轮要补的证据。
