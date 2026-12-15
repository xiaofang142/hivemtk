# 三类智能体质量与消息时效开发计划 · Implementation Plan

> **For agentic workers** — 按 `superpowers:executing-plans` 逐项执行。独立工作可按 `superpowers:subagent-driven-development` 分工。`- [ ]` 表示未来实施和验证步骤。

**Goal**　让回复符合会话授权、线索能及时跟进、画像有本人依据，并以同一批入站验证八项结果。

**Architecture**　沿用现有入箱、线索周期、画像任务和发件记录。在首次业务写入前执行版本化策略，用领取令牌和事务约束恢复过程。以逐条结果对账，群聊按人调度，历史与新增各有处理能力。

**Tech Stack**　Go、Gin、GORM、PostgreSQL、Vue 3、Element Plus、Vitest。代码基线 `b82551e925`，参见[业务规格与测算](../specs/2026-12-15-agent-quality-design.md)及[线上基线](../../verification/2026-12-14-three-journeys.md)。

---

## 交付顺序与预算

八项沿用原编号。共用准备和最终验证计入项目成本。人日为拆解后的初估，包含用例、开发、评审、局部集成与文档，未包含外部模型供应等待和 7 天自然流量观察。首轮用两名后端、一名前端和一名兼任验收的业务负责人估算，按实际投入重排。多人日无法直接换算为上线日期。

| 项目 | 主要负责人 | 依赖和可交付结果 | 人日 |
| --- | --- | --- | ---: |
| 共用准备 | 后端集成负责人 | 可核对的资格、策略版本、水位和兼容迁移 | 3–5 |
| T1 客服 | 后端 A、前端 | 共用准备后，未授权静默、撤销生效、送达可区分 | 4–6 |
| T2 线索 | 后端 B、前端 | 共用准备后，低分候选、需求归档与通知去重 | 6–9 |
| T3 画像 | 后端 A、前端 | 共用准备后，按条取证、允许空、规范词审核 | 5–8 |
| T4 隔离 | 后端 B | 先约定 T2、T3 结算状态，按模块分别接入 | 4–6 |
| T5 模型 | 后端 A、运行维护 | 登记和诊断可从首批开始。正式回退需 T1–T4 的对应检查 | 3–5 |
| T6 线索调度 | 后端 B | T2、T4，启用前核对 T5 容量。按人分流与超时触发 | 5–8 |
| T7 画像调度 | 后端 A | T3、T4，复用 T6 的配额调度。按人合并和受控并行 | 5–8 |
| T8 抽检 | 前端、后端、业务负责人 | 抽样字段首批落地。读侧随各模块接入，统一核验 T1–T7 | 5–8 |
| 集成与切换演练 | 集成负责人、业务负责人 | 迁移兼容、故障演练、容量报告和验收窗口 | 3–4 |
| 合计 | | 八项本身 37–58 人日，加上共用准备与集成 | **43–67** |

开发分三批。第一批交付入站基线、T1–T3 和 T5 诊断，先用合成数据确认错误写入为零。第二批接入 T4、T5 正式回退和 T8 抽样，实测模型容量。第三批依次启用 T6、T7，核对新旧等待和质量。负责人串行维护迁移序号、公共接口、旅程页和同一个恢复器。各项先合入默认不接管业务的兼容版本，按模块独立启用。

## 实施约定

- [ ] 实施开始按[项目流程 §3](../../standards/SPEC-KIT-WORKFLOW.md)复核基线、文件分工与上游变化。本文是开发输入。下列路径 `S/` 指 `user-server/internal/`，`W/` 指 `user-web/src/`，`U/` 指 `user-web/tests/unit/`，花括号表示逐个文件。新增文件和测试名均为拟用名。
- [ ] 各项先将下列合成验收向量写为对应测试，用同一条命令先证实旧行为缺陷，再完成最小改动并复跑。代码块给出输入、预期和判定算法，测试用例分隔符 `→` 右边均为断言。用可控时钟、模拟模型和投递记录器。并发事务和迁移在独立 PostgreSQL 实跑。外部网络、真实消息与生产写操作均不用于用例。
- [ ] Go 命令从 `user-server/` 执行。先检查全机重任务，仅占一个槽。改动文件 `gofmt -l` 无输出，对各项测试命令列出的包分别运行 `GOMAXPROCS=2 go build -p 1`、`GOMAXPROCS=2 go vet -p 1`，再跑所列用例。要求匹配的新增测试实际执行，失败原因与断言一致，修复后全部 `PASS`，数据库用例不得跳过。
- [ ] 前端命令从 `user-web/` 执行。请求层只透传参数和响应，统计由后端统一计算。每个新增设置和页面在 `W/composables/useOnboarding.ts` 补引导，在 `W/i18n/locales/{zh,en,ja,de,fr,es,ar,pt,ru}.json` 补同名键。对当次改动文件执行 `npx eslint`。每段验证后只暂存该段具名文件，执行 `git diff --cached --check`，核对差异再按所列主题提交。

## 共用准备 · 在首次切换前就能解释分母

新增 `S/{model,repository,service,controller}/agent_quality_policy.go`、`S/router/agent_quality_routes.go`、`S/{model,repository,service}/agent_quality_receipt.go`、`W/api/agentQuality.js`。修改 `S/router/router.go`、`S/service/{inbox_ingress,inbox_ingress_persist,account_message_gate}.go`。分层按路由装配、控制器入参、服务决策、仓储事务和模型映射执行。策略读写沿用 `S/router/message_journey_routes.go` 的管理员中间件，服务端再验账号范围。

### 数据改动的归属

下表给出 `S/migration/migrations/` 的拟用增量文件。每个随对应模块提交，在 `initial_schema.go` 注册，复核 `v3.139.0` 之后的实际空闲版本。按 `v3_139_0_customer_profile_tasks.go` 的增量方式实施，回退不删业务表。所有唯一键和查询以租户为边界，表中省略共同前缀 `tenant_id`。旧记录新增字段可空，读取未知时禁止推定成功。

| 文件 | 新表或扩展 | 约束与访问路径 |
| --- | --- | --- |
| `v3_140_0_agent_quality_policy.go` | `agent_quality_policies`、`agent_quality_receipts` | 账号、模块、版本唯一，保存绑定快照、模式、水位和当前版本指针。收据以模块、Hub 唯一，按账号、模块、入库时间、Hub 翻页 |
| `v3_141_0_reply_authorization.go` | `reply_group_grants`、`reply_dispatch_decisions` | 账号、客服、群、版本唯一。以出站 ID 定位原 Hub、准入版本、交接和逐条确认时间 |
| `v3_142_0_lead_qualification.go` | 判定加 `qualification`、`effect_status`、`clue_id`，新增 `lead_demand_evidence`、`lead_notice_events`，扩展现有待发记录 | 规范账号、会话、主体、证据 Hub 唯一。需求、事件类型、渠道唯一。事件、目的地址摘要唯一，保留原传输幂等键 |
| `v3_143_0_profile_evidence.go` | `profile_tag_evidence`、`profile_tag_suggestions`、`profile_tag_vocabulary` | 客户、规范词、触发 Hub、证据 Hub 唯一。建议按账号和词表版本查。词表按账号、版本、归一词唯一 |
| `v3_144_0_agent_failure_review.go` | `agent_work_failures`、`agent_quality_reviews` | 工作类型、工作 ID、成员、阶段、输入摘要、结构版本关联失败。按状态和隔离截止时间扫描。工作及原因幂等登记复核 |
| `v3_145_0_model_dispatch_outcomes.go` | `model_dispatch_outcomes`、`model_dispatch_attempts` | 逻辑请求唯一，尝试按请求和序号唯一。按模块、请求模型、开始时间聚合 |
| `v3_146_0_lead_subject_streams.go` | 扩展线索收据、周期和范围表，新增 `agent_scheduler_slots` | 收据原主键保留。保存原会话范围、主体流、分区和首条时间。按流、状态、入库时间、Hub 顺序领取。调度槽按模块、资源范围和槽号唯一 |
| `v3_147_0_profile_subject_batches.go` | 扩展画像任务，新增 `profile_subject_progress`、`profile_batches`、`profile_batch_members` | 主体流唯一进度。批次、成员唯一。任务仅一个活动批次。按分区、状态、可领取时间、流键和 Hub 定位 |
| `v3_148_0_quality_samples.go` | `agent_quality_samples`、`agent_review_verdicts` | 窗口、模块、层、对象唯一。复核 ID、轮次、评审者、修订号唯一，请求 ID 幂等 |

- [ ] 新增 `S/migration/migrations/agent_quality_test.go`、`S/service/agent_quality_policy_test.go`、`S/repository/agent_quality_receipt_test.go`。先用旧数据升级、重复升级、两租户同账号、迟到登记、版本冲突和恢复边界证明现有缺口。

```text
cutover_at=10:00:00, max_hub_id=500
09:59:59 / 501 → history
10:00:00 / 500 → history
10:00:00 / 501 / trusted_live → fresh
10:00:01 / 502 / backfill → history
10:01:00 / 503 / paused → review，恢复后外发 0
双写同一 Hub → 每模块仅 1 行，received_at 保持首次入库时间
策略版本 3 并发改为 4 → 1 次成功，1 次冲突，重读为 4
```

- [ ] 在 `markTrustedLeadAnalysis` 和画像入口保留业务开关、可信来源、时间及群私判断。记录 `eligible / excluded / unknown`、原因、原始分组、当前分区、版本、首次有效完成时间、批次和效果状态。入站持久化与资格快照同事务。模块收据登记失败时由已有恢复扫描补齐，首个时间不可刷新。按规格的入站资格表从 Hub 侧左连查漏。
- [ ] 实现 `GET/PUT /api/agent-quality/accounts/:account_id/policy`，提交 `expected_version`。缺租户、跨账号、绑定不符、非法状态迁移均拒绝。观察器仅用已有记录，接管时先停旧领取，核对已交接及未知结果。停用后不可回到原执行器。
- [ ] 在独立库实跑升级前后旧读、双实例领取、回退读与查询计划。新索引用模拟热点分布确认按租户和时间范围命中。执行 `GOMAXPROCS=2 go test -p 1 -count=1 ./internal/migration/migrations ./internal/repository ./internal/service -run 'TestAgentQuality|TestInboxIngress'`。提交 `feat(quality): 固定入站资格与账号策略版本`。

## T1 · 客服授权、沉默与逐条确认

新增 `S/{model,repository,service}/reply_authorization.go`、`W/components/ReplyGroupGrants.vue`。修改 `S/service/{inbox_ingress,gateway_group_ai_policy,agent_group_reply_gate,smart_cs_orchestrator,webhook_ai_result,webhook_outbound,inbox_ingress_outbound,outbound_delivery}.go`、`S/repository/{message_hub_inbox_outbound,delayed_outbound_repo,message_journey}.go`、`W/views/channels/account-manage.vue`。

- [ ] 新增 `S/service/reply_authorization_test.go`、`S/repository/reply_dispatch_decision_test.go`、`U/reply_group_grants.test.js`。先证实只凭群开关可以进入旧链路、撤销后旧待发仍能被领取、内部通知会进入旧成功计数。以相同输入分别走网关、官方回调、即时与延迟、桥接领取和补取。

```text
来源拒绝 + 已授权 + 明确求助 → model_calls=0, outbox=0
未授权 + 点名 + 部署问题 → group_not_authorized
已授权 + “早安” → no_actionable_request
已授权 + “部署报错怎么查” + 原门控允许 → 生成一次
短求助澄清 60 / 61 字 → 通过 / 拒绝草稿
授权 v4 入队，v5 撤销 → 交接 0，撤销前已交接的只收回执
首屏全拒，次屏 1 条有效 → 可取到 1 条
内部投递 17 + 批量确认 1 + 客服逐条确认 0 → 客服确认 0
```

- [ ] 在 `attemptAITrigger` 的资料加载前求现有否决规则与场景授权的交集。按项目场景匹配管理员维护的主题、求助表达、排除项。仅点名且无问题返回沉默。用当前会话、群、授权版本再次检查生成文本、可见性和隐私。保存一次澄清状态，后续补充同一问题才继续作答。
- [ ] 在 `ClaimPendingOutbound`、延迟队列及 `walkPages` 先按授权和原 Hub 过滤再分页。交接记录用出站 ID 唯一，在同一事务锁策略并核对版本后登记交接许可，执行器实际交接前再验。将已开始外部调用与未交接区分。外部结果未知禁止重新派发。对缺原 Hub 的旧自动回复保持阻断。
- [ ] 管理端展示稳定群、当前角色、撤销时间、有效范围及否决理由。旅程按客服业务类型关联逐条回执，保留旧字段供旧客户端使用。无独立已读证据显示未知。发布观察时分别核对具备资格的自然正例与拒绝例。
- [ ] 执行 `GOMAXPROCS=2 go test -p 1 -count=1 ./internal/service ./internal/repository -run 'TestReplyAuthorization|TestReplyDispatch|TestWebhookAI|TestOutbound|TestMessageJourney'` 和 `npm run test -- tests/unit/reply_group_grants.test.js`。提交 `feat(reply): 约束客服群授权和交接范围`。撤销失效时暂停该账号客服，保留其他两模块的收据。

## T2 · 评分、有效期、归档和通知

新增 `S/service/lead_qualification.go`、`S/{model,repository}/lead_demand_evidence.go`、`S/{model,repository}/lead_notice_event.go`。修改 `S/service/{lead_analysis_cycle,lead_analysis_result,lead_analysis_archive,lead_analysis_opportunity,lead_demand_key,lead_mining_config,clue_archive,lead_notify}.go`、`S/repository/{lead_analysis_cycle,lead_notify}.go`、`S/model/{lead_mining_judgement,lead_notify}.go`、`W/views/leads/{MiningAgents,Evidence}.vue`、`W/views/clue/List.vue`。

- [ ] 新增 `S/service/lead_qualification_test.go`、`S/repository/lead_demand_evidence_test.go`、`U/lead_qualification.test.js`，扩展 `S/service/{lead_analysis_cycle,lead_notify_durable}_test.go`。先断言客户、标签、商机、线索和待发五类写入数，覆盖普通与双层判定、恢复和并发。

```text
effective_min = max(50, frozen_min, current_min)
expires_at = min(最早本人支持证据时间 + 24h, 已明确的更早截止时间)
49 / 50 / 51，配置 0 → candidate / qualified / qualified
55，冻结 50，当前 60 → 阻断正式写入
分数缺失、-1 或 101 → 结构错误，禁止归入 miss
同一证据 45 unknown → 55 resource → 55 demand
     → 首次五类写入全 0，最终 1 档、1 商机、2 渠道事件
每渠道 2 位不同负责人，换发送账号再恢复 → 共 4 条投递，无新增
发生已满 24h 或约定已过、证据对应两个旧档 → review，通知 0
```

- [ ] 在 `leadCycleJudgementRecord` 前逐项验证完整性、证据集合、归属、时效与得分。保持 `matched == is_clue`，新增 `qualification`。对 0 分显式值和未提供分数作区分。禁止从 `current` 猜主体。`Complete` 针对新策略只给 `qualified` 生成效果计划，其余写明逐条结论并清活动指针。保留旧周期的读取语义。
- [ ] 在 `ApplyEffect` 的 `archive` 事务中锁定主体，先查已映射证据和历史主体消息，再决定复用或创建。首个有效 Hub 固定需求 ID，角色不入键。首次进入正式状态才按策略写客户、标签和档。唯一冲突复读同一需求，冲突指向多个档转复核。`opportunity` 以稳定需求幂等。若写前策略收紧，记 `effect_status=blocked`，结束自动处理并登记复核。
- [ ] 归档事务内生成 `first_qualified` 渠道事件并冻结接收者。调用 `EnqueueOwner` 对同一地址去重，失效路由显式记缺口。`NotifyOwner`、`EnqueueExternalForClue` 和 `processClaimed` 对自动线索校验同一事件、当前授权和时效，缺事件时不得绕行。演练归档前、提交后、外部结果未知三处中断，最后一种只核对回执。
- [ ] 显示生效分数、原始命中、候选、复核、正式档、通知事件与投递数。运行 `GOMAXPROCS=2 go test -p 1 -count=1 ./internal/service ./internal/repository -run 'TestLeadQualification|TestLeadDemand|TestLeadAnalysis|TestLeadNotify|TestLeadMining'` 和 `npm run test -- tests/unit/lead_qualification.test.js`。提交 `feat(lead): 在业务写入前校验资格并按需求去重`。回退暂停自动归档和派发，已发送、待回执及证据映射保留。

## T3 · 画像的逐条证据与规范词

新增 `S/{model,repository,service}/profile_tag_evidence.go`、`S/{model,repository,service,controller}/profile_tag_suggestion.go`、`W/components/ProfileTagSuggestions.vue`。修改 `S/service/{customer_profile,message_history_reader,customer_360}.go`、`S/repository/{message_hub_inbox,customer_tag_assignment}.go`、`S/controller/customer_360.go`、`S/router/agent_quality_routes.go`、`W/views/customer360/{ProfileAgents,List}.vue`、`W/api/customer360.js`。

- [ ] 新增 `S/service/profile_tag_evidence_test.go`、`S/repository/profile_tag_evidence_test.go`、`U/profile_tag_suggestions.test.js`。先复现积压后本人原文被挤出、空标签被重试、群名被写成个人标签。检查模型实际收到的输入和数据库最终状态。

```json
[
  {"hub_id":101,"outcome":"no_evidence","tags":[]},
  {"hub_id":103,"outcome":"supported","tags":[{"name":"游泳意向","category":"interest","confidence":0.9,"evidence_hub_ids":[103]}]}
]
```

- [ ] 固定 101 为甲问好，102 为乙谈跑步，103 为甲求游泳课，后续再插入 81 条他人消息。每次推理只传对应成员的输入。101 看不到 102、103 或据此更新的客户摘要。103 引用 102 必须复核，引用 103 且词表已收录时只给甲写一条。交换发生时间与入库顺序，再测同一时间不同序号。查询必须同时满足两种截止条件，强制放回触发原文。
- [ ] 在 `buildProfileTranscript` 先预留本人原文预算，再选历史。在 `buildProfileSystemPrompt` 移除强制非空标签，`judgeWithFallback` 区分合法空与结构错误，`sanitizeProfileTags` 验证每条证据。缺字段、空白证据、超长原文、已删除引用、伪造编号分别断言。`no_evidence` 只完成任务，不动长期标签。将 `resolveProfileCustomer` 的写操作延后到获准写入的事务。
- [ ] 在 `persistTags` 前按词表和同义词版本归一。`persistGroupMemberTags` 不得将群名作为旁人长期特征。重复来源只追加证据，人工标签不被覆盖。串行测试建议 `map/create/reject`、同请求重试、并发修改冲突、原文权限撤销。旧建议保留审核状态，新词表仅处理之后的入站。标签页以完整接口为准，验证超过主表摘要上限和旧数据缺证两种情况。
- [ ] 执行 `GOMAXPROCS=2 go test -p 1 -count=1 ./internal/service ./internal/repository -run 'TestProfileTagEvidence|TestProfileTagSuggestion|TestCustomerProfile|TestCustomer360'` 和 `npm run test -- tests/unit/profile_tag_suggestions.test.js tests/unit/customer360_profile_tags.test.js`。提交 `feat(profile): 按本人发言验证画像并允许空结果`。发生串人时停写画像，保留受影响的来源集合供核对。

## T4 · 失败分类、隔离和恢复

新增 `S/{model,repository,service}/agent_work_failure.go`、`S/{model,repository}/agent_quality_review.go`。修改 `S/service/{lead_analysis_cycle,lead_analysis_recovery,customer_profile,customer_profile_recovery}.go`、`S/repository/{lead_analysis_cycle,customer_profile_task}.go`、`S/model/{lead_analysis_cycle,customer_profile_task}.go`。隔离写入与 T8 的人工结论分开。

- [ ] 新增 `S/service/agent_work_failure_test.go`、`S/repository/agent_work_failure_test.go`。在两实例、同一冻结输入和可控时钟下运行。以第二条任务可领取为释放证据。旧 `attempts` 保留作领取次数。

```text
t=0s   第 1 次解析失败 → parse_failures=1，最早 t=30s 重试
t=30s  第 2 次解析失败 → parse_failures=2，最早 t=150s 重试
t=150s 第 3 次解析失败 → review，旧代次失效，后继可领
两次争锁后首次解析失败 → parse_failures=1
已归档、商机失败 → 只恢复商机，归档及通知事件计数不变
首次失败后工具提示再等 20 分钟 → 立即隔离，释放队列
首次失败后 t=840s 仍未结 → 独立扫描隔离，t=900s 内后继可领
```

- [ ] 以同一次逻辑执行的结算 ID 去重，按成员、输入摘要和结构版本累计解析失败，避免提供者内部重试和任务重领重复计数。成功解析清零。首次失败时间跨错误类别保留。给推理设截止时间，首个调用超时也产生明确失败记录。工具不可用、超时和限流按 30、120、300 秒退避，额外抖动上限为本次间隔的 10%。
- [ ] 新增独立扫描，每 10 秒查即将越过预算的活动工作。租约延长和新调用均受 `first_failure_at + 14m` 限制。隔离事务在锁内检查代次，撤销续租，更新复核、阶段、原因及检查点。对已转复核的同一工作重复执行应无新增效果。模拟扫描停机，恢复时以原始时间补记实际超限。
- [ ] 线索未分析的冻结成员转复核，条件清空匹配的活动指针。已消费成员保留原判定，副作用单独复核，`PendingEffects` 排除隔离周期。画像 `ClaimDue` 与 `ClaimHub` 共用活动状态白名单，`pending/retry/processing` 才阻塞后继。移除已隔离任务触发的会话级失败等待。晚到事务验证失败且客户、标签、游标均无变更。
- [ ] 执行 `GOMAXPROCS=2 go test -p 1 -count=1 ./internal/service ./internal/repository -run 'TestAgentWorkFailure|TestLeadAnalysis|TestCustomerProfile'`。提交 `fix(recovery): 隔离失败成员并释放同队后继`。回退停止新领取，保持已隔离状态，恢复器不得把复核自动改回待领。

## T5 · 指定模型登记、调度与结果核验

新增 `S/{model,repository,service}/model_dispatch_outcome.go`、`S/controller/agent_model_status.go`、`S/aiagent/llm/dispatcher_outcome.go`。修改 `S/aiagent/llm/{dispatcher,dispatcher_register,dispatcher_persistence,dispatcher_agent_model}.go`、`S/service/{customer_profile,lead_analysis_cycle,smart_cs_orchestrator}.go`、`S/router/agent_quality_routes.go`、`W/views/customer360/ProfileAgents.vue`。调度器返回选择事实，不直接访问业务表。

- [ ] 扩展 `S/aiagent/llm/dispatcher_agent_model_test.go`、`S/service/customer_profile_model_preference_test.go`，新增 `S/service/model_dispatch_outcome_test.go`、`U/agent_model_status.test.js`。先复现未登记、禁用、租户不可见及调用失败共用同一原因的情况。跨租户界面统一返回不可选。

```text
逻辑请求 A，同名首个提供者超时，同名第二个合格 → 分母 1，分子 1，尝试 2
B 指定未登记，允许的备用模型完整通过 → 有效分析 1，指定成功 0
C 无路由且返回值为空 → 分母 1，指定成功 0，失败 1
D 全局覆盖但返回同名 → 指定成功 0，覆盖 1
E 未指定 → 单列，A 至 D 指定可用率合计 1/4
```

- [ ] 在 `Dispatch` 前登记请求 ID、模块、任务、阶段和目标名。服务端拿到解析结果后更新终态。即使无返回值、超时或进程重启也保留分母。提供者尝试关联原逻辑请求，统一分别记录覆盖、回退和无路由。切断未授权的备用候选。全局覆盖默认不具备目标策略的正式产出资格。
- [ ] 诊断页按账号展示实例加载版本、目标模型可见数量、启用数、实际匹配数及最后失败原因。逐实例核对持久化记录、缓存、租户可见性、去空格后的精确名称、启用、覆盖、限流和响应。保留旧 `requested_model_unavailable` 供兼容读取。生产快照中的零同名只支持先查登记，无法单独证明运行时故障类型。
- [ ] 运行维护人员按诊断结果恢复已验证的同名提供者或重新加载缺项实例。在隔离环境以相同的合成正负例和缺证案例对主、备用模型逐项打分。要求 T1–T3 的禁止项零例，适用语义抽检达到 T8 标准。按版本授权备用，禁用时立即停止其新产出。原模型无法供应时记录实际影响和再次验证条件，T5 仍按原目标计算。
- [ ] 执行 `GOMAXPROCS=2 go test -p 1 -count=1 ./internal/aiagent/llm ./internal/service -run 'TestDispatcher|TestModelDispatchOutcome|TestCustomerProfile'` 和 `npm run test -- tests/unit/agent_model_status.test.js`。提交 `feat(llm): 分开记录指定模型选择与有效响应`。回退恢复上一版已验路由，保留尝试和故障记录。

## T6 · 线索按人分流、到期触发和历史配额

新增 `S/{model,repository,service}/agent_scheduler.go`、`S/service/lead_subject_stream.go`。修改 `S/{model,repository}/lead_analysis_cycle.go`、`S/service/{lead_analysis_cycle,lead_analysis_recovery,lead_analysis_context,lead_analysis_budget,lead_analysis_result}.go`。调度器负责领取次序、并发和租约。业务服务负责组批和结果判定。

- [ ] 新增 `S/repository/{agent_scheduler,lead_subject_stream}_test.go`、`S/service/lead_subject_stream_test.go`。在独立库中用两个实例争抢同一组任务。先复现不足条数的流一直没有周期、旧活动周期阻止新消息领取、同群多人被单一结论消费。

```text
同群甲 t=0、30、50s，乙 t=10s → 甲 t=50s 满 3 条，乙 t=190s 单条到期
甲 t=0、179、180s → 前两条 t=180s 结批，第三条下批，不能因扫描晚到并入
私聊 t=0、1s → t=1s 满 2 条，只有 1 条时 t=180s 到期
同人 852 条历史待办 + 1 条实时 → 到期时实时可领，历史正式写入和发送均为 0
两队持续可领，跨实例成功领取 25 次 → 新增 20，历史 5，失败争抢不计
冻结 [11,12,13]，返回 [11,11,13] → 结算回滚，消费 0，归档 0
冻结 [11,12,13]，11 可信未命中，12、13 支持同一需求 → 3 条完成，1 项资格判定
冻结 [11,12,13]，11 可信未命中，12、13 需求归属不清 → 1 条完成，2 条复核，正式写入 0
线索入库后第 900 秒提交，归档在第 920 秒 → 分析按时，归档用时另计
```

- [ ] 扩展 `LeadAnalysisIdentity`。保留原会话标识 `conversation_scope_id` 供历史和背景查询。仅对已切换的 `lead` 分流，`scope_id` 使用规格中的主体分流元组生成 SHA-256 摘要并编码为 64 个十六进制字符。原范围、旧周期与 `reply` 模块保留原键。先登记收据，再按所属流查 `PendingEffects`。将 `Register`、`Claim`、`Renew`、`Release`、`Abandon`、`Complete`、`ApplyEffect`、`FinishEffects` 和所有恢复查询逐个改到同一身份。用两个租户同名会话、一人跨群和客服周期键不变验证隔离。
- [ ] 在 `Claim` 锁定流的首条待办，确定 `deadline = first.received_at + 180s`。只取同策略版本且 `received_at < deadline` 的最早连续成员，最多取配置条数。满额或数据库当前时间不早于期限就冻结。版本变动截断旧批，禁止跳过旧首条。过晚才登记且已落后于已提交进度的成员单列复核。`RecoveryLatest` 和 `RecoveryPage` 保留查漏工作，另按到期索引每 10 秒扫描，保证没有后续入站也会唤醒。
- [ ] 每模块共享领取计数，按新增、新增、新增、新增、历史轮转。分区内按租户轮转，再选最早截止的可领取流，同截止按首条时间和 Hub ID。先检查空闲槽和限流，再用短事务同时更新槽、流和冻结成员，成功才移动计数。目标队无可运行任务时借给另一队，保留借用统计。过期槽由新代次接管。入箱即时唤醒也要经过同一入口。用两个租户持续积压、历史独占、空队恢复流量和进程崩溃验证无饿死及无双领。
- [ ] 输入分开列出冻结成员和背景。输出逐条给出 `hub_id` 与 `evidence / miss / review`，证据只能属于一个明确需求。校验 ID 集合、唯一性、作者、证据和更新行数。预算不够时先裁背景，再拆分尚未冻结的工作。已冻结原文放不下时复核。多个未分清的需求按 T2 处理。归档完成时间和逐条分析时间分开记录，候选、未命中和正式命中各按真实覆盖计数。历史只落隔离结论。
- [ ] 执行 `GOMAXPROCS=2 go test -p 1 -count=1 ./internal/repository ./internal/service -run 'TestAgentScheduler|TestLeadSubjectStream|TestLeadAnalysis|TestLeadQualification'`。提交 `feat(lead): 按主体分配新旧周期并为小批设置期限`。超载先限制新增并发增长并核对等待分布，发生越序或重复写入立即暂停受影响范围，保留工作分区和活动代次。

## T7 · 画像同人合批与不同客户并行

新增 `S/{model,repository,service}/profile_batch.go`、`S/{model,repository}/profile_subject_progress.go`。修改 `S/service/{customer_profile,customer_profile_recovery}.go`、`S/{model,repository}/{customer_profile_task,customer_profile_run}.go`、`S/repository/{customer_tag_assignment,agent_scheduler}.go`。T3 的证据判断保持逐条执行。

- [ ] 新增 `S/repository/profile_batch_test.go`、`S/service/profile_batch_test.go`，扩展 `S/service/customer_profile_recovery_concurrency_test.go`。先证明旧会话游标会跳过其他人的低编号任务。用同步屏障控制两个进程的领取与返回顺序。

```text
同群甲 0s、30s、31s，乙 10s → 甲前两条同批，甲第三条下批，乙独立
同人同一秒 21 条 → 按 Hub 顺序分为 20 和 1，后批等前批结算
私聊同人 2 条 → 2 批，每批 1 条
甲 101 合法空，103 有证据 → 两条完成，1 次写标签，2 个逻辑请求
甲 101 已校验，103 第三次解析失败 → 101 完成，103 复核，101 只推理一次
101 入库后第 1,790 秒校验成功，第 1,801 秒同批事务提交 → 101 已完成但超时
提交时恰满 1,800 秒 → 按时，模拟回滚 → 未完成
领取后换代，旧执行器最后提交 → 标签、来源、任务和进度写入均为 0
同一客户跨群晚返回旧事实 → 来源可查，较新的事实和人工标签保留
两实例共 12 群持续就绪 → 同时运行总数 ≤8，每群 ≤2，每个分流 ≤1
```

- [ ] `Enqueue` 只登记和唤醒。用主体进度替代 `conversationLock`、`runnableCustomerProfileTasks` 的整群前序判断和 `GetByConversation` 跳过逻辑。新分区不以旧 `LastMessageID` 推断已完成。用 `ClaimHub` 和 `ClaimDue` 竞争同一批，确保取到相同冻结集合且仅一个实例持有效令牌。
- [ ] 按首条时间固定窗口，群消息 `received_at ≤ first.received_at + 30s`，满 20 条提前封批。以锁定时已提交成员为准，迟到消息进入后批或复核。总槽按服务集群共享，群槽按租户、账号和稳定群共用，主体槽按流独占。三层槽在同一事务领取，重试等待时让出计算槽并保留本流顺序。限制同时执行的推理请求，禁止一个 20 条批次在槽内另开 20 路并发。
- [ ] 一次读取可覆盖所有成员的历史范围，再逐条应用 T3 的双重时间边界和预算。每条保留独立请求 ID 和待提交结果。失败成员按 T4 重试，已校验成员只在输入摘要、授权和证据仍一致时复用。仅在全集都有明确处置后结算。失租时拒绝原提交，由新执行器核对中间结果和来源变更。
- [ ] 在一个事务内按策略、批次、主体进度、客户、规范词的顺序加锁。重新检查当前代次及冻结成员，再合并标签、证据、主表摘要、任务终态和连续进度。模拟写完第一条来源后回滚，检查所有投影均未变化。并发写同一客户同一词时只留一份关联和各自来源。旧会话统计仅供兼容查询。
- [ ] 执行 `GOMAXPROCS=2 go test -p 1 -count=1 ./internal/repository ./internal/service -run 'TestProfileBatch|TestProfileTagEvidence|TestCustomerProfile|TestAgentScheduler'`。提交 `feat(profile): 按人合批并原子提交画像证据和进度`。回退先将每群并行减至 1、每批减至 1 条，保留主体进度。出现串人或丢成员时停止该范围写入。

## T8 · 抽检、人工反馈和旅程统计

新增 `S/{model,repository,service}/agent_quality_sample.go`、`S/{service,controller}/agent_quality_review.go`、`S/service/agent_quality_metrics.go`、`W/views/messageJourney/Reviews.vue`。扩展 `S/{model,repository,service,controller}/message_journey.go`、`S/router/agent_quality_routes.go`、`W/api/{agentQuality,messageJourney}.js`、`W/router/modules/messageJourney.js`、`W/views/messageJourney/Index.vue`。保留 `S/service/lead_mining.go` 和 `W/api/leadMining.js` 的原反馈接口与枚举。

- [ ] 新增 `S/service/{agent_quality_sample,agent_quality_metrics}_test.go`、`S/repository/agent_quality_review_test.go`、`S/controller/agent_quality_review_test.go`、`U/{agent_quality_reviews,message_journey_quality}.test.js`。扩展 `S/service/message_journey_test.go`。先用没有反馈、全为沉默、漏登记、按时与超时各一条、分层抽样和重复提交验证结果。

```text
0 条复核 → rate_pct=null，页面显示缺证
12 条已复核，0 条误报 → rate_pct=0，展示 0/12
100 条客服决策全为沉默 → 可评是否该答，切题率缺证
100 条到期线索，94 条按时，2 条逾期，3 条复核，1 条漏登记 → 94%，未通过
21 条画像中 1 条尚未到期，19 条按时，1 条超时 → 19/20，95%，另列 1 条未到期
同一请求 ID、相同内容提交两次 → 1 个修订版本，业务写入和投递 0
同一请求 ID 更换结论、越权读取证据或本人复判自己的样本 → 拒绝
```

- [ ] 为每周自然流量生成不可变总体清单，含窗口、入站或判定 ID、策略版本、渠道、群私、场景和审计时间。客服应答与沉默分层，抽至少 100 条决策。线索全查原始命中、候选和正式提醒，对象交叉时复用证据，分别统计。另抽至少 100 个未命中批次。画像抽至少 100 个长期标签及 30 个空结果。各类样本不足则全查，增加定向排错样本时单独展示。
- [ ] 给各非空层至少一个名额，余量按剩余总体比例分配，余数从大到小补齐，若层数超过最低样本量则扩样。保存随机种子，按种子与稳定对象 ID 的摘要排序无放回取前 `n` 个，写入层大小 `N`、抽中概率 `n/N` 和样本唯一键。重跑同一窗口只补缺行。以独立种子每层抽取向上取整的 10% 交第二人盲评。分歧交业务负责人裁决，保留各轮记录。
- [ ] 在 `GET /api/agent-quality/reviews` 隔离显示故障复核与随机样本。`POST /api/agent-quality/reviews/:id/verdicts` 校验账号、轮次、版本、请求 ID、已有证据归属和可见范围。结论分 `pass / fail / insufficient / not_applicable`，按维度记录原因。线索另记逐项需求、是否有效、是否被识别、是否进入正式档、是否通知。样本只存引用。原文不可用时标缺证，不能替换为容易判断的样本。
- [ ] `Snapshot` 和 `buildJourneyQuality` 保留原计数及浮点字段。增量返回 `quality.metrics`，每个指标带 `numerator`、`denominator`、`rate_pct`、`pending`、`not_due`、`unknown`、`status` 和统计时间 `as_of`。加权指标另附样本原始数量、权重、区间和总体。分母为零时 `rate_pct` 必须为 `null`。前端读取旧接口时先核对 `feedbacked` 和 `reply_attempts`，去掉比例的 `?? 0`。旧宽口径只作历史展示，不用作客服确认率。
- [ ] 将下列算例写进 `TestAgentQualityMetrics_WeightedRecall`。对命中批同时检查漏掉的其他需求，每个需求按首个可识别证据归属一批。各层未命中样本中发现的漏判按 `N/n` 加权。只在全查完成、归属明确且各层有证据时给估计值。统计原始识别和正式产出两个阶段，不能用后续档案覆盖当时的判定。

```text
合成周样本，命中批全查得到 30 个正确识别的独立需求，另漏掉 2 个
未命中层 A 共 800 批，抽 80 批，发现 1 个漏判 → 估计 10 个
未命中层 B 共 200 批，抽 20 批，发现 1 个漏判 → 估计 10 个
识别召回估计 = 30 / (30 + 2 + 10 + 10) = 57.69%
若其中 24 个有效需求成为正式档 → 正式产出覆盖估计 = 24 / 52 = 46.15%
同一需求在 A 层首次有充分证据并漏判，次批才识别 → 仅随首批计漏判，次批单列补识别
首批未抽中，次批属全查 → 回查首批以判归属，禁止将首批另加到概率样本或将次批列为首次识别
```

- [ ] 全查部分固定，抽样部分按层用原抽样单位有放回重抽 2,000 次，重算加权比率，附 2.5% 和 97.5% 分位数作为近似区间。线索以整个判定批重抽。非全查层样本过少、稀有错误零观测导致区间退化或无有效分母时标注无法可靠估计，扩大样本后复核。全查报实际比例与规模。未决或缺少关键层时不得给通过结论。
- [ ] 执行 `GOMAXPROCS=2 go test -p 1 -count=1 ./internal/service ./internal/repository ./internal/controller -run 'TestAgentQuality|TestMessageJourney|TestLeadMining'` 和 `npm run test -- tests/unit/agent_quality_reviews.test.js tests/unit/message_journey_quality.test.js tests/unit/message_journey_route.test.js`。提交 `feat(quality): 分层抽检并按入站核算质量和时效`。统计异常时暂停发布受影响指标，保留样本和修订历史，按原种子复算。

## 集成、容量与验收

### 负载试验

- [ ] 在 `S/service/agent_quality_capacity_test.go` 建可控时钟和模拟提供者，按规格的匿名计数生成合成消息。分别构造空队、同人前有 852 条旧线索及 133 条旧画像、两个热点群、连续结构错误、全局限流、模型超时和运行实例切换。每个场景记录每 15 分钟新增、领取、完成、历史借用、未结、最老等待与内存峰值。测试命令为 `GOMAXPROCS=2 go test -p 1 -count=1 ./internal/service -run '^TestAgentQualityCapacity'`。
- [ ] 用以下两档流量检验余量。基准负载采用实测滚动峰，压力负载为两倍的合成突发。先连续 4 个峰值窗口，再观察 30 分钟。分别记录排队、推理和提交时间的中位数、P95、最大值，按流核对合并成员、模型阶段数、重试次数和实际消耗。不能把不同指标的滚动峰当作历史上同时发生。

| 15 分钟测试输入 | 基准 | 两倍突发 | 核对重点 |
| --- | ---: | ---: | --- |
| 合格线索入站 | 144 条 | 288 条 | 入库后 900 秒内分析完成比例 |
| 线索按人到期或满额 | 61 批 | 122 批 | 多阶段实际请求量、同一人等待和配额 |
| 画像入站及首版逻辑请求 | 152 条 | 304 条 | 入库后 1,800 秒内逐条有效完成比例 |
| 画像按批首计领取负载 | 85 批 | 170 批 | 不同人并行、同人有序和数据库锁等待 |

- [ ] 先按 `所需并发槽数 = 向上取整(每秒新批数 × 每批平均占槽秒数 / 新任务取得的占槽时间比例)` 估算并发。用实测占槽时间比例替换假设值。4 比 1 只规定领取次数。举例，若画像 8 个槽中 80% 的时间用于新增，900 秒内有 5,760 槽秒，按 152 条分摊约 37.9 秒一条。每群 2 槽、每流 1 槽、重试和模型限流会进一步约束容量。按最繁忙群和单独主体复算，并用逐条结果验证。
- [ ] 基准负载先满足 T6、T7 时限及 T1–T4 禁止项。两倍突发报告恢复时间和瓶颈。若模型耗时占主导，先核对供应和配额。若单一群排队且总槽有余量，用合成流量单独比较每群 2 与 3 槽。若数据库锁等待占主导，先缩短提交事务。每次只改一个参数，比较质量、时效及每百条入站成本后再确定初始值。

### 上线前与 7 天自然流量

- [ ] 集成负责人按[测试规范 §1](../../standards/TESTING-STANDARDS.md)核对最终文件树。仓根执行 `python3 scripts/check-layer-boundary.py`、`bash scripts/check-architecture.sh` 和 `python3 scripts/api_verify_full.py`。独立测试库对账升级、二次升级、旧读、新写、失败恢复和回退兼容。按顺序执行 `make audit`、`make lint`、`make vet`、`make test-go`，在 `user-server/` 执行 `GOMAXPROCS=2 go build -p 1 ./...`。逐项记录退出码、跳过项和版本。
- [ ] 在 `user-web/` 执行 `npm run test`、`npm run lint:check`、`npm run build`，错误为零，警告不超过 80 且不增加。按仓库浏览器规则先加载 `browser-debug-rule`，在 `hivemtk-local` 用 `ego-browser` 逐页读取快照，逐个指定元素操作并记录结果。依次点验群授权与撤销、低分候选、画像来源与建议审核、模型状态、未决复判和旅程看板。对每页检查空态、冲突、账号范围和正常结果。保留脱敏快照、响应状态或截图路径。
- [ ] 使用两个兼容实例在独立环境演练观察、暂停、接管和恢复。核对旧实例无法继续持有领取权，旧待发、未知回执、历史复核均无新增交接。逐项模拟 T1–T7 的回退条件，检查回退后资格分母、冻结成员和业务事件数。将合成用例结果与生产自然流量分开存档。
- [ ] 首批选择已核实绑定的小范围账号，按模块冻结版本和水位。观察器旁读既有行为，已知风险范围直接暂停。先核对各实例的策略版本和申领能力，再按模块启用。发现未授权交接、低分正式线索、重复提醒、跨人标签或失租写回立即暂停相应范围。恢复前核对受影响集合、最终状态和回执，重设水位，保留原验收分母。
- [ ] 选定连续 7 天的北京时间窗口，冻结账号、版本和入站范围，结束后等最后一条满 30 分钟。每天同一时点按渠道、群私和新旧分区记录 `期初未结 + 新增 − 有效解决 − 单独人工结案 = 期末未结`。分别核对分析、业务写入和复核三类未结，同一对象在同一统计范围只减一次。列出超 24 小时数量、最老等待、未完成等待 P95、隔离和遗漏。分区转移和进入复核不计总量消化。
- [ ] 在 `docs/verification/` 按验收日期留存脱敏报告。每项列被测提交、环境、策略版本、起止时间、分子分母、例外和证据。T1 看未授权交接及内部通知误计，T2 看低分和重复，T3 看本人证据，T4 看连续阻塞，T5 看指定模型，T6、T7 看同批时限，T8 看样本和分层结论。分别给出通过、失败或缺证，填写未决项的复测条件。仅在对应指标有证据并满足规格时扩大范围。
