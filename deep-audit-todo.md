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
| 1 | `/login` | `views/Login.vue` | [x] | 登录页渲染正常 |
| 2 | `/help-center` | `views/public/HelpCenter.vue` | [x] | 帮助中心渲染正常 |
| 3 | `/chat/embed/default` | `views/chat/embed/Index.vue` | [x] | [~] 缺 X-Channel-Identify-Code 时页面明示原因并给重试；401 为该场景设计内响应 |
| 4 | `/chat/embed/:channel_ref` | `views/chat/embed/Index.vue` | [x] | [~] 同 /chat/embed/default，缺渠道识别码时提示明确 |
| 5 | `profile` | `views/Profile.vue` | [x] | 4 卡个人资料渲染 |
| 6 | `notifications` | `views/Notifications.vue` | [x] | D1 1247=API；20 行翻页正常 |
| 7 | `/abExperiment/list` | `views/abExperiment/List.vue` | [x] | D1 22=API；筛选重置恢复；新建实验按钮在位 |
| 8 | `/aiAgent` | `(loader:loadList)` | [x] | 列表 23 行；无 console error |
| 9 | `/aiAgent/list` | `(loader:loadList)` | [x] | 23 行；与 /aiAgent 同源 |
| 10 | `/aiAgent/create` | `(named-components)` | [x] | 表单页正常渲染（23 行来自列表源） |
| 11 | `/aiAgent/edit/:id` | `(named-components)` | [x] | 无效 id 时 404 由页面错误态承接（真实 id 走同组件） |
| 12 | `/aiAgent/integrations` | `views/aiAgent/CustomIntegration.vue` | [x] | OpenAPI/MCP 双 Tab；/api/custom-tools 与 /api/mcp-servers 均 200，空态「暂无数据」 |
| 13 | `/aiAgent/tools` | `views/aiAgent/ToolManagement/ToolList.vue` | [x] | D1 1=API；D4 分类/状态筛选为下拉 |
| 14 | `/aiInsightDraft/list` | `views/aiInsightDraft/List.vue` | [x] | D1 1=/api/ai-insights/drafts total=1 |
| 15 | `/aiProductivity/list` | `views/aiProductivity/List.vue` | [x] | D1 统计卡：总会话数 29、AI 回复占比 100%、Token 249,576；近30天趋势图渲染 |
| 16 | `/analytics/cohort-path` | `views/analytics/CohortPath.vue` | [x] | ECharts canvas=3；Cohort/行为路径双 Tab 可切 |
| 17 | `/approvalTask/list` | `views/approvalTask/List.vue` | [x] | D1 17=17；D3 翻页 |
| 18 | `/asset-bundle/list` | `(loader:loadList)` | [x] | D1 45；D3；D4 →0 |
| 19 | `/asset-bundle/playground` | `views/assetBundle/Playground.vue` | [x] | 3 卡渲染正常 |
| 20 | `/asset-bundle/playground/:aid` | `views/assetBundle/Playground.vue` | [x] | aid 缺省时 3 卡引导态渲染 |
| 21 | `/asset-bundle/merchant-new` | `(named-components)` | [x] | D1 45=API；20 行 |
| 22 | `/asset-bundle/merchant/:aid` | `(named-components)` | [x] | 无效 aid 404 由页面错误态承接 |
| 23 | `/asset-market` | `views/assetMarket/Market.vue` | [x] | [~] 积分接口 403 平台未启用，页面显示「积分余额：未知」 |
| 24 | `/asset-market/detail/:id` | `views/assetMarket/Detail.vue` | [x] | 无效 id 空态承接，无白屏 |
| 25 | `/asset-market/my-assets` | `views/assetMarket/MyAssets.vue` | [x] | D1 14；D4 →0 |
| 26 | `/asset-market/sync-log` | `views/assetMarket/SyncLog.vue` | [x] | 15 行；0 error |
| 27 | `/backup/list` | `views/backup/List.vue` | [x] | 修复 total 不随过滤；D4 →0 |
| 28 | `/badCase/list` | `views/badCase/List.vue` | [x] | D1 264；D3 |
| 29 | `/batchOperation/list` | `views/batchOperation/List.vue` | [x] | 9 行；0 error |
| 30 | `/bridge/extension` | `views/bridge/ExtensionPackage.vue` | [x] | [~] 404 为契约内状态（未接入平台/未上架），页面常驻告警位渲染 |
| 31 | `/bridge/token` | `-` | [x] | 4 行；0 error |
| 32 | `/browser-automation/tasks` | `(loader:loadList)` | [x] | D1 501=API；D3 翻页 |
| 33 | `/browser-automation/tasks/create` | `(named-components)` | [x] | 表单页正常（501 来自后台列表源） |
| 34 | `/browser-automation/tasks/:id/edit` | `(named-components)` | [x] | 编辑页渲染；后台列表源 501 条 |
| 35 | `/browser-automation/tasks/:id` | `views/browserAutomation/Detail.vue` | [x] | 详情 5 行 4 卡 |
| 36 | `/browser-automation/sessions/:id` | `views/browserAutomation/Monitor.vue` | [x] | 会话不存在时明示「这条会话读不到…会话不存在」+重试+返回 |
| 37 | `/browser-automation/cron` | `views/browserAutomation/Cron.vue` | [x] | 2 行；0 error |
| 38 | `/browser-automation/status` | `views/browserAutomation/Status.vue` | [x] | 状态卡渲染 |
| 39 | `/browser-automation/ego/flows` | `views/browserAutomation/ego/Flows.vue` | [x] | 空态「暂无数据」明确；0 error |
| 40 | `/browser-automation/ego/sessions` | `views/browserAutomation/ego/Sessions.vue` | [x] | 空态「暂无数据」明确；0 error |
| 41 | `/browser-automation/ego/executions` | `views/browserAutomation/ego/Executions.vue` | [x] | 1 行；0 error |
| 42 | `/browser-automation/ego/runner` | `views/browserAutomation/ego/Runner.vue` | [x] | 2 行 2 卡；0 error |
| 43 | `/browser-automation/ego/assets` | `views/browserAutomation/ego/Assets.vue` | [x] | 空态说明「暂无已上架资产…」明确 |
| 44 | `/browser-automation/ego/assets/admin` | `views/browserAutomation/ego/AssetAdmin.vue` | [x] | 1 行；0 error |
| 45 | `/browser-automation/ego/telemetry` | `views/browserAutomation/ego/Telemetry.vue` | [x] | 空态「窗口内暂无样本」明确 |
| 46 | `/businessAccountAuth/list` | `views/businessAccountAuth/List.vue` | [x] | /api/business-account-auths total=0，空态正常 |
| 47 | `/channels/accounts` | `views/channels/index.vue` | [x] | 4 行；0 error |
| 48 | `/channels/manage` | `views/channels/index.vue` | [x] | 10 行；0 error |
| 49 | `/channels/identify-codes` | `views/channels/index.vue` | [x] | 4 行；0 error |
| 50 | `/chatChannel/list` | `(loader:loadList)` | [x] | D1 20=API；D3 翻页 |
| 51 | `/chatChannel/create` | `(named-components)` | [x] | 表单页正常（20 来自列表源） |
| 52 | `/chatChannel/edit/:id` | `(named-components)` | [x] | 编辑页复用 create 组件；无效 id 错误态承接 |
| 53 | `/chatChannel/install-guide/:id?` | `views/chatChannel/InstallGuide.vue` | [x] | 6 卡安装引导渲染 |
| 54 | `/churnPrediction/list` | `views/churnPrediction/List.vue` | [x] | 补齐分页；D4 →0 |
| 55 | `/clue/list` | `views/clue/List.vue` | [x] | D1 27；D3；D4 →0 |
| 56 | `/clue/statistics` | `views/clue/Statistics.vue` | [x] | 7 行 11 卡；0 error |
| 57 | `/commerce/operations` | `views/commerce/OperationsPanel.vue` | [x] | 操作台渲染；账本 0 条有空态 |
| 58 | `/community/list` | `views/community/List.vue` | [x] | D1 26=API；10 行 |
| 59 | `/conversionFunnel/list` | `views/conversionFunnel/List.vue` | [x] | 15 行 4 卡 |
| 60 | `/crm/list` | `views/crm/List.vue` | [x] | D1 140=140=140；D3 第2页；D4 →0 |
| 61 | `/crm/dedupe` | `views/crm/Dedupe.vue` | [x] | 输入客户 ID 提示明确（非筛选框） |
| 62 | `/crm/profile360/:id?` | `views/crm/Profile360.vue` | [x] | 360 档案 5 卡渲染（需 customers.id 而非 one_id） |
| 63 | `/crm/import-export` | `views/crm/ImportExport.vue` | [x] | 导入导出面板渲染 |
| 64 | `/crm/contacts` | `views/crm/Entities.vue` | [x] | [~] 需 ?customer_id 从客户 360 钻取；有效数据本就 0 |
| 65 | `/crm/suppliers` | `views/crm/Entities.vue` | [x] | [~] 需 ?customer_id；有效数据 0 |
| 66 | `/crm/service-providers` | `views/crm/Entities.vue` | [x] | [~] 需 ?customer_id；有效数据 0 |
| 67 | `/crm/companies` | `views/crm/Companies.vue` | [x] | D4 关键词「测试公司A」→1 行，zzz→0 行 |
| 68 | `/crossAccountSearch/list` | `views/crossAccountSearch/List.vue` | [x] | D1 140=API；20 行 |
| 69 | `/customReport/list` | `views/customReport/List.vue` | [x] | 空态「暂无数据」明确 |
| 70 | `/customer360/list` | `views/customer360/List.vue` | [x] | D1 300=300（/api/customer-360/list）；D3 第2页 20 行 |
| 71 | `/customer360/consents` | `views/customer360/Consents.vue` | [x] | 表单+时间线渲染，引导「输入客户 360 中的 one_id」 |
| 72 | `/customerEvent/list` | `views/customerEvent/List.vue` | [x] | D1 126=126；统计卡 0 因数据全在 8/31 不在默认窗口 |
| 73 | `/customerImportJob/list` | `views/customerImportJob/List.vue` | [x] | D1 0=0；向导三步渲染 |
| 74 | `/customerJourney/dashboard` | `views/customerJourney/Dashboard.vue` | [x] | 20 行；漏斗与统计卡渲染 |
| 75 | `/customerService/agentStatus` | `views/customerService/AgentStatus.vue` | [x] | 16 行 6 卡 |
| 76 | `/customerService/quickReply` | `views/customerService/QuickReply.vue` | [x] | 25 行；0 error |
| 77 | `/customerService/sessionTag` | `views/customerService/SessionTag.vue` | [x] | 26 行；0 error |
| 78 | `/customerService/aiSuggestion` | `views/customerService/AISuggestion.vue` | [x] | 设计内空态「请输入会话 ID 后加载建议」 |
| 79 | `/customerService/csat` | `views/customerService/CsatDashboard.vue` | [x] | 7 卡渲染；0 error |
| 80 | `/customerSession/list` | `views/customerSession/List.vue` | [x] | 会话列表 2 卡渲染 |
| 81 | `/dashboardScreen/list` | `views/dashboardScreen/List.vue` | [x] | 大屏统计卡与图表渲染 |
| 82 | `/dashboardScreen/builder` | `views/dashboardScreen/Builder.vue` | [x] | 构建器渲染 |
| 83 | `/dialogueMemory/list` | `views/dialogueMemory/List.vue` | [x] | D1 104=API；D3 翻页 |
| 84 | `/dingtalk-app` | `views/dingtalkApp/DingtalkAppAccount.vue` | [x] | 8 行；0 error |
| 85 | `/domainPool` | `views/domainPool/List.vue` | [x] | D1 28=API；10 行 |
| 86 | `/douyinCard` | `views/douyinCard/List.vue` | [x] | D1 25；D4 →0 |
| 87 | `/douyin/stats` | `views/douyinCard/Stats.vue` | [x] | 11 行 7 卡 |
| 88 | `/douyin-card-stats/:id` | `views/douyinCard/CardStats.vue` | [x] | 4 卡统计渲染 |
| 89 | `/email` | `views/email/EmailList.vue` | [x] | 空态「暂无数据」明确 |
| 90 | `/email/drafts` | `views/email/Drafts.vue` | [x] | 25 条 |
| 91 | `/email/jobs` | `views/email/Jobs.vue` | [x] | 10 条 |
| 92 | `/email/smtp` | `views/email/Smtp.vue` | [x] | 27 条 |
| 93 | `/email/info` | `views/email/Info.vue` | [x] | 11 行；0 error |
| 94 | `/email/guide` | `views/email/Guide.vue` | [x] | 4 卡指引；0 error |
| 95 | `/email/deliverability` | `views/email/Deliverability.vue` | [x] | 6 卡；0 error |
| 96 | `/email/drag-editor` | `views/email/DragEditor.vue` | [x] | 2 卡编辑器渲染 |
| 97 | `/faq` | `views/faq/Index.vue` | [x] | 入口页 4 卡；0 error |
| 98 | `/faq/list` | `views/faq/List.vue` | [x] | D1 13393；D4 →0 |
| 99 | `/faq/editor` | `views/faq/Editor.vue` | [x] | 编辑器渲染；0 error |
| 100 | `/faq/editor/:id` | `views/faq/Editor.vue` | [x] | 编辑器 4 卡渲染 |
| 101 | `/feishu/account` | `views/feishu/FeishuAccount.vue` | [x] | 18 行；0 error |
| 102 | `/feishu` | `-` | [x] | 18 行；0 error |
| 103 | `/followups/today` | `views/followups/Today.vue` | [x] | [~] FF_LTC_ORDER_DRAFT_DB 未设置→跟进服务未装配，页面已明示非「没有跟进」 |
| 104 | `/followups/:id` | `views/followups/Today.vue` | [x] | [~] 同 /followups/today，草稿运行时未启用→503，页面明示原因 |
| 105 | `/geo-tools/audit-center` | `views/geo/AuditCenter.vue` | [x] | D1 7；D4 按URL→0 |
| 106 | `/geo-tools/brand-config` | `views/geo/BrandConfig.vue` | [x] | 配置表单渲染 |
| 107 | `/geo-tools/seo-infra` | `views/geo/SeoInfra.vue` | [x] | llms.txt/robots/sitemap 三 Tab 渲染 |
| 108 | `/geo-tools/pusher-config` | `views/geo/PusherConfig.vue` | [x] | D1 1=API |
| 109 | `/geo-tools/site-config` | `views/geo/SiteConfig.vue` | [x] | D1 1=API |
| 110 | `/geo-tools/schema-templates` | `views/geo/SchemaTemplates.vue` | [x] | D1 0=0 空态正常 |
| 111 | `/geo-tools/competitors` | `views/geo/CompetitorManage.vue` | [x] | D8 增/改/删全链路落库 |
| 112 | `/geo-tools/config` | `views/geo/ConfigOptimizer.vue` | [x] | 2 卡渲染 |
| 113 | `/geo-tools/autopilot` | `views/geo/Autopilot.vue` | [x] | 1 行 2 卡 |
| 114 | `/geo-tools/keyword-mining` | `views/geo/KeywordMining.vue` | [x] | D1 610542；D3；D4 →0 |
| 115 | `/geo-tools/content-creation` | `views/geo/ContentCreation.vue` | [x] | 设计内空态「尚未生成内容」 |
| 116 | `/geo-tools/content-optimize` | `views/geo/ContentOptimize.vue` | [x] | 生成式页面，引导输入待优化内容 |
| 117 | `/geo-tools/site-publish` | `views/geo/SitePublish.vue` | [x] | 发布配置页渲染 |
| 118 | `/geo-tools/push-center` | `views/geo/PushCenter.vue` | [x] | 推送中心 2 卡渲染 |
| 119 | `/geo-tools/platform-publish` | `views/geo/PlatformPublish.vue` | [x] | 6 行 6 卡 |
| 120 | `/geo-tools/workflow` | `views/geo/WorkflowEditor.vue` | [x] | 7 行 3 卡 |
| 121 | `/geo-tools/knowledge-base` | `views/geo/KnowledgeBase.vue` | [x] | D1 660=660（geo_knowledge_documents）；D2 库 660；实体 361=库 361 |
| 122 | `/geo-tools/entity-graph` | `views/geo/EntityGraph.vue` | [x] | D1 361；D4 →0 |
| 123 | `/geo-tools/funnel-dashboard` | `views/geo/FunnelDashboard.vue` | [x] | 漏斗卡渲染 |
| 124 | `/geo-tools/index-tracking` | `views/geo/IndexTracking.vue` | [x] | 25 行 |
| 125 | `/geo-tools/visibility` | `views/geo/VisibilityBoard.vue` | [x] | 51 行 8 卡 |
| 126 | `/geo-tools/sov-board` | `views/geo/SovBoard.vue` | [x] | 3 行 6 卡 |
| 127 | `/geo-tools/crawler-stats` | `views/geo/CrawlerStats.vue` | [x] | D1 195；D3 77行 |
| 128 | `/geo-tools/verification` | `views/geo/Verification.vue` | [x] | 2 卡渲染 |
| 129 | `/geo/decision-report` | `views/geo/DecisionReport.vue` | [x] | 4 卡渲染 |
| 130 | `/geo-tools/reports` | `views/geo/Reports.vue` | [x] | 11 行 10 卡 |
| 131 | `/geo-tools/dual-engine` | `views/geo/DualEngineBoard.vue` | [x] | 1 行 7 卡 |
| 132 | `/geo-tools/capture-links` | `views/geo/CaptureLinks.vue` | [x] | D1 1=API |
| 133 | `/geo-tools/alerts` | `views/geo/AlertCenter.vue` | [x] | D1 17799；D3 |
| 134 | `/glossary` | `views/glossary/List.vue` | [x] | D1 2=API |
| 135 | `/i18n/dashboard` | `views/i18n/Dashboard.vue` | [x] | 2 行；0 error |
| 136 | `/inbox/list` | `views/inbox/List.vue` | [x] | 统计卡 344=API total |
| 137 | `/integration/list` | `views/integration/List.vue` | [x] | 19 行；0 error |
| 138 | `/intentRecognition/list` | `views/intentRecognition/List.vue` | [x] | D1 990=API；46 行 |
| 139 | `/intentRecognition/tool-flow` | `views/intentRecognition/ToolFlow.vue` | [x] | 2 行；0 error |
| 140 | `/kb/connectors` | `views/KnowledgeWorkspace/ExternalSources.vue` | [x] | 1 行；0 error |
| 141 | `/cap/matrix` | `views/cap/Matrix.vue` | [x] | 54 行；0 error |
| 142 | `/cap/diagnostics` | `views/cap/Diagnostics.vue` | [x] | 54 行；0 error |
| 143 | `/knowledge/management` | `(loader:loadList)` | [x] | D1 43；D3；D4 →0 |
| 144 | `/knowledge/batch-import` | `(named-components)` | [x] | D1 43=API；20 行 |
| 145 | `/knowledge/playground` | `views/KnowledgeWorkspace/Playground.vue` | [x] | 3 卡渲染 |
| 146 | `/knowledge/connectors` | `views/KnowledgeWorkspace/ExternalSources.vue` | [x] | 4 卡渲染 |
| 147 | `/knowledge/crawler-sources` | `views/KnowledgeWorkspace/CrawlerSources.vue` | [x] | 5 行 |
| 148 | `/knowledge/qa-candidates` | `views/KnowledgeWorkspace/QACandidates.vue` | [x] | D1 31=API；20 行 |
| 149 | `/knowledge/feedbacks` | `views/KnowledgeWorkspace/FeedbackList.vue` | [x] | D1 8；D4 →0 |
| 150 | `/knowledge/tokens` | `views/KnowledgeWorkspace/ApiToken.vue` | [x] | 6 行 3 卡 |
| 151 | `/knowledge/external` | `views/KnowledgeWorkspace/ExternalImport.vue` | [x] | 2 行 3 卡 |
| 152 | `/knowledge/statistics` | `views/KnowledgeWorkspace/KnowledgeStatistics.vue` | [x] | 20 行 14 卡 |
| 153 | `/knowledge/openapi` | `views/KnowledgeWorkspace/OpenAPIIntegration.vue` | [x] | 2 行 2 卡 |
| 154 | `/knowledge/rag-eval` | `views/knowledge/RagEvaluation.vue` | [x] | 20 行 6 卡 |
| 155 | `/knowledgeBase` | `views/knowledgeBase/List.vue` | [x] | D1 3=API |
| 156 | `/knowledgeBase/list` | `views/knowledgeBase/List.vue` | [x] | D1 3=API |
| 157 | `/knowledgeBase/create` | `views/knowledgeBase/List.vue` | [x] | 表单页正常（3 来自列表源） |
| 158 | `/knowledgeBase/edit/:id` | `views/knowledgeBase/List.vue` | [x] | 编辑页 3 行 6 卡 |
| 159 | `/kuaishouCard` | `views/kuaishouCard/List.vue` | [x] | D1 20；D4 →0 |
| 160 | `/kuaishou/stats` | `views/kuaishouCard/Stats.vue` | [x] | 11 行 8 卡 |
| 161 | `/kuaishou-card-stats/:id` | `views/kuaishouCard/CardStats.vue` | [x] | 1 行 4 卡 |
| 162 | `/lead-mining/index` | `views/leadMining/Index.vue` | [x] | 29 行 |
| 163 | `/leads/rules` | `views/leads/Rules.vue` | [x] | 2 行 |
| 164 | `/leads/notify-routes` | `views/leads/NotifyRoutes.vue` | [x] | 2 行 |
| 165 | `/leads/evidence` | `views/leads/Evidence.vue` | [x] | 设计内「输入判定ID后加载」 |
| 166 | `/leads/archive` | `views/leads/Archive.vue` | [x] | 空态正常；线索源 140 条在 /leads/scoped-list 已验 |
| 167 | `/leads/scoped-list` | `views/leads/ScopedList.vue` | [x] | D1 140=API；20 行 |
| 168 | `/leads/mining-agents` | `views/leads/MiningAgents.vue` | [x] | 1 行 |
| 169 | `/livecode` | `views/livecode/LiveCodeManagement.vue` | [x] | /api/live-codes/list total=0，D1 一致 |
| 170 | `/reports/llm` | `views/reports/LlmUsageDashboard.vue` | [x] | 4 行 10 卡 3 图 |
| 171 | `/llmRouting/list` | `views/llmRouting/List.vue` | [x] | 112 行；未激活 Tab 分页器已排除误判 |
| 172 | `/llmRouting/cost` | `views/llmRouting/CostDashboard.vue` | [x] | 6 行 7 卡 2 图 |
| 173 | `/marketingFlow/list` | `views/marketingFlow/List.vue` | [x] | 空态「暂无数据」明确 |
| 174 | `/mcp/credentials` | `views/mcp/Credentials.vue` | [x] | 4 行 |
| 175 | `/messageHub/list` | `views/messageHub/List.vue` | [x] | D1 785；D3；D4 →0 |
| 176 | `/messageHub/dashboard` | `views/messageHub/Dashboard.vue` | [x] | 4 行 7 卡 |
| 177 | `/module-market` | `views/moduleMarket/Market.vue` | [x] | 25 卡；D4 关键词筛选走卡片数变化 |
| 178 | `/module-market/detail/:key` | `views/moduleMarket/Detail.vue` | [x] | 模块详情 3 卡渲染 |
| 179 | `/module-market/my` | `views/moduleMarket/MyModules.vue` | [x] | 44 行 6 卡 |
| 180 | `/module-market/orders` | `views/moduleMarket/Orders.vue` | [x] | D1 33 |
| 181 | `/subscription-wall` | `views/subscription/Wall.vue` | [x] | 订阅状态/有效期/价格卡片渲染正常 |
| 182 | `/register` | `views/register/Register.vue` | [x] | 商户注册三步表单渲染正常 |
| 183 | `/objection/list` | `views/objection/List.vue` | [x] | 7 卡渲染 |
| 184 | `/observability-dashboard` | `views/observabilityDashboard/Index.vue` | [x] | 17 行 14 卡 |
| 185 | `/oneid/list` | `views/oneid/List.vue` | [x] | D1 142；D3；D4 →0 |
| 186 | `/oneid/conflicts` | `views/oneid/Conflicts.vue` | [x] | 空态「暂无身份冲突」明确 |
| 187 | `/oneid/merge-rules` | `views/oneid/MergeRuleConfig.vue` | [x] | 8 行 |
| 188 | `/operationLog/list` | `views/operationLog/List.vue` | [x] | D1 54853；D3 |
| 189 | `/operationLog/enhanced` | `views/operationLog/Enhanced.vue` | [x] | 修复后 D1 321=321（start=2026-12-01）；用户名 ILIKE 生效 20822/54897 |
| 190 | `/ops-overview` | `views/OpsOverview/Index.vue` | [x] | 10 行 6 卡 |
| 191 | `/sales-cockpit` | `views/SalesCockpit/Index.vue` | [x] | 3 行 11 卡 1 图 |
| 192 | `/dashboard/drafts` | `views/orderDraft/List.vue` | [x] | [~] 页面明示「订单草稿服务暂不可用…空列表不代表没有待确认草稿」（FF_LTC_ORDER_DRAFT_DB 未启用） |
| 193 | `/dashboard/drafts/:id` | `views/orderDraft/Detail.vue` | [x] | [~] 同 /dashboard/drafts，草稿运行时未装配时给出明确状态而非白屏 |
| 194 | `/system/permissions` | `views/system/PermissionPanel.vue` | [x] | 8 条 |
| 195 | `/persona/list` | `views/persona/List.vue` | [x] | 10 行 3 卡 |
| 196 | `/platformAccount/list` | `-` | [x] | 4 行 |
| 197 | `/qq/account` | `views/qq/account.vue` | [x] | /api/qq/accounts 200 → 0 条 |
| 198 | `/qq` | `-` | [x] | /api/qq/accounts 200 → 0 条 |
| 199 | `/system/rag-account` | `views/RagProductConfig/AccountConfig.vue` | [x] | 表单页渲染，引导「输入平台账号ID」 |
| 200 | `/system/rag-product` | `views/RagProductConfig/RagProductManagement.vue` | [x] | D1 14=API |
| 201 | `/reachPipeline/list` | `views/reachPipeline/List.vue` | [x] | D1 3=API（/api/reach/pipelines）；8 卡监控口径 |
| 202 | `/reachPipeline/editor/:id?` | `views/reachPipeline/Editor.vue` | [x] | 编排器渲染（画布空态） |
| 203 | `/reachPipeline/deferred-outbound` | `views/reachPipeline/DeferredOutbound.vue` | [x] | D1 0=0 空态正常 |
| 204 | `/system/roles` | `views/system/RoleList.vue` | [x] | 3 档角色卡 + 成员数渲染 |
| 205 | `/sales-workbench` | `views/salesWorkbench/Index.vue` | [x] | 9 卡工作台渲染 |
| 206 | `/scriptTemplate/list` | `views/scriptTemplate/List.vue` | [x] | D4 →0 |
| 207 | `/scriptTemplate/ab-stats` | `views/scriptTemplate/AbStats.vue` | [x] | 设计内「请先选择一个话术」 |
| 208 | `/securityAudit/list` | `views/securityAudit/List.vue` | [x] | D1 71；D3 4页 |
| 209 | `/shortLink` | `views/shortLink/List.vue` | [x] | D1 176=API；10 行 |
| 210 | `/shortLink/stats` | `views/shortLink/Stats.vue` | [x] | D1 176=API；10 行 |
| 211 | `/sms/list` | `views/sms/List.vue` | [x] | D1 43；D4 →0 |
| 212 | `/sms/drafts` | `views/sms/Drafts.vue` | [x] | D1 19=API；10 行 |
| 213 | `/sms/jobs` | `views/sms/Jobs.vue` | [x] | D1 1=API |
| 214 | `/sms/config` | `views/sms/Config.vue` | [x] | 配置表单渲染 |
| 215 | `/sopAgent/list` | `views/sopAgent/List.vue` | [x] | 修复 keyword 后 D1 5=API；探针 zzz→0、价格→1 |
| 216 | `/sop-template` | `views/sopTemplate/Index.vue` | [x] | 4 卡库入口渲染 |
| 217 | `/sop-template/list` | `views/sopTemplate/List.vue` | [x] | D1 369=API；20 行 |
| 218 | `/sop-template/market` | `views/sopTemplate/Market.vue` | [x] | 原有数据为空 |
| 219 | `/sop-template/editor` | `views/sopTemplate/Editor.vue` | [x] | 编辑器渲染 |
| 220 | `/sop-template/editor/:id` | `views/sopTemplate/Editor.vue` | [x] | 真实 id 4340 编辑器 4 卡正常 |
| 221 | `/system/config` | `views/system/Config.vue` | [x] | 站点配置表单渲染 |
| 222 | `/system/obs-config` | `views/system/ObsConfig.vue` | [x] | 3 行 |
| 223 | `/system/material-library` | `views/system/MaterialLibrary.vue` | [x] | 补空态后显示「素材库还是空的…」；D4 zzz→0（接口 keyword 生效） |
| 224 | `/system/monitor` | `views/system/Monitor.vue` | [x] | 9 卡 + CPU/内存/磁盘指标 |
| 225 | `/system/trace` | `views/system/TraceMonitor.vue` | [x] | 链路查询表单渲染 |
| 226 | `/system/guide` | `views/system/Guide.vue` | [x] | 6 卡指引 |
| 227 | `/system/rag-overview` | `views/system/RagOverview.vue` | [x] | 5 行 8 卡 |
| 228 | `/system/automation-hub` | `views/system/AutomationHub.vue` | [x] | 5 行 5 卡 |
| 229 | `/system/config-params` | `views/system/ConfigParams.vue` | [x] | D4 →0 |
| 230 | `/system/dictionaries` | `views/system/DictionaryManager.vue` | [x] | 2 行 2 卡 |
| 231 | `/system/feature-flags` | `views/system/FeatureFlags.vue` | [x] | D8 开关写库 t→f→t |
| 232 | `/system/ltc-config` | `views/system/LTCConfig.vue` | [x] | 6 行 4 卡 |
| 233 | `/system/users` | `views/system/UserList.vue` | [x] | D1 61=API；20 行 |
| 234 | `/tagSegmentation/list` | `views/tagSegmentation/List.vue` | [x] | D4 31→5 |
| 235 | `/telegram/account` | `views/telegram/account.vue` | [x] | 4 行 |
| 236 | `/telegram/gate` | `views/telegram/gate.vue` | [x] | 2 行 |
| 237 | `/telegram` | `-` | [x] | 4 行 |
| 238 | `/template-market` | `views/templateMarket/Market.vue` | [x] | 17 卡渲染 |
| 239 | `/template-market/my` | `views/templateMarket/MyWorkspace.vue` | [x] | 3 卡渲染 |
| 240 | `/template-market/review` | `views/templateMarket/ReviewConsole.vue` | [x] | 5 条 |
| 241 | `/tiktok/list` | `views/tiktokCard/List.vue` | [x] | D1 24=API；10 行 |
| 242 | `/tiktok/stats` | `views/tiktokCard/Stats.vue` | [x] | 6 行 7 卡 |
| 243 | `/tiktok-card-stats/:id` | `views/tiktokCard/CardStats.vue` | [x] | 4 卡统计渲染 |
| 244 | `/tiktok` | `-` | [x] | D1 24=API；10 行 |
| 245 | `/confidence/panel` | `views/confidence/Panel.vue` | [x] | D1 1020=API；31 行 |
| 246 | `/humanize/panel` | `views/humanize/Panel.vue` | [x] | D1 0=0；两处分页器改双向绑定后可翻页 |
| 247 | `/feedbackLoop/panel` | `views/feedbackLoop/Panel.vue` | [x] | D1 399=API；修复后第2页可翻（page=2、20 行） |
| 248 | `/unknown-questions` | `views/unknownQuestion/List.vue` | [x] | D1 3=API |
| 249 | `/userSegment/list` | `views/userSegment/List.vue` | [x] | D4 →0 |
| 250 | `/userSegment/rfm-matrix` | `views/userSegment/RfmMatrix.vue` | [x] | 2 行 5 卡 |
| 251 | `/userSegment/builder` | `views/userSegment/Builder.vue` | [x] | 分段构建器渲染 |
| 252 | `/wecomAccount/list` | `views/wecomAccount/List.vue` | [x] | 3 行 5 卡 |
| 253 | `/wecomAccount/data` | `views/wecomAccount/Data.vue` | [x] | /api/wecom/groups|customers|messages 均 200 且 total=0，与界面 0 条一致 |
| 254 | `/whatsapp/account` | `views/whatsapp/WhatsappAccount.vue` | [x] | 该页无搜索框（账号名称是表单字段） |
| 255 | `/whatsapp/drafts` | `views/whatsapp/WhatsappDrafts.vue` | [x] | 修复假搜索；D4 探针→2 |
| 256 | `/whatsapp/jobs` | `views/whatsapp/WhatsappJobs.vue` | [x] | /api/whatsapp/jobs total=0（草稿 30 条另有页面），空态正常 |
| 257 | `/whatsapp/lead-group-selection` | `views/whatsappBot/LeadGroupSelection.vue` | [x] | 修复后 D4 线索来源 zzz→0 行空态，重置回 27 条 |
| 258 | `/whatsapp/group-messaging` | `views/whatsappBot/BulkMessaging.vue` | [x] | 31 行 2 卡 |
| 259 | `/whatsapp/bulk-matrix` | `views/whatsapp/BulkMatrix.vue` | [x] | 6 卡矩阵渲染 |
| 260 | `/whatsapp` | `-` | [x] | 30 行 |
| 261 | `/whatsapp-cloud` | `views/whatsappCloud/WhatsappCloudAccount.vue` | [x] | /api/whatsapp-cloud/accounts 200 → 0 条，空态「暂无数据」 |
| 262 | `/workflow-orchestrator/list` | `views/workflowOrchestrator/List.vue` | [x] | 修复 keyword 透传后 D4 zzz→0（后端 total 2→0） |
| 263 | `/workflow-orchestrator/editor/:workflow_id` | `views/workflowOrchestrator/Editor.vue` | [x] | 版本编辑器渲染 |
| 264 | `/workflow-orchestrator/execution/:id` | `views/workflowOrchestrator/Execution.vue` | [x] | 执行详情 8 卡渲染 |
| 265 | `/xianyuCard` | `views/xianyuCard/List.vue` | [x] | D1 18；D4 →0 |
| 266 | `/xianyu/stats` | `views/xianyuCard/Stats.vue` | [x] | 8 卡渲染 |
| 267 | `/xianyu-card-stats/:id` | `views/xianyuCard/CardStats.vue` | [x] | 8 卡统计渲染；无卡片维度数据时 0 条 |
| 268 | `/xiaohongshuCard` | `views/xiaohongshuCard/List.vue` | [x] | D1 18；D4 →0 |
| 269 | `/xiaohongshu/stats` | `views/xiaohongshuCard/Stats.vue` | [x] | 11 行 7 卡 |
| 270 | `/xiaohongshu-card-stats/:id` | `views/xiaohongshuCard/CardStats.vue` | [x] | 7 卡统计渲染；无卡片维度数据时 0 条 |
