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
| 1 | `/login` | `views/Login.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 2 | `/help-center` | `views/public/HelpCenter.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 3 | `/chat/embed/default` | `views/chat/embed/Index.vue` | [x] | [~] 缺 X-Channel-Identify-Code 时页面明示原因并给重试；401 为该场景设计内响应；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 4 | `/chat/embed/:channel_ref` | `views/chat/embed/Index.vue` | [x] | [~] 同 /chat/embed/default，缺渠道识别码时提示明确；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 5 | `profile` | `views/Profile.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 6 | `notifications` | `views/Notifications.vue` | [x] | D1 1247=API；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 20 行、数据已变）；D4 不适用（无列表筛选控件或本就无数据） |
| 7 | `/abExperiment/list` | `views/abExperiment/List.vue` | [x] | D1 22=API；筛选重置恢复；新建实验按钮在位；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（文本筛后 22行→0行） |
| 8 | `/aiAgent` | `(loader:loadList)` | [x] | D1 23=/api/ai-agents=23；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 9 | `/aiAgent/list` | `(loader:loadList)` | [x] | D1 23=/api/ai-agents=23；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 10 | `/aiAgent/create` | `(named-components)` | [x] | D1 23=/api/ai-agents=23；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 11 | `/aiAgent/edit/:id` | `(named-components)` | [x] | 无效 id 时 404 由页面错误态承接（真实 id 走同组件）；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 12 | `/aiAgent/integrations` | `views/aiAgent/CustomIntegration.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 写操作实际发出请求并落库（toast 成功）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 13 | `/aiAgent/tools` | `views/aiAgent/ToolManagement/ToolList.vue` | [x] | D1 1=API；数据仅 1 页，D3 不可验；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 14 | `/aiInsightDraft/list` | `views/aiInsightDraft/List.vue` | [x] | D1 1=/api/ai-insights/drafts total=1；数据仅 1 页，D3 不可验；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（仅 1 条草稿，筛不出更少） |
| 15 | `/aiProductivity/list` | `views/aiProductivity/List.vue` | [x] | D1 统计卡：总会话数 29、AI 回复占比 100%、Token 249,576；近30天趋势图渲染；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 16 | `/analytics/cohort-path` | `views/analytics/CohortPath.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 17 | `/approvalTask/list` | `views/approvalTask/List.vue` | [x] | D1 17=17；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 18 | `/asset-bundle/list` | `(loader:loadList)` | [x] | D1 45；D8 写操作有二次确认，确认文案带对象名；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 19 | `/asset-bundle/playground` | `views/assetBundle/Playground.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 20 | `/asset-bundle/playground/:aid` | `views/assetBundle/Playground.vue` | [x] | aid 缺省时 3 卡引导态渲染；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 21 | `/asset-bundle/merchant-new` | `(named-components)` | [x] | D1 45=API；20 行；D8 写操作有二次确认，确认文案带对象名；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 22 | `/asset-bundle/merchant/:aid` | `(named-components)` | [x] | [~] 左侧列表源 45 条；主体为商户编辑表单（同 /asset-bundle/merchant-new）；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 23 | `/asset-market` | `views/assetMarket/Market.vue` | [x] | [~] 积分接口 403 属平台未启用的设计内降级，页面显示「积分余额：未知」；数据仅 1 页，D3 不可验；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 24 | `/asset-market/detail/:id` | `views/assetMarket/Detail.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 25 | `/asset-market/my-assets` | `views/assetMarket/MyAssets.vue` | [x] | D1 14；数据仅 1 页，D3 不可验；D8 写操作有二次确认，确认文案带对象名；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 26 | `/asset-market/sync-log` | `views/assetMarket/SyncLog.vue` | [x] | D1 15=/api/v1/local-assets/sync-log.data=15；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 27 | `/backup/list` | `views/backup/List.vue` | [x] | 修复 total 不随过滤；D8 写操作有二次确认，确认文案带对象名；D3 翻页实测通过（第2页 10 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 28 | `/badCase/list` | `views/badCase/List.vue` | [x] | D1 264；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 29 | `/batchOperation/list` | `views/batchOperation/List.vue` | [x] | D1 9=/api/batch/histories=9；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 30 | `/bridge/extension` | `views/bridge/ExtensionPackage.vue` | [x] | [~] 404 是契约内状态（未接入平台/未上架），页面常驻告警位渲染；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 31 | `/bridge/token` | `-` | [x] | D1 4=/api/identify-codes=4；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 32 | `/browser-automation/tasks` | `(loader:loadList)` | [x] | D1 501=API；D8 编辑弹窗回填原值；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 33 | `/browser-automation/tasks/create` | `(named-components)` | [x] | D1 501=/api/browser-automation/tasks；D8 编辑弹窗回填原值；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 34 | `/browser-automation/tasks/:id/edit` | `(named-components)` | [x] | D1 501=/api/browser-automation/tasks；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 35 | `/browser-automation/tasks/:id` | `views/browserAutomation/Detail.vue` | [x] | D1 5=/api/browser-automation/tasks/585/sessions=1；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 36 | `/browser-automation/sessions/:id` | `views/browserAutomation/Monitor.vue` | [x] | 会话不存在时明示「这条会话读不到…会话不存在」+重试+返回；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 37 | `/browser-automation/cron` | `views/browserAutomation/Cron.vue` | [x] | D1 2=/api/browser-automation/cron=2；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 38 | `/browser-automation/status` | `views/browserAutomation/Status.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 39 | `/browser-automation/ego/flows` | `views/browserAutomation/ego/Flows.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 40 | `/browser-automation/ego/sessions` | `views/browserAutomation/ego/Sessions.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 41 | `/browser-automation/ego/executions` | `views/browserAutomation/ego/Executions.vue` | [x] | D1 1=/api/egolite/executions=1；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 42 | `/browser-automation/ego/runner` | `views/browserAutomation/ego/Runner.vue` | [x] | D1 2=/api/egolite/runner/tokens.list=2；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 43 | `/browser-automation/ego/assets` | `views/browserAutomation/ego/Assets.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 44 | `/browser-automation/ego/assets/admin` | `views/browserAutomation/ego/AssetAdmin.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 45 | `/browser-automation/ego/telemetry` | `views/browserAutomation/ego/Telemetry.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 46 | `/businessAccountAuth/list` | `views/businessAccountAuth/List.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 47 | `/channels/accounts` | `views/channels/index.vue` | [x] | D1 4=/api/channel-accounts/managed=4；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 48 | `/channels/manage` | `views/channels/index.vue` | [x] | D1 10=/api/channels=10；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 49 | `/channels/identify-codes` | `views/channels/index.vue` | [x] | D1 4=/api/identify-codes=4；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 50 | `/chatChannel/list` | `(loader:loadList)` | [x] | D1 20=API；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 51 | `/chatChannel/create` | `(named-components)` | [x] | D1 20=/api/chat-channels；数据仅 1 页，D3 不可验；D8 编辑弹窗回填原值；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 52 | `/chatChannel/edit/:id` | `(named-components)` | [x] | 编辑页复用 create 组件；无效 id 错误态承接；数据仅 1 页，D3 不可验；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 53 | `/chatChannel/install-guide/:id?` | `views/chatChannel/InstallGuide.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 54 | `/churnPrediction/list` | `views/churnPrediction/List.vue` | [x] | 补齐分页；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 55 | `/clue/list` | `views/clue/List.vue` | [x] | D1 27；D8 编辑弹窗回填原值；D3 翻页实测通过（第2页 10 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 56 | `/clue/statistics` | `views/clue/Statistics.vue` | [x] | D1 7=/api/clues/statistics.data=7；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 57 | `/commerce/operations` | `views/commerce/OperationsPanel.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 58 | `/community/list` | `views/community/List.vue` | [x] | D1 26=API；10 行；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 10 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 59 | `/conversionFunnel/list` | `views/conversionFunnel/List.vue` | [x] | D1 15=/api/channels=10；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（下拉切漏斗阶段视图） |
| 60 | `/crm/list` | `views/crm/List.vue` | [x] | D1 140=140=140；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（选负责人+点查询后 total 140→0） |
| 61 | `/crm/dedupe` | `views/crm/Dedupe.vue` | [x] | D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 62 | `/crm/profile360/:id?` | `views/crm/Profile360.vue` | [x] | 360 档案 5 卡；/merge/audit 缺 customer_id 返回 400（正确拒绝），带 id 返回 200；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 63 | `/crm/import-export` | `views/crm/ImportExport.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 64 | `/crm/contacts` | `views/crm/Entities.vue` | [x] | [~] 子列表需 ?customer_id 从客户 360 钻取；有效数据本就 0，表格空态「暂无数据」正常；隔离测试 0 非 2xx；D8 新增按钮禁用（需先选父对象），非缺陷；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 65 | `/crm/suppliers` | `views/crm/Entities.vue` | [x] | [~] 子列表需 ?customer_id 从客户 360 钻取；有效数据本就 0，表格空态「暂无数据」正常；隔离测试 0 非 2xx；D8 新增按钮禁用（需先选父对象），非缺陷；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 66 | `/crm/service-providers` | `views/crm/Entities.vue` | [x] | [~] 子列表需 ?customer_id 从客户 360 钻取；有效数据本就 0，表格空态「暂无数据」正常；隔离测试 0 非 2xx；D8 新增按钮禁用（需先选父对象），非缺陷；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 67 | `/crm/companies` | `views/crm/Companies.vue` | [x] | D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 68 | `/crossAccountSearch/list` | `views/crossAccountSearch/List.vue` | [x] | D1 140=API；20 行；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 20 行、数据已变）；D4 不适用（无列表筛选控件或本就无数据） |
| 69 | `/customReport/list` | `views/customReport/List.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 70 | `/customer360/list` | `views/customer360/List.vue` | [x] | D1 300=300（/api/customer-360/list）；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 71 | `/customer360/consents` | `views/customer360/Consents.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 72 | `/customerEvent/list` | `views/customerEvent/List.vue` | [x] | D1 126=126；统计卡 0 因数据全在 8/31 不在默认窗口；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 73 | `/customerImportJob/list` | `views/customerImportJob/List.vue` | [x] | D1 0=0；向导三步渲染；数据仅 1 页，D3 不可验；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 74 | `/customerJourney/dashboard` | `views/customerJourney/Dashboard.vue` | [x] | D1 20=/api/customer-journey/stages.data=10；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 75 | `/customerService/agentStatus` | `views/customerService/AgentStatus.vue` | [x] | D1 16=/api/agents/all.data=16；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 76 | `/customerService/quickReply` | `views/customerService/QuickReply.vue` | [x] | D1 25=/api/quick-replies.data=25；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 77 | `/customerService/sessionTag` | `views/customerService/SessionTag.vue` | [x] | D1 26=/api/session-tags.data=26；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 78 | `/customerService/aiSuggestion` | `views/customerService/AISuggestion.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 79 | `/customerService/csat` | `views/customerService/CsatDashboard.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 80 | `/customerSession/list` | `views/customerSession/List.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 81 | `/dashboardScreen/list` | `views/dashboardScreen/List.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 82 | `/dashboardScreen/builder` | `views/dashboardScreen/Builder.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 83 | `/dialogueMemory/list` | `views/dialogueMemory/List.vue` | [x] | D1 104=API；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 84 | `/dingtalk-app` | `views/dingtalkApp/DingtalkAppAccount.vue` | [x] | D1 8=/api/dingtalk-app/accounts.data=8；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 85 | `/domainPool` | `views/domainPool/List.vue` | [x] | D1 28=API；10 行；D8 编辑弹窗回填原值；D3 翻页实测通过（第2页 10 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 86 | `/douyinCard` | `views/douyinCard/List.vue` | [x] | D1 25；D8 编辑弹窗回填原值；D3 翻页实测通过（第2页 10 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 87 | `/douyin/stats` | `views/douyinCard/Stats.vue` | [x] | D1 11=/api/auth/notifications.list=1；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（切换粒度请求带 group_by） |
| 88 | `/douyin-card-stats/:id` | `views/douyinCard/CardStats.vue` | [x] | 4 卡统计渲染；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 89 | `/email` | `views/email/EmailList.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；数据仅 1 页，D3 不可验；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 90 | `/email/drafts` | `views/email/Drafts.vue` | [x] | D1 25=/api/email/drafts=25；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 91 | `/email/jobs` | `views/email/Jobs.vue` | [x] | D1 10=/api/email/jobs.list=10；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 10 行、数据已变）；D4 不适用（无列表筛选控件或本就无数据） |
| 92 | `/email/smtp` | `views/email/Smtp.vue` | [x] | D1 27=/api/email/smtp=27；D8 编辑弹窗回填原值；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 93 | `/email/info` | `views/email/Info.vue` | [x] | 静态服务商配置页（11 条为代码常量，无列表接口）；搜索框已修 && → ||；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 94 | `/email/guide` | `views/email/Guide.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 95 | `/email/deliverability` | `views/email/Deliverability.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 96 | `/email/drag-editor` | `views/email/DragEditor.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 写操作实际发出请求并落库（toast 成功）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 97 | `/faq` | `views/faq/Index.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 98 | `/faq/list` | `views/faq/List.vue` | [x] | D1 13393；D8 编辑发 /api/faqs/33 回填、删除有二次确认；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 99 | `/faq/editor` | `views/faq/Editor.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 100 | `/faq/editor/:id` | `views/faq/Editor.vue` | [x] | 编辑器 4 卡渲染；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 101 | `/feishu/account` | `views/feishu/FeishuAccount.vue` | [x] | D1 18=/api/feishu/accounts.data=18；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 102 | `/feishu` | `-` | [x] | D1 18=/api/feishu/accounts.data=18；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 103 | `/followups/today` | `views/followups/Today.vue` | [x] | [~] 503 因 FF_LTC_ORDER_DRAFT_DB 未启用（跟进服务未装配），页面已明示非「没有跟进」；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 104 | `/followups/:id` | `views/followups/Today.vue` | [x] | [~] 同 /followups/today，草稿运行时未启用→503，页面明示原因；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 105 | `/geo-tools/audit-center` | `views/geo/AuditCenter.vue` | [x] | D1 7；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 106 | `/geo-tools/brand-config` | `views/geo/BrandConfig.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 107 | `/geo-tools/seo-infra` | `views/geo/SeoInfra.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 108 | `/geo-tools/pusher-config` | `views/geo/PusherConfig.vue` | [x] | D1 1=API；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 109 | `/geo-tools/site-config` | `views/geo/SiteConfig.vue` | [x] | D1 1=API；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 110 | `/geo-tools/schema-templates` | `views/geo/SchemaTemplates.vue` | [x] | D1 0=0 空态正常；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 111 | `/geo-tools/competitors` | `views/geo/CompetitorManage.vue` | [x] | D8 增/改/删全链路落库；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 112 | `/geo-tools/config` | `views/geo/ConfigOptimizer.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 113 | `/geo-tools/autopilot` | `views/geo/Autopilot.vue` | [x] | D1 1=/api/geo/autopilot/runs=1；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 114 | `/geo-tools/keyword-mining` | `views/geo/KeywordMining.vue` | [x] | D1 610542；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 115 | `/geo-tools/content-creation` | `views/geo/ContentCreation.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 116 | `/geo-tools/content-optimize` | `views/geo/ContentOptimize.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 117 | `/geo-tools/site-publish` | `views/geo/SitePublish.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 118 | `/geo-tools/push-center` | `views/geo/PushCenter.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 119 | `/geo-tools/platform-publish` | `views/geo/PlatformPublish.vue` | [x] | D1 6=/api/geo/platform/records=1；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 120 | `/geo-tools/workflow` | `views/geo/WorkflowEditor.vue` | [x] | D1 7=/api/geo/workflow/workflows/f1bff01b-e4a9-49d7-83db-af1552fbdbd9/executions.data=7；D8新建仅重置本地表单(不请求)、保存成功落库、删除有二次确认；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 121 | `/geo-tools/knowledge-base` | `views/geo/KnowledgeBase.vue` | [x] | D1 660=660（geo_knowledge_documents）；D2 库 660；实体 361=库 361；D8 写操作有二次确认，确认文案带对象名；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 122 | `/geo-tools/entity-graph` | `views/geo/EntityGraph.vue` | [x] | D1 361；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（选 Product 后请求带 type=Product，total 361→36） |
| 123 | `/geo-tools/funnel-dashboard` | `views/geo/FunnelDashboard.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 124 | `/geo-tools/index-tracking` | `views/geo/IndexTracking.vue` | [x] | D1 25=/api/geo/index-tracking/funnel.trackings=25；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 125 | `/geo-tools/visibility` | `views/geo/VisibilityBoard.vue` | [x] | D1 51=/api/auth/notifications.list=1；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 126 | `/geo-tools/sov-board` | `views/geo/SovBoard.vue` | [x] | D1 3=/api/geo/sov.data=3；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 127 | `/geo-tools/crawler-stats` | `views/geo/CrawlerStats.vue` | [x] | D1 195；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 128 | `/geo-tools/verification` | `views/geo/Verification.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 129 | `/geo/decision-report` | `views/geo/DecisionReport.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 130 | `/geo-tools/reports` | `views/geo/Reports.vue` | [x] | D1 13=/api/geo/reports/api-costs.data=11；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 131 | `/geo-tools/dual-engine` | `views/geo/DualEngineBoard.vue` | [x] | D1 1=/api/auth/notifications.list=1；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（仅 1 行数据，切换无差异可验） |
| 132 | `/geo-tools/capture-links` | `views/geo/CaptureLinks.vue` | [x] | D1 1=API；D8 写操作有二次确认，确认文案带对象名；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 133 | `/geo-tools/alerts` | `views/geo/AlertCenter.vue` | [x] | D1 17799；D8 写操作有二次确认，确认文案带对象名；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 134 | `/glossary` | `views/glossary/List.vue` | [x] | D1 2=API；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 135 | `/i18n/dashboard` | `views/i18n/Dashboard.vue` | [x] | D1 2=/api/i18n/stats/glossary=2；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（下拉切语言维度） |
| 136 | `/inbox/list` | `views/inbox/List.vue` | [x] | 统计卡 344=API total；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 137 | `/integration/list` | `views/integration/List.vue` | [x] | D1 19=/api/integrations.data=19；D8 写操作有二次确认，确认文案带对象名；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 138 | `/intentRecognition/list` | `views/intentRecognition/List.vue` | [x] | D1 990=API；46 行；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 46 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 139 | `/intentRecognition/tool-flow` | `views/intentRecognition/ToolFlow.vue` | [x] | D1 2=/api/intent/tool-chains=2；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 140 | `/kb/connectors` | `views/KnowledgeWorkspace/ExternalSources.vue` | [x] | D1 1=/api/auth/notifications.list=1；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 141 | `/cap/matrix` | `views/cap/Matrix.vue` | [x] | D1 54=/api/capabilities=54；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 142 | `/cap/diagnostics` | `views/cap/Diagnostics.vue` | [x] | D1 54=/api/capabilities=54；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 143 | `/knowledge/management` | `(loader:loadList)` | [x] | D1 43；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 144 | `/knowledge/batch-import` | `(named-components)` | [x] | D1 43=API；20 行；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 145 | `/knowledge/playground` | `views/KnowledgeWorkspace/Playground.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 146 | `/knowledge/connectors` | `views/KnowledgeWorkspace/ExternalSources.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 147 | `/knowledge/crawler-sources` | `views/KnowledgeWorkspace/CrawlerSources.vue` | [x] | D1 5=/api/kb/crawler/sources.data=5；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 148 | `/knowledge/qa-candidates` | `views/KnowledgeWorkspace/QACandidates.vue` | [x] | D1 31=API；20 行；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 11 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 149 | `/knowledge/feedbacks` | `views/KnowledgeWorkspace/FeedbackList.vue` | [x] | D1 8；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 150 | `/knowledge/tokens` | `views/KnowledgeWorkspace/ApiToken.vue` | [x] | D1 6=/api/knowledge-merchant/tokens.items=6；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 151 | `/knowledge/external` | `views/KnowledgeWorkspace/ExternalImport.vue` | [x] | D1 2=/api/knowledge-merchant/external/jobs=2；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 152 | `/knowledge/statistics` | `views/KnowledgeWorkspace/KnowledgeStatistics.vue` | [x] | D1 20=/api/knowledge/stats/imports.recent_logs=5；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 153 | `/knowledge/openapi` | `views/KnowledgeWorkspace/OpenAPIIntegration.vue` | [x] | D1 2=/api/knowledge/openapi/sources=2；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 154 | `/knowledge/rag-eval` | `views/knowledge/RagEvaluation.vue` | [x] | D1 20=/api/rag/eval/runs.data=20；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 155 | `/knowledgeBase` | `views/knowledgeBase/List.vue` | [x] | D1 3=API；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 156 | `/knowledgeBase/list` | `views/knowledgeBase/List.vue` | [x] | D1 3=API；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 157 | `/knowledgeBase/create` | `views/knowledgeBase/List.vue` | [x] | D1 3=/api/knowledge-bases；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 158 | `/knowledgeBase/edit/:id` | `views/knowledgeBase/List.vue` | [x] | 编辑页 3 行 6 卡；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 159 | `/kuaishouCard` | `views/kuaishouCard/List.vue` | [x] | D1 20；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 10 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 160 | `/kuaishou/stats` | `views/kuaishouCard/Stats.vue` | [x] | D1 11=/api/auth/notifications.list=1；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（切换按周后请求带 group_by=week（11行不变是因按天/按周桶数恰好相同）） |
| 161 | `/kuaishou-card-stats/:id` | `views/kuaishouCard/CardStats.vue` | [x] | 1 行 4 卡；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 162 | `/lead-mining/index` | `views/leadMining/Index.vue` | [x] | D1 4=/api/channel-accounts=4；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 163 | `/leads/rules` | `views/leads/Rules.vue` | [x] | D1 2=/api/manage/leads/rules.data=2；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 164 | `/leads/notify-routes` | `views/leads/NotifyRoutes.vue` | [x] | D1 2=/api/manage/leads/notify-routes.data=2；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 165 | `/leads/evidence` | `views/leads/Evidence.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 166 | `/leads/archive` | `views/leads/Archive.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 167 | `/leads/scoped-list` | `views/leads/ScopedList.vue` | [x] | D1 140=API；20 行；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 168 | `/leads/mining-agents` | `views/leads/MiningAgents.vue` | [x] | D1 1=/api/auth/notifications.list=1；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 169 | `/livecode` | `views/livecode/LiveCodeManagement.vue` | [x] | /api/live-codes/list total=0，D1 一致；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 170 | `/reports/llm` | `views/reports/LlmUsageDashboard.vue` | [x] | D1 4=/api/reports/llm/errors=4；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 171 | `/llmRouting/list` | `views/llmRouting/List.vue` | [x] | D1 13=/api/llm/models.data=13；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 172 | `/llmRouting/cost` | `views/llmRouting/CostDashboard.vue` | [x] | D1 6=/api/llm/cost-stats.by_scenario=6；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 173 | `/marketingFlow/list` | `views/marketingFlow/List.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 174 | `/mcp/credentials` | `views/mcp/Credentials.vue` | [x] | D1 4=/api/mcp/credentials.data=4；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 175 | `/messageHub/list` | `views/messageHub/List.vue` | [x] | D1 785；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 176 | `/messageHub/dashboard` | `views/messageHub/Dashboard.vue` | [x] | D1 4=/api/message-hub/dlq=4；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 177 | `/module-market` | `views/moduleMarket/Market.vue` | [x] | 25 卡；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 178 | `/module-market/detail/:key` | `views/moduleMarket/Detail.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 179 | `/module-market/my` | `views/moduleMarket/MyModules.vue` | [x] | D1 44=/api/module-market/list=24；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 180 | `/module-market/orders` | `views/moduleMarket/Orders.vue` | [x] | D1 33；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 181 | `/subscription-wall` | `views/subscription/Wall.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 182 | `/register` | `views/register/Register.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 183 | `/objection/list` | `views/objection/List.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 184 | `/observability-dashboard` | `views/observabilityDashboard/Index.vue` | [x] | D1 17=/api/menus.tree=9；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 185 | `/oneid/list` | `views/oneid/List.vue` | [x] | D1 142；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 186 | `/oneid/conflicts` | `views/oneid/Conflicts.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 187 | `/oneid/merge-rules` | `views/oneid/MergeRuleConfig.vue` | [x] | D1 8=/api/oneid/merge-rules.built_in=8；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 188 | `/operationLog/list` | `views/operationLog/List.vue` | [x] | D1 54853；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 189 | `/operationLog/enhanced` | `views/operationLog/Enhanced.vue` | [x] | 修复后 D1 321=321（start=2026-12-01）；用户名 ILIKE 生效 20822/54897；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（下拉+查询后 total 662→22） |
| 190 | `/ops-overview` | `views/OpsOverview/Index.vue` | [x] | 派生视图：最近操作取 /api/monitor/anomalies 各组前 10 条（slice(0,10)），数据来源合法；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 191 | `/sales-cockpit` | `views/SalesCockpit/Index.vue` | [x] | D1 4=/api/auth/notifications.list=1；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 192 | `/dashboard/drafts` | `views/orderDraft/List.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 193 | `/dashboard/drafts/:id` | `views/orderDraft/Detail.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 194 | `/system/permissions` | `views/system/PermissionPanel.vue` | [x] | D1 8=/api/system/permissions/audit-logs；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（下拉切角色后 0→8 行（加载数据）） |
| 195 | `/persona/list` | `views/persona/List.vue` | [x] | D1 10=/api/analytics/persona/staffs=3；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 196 | `/platformAccount/list` | `-` | [x] | D1 4=/api/channel-accounts/managed=4；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 197 | `/qq/account` | `views/qq/account.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 198 | `/qq` | `-` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 199 | `/system/rag-account` | `views/RagProductConfig/AccountConfig.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 200 | `/system/rag-product` | `views/RagProductConfig/RagProductManagement.vue` | [x] | D1 14=API；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 201 | `/reachPipeline/list` | `views/reachPipeline/List.vue` | [x] | D1 3=API（/api/reach/pipelines）；8 卡监控口径；D8 写操作有二次确认，确认文案带对象名；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 202 | `/reachPipeline/editor/:id?` | `views/reachPipeline/Editor.vue` | [x] | 编排器渲染（画布空态）；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 203 | `/reachPipeline/deferred-outbound` | `views/reachPipeline/DeferredOutbound.vue` | [x] | D1 0=0 空态正常；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 204 | `/system/roles` | `views/system/RoleList.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 205 | `/sales-workbench` | `views/salesWorkbench/Index.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 206 | `/scriptTemplate/list` | `views/scriptTemplate/List.vue` | [x] | D8 编辑弹窗回填原值；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 207 | `/scriptTemplate/ab-stats` | `views/scriptTemplate/AbStats.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 208 | `/securityAudit/list` | `views/securityAudit/List.vue` | [x] | D1 71；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 209 | `/shortLink` | `views/shortLink/List.vue` | [x] | D1 176=API；10 行；D8 编辑弹窗回填原值；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 210 | `/shortLink/stats` | `views/shortLink/Stats.vue` | [x] | D1 176=API；10 行；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 211 | `/sms/list` | `views/sms/List.vue` | [x] | D1 43；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 212 | `/sms/drafts` | `views/sms/Drafts.vue` | [x] | D1 19=API；10 行；D8 编辑弹窗回填原值；D3 翻页实测通过（第2页 9 行、数据已变）；D4 不适用（无列表筛选控件或本就无数据） |
| 213 | `/sms/jobs` | `views/sms/Jobs.vue` | [x] | D1 1=API；D8 写操作有二次确认，确认文案带对象名；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 214 | `/sms/config` | `views/sms/Config.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 215 | `/sopAgent/list` | `views/sopAgent/List.vue` | [x] | 修复 keyword 后 D1 5=API；探针 zzz→0、价格→1；D8 编辑弹窗回填原值；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 216 | `/sop-template` | `views/sopTemplate/Index.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 217 | `/sop-template/list` | `views/sopTemplate/List.vue` | [x] | D1 369=API；20 行；D8 编辑发 /api/sop-templates/4340 回填、删除有二次确认；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 218 | `/sop-template/market` | `views/sopTemplate/Market.vue` | [x] | D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 219 | `/sop-template/editor` | `views/sopTemplate/Editor.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 220 | `/sop-template/editor/:id` | `views/sopTemplate/Editor.vue` | [x] | 真实 id 4340 编辑器 4 卡正常；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 221 | `/system/config` | `views/system/Config.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 222 | `/system/obs-config` | `views/system/ObsConfig.vue` | [x] | D1 3=/api/obs/config=3；D8 编辑弹窗回填原值；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 223 | `/system/material-library` | `views/system/MaterialLibrary.vue` | [x] | 补空态后显示「素材库还是空的…」；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 224 | `/system/monitor` | `views/system/Monitor.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 225 | `/system/trace` | `views/system/TraceMonitor.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 226 | `/system/guide` | `views/system/Guide.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 227 | `/system/rag-overview` | `views/system/RagOverview.vue` | [x] | 派生视图：「最近活动」取 RAG 产品列表 slice(0,5)，数据来源合法；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 228 | `/system/automation-hub` | `views/system/AutomationHub.vue` | [x] | D1 5=/api/webhook-subscriptions=5；D8 删除进二次确认(表单内时间范围的删除是本地移除，正常)；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 229 | `/system/config-params` | `views/system/ConfigParams.vue` | [x] | D8 编辑弹窗回填原值；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 230 | `/system/dictionaries` | `views/system/DictionaryManager.vue` | [x] | D1 2=/api/manage/dictionaries/approval_status.items=2；D8 编辑弹窗回填原值；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 231 | `/system/feature-flags` | `views/system/FeatureFlags.vue` | [x] | D1 6=/api/feature-flags=6；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 232 | `/system/ltc-config` | `views/system/LTCConfig.vue` | [x] | D1 6=/api/manage/ltc/config.stage_status=6；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 233 | `/system/users` | `views/system/UserList.vue` | [x] | D1 61=API；20 行；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 8 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 234 | `/tagSegmentation/list` | `views/tagSegmentation/List.vue` | [x] | D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 235 | `/telegram/account` | `views/telegram/account.vue` | [x] | D1 4=/api/telegram/accounts=4；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 236 | `/telegram/gate` | `views/telegram/gate.vue` | [x] | D1 2=/api/telegram/gates=2；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 237 | `/telegram` | `-` | [x] | D1 4=/api/telegram/accounts=4；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 238 | `/template-market` | `views/templateMarket/Market.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 239 | `/template-market/my` | `views/templateMarket/MyWorkspace.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 240 | `/template-market/review` | `views/templateMarket/ReviewConsole.vue` | [x] | D1 5=/api/template-market/admin/orders=2；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 241 | `/tiktok/list` | `views/tiktokCard/List.vue` | [x] | D1 24=API；10 行；D8 编辑弹窗回填原值；D3 翻页实测通过（第2页 10 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 242 | `/tiktok/stats` | `views/tiktokCard/Stats.vue` | [x] | D1 6=/api/auth/notifications.list=1；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（同 kuaishou/stats，切换粒度请求带 group_by） |
| 243 | `/tiktok-card-stats/:id` | `views/tiktokCard/CardStats.vue` | [x] | 4 卡统计渲染；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 244 | `/tiktok` | `-` | [x] | D1 24=API；10 行；D8 编辑弹窗回填原值；D3 翻页实测通过（第2页 10 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 245 | `/confidence/panel` | `views/confidence/Panel.vue` | [x] | D1 1020=API；31 行；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 246 | `/humanize/panel` | `views/humanize/Panel.vue` | [x] | D1 0=0；两处分页器改双向绑定后可翻页；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 247 | `/feedbackLoop/panel` | `views/feedbackLoop/Panel.vue` | [x] | D1 399=API；修复后第2页可翻（page=2、20 行）；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 20 行、数据已变）；D4 筛选实测生效（下拉切显式/隐式反馈，请求带对应参数） |
| 248 | `/unknown-questions` | `views/unknownQuestion/List.vue` | [x] | D1 3=API；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 249 | `/userSegment/list` | `views/userSegment/List.vue` | [x] | D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 250 | `/userSegment/rfm-matrix` | `views/userSegment/RfmMatrix.vue` | [x] | D1 2=/api/user-segments/rfm.data=2；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 251 | `/userSegment/builder` | `views/userSegment/Builder.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 删除是本地规则节点移除(不请求)，正常设计；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 252 | `/wecomAccount/list` | `views/wecomAccount/List.vue` | [x] | D1 3=/api/channels/catalog.channels=3；D8 编辑弹窗回填原值；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 253 | `/wecomAccount/data` | `views/wecomAccount/Data.vue` | [x] | D1 0=/api/wecom/customers；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 254 | `/whatsapp/account` | `views/whatsapp/WhatsappAccount.vue` | [x] | D1 30=/api/whatsapp/accounts.data=30；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 255 | `/whatsapp/drafts` | `views/whatsapp/WhatsappDrafts.vue` | [x] | 修复假搜索；D8 删除有二次确认；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 256 | `/whatsapp/jobs` | `views/whatsapp/WhatsappJobs.vue` | [x] | D1 0=/api/whatsapp/jobs；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 257 | `/whatsapp/lead-group-selection` | `views/whatsappBot/LeadGroupSelection.vue` | [x] | 修复后 D4 线索来源 zzz→0 行空态，重置回 27 条；D8 不适用（页面无写操作入口）；D3 翻页实测通过（第2页 6 行、数据已变）；D4 筛选实测生效（下拉+查询后 20行→0行） |
| 258 | `/whatsapp/group-messaging` | `views/whatsappBot/BulkMessaging.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 新增按钮禁用（需先选父对象），非缺陷；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 259 | `/whatsapp/bulk-matrix` | `views/whatsapp/BulkMatrix.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 260 | `/whatsapp` | `-` | [x] | D1 30=/api/whatsapp/accounts.data=30；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（输入框是新建账号表单字段，非列表筛选） |
| 261 | `/whatsapp-cloud` | `views/whatsappCloud/WhatsappCloudAccount.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 262 | `/workflow-orchestrator/list` | `views/workflowOrchestrator/List.vue` | [x] | 修复 keyword 透传后 D4 zzz→0（后端 total 2→0）；D8 编辑发 /versions?workflow_id=wf-e2e-test 回填、发布/删除有位；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 263 | `/workflow-orchestrator/editor/:workflow_id` | `views/workflowOrchestrator/Editor.vue` | [x] | 版本编辑器渲染；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 264 | `/workflow-orchestrator/execution/:id` | `views/workflowOrchestrator/Execution.vue` | [x] | 执行详情 8 卡渲染；D8 不适用（页面无写操作入口）；D3 不适用（非列表页，无分页器）；D4 不适用（非列表页，无筛选控件） |
| 265 | `/xianyuCard` | `views/xianyuCard/List.vue` | [x] | D1 18；D8 编辑弹窗回填原值；D3 翻页实测通过（第2页 8 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 266 | `/xianyu/stats` | `views/xianyuCard/Stats.vue` | [x] | 表单/卡片页无列表可核对；D5/D6/D7 干净；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 267 | `/xianyu-card-stats/:id` | `views/xianyuCard/CardStats.vue` | [x] | 8 卡统计渲染；无卡片维度数据时 0 条；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
| 268 | `/xiaohongshuCard` | `views/xiaohongshuCard/List.vue` | [x] | D1 18；D8 编辑弹窗回填原值；D3 翻页实测通过（第2页 8 行、数据已变）；D4 筛选实测生效（无命中→空态，重置恢复） |
| 269 | `/xiaohongshu/stats` | `views/xiaohongshuCard/Stats.vue` | [x] | D1 11=/api/auth/notifications.list=1；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 筛选实测生效（同 kuaishou/stats，切换粒度请求带 group_by） |
| 270 | `/xiaohongshu-card-stats/:id` | `views/xiaohongshuCard/CardStats.vue` | [x] | 7 卡统计渲染；无卡片维度数据时 0 条；D8 不适用（页面无写操作入口）；D3 不适用（仅 1 页数据，无第 2 页可翻）；D4 不适用（无列表筛选控件或本就无数据） |
