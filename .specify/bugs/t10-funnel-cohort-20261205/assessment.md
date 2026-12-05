# Bug Assessment: T10 cohort 与 T10/T11 漏斗空值展示

- Slug: t10-funnel-cohort-20261205（交接指定）
- Created: 2026-12-05
- Verdict: valid
- Severity: high
- Source: 主会话已保存的只读生产证据；本子会话不发生产请求
- Reproduction: partial，本子会话只核对现有证据与源码，不重复线上复现

## Report

`internal-docs/t2-acceptance-20261205/online-t10-quality-current-get.json` 保存了 2026-12-05 17:20 +08:00 租户 18 的 GET `/api/observability/dashboard?window=24h`：ingest=110、ai_dispatch=0、outbound_enqueue=1、inbox_sync=109、downlink_fetch=1、delivered_ack=0；inbox_sync 转化率为 10900%。

主会话随后补充且已实际读取的 7d 页面截图 `temp/hivemtk-online-observability-funnel-20261205.png` 显示 1172 → 145 → 15 → 收件箱 1169（7793.3%）→ 8 → 5。本子会话未重新打开浏览器或截图。`internal-docs/t2-acceptance-20261205/online-observability-seven-day-comparison.json`（交接别名 `E/online-observability-seven-day-comparison.json`，本子会话已读取）记录 2026-12-05 17:36:05 +08:00 同一 7d GET：1170 / 145 / 15 / 1167（7780%）/ 8 / 5。7d 截图和 GET 属不同采样时刻的滑动窗口，不把 1172 → 1170 判为不一致；24h 的 10900% 是独立窗口，不能混用分母。这些聚合证据不能反推出逐轮关联，修复回归使用明确关联的合成 span，而不声称线上修复后必然得到某个百分比。

追加的 `#/conversionFunnel/list` 修复前证据为同目录的 `online-conversion-funnel-rendered-20261205.snapshot.txt` 和 `online-conversion-funnel-refreshed-20261205.snapshot.txt`（交接别名 `E/…`）。主会话已显式刷新并实际读回临时根 `hivemtk-online-conversion-funnel-20261205.png`；本会话只读取已有快照。访问 0、线索 21、意向 584、会话 225、商机 21；线索表格已正确显示 —，顶部会话/访问仍为 0%，线索详情仍为 0.0%。`online-conversion-funnel-ready-20261205.snapshot.txt` 是异步导航尚未完成的旧 lead 页，不作为漏斗已渲染证据。

## Baseline and ownership

产品根由向上查找 `deploy/deploy-api.sh` 确认。开工产品工作区干净，master、两个官方远端均为 `807b72859fe8a9d2e2af8d49ef6ed8d07b358b24`。此 SHA 比主会话明确交接的已验收 SHA 更新，故本任务使用交接的 `79677b9b5ac7980abef0db2ffe5f4113bf6a4745`，基线树 `9a0c46c03e6d00bedaf414e78df0d1ee5e427187`，不从其他任务 HEAD 起步。

独占工作树 `/Users/xiaofang/worktrees/hivemtk-t10-funnel-wt`，分支 `fix/t10-funnel-cohort-20261205`。本会话只拥有下述 Files likely to change；不写 MSG-01、GCRA、根任务清单或主干，不改共享测试/构建/依赖配置；不提交未经 Go 验证的代码，不推送或部署。

用户已追加授权两个既有页面的局部展示和独立窄测试，以及观测漏斗所需的独立 locale 和 resources.json 自有 bundle 追加；不修改 Notifications.vue、notificationCounts 或任何通知 locale，不做无关注释清理。此次追加不授权修改 `ops` 的 conversion_funnel 后端业务。

## Root cause and contract sources

1. 通过 `git show 5873bf424^:specs/007-observability-and-channel-health/spec.md` 读取已归档冻结规格。§3.3 明确写了各节点独立 `COUNT(DISTINCT trace_id)` 及相邻相除。错误并非只在算术实现，冻结定义本身不满足当前事件拓扑。§1.2 又明确限定只读、零新表及缺数据源时只定义，不能捏造。
2. `repository/observability_dashboard.go:Funnel` 独立聚合所有状态、方向和节点，只有时间下界，没有固定截止时间，未锚定入站集合。
3. `tracing.NodeTraceID` 按会话和账号派生，`model.MessageTrace` 明确说明不是轮次唯一键；复用 trace 会合并多条消息，空 trace 也能被 COUNT 成一个。
4. `service/inbox_ingress_persist.go` 同一入站持久化成功时即产生 ingest 和 inbox_sync；`monitor/lifecycle_checklist.go` 也将 inbox_sync 作为入站节点。它与 AI 回复是并列支线。
5. `tracing.BusinessTurnID`、`CarrierForHub`、`inbox_ingress_persist.go` 提供现成业务轮次键：租户、渠道、账号、会话和权威入站消息 ID。出站通过持久化 turn_id 继续关联；不得用同会话最近 trace 推断轮次。
6. `outbound_lifecycle.go` 的入队成功证明为 output.enqueued=true；`tracing.RecordDownlink...` 的认领证明为 output.claimed=true；`inbox_ingress_outbound.go` 区分 delivered、failed、unknown、duplicate 和 transition_applied。仅节点出现或 status=ok 不等于真实送达。
7. 基线页面 `user-web/src/views/observabilityDashboard/Index.vue` 展示“消息轮次”和“阶段转化率”，conversion 非正或 null 会显示破折号。前端 RED 已分别复现数值 0% 被隐藏以及分母、支线和覆盖语义缺失。
8. `ops/service/conversion_funnel.go` 的五个阶段是独立聚合量：访问为 CustomerEvent，线索为 Clue，意向为 intent_records，会话为 CustomerSession，商机为 Opportunity；不是当前 T10 消息轮次 cohort。BuildFunnelCtx 的整体比值为 session/visit，各后续阶段为 cur/prev；prev=0 时浮点 rate 保留零值。GetStageDetailsCtx 同样只有 prev>0 才计算，且失败通过 degraded 表示。只读核对 controller 和 repository 后确认阶段键为 visit/clue/intent/session/opportunity，允许 >100%。
9. 上述汇总的意向段过滤 buy/purchase/order/interested，而详情的 countStage 对意向不加类型过滤；既有后端还有此范围差异，本次不统一或重算它。详情只使用后端明确 rate；当前报告用于保守确认前驱正分母与取数可用性，不承诺两个请求是同一数据库快照。
10. `conversionFunnel/List.vue` 的 summary 在零访问时回退 0，详情加载与模板又用 rate || 0，把未定义显示成 0%。详情请求未绑定报告窗口，也没有阶段/请求版本归属；切换阶段和刷新时迟到结果可能回写。相邻阶段表格已经正确处理零前驱，不重写该部分、平均流失率、标题或布局。

## Preferred remediation and semantics

只读现有 message_trace 的必要元数据，不改采集、表、模型或无关指标。一次 Snapshot 只获取一次截止时间；漏斗使用同一 `[since, until)` 固定半开观测窗口。其他指标继续既有查询口径，避免静默改变。

cohort 定义为窗口内成功、入站、生命周期 ingest，且租户/渠道/账号/会话/msg_id 完整、turn_id 与现有 BusinessTurnID 派生值一致。历史空 span_kind 仅对六个已知生命周期 node 按兼容生命周期观测处理；明确的 agent_turn / tool_call 一律排除。按完整作用域 + turn_id 去重；trace_id 不参与关联。重复 span 不增加轮次；单独缺 trace_id 而业务身份完整不影响计算。

后续节点仅关联该 cohort 的完整作用域和 turn_id。inbox_sync 还须匹配入站 msg_id；AI dispatch 须成功。出站须提供 is_ai_reply 和实际 enqueued 证据；fetch / ACK 必须匹配同轮已确认入队的出站 msg_id。unknown、failed、skipped、重复回执、未认领和无成功证明不能计为已达。时间窗按 message_trace.created_at 的观测入库时间定义，不冒充客户端发生时间或耗时。重试跨窗等采集覆盖限制明确记录。

阶段计数改为 cohort 的去重已达轮次。所有可计算百分比统一使用该入站 cohort 为分母，明确返回 conversion_basis=cohort_reach 和 denominator_node=ingest，不再宣称邻接阶段转化，支线独立。仍保留六个 node，inbox_sync 放在 ingest 后，并返回 branch 区分入站/AI 回复支线。

返回 observed_spans、unattributed_spans 与 cohort_size 解释覆盖。无合格入站分母返回 conversion=null；入站缺身份时整份 cohort 为 partial，所有百分比为 null；某阶段身份/成功证据不足时该阶段百分比为 null，不返回假零或夹成 100。历史未关联数据仍可通过 observed_spans 看见，不回填虚构 turn_id。

## Files likely to change

- `user-server/internal/repository/observability_dashboard.go`
- `user-server/internal/repository/observability_dashboard_repo_test.go`
- `user-server/internal/repository/observability_dashboard_funnel_test.go`（独立新增）
- `user-server/internal/service/observability_dashboard.go`
- `user-server/internal/service/observability_dashboard_test.go`
- `user-server/internal/service/observability_dashboard_funnel_test.go`（独立新增）
- `user-web/src/views/observabilityDashboard/Index.vue`
- `user-web/tests/unit/observabilityDashboard_funnel_render.test.js`（独立新增）
- `user-web/src/i18n/resources.json`（只追加 observabilityFunnel bundle）
- `user-web/src/i18n/locales/observabilityFunnel.zh.json`（独立新增）
- `user-web/src/i18n/locales/observabilityFunnel.en.json`（独立新增）
- `user-web/src/views/conversionFunnel/List.vue`
- `user-web/tests/unit/conversionFunnel_undefined_ratio.test.js`（独立新增）
- 本目录 assessment.md、fix.md、test.md（Git ignore，本地产物）

## Regression expectations

- 110 入站、109 inbox、1 enqueue 的交接形状不再产生 10900%，inbox 到达率按入站分母为 99.1%。
- 共享 trace 的多轮分别计数；不同租户、渠道、账号、会话、turn 不串联；同轮重复只算一次。
- inbox 与 AI 独立，不因另一支线缺节点而变成相邻转化。
- 无入站 cohort 的孤立阶段、窗口外节点和 outbound ingest 不进 cohort。
- 空/不符 turn、缺账号或消息 ID、历史空 trace 均不硬算；null 的 JSON 序列化须断言。
- enqueue/fetch/ACK 关联到相同出站消息；失败、unknown、重复 ACK 与无证明节点不算成功。
- 仓储拒绝 nil、系统、已取消的上下文及多租户模式下缺租户的上下文；单机模式保留既有显式默认租户口径，查询仍钉死该租户。固定上下界排除其他租户和 cutoff 边界。
- Snapshot 只读取一次时钟，并保持成本/送达/渠道/意图其他段既有结果。
- 观测页在原三列表格中显示累计到达率、入站分母、入站/AI 支线及覆盖状态；null/非有限/非数值是未知（—），合法 0 是 0%，partial 数量标注已证实下界，不封顶或重算后端比例。
- 转化页访问 0、会话 225 的顶部为 — 且无百分号，线索前驱访问 0 的详情为 —；正分母真零保留 0%/0.0%，大于 100% 的真实比值保留；平均流失率与相邻阶段表格保持既有结果。
- 详情绑定报告的 start_time/end_time，缺必要元数据时保守显示未知；阶段切换立即移除旧详情，阶段切回与报告刷新均不能被早先请求覆盖。

## Validation constraints

主会话明确禁止本子会话执行 Go build/vet/test、浏览器和生产请求。Go 只有测试源码先于实现，未执行 Go 红/绿；运行须由主会话取得 Go 槽后调度，不提交未经 Go 验证的后端。追加前端已获准执行轻量 JS 单测和局部 ESLint，实际完成 RED/GREEN；最终 5 个文件 47 个用例通过，stderr 为空，精确命令和哈希见 test.md。未启动全量前端构建。

## Risks

漏斗 count 与 conversion 的语义修正是有意的 API 变更，conversion 变为 nullable；需要主会话在 Go 门禁、组合验证和后续页面点验中核对。严格新键可能使历史样本不可计算，这是如实展示。当前写库 best-effort 及部分旧入队路径缺成功证据时将保守不计算；不扩大到采集改造。前端 JS 单测不代替浏览器布局、真实请求或线上验收。转化页独立统计源的范围差异和跨请求数据变化未被本次前端修正消除，不宣称端到端 cohort 转化。
# 独立复核追加：真实旧批量 ACK 与并发报表刷新

2026-12-05 18:26 +08，独立只读复核完成全部13个候选文件及必要writer契约引用。两项均在本轮已认领文件内处理，不改变原业务聚合、历史数据或部署范围。

- 候选缺陷：inbox_ingress_outbound.go 的旧批量 ACK 实际写入 StatusSkipped、legacy_batch=true、transition_applied=false；候选在解析输出前排除 skipped，导致本应未知的逐消息送达覆盖显示为 complete/0%。原测试只设置 JSON 而继承 ok 状态，未覆盖真实writer。将回归改为真实形状，并补断言 observed_spans=1、count=0、unattributed_spans=1、status=partial、conversion=null；人工回复及普通重复回执仍排除成功。后端生产修复须在受控Go实际出现该失败后实施。
- 存量相关缺陷：conversionFunnel/List.vue 的 loadAll 无独立请求版本，连续刷新 A、B 按 B→A 返回时，A 会覆盖最新报表并触发旧窗口详情。追加两个 deferred 响应的真实组件回归，要求最新顶部比值和阶段表保持 B，不为 A 新发详情。先验证失败，再以独立报表请求版本作最小修复。
- 允许修改仍限原13文件及本局部报告；重点为 service/observability_dashboard.go、对应新测试、conversionFunnel/List.vue 与原新建前端测试。前一轮69项前端组合通过属于追加修改前输入，后续须对新输入重验。后端尚无Go通过证据，T10/T11继续待验。

2026-12-05 18:35 +08，父会话完成报表刷新回归的真实 RED/GREEN。RED 为12项通过、1项预期失败：B先返回后A将最新2,250%覆盖成1%。loadAll增加独立reportRequestVersion，并在响应后核对版本，仅三行生产改动。随后10个相关前端测试文件70项通过、零失败零跳过，四文件ESLint零告警，输入哈希稳定，临时依赖链接已移除。精确命令、日志及哈希见主证据目录的 funnel-report-refresh-red-20261205-1834.json 与 funnel-report-refresh-green-20261205-1835.json。本结果仅覆盖隔离候选的前端，不代替后端、主干、浏览器或线上验收；legacy ACK回归仍待取得受控Go槽后先运行RED。

2026-12-05 18:56 +08，父会话已完成真实 legacy ACK 的 RED/GREEN。18:41 的受控 RED 实际执行 TestDashboardFunnel_ManualRepliesAndLegacyACKsStayOutsideAIReach，因旧批量 ACK 被提前排除而断言失败：实得 complete、unattributed_spans=0 和非空 conversion，非环境启动失败。随后仅允许可解析且 legacy_batch=true 的 skipped ACK 通过提前过滤，沿既有不可归属路径记为 partial/null；普通重复回执、人工回复、异常及作用域外记录保持排除。18:45:56–18:47:23 的受控 GREEN 在隔离 PostgreSQL 上完成两包34个测试通过事件（16个顶层用例）、零失败零跳过；repository/service/controller/router 的 build、vet 均退出0。六个后端输入 SHA-256 前后稳定，18:56 再核与 GREEN 完全一致，gofmt 与 diff 检查通过。证据位于主证据目录 funnel-legacy-ack-red-20261205-1841-184109.log 和 funnel-backend-green-20261205-184556-{guard.json,tests-184556.log,build-184631.log,vet-184655.log}。最新独立只读复核（会话 ses_dba2e294fffeNXP4eQvtrf6uzR）完整检查六文件与真实 writer 后无重要缺陷；该复核未另行运行测试。七个前端文件已提交为 988f3426c257dc03f02f26a7d8251acdf7aa06c9，后端准备定向提交。当前结果仅为隔离候选证据；最新主干组合、API 契约、浏览器和实际主干回归尚未完成，T10/T11 保持开放。

2026-12-05 19:11 +08，六个后端文件已定向提交为 33c7a3c7a7c58552a64a3b65b3ccd6617079b62f，并在独立分支合入已验主干 d9f498f87faae8e320a9d5659a28ac7da95e8bb2，形成干净候选 deb2314be8b56e069839014b64d38c2be7b3e64f，树 8b85c39e0ef034686f1e75fd235350d598133d57。13个本任务文件与前后端提交时逐字节一致；较旧基线引入的38个上游文件已完整审查，不将其误记为仅注释变化。新组合前端13个测试文件103项通过、零失败零跳过，八文件 ESLint 零告警；后端19:06:23–19:07:31在隔离测试库运行两包60个通过事件（28个顶层用例，含群摘要降级受影响回归），零失败零跳过，相关四包 build/vet 均退出0，源码和工作树保持稳定。证据为主证据目录 funnel-combination-deb2314be-frontend-20261205-1905-verification.json、funnel-combination-deb2314be-backend-20261205-1907-verification.json 与对应原始日志。19:06起 MSG-01 会话持有串行主干及 API 发布窗口，本候选未主合；API 契约、浏览器、实际主干回归和全量验收仍未完成，T10/T11保持开放。
