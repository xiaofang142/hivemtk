# 深度点验报告（2026-12-06 第二轮）

> 第一轮是「打开页面 + 点几个按钮 + 看有没有报错」，只能证明页面能加载，
> 证明不了页面可用。第二轮改为**核对数据一致性**：页面显示的数字必须等于
> API 返回、必须等于库里的真实行数；筛选/翻页要真的改变数据集；写操作要真的落库。

## 〇、第三轮返工（2026-12-07）：把 169 页的浅层结论重做成可复核证据

第二轮收尾时，270 页里有 169 页的证据只写了「渲染正常」「N 行；0 error」，
这类结论无法复核，等同于没验。第三轮把 169 页全部重做，每页至少给出下面之一：

| 页面形态 | 必须给出的结论 |
|---|---|
| 分页表格 | 页面「共 N 条」= 该接口 `data.total`（D1） |
| 无分页的一次性表格 | 表格行数 = 接口返回数组长度（D1） |
| 一页多表（统计/看板） | 逐表在接口的各个具名数组里找匹配（如 `hot_queries=15`） |
| 纯卡片/表单页 | 说明「无列表可核对」，并确认 D5/D6/D7 |

实测覆盖结果：D1 数字配对 84 页，表单/卡片页 78 页，设计内降级 7 页；
D3 翻页实证 4 页、D4 筛选实证 12 页（其余页面无分页器或本就 0 数据，已注明）。

### 本轮新增的真实缺陷

| 页面 | 缺陷 | 修复 |
|---|---|---|
| `/email/info` | 服务商搜索把 name/vendor/smtp 用 `&&` 串联，输入「163」时厂商名（网易）不含关键词，整行被过滤，搜什么都是空 | 改 `\|\|`，任一字段命中即算匹配 |

### 本轮确认的采集陷阱（不是缺陷，但会让结论失真）

| 现象 | 真实原因 | 正确做法 |
|---|---|---|
| 大量页面报「D1 无法核对」 | `page.events()` 是**增量**语义，导航前调用一次就把早期事件消费掉了 | 每页只在导航后取一次全量事件 |
| 多页报 404/500，且路径是**上一页**的接口 | 连续导航时上一页的请求仍在上报，被算进了本页 | 隔离复测：单页单次导航，确认 0 非 2xx |
| `/crm/suppliers` 等报 404 却查不到对应调用 | 同上，页面本身不调用该接口 | 隔离复测后确认 0 非 2xx |
| `/email/info` 表格 11 行对不上任何接口 | 静态常量表（服务商配置说明），非数据展示 | 归入「无列表可核对」 |
| `/ops-overview`、`/system/rag-overview` 行数对不上 | 派生视图：前者取 anomalies 各组前 10 条，后者取产品列表 slice(0,5) | 按 `slice(N)` 口径核对，来源合法 |
| 空态判据漏报 | `el-table` 的文案在 `.el-table__empty-text`（「输入判定ID后加载」「没有符合条件的…」），正则扫正文会漏 | 直接读该节点 |

## 〇·二、并行补 D3 翻页 + D2 落库（2026-12-07）

对 95 个页面实际点击第 2 页，比对「第 1 页整页行文本」与「第 2 页整页行文本」：

| 结果 | 页数 | 说明 |
|---|---|---|
| D3 通过（整页数据不同） | 17 | 真实翻页 |
| 数据仅 1 页 | 10 | 不可验，已注明 |
| 无分页器 | 65 | 一次性表格/卡片页，D3 不适用 |
| **D3 失败** | **3** | 见下，全部修复 |

### 本轮修掉的分页缺陷

| 页面 | 现象 | 根因 |
|---|---|---|
| `/douyinCard` | 分页器只有 1 页，点不到第 2 页 | 仓储先 `Offset/Limit` 再 `Count`，COUNT 被带上分页子句 → 第 2 页 `total=0`（实测 25→0） |
| `/dialogueMemory/list` | 第 2 页返回第 1 页数据 | 仓储只有 `Limit` 没有 `Offset`，controller 注释直接写着「page 恒为 1」，页面却画了分页器 |
| `/crm/list` | 翻页生效但整列空白 | 137 条客户无 `name`，直接 `prop` 渲染成空白，无法区分「没填」与「数据坏了」 |

修复后实测：抖音卡片 `total` 恒 25、三页首条 61→45→35；对话记忆第 2 页首条 532→149。

### 顺带修掉的字典缺陷（D8 写操作实测发现）

`dictionary.GetDictionary` 只在「DB 完全为空」时回退种子。运营新增**一条**自定义行业后，
同域 8 条种子项（制造/金融/医疗/电商/美妆/食品/电子/零售）整体消失——编辑页与筛选器里
这些选项全不见，导入预检还会把存量行判成非法值。改为**种子与 DB 合并**，同 code 以 DB 为准。

### D8 写操作实测结论（5 页）

| 页面 | 结果 |
|---|---|
| `/userSegment/list` | 新增落库 `rfm_rules` id=28 ✅（已清理） |
| `/tagSegmentation/list` | 新增落库 `session_tags` id=81 ✅（已清理） |
| `/domainPool` | 新增落库 `domain_pool` id=137，toast「创建成功」✅（已清理） |
| `/leads/rules`、`/leads/notify-routes` | 必填项是下拉选择，批量脚本只填文本 → 行内校验拦截，未落库（**脚本局限，非产品缺陷**，需逐个手工验） |

> 所有测试数据用 `ZZ_D8_` / `d8test` 前缀，按前缀精确删除并复查为 0。

## 一、判定标准（每页 D1–D8，缺一不算通过）

| 项 | 判定方法 | 为什么必须做 |
|---|---|---|
| D1 展示=API | 页面 `共 N 条` 与列表接口 `data.total` 相等 | 分页/统计写错时会「显示 240 实际 140」 |
| D2 API=库 | 该接口对应表 `tenant_id=1 AND deleted_at IS NULL` 的计数与之相等 | 漏掉软删除条件会把正确行为误判为缺陷，反之会漏掉真缺陷 |
| D3 翻页 | 翻到第 2 页：页码变化、行数 > 0、数据与首页不同 | 页码不生效/空白页在快扫中完全看不出来 |
| D4 筛选 | 输入不可能命中的关键词：总数下降或出现空态；重置后恢复全量 | 「筛选框能输入但后端不认」是最常见的一类假功能 |
| D5 空态 | 无数据时给出明确文案（`暂无数据` 等）而非纯空白 | 空白无法区分「加载失败」与「确实没有」 |
| D6 控制台 | 0 个 `console.error` / 未捕获异常 | — |
| D7 网络 | 0 个非预期非 2xx | 需先剔除已在手册定性的设计内拒绝 |
| D8 写操作 | 新增→核对库；编辑→核对回填+落库；删除→核对软删+行数回落 | 只点开弹窗不算验证，必须走完并比对库 |

## 二、指标口径陷阱（不是缺陷，但误判会浪费一轮）

| 现象 | 真实原因 | 正确判据 |
|---|---|---|
| `/crm/contacts`、`/crm/suppliers`、`/crm/service-providers` 显示 0 行 | 这三页是**从客户 360 钻取的子列表**，需要 `?customer_id=`；且库中有效数据本来就是 0（2 条联系人全部软删除） | 带真实 customer_id 打开；核对时加 `deleted_at IS NULL` |
| `/inbox/list` 表格 0 行但有 344 条 | 该页是自定义会话列表，不使用 `el-table` | 以页面顶部统计卡为准，与 `/api/inbox/stats` 的 `total` 对齐 |
| `/email`、`/template-market` 批量扫描报 404 | 连续导航时旧文档残留，读到了上一个页面 | 导航后等 `location.hash` 真正切换 |
| `/geo-tools/competitors` 等 40+ 页跳 `/module-market` | `tenant_modules` 里 `geo`/`analytics`/`browser-automation` 默认 `disabled`，改库后**必须重启后端**（进程内缓存） | 测试前置 active + 重启；收尾还原 |
| 功能开关点一下就变、但库没变 | `onToggle` 有二次确认框，未点「确定」自然不会发请求 | 必须点确认；这是正确设计而非缺陷 |
| 图表页（`/analytics/cohort-path`、`/reports/llm`、`/sales-cockpit`）`innerText` 极短 | ECharts 画在 `canvas` 里，正文只有标题与 Tab | 用 `canvas` 数量计入内容量，不能只按文本长度判空白 |
| 页面上「共 0 条」但表格有上百行 | 该分页器属于**未激活的 Tab pane**（`/llmRouting/list` 的平台用量 Tab） | 只取 `getClientRects().length > 0` 的可见分页器 |
| 多数据源页面 D1 比对失败 | 页面有多个统计卡，脚本挑到了下拉数据源接口（`/api/manage/leads/customers` 140 条 vs 触达 Pipeline 3 条） | D1 判定为「页面数字命中任一接口 total」，并人工确认主口径 |
| `/geo-tools/knowledge-base` 文档总数 660 与 `geo_articles` 671 不符 | 该页读的是 `geo_knowledge_documents`（660），不是 `geo_articles`（671） | 先确认模型 `TableName()` 再核库 |
| `/system/material-library`、`/whatsapp/lead-group-selection` 报「筛选无效」 | 批量脚本用 `data-audit-id` 选中了 `el-select` 内部输入框，输入没进真正的搜索框 | 优先用 `input[placeholder="..."]` 精确定位，并回读 `value` 确认已写入 |
| 筛选后仍是 0 行、无空态 | 页面本来就无数据（`/asset-market` 积分接口 403 降级、`/customerImportJob/list`） | 先看 D1 初始态；0 起步的页面不能用于验证 D4 |

## 二·补充、设计内空态（不是缺陷，勿改）

| 页面 | 空态文案 | 结论 |
|---|---|---|
| `/scriptTemplate/ab-stats` | 「请先选择一个话术」 | 先选话术再出统计，正确 |
| `/customerService/aiSuggestion` | 「请输入会话 ID 后加载建议」 | 先输入再加载，正确 |
| `/geo-tools/content-creation` | 「尚未生成内容」 | 生成式页面初始态，正确 |
| `/customerEvent/list` 统计卡全 0 而列表 126 条 | 126 条 `occurred_at` 全在 2026-08-31，统计卡默认窗口是「上月1日–今日」 | 默认窗口设计，数据不在窗口内 |
| `/asset-market` 积分接口 403 | 平台集成未启用（`PLATFORM_ENABLED`），页面显示「积分余额：未知」 | 降级正确，`[~]` |
| `/followups/today` 三个接口 503 | `FF_LTC_ORDER_DRAFT_DB` 未设置 → 草稿/旅程运行时 off，跟进服务未装配 | 页面已明示「跟进服务未装配…非『没有跟进』」，`[~]` |

## 三、已验证通过（数据级）

| 页面 | D1 展示 | D2 库（软删过滤后） | D3 翻页 | D4 筛选 | 结论 |
|---|---|---|---|---|---|
| `/crm/list` | 140 | 185−45=**140** | 第2页 20 行 | `zzz_no_match` → 0 行 | 全通过 |
| `/messageHub/list` | 785 | 一致 | 第2页 20 行 | 关键词 → 0 行 | 全通过 |
| `/clue/list` | 27 | 一致 | 第2页 10 行 | → 0 行 | 全通过 |
| `/knowledge/management` | 43 | 一致 | 第2页 20 行 | → 0 行 | 全通过 |
| `/operationLog/list` | 54853 | 一致 | 第2页 20 行 | — | 通过 |
| `/securityAudit/list` | 71 | 一致 | 4 页 | 空关键词不误清空 | 通过 |
| `/oneid/list` | 142 | 一致 | 第2页 20 行 | → 0 行 | 全通过 |
| `/faq/list` | 13393 | 一致 | — | → 0 行 | 通过 |
| `/sms/list` | 43 | 一致 | — | → 0 行 | 通过 |
| `/badCase/list` | 264 | 一致 | 第2页 20 行 | — | 通过 |
| `/geo-tools/alerts` | 17799 | 一致 | 第2页 | — | 通过 |
| `/geo-tools/keyword-mining` | 610542 | 一致 | 第2页 | 输入框是「种子词」非筛选 | 通过 |
| `/geo-tools/crawler-stats` | 195 | 一致 | 第2页 77 行 | — | 通过 |
| `/geo-tools/audit-center` | 7 | 一致 | — | 按 URL 过滤 → 0 条 | 通过 |
| `/geo-tools/pusher-config`、`/site-config` | 各 1 | 一致 | — | — | 通过 |
| `/module-market/orders` | 33 | 一致 | 第2页 20 行 | — | 通过 |
| `/customer360/list` | 300 | 一致 | 第2页 20 行 | — | 通过 |
| `/customerEvent/list` | 126 | 一致 | 第2页 20 行 | 统计卡 0 系默认窗口外 | 通过 |
| `/geo-tools/knowledge-base` | 660 | `geo_knowledge_documents`=660 | — | — | 通过 |
| `/leads/scoped-list` | 140 | 一致 | — | — | 通过 |
| `/browser-automation/tasks` | 501 | 一致 | 第2页 | — | 通过 |
| `/sop-template/list` | 369 | 一致 | — | — | 通过 |
| `/confidence/panel` | 1020 | 一致 | — | — | 通过 |
| `/notifications` | 1247 | 一致 | 第2页 | — | 通过 |

## 三·补充、跨租户泄漏实测（本轮重大发现）

比对方法：接口 `total` vs `select count(*) ... where tenant_id=1` vs 全表 `count(*)`。
若「接口 total == 全表 count」而「!= 租户 1 count」，即为跨租户泄漏。

| 表 | 修复前接口 | 租户1 | 全表 | 修复后 | 根因 |
|---|---|---|---|---|---|
| `clues` | 27 | 26 | 27 | 26 | `applyClueQuery` 无租户谓词（租户18 混入 1 条） |
| `faq_entries` | 13393 | 13343 | 13393 | 13343 | `ListWithFilter` 无租户谓词 |
| `operation_logs` | 54906 | 54213 | 54906 | 54213 | `applyOperationLogFilters` 无租户谓词（泄漏 693 条） |
| `sop_agents` | 5 | 5 | 5 | 5 | `List` 无租户谓词（当前恰无他租户数据，仍属隐患） |

四者均补「双租户种子」库级回归测试（`sop_agent_keyword_test` / `clue_tenant_test` 新增用例 /
`faq_tenant_test` / `operation_log_filter_test`），断言只返回本租户行。

> 已排查确认**没有**越权的高风险表：`customers`(140/142)、`domain_pool`(25/28)、
> `bad_cases`(264/272)、`short_links`(176/176)、`sms_drafts`(19/19)、`email_jobs`(25/25)、
> `knowledge_documents`(43/43)、`customer_events`(126/126)。

### 三·补充续：第二轮全库扫描（77 张跨租户数据面，逐个对齐接口）

首轮只按「页面上能看到的列表」查了 8 张表。改为**先把库里所有带 `tenant_id` 且
「本租户行数 < 全表行数」的表全扫出来（77 张），再逐张找它的读接口实测**，
漏检率才降下来。以下全部为实测确认并已修复：

| 表 | 修复前接口 | 租户1 有效 | 泄漏量 | 根因 |
|---|---|---|---|---|
| `geo_keywords` | 610641 | 36137 | **574504** | `GetList` 无租户谓词 |
| `geo_crawler_visits` | 405491 | 77550 | **327941** | 六条读取路径全无租户谓词 |
| `geo_job_runs` | 7831 | 313 | 7518 | `List`/`Latest` 无谓词；`Create` 还不填租户 |
| `geo_seed_terms` | 6210 | 207 | 6003 | `ListActive` 无谓词 |
| `sales_champion_profile_snapshots` | — | 13323 | 44230 面 | `ListLatestProfileSnapshots` 无谓词 |
| `system_users` | 61 | 28 | 33 | `List` 用裸 Count/Find |
| `asset_bundles` | 45 | 13 | 32 | `List` 只按 `deleted_at` 过滤 |
| `module_orders` | 33 | 3 | 30 | `List` 无谓词 |
| `rag_eval_runs` | — | 216 | 857 | `ListRuns` 裸 `Order+Limit+Find` |
| `churn_warnings` | 290 | 288 | 2 | `GetAll`/`GetUnhandled` 只按 `is_handled` |
| `inbox_conversations` | 345 | 343 | 2 | `ListByQuery` 无谓词 |
| `message_hub` | 785 | 766 | 19 | `ListByHubQuery` 无谓词 |
| `customer_sessions` | 372 | 368 | 4 | `GetByMerchant`/`ForAgent` 无谓词（同文件 `customerListScope` 早就有） |
| `community_groups` | 26 | 22 | 4 | `GetGroups` 的 `applyFilter` 无谓词 |
| `intent_records` | 990 | 986 | 4 | `ListPaged` 无谓词 |
| `ai_agents` | 23 | 22 | 1 | `List`/`ListEnabled` 无谓词 |
| `feishu_accounts` 等 5 个账号表 | 18 | 16 | 2 | `GetAll` 都是裸 `Order+Find` |
| `session_tags` | 26 | 24 | 2 | `GetByMerchant` 裸 `Order+Find` |
| `quick_replies` | 25 | 22 | 3 | `GetByMerchant`（列表口）与 `GetCategories` 都无谓词 |
| `customer_rfm` | 148 | 146 | 2 | `ListBySegment` + `CountBySegment`（分段统计把别家算进高价值） |
| `feature_flags` | 6 | 4 | 2 | `List` 无谓词 |
| `clue_scores` | — | 315 | 4 | `ListByGrade` 的 Count/Find 两条链都无谓词 |
| `knowledge_search_logs` | — | 3445 | 6 | 六条读取路径全无谓词 |
| `agent_statuses` | 16 | 12 | 4 | `GetOnlineAgents` + `ListAllAgents` 无谓词 |
| `batch_operation_histories` | 9 | 5 | 4 | `ListHistories` Count/Find 都无谓词 |

**两个写入侧缺陷（补谓词后才暴露，不是新引入）**：

1. `DeliverBridgeOutboundMedia` 构造 `MessageHub` 时**从不设 `TenantID`**，靠 gorm
   `default:1` 兜底 → 租户 501 投递的两条图片消息落成租户 1 的行，
   `ListPendingOutbound` 按租户过滤后「期望 2 条 pending，实际 0」。
   原代码只对「ctx 无租户」做了反查，**有租户时反而没写到行上**。
2. `ModuleCatalogService.Sync` 的 `purchaseTenants` 用 `SystemScope` 跨租户取订单
   （函数注释写明的契约）。给 `moduleOrderRepo.List` 加租户谓词后，Sync 只看得见
   默认租户的订单 → 租户 2 的购买落到租户 1。改为 `IsSystemScope` 时不收窄。

**判定口径补充（避免把设计内行为误报为泄漏）**：

| 现象 | 真相 |
|---|---|
| `channels` 接口 20 > 租户1 13 | `IncludeGlobal` 会带全局渠道，设计内 |
| `notifications` 1247 > 租户1 1242 | `user_id=0` 的广播通知 + 本人通知，语义正确 |
| `human_tasks` 17 < 库 44 | 按 `status='pending'` 过滤 |
| `bad_cases` 264 < 租户1 267 | 有额外状态过滤，不可能是全表泄漏 |
| `ai-suggestions` 400 | 按 `session_id` 查询的子资源，不是全局列表 |
| `/agent-statuses` 返回 0 | 走 `GetOnlineAgents`（5 分钟内活跃），非全量坐席 |
| `/batch-operations` 是工具列表 | 历史记录在 `/batch-operations/list` |

**回归测试**：每张表都配「双租户种子 + 断言只见本租户」的库级用例，
集中在 `tenant_isolation_batch_test.go` / `batch2` / `batch3` / `batch4`
与 `crawler_visit_tenant_test.go` / `churn_warning_tenant_test.go` /
`batch_operation_tenant_test.go`。


## 四、写操作全链路实测（`/geo-tools/competitors`）

| 步骤 | 页面表现 | 网络 | 数据库 |
|---|---|---|---|
| 空表单提交 | 行内必填校验 | 无请求 | — |
| 新增 `UIT深度66969198` | toast「创建成功」，5→6 行 | `POST /api/geo/competitors` 200 | `geo_competitors` id=17 落库 ✅ |
| 编辑为 `UIT深度-已改` | 弹窗**回填**原 name/domain，toast「更新成功」 | `PUT /api/geo/competitors/17` 200 | name 已改、`updated_at` 更新 ✅ |
| 删除 | 确认框「确认删除竞品…」，toast「已删除」，6→5 行 | `DELETE /api/geo/competitors/17` 200 | `deleted_at` 置位（软删），有效数回到 5 ✅ |

三处写操作全部真实落库；测试记录已物理清理。

## 五、功能开关写库实测（`/system/feature-flags`）

| 步骤 | 结果 |
|---|---|
| 点击开关（不点确认） | 弹「停用功能开关」确认框，**不发请求**（正确：二次确认） |
| 点「确定」 | `POST /api/feature-flags/13/disable` 200，toast「已停用」 |
| 核对库 | `feature_flags.deep_test_flag.enabled` 由 `t` → `f`，`updated_at` 更新 ✅ |
| 恢复 | 再次切换启用，库回到 `t` ✅ |
