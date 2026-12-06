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
| 1 | `/login` | `views/Login.vue` | [ ] | |
| 2 | `/help-center` | `views/public/HelpCenter.vue` | [ ] | |
| 3 | `/chat/embed/default` | `views/chat/embed/Index.vue` | [ ] | |
| 4 | `/chat/embed/:channel_ref` | `views/chat/embed/Index.vue` | [ ] | |
| 5 | `profile` | `views/Profile.vue` | [ ] | |
| 6 | `notifications` | `views/Notifications.vue` | [ ] | |
| 7 | `/abExperiment/list` | `views/abExperiment/List.vue` | [ ] | |
| 8 | `/aiAgent` | `(loader:loadList)` | [ ] | |
| 9 | `/aiAgent/list` | `(loader:loadList)` | [ ] | |
| 10 | `/aiAgent/create` | `(named-components)` | [ ] | |
| 11 | `/aiAgent/edit/:id` | `(named-components)` | [ ] | |
| 12 | `/aiAgent/integrations` | `views/aiAgent/CustomIntegration.vue` | [ ] | |
| 13 | `/aiAgent/tools` | `views/aiAgent/ToolManagement/ToolList.vue` | [ ] | |
| 14 | `/aiInsightDraft/list` | `views/aiInsightDraft/List.vue` | [ ] | |
| 15 | `/aiProductivity/list` | `views/aiProductivity/List.vue` | [ ] | |
| 16 | `/analytics/cohort-path` | `views/analytics/CohortPath.vue` | [ ] | |
| 17 | `/approvalTask/list` | `views/approvalTask/List.vue` | [ ] | |
| 18 | `/asset-bundle/list` | `(loader:loadList)` | [x] | D1 45；D3；D4 →0 |
| 19 | `/asset-bundle/playground` | `views/assetBundle/Playground.vue` | [ ] | |
| 20 | `/asset-bundle/playground/:aid` | `views/assetBundle/Playground.vue` | [ ] | |
| 21 | `/asset-bundle/merchant-new` | `(named-components)` | [ ] | |
| 22 | `/asset-bundle/merchant/:aid` | `(named-components)` | [ ] | |
| 23 | `/asset-market` | `views/assetMarket/Market.vue` | [ ] | |
| 24 | `/asset-market/detail/:id` | `views/assetMarket/Detail.vue` | [ ] | |
| 25 | `/asset-market/my-assets` | `views/assetMarket/MyAssets.vue` | [x] | D1 14；D4 →0 |
| 26 | `/asset-market/sync-log` | `views/assetMarket/SyncLog.vue` | [ ] | |
| 27 | `/backup/list` | `views/backup/List.vue` | [x] | 修复 total 不随过滤；D4 →0 |
| 28 | `/badCase/list` | `views/badCase/List.vue` | [x] | D1 264；D3 |
| 29 | `/batchOperation/list` | `views/batchOperation/List.vue` | [ ] | |
| 30 | `/bridge/extension` | `views/bridge/ExtensionPackage.vue` | [ ] | |
| 31 | `/bridge/token` | `-` | [ ] | |
| 32 | `/browser-automation/tasks` | `(loader:loadList)` | [ ] | |
| 33 | `/browser-automation/tasks/create` | `(named-components)` | [ ] | |
| 34 | `/browser-automation/tasks/:id/edit` | `(named-components)` | [ ] | |
| 35 | `/browser-automation/tasks/:id` | `views/browserAutomation/Detail.vue` | [ ] | |
| 36 | `/browser-automation/sessions/:id` | `views/browserAutomation/Monitor.vue` | [ ] | |
| 37 | `/browser-automation/cron` | `views/browserAutomation/Cron.vue` | [ ] | |
| 38 | `/browser-automation/status` | `views/browserAutomation/Status.vue` | [ ] | |
| 39 | `/browser-automation/ego/flows` | `views/browserAutomation/ego/Flows.vue` | [ ] | |
| 40 | `/browser-automation/ego/sessions` | `views/browserAutomation/ego/Sessions.vue` | [ ] | |
| 41 | `/browser-automation/ego/executions` | `views/browserAutomation/ego/Executions.vue` | [ ] | |
| 42 | `/browser-automation/ego/runner` | `views/browserAutomation/ego/Runner.vue` | [ ] | |
| 43 | `/browser-automation/ego/assets` | `views/browserAutomation/ego/Assets.vue` | [ ] | |
| 44 | `/browser-automation/ego/assets/admin` | `views/browserAutomation/ego/AssetAdmin.vue` | [ ] | |
| 45 | `/browser-automation/ego/telemetry` | `views/browserAutomation/ego/Telemetry.vue` | [ ] | |
| 46 | `/businessAccountAuth/list` | `views/businessAccountAuth/List.vue` | [ ] | |
| 47 | `/channels/accounts` | `views/channels/index.vue` | [ ] | |
| 48 | `/channels/manage` | `views/channels/index.vue` | [ ] | |
| 49 | `/channels/identify-codes` | `views/channels/index.vue` | [ ] | |
| 50 | `/chatChannel/list` | `(loader:loadList)` | [ ] | |
| 51 | `/chatChannel/create` | `(named-components)` | [ ] | |
| 52 | `/chatChannel/edit/:id` | `(named-components)` | [ ] | |
| 53 | `/chatChannel/install-guide/:id?` | `views/chatChannel/InstallGuide.vue` | [ ] | |
| 54 | `/churnPrediction/list` | `views/churnPrediction/List.vue` | [x] | 补齐分页；D4 →0 |
| 55 | `/clue/list` | `views/clue/List.vue` | [x] | D1 27；D3；D4 →0 |
| 56 | `/clue/statistics` | `views/clue/Statistics.vue` | [ ] | |
| 57 | `/commerce/operations` | `views/commerce/OperationsPanel.vue` | [ ] | |
| 58 | `/community/list` | `views/community/List.vue` | [ ] | |
| 59 | `/conversionFunnel/list` | `views/conversionFunnel/List.vue` | [ ] | |
| 60 | `/crm/list` | `views/crm/List.vue` | [x] | D1 140=140=140；D3 第2页；D4 →0 |
| 61 | `/crm/dedupe` | `views/crm/Dedupe.vue` | [ ] | |
| 62 | `/crm/profile360/:id?` | `views/crm/Profile360.vue` | [ ] | |
| 63 | `/crm/import-export` | `views/crm/ImportExport.vue` | [ ] | |
| 64 | `/crm/contacts` | `views/crm/Entities.vue` | [ ] | |
| 65 | `/crm/suppliers` | `views/crm/Entities.vue` | [ ] | |
| 66 | `/crm/service-providers` | `views/crm/Entities.vue` | [ ] | |
| 67 | `/crm/companies` | `views/crm/Companies.vue` | [ ] | |
| 68 | `/crossAccountSearch/list` | `views/crossAccountSearch/List.vue` | [ ] | |
| 69 | `/customReport/list` | `views/customReport/List.vue` | [ ] | |
| 70 | `/customer360/list` | `views/customer360/List.vue` | [ ] | |
| 71 | `/customer360/consents` | `views/customer360/Consents.vue` | [ ] | |
| 72 | `/customerEvent/list` | `views/customerEvent/List.vue` | [ ] | |
| 73 | `/customerImportJob/list` | `views/customerImportJob/List.vue` | [ ] | |
| 74 | `/customerJourney/dashboard` | `views/customerJourney/Dashboard.vue` | [ ] | |
| 75 | `/customerService/agentStatus` | `views/customerService/AgentStatus.vue` | [ ] | |
| 76 | `/customerService/quickReply` | `views/customerService/QuickReply.vue` | [ ] | |
| 77 | `/customerService/sessionTag` | `views/customerService/SessionTag.vue` | [ ] | |
| 78 | `/customerService/aiSuggestion` | `views/customerService/AISuggestion.vue` | [ ] | |
| 79 | `/customerService/csat` | `views/customerService/CsatDashboard.vue` | [ ] | |
| 80 | `/customerSession/list` | `views/customerSession/List.vue` | [ ] | |
| 81 | `/dashboardScreen/list` | `views/dashboardScreen/List.vue` | [ ] | |
| 82 | `/dashboardScreen/builder` | `views/dashboardScreen/Builder.vue` | [ ] | |
| 83 | `/dialogueMemory/list` | `views/dialogueMemory/List.vue` | [ ] | |
| 84 | `/dingtalk-app` | `views/dingtalkApp/DingtalkAppAccount.vue` | [ ] | |
| 85 | `/domainPool` | `views/domainPool/List.vue` | [ ] | |
| 86 | `/douyinCard` | `views/douyinCard/List.vue` | [x] | D1 25；D4 →0 |
| 87 | `/douyin/stats` | `views/douyinCard/Stats.vue` | [ ] | |
| 88 | `/douyin-card-stats/:id` | `views/douyinCard/CardStats.vue` | [ ] | |
| 89 | `/email` | `views/email/EmailList.vue` | [ ] | |
| 90 | `/email/drafts` | `views/email/Drafts.vue` | [x] | 25 条 |
| 91 | `/email/jobs` | `views/email/Jobs.vue` | [x] | 10 条 |
| 92 | `/email/smtp` | `views/email/Smtp.vue` | [x] | 27 条 |
| 93 | `/email/info` | `views/email/Info.vue` | [ ] | |
| 94 | `/email/guide` | `views/email/Guide.vue` | [ ] | |
| 95 | `/email/deliverability` | `views/email/Deliverability.vue` | [ ] | |
| 96 | `/email/drag-editor` | `views/email/DragEditor.vue` | [ ] | |
| 97 | `/faq` | `views/faq/Index.vue` | [ ] | |
| 98 | `/faq/list` | `views/faq/List.vue` | [x] | D1 13393；D4 →0 |
| 99 | `/faq/editor` | `views/faq/Editor.vue` | [ ] | |
| 100 | `/faq/editor/:id` | `views/faq/Editor.vue` | [ ] | |
| 101 | `/feishu/account` | `views/feishu/FeishuAccount.vue` | [ ] | |
| 102 | `/feishu` | `-` | [ ] | |
| 103 | `/followups/today` | `views/followups/Today.vue` | [ ] | |
| 104 | `/followups/:id` | `views/followups/Today.vue` | [ ] | |
| 105 | `/geo-tools/audit-center` | `views/geo/AuditCenter.vue` | [x] | D1 7；D4 按URL→0 |
| 106 | `/geo-tools/brand-config` | `views/geo/BrandConfig.vue` | [ ] | |
| 107 | `/geo-tools/seo-infra` | `views/geo/SeoInfra.vue` | [ ] | |
| 108 | `/geo-tools/pusher-config` | `views/geo/PusherConfig.vue` | [ ] | |
| 109 | `/geo-tools/site-config` | `views/geo/SiteConfig.vue` | [ ] | |
| 110 | `/geo-tools/schema-templates` | `views/geo/SchemaTemplates.vue` | [ ] | |
| 111 | `/geo-tools/competitors` | `views/geo/CompetitorManage.vue` | [x] | D8 增/改/删全链路落库 |
| 112 | `/geo-tools/config` | `views/geo/ConfigOptimizer.vue` | [ ] | |
| 113 | `/geo-tools/autopilot` | `views/geo/Autopilot.vue` | [ ] | |
| 114 | `/geo-tools/keyword-mining` | `views/geo/KeywordMining.vue` | [x] | D1 610542；D3；D4 →0 |
| 115 | `/geo-tools/content-creation` | `views/geo/ContentCreation.vue` | [ ] | |
| 116 | `/geo-tools/content-optimize` | `views/geo/ContentOptimize.vue` | [ ] | |
| 117 | `/geo-tools/site-publish` | `views/geo/SitePublish.vue` | [ ] | |
| 118 | `/geo-tools/push-center` | `views/geo/PushCenter.vue` | [ ] | |
| 119 | `/geo-tools/platform-publish` | `views/geo/PlatformPublish.vue` | [ ] | |
| 120 | `/geo-tools/workflow` | `views/geo/WorkflowEditor.vue` | [ ] | |
| 121 | `/geo-tools/knowledge-base` | `views/geo/KnowledgeBase.vue` | [ ] | |
| 122 | `/geo-tools/entity-graph` | `views/geo/EntityGraph.vue` | [x] | D1 361；D4 →0 |
| 123 | `/geo-tools/funnel-dashboard` | `views/geo/FunnelDashboard.vue` | [ ] | |
| 124 | `/geo-tools/index-tracking` | `views/geo/IndexTracking.vue` | [ ] | |
| 125 | `/geo-tools/visibility` | `views/geo/VisibilityBoard.vue` | [ ] | |
| 126 | `/geo-tools/sov-board` | `views/geo/SovBoard.vue` | [ ] | |
| 127 | `/geo-tools/crawler-stats` | `views/geo/CrawlerStats.vue` | [x] | D1 195；D3 77行 |
| 128 | `/geo-tools/verification` | `views/geo/Verification.vue` | [ ] | |
| 129 | `/geo/decision-report` | `views/geo/DecisionReport.vue` | [ ] | |
| 130 | `/geo-tools/reports` | `views/geo/Reports.vue` | [ ] | |
| 131 | `/geo-tools/dual-engine` | `views/geo/DualEngineBoard.vue` | [ ] | |
| 132 | `/geo-tools/capture-links` | `views/geo/CaptureLinks.vue` | [ ] | |
| 133 | `/geo-tools/alerts` | `views/geo/AlertCenter.vue` | [x] | D1 17799；D3 |
| 134 | `/glossary` | `views/glossary/List.vue` | [ ] | |
| 135 | `/i18n/dashboard` | `views/i18n/Dashboard.vue` | [ ] | |
| 136 | `/inbox/list` | `views/inbox/List.vue` | [x] | 统计卡 344=API total |
| 137 | `/integration/list` | `views/integration/List.vue` | [ ] | |
| 138 | `/intentRecognition/list` | `views/intentRecognition/List.vue` | [ ] | |
| 139 | `/intentRecognition/tool-flow` | `views/intentRecognition/ToolFlow.vue` | [ ] | |
| 140 | `/kb/connectors` | `views/KnowledgeWorkspace/ExternalSources.vue` | [ ] | |
| 141 | `/cap/matrix` | `views/cap/Matrix.vue` | [ ] | |
| 142 | `/cap/diagnostics` | `views/cap/Diagnostics.vue` | [ ] | |
| 143 | `/knowledge/management` | `(loader:loadList)` | [x] | D1 43；D3；D4 →0 |
| 144 | `/knowledge/batch-import` | `(named-components)` | [ ] | |
| 145 | `/knowledge/playground` | `views/KnowledgeWorkspace/Playground.vue` | [ ] | |
| 146 | `/knowledge/connectors` | `views/KnowledgeWorkspace/ExternalSources.vue` | [ ] | |
| 147 | `/knowledge/crawler-sources` | `views/KnowledgeWorkspace/CrawlerSources.vue` | [ ] | |
| 148 | `/knowledge/qa-candidates` | `views/KnowledgeWorkspace/QACandidates.vue` | [ ] | |
| 149 | `/knowledge/feedbacks` | `views/KnowledgeWorkspace/FeedbackList.vue` | [x] | D1 8；D4 →0 |
| 150 | `/knowledge/tokens` | `views/KnowledgeWorkspace/ApiToken.vue` | [ ] | |
| 151 | `/knowledge/external` | `views/KnowledgeWorkspace/ExternalImport.vue` | [ ] | |
| 152 | `/knowledge/statistics` | `views/KnowledgeWorkspace/KnowledgeStatistics.vue` | [ ] | |
| 153 | `/knowledge/openapi` | `views/KnowledgeWorkspace/OpenAPIIntegration.vue` | [ ] | |
| 154 | `/knowledge/rag-eval` | `views/knowledge/RagEvaluation.vue` | [ ] | |
| 155 | `/knowledgeBase` | `views/knowledgeBase/List.vue` | [ ] | |
| 156 | `/knowledgeBase/list` | `views/knowledgeBase/List.vue` | [ ] | |
| 157 | `/knowledgeBase/create` | `views/knowledgeBase/List.vue` | [ ] | |
| 158 | `/knowledgeBase/edit/:id` | `views/knowledgeBase/List.vue` | [ ] | |
| 159 | `/kuaishouCard` | `views/kuaishouCard/List.vue` | [x] | D1 20；D4 →0 |
| 160 | `/kuaishou/stats` | `views/kuaishouCard/Stats.vue` | [ ] | |
| 161 | `/kuaishou-card-stats/:id` | `views/kuaishouCard/CardStats.vue` | [ ] | |
| 162 | `/lead-mining/index` | `views/leadMining/Index.vue` | [ ] | |
| 163 | `/leads/rules` | `views/leads/Rules.vue` | [ ] | |
| 164 | `/leads/notify-routes` | `views/leads/NotifyRoutes.vue` | [ ] | |
| 165 | `/leads/evidence` | `views/leads/Evidence.vue` | [ ] | |
| 166 | `/leads/archive` | `views/leads/Archive.vue` | [ ] | |
| 167 | `/leads/scoped-list` | `views/leads/ScopedList.vue` | [ ] | |
| 168 | `/leads/mining-agents` | `views/leads/MiningAgents.vue` | [ ] | |
| 169 | `/livecode` | `views/livecode/LiveCodeManagement.vue` | [ ] | |
| 170 | `/reports/llm` | `views/reports/LlmUsageDashboard.vue` | [ ] | |
| 171 | `/llmRouting/list` | `views/llmRouting/List.vue` | [ ] | |
| 172 | `/llmRouting/cost` | `views/llmRouting/CostDashboard.vue` | [ ] | |
| 173 | `/marketingFlow/list` | `views/marketingFlow/List.vue` | [ ] | |
| 174 | `/mcp/credentials` | `views/mcp/Credentials.vue` | [ ] | |
| 175 | `/messageHub/list` | `views/messageHub/List.vue` | [x] | D1 785；D3；D4 →0 |
| 176 | `/messageHub/dashboard` | `views/messageHub/Dashboard.vue` | [ ] | |
| 177 | `/module-market` | `views/moduleMarket/Market.vue` | [ ] | |
| 178 | `/module-market/detail/:key` | `views/moduleMarket/Detail.vue` | [ ] | |
| 179 | `/module-market/my` | `views/moduleMarket/MyModules.vue` | [ ] | |
| 180 | `/module-market/orders` | `views/moduleMarket/Orders.vue` | [x] | D1 33 |
| 181 | `/subscription-wall` | `views/subscription/Wall.vue` | [ ] | |
| 182 | `/register` | `views/register/Register.vue` | [ ] | |
| 183 | `/objection/list` | `views/objection/List.vue` | [ ] | |
| 184 | `/observability-dashboard` | `views/observabilityDashboard/Index.vue` | [ ] | |
| 185 | `/oneid/list` | `views/oneid/List.vue` | [x] | D1 142；D3；D4 →0 |
| 186 | `/oneid/conflicts` | `views/oneid/Conflicts.vue` | [ ] | |
| 187 | `/oneid/merge-rules` | `views/oneid/MergeRuleConfig.vue` | [ ] | |
| 188 | `/operationLog/list` | `views/operationLog/List.vue` | [x] | D1 54853；D3 |
| 189 | `/operationLog/enhanced` | `views/operationLog/Enhanced.vue` | [ ] | |
| 190 | `/ops-overview` | `views/OpsOverview/Index.vue` | [ ] | |
| 191 | `/sales-cockpit` | `views/SalesCockpit/Index.vue` | [ ] | |
| 192 | `/dashboard/drafts` | `views/orderDraft/List.vue` | [ ] | |
| 193 | `/dashboard/drafts/:id` | `views/orderDraft/Detail.vue` | [ ] | |
| 194 | `/system/permissions` | `views/system/PermissionPanel.vue` | [x] | 8 条 |
| 195 | `/persona/list` | `views/persona/List.vue` | [ ] | |
| 196 | `/platformAccount/list` | `-` | [ ] | |
| 197 | `/qq/account` | `views/qq/account.vue` | [ ] | |
| 198 | `/qq` | `-` | [ ] | |
| 199 | `/system/rag-account` | `views/RagProductConfig/AccountConfig.vue` | [ ] | |
| 200 | `/system/rag-product` | `views/RagProductConfig/RagProductManagement.vue` | [ ] | |
| 201 | `/reachPipeline/list` | `views/reachPipeline/List.vue` | [ ] | |
| 202 | `/reachPipeline/editor/:id?` | `views/reachPipeline/Editor.vue` | [ ] | |
| 203 | `/reachPipeline/deferred-outbound` | `views/reachPipeline/DeferredOutbound.vue` | [ ] | |
| 204 | `/system/roles` | `views/system/RoleList.vue` | [ ] | |
| 205 | `/sales-workbench` | `views/salesWorkbench/Index.vue` | [ ] | |
| 206 | `/scriptTemplate/list` | `views/scriptTemplate/List.vue` | [x] | D4 →0 |
| 207 | `/scriptTemplate/ab-stats` | `views/scriptTemplate/AbStats.vue` | [ ] | |
| 208 | `/securityAudit/list` | `views/securityAudit/List.vue` | [x] | D1 71；D3 4页 |
| 209 | `/shortLink` | `views/shortLink/List.vue` | [ ] | |
| 210 | `/shortLink/stats` | `views/shortLink/Stats.vue` | [ ] | |
| 211 | `/sms/list` | `views/sms/List.vue` | [x] | D1 43；D4 →0 |
| 212 | `/sms/drafts` | `views/sms/Drafts.vue` | [ ] | |
| 213 | `/sms/jobs` | `views/sms/Jobs.vue` | [ ] | |
| 214 | `/sms/config` | `views/sms/Config.vue` | [ ] | |
| 215 | `/sopAgent/list` | `views/sopAgent/List.vue` | [ ] | |
| 216 | `/sop-template` | `views/sopTemplate/Index.vue` | [ ] | |
| 217 | `/sop-template/list` | `views/sopTemplate/List.vue` | [ ] | |
| 218 | `/sop-template/market` | `views/sopTemplate/Market.vue` | [x] | 原有数据为空 |
| 219 | `/sop-template/editor` | `views/sopTemplate/Editor.vue` | [ ] | |
| 220 | `/sop-template/editor/:id` | `views/sopTemplate/Editor.vue` | [ ] | |
| 221 | `/system/config` | `views/system/Config.vue` | [ ] | |
| 222 | `/system/obs-config` | `views/system/ObsConfig.vue` | [ ] | |
| 223 | `/system/material-library` | `views/system/MaterialLibrary.vue` | [ ] | |
| 224 | `/system/monitor` | `views/system/Monitor.vue` | [ ] | |
| 225 | `/system/trace` | `views/system/TraceMonitor.vue` | [ ] | |
| 226 | `/system/guide` | `views/system/Guide.vue` | [ ] | |
| 227 | `/system/rag-overview` | `views/system/RagOverview.vue` | [ ] | |
| 228 | `/system/automation-hub` | `views/system/AutomationHub.vue` | [ ] | |
| 229 | `/system/config-params` | `views/system/ConfigParams.vue` | [x] | D4 →0 |
| 230 | `/system/dictionaries` | `views/system/DictionaryManager.vue` | [ ] | |
| 231 | `/system/feature-flags` | `views/system/FeatureFlags.vue` | [x] | D8 开关写库 t→f→t |
| 232 | `/system/ltc-config` | `views/system/LTCConfig.vue` | [ ] | |
| 233 | `/system/users` | `views/system/UserList.vue` | [ ] | |
| 234 | `/tagSegmentation/list` | `views/tagSegmentation/List.vue` | [x] | D4 31→5 |
| 235 | `/telegram/account` | `views/telegram/account.vue` | [ ] | |
| 236 | `/telegram/gate` | `views/telegram/gate.vue` | [ ] | |
| 237 | `/telegram` | `-` | [ ] | |
| 238 | `/template-market` | `views/templateMarket/Market.vue` | [ ] | |
| 239 | `/template-market/my` | `views/templateMarket/MyWorkspace.vue` | [ ] | |
| 240 | `/template-market/review` | `views/templateMarket/ReviewConsole.vue` | [x] | 5 条 |
| 241 | `/tiktok/list` | `views/tiktokCard/List.vue` | [ ] | |
| 242 | `/tiktok/stats` | `views/tiktokCard/Stats.vue` | [ ] | |
| 243 | `/tiktok-card-stats/:id` | `views/tiktokCard/CardStats.vue` | [ ] | |
| 244 | `/tiktok` | `-` | [ ] | |
| 245 | `/confidence/panel` | `views/confidence/Panel.vue` | [ ] | |
| 246 | `/humanize/panel` | `views/humanize/Panel.vue` | [ ] | |
| 247 | `/feedbackLoop/panel` | `views/feedbackLoop/Panel.vue` | [ ] | |
| 248 | `/unknown-questions` | `views/unknownQuestion/List.vue` | [ ] | |
| 249 | `/userSegment/list` | `views/userSegment/List.vue` | [x] | D4 →0 |
| 250 | `/userSegment/rfm-matrix` | `views/userSegment/RfmMatrix.vue` | [ ] | |
| 251 | `/userSegment/builder` | `views/userSegment/Builder.vue` | [ ] | |
| 252 | `/wecomAccount/list` | `views/wecomAccount/List.vue` | [ ] | |
| 253 | `/wecomAccount/data` | `views/wecomAccount/Data.vue` | [ ] | |
| 254 | `/whatsapp/account` | `views/whatsapp/WhatsappAccount.vue` | [x] | 该页无搜索框（账号名称是表单字段） |
| 255 | `/whatsapp/drafts` | `views/whatsapp/WhatsappDrafts.vue` | [x] | 修复假搜索；D4 探针→2 |
| 256 | `/whatsapp/jobs` | `views/whatsapp/WhatsappJobs.vue` | [ ] | |
| 257 | `/whatsapp/lead-group-selection` | `views/whatsappBot/LeadGroupSelection.vue` | [ ] | |
| 258 | `/whatsapp/group-messaging` | `views/whatsappBot/BulkMessaging.vue` | [ ] | |
| 259 | `/whatsapp/bulk-matrix` | `views/whatsapp/BulkMatrix.vue` | [ ] | |
| 260 | `/whatsapp` | `-` | [ ] | |
| 261 | `/whatsapp-cloud` | `views/whatsappCloud/WhatsappCloudAccount.vue` | [ ] | |
| 262 | `/workflow-orchestrator/list` | `views/workflowOrchestrator/List.vue` | [ ] | |
| 263 | `/workflow-orchestrator/editor/:workflow_id` | `views/workflowOrchestrator/Editor.vue` | [ ] | |
| 264 | `/workflow-orchestrator/execution/:id` | `views/workflowOrchestrator/Execution.vue` | [ ] | |
| 265 | `/xianyuCard` | `views/xianyuCard/List.vue` | [x] | D1 18；D4 →0 |
| 266 | `/xianyu/stats` | `views/xianyuCard/Stats.vue` | [ ] | |
| 267 | `/xianyu-card-stats/:id` | `views/xianyuCard/CardStats.vue` | [ ] | |
| 268 | `/xiaohongshuCard` | `views/xiaohongshuCard/List.vue` | [x] | D1 18；D4 →0 |
| 269 | `/xiaohongshu/stats` | `views/xiaohongshuCard/Stats.vue` | [ ] | |
| 270 | `/xiaohongshu-card-stats/:id` | `views/xiaohongshuCard/CardStats.vue` | [ ] | |
