# UI 拟人点验台账（2026-12-06）

环境：前端 `127.0.0.1:8211` → 后端 `127.0.0.1:8204`（容器 mtk-user-server-dev）→ `mtk-postgres/user_db`
身份：`uit_admin` / `test1234`（role=admin，tenant_id=1），真实口令登录
浏览器：ego lite，页面级 error/unhandledrejection/console.error 采集器 + CDP Network 非 2xx 采集

| # | 路由 | 结果 | 证据 | 备注 |
|---|---|---|---|---|
| 1 | `/setup` | `[~]` | 访问后被守卫重定向 `#/login`，提示「系统已初始化，请直接登录」 | 已初始化实例不进入安装向导，属设计内 |
| 2 | `/login` | `[x]` | 空提交 → 行内「请输入用户名/请输入密码」；错口令 → toast「用户名或密码错误」+ console.error 业务日志；连续失败 → 「尝试次数过多」；正确口令 `uit_admin/test1234` → 落 `/messageHub/list` | 校验、限流、登录态全通 |
| 3 | `/help-center` | `[x]` | 搜索「发票」→ 只剩 1 条；分类「物流」→ 只剩物流；「全部」复原；点文章 → 详情 + 「返回列表」；搜 `zzz` → 「暂无公开文章」 | 无 console 错误、无非 2xx |
| 4 | `/chat/embed/default` | `[~]` | 渲染客服挂件；显示「缺少渠道识别码（X-Channel-Identify-Code 或 ?identify_code=）」，有「重试」；Network `401 /api/chat/public/sessions/recent-closed`、`/agents/available` | URL 无 channel_ref 时后端 fail-closed（已删除 default 回落），设计内 |
| 5 | `/chat/embed/:channel_ref` | `[~]` | 传真实 UUID / 识别码均显示「渠道识别码无效」；库中 `chat_channels.linked_account_id` 全为 NULL、无识别码绑定 | 无可用渠道，属数据前置缺失；待用 /chatChannel 页建渠道后回补 |
| 6 | `/` | `[~]` | Layout 根路径，redirect `/messageHub/list`，落地正常 | 设计内重定向 |
| 185 | `/messageHub/list` | `[x]` | 刷新统计、推送消息（弹窗空提交 → 「请输入账号 ID」「请输入消息内容」；取消关闭）、搜索「通知」（共 785 条）、重置、分页第 2 页（20 行）、详情（消息详情弹窗）、标记已读（toast「已标记为已读」） | 关闭后 DOM 残留 `.el-dialog` 但 0 可见、0 focus-trap，无副作用；CDP 采集 0 error |
| 124 | `/geo-tools/keyword-mining` | `[x]` | 空种子词点「挖掘关键词/抓取下拉词/组合长尾词/查询」均 toast「请先填写种子词」；5 个搜索引擎切换正常；表格 20 行；「语义扩展」「话题聚类」为行内按钮（20 个同名，属表格行操作） | 0 console error、0 非 2xx |

## 环境变更（2026-12-06 14:00）
- `tenant_modules` 中 `geo` / `analytics` / `browser-automation` 原为 `disabled`，导致其下 60+ 路由全部被模块闸重定向到 `/module-market`。
- 经测试授权，将三者置为 `active`（source=gift），使页面可真正点验。**收尾需还原**。
| 115 | `/geo-tools/audit-center` | `[x]` | 「开始体检」「查询」空提交 → toast「请填写 URL 或正文」；行内「详情」打开弹窗；「报告」打开 blob 新标签页（已拦截关闭）；「开始对比」可用；表格 7 行 | 单页无分页按钮，属页数不足；0 error、0 非 2xx |
| 116 | `/geo-tools/brand-config` | `[x]` | 页面即「AI 爬虫访问文件」：域名输入框默认 `example.com`；「llms.txt 预览 / robots.txt 预览 / 生成预览」均能产出内容；页首声明「只生成文件预览，线上文件与合规性尚未验证」 | 设计为预览页，无表格/表单标签；0 error、0 非 2xx |
| 117 | `/geo-tools/seo-infra` | `[x]` | 三个 tab「llms.txt v2 / robots.txt / sitemap.xml」逐个切换均正常渲染 | 0 error、0 非 2xx |
| 118 | `/geo-tools/pusher-config` | `[x]` | 「+ 新增平台」→ 弹窗「新增平台」；「编辑」→ 弹窗「编辑平台」；「删除」→ 确认框（按危险动作规约仅打开后取消，未真实删除）；1 行数据 | 0 error、0 非 2xx |
| 119 | `/geo-tools/site-config` | `[x]` | 「+ 新增站点」→ 弹窗「新增站点」；「编辑」→ 弹窗「编辑站点」；「删除」→ 确认框（仅打开后取消）；1 行数据 | 0 error、0 非 2xx |
| 120 | `/geo-tools/schema-templates` | `[x]` | 「+ 新增模板」→ 弹窗「新增模板」；表为空（空态） | 0 error、0 非 2xx |
| 121 | `/geo-tools/competitors` | `[x]` | 「+ 新增竞品」→ 弹窗「新增竞品」；「按 优先级 排序」可点；「编辑」→ 弹窗「编辑竞品」；「删除」→ 确认框（仅开不删）；5 行 | 0 error、0 非 2xx |
| 122 | `/geo-tools/config` | `[!]` | 「保存配置」→ toast「配置已保存」；「+ 优势/+ 竞品/+ 负面词」均可加；「优化配置」首次 43s 后 200 空响应，二次 502 `UPSTREAM_FAILURE_5005` | **阻塞项（外部依赖）**：上游 LLM `deepseek-v4.1-flash-1017` 返回 429 `rate_limit_exceeded`，两路 fallback 均失败。非代码缺陷，但 43s 同步等待无任何进度反馈，属 UX 待改；记录为待办 |
| 123 | `/geo-tools/autopilot` | `[x]` | 「一键启动」初始 disabled，填关键词后转可点（拦截正确）；「增加/减少数值」步进正常；「详情」内联展开步骤链（含「查看关键词/查看文章」） | 0 error、0 非 2xx |
| 125 | `/geo-tools/content-creation` | `[x]` | 「+ 优势」可加；「生成内容」空提交 → toast「请填写关键词与品牌名称」；「批量生成（0/20）」无选中行时 disabled（点击超时属预期） | 0 error、0 非 2xx |
| 126 | `/geo-tools/content-optimize` | `[x]` | 「粘贴文本 / 从历史文章选择」两种入口可切换；「优化内容」空提交 → toast「请先输入或选择文章内容」；「优化前评分」为空态占位 | 0 error、0 非 2xx |
| 127 | `/geo-tools/site-publish` | `[x]` | 修复后：「仅导出」→「已导出 25 篇」；「仅部署」→「部署成功」；「🚀 一键全链路」→「全链路完成！」；远端裸仓库确认收到 25 篇文章 | **本轮修复 3 处**：①`gitDeployEnv` 未设 `GIT_AUTHOR_*`/`GIT_COMMITTER_*`→容器/服务器无全局身份时 commit 必报 128；②push 硬编码 `main`→仓库默认 `master` 报 `src refspec main does not match any`，改为 `HEAD:<symbolic-ref>`；③错误文案只回 `exit status 1`，改为附带 git stderr 摘要 |
| 128 | `/geo-tools/push-center` | `[x]` | 平台 tab「百度 / IndexNow / Google」可切换；「🚀 推送」空提交 → toast「请先粘贴要推送的 URL（每行一个）」 | 0 error、0 非 2xx |
| 129 | `/geo-tools/platform-publish` | `[x]` | 「刷新」可用；「配置账号」→ 弹窗「配置 GitHub README Token」；「测试发布」→ 明确提示「未配置 GitHub 凭证…」（400，属设计内）；「无需配置」标签正确；「执行发布」无选中项时 disabled | 400 为凭证缺失的业务拒绝，提示可照做 |
| 130 | `/geo-tools/workflow` | `[x]` | 「新建」建流；6 个工作流切换均加载（5/1/0/6/7/7 步）；「保存」→ toast「保存成功」；「Run Now」→ toast「工作流已启动」；「↑/↓」「×」可调序删步；「+ 触发器/+ 动作步骤/+ 条件分支」渲染 | **发现体验缺陷（数据侧）**：示例流「客户跟进 SOP」中 `content_gap_fill`(第3步) 依赖 `source_attribution`(第6步)，执行必报「需要上游 source_attribution 结果」。模板本身顺序正确（内容培育在 source_attribution 前），该实例被历史 ↑/↓ 调乱。**待改进**：保存/运行前应校验步骤类型依赖顺序，而不是等到执行才 500 |
| 131 | `/geo-tools/knowledge-base` | `[x]` | 修复后：首屏 **1305ms**（原 5181ms）、表格 **20 行**（原 660）、DOM **791 节点**（原 21234）；分页「共 660 条」可翻页；搜索「归因模型」→ 「共 12 条」且页码自动回到 1；「上传文档」唤起文件选择器；「抽取实体」「删除」可用 | **本轮修复**：该页无分页，660 条一次性全量渲染，DOM 21234 节点、首屏 5.2s。已加前端分页（20/50/100 可切），并让搜索/刷新后重置到第 1 页 |
| 132 | `/geo-tools/entity-graph` | `[!]` | 361 实体分页 20/页正常；选中实体后「生成 JSON-LD Schema」转可点；关系图显示「关联 ? ? ?」（关系未落库）；点生成后**预览区始终为空、无任何提示** | **缺陷**：`POST /api/geo/content/schema` 在本机 **>12s 无响应**（`GenerateJSON` 内置 3min 超时＋上游 429 重试），前端 loading 期间无进度也无超时兜底。待修：前端加超时/取消，后端缩短 schema 场景超时 |
| 133 | `/geo-tools/funnel-dashboard` | `[x]` | 指标卡正常（种子词 570559 / 文章 671 / 已部署 25 / 文章→部署 3.7% / 长尾→文章 0.1%）；「刷新」可用；收录表与 AI 引用表显示「暂无数据」 | 空态合理（无收录/引用记录） |
| 134 | `/geo-tools/index-tracking` | `[x]` | 「刷新」可用；「一键全量验证」可点；三个 tab「收录列表（25 行探测记录）/ 引用漂移（含「无快照如实报告」说明）/ 引用分析（各关键词计数表）」均正常渲染 | 首次点「引用漂移」偶发 toast「网络连接超时」，复测未复现（tab 本身不发请求，属前序请求抖动）；0 error |
| 138 | `/geo-tools/verification` | `[x]` | 「验证」空提交 → toast「请输入测试问题」；「导入真实结果」→ 弹窗「导入真实探针结果」；「检测负面」无输入时 disabled；「关闭此标签」可用 | 0 error、0 非 2xx |
| 135 | `/geo-tools/visibility` | `[x]` | 「立即探测一轮」「刷新」可用；「按 探针数 排序」「按 品牌命中 排序」可切换；51 行数据 | 0 error、0 非 2xx |
| 136 | `/geo-tools/sov-board` | `[x]` | 「刷新」可用；「按 提及次数 排序」「按 SOV(%) 排序」均可切换；4 行竞品数据 | 0 error、0 非 2xx |
| 137 | `/geo-tools/crawler-stats` | `[x]` | 「刷新」可用；「发起 UA 探测」→ toast「主动 UA 探测已受理，请稍后刷新查看成功记录。此操作不代表外部引擎抓取或收录。」；表格空态 | 0 error、0 非 2xx |
| 140 | `/geo-tools/reports` | `[x]` | 「查询」可用；11 行按日的调用/成本数据 | 0 error、0 非 2xx |
| 143 | `/geo-tools/alerts` | `[x]` | 「刷新」可用；「本页全部确认」→ 确认框；行内「确认」→ toast「已确认」；「删除」→ 确认框（仅开不删）；分页「下一页」可翻；20 行 | 0 error、0 非 2xx |

## 第 2~4 批（顺序逐页，每页独立导航与点击）

| 路由 | 结果 | 证据 |
|---|---|---|
| `/abExperiment/list` | [x] | 22 行；新建/详情/编辑/暂停/删除/开始均有弹窗或确认；toast「操作成功」 |
| `/aiAgent`、`/aiAgent/list` | [x] | 23 行；新建/编辑/禁用/测试/删除弹窗齐全（两路由同一组件） |
| `/aiAgent/integrations` | [x] | OpenAPI 工具集 / 外部 MCP 服务两个 tab |
| `/aiAgent/tools` | [x] | 1 行；「详情」弹窗 |
| `/aiInsightDraft/list` | [x] | 生成草稿 / 草稿详情弹窗 |
| `/aiProductivity/list` | [x] | 空表 + 刷新 |
| `/analytics/cohort-path` | [x] | Cohort 留存 / 行为路径 tab |
| `/approvalTask/list` | [x] | 17 行待审批；「裁决」可用 |
| `/asset-bundle/list` | [x] | 20 行；热启用 toast「已热启用（即时生效…）」 |
| `/asset-bundle/playground` | [x] | 「保存」「▶️ 运行」空提交分别提示「请填写资产 ID / 请输入测试用户消息 / 请先保存资产包」 |
| `/asset-bundle/merchant-new` | [x] | 商户配置话术包弹窗 |
| `/asset-market` | [x] | 查询/我的资产；`403 /api/v1/asset-market/credits` 设计内（平台集成未启用） |
| `/asset-market/my-assets` | [~] | 14 行；「同步」「上报使用」`403 FORBIDDEN_2002` = 「平台集成未启用（设 PLATFORM_ENABLED=true…）」，提示可照做 |
| `/asset-market/sync-log` | [x] | 15 行；返回/查询 |
| `/backup/list` | [x] | 20 行；「创建备份」弹窗、「保存策略」toast「策略已保存」 |
| `/badCase/list` | [x] | 20 行；「补录坏例」弹窗、「导出评测集」可用 |
| `/batchOperation/list` | [x] | 9 行；「详情」弹窗「批量任务执行详情」 |
| `/bridge/extension` | [~] | 「复制」→「已复制：http://127.0.0.1:8211」；扩展包 `404` 属 fail-closed 设计 |
| `/bridge/token` | [~] | 重定向到 `/channels/identify-codes`：桥接凭证并入渠道识别码管理，属设计内整合 |
| `/browser-automation/tasks` | [x] | 20 行；「执行」→ `409 BROWSER_HOST_OFFLINE_8001` 且**弹出「本机 Chrome 未连接」四步指引**（`_silent` 让拦截器不重复弹，页面按 bizCode 分流） |
| `/browser-automation/tasks/create` | [x] | 同组件复用，弹窗正常 |
| `/browser-automation/cron` | [x] | 2 行触发器；「启用」toast「已更新」 |
| `/browser-automation/status` | [x] | 「重置 Host Token」弹确认 |
| `/browser-automation/ego/*`（flows/sessions/executions/runner/assets） | [x] | 新建流程/新建会话/执行详情/签发令牌/撤销 均正常 |
| `/channels/accounts` | [x] | 4 行；新增/编辑账号、「共享上下文与交叉引用」、重置识别码 |
| `/channels/manage` | [x] | 10 行渠道；标签页切换正常 |
| `/channels/identify-codes` | [x] | 「复制」toast「已复制识别码」 |
| `/chatChannel/list` | [x] | 20 行；新建/编辑/安装引导/轮换 Key/重置 Secret/禁用 |
| `/chatChannel/create` | [x] | 同组件复用 |
| `/chatChannel/install-guide` | [x] | 「复制全部」toast「已复制到剪贴板」；白名单保存/挂件预览可用 |
| `/churnPrediction/list` | [x] | **修复**：预测列表 200 行、预警列表 100 行原先都无分页（DOM 5126 节点）。两表各加 20/50/100 分页并随筛选重置页码，现各渲染 20 行、DOM 1337 |
| `/clue/list` | [x] | 10 行；导入/查看/分配/编辑/删除弹窗齐全 |
| `/clue/statistics` | [x] | 7 行统计 |
| `/commerce/operations` | [x] | 操作台表单（减少/增加数值、刷新操作、保存意图） |

## 第 5~9 批（162 条路由的顺序点验）与修复

| 路由 | 结果 | 说明 |
|---|---|---|
| `/agentStatus` 等客服六页 | [x] | 坐席下线返回 `400「还有 1 个未完成的会话，请先处理或转接」`，业务拦截正确 |
| `/dashboardScreen/list` | [x] | 首轮 2 条控制台错误未复现；复测 0 错误、数据完整 |
| `/integration/list` | [x] | 连接测试 `400「API Key 不能为空」`，校验明确 |
| `/kb/connectors` | [~] | 同步 `400「清单 URL 返回 HTML 而非 JSON」`，提示可照做 |
| `/knowledge/crawler-sources` | [~] | 校验 `400「请先放置 hivemtk-verify.txt」`，提示可照做 |
| `/system/obs-config` | [~] | 测试 `400「local 存储目录不存在: https://qiniu.example.com」`，配置问题如实反馈 |
| `/xianyuCard` | [~] | 短链 `400「卡片未配置跳转地址」`，提示明确 |
| `/whatsapp/bulk-matrix` | [~] | 无可用账号时按钮禁用 |
| `/workflow-orchestrator/editor/:workflow_workflow_id` | [!] | **修复 3 处**（见下） |

### 工作流编辑器三处修复

1. **画布被清空（数据丢失级）**：`loadVersions` 用 `versions.find(v => v.status==='draft')` 选版本，而列表只要存在空草稿（用空画布另存产生）就会优先选中它，画布变成「节点 0 · 连线 0」，接着另存又把空定义写成新版本——用户视角即「一保存节点全没了」。改为按「已激活 → 节点多 → 版本新」排序选取。
2. **空画布可另存**：新增前置校验，画布为空时拒绝另存并提示「请先添加节点」，不再把空定义固化成版本。
3. **错误不可读**：`CreateVersion` 对定义校验失败只回「创建工作流版本失败，请稍后重试」。改为透出 `errors.Is(ErrInvalidInput)` 的具体原因，页面现在显示 `workflow definition invalid: node "step-2" has unregistered type "llm"`。

> 附带发现：库里历史测试数据 `wf-e2e-test` v1 使用了后端从未注册的节点类型 `llm`/`reply`（后端仅注册 trigger/action/condition/subflow/ego_run，前端节点面板也只提供这五种）。该脏数据会让每次另存都 400，已在错误提示中如实暴露；数据本身按「不删归属不明数据」原则保留。
