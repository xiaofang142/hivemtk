# 三类智能体工作流程与架构逻辑审计

- 审计日期：2026-12-17
- 被审计基线：`hivemtk-user` `master` `5a1e44dd0`（`test(retention): 补齐消息清理服务测试会话表夹具`）
- 范围：自动回复（`reply`）、线索发现（`lead`）、客户画像（`profile`）三类智能体的端到端流程、架构边界、控制门、状态机、数据一致性、可恢复性、观测与质量闭环，以及和行业通用方案的对照
- 证据方式：静态阅读代码、模型、路由、前端页面和仓库设计文档；对照 Intercom、Zendesk、Salesforce、HubSpot、Twilio Segment、NIST、OWASP 的公开资料。未在本轮重跑全量动态验收或线上灾备演练
- 不在范围：渠道协议细节、知识库摄取、具体模型效果调参、历史数据评测

---

## 1. 执行摘要

三类智能体已经形成**统一入站总线 + 账号策略门 + 独立异步模块 + 出站/副作用收据**的共同骨架，并且在三个方向上各有一套面向生产问题的“强约束实现”：

| 模块 | 已具备的强项 | 当前主要缺口 |
|---|---|---|
| 自动回复 | 入站幂等、防抖、会话串行、人工接管、FAQ 快路径、模型降级、群隐私守卫、canonical 出站生命周期、回复授权与派发状态机 | 新场景授权链路只在 `enforce` 生效；授权判定是关键词/主题子串，不是完整语义场景；策略默认 `observe`，且后台没有策略管理页面；澄清后续消息判定存在边界风险 |
| 线索发现 | 持久分析周期、租约/心跳/失败隔离、冻结上下文、三路检测 + ReAct 取证、两层判定、证据/阈值/有效期门、按主体分批、幂等副作用重放、通知 outbox | 观察模式下完全走旧链路；通知事件身份仍以 `clue_id` 为准而非稳定的需求事件；归档副作用跨多张表但非单事务；单主体批次内的多需求不拆分会话风险仍在；失败恢复和切流前置校验弱于设计契约 |
| 客户画像 | 按主体分批、严格结构化输出、自证据校验、触发消息边界、词汇版本/建议标签、事务内提交画像与进度、同客户跨群合并、模型不可用观测、失败分级 | 观察模式下仍走旧画像链路（含无证据标签风险）；证据路径的主体进度读取失败被忽略；批次提交失败未显式安排重试；切流准备校验形同空壳；策略管理无 UI；旧路径与新路径长期并存增加双写/漏写认知成本 |

**总体结论：**

1. 三类智能体不是“能力缺失”，而是**“新质量架构已实现、但默认未接管；旧链路仍可产出正式业务结果”**。当前系统的真实行为取决于每个账号、每个模块的 `agent_quality_policies.mode`，而默认值是 `observe`，新特性只有在管理员通过 API 把策略从 `observe → paused → enforce` 后才会真正生效。见 P0-1。
2. 新架构的可靠性设计明显高于常见 SaaS 开箱能力：线索侧有冻结快照、证据完整性、ReAct 预算、租约和 outbox；画像侧有事务提交、按主体进度、证据哈希、同客户并发合并；回复侧有 canonical 出站状态机、群隐私守卫和派发状态。但**切流准备校验、策略运营入口、通知事件幂等、副作用原子性、失败重试调度**还没有达到设计文档所声明的闭环。见 P0/P1。
3. 行业头部方案（Intercom Fin、Zendesk AI、Salesforce Agentforce）把竞争点放在**可配置的场景/升级规则、人工介入（Human in the Loop）、知识检索与评测闭环、近实时可观测性**；数据平台方案（HubSpot Lead Scoring、Salesforce Data 360、Twilio Segment）把线索/画像能力放在**身份解析、fit+intent 评分、统一档案、同意与数据治理**上。HiveMtk 的“证据可追溯 + 业务副作用幂等”方向上更硬核，下一步应补的是**运营化、默认可管控、统一策略控制面和可验证的发布/回滚流程**，而不是继续堆叠单点智能体逻辑。

---

## 2. 共同架构与数据流

### 2.1 共同骨架

```mermaid
flowchart LR
  A[渠道回调 / Bridge Gateway / 平台 API] --> B[InboxIngressService]
  B --> C[(message_hub)]
  B --> D[账号消息门 AccountMessageGate]
  D --> E{账号模块开关 + 绑定智能体}
  E --> R[自动回复链路]
  E --> L[线索发现链路]
  E --> P[客户画像链路]
  R --> O1[canonical outbound / 官方发送器 / Bridge outbox]
  L --> O2[线索 / 商机 / 标签 / 通知 outbox]
  P --> O3[客户标签 / 标签证据 / 画像运行记录]
```

- **统一入口与持久化**：`user-server/internal/service/inbox_ingress*.go` 把消息幂等写入 `message_hub`，再登记模块收据/资格。入口不直接做 LLM 决策，三个模块互不阻塞（详见 `docs/architecture/UNIFIED_CHANNEL_MESSAGE_BUS.md`、`docs/architecture/2026-12-08-subsystem-atlas/01-ai-reply.md`、`02-lead-discovery.md`）。
- **账号策略门**：`user-server/internal/service/account_message_gate.go` 中 `AccountMessageModule` 区分 `reply`/`lead`/`profile`，以账号启用状态、模块开关和绑定智能体 ID 计算出 `enabled`、`threshold`、`AgentID`；三个绑定列是 `channel_accounts.auto_reply_agent_id`、`lead_mining_agent_id`、`customer_profile_agent_id`。
- **质量策略与收据**：`agent_quality_policies` 表按租户/平台/账号/模块保存版本化策略与切流水位；`agent_quality_receipts`（以及画像专用收据）记录入站模块资格、分区、结果、首完成时间等。模型相关调用有 `model_dispatch_outcome` / `model_dispatch_attempt` 记录请求模型、实际模型和降级原因。
- **两套运行态**：旧链路逻辑与新“证据/授权/主体隔离”链路在同一个服务里并存。`account_message_gate` 只看账号配置；更细的质量门由 `AgentQualityPolicy.Mode` 决定，默认 `observe`。

### 2.2 策略模式与生效边界

`AgentQualityPolicyService`（`user-server/internal/service/agent_quality_policy.go`）的默认策略为：

- `mode = observe`
- 线索：`min_score = 50`、`validity_seconds = 86400`、`batch_window_seconds = 180`
- 画像：`batch_window_seconds = 30`
- 回复：无分数/有效期字段

`Update` 只允许 `observe → paused → enforce`，不允许从 `enforce` 直接回到 `observe`；`paused` 可用于暂停。`readyForCutover` 默认实现只检查 `AccountID != 0 && AgentID != 0`，并没有设计要求的“旧任务停止领取、租约到期/失效、完成交接核对”检查。切换到 `enforce` 时，`AgentQualityPolicyRepository.Revise` 会在同一事务里写 `clock_timestamp()` 与当前 `MAX(message_hub.id)` 作为 `CutoverAt/MaxHubID`，但写入前没有验证旧执行器已停或旧租约已经收敛。

**策略入口现状**：仓库中已注册 `GET/PUT /api/agent-quality/accounts/:account_id/policy`、策略复核、模型状态、标签建议接口，但前端 `user-web/src` 未发现策略模式/版本/窗口编辑页面或对 `/policy` 的调用。管理员事实上只能靠 API 切流和观察策略，难以完成上线前的观察—暂停—切换—回退操作。这是运营层面的 P0/P1 风险。

---

## 3. 自动回复智能体

### 3.1 端到端流程

```mermaid
sequenceDiagram
  participant C as 客户渠道
  participant I as InboxIngress
  participant Q as 会话防抖/有序队列
  participant T as Reply 触发与授权
  participant O as SmartCSOrchestrator
  participant E as Agent Engine/FAQ
  participant D as deliverAIResult
  participant S as sendOutbound
  C->>I: 入站消息
  I->>I: 幂等/人工锁/自身回显/碎片检测
  I->>I: message_hub 落库 + 回复批次登记
  I->>Q: 5 分钟窗口内触发防抖
  Q->>T: 到期合并触发 / 会话串行执行
  T->>T: 自动回复开关/账号绑定/群 opt-in
  T->>T: AuthorizeGroupScope（enforce 时）
  T->>O: HandleIncomingWithAgent
  O->>O: 会话/客户/台账/人工接管/情绪/关键词
  alt FAQ 命中
    O-->>Q: 缓存答案
  else 需要 LLM
    O->>E: HandleWithAgent + 重试/降级
  end
  O->>O: 出口门/群输出硬门/保存 AI 出站
  O->>D: deliverAIResult
  D->>D: 策略复核/人工锁/群门
  D->>S: sendOutbound
  S->>S: 重复发送检查/渠道渲染/ClaimReply/生命周期
  S-->>C: 官方发送或 Bridge outbox
```

关键实现位置：

- 触发与授权：`user-server/internal/service/webhook_ai.go`（`triggerSalesEngine`、`triggerSmartOrchestrator`、`runAIGeneration`、`authorizeGroupReply`）
- 会话编排：`smart_cs_orchestrator.go`、`smart_cs_orchestrator` 相关引擎调用
- 回复授权：`reply_authorization.go`
- 群输出隐私与硬门：`agent_group_reply_gate.go`（`CheckGroupReplyGate`、`GroupOutputPrivacyGuard`）
- 发送与生命周期：`outbound_lifecycle.go`、`sendOutbound` 等（参见 `01-ai-reply.md`）

### 3.2 现有控制与可靠性优点

1. **入口幂等与人工锁优先**：消息 ID 幂等、人工锁、自身回显和碎片过滤都在触发 AI 前执行。
2. **生成与发送分离**：`deliverAIResult` 做策略复核/人工锁/群门；`sendOutbound` 再做重复投递检查、渠道渲染、canonical 生命周期和发送结果分类。文档明确区分 ACK、排队成功、AI 已回复、答案接受、canonical 已发送、Bridge 已送达/未知等语义。
3. **群隐私守卫**：`CheckGroupReplyGate` 要求群上下文来源证明 `group_audienceVerified`，禁止“第 N 次提醒”类内容，并调用 `GroupOutputPrivacyGuard` 防止把其他群成员的私密事实带入群回复。
4. **群授权可追溯**：`ReplyGroupGrant` 支持按平台/账号/群/智能体配置 `Topics`、`HelpExpressions`、`Exclusions` 和版本，群回复在入口和出站派发时都会校验；`RecordOutboundDispatch`、`AuthorizeDispatchHandoff`、`SettleOutboundDispatch`、`ConfirmOutboundDispatch` 记录派发生命周期。
5. **失败降级分层**：LLM 失败后可 L1 重试、L2 规则兜底、L3 转人工；出站 ACK 必须回显协议字段，未知状态不自动重发。

### 3.3 审计发现

**R-1（P0）观察模式下回复授权/场景门不生效。**

- `reply_authorization.go` 的 `AuthorizeGroupScope` 在 `policy.Mode == "observe"` 或策略不存在时返回 `Allowed = true`，理由分别为 `reply_observed` 或 legacy 放行；只有 `enforce` 才强制 `ReplyGroupGrant`。
- `applyReplyAuthorizationMetadata` 只对 `Enforced && Allowed` 写 metadata，因此观察模式下产出的 AI 回复没有授权快照，后续也无法用 `RecheckOutbound` 做强校验。
- 默认策略为 `observe`，结合“无前端策略编辑页”，绝大多数账号实际上仍处在旧的“关键词/群开关 + 模型生成”模式。

**R-2（P1）场景判定是关键词/主题子串匹配，不是完整语义场景授权。**

- `evaluateReplyRequest` 的核心逻辑是：先按 `Exclusions` 子串排除，再按 `Topics` 子串命中主题，然后看 `HelpExpressions` 子串或文本是否含 `?/？`。它对自然语言改写、同义表达、上下文指代、群聊中“@机器人但只是寒暄/转述/表情”识别有限，可能误触发或漏触发。
- 未实现质量设计 T1 中“场景决策与静默结算独立、短输入澄清只允许一次且限制 60 字、未授权群零回复、按业务场景看板”的完整闭环；目前只有群 grant + 固定澄清文案 `请补充具体问题和已尝试的步骤。` 及 60 字校验。

**R-3（P1）澄清后状态机边界存在过度放行风险。**

- `AuthorizeGroupScope` 中当 `ClarificationPending` 为真时：若当前消息 `clarify && <=5` 字，则拒绝并标记 `clarification_already_sent`；否则直接进入 `else if pending`，把任何后续消息标记成 `clarification_response` 并允许。即使消息仍是无法回答的短句、与主题弱相关或超过 5 字但并非有效补充，也会被放行。应按“澄清有效期 + 主题/补充信息校验 + 单次限制”收敛。

**R-4（P2）出站授权校验只在 enforce 且 metadata 完整时起作用。**

- `RecheckOutbound`/`ValidateReplyOutput` 对未记录 `reply_authorization_checked` 的旧消息或 observe 模式消息直接返回通过；`ValidateReplyOutput` 对非群或未检查的回复不做主题语义复核。它是为兼容旧数据设计的，但从安全视角看，任何历史/异常路径产生的 AI 回复仍可在无场景授权下发出，需要明确“旧路径宽容”的边界和告警。

---

## 4. 线索发现智能体

### 4.1 端到端流程

```mermaid
flowchart TB
  M[入站消息落库] --> V[标记 analysis_eligible / 账号]
  V --> Q[内存队列 8192 / 4 worker + 持久恢复]
  Q --> W[LeadDiscovery.Process]
  W --> G[账号消息门 Decide(lead)]
  G --> P[读质量策略]
  P -->|paused| X[跳过]
  P --> C[Register / Claim / 租约 + 心跳]
  C --> S[冻结策略与快照上下文]
  S --> D[并行 keyword / semantic / llm 检测]
  D --> R[ReAct 只读取证 <=3 轮/90s]
  R --> J[两层判定 / 分块合并 / 根节点最终判定]
  J --> V2[完整性/分数/证据/策略复核]
  V2 --> QP[decideLeadQualification<br/>miss / candidate / review / qualified]
  QP --> K[Complete 判定记录]
  K --> E[PendingEffects: archive -> opportunity]
  E --> A[客户/标签/线索/证据]
  E --> N[通知 outbox]
```

关键实现位置：

- 主循环与队列：`lead_mining.go`、`lead_analysis_recovery.go`
- 周期状态机：`lead_analysis_cycle.go`、`lead_analysis_recovery.go`
- 冻结上下文/证据：`lead_analysis_context.go`、`lead_qualification.go`、`lead_subject_stream.go`
- 归档与商机：`lead_analysis_archive.go`、`lead_analysis_opportunity.go`
- 通知：`lead_notify.go`
- 设计背景：`docs/architecture/2026-12-08-subsystem-atlas/02-lead-discovery.md`、`docs/architecture/2026-12-10-lead-two-layer-pipeline.md`、`docs/superpowers/specs/2026-12-15-agent-quality-design.md`

### 4.2 现有控制与可靠性优点

1. **入口不跑 LLM**：入站只标记资格并入队，周期在 worker 中运行，避免拖慢消息入库。
2. **持久状态机与失败隔离**：`Register → Claim → Complete → Effects`，带租约、心跳、PendingEffects 重放；`agent_work_failure.go` 支持失败分类、退避、首次失败时间与阻塞预算隔离。
3. **判定证据化**：新链路要求 `EvidenceComplete`、`score 0..100`、证据引用同作者/入站/非 AI/未删除消息；`decideLeadQualification` 计算有效阈值、最早证据、过期时间（默认 24h），过期/未来时间/证据不足会转 `review` 或 `candidate`，避免低分正式线索和过期提醒。
4. **主体流与历史隔离**：`lead_subject_stream.go` 在 enforce 模式下按发送者/分区冻结批次，`leadSubjectMemberOutcomes` 要求每个冻结成员都有 `evidence/miss/review` 明确结果，且证据只能归属一个成员；`MaxHubID/CutoverAt` 控制历史消息不自动产生业务写入。
5. **归档前策略复核**：`archiveLeadCycle` 对带 `PolicyVersion` 的判定重新读取当前策略，要求仍为 `enforce`、版本一致、重新判定仍为 `qualified` 且有效阈值未降低；线索状态只升不降，候选转正式才触发通知。
6. **通知 outbox 可重试**：支持路由回退、站内/飞书/企微/TG 通道、投递记录、退避、耗尽、未知回执、手工重试和取消。
7. **新鲜优先恢复**：`recoverLeadLoop` 每轮先推进最新 64 条和到期任务，再分页回填历史，针对线上出现过“3081 条积压饿死新消息”的问题做了显式缓解。

### 4.3 审计发现

**L-1（P0）观察模式仍走旧链路，正式线索可绕过分数/证据/有效期门。**

- `resolveLeadQualificationPolicy` 返回策略后，`leadQualification.go` 的 `decideLeadQualification` 在 `policy == nil || policy.Mode == "observe"` 时返回 `legacy`；`applyLeadCycleResult` 和 `archiveLeadCycle` 均允许 `qualification == ""` 或 `"legacy"`，`archiveLeadCycle` 只在 `PolicyVersion > 0` 时才做强制复核。
- 因此未显式切到 `enforce` 的账号仍可能以旧阈值/旧归档方式生成正式线索并通知；`agent_quality_receipts` 也只是记录观察信息，不阻断业务写入。

**L-2（P1）通知事件身份使用 `clue_id` 而不是需求事件，且收件人集合未在创建时冻结。**

- `lead_notify.go` 的 `notifyOwner` 中 `eventID = strings.TrimSpace(in.ClueID)`（为空才用 `customer_id`）；虽然 `ArchiveClueInput` 携带 `DemandID`，但通知幂等键仍由 `tenant/clue_id/eventID/recipient/channel` 组成，未按 `demand_id + 首次正式事件 + channel` 建模。
- 收件人是在通知时按路由和当前账号负责人动态解析的，未见“线索创建事件冻结授权收件人及目标地址”的逻辑。负责人变更、路由调整、重放可能改变接收人集合，或与 T2“每个需求每个通道首发一次、角色修订/摘要重试不得二次提醒”的契约不一致。需要补稳定需求事件键和收件人快照/授权校验。

**L-3（P1）归档副作用跨表但非事务，重放可能留下部分写入或重复写入。**

- `archiveLeadCycle` 依次执行：解析/创建客户、`attachGroupContextToCustomer` 更新客户群属性、合并标签、查找/创建或更新线索、`persistLeadDemandEvidence`、然后 `EnqueueOwner`。这些调用不是同一个数据库事务。
- 外层 `ApplyEffect` 只记录“已执行/待执行”的 effect 标记；若中途失败，下一次 PendingEffects 重放会重新走归档流程。客户属性、标签合并、证据 `CreateMany` 可能重复或产生冲突，且线索创建前已经改客户资料。建议将客户/标签/线索/证据落库放入单事务（或明确拆分可幂等命令 + 唯一约束），通知仅作为事务提交后的 outbox 记录。

**L-4（P1）单主体批次仍只归档一个 subject，多需求/多意图拆分不完整。**

- `leadCycleSubject` 只从 `EvidenceMsgIDs` 中选择一个作者一致的最新引用消息作为 `subject`；`leadSubjectMemberOutcomes` 虽为每个冻结成员输出 `evidence/miss/review`，但归档仍按一个 `leadCycleResult` 的单一 subject 生成一条线索。
- 同一人的批次里如果同时出现多个独立需求（例如“装修报价”与“租房咨询”），当前逻辑没有独立的“多需求需 review 或拆单”判定分支；T2 设计要求的多需求/身份冲突处理仍不充分。

**L-5（P1）切流准备校验弱，历史积压与新鲜流量的资源隔离不完整。**

- `AgentQualityPolicyService.readyForCutover` 只检查账号/智能体非零；切换到 `enforce` 时直接由仓储写 `CutoverAt/MaxHubID`，未核对旧执行器是否停止领取、旧租约是否已到期、待处理 PendingEffects 是否收敛。设计中的“先冻结旧领取、等待租约/失效、记录水位”的切换前置没有落地。
- 恢复循环有新鲜优先和 due 扫描，但队列仍是单内存队列；新消息/历史消息、画像/线索共享 worker 槽的隔离有限。生产设计文档记录过 3081 条积压饿死新消息、5.5h 中位等待、91.6% 领导批次多人混合，说明这是已经发生过的容量问题，不应只依赖“最新 64 条优先”的启发式。

**L-6（P2）证据持久化与模型状态/质量指标尚未形成完整闭环。**

- `agent_quality_metrics.go`、`agent_quality_review.go`、`model_dispatch_outcome.go` 已实现度量、抽检/复核、模型可用率计算，但需要确认所有生产链路（旧链路、观察模式、分层/恢复入口）是否都写入收据和模型结果；旧链路无收据/无 `PolicyVersion` 的部分不会进入新的质量分母。质量指标目前更像“新链路仪表盘”，不是全量业务验收门。

---

## 5. 客户画像智能体

### 5.1 端到端流程

```mermaid
flowchart TB
  H[入站消息] --> E[EnqueueCustomerProfile]
  E --> Q[画像队列 / 批次调度]
  Q --> B[Claim ProfileBatch<br/>主体键 + 租约 + generation]
  B --> P[读取当前画像证据策略]
  P -->|observe/paused?| L[旧链路: processProfileHub]
  P -->|enforce/paused| EV[证据批次路径]
  EV --> PROG[读取 SubjectProgress]
  PROG --> TR[构造主体可见历史<br/>同租户/账号/发送者/触发之前]
  TR --> J[LLM 结构化判定<br/>hub_id/outcome/tags/evidence_hub_ids]
  J --> VAL[结构/证据归属/触发消息/内容哈希校验]
  VAL --> C[CommitProfileBatch 事务:<br/>客户/标签/证据/收据/进度]
  L --> R[旧游标/旧运行记录/标签合并]
```

关键实现位置：

- 服务与旧流程：`customer_profile.go`、`customer_profile_agent.go`
- 新证据路径：`profile_tag_evidence.go`
- 批次与事务：`profile_batch.go`、`repository/profile_batch.go`、`repository/profile_subject_progress.go`
- 策略与收据：`agent_quality_policy.go`、`agent_quality_receipt.go`、`profile_tag_evidence.go`；模型 `profile_tag_evidence.go` / `profile_batch.go`
- 设计文档：`docs/design/customer-profile-agent.md`、`docs/superpowers/specs/2026-12-15-agent-quality-design.md`

### 5.2 现有控制与可靠性优点

1. **严格证据结构**：`profileTagEvidenceOutput.UnmarshalJSON` 强制 `hub_id/outcome/tags`，每个标签强制 `name/category/confidence/evidence_hub_ids` 且不能为 `null`；`validProfileEvidenceOutcome` 只接受 `no_evidence`（tags 空）或 `supported`（tags 非空）。
2. **触发边界与同人可见性**：`buildProfileEvidenceTranscript` 只使用同租户/平台/账号/同发送者、入站非 AI、未撤回、早于或等于触发消息的自然消息；群聊要求公开可见性和同群，触发消息必须包含在证据中，超长截断/限制有明确错误，避免拿群名或他人消息推断画像。
3. **事务提交**：`CommitProfileBatch` 在单事务里锁定策略、批次、成员、任务、客户进度，校验 claim token/租约/版本、账号绑定、源消息可读性和标签证据，再创建/合并客户、写入标签和证据、结算进度；测试覆盖租约丢失、过期提交、同客户跨群合并、不覆盖更新事实。
4. **失败分级与隔离**：批次成员有 attempts/next attempt/lease/generation，连续结构错误 3 次转 review；`agent_work_failure.go` 支持失败分类与阻塞预算；模型不可用有 `model_dispatch_outcome` 记录和 `AgentModelStatus` 查询界面。
5. **词汇治理**：有标签建议、候选词汇、决策接口和管理组件 `ProfileTagSuggestions.vue`，标签证据与来源可追溯。

### 5.3 审计发现

**P-1（P0）观察模式下画像仍走旧的“对话摘要式”链路，证据约束不生效。**

- `processProfileHub` 在 `processProfileEvidencePolicy` 返回未处理时继续执行旧流程：按会话游标/消息数阈值取历史，`profileTranscript` 拼接群名和全部对话，`judgeWithFallback` 返回自由标签后 `persistTags` 写入客户标签；没有 `evidence_hub_ids`、触发消息 ID、同人证据校验，也可能利用群名/他人话语推断个人画像。
- `profileBatchUsesEvidence` 只有在当前策略为 `enforce/paused` 或成员收据为 `enforce/paused` 时才走证据批次；默认 `observe` 下新入站触发的批次仍走 `processLegacyProfileBatch`，逐成员调用旧 `processProfileHub` 并分别提交，而不是事务批次。旧路径还维护 `CustomerProfileRun` 游标（失败保留旧游标并 5 分钟退避），与新主体进度模型并存。

**P-2（P1）证据批次准备/提交失败恢复不完整。**

- `processEvidenceProfileBatch` 读取 `SubjectProgressRepository().Get` 出错时只记录日志并继续执行，`progress` 变成 `nil`，后续跳过 `hub.ID <= LastSettledHubID` 的迟到保护，存在旧任务/迟到任务重复写入风险；按照可靠性要求应阻断或转入重试/隔离，而不是 fail-open。
- `CommitProfileBatch` 返回非重试类错误或 `beforeProfileBatchCommit` hook 失败时，代码只记录日志并直接返回，没有把批次保存为可重试状态或释放租约；批次会停留在 processing 直到租约过期被恢复扫描捡起，期间重试延迟不可控。`CompleteLegacyBatch` 失败同样只记录日志。
- 旧路径 `processLegacyProfileBatch` 每个成员独立提交客户/标签/游标，某成员成功后后续成员失败会造成批次部分提交，和新路径的事务语义不一致。

**P-3（P1）主体进度/阈值与旧游标仍存在语义分叉。**

- 证据路径按 `SubjectProgress.LastSettledHubID` 做阈值与迟到判断，旧路径按 `CustomerProfileRun.LastMessageID`/conversation 游标做判断；同一账号切流前后存在两套进度源，需在切流时明确迁移/冻结规则，避免旧游标跳过新主体进度覆盖的消息或反之。
- `persistGroupMemberTags` 仍保留按群名给其他群成员批量写 `group` 类标签的函数（当前 grep 仅见测试调用，生产主路径未见调用）。该函数与 T3“禁止从群名推断长期标签、群关系另存”的目标相反，属于需要删除或确认彻底下线的残留能力，避免后续误接线。

**P-4（P2）模型状态/证据统计只覆盖新路径。**

- `judgeProfileEvidence` 在 `outcomeService` 未就绪、无策略版本、或走 legacy `JudgeEvidence` 时不经过统一 `ModelDispatchOutcomeService`；因此 `AgentModelStatus` 不能代表所有画像调用。如果目标是“按请求模型核算可用率/降级率”，需要覆盖所有画像调用入口并区分“无策略/旧路径”分母。

---

## 6. 横向问题与风险排序

| 编号 | 严重度 | 模块 | 发现 | 关键证据 |
|---|---|---|---|---|
| P0-1 | P0 | 三类共用 | 默认 `observe` 使新授权/证据/质量门全部不生效，旧链路仍产出正式外发/线索/标签；切流到 `enforce` 依赖手工 API 且无前端入口 | `agent_quality_policy.go`、`reply_authorization.go`、`lead_qualification.go`、`profile_batch.go`、`processProfileHub`；前端无 `/policy` 调用 |
| P0-2 | P0 | 共用 | `readyForCutover` 仅检查非零 ID，没有验证旧任务停止/租约收敛/副作用重放完成；切换瞬间新旧链路并存，历史/水位语义存在缺口 | `agent_quality_policy.go:39` 附近；`AgentQualityPolicyRepository.Revise` 直接写水位 |
| R-1 | P1 | 回复 | 回复场景授权是子串匹配 + 群 grant，不是完整语义场景/静默结算；短澄清后待决状态过度放行任意后续消息 | `reply_authorization.go` (`evaluateReplyRequest`、`AuthorizeGroupScope`) |
| R-2 | P1 | 回复 | 观察模式回复无授权 metadata，后续 `RecheckOutbound` 对未检查消息宽容放行 | `reply_authorization.go` (`RecheckOutbound`、`ValidateReplyOutput`) |
| L-1 | P1 | 线索 | 通知幂等键基于 `clue_id/eventID(clue_id)`，未按稳定 `demand_id + 首次正式事件 + channel`；收件人动态解析未冻结 | `lead_notify.go` (`notifyOwner`、各 outbox `IdempotencyKey`)；`lead_analysis_archive.go` |
| L-2 | P1 | 线索 | 归档客户/标签/线索/证据/通知非单事务，重放可能部分写入或重复写入 | `lead_analysis_archive.go` (`archiveLeadCycle`) |
| L-3 | P1 | 线索 | 单批次只归档一个 subject，多需求/身份冲突拆分不足；主体流按发送者分批但未完全覆盖同人同批多需求 | `lead_analysis_cycle.go`、`lead_subject_stream.go`、`lead_analysis_result.go` |
| L-4 | P1 | 线索 | 积压/新鲜流量仍共享内存队列与 worker；历史恢复与新消息优先级只能缓解，不能证明隔离 | `lead_analysis_recovery.go`、`lead_mining.go`、质量设计生产观测数据 |
| P-1 | P1 | 画像 | 证据路径 `SubjectProgress` 读取失败 fail-open；提交/hook 失败只记日志不安排重试；旧路径非原子 | `profile_batch.go` |
| P-2 | P1 | 画像 | 旧画像路径仍使用群名+混合对话，无证据标签可写长期画像；旧游标与新主体进度并存 | `customer_profile.go` (`buildProfileTranscript`、`processProfileHub`) |
| P-3 | P2 | 画像 | `persistGroupMemberTags` 群名推断他人的残留函数；模型观测只覆盖新证据路径 | `customer_profile.go:1259`；`profile_tag_evidence.go` |
| O-1 | P1 | 共用 | 质量/抽样/模型状态/消息旅程已有代码与页面，但默认路径不写收据，观测分母不完整；`trace_events` 单表曾达 2.78GB/326 万行，保留清理处于设计与治理阶段 | `agent_quality_receipt.go`、`message_journey.go`、`model_dispatch_outcome.go`、`docs/design/trace-events-retention-7d.md` |
| C-1 | P2 | 共用 | 三类模块失败语义/成功语义仍需统一展示：AI 已生成 / 审核通过 / 业务已写入 / 外发平台确认 / 通知未知 不可混用；目前消息旅程分段读数与质量指标仍偏工程观测 | `message_journey.go`、`01-ai-reply.md` 成功点语义表、`AgentQualityMetric` |

---

## 7. 行业通用方案对照

### 7.1 对照对象

| 领域 | 行业代表 | 公开方案要点 | 对 HiveMtk 的启示 |
|---|---|---|---|
| AI 客服/回复 | Intercom Fin | 默认升级行为（明确要求人工、强烈负面情绪、重复循环）；结构化 Escalation Rules（sentiment/issue type/order total/VIP 等）+ 自然语言 Escalation Guidance；Human in the Loop（先给草稿、设定置信阈值 Low/Moderate/High、 teammate 回答/批准、超时等待/继续/转人工）；升级后 Workflows 负责路由；监控升级次数、升级率、配置触发原因；明确建议窄化规则减少不必要转人工。来源：[Intercom Help](https://www.intercom.com/help/en/articles/12396892-manage-fin-ai-agent-s-escalation-guidance-and-rules) | 回复系统应有独立的场景/升级策略配置面、基于业务数据的结构化条件、human-in-the-loop 审批路径和升级原因指标。HiveMtk 的 `ReplyGroupGrant` 主题/助词/排除词是硬编码关键词版雏形，缺少运营 UI、结构化规则条件、置信阈值审批与升级原因统计。 |
| 客服与质量闭环 | Zendesk AI | 知识库/知识图谱 grounding；AI agent 跨系统执行多步骤；Resolution Learning Loop 从结果学习；Copilot 辅助；自动 QA 按语气、产品知识、解决方案质量打分并实时监控；多 LLM 架构。来源：[Zendesk AI](https://www.zendesk.com/service/ai/) | 把知识/证据来源、解决闭环和质量评分作为核心；HiveMtk 已有证据和部分 review/metric，但缺少统一的“解决方案有效性/知识缺口→改进”闭环，且旧链路无证据。 |
| 智能体平台 | Salesforce Agentforce | Data + Reasoning + Actions，基于 CRM/Data 360 可信数据与动作；设置 guardrails；复杂问题升级人工；Agentforce Observability 近实时监控；Sales Development agent 可做入站线索资格、更新商机、预约；多智能体编排与长时任务。来源：[Salesforce Agentforce](https://www.salesforce.com/agentforce/) | 将“智能体策略/测试/观测/人工接管”平台化，并把销售线索资格与 CRM 动作连成闭环；HiveMtk 的线索/回复/画像是三条相对独立流水线，下一步需要统一控制面（场景策略、发布、观测、回滚），而不是三个彼此独立的开关。 |
| 线索评分/资格 | HubSpot Lead Scoring | 同时区分 fit（画像/属性匹配）与 intent/engagement（行为意图），按显式权重打分；AI 评分需人工监督避免历史偏见。来源：[HubSpot Lead Scoring API](https://developers.hubspot.com/docs/api-reference/2027-03-beta/marketing/lead-scoring/guide)、[HubSpot Knowledge](https://knowledge.hubspot.com/scoring/build-lead-scores) | HiveMtk 的 `LeadJudgement` 有意图分、角色、证据、类别，但缺少显式可解释的 fit 维度/权重配置、评分模型版本回放和人工校准；T2 的 `review/candidate/qualified` 是正确方向，应补齐 fit+intent 分层评分与人工抽样校准。 |
| 客户档案/CDP | Salesforce Data 360、Twilio Segment | 身份解析（match/reconciliation rules、标识符优先级/合并保护）生成统一客户档案；统一事件/特征/受众/旅程；同意与隐私/勿联系策略在激活前校验并自动排除；Profile API 暴露 identifiers/traits/events。来源：[Salesforce Data](https://www.salesforce.com/data/)、[Salesforce Data 360 架构](https://developer.salesforce.com/docs/data/data-cloud-dev/guide/dc-architecture.html)、[Segment Unify](https://www.twilio.com/docs/segment/unify)、[Segment Profile API](https://twilio.com/docs/segment/unify/profile-api) | HiveMtk 以 `UnifiedID`、`customer_tag_assignments`、证据表实现了轻量 CDP 核心，但缺统一身份合并/冲突治理、同意/隐私字段驱动过滤、标签有效期与版本批量回溯查询、面向业务动作的受众/分群能力。证据化标签是优势，应补“声明/推断/人工”来源区分和过期/缺失证据态。 |
| 治理与风险 | NIST AI RMF 1.0、OWASP LLM Top 10 2025 | Govern/Map/Measure/Manage 的持续风险管理；LLM 主要风险包括 Prompt Injection、敏感信息泄露、不当输出处理、过度代理、错误信息、无界消耗。来源：[NIST AI RMF](https://www.nist.gov/itl/ai-risk-management-framework)、[OWASP LLM Top 10](https://genai.owasp.org/llm-top-10/) | HiveMtk 已有隐私守卫、输出结构校验、授权和预算，但应把策略版本、模型可用率/降级率、人工复核、失败隔离、trace 成本纳入同一套可审计治理看板；对 prompt injection 和过度代理要有负向测试与发布门。 |

### 7.2 行业共性做法 vs HiveMtk

| 共性做法 | 行业通常实现 | HiveMtk 现状 | 差距/建议 |
|---|---|---|---|
| 显式、可运营的策略配置 | 控制台配置升级规则/场景/阈值/分组，有版本、发布、回滚 | 有版本化策略模型和 API，但无策略后台；默认 observe；切流需 API | 增加策略控制台和“模拟/观察→暂停→强制”向导、切流前检查清单和执行报告 |
| 人机协同/HITL | 不确定时给草稿/审批/人工接管，设置信阈值与超时策略 | 有转人工/人工锁/复核样本页面，但回复置信阈值与审批路由尚不统一，线索/画像复核偏离线 | 统一 human-in-the-loop 原语：置信阈值、草稿审批、SLA、超时降级、审计 |
| 身份与主体隔离 | 多渠道身份合并、主体/会话隔离、来源证据 | 画像新路径按发送者主体、线索按 subject stream，但旧路径/游标/群名残留，切流水位治理弱 | 统一主体键与身份解析服务；切流前后迁移/水位规则；全部入口强制同一主体策略 |
| 证据与可解释 | 知识引用、审计轨迹、可解释评分维度 | 线索 ReAct/两层证据、画像证据哈希、回复授权 metadata，但仅新路径 | 将证据记录变成所有路径的强制底座，旧路径只读或只写 review，不允许直接写正式业务结果 |
| 副作用一致性 | 事务写业务记录 + outbox 异步外部动作 | 画像证据批次事务强；线索/回复跨模块状态机复杂但归档/通知非单事务 | 线索归档事务化 + outbox；回复派发状态机继续统一到同一 outbox 语义 |
| 质量评测闭环 | 自动化 QA、抽样复核、指标分母/时效/CI 明确，持续校准 | 已实现指标/复核/模型状态/收件箱，但收据只覆盖新路径，缺业务验收门 | 补齐全量收据；把差异样本回流策略/提示/词汇/场景规则；用数据驱动默认策略开启 |
| 成本/可靠性 | 明确模型不可用降级、限流、预算、积压告警、数据保留 | 有预算/降级记录/新鲜优先/7 天保留方案，但 trace 曾膨胀到 2.7GB，队列仍共享 | 按模块看板暴露每 100 入站调用、token/费用、P95、积压、失败隔离；落实保留与告警 |

---

## 8. 建议整改路线

### P0：立即做（安全与真实生效性）

1. **统一策略控制面与发布向导**
   - 增加策略页面/操作流程：查看当前模式、默认值与影响账号、观察期指标、执行 `observe → paused → enforce`、记录操作者/版本/水位、执行回滚/暂停。
   - 在切换准备中实现真正的 `readyForCutover`：确认旧领取器停止/租约到期或版本失效、PendingEffects/未决任务处理策略、记录切流水位、对历史任务标记 review/history 且不自动写业务结果。
   - 未完成切流准备时禁止 `enforce`，错误信息返回具体阻塞项而不是只返回“未准备好”。

2. **停止“默认 observe 静默走旧链路”带来的认知偏差**
   - 至少在账号配置/智能体列表/消息旅程页面显示“当前生效链路：旧链路/观察/强制”，并对仍处于 observe 且会产出正式业务结果的账号给出显著风险提示。
   - 为三类模块补齐一致的收据与结果字段，保证旧路径、新路径、恢复路径都能被消息旅程和质量指标区分。

### P1：一个迭代内（可靠性、幂等、业务闭环）

3. **回复场景策略升级**
   - 将 `ReplyGroupGrant` 升级为可运营策略：结构化条件（场景、话题、明确求助、排除词、群授权版本）、短输入澄清状态机（超时、单次、主题一致性）、静默结算与看板指标；评估引入轻量语义分类器作为辅助但仍保留规则硬门。
   - 修复 pending clarification 的 else 分支，增加主题/长度/有效补充校验；补充 prompt injection/隐私/群身份声明的负向测试。

4. **线索通知与归档一致性**
   - 通知幂等键改为 `tenant + demand_id + first_formal_event + channel`（或稳定 event key），并在创建事件时冻结收件人/通道目标快照，后续负责人/路由变化不得追加已发事件收件人。
   - 把 `archiveLeadCycle` 的客户/标签/线索/需求证据写入收敛到单事务或可重放幂等命令；通知只写 outbox，失败重试不影响主业务事务一致性。
   - 为单主体批次增加多需求拆分/冲突转 review 的显式判定；压测同人 852 条旧积压与新消息混合场景。

5. **画像失败处理与旧路径下线计划**
   - `SubjectProgress` 读取失败改为阻断重试，不得 fail-open；`CommitProfileBatch`/hook 失败安排明确的退避重试或隔离状态并保留已验证成员结果。
   - 为旧画像路径设定退出时间表：`observe` 只读或输出 review/草稿，不再直接写长期画像；删除或封存 `persistGroupMemberTags`；迁移 `CustomerProfileRun` 游标到主体进度并处理切流窗口。
   - 将模型调用统一接入 `ModelDispatchOutcome`，确保观察/旧路径也有分母或明确标记不计入。

### P2：运营化与持续改进

6. **线索评分体系补齐 fit+intent 与校准**
   - 在现有意图分/证据上增加可配置 fit 维度（客户属性/渠道/业务匹配）与权重版本；提供人工复核/抽样校准和误报-漏报看板；用 T8 分层抽样 + 加权召回和正式产出覆盖率作为发布门。

7. **画像/CDP 治理**
   - 标签增加来源类型（人工/规则/模型）、证据时间、版本、有效期/缺失证据状态和合并/冲突规则；在客户 360 标签接口暴露完整追溯；支持同意/隐私字段驱动的过滤。

8. **观测、成本与保留**
   - 落地 `trace_events` 7 天保留和（如需要）分区，按模块展示调用量、模型可用率、降级/超时、每 100 入站调用成本、P95 等待、积压和未知回执；将失败隔离/重试/未知外发纳入值班告警。

---

## 9. 验证与局限

- 本次为**静态代码与文档审计**，没有重新执行线上端到端回归、真正切流到 `enforce` 后的业务验收或故障注入。上述“会/可能”均基于当前代码路径判断，最终上线前需要按 `docs/superpowers/specs/2026-12-15-agent-quality-design.md` 的 T1–T8 验收场景做动态验证。
- 仓库已有大量相关测试（如 `agent_quality_*_test.go`、`lead_subject_stream_test.go`、`profile_batch_test.go`、`lead_analysis_subject_test.go`），说明新架构主体已有覆盖；本次重点补齐的是**默认模式、切流门、UI 运营入口、跨表事务/幂等键与恢复边界**这些测试不易覆盖的问题。建议整改时把这些缺口补成可重复的测试与演练脚本。
- 行业对照基于公开产品文档和框架页面（链接见 §7），各厂商功能会随版本变化，HiveMtk 的取舍应结合自身私域渠道（群聊/个人微信/Bridge）约束，不直接照搬客服工单或传统 CDP 模型。

## 10. 关键文件索引

- 策略与收据：`user-server/internal/service/agent_quality_policy.go`、`agent_quality_receipt.go`、`repository/agent_quality_policy.go`
- 模型观测与质量指标：`model_dispatch_outcome.go`、`agent_quality_metrics.go`、`agent_quality_review.go`、`agent_quality_sample.go`、`message_journey.go`
- 自动回复：`account_message_gate.go`、`webhook_ai.go`、`smart_cs_orchestrator.go`、`reply_authorization.go`、`agent_group_reply_gate.go`
- 线索发现：`lead_mining.go`、`lead_analysis_cycle.go`、`lead_analysis_archive.go`、`lead_analysis_opportunity.go`、`lead_analysis_recovery.go`、`lead_qualification.go`、`lead_subject_stream.go`、`lead_notify.go`、`agent_work_failure.go`
- 客户画像：`customer_profile.go`、`customer_profile_agent.go`、`profile_tag_evidence.go`、`profile_batch.go`、`repository/profile_batch.go`、`repository/profile_subject_progress.go`
- 架构与需求文档：`docs/architecture/UNIFIED_CHANNEL_MESSAGE_BUS.md`、`docs/architecture/2026-12-08-subsystem-atlas/01-ai-reply.md`、`02-lead-discovery.md`、`docs/architecture/2026-12-10-lead-two-layer-pipeline.md`、`docs/design/customer-profile-agent.md`、`docs/superpowers/specs/2026-12-15-agent-quality-design.md`、`docs/design/trace-events-retention-7d.md`
