# 线索发掘两层管线改造设计（L0 收据 → L1 召回 → L2 LLM 判定 → L2.5 分流 → L3 摘要）

- 日期：2026-12-10
- 范围：`user-server/internal/service` 线索发掘主链、`user-server/internal/repository` 分析周期、`user-server/internal/model` 判定记录
- 现有实现和跨模块依赖见[线索发掘子系统](2026-12-08-subsystem-atlas/02-lead-discovery.md)。

## 1. 现状

当前一次分析周期的主链是：

1. 入站消息经账号门禁（`AccountMessageGate`）后登记收据（`lead_analysis_receipts`）。
2. 同一 `scope`（租户+渠道账号+会话+模块）的 pending 收据达到账号阈值（群聊/私聊各自配置）后领取周期（`lead_analysis_cycles`）。
3. `leadCycleSnapshot` 冻结两部分消息：本轮收据，以及「首条收据到末条收据的时间区间内全部消息 + 区间前最多 20 条背景」。区间是全量的，因此收据跨度一大就会把大量与本轮无关的消息一起拉进来（线上出现过 20 条收据拉出 267 条消息）。
4. 每个分块并行跑三路检测：字面关键词、语义扩展、独立 LLM 检测；三路都完整且不降级才允许进入判定。
5. `dispatcherJudge.JudgeWithContext` 让 LLM 自由输出 0-100 的 `intent_score`，Go 侧只做锚点提示，不做确定性换算。
6. 分块两两归并时再调用一次 LLM 判定（一个 5 块周期 = 5 次源块 + 3 次归并 = 8 次 LLM 调用）。
7. `applyLeadCycleResult`：非线索直接结束；线索且分数达到阈值才归档线索/商机/通知，低于阈值只记 `below_threshold`，不落线索（可能丢线索）。

主要问题：

- 召回路径与判定路径都依赖 LLM：独立 LLM 检测 + 每块判定 + 归并判定，成本高且任一路超时都可能让整轮失败。
- 判定分是模型自由给的绝对分，不可复现、不可跨模型比较。
- 对话窗口按「收据区间」而非「最近 M 回对话」组织，存在跨度放大。
- 归并重复做 LLM 判定，是同一结论的二次推理。
- LLM 超时/限流与「证据不完整」混在一起，失败语义不清。
- 低于阈值的线索直接丢弃，没有 candidate 兜底。

## 2. 目标与非目标

目标：

- L1 只用本地计算做召回：字面关键词命中 **OR** 语义扩展命中即可进入 L2。
- L2 只做结构化判定，不再输出绝对分；分数由 Go 按版本化 rubric 确定性映射。
- 对话上下文按 `conversation_id`（群聊按 `group_id`）取最近 M 回，不再按收据跨度取全量。
- 归并改为确定性聚合，不再调用 LLM。
- LLM 失败不得判「非线索」：可重试错误交还周期退避重试；不可重试错误落 candidate。
- 保留 candidate 兜底，防止去掉独立 LLM 检测路后召回下降。
- rubric 版本入库，历史分与新分不可比时有字段可查。

非目标：

- 不改通知路由、线索状态机、客户归并等下游语义。
- 不改账号门禁的阈值来源与多租户 fail-closed 规则。
- 不在本阶段删除旧单路链代码；以开关切换，保证可回滚。

## 3. 目标架构

### L0 收据与阈值（保持不变）

- 每账号每会话累计 N 条入站收据才跑一个周期；N 来自 `ChannelAccount`（群聊 `GroupLeadMessageThreshold`、私聊 `PrivateLeadMessageThreshold`）。
- 周期、租约、收据消费、副作用检查点全部沿用现有 `lead_analysis_*` 表与事务栅栏。

### L1 召回（本地，不计分）

输入：冻结规则（`LeadMiningRule`）+ 窗口内的消息。

- 字面路：`LeadKeywordDetector`，规则 `keywords` 的大小写不敏感包含匹配。
- 语义路：`LeadSemanticDetector`，规则 `semantic_keywords` 经内置同义/相关词表扩展后双向包含匹配。
- 两路是 **OR**：任一路有证据即 `matched=true`；两路各自始终产出 `Complete=true` 的本地证据（空证据也是完整结论），不再有「某一路降级导致整轮失败」。
- 命中证据结构：`{route, keyword, term, message_id, snippet}`，随判定结果写入 `result_json.recall_evidence` 与 `matched_keywords`，作为提示词输入与事后审计依据；不新增证据表。

窗口打包（L1 的一部分）：

- 以 `conversation_id` 为界（群聊用 `group_id`），在周期快照消息中取「截至最新收据的最近 M 回对话」，双方消息都保留。
- 一轮 = 一条入站消息及其后的所有消息；出站回复归入最近一轮。
- 窗口内始终保留本轮全部收据消息（收据消费必须精确），但不再保留收据区间内的非收据消息。
- 每条消息载荷保留：原文、发送者 ID、昵称（`low_trust_metadata.nickname`）、群名（`low_trust_metadata.group_name`）、方向、发送时间，并新增 `round`（第几回）。
- M 由 `LEAD_CONTEXT_WINDOW_ROUNDS` 配置（默认 12，夹 1..50），作为冻结策略的一部分写入 `policy_json.window_rounds`，周期内不可变。

### L2 LLM 判定（结构化，不给绝对分）

输入：打包后的对话窗口 + 规则描述 + 人设/系统提示（`LeadMiningConfigSnapshot`）+ 共享业务信息 + L1 命中证据 + 可选的 ReAct 取证证据。

输出（严格 JSON）：

```json
{
  "is_lead": true,
  "intent_type": "询价|预约|要联系方式|成交|采购|供货|合作|咨询|无关|其他",
  "urgency": "high|medium|low|none",
  "summary": "一句话线索摘要",
  "evidence_msg_ids": ["hub:12"],
  "missing_info": ["品类", "预算"]
}
```

约束：

- `evidence_msg_ids` 只能引用本次输入中出现过的消息 ID，Go 侧过滤非法/重复 ID。
- 枚举值不合法时归一为 `其他` / `none`，不因模型措辞失败。
- 输出不包含分数；分数由 L2 之后的 Go rubric 计算。

### Rubric v2（`lead-rubric-v2`）

v2 在 v1 基础上上调低基础分意图与无证据封顶，避免低置信线索被静默压到阈值以下：

- `MissingEvidenceCap` 45 → 55。
- `intent_base`：「其他」40 → 45，「咨询」50 → 55。
- 不变：`NonLeadCap=39`、紧急度加成、`min_intent_score=50`、商机阈值 70。

| intent_type | 基础分 |
|---|---|
| 成交 | 90 |
| 要联系方式 | 85 |
| 询价 | 80 |
| 预约 | 75 |
| 采购 | 70 |
| 供货 | 65 |
| 合作 | 60 |
| 咨询 | 55 |
| 其他 | 45 |
| 无关 | 10 |

修正：

- `urgency`：high +10，medium +5，low/none +0。
- `is_lead=true` 且没有任何合法证据消息：分数封顶 55，`missing_info` 追加 `evidence`，只进候选待审。
- `is_lead=false`：取 `min(基础分, 39)`，不加紧急度，避免「模型说不是线索」被分数包装成线索。
- 最终夹在 0..100。

阈值：意向分阈值统一按 `leadMinIntentScore` 归一：最低 50，更高配置可上调、不得下探；执行快照固定为 50。`lead_mining_configs.min_intent_score` 是历史字段，不进入执行快照。rubric 权重是代码版本的一部分，修改权重必须发布新版本号，不允许悄悄改表。

**版本兼容**：`score_rubric_version` 随每条判定落库，历史记录保留其打分时的版本号（`lead-rubric-v1` 或空串），新判定写 `lead-rubric-v2`；不重写历史行，也不需要表结构迁移。跨版本分数不可直接比较，混合归并记为 `<version>+mixed`。

### L2.5 分流

- 非线索：`LeadMiningJudgement` 落库（`Matched=false`、理由、`intent_type`、`urgency`、`missing_info`），沿用反馈接口 `SubmitLeadMiningJudgementFeedback`。
- 线索且达到阈值、证据完整：归档 clue → 商机 → 通知（沿用现有副作用检查点）。
- 线索但低于阈值、证据不完整、或来自召回兜底：归档为 `candidate` 线索，不自动通知；后续新判定可将其提升为 `new`。
- L2 不可重试失败：构造 `is_lead=true`、分数 40（低于默认阈值）、`missing_info=[l2_unavailable]` 的候选判定，强制 candidate，不丢消息。

### L3 摘要（产出，不回流）

线索成立后，另一次结构化调用生成 `{summary, keywords}`，写入线索摘要/关键词。该结果只作为产出展示与通知内容，不参与 L2 的 `is_lead`、rubric 分数或状态判定；L3 失败时保留 L2 摘要，不阻塞线索归档。

## 4. 归并：确定性聚合

分块结果的归并完全由 Go 完成，不再调用 LLM：

- `is_lead` = 任一子节点为真。
- `intent_score` = 子节点最大值（rubric 已确定性，最大值即最强证据；不重新打分）。
- `intent_type` / `lead_role` / `summary` / `followup_suggestion` 取最高分子节点。
- `evidence_msg_ids`、`missing_info`、`matched_keywords` 做有序去重并集。
- `urgency` 取最高等级。
- `reason` 记录子节点 ID 列表与 digest；`score_rubric_version` 记录本节点版本。

## 5. 失败语义

| 失败 | 处理 | 结果 |
|---|---|---|
| L1 两路都为空、且不触发兜底 | 不调用 LLM，确定性非线索判定 | 判定记录，无线索 |
| L2 超时/限流/5xx/网络 | 返回 `errLeadAnalysisUpstreamRetryable`，周期 `Release` 15 分钟退避 | 收据保持冻结，稍后重试，不判死 |
| L2 结构化输出非法/内部错误 | 一次候选兜底判定（`is_lead=true`、40 分、candidate） | candidate 线索待人工复核 |
| 证据 ID 非法 | 过滤；若线索无合法证据则封顶 45 | 仍可成 candidate |
| L3 失败 | 保留 L2 摘要 | 不影响线索 |
| 归并失败 | 不可能：纯内存确定性聚合 | — |

## 6. 候选兜底（去掉独立 LLM 检测路后的召回保护）

独立 LLM 检测路被 L1 取代后，纯字面/语义召回可能漏掉「没有命中词但确有意图」的消息。兜底策略：

- L1 未命中时，若满足以下任一条件，仍调用一次 L2，并在结果上标记 `recall_fallback=true`：
  - 规则一个关键词/语义关键词都没配（L1 永远不可能命中）；
  - 窗口内至少一条入站消息带疑问信号（`?`、`？`、`吗`、`多少钱`、`怎么`、`如何`、`可以`、`有没有`）；
  - 窗口内至少一条入站消息带保守需求信号：联系方式形态（手机号/座机/邮箱/微信/QQ 等）、价格数字+货币词（如 `3000 元`、`200 块`、`预算 5000`），或报名/预约/约时间/想买/想找/找货源/团购/加盟/代理等交易动作词。
- 兜底只对已按预算切好的分块生效：不新增分块、不放大单块输入，仍受 `MaxChunks`/`MaxTotalTokens`/`MaxInputBytes` 约束；信号判断只做字符串与预编译正则匹配，复杂度为 O(窗口消息数)。
- 兜底 L2 判为线索时一律落 `candidate`，不自动通知，兼顾召回与精度。
- `LEAD_RECALL_FALLBACK=0` 可关闭兜底；关闭后未命中即不调用 LLM。

## 7. 配置、版本与数据迁移

代码常量：

- `leadTwoLayerRubricVersion = "lead-rubric-v2"`。

环境变量（仅配置入口，不含密钥）：

| 变量 | 默认 | 含义 |
|---|---|---|
| `LEAD_TWO_LAYER_PIPELINE` | 开 | `0/false` 回滚到旧单路链 |
| `LEAD_CONTEXT_WINDOW_ROUNDS` | 12 | 对话窗口回数 M（1..50） |
| `LEAD_RECALL_FALLBACK` | 开 | L1 未命中时的兜底 L2 |

迁移 `v3.137.0`：`lead_mining_judgements` 增加 `score_rubric_version varchar(32) not null default ''`。历史记录为空串，表示旧自由分口径，与 `lead-rubric-v1`/`lead-rubric-v2` 均不可直接比较。`intent_type`/`urgency`/`missing_info`/`evidence_msg_ids`/`recall_fallback` 写入既有 `result_json`，不改表结构。

## 8. 可观测性与审计

- `LeadJudgement` 新增字段：`intent_type`、`urgency`、`missing_info`、`evidence_msg_ids`、`score_rubric_version`、`recall_fallback`。
- 判定 `result_json` 同时保留 L2 原始 verdict、rubric 因子与 L1 证据，支持回放。
- 日志：召回路由、窗口回数/条数、rubric 版本与分数、兜底原因、L2 失败原因。

## 9. 测试策略

- 表驱动：rubric 映射确定性（同 verdict 多次、不同意图/紧急度/证据），L1 OR 召回（仅关键词、仅语义、两者、都无），窗口限定（长跨度收据只保留 M 回 + 收据）。
- LLM 失败：可重试错误必须返回 `errLeadAnalysisUpstreamRetryable`；不可重试错误必须得到 candidate 判定，不能得到 `is_lead=false`。
- 归并：多分块只调用源块 L2，不产生归并 LLM 调用；根分数等于子节点最大分，证据并集完整。
- 候选兜底：L1 未命中但触发兜底时判为线索必须落 candidate；低于阈值的线索必须落 candidate 而不是被丢弃。
- 集成：本地测试库（127.0.0.1:8217）跑 `lead_analysis_cycle` 相关用例，`GOMAXPROCS=2 go test -race -p 1`。

### 配置与通知的端到端核对

沿配置保存、线索命中、通知路由、渠道送达四个环节逐一取证。检查服务端是否校验通知目标及 `channel_account_id` 的归属，区分配置已启用和通道实际就绪。调整 `min_intent_score` 时核对阈值上下两侧的决策记录，确认消费方及历史配置的迁移后再移除字段。候选流程还需验证人工审核入口、状态变化及重复审核结果。

## 10. 迁移与回滚

- 发布顺序：先跑迁移 v3.137.0（新增列有默认值，旧代码可读写），再发新代码。
- 新代码默认启用两层链；出问题时设 `LEAD_TWO_LAYER_PIPELINE=0` 立即回到旧链，无需回滚数据库。
- 旧链保留到下一阶段验收后再删除；两链共享同一周期/收据/副作用表，切换不丢数据。
- 历史判定按 `score_rubric_version=''` 识别为旧口径，不与新分混算质量统计。

## 11. 风险与权衡

1. **召回下降**：L1 是字面/同义词匹配，可能漏掉隐晦表达。兜底已覆盖疑问句、空规则、联系方式、价格与交易动作词；仍需观察 candidate 比例与漏报反馈，后续可引入向量召回。
2. **LLM 结构化输出波动**：通过枚举归一、证据过滤和 candidate 兜底降低影响，但 L2 连续失败会积压。
3. **分数口径切换**：同一租户历史线索分数与新分数不可比，前端/统计需读 `score_rubric_version`；本期只做字段与文档，不改前端展示。
4. **窗口 M 太小**：可能裁掉早期关键诉求；默认 12 回并可通过 `LEAD_CONTEXT_WINDOW_ROUNDS` 调整，冻结策略保证同周期可复现。
5. **群聊身份**：窗口按 `group_id` 限定，群成员昵称仍按低信任元数据处理，不作为身份合并依据。
