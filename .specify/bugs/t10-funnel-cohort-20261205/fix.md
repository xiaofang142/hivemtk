# Bug Fix: T10 入站 cohort 与 T10/T11 漏斗展示

- **Slug**: t10-funnel-cohort-20261205（交接指定，从上下文沿用）
- **Fixed**: 2026-12-05
- **Assessment**: ./assessment.md
- **Status**: partial

## Summary

已写入 repository/service 局部候选和两个既有页面的最小展示修正。观测漏斗移除独立 trace 计数及相邻相除，改为固定半开观测窗口内，以完整业务轮次关联的合格入站 cohort 累计到达率；页面明确未知、数值零、分母、支线与覆盖。转化漏斗仅修正顶部和阶段详情的未定义比值，并约束异步详情归属，保持其独立统计源、相邻阶段比值、真实 >100% 及现有布局。前端 RED/GREEN 和局部 ESLint 已完成；Go 编译、vet 和测试仍未执行，候选保持 partial、未提交，不声明线上已修复。

## Changes

| File | Change | Notes |
|------|--------|-------|
| `user-server/internal/repository/observability_dashboard.go` | modified | Funnel 接收 since/until，显式钉死租户并返回关联元数据；只为出站证明读取必要 input/output，避免读取入站正文或 AI 回复正文 |
| `user-server/internal/service/observability_dashboard.go` | modified | Snapshot 单次时钟；资格、作用域、轮次与逐消息关联；支线、覆盖状态、nullable 百分比及统一入站分母 |
| `user-server/internal/repository/observability_dashboard_repo_test.go` | modified | 适配签名，保留既有成本、送达、账号、选择器及域名 SQL 断言 |
| `user-server/internal/service/observability_dashboard_test.go` | modified | 替身返回真实 span 形状；已有 Snapshot 综合回归改用显式 cohort，保留其他段断言 |
| `user-server/internal/repository/observability_dashboard_funnel_test.go` | added test | 真实 PG 用例：固定上下界、租户、生命周期类型、关联字段及 JSON 证明投影、无效上下文 |
| `user-server/internal/service/observability_dashboard_funnel_test.go` | added test | 纯函数与替身用例：T10 形状、轮次去重、作用域隔离、未知、支线、逐消息成功证据及固定时钟 |
| `user-web/src/views/observabilityDashboard/Index.vue` | modified | 原三列内显示累计入站到达率、支线、逐行分母、已证实下界及覆盖；数值零与未知分离 |
| `user-web/tests/unit/observabilityDashboard_funnel_render.test.js` | added test | 真实 mount 页面/ElementPlus，13 个用例覆盖可见文本、比例原值和九语言目录/回退 |
| `user-web/src/i18n/resources.json` | modified | 仅追加 observabilityFunnel zh/en bundle，其他目录与 fallback 不变 |
| `user-web/src/i18n/locales/observabilityFunnel.zh.json` | added | 19 个自有观测漏斗消息键 |
| `user-web/src/i18n/locales/observabilityFunnel.en.json` | added | 同键英文，插值占位一致，其他七语言按既有机制回退中文 |
| `user-web/src/views/conversionFunnel/List.vue` | modified | 顶部 nullable 比值及 formatter；详情正分母/窗口/降级守卫；清旧详情与请求版本归属 |
| `user-web/tests/unit/conversionFunnel_undefined_ratio.test.js` | added test | 12 个用例覆盖零分母、真零、>100%、窗口、阶段/刷新竞态和统计组件无告警 |

未修改采集写路径、model、conversion_funnel 的 ops 后端、平均流失率/相邻阶段表格算法、Notifications.vue/notificationCounts/通知 locale、MSG-01、GCRA、根任务清单或主干。未新增依赖，不改 package/lock、测试或构建配置；locale manifest 只追加自有 bundle。现有注释原样保留，不做无关清理；新代码不新增说明性注释。

## Resulting contract

1. `Funnel(ctx, since, until)` 仓储签名返回必要字段投影后的 `[]model.MessageTrace`，不再返回独立节点聚合行。读取只发生在 `created_at >= since AND created_at < until`，不是按客户端时间或操作耗时划窗。
2. 合格 ingest 必须成功、入站、完整作用域、非空消息 ID，且 `turn_id == tracing.BusinessTurnID(...)`。按租户、渠道、账号、会话、turn_id 去重，trace_id 不参与关联。缺失或不符的入站身份记入未归属 span，所有百分比为 null。
3. inbox_sync 匹配同一入站消息；AI dispatch 接受现有 writer 实际产生的空 direction，但仍须同轮、同入站消息和成功状态。收件箱是入站支线，不依赖 AI 或出站计数。
4. AI 出站须 `is_ai_reply=true`、`enqueued=true`，且同一完整轮次与出站 msg_id；fetch 须 `claimed=true`；ACK 须 `status=delivered` 且 `transition_applied=true`，并匹配同轮已确认入队的同一出站消息。人工回复排除；failed、unknown、skipped/duplicate 不算成功；旧批量 ACK 缺逐消息翻转证明时为未知。
5. 这不是严格相邻节点转化。某个上游 span 缺失并不否定后续独立、完整的成功证据；每个阶段均为同一入站 cohort 内已观测到达的去重轮次。下游每轮有多条出站/重试也只计一轮。
6. `conversion_basis=cohort_reach`、每行 `denominator_node=ingest`、`denominator=cohort_size`；支线为 inbound / ai_reply。顺序改为 ingest、inbox_sync、ai_dispatch、outbound_enqueue、downlink_fetch、delivered_ack。
7. `conversion` 为 nullable。无合格分母、缺入站身份、该阶段缺身份或成功证明时返回 JSON null。`count` 是已证实到达数；partial 时只是已证实的下界，不等同真实业务总数为零。完整可归属 cohort 中没有该阶段成功观测才返回数值 0；不通过封顶掩盖问题。
8. `observed_spans` 是当前窗口该节点的原始生命周期观测量；`unattributed_spans` 仅计缺身份/关联/成功证明的观测。重复、已知非成功、人工回复和完整身份但不属于本 cohort 的节点不会变成到达轮次，因而这些字段不是简单相加的分区。
9. complete 表示现有观测可归属，并不承诺 best-effort 采集全量无丢失；partial 表示有不可计算覆盖；unavailable 表示无合格 cohort 且未出现缺键观测。时间窗、覆盖状态和入站未归属量均显式输出。

## Tests Added or Updated

- `TestDashboardFunnel_InboxBranchUsesInboundCohort`：显式关联的 110 / 0 / 1 / 109 / 1 / 0 合成形状，109/110=99.1%，1/110=0.9%，不能出现 10900%。这不是对生产数据的新结果预测。
- `TestDashboardFunnel_CompleteScopeAndTurnPreventTraceReuse`：同会话 trace 跨两轮、重复 span、租户/渠道/账号/会话/turn 隔离，覆盖实际 AI writer 的空 direction。
- `TestDashboardFunnel_MissingInboundIdentityMakesConversionNull`：缺字段/不符轮次使覆盖 partial；JSON 必须实际存在 conversion:null，不能仅省略字段。
- `TestDashboardFunnel_HalfOpenWindowAndQualifiedIngress`：since 包含、until 排除、旧消息、孤立阶段、outbound ingest、异常与 agent_turn 排除、空 cohort。
- `TestDashboardFunnel_OutboundRequiresMessageAndSuccessEvidence`：乱序输入、多条出站与重复 span 去重、unknown/failed/duplicate、不同出站消息。
- `TestDashboardFunnel_MissingStageEvidenceDoesNotBecomeZeroConversion`、`TestDashboardFunnel_ManualRepliesAndLegacyACKsStayOutsideAIReach`、`TestDashboardFunnel_BlankTraceDoesNotReplaceTurnIdentity`：缺证明不可计算、人工回复排除、旧批量 ACK 未知、完整轮次不依赖兼容 trace。
- `TestDashboardSnapshot_FunnelCutoffUsesSingleClockRead`：截止时间、窗口下界、generated_at 共用一次时钟。
- 两个 `TestDashboardFunnelRepository_*`：真 PG 的隔离/投影/时间窗/上下文守卫；旧综合 SQL 与 Snapshot 用例保留其他段回归。

以上 Go 用例是已写入源码，不是运行通过清单。Go 测试源码先于实现，没有执行 Go TDD 红/绿。

前端新增两份独立组件回归。观测页在原实现先得到 12 failed / 1 passed；转化页在原实现得到 9 failed / 2 passed，失败直接对应缺失的展示/窗口/异步归属；真零和 >100% 在转化页原本就通过。补充统计组件告警用例得到 1 failed / 11 skipped，再修正属性接口。最终新增用例 25 个与既有 route 6 个、summary 5 个、locale 11 个合计 47 passed，stderr 为空；没有通过放宽断言或超时取得 GREEN。

## Frontend semantics and async handling

观测页保持原三列、六行及已有网格布局，表头改为“阶段 / 支线”“已证实轮次”“累计到达率（入站分母）”。Number.isFinite 只接受真正有限数值，0 显示 0%，null/undefined/NaN/字符串显示“未知（—）”；直接展示后端比例，不相邻相除、不 clamp。逐行显示 denominator，缺失时为 —，零分母仍明确显示 0；partial 数量标为已证实下界，并显示未归属观测量。complete 文案为“观测可归属”，附注不代表采集完整。i18n.global.t 复用现有单例与预编译 JSON 目录，兼容不安装 i18n 插件的既有页面测试，切换语言仍响应。

转化页保持“相邻阶段比值”及会话/访问原标签。顶部比值只在 visit/session 计数有限、非负、未被 stage_errors 指为失败且访问为正时计算；否则内部 null。ElStatistic 的 value 保留 null，通过 formatter 显示 — 并去掉百分号，不把字符串放进数值 prop；已用告警断言复验。

详情请求复用当前 report 的 start_time/end_time，只有当前阶段、报告对象和递增请求版本均匹配才接纳结果；开始查询、切换阶段或报告刷新时清空旧详情，切走再切回同一阶段也不能让最早请求覆盖最新结果。缺窗口/阶段身份/前驱正分母、相关阶段取数失败、详情 degraded 或 rate 非有限数值时显示 —；已知正分母的 rate=0 显示 0.0%，合法 >100% 原值保留。比值仍来自后端，不用当前报告重算详情。后端汇总意向类型过滤而详情不过滤的既有差异已记录在 assessment；本次不改其业务，固定窗口也不等于数据库事务快照。

## Local Verification

轻量检查及文件哈希见 ./test.md。六个后端文件哈希与已完成四项静态门的 manifest 一致，未因前端追加而改写。最终前端 5 个测试文件 47 个用例通过、stderr 为空，四个改动 Vue/JS 文件 ESLint --max-warnings=0；locale 的同键/占位/manifest 追加检查通过。架构门四个基线 warning 的对应文件与 HEAD 字节相同，不属于本轮改动。没有执行全量前端测试、构建、浏览器或 Go 行为门。

## Deviations from Assessment

- 用户在实施期间明确要求把新 7d 截图及 GET 证据加入已有 assessment，已据此补充；截图数值来自主会话已经实际读取的结果，本子会话仅读取保存的 JSON，不启动浏览器。
- 历史空 span_kind 对六个已知生命周期 node 保留兼容观测，明确的其他 span_kind 排除。
- 采集和关联字段完整时，单独空 trace_id 仍可计算；缺 trace 不能作为轮次键，也不能凭它否定真实 turn_id。
- Go 验证按交接指令不执行，故状态为 partial。graphify 重建受本地 Python 缺模块阻断，详见 test.md。
- 用户追加观测页展示授权，随后明确将 conversionFunnel/List.vue 的零分母和阶段详情竞态纳入同一 T10/T11 范围；均在同一隔离工作树完成，未另建台账或分派子任务。

## Follow-ups and integration hold

主会话负责取得 Go 槽、审查本候选，与已接受主干组合后执行 test.md 的最小命令及适用集成门；本会话不轮询、不抢槽、不提交未验证代码。

两个页面的授权内展示修正已有 JS 组件证据；仍未取得真实浏览器、组合构建和修复后线上验收，不能据此关闭 T10/T11。主会话需将 resources.json 的自有 bundle 追加与其他已完成候选串行合并，不覆盖其并行新增条目；通知文件保持其他候选独占。

查询从聚合改为读取窗口内必要观测，未静默截断数据；大租户/30d 的资源表现未测。严格键对历史数据可能给出 partial/unavailable，这是如实暴露覆盖，不回填虚构身份。三个报告为 Git 忽略的本地产物，主会话需直接读取，未强制加入索引。

## 父会话补充 — 2026-12-05

以上是子会话交接时的历史状态。父会话已将候选与当时已接受主干组合为 `deb2314be8b56e069839014b64d38c2be7b3e64f`，执行真实隔离 PostgreSQL 的相关服务/仓储回归：28个顶层用例、60个通过事件，零失败、零跳过；repository、service、controller、router 四包 build 与 vet 均退出0。八项所选只读静态门通过，不将这些子门称为完整 `make audit`。观测页刷新竞态也已完成另行记录的 RED/GREEN，随后前端组合达到103项通过。

合同补充：`status=skipped` 且 `legacy_batch=true` 的旧批量 ACK 会继续进入证明检查，缺少逐消息翻转证据时增加未归属观测、显示未知，不会简单作为已知非成功排除。普通 skipped/duplicate 仍不算成功。人工出站继续排除，完整轮次和逐消息成功证明要求不变。此说明纠正上文对所有 skipped 一概排除的历史概括，以当前实现及回归为准。

真实浏览器验收发现 ECharts 默认按数量排序。局部修补显式设置 `sort: 'none'`、宽度65%、标签右置，已提交为 `549d27061aabeba4c1bafa674b43bcd300413ccc`。实际 SSR 在旧实现上3失败/1通过，修复后14文件107项通过，9文件 ESLint 零告警；独立复核各级发现均为零。浏览器检查了完整、空样本、零分母、真实零、超过100%、明细切换及固定观察窗。动画完成后的正值和零值截图已打开检查，五阶段顺序正确、标签可见。原 partial 夹具违反后端合同，已明确排除并修正夹具后重验；没有据此修改产品口径。

完整 `npm run build` 在精确 `549d27061` 的独立工作树运行，包含正常 prebuild、Vite 配置、版本和PWA生成，退出0；703个产物、入口资源及服务工作线程均已检查，`buildId=549d27061-1796475244232`，原候选未变化。构建保留6288个未使用词条的 warn-only 提示，不代表全量 lint 或全量测试已完成。

证据位于外层 `internal-docs/t2-acceptance-20261205/`：`funnel-combination-deb2314be-backend-20261205-1907-verification.json`、`candidate-static-20261205-2001-funnel-verification.json`、`funnel-combination-deb2314be-frontend-20261205-1905-verification.json`、`funnel-chart-layout-green-20261205-verification.json`、`funnel-chart-layout-independent-review-20261205.json`、`funnel-candidate-browser-20261205-verification.json`、`funnel-full-frontend-build-20261205-verification.json`。浏览器使用实际组件和依赖、仅替换为合成 API，生产请求为零，不替代后端、完整路由或线上验收。最新主干组合、实际主干回归、最终全量门、长窗口资源验证及最终 Graphify 仍沿原任务清单推进；T10/T11整体保持开放。MSG-01窗口已归还T2，其完成的生产操作不重放。
