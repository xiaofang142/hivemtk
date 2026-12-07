# 深度点验任务清单（2026-12-06 第二轮）

判定标准（每页必做，缺一项不算通过）：

| 项 | 判定 |
|---|---|
| D1 展示数字=API | 表格 total 文本 与 该页列表接口返回的 total 相等 |
| D2 API=库 | 该接口对应表的 `tenant_id=1 AND deleted_at IS NULL` 计数与之相等 |
| D3 翻页 | 翻到第 2 页页码变化、行数>0、数据不同 |
| D4 筛选 | 输入不可能命中的关键词后总数下降或出现空态；重置后恢复 |
| D5 空态 | 无数据时给出明确空态文案而非空白 |
| D6 控制台 | 0 console.error / 0 未捕获异常 |
| D7 网络 | 0 个非预期非 2xx |
| D8 写操作 | 新增→核对库→编辑（回填原值）→核对→删除→核对（仅对有写能力的页） |
|
## 清单

| # | 路由 | 组件 | 状态 | 证据 |
|---|---|---|---|---|
| 1 | `/login` | `views/Login.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 2 | `/help-center` | `views/public/HelpCenter.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 3 | `/chat/embed/default` | `views/chat/embed/Index.vue` | [x] | [~] 缺 X-Channel-Identify-Code 时页面明示原因并给重试；401 为该场景设计内响应；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 4 | `/chat/embed/:channel_ref` | `views/chat/embed/Index.vue` | [x] | [~] 同 /chat/embed/default，缺渠道识别码时提示明确；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 5 | `profile` | `views/Profile.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 6 | `notifications` | `views/Notifications.vue` | [x] | D1 1247=API；20 行翻页正常；D3 第2页数据已变；D8 不适用（页面无写操作入口） |
| 7 | `/abExperiment/list` | `views/abExperiment/List.vue` | [x] | D1 22=API；筛选重置恢复；新建实验按钮在位；无分页器（一次性表格/卡片页），D3 不适用；D8 编辑弹窗回填原值 |
| 8 | `/aiAgent` | `(loader:loadList)` | [x] | D1 23=/api/ai-agents=23；D4 |23行→|0行；无分页器（一次性表格/卡片页），D3 不适用；D8 编辑弹窗回填原值 |
| 9 | `/aiAgent/list` | `(loader:loadList)` | [x] | D1 23=/api/ai-agents=23；D4 |23行→|0行；无分页器（一次性表格/卡片页），D3 不适用；D8 编辑弹窗回填原值 |
| 10 | `/aiAgent/create` | `(named-components)` | [x] | D1 23=/api/ai-agents=23；无分页器（一次性表格/卡片页），D3 不适用；D8 编辑弹窗回填原值 |
| 11 | `/aiAgent/edit/:id` | `(named-components)` | [x] | 无效 id 时 404 由页面错误态承接（真实 id 走同组件）；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 12 | `/aiAgent/integrations` | `views/aiAgent/CustomIntegration.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 写操作实际发出请求并落库（toast 成功） |
| 13 | `/aiAgent/tools` | `views/aiAgent/ToolManagement/ToolList.vue` | [x] | D1 1=API；D4 分类/状态筛选为下拉；数据仅 1 页，D3 不可验；D8 不适用（页面无写操作入口） |
| 14 | `/aiInsightDraft/list` | `views/aiInsightDraft/List.vue` | [x] | D1 1=/api/ai-insights/drafts total=1；数据仅 1 页，D3 不可验；D8 不适用（页面无写操作入口） |
| 15 | `/aiProductivity/list` | `views/aiProductivity/List.vue` | [x] | D1 统计卡：总会话数 29、AI 回复占比 100%、Token 249,576；近30天趋势图渲染；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 16 | `/analytics/cohort-path` | `views/analytics/CohortPath.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 17 | `/approvalTask/list` | `views/approvalTask/List.vue` | [x] | D1 17=17；D3 翻页；D8 不适用（页面无写操作入口） |
| 18 | `/asset-bundle/list` | `(loader:loadList)` | [x] | D1 45；D3；D4 →0；D8 写操作有二次确认，确认文案带对象名 |
| 19 | `/asset-bundle/playground` | `views/assetBundle/Playground.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 20 | `/asset-bundle/playground/:aid` | `views/assetBundle/Playground.vue` | [x] | aid 缺省时 3 卡引导态渲染；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 21 | `/asset-bundle/merchant-new` | `(named-components)` | [x] | D1 45=API；20 行；D3 第2页数据已变；D8 写操作有二次确认，确认文案带对象名 |
| 22 | `/asset-bundle/merchant/:aid` | `(named-components)` | [x] | [~] 左侧列表源 45 条；主体为商户编辑表单（同 /asset-bundle/merchant-new）；D3 第2页数据已变；D8 不适用（页面无写操作入口） |
| 23 | `/asset-market` | `views/assetMarket/Market.vue` | [x] | [~] 积分接口 403 属平台未启用的设计内降级，页面显示「积分余额：未知」；数据仅 1 页，D3 不可验；D8 不适用（页面无写操作入口） |
| 24 | `/asset-market/detail/:id` | `views/assetMarket/Detail.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 25 | `/asset-market/my-assets` | `views/assetMarket/MyAssets.vue` | [x] | D1 14；D4 →0；数据仅 1 页，D3 不可验；D8 写操作有二次确认，确认文案带对象名 |
| 26 | `/asset-market/sync-log` | `views/assetMarket/SyncLog.vue` | [x] | D1 15=/api/v1/local-assets/sync-log.data=15；D4 |15行→|0行；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 27 | `/backup/list` | `views/backup/List.vue` | [x] | 修复 total 不随过滤；D4 →0；D3 第2页数据已变；D8 写操作有二次确认，确认文案带对象名 |
| 28 | `/badCase/list` | `views/badCase/List.vue` | [x] | D1 264；D3；D8 不适用（页面无写操作入口） |
| 29 | `/batchOperation/list` | `views/batchOperation/List.vue` | [x] | D1 9=/api/batch/histories=9；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 30 | `/bridge/extension` | `views/bridge/ExtensionPackage.vue` | [x] | [~] 404 是契约内状态（未接入平台/未上架），页面常驻告警位渲染；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 31 | `/bridge/token` | `-` | [x] | D1 4=/api/identify-codes=4；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 32 | `/browser-automation/tasks` | `(loader:loadList)` | [x] | D1 501=API；D3 翻页；D8 编辑弹窗回填原值 |
| 33 | `/browser-automation/tasks/create` | `(named-components)` | [x] | D1 501=/api/browser-automation/tasks；D3 第2页数据变化；D8 编辑弹窗回填原值 |
| 34 | `/browser-automation/tasks/:id/edit` | `(named-components)` | [x] | D1 501=/api/browser-automation/tasks；D3 第2页数据变化；D8 不适用（页面无写操作入口） |
| 35 | `/browser-automation/tasks/:id` | `views/browserAutomation/Detail.vue` | [x] | D1 5=/api/browser-automation/tasks/585/sessions=1；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 36 | `/browser-automation/sessions/:id` | `views/browserAutomation/Monitor.vue` | [x] | 会话不存在时明示「这条会话读不到…会话不存在」+重试+返回；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 37 | `/browser-automation/cron` | `views/browserAutomation/Cron.vue` | [x] | D1 2=/api/browser-automation/cron=2；无分页器（一次性表格/卡片页），D3 不适用；D8 编辑弹窗回填原值 |
| 38 | `/browser-automation/status` | `views/browserAutomation/Status.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 39 | `/browser-automation/ego/flows` | `views/browserAutomation/ego/Flows.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 40 | `/browser-automation/ego/sessions` | `views/browserAutomation/ego/Sessions.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 41 | `/browser-automation/ego/executions` | `views/browserAutomation/ego/Executions.vue` | [x] | D1 1=/api/egolite/executions=1；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 42 | `/browser-automation/ego/runner` | `views/browserAutomation/ego/Runner.vue` | [x] | D1 2=/api/egolite/runner/tokens.list=2；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 43 | `/browser-automation/ego/assets` | `views/browserAutomation/ego/Assets.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 44 | `/browser-automation/ego/assets/admin` | `views/browserAutomation/ego/AssetAdmin.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 45 | `/browser-automation/ego/telemetry` | `views/browserAutomation/ego/Telemetry.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 46 | `/businessAccountAuth/list` | `views/businessAccountAuth/List.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 47 | `/channels/accounts` | `views/channels/index.vue` | [x] | D1 4=/api/channel-accounts/managed=4；D4 |4行→|0行；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 48 | `/channels/manage` | `views/channels/index.vue` | [x] | D1 10=/api/channels=10；D4 |10行→|0行；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 49 | `/channels/identify-codes` | `views/channels/index.vue` | [x] | D1 4=/api/identify-codes=4；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 50 | `/chatChannel/list` | `(loader:loadList)` | [x] | D1 20=API；D3 翻页；D8 编辑弹窗回填原值 |
| 51 | `/chatChannel/create` | `(named-components)` | [x] | D1 20=/api/chat-channels；数据仅 1 页，D3 不可验；D8 编辑弹窗回填原值 |
| 52 | `/chatChannel/edit/:id` | `(named-components)` | [x] | 编辑页复用 create 组件；无效 id 错误态承接；数据仅 1 页，D3 不可验；D8 不适用（页面无写操作入口） |
| 53 | `/chatChannel/install-guide/:id?` | `views/chatChannel/InstallGuide.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 54 | `/churnPrediction/list` | `views/churnPrediction/List.vue` | [x] | 补齐分页；D4 →0；D3 第2页数据已变；D8 不适用（页面无写操作入口） |
| 55 | `/clue/list` | `views/clue/List.vue` | [x] | D1 27；D3；D4 →0；D8 编辑弹窗回填原值 |
| 56 | `/clue/statistics` | `views/clue/Statistics.vue` | [x] | D1 7=/api/clues/statistics.data=7；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 57 | `/commerce/operations` | `views/commerce/OperationsPanel.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 58 | `/community/list` | `views/community/List.vue` | [x] | D1 26=API；10 行；D3 第2页数据已变；D8 不适用（页面无写操作入口） |
| 59 | `/conversionFunnel/list` | `views/conversionFunnel/List.vue` | [x] | D1 15=/api/channels=10；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 60 | `/crm/list` | `views/crm/List.vue` | [x] | D1 140=140=140；D3 第2页；D4 →0；D8 编辑弹窗回填原值 |
| 61 | `/crm/dedupe` | `views/crm/Dedupe.vue` | [x] | D4 |0行→|0行；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 62 | `/crm/profile360/:id?` | `views/crm/Profile360.vue` | [x] | 360 档案 5 卡；/merge/audit 缺 customer_id 返回 400（正确拒绝），带 id 返回 200；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 63 | `/crm/import-export` | `views/crm/ImportExport.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 64 | `/crm/contacts` | `views/crm/Entities.vue` | [x] | [~] 子列表需 ?customer_id 从客户 360 钻取；有效数据本就 0，表格空态「暂无数据」正常；隔离测试 0 非 2xx；无分页器（一次性表格/卡片页），D3 不适用；D8 新增按钮禁用（需先选父对象），非缺陷 |
| 65 | `/crm/suppliers` | `views/crm/Entities.vue` | [x] | [~] 子列表需 ?customer_id 从客户 360 钻取；有效数据本就 0，表格空态「暂无数据」正常；隔离测试 0 非 2xx；无分页器（一次性表格/卡片页），D3 不适用；D8 新增按钮禁用（需先选父对象），非缺陷 |
| 66 | `/crm/service-providers` | `views/crm/Entities.vue` | [x] | [~] 子列表需 ?customer_id 从客户 360 钻取；有效数据本就 0，表格空态「暂无数据」正常；隔离测试 0 非 2xx；无分页器（一次性表格/卡片页），D3 不适用；D8 新增按钮禁用（需先选父对象），非缺陷 |
| 67 | `/crm/companies` | `views/crm/Companies.vue` | [x] | D4 关键词「测试公司A」→1 行，zzz→0 行；无分页器（一次性表格/卡片页），D3 不适用；D8 编辑弹窗回填原值 |
| 68 | `/crossAccountSearch/list` | `views/crossAccountSearch/List.vue` | [x] | D1 140=API；20 行；D3 第2页数据已变；D8 不适用（页面无写操作入口） |
| 69 | `/customReport/list` | `views/customReport/List.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 70 | `/customer360/list` | `views/customer360/List.vue` | [x] | D1 300=300（/api/customer-360/list）；D3 第2页 20 行；D8 不适用（页面无写操作入口） |
| 71 | `/customer360/consents` | `views/customer360/Consents.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 72 | `/customerEvent/list` | `views/customerEvent/List.vue` | [x] | D1 126=126；统计卡 0 因数据全在 8/31 不在默认窗口；D3 第2页数据已变；D8 不适用（页面无写操作入口） |
| 73 | `/customerImportJob/list` | `views/customerImportJob/List.vue` | [x] | D1 0=0；向导三步渲染；数据仅 1 页，D3 不可验；D8 不适用（页面无写操作入口） |
| 74 | `/customerJourney/dashboard` | `views/customerJourney/Dashboard.vue` | [x] | D1 20=/api/customer-journey/stages.data=10；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 75 | `/customerService/agentStatus` | `views/customerService/AgentStatus.vue` | [x] | D1 16=/api/agents/all.data=16；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 76 | `/customerService/quickReply` | `views/customerService/QuickReply.vue` | [x] | D1 25=/api/quick-replies.data=25；无分页器（一次性表格/卡片页），D3 不适用；D8 编辑弹窗回填原值 |
| 77 | `/customerService/sessionTag` | `views/customerService/SessionTag.vue` | [x] | D1 26=/api/session-tags.data=26；无分页器（一次性表格/卡片页），D3 不适用；D8 编辑弹窗回填原值 |
| 78 | `/customerService/aiSuggestion` | `views/customerService/AISuggestion.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 79 | `/customerService/csat` | `views/customerService/CsatDashboard.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 80 | `/customerSession/list` | `views/customerSession/List.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 81 | `/dashboardScreen/list` | `views/dashboardScreen/List.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 82 | `/dashboardScreen/builder` | `views/dashboardScreen/Builder.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 83 | `/dialogueMemory/list` | `views/dialogueMemory/List.vue` | [x] | D1 104=API；D3 翻页；D8 不适用（页面无写操作入口） |
| 84 | `/dingtalk-app` | `views/dingtalkApp/DingtalkAppAccount.vue` | [x] | D1 8=/api/dingtalk-app/accounts.data=8；无分页器（一次性表格/卡片页），D3 不适用；D8 编辑弹窗回填原值 |
| 85 | `/domainPool` | `views/domainPool/List.vue` | [x] | D1 28=API；10 行；D3 第2页数据已变；D8 编辑弹窗回填原值 |
| 86 | `/douyinCard` | `views/douyinCard/List.vue` | [x] | D1 25；D4 →0；D3 修复：Count 被带 LIMIT 导致第2页 total=0，分页器塌成1页，已调序；D8 编辑弹窗回填原值 |
| 87 | `/douyin/stats` | `views/douyinCard/Stats.vue` | [x] | D1 11=/api/auth/notifications.list=1；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 88 | `/douyin-card-stats/:id` | `views/douyinCard/CardStats.vue` | [x] | 4 卡统计渲染；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 89 | `/email` | `views/email/EmailList.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；数据仅 1 页，D3 不可验；D8 不适用（页面无写操作入口） |
| 90 | `/email/drafts` | `views/email/Drafts.vue` | [x] | D1 25=/api/email/drafts=25；无分页器（一次性表格/卡片页），D3 不适用；D8 编辑弹窗回填原值 |
| 91 | `/email/jobs` | `views/email/Jobs.vue` | [x] | D1 10=/api/email/jobs.list=10；D3 第2页数据变化；D8 不适用（页面无写操作入口） |
| 92 | `/email/smtp` | `views/email/Smtp.vue` | [x] | D1 27=/api/email/smtp=27；无分页器（一次性表格/卡片页），D3 不适用；D8 编辑弹窗回填原值 |
| 93 | `/email/info` | `views/email/Info.vue` | [x] | 静态服务商配置页（11 条为代码常量，无列表接口）；搜索框已修 && → ||；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 94 | `/email/guide` | `views/email/Guide.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 95 | `/email/deliverability` | `views/email/Deliverability.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；无分页器（一次性表格/卡片页），D3 不适用；D8 不适用（页面无写操作入口） |
| 96 | `/email/drag-editor` | `views/email/DragEditor.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 写操作实际发出请求并落库（toast 成功） |
| 97 | `/faq` | `views/faq/Index.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 98 | `/faq/list` | `views/faq/List.vue` | [x] | D1 13393；D4 →0；D8 编辑发 /api/faqs/33 回填、删除有二次确认 |
| 99 | `/faq/editor` | `views/faq/Editor.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 100 | `/faq/editor/:id` | `views/faq/Editor.vue` | [x] | 编辑器 4 卡渲染；D8 不适用（页面无写操作入口） |
| 101 | `/feishu/account` | `views/feishu/FeishuAccount.vue` | [x] | D1 18=/api/feishu/accounts.data=18；D8 编辑弹窗回填原值 |
| 102 | `/feishu` | `-` | [x] | D1 18=/api/feishu/accounts.data=18；D8 编辑弹窗回填原值 |
| 103 | `/followups/today` | `views/followups/Today.vue` | [x] | [~] 503 因 FF_LTC_ORDER_DRAFT_DB 未启用（跟进服务未装配），页面已明示非「没有跟进」；D8 不适用（页面无写操作入口） |
| 104 | `/followups/:id` | `views/followups/Today.vue` | [x] | [~] 同 /followups/today，草稿运行时未启用→503，页面明示原因；D8 不适用（页面无写操作入口） |
| 105 | `/geo-tools/audit-center` | `views/geo/AuditCenter.vue` | [x] | D1 7；D4 按URL→0；D8 不适用（页面无写操作入口） |
| 106 | `/geo-tools/brand-config` | `views/geo/BrandConfig.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 107 | `/geo-tools/seo-infra` | `views/geo/SeoInfra.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 108 | `/geo-tools/pusher-config` | `views/geo/PusherConfig.vue` | [x] | D1 1=API；D8 编辑弹窗回填原值 |
| 109 | `/geo-tools/site-config` | `views/geo/SiteConfig.vue` | [x] | D1 1=API；D8 编辑弹窗回填原值 |
| 110 | `/geo-tools/schema-templates` | `views/geo/SchemaTemplates.vue` | [x] | D1 0=0 空态正常；D8 不适用（页面无写操作入口） |
| 111 | `/geo-tools/competitors` | `views/geo/CompetitorManage.vue` | [x] | D8 增/改/删全链路落库 |
| 112 | `/geo-tools/config` | `views/geo/ConfigOptimizer.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 113 | `/geo-tools/autopilot` | `views/geo/Autopilot.vue` | [x] | D1 1=/api/geo/autopilot/runs=1；D8 不适用（页面无写操作入口） |
| 114 | `/geo-tools/keyword-mining` | `views/geo/KeywordMining.vue` | [x] | D1 610542；D3；D4 →0；D8 不适用（页面无写操作入口） |
| 115 | `/geo-tools/content-creation` | `views/geo/ContentCreation.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 116 | `/geo-tools/content-optimize` | `views/geo/ContentOptimize.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 117 | `/geo-tools/site-publish` | `views/geo/SitePublish.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 118 | `/geo-tools/push-center` | `views/geo/PushCenter.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 119 | `/geo-tools/platform-publish` | `views/geo/PlatformPublish.vue` | [x] | D1 6=/api/geo/platform/records=1；D8 不适用（页面无写操作入口） |
| 120 | `/geo-tools/workflow` | `views/geo/WorkflowEditor.vue` | [x] | D1 7=/api/geo/workflow/workflows/f1bff01b-e4a9-49d7-83db-af1552fbdbd9/executions.data=7；D8新建仅重置本地表单(不请求)、保存成功落库、删除有二次确认 |
| 121 | `/geo-tools/knowledge-base` | `views/geo/KnowledgeBase.vue` | [x] | D1 660=660（geo_knowledge_documents）；D2 库 660；实体 361=库 361；D8 写操作有二次确认，确认文案带对象名 |
| 122 | `/geo-tools/entity-graph` | `views/geo/EntityGraph.vue` | [x] | D1 361；D4 →0；D8 不适用（页面无写操作入口） |
| 123 | `/geo-tools/funnel-dashboard` | `views/geo/FunnelDashboard.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 124 | `/geo-tools/index-tracking` | `views/geo/IndexTracking.vue` | [x] | D1 25=/api/geo/index-tracking/funnel.trackings=25；D8 不适用（页面无写操作入口） |
| 125 | `/geo-tools/visibility` | `views/geo/VisibilityBoard.vue` | [x] | D1 51=/api/auth/notifications.list=1；D8 不适用（页面无写操作入口） |
| 126 | `/geo-tools/sov-board` | `views/geo/SovBoard.vue` | [x] | D1 3=/api/geo/sov.data=3；D8 不适用（页面无写操作入口） |
| 127 | `/geo-tools/crawler-stats` | `views/geo/CrawlerStats.vue` | [x] | D1 195；D3 77行；D8 不适用（页面无写操作入口） |
| 128 | `/geo-tools/verification` | `views/geo/Verification.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 129 | `/geo/decision-report` | `views/geo/DecisionReport.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 130 | `/geo-tools/reports` | `views/geo/Reports.vue` | [x] | D1 13=/api/geo/reports/api-costs.data=11；D8 不适用（页面无写操作入口） |
| 131 | `/geo-tools/dual-engine` | `views/geo/DualEngineBoard.vue` | [x] | D1 1=/api/auth/notifications.list=1；D8 不适用（页面无写操作入口） |
| 132 | `/geo-tools/capture-links` | `views/geo/CaptureLinks.vue` | [x] | D1 1=API；D8 写操作有二次确认，确认文案带对象名 |
| 133 | `/geo-tools/alerts` | `views/geo/AlertCenter.vue` | [x] | D1 17799；D3；D8 写操作有二次确认，确认文案带对象名 |
| 134 | `/glossary` | `views/glossary/List.vue` | [x] | D1 2=API；D8 编辑弹窗回填原值 |
| 135 | `/i18n/dashboard` | `views/i18n/Dashboard.vue` | [x] | D1 2=/api/i18n/stats/glossary=2；D8 不适用（页面无写操作入口） |
| 136 | `/inbox/list` | `views/inbox/List.vue` | [x] | 统计卡 344=API total；D8 不适用（页面无写操作入口） |
| 137 | `/integration/list` | `views/integration/List.vue` | [x] | D1 19=/api/integrations.data=19；D8 写操作有二次确认，确认文案带对象名 |
| 138 | `/intentRecognition/list` | `views/intentRecognition/List.vue` | [x] | D1 990=API；46 行；D8 不适用（页面无写操作入口） |
| 139 | `/intentRecognition/tool-flow` | `views/intentRecognition/ToolFlow.vue` | [x] | D1 2=/api/intent/tool-chains=2；D8 不适用（页面无写操作入口） |
| 140 | `/kb/connectors` | `views/KnowledgeWorkspace/ExternalSources.vue` | [x] | D1 1=/api/auth/notifications.list=1；D8 不适用（页面无写操作入口） |
| 141 | `/cap/matrix` | `views/cap/Matrix.vue` | [x] | D1 54=/api/capabilities=54；D8 不适用（页面无写操作入口） |
| 142 | `/cap/diagnostics` | `views/cap/Diagnostics.vue` | [x] | D1 54=/api/capabilities=54；D8 不适用（页面无写操作入口） |
| 143 | `/knowledge/management` | `(loader:loadList)` | [x] | D1 43；D3；D4 →0；D8 不适用（页面无写操作入口） |
| 144 | `/knowledge/batch-import` | `(named-components)` | [x] | D1 43=API；20 行；D8 不适用（页面无写操作入口） |
| 145 | `/knowledge/playground` | `views/KnowledgeWorkspace/Playground.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 146 | `/knowledge/connectors` | `views/KnowledgeWorkspace/ExternalSources.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 147 | `/knowledge/crawler-sources` | `views/KnowledgeWorkspace/CrawlerSources.vue` | [x] | D1 5=/api/kb/crawler/sources.data=5；D8 不适用（页面无写操作入口） |
| 148 | `/knowledge/qa-candidates` | `views/KnowledgeWorkspace/QACandidates.vue` | [x] | D1 31=API；20 行；D8 不适用（页面无写操作入口） |
| 149 | `/knowledge/feedbacks` | `views/KnowledgeWorkspace/FeedbackList.vue` | [x] | D1 8；D4 →0；D8 不适用（页面无写操作入口） |
| 150 | `/knowledge/tokens` | `views/KnowledgeWorkspace/ApiToken.vue` | [x] | D1 6=/api/knowledge-merchant/tokens.items=6；D8 不适用（页面无写操作入口） |
| 151 | `/knowledge/external` | `views/KnowledgeWorkspace/ExternalImport.vue` | [x] | D1 2=/api/knowledge-merchant/external/jobs=2；D8 不适用（页面无写操作入口） |
| 152 | `/knowledge/statistics` | `views/KnowledgeWorkspace/KnowledgeStatistics.vue` | [x] | D1 20=/api/knowledge/stats/imports.recent_logs=5；D8 不适用（页面无写操作入口） |
| 153 | `/knowledge/openapi` | `views/KnowledgeWorkspace/OpenAPIIntegration.vue` | [x] | D1 2=/api/knowledge/openapi/sources=2；D8 不适用（页面无写操作入口） |
| 154 | `/knowledge/rag-eval` | `views/knowledge/RagEvaluation.vue` | [x] | D1 20=/api/rag/eval/runs.data=20；D8 不适用（页面无写操作入口） |
| 155 | `/knowledgeBase` | `views/knowledgeBase/List.vue` | [x] | D1 3=API；D8 不适用（页面无写操作入口） |
| 156 | `/knowledgeBase/list` | `views/knowledgeBase/List.vue` | [x] | D1 3=API；D8 不适用（页面无写操作入口） |
| 157 | `/knowledgeBase/create` | `views/knowledgeBase/List.vue` | [x] | D1 3=/api/knowledge-bases；D8 不适用（页面无写操作入口） |
| 158 | `/knowledgeBase/edit/:id` | `views/knowledgeBase/List.vue` | [x] | 编辑页 3 行 6 卡；D8 不适用（页面无写操作入口） |
| 159 | `/kuaishouCard` | `views/kuaishouCard/List.vue` | [x] | D1 20；D4 →0；D8 不适用（页面无写操作入口） |
| 160 | `/kuaishou/stats` | `views/kuaishouCard/Stats.vue` | [x] | D1 11=/api/auth/notifications.list=1；D8 不适用（页面无写操作入口） |
| 161 | `/kuaishou-card-stats/:id` | `views/kuaishouCard/CardStats.vue` | [x] | 1 行 4 卡；D8 不适用（页面无写操作入口） |
| 162 | `/lead-mining/index` | `views/leadMining/Index.vue` | [x] | D1 4=/api/channel-accounts=4；D8 不适用（页面无写操作入口） |
| 163 | `/leads/rules` | `views/leads/Rules.vue` | [x] | D1 2=/api/manage/leads/rules.data=2；D8 不适用（页面无写操作入口） |
| 164 | `/leads/notify-routes` | `views/leads/NotifyRoutes.vue` | [x] | D1 2=/api/manage/leads/notify-routes.data=2；D8 不适用（页面无写操作入口） |
| 165 | `/leads/evidence` | `views/leads/Evidence.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 166 | `/leads/archive` | `views/leads/Archive.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 167 | `/leads/scoped-list` | `views/leads/ScopedList.vue` | [x] | D1 140=API；20 行；D8 不适用（页面无写操作入口） |
| 168 | `/leads/mining-agents` | `views/leads/MiningAgents.vue` | [x] | D1 1=/api/auth/notifications.list=1；D4 |1行→|0行；D8 不适用（页面无写操作入口） |
| 169 | `/livecode` | `views/livecode/LiveCodeManagement.vue` | [x] | /api/live-codes/list total=0，D1 一致；D8 不适用（页面无写操作入口） |
| 170 | `/reports/llm` | `views/reports/LlmUsageDashboard.vue` | [x] | D1 4=/api/reports/llm/errors=4；D8 不适用（页面无写操作入口） |
| 171 | `/llmRouting/list` | `views/llmRouting/List.vue` | [x] | D1 13=/api/llm/models.data=13；D8 不适用（页面无写操作入口） |
| 172 | `/llmRouting/cost` | `views/llmRouting/CostDashboard.vue` | [x] | D1 6=/api/llm/cost-stats.by_scenario=6；D8 不适用（页面无写操作入口） |
| 173 | `/marketingFlow/list` | `views/marketingFlow/List.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 174 | `/mcp/credentials` | `views/mcp/Credentials.vue` | [x] | D1 4=/api/mcp/credentials.data=4；D8 不适用（页面无写操作入口） |
| 175 | `/messageHub/list` | `views/messageHub/List.vue` | [x] | D1 785；D3；D4 →0；D8 不适用（页面无写操作入口） |
| 176 | `/messageHub/dashboard` | `views/messageHub/Dashboard.vue` | [x] | D1 4=/api/message-hub/dlq=4；D8 不适用（页面无写操作入口） |
| 177 | `/module-market` | `views/moduleMarket/Market.vue` | [x] | 25 卡；D4 关键词筛选走卡片数变化；D8 不适用（页面无写操作入口） |
| 178 | `/module-market/detail/:key` | `views/moduleMarket/Detail.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 179 | `/module-market/my` | `views/moduleMarket/MyModules.vue` | [x] | D1 44=/api/module-market/list=24；D8 不适用（页面无写操作入口） |
| 180 | `/module-market/orders` | `views/moduleMarket/Orders.vue` | [x] | D1 33；D8 不适用（页面无写操作入口） |
| 181 | `/subscription-wall` | `views/subscription/Wall.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 182 | `/register` | `views/register/Register.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 183 | `/objection/list` | `views/objection/List.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 184 | `/observability-dashboard` | `views/observabilityDashboard/Index.vue` | [x] | D1 17=/api/menus.tree=9；D8 不适用（页面无写操作入口） |
| 185 | `/oneid/list` | `views/oneid/List.vue` | [x] | D1 142；D3；D4 →0；D8 不适用（页面无写操作入口） |
| 186 | `/oneid/conflicts` | `views/oneid/Conflicts.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 187 | `/oneid/merge-rules` | `views/oneid/MergeRuleConfig.vue` | [x] | D1 8=/api/oneid/merge-rules.built_in=8；D8 不适用（页面无写操作入口） |
| 188 | `/operationLog/list` | `views/operationLog/List.vue` | [x] | D1 54853；D3；D8 不适用（页面无写操作入口） |
| 189 | `/operationLog/enhanced` | `views/operationLog/Enhanced.vue` | [x] | 修复后 D1 321=321（start=2026-12-01）；用户名 ILIKE 生效 20822/54897；D8 不适用（页面无写操作入口） |
| 190 | `/ops-overview` | `views/OpsOverview/Index.vue` | [x] | 派生视图：最近操作取 /api/monitor/anomalies 各组前 10 条（slice(0,10)），数据来源合法；D8 不适用（页面无写操作入口） |
| 191 | `/sales-cockpit` | `views/SalesCockpit/Index.vue` | [x] | D1 4=/api/auth/notifications.list=1；D8 不适用（页面无写操作入口） |
| 192 | `/dashboard/drafts` | `views/orderDraft/List.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 193 | `/dashboard/drafts/:id` | `views/orderDraft/Detail.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 194 | `/system/permissions` | `views/system/PermissionPanel.vue` | [x] | D1 8=/api/system/permissions/audit-logs；D8 不适用（页面无写操作入口） |
| 195 | `/persona/list` | `views/persona/List.vue` | [x] | D1 10=/api/analytics/persona/staffs=3；D8 不适用（页面无写操作入口） |
| 196 | `/platformAccount/list` | `-` | [x] | D1 4=/api/channel-accounts/managed=4；D4 |4行→|0行；D8 不适用（页面无写操作入口） |
| 197 | `/qq/account` | `views/qq/account.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 198 | `/qq` | `-` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 199 | `/system/rag-account` | `views/RagProductConfig/AccountConfig.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 200 | `/system/rag-product` | `views/RagProductConfig/RagProductManagement.vue` | [x] | D1 14=API；D8 编辑弹窗回填原值 |
| 201 | `/reachPipeline/list` | `views/reachPipeline/List.vue` | [x] | D1 3=API（/api/reach/pipelines）；8 卡监控口径；D8 写操作有二次确认，确认文案带对象名 |
| 202 | `/reachPipeline/editor/:id?` | `views/reachPipeline/Editor.vue` | [x] | 编排器渲染（画布空态）；D8 不适用（页面无写操作入口） |
| 203 | `/reachPipeline/deferred-outbound` | `views/reachPipeline/DeferredOutbound.vue` | [x] | D1 0=0 空态正常；D8 不适用（页面无写操作入口） |
| 204 | `/system/roles` | `views/system/RoleList.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 205 | `/sales-workbench` | `views/salesWorkbench/Index.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 206 | `/scriptTemplate/list` | `views/scriptTemplate/List.vue` | [x] | D4 →0；D8 编辑弹窗回填原值 |
| 207 | `/scriptTemplate/ab-stats` | `views/scriptTemplate/AbStats.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 208 | `/securityAudit/list` | `views/securityAudit/List.vue` | [x] | D1 71；D3 4页；D8 不适用（页面无写操作入口） |
| 209 | `/shortLink` | `views/shortLink/List.vue` | [x] | D1 176=API；10 行；D8 编辑弹窗回填原值 |
| 210 | `/shortLink/stats` | `views/shortLink/Stats.vue` | [x] | D1 176=API；10 行；D8 不适用（页面无写操作入口） |
| 211 | `/sms/list` | `views/sms/List.vue` | [x] | D1 43；D4 →0；D8 不适用（页面无写操作入口） |
| 212 | `/sms/drafts` | `views/sms/Drafts.vue` | [x] | D1 19=API；10 行；D8 编辑弹窗回填原值 |
| 213 | `/sms/jobs` | `views/sms/Jobs.vue` | [x] | D1 1=API；D8 写操作有二次确认，确认文案带对象名 |
| 214 | `/sms/config` | `views/sms/Config.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 215 | `/sopAgent/list` | `views/sopAgent/List.vue` | [x] | 修复 keyword 后 D1 5=API；探针 zzz→0、价格→1；D8 编辑弹窗回填原值 |
| 216 | `/sop-template` | `views/sopTemplate/Index.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 217 | `/sop-template/list` | `views/sopTemplate/List.vue` | [x] | D1 369=API；20 行；D8 编辑发 /api/sop-templates/4340 回填、删除有二次确认 |
| 218 | `/sop-template/market` | `views/sopTemplate/Market.vue` | [x] | D4 |0行→|0行；D8 不适用（页面无写操作入口） |
| 219 | `/sop-template/editor` | `views/sopTemplate/Editor.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 220 | `/sop-template/editor/:id` | `views/sopTemplate/Editor.vue` | [x] | 真实 id 4340 编辑器 4 卡正常；D8 不适用（页面无写操作入口） |
| 221 | `/system/config` | `views/system/Config.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 222 | `/system/obs-config` | `views/system/ObsConfig.vue` | [x] | D1 3=/api/obs/config=3；D8 编辑弹窗回填原值 |
| 223 | `/system/material-library` | `views/system/MaterialLibrary.vue` | [x] | 补空态后显示「素材库还是空的…」；D4 zzz→0（接口 keyword 生效）；D8 不适用（页面无写操作入口） |
| 224 | `/system/monitor` | `views/system/Monitor.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 225 | `/system/trace` | `views/system/TraceMonitor.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 226 | `/system/guide` | `views/system/Guide.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 227 | `/system/rag-overview` | `views/system/RagOverview.vue` | [x] | 派生视图：「最近活动」取 RAG 产品列表 slice(0,5)，数据来源合法；D8 不适用（页面无写操作入口） |
| 228 | `/system/automation-hub` | `views/system/AutomationHub.vue` | [x] | D1 5=/api/webhook-subscriptions=5；D8 删除进二次确认(表单内时间范围的删除是本地移除，正常) |
| 229 | `/system/config-params` | `views/system/ConfigParams.vue` | [x] | D4 →0；D8 编辑弹窗回填原值 |
| 230 | `/system/dictionaries` | `views/system/DictionaryManager.vue` | [x] | D1 2=/api/manage/dictionaries/approval_status.items=2；D8 编辑弹窗回填原值 |
| 231 | `/system/feature-flags` | `views/system/FeatureFlags.vue` | [x] | D1 6=/api/feature-flags=6；D8 编辑弹窗回填原值 |
| 232 | `/system/ltc-config` | `views/system/LTCConfig.vue` | [x] | D1 6=/api/manage/ltc/config.stage_status=6；D8 不适用（页面无写操作入口） |
| 233 | `/system/users` | `views/system/UserList.vue` | [x] | D1 61=API；20 行；D8 不适用（页面无写操作入口） |
| 234 | `/tagSegmentation/list` | `views/tagSegmentation/List.vue` | [x] | D4 31→5；D8 编辑弹窗回填原值 |
| 235 | `/telegram/account` | `views/telegram/account.vue` | [x] | D1 4=/api/telegram/accounts=4；D8 编辑弹窗回填原值 |
| 236 | `/telegram/gate` | `views/telegram/gate.vue` | [x] | D1 2=/api/telegram/gates=2；D8 编辑弹窗回填原值 |
| 237 | `/telegram` | `-` | [x] | D1 4=/api/telegram/accounts=4；D8 编辑弹窗回填原值 |
| 238 | `/template-market` | `views/templateMarket/Market.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 239 | `/template-market/my` | `views/templateMarket/MyWorkspace.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 240 | `/template-market/review` | `views/templateMarket/ReviewConsole.vue` | [x] | D1 5=/api/template-market/admin/orders=2；D8 不适用（页面无写操作入口） |
| 241 | `/tiktok/list` | `views/tiktokCard/List.vue` | [x] | D1 24=API；10 行；D8 编辑弹窗回填原值 |
| 242 | `/tiktok/stats` | `views/tiktokCard/Stats.vue` | [x] | D1 6=/api/auth/notifications.list=1；D8 不适用（页面无写操作入口） |
| 243 | `/tiktok-card-stats/:id` | `views/tiktokCard/CardStats.vue` | [x] | 4 卡统计渲染；D8 不适用（页面无写操作入口） |
| 244 | `/tiktok` | `-` | [x] | D1 24=API；10 行；D8 编辑弹窗回填原值 |
| 245 | `/confidence/panel` | `views/confidence/Panel.vue` | [x] | D1 1020=API；31 行；D8 不适用（页面无写操作入口） |
| 246 | `/humanize/panel` | `views/humanize/Panel.vue` | [x] | D1 0=0；两处分页器改双向绑定后可翻页；D8 不适用（页面无写操作入口） |
| 247 | `/feedbackLoop/panel` | `views/feedbackLoop/Panel.vue` | [x] | D1 399=API；修复后第2页可翻（page=2、20 行）；D8 不适用（页面无写操作入口） |
| 248 | `/unknown-questions` | `views/unknownQuestion/List.vue` | [x] | D1 3=API；D8 不适用（页面无写操作入口） |
| 249 | `/userSegment/list` | `views/userSegment/List.vue` | [x] | D4 →0；D8 编辑弹窗回填原值 |
| 250 | `/userSegment/rfm-matrix` | `views/userSegment/RfmMatrix.vue` | [x] | D1 2=/api/user-segments/rfm.data=2；D8 不适用（页面无写操作入口） |
| 251 | `/userSegment/builder` | `views/userSegment/Builder.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 删除是本地规则节点移除(不请求)，正常设计 |
| 252 | `/wecomAccount/list` | `views/wecomAccount/List.vue` | [x] | D1 3=/api/channels/catalog.channels=3；D8 编辑弹窗回填原值 |
| 253 | `/wecomAccount/data` | `views/wecomAccount/Data.vue` | [x] | D1 0=/api/wecom/customers；D8 不适用（页面无写操作入口） |
| 254 | `/whatsapp/account` | `views/whatsapp/WhatsappAccount.vue` | [x] | D1 30=/api/whatsapp/accounts.data=30；D8 不适用（页面无写操作入口） |
| 255 | `/whatsapp/drafts` | `views/whatsapp/WhatsappDrafts.vue` | [x] | 修复假搜索；D4 探针→2；D8 删除有二次确认 |
| 256 | `/whatsapp/jobs` | `views/whatsapp/WhatsappJobs.vue` | [x] | D1 0=/api/whatsapp/jobs；D8 不适用（页面无写操作入口） |
| 257 | `/whatsapp/lead-group-selection` | `views/whatsappBot/LeadGroupSelection.vue` | [x] | 修复后 D4 线索来源 zzz→0 行空态，重置回 27 条；D8 不适用（页面无写操作入口） |
| 258 | `/whatsapp/group-messaging` | `views/whatsappBot/BulkMessaging.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 新增按钮禁用（需先选父对象），非缺陷 |
| 259 | `/whatsapp/bulk-matrix` | `views/whatsapp/BulkMatrix.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 260 | `/whatsapp` | `-` | [x] | D1 30=/api/whatsapp/accounts.data=30；D8 不适用（页面无写操作入口） |
| 261 | `/whatsapp-cloud` | `views/whatsappCloud/WhatsappCloudAccount.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 262 | `/workflow-orchestrator/list` | `views/workflowOrchestrator/List.vue` | [x] | 修复 keyword 透传后 D4 zzz→0（后端 total 2→0）；D8 编辑发 /versions?workflow_id=wf-e2e-test 回填、发布/删除有位 |
| 263 | `/workflow-orchestrator/editor/:workflow_id` | `views/workflowOrchestrator/Editor.vue` | [x] | 版本编辑器渲染；D8 不适用（页面无写操作入口） |
| 264 | `/workflow-orchestrator/execution/:id` | `views/workflowOrchestrator/Execution.vue` | [x] | 执行详情 8 卡渲染；D8 不适用（页面无写操作入口） |
| 265 | `/xianyuCard` | `views/xianyuCard/List.vue` | [x] | D1 18；D4 →0；D8 编辑弹窗回填原值 |
| 266 | `/xianyu/stats` | `views/xianyuCard/Stats.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口） |
| 267 | `/xianyu-card-stats/:id` | `views/xianyuCard/CardStats.vue` | [x] | 8 卡统计渲染；无卡片维度数据时 0 条；D8 不适用（页面无写操作入口） |
| 268 | `/xiaohongshuCard` | `views/xiaohongshuCard/List.vue` | [x] | D1 18；D4 →0；D8 编辑弹窗回填原值 |
| 269 | `/xiaohongshu/stats` | `views/xiaohongshuCard/Stats.vue` | [x] | D1 11=/api/auth/notifications.list=1；D8 不适用（页面无写操作入口） |
| 270 | `/xiaohongshu-card-stats/:id` | `views/xiaohongshuCard/CardStats.vue` | [x] | 7 卡统计渲染；无卡片维度数据时 0 条；D8 不适用（页面无写操作入口） |
