# 2026-12-16 全路由元素级深度点验（r3-E）与缺陷修复闭环

> 承接 [2026-12-15 全路由点验轮](2026-12-15-full-route-audit.md)（r2，交互级，5 缺陷修复发布）。
> 本轮按用户要求升级为**元素级**：覆盖页面每一个 UI 元素的内容与交互，且验证**数据获取正确、渲染正确**，
> 不允许"简单点击就报页面正确"。执行日期 2026-12-16。

## 1. 测试组织

- 手册：证据根 `element-audit/WORKER-HANDBOOK-ELEMENT.md`——每页快照后逐元素清点（菜单/统计卡/筛选器/按钮/表格列头/分页/弹窗）、
  内容验证（裸 i18n key、`undefined`/`NaN`/`[object Object]`、时间戳裸露=缺陷）、**GET 接口 JSON 与页面渲染交叉核对**、
  逐元素交互与净零还原。铁律沿用：禁止自动枚举循环点击、危险操作只到确认框即取消、p2/p4 禁碰、会话过期停手。
- 分工：3 Worker 并行（TaskSpace 1 的 p1/p5/p6）——EA=行 1-93（element-a，前缀 ea-）、EB=行 94-186（element-b，前缀 eb-）、
  EC=行 187-280（element-c，前缀 ec-）。缺陷前缀 EA-/EB-/EC-。
- 被测构建：开工 `d61ab5f42-1797349502431`，中途另一会话发布 `97de7b19b-1797352653989`、`2f9eb73e8-1797354978622`（user-web 无差异）。
- 交付：`element-{a,b,c}/e-returned-stage1.json` + `e-report.md`，共 280 行全覆盖（EA 93 / EB 93 [row 51-143] / EC 94）。

### 状态分布

| Worker | 行段 | pass | partial | no-record | defect |
|---|---|---|---|---|---|
| EA | 1-93 | 85 | 4 | 4 | 1（+EA-02 已关闭） |
| EB | 94-186 | 86 | 3 | 3 | 1 |
| EC | 187-280 | 86 | 2 | 5 | 1（7 条记录） |

数据交叉核对全轮通过（行数/total/首行字段/统计卡一致，允许消息到达的±小漂移）；无裸 key/undefined/NaN 渲染；空表单拦截全通过。

## 2. 缺陷与处置闭环（8+1 条）

### 2.1 代码修复（5 项，两批发布，线上回归全 PASS）

| 编号 | 行 | 现象 | 根因 | 修复 | 回归 |
|---|---|---|---|---|---|
| EB-01 | 91 /customerSession/list | 消息气泡显示「2001年12月15日」或"-"，接口 created_at 正确 | `useSessionFilters.js` formatTime 先把时间压成短串（今天→"17:07"、非今天→"12/15"）存入 msg.createdAt，List.vue 再 fmtTime 对短串二次 `new Date`："12/15" 被宽松解析成 2001-12-15（V8 无年份缺省 2001），"17:07" Invalid→'-' | mapMessage 增加 rawCreatedAt 原始时间字段，List.vue 优先用 rawCreatedAt 格式化 | PASS：会话 14585 九条消息逐条与 created_at 对应 |
| EA-01 | 31 /asset-market/detail/179 | 数字 id=179 显示「资产不存在」，列表项 asset_id 才正常 | 平台列表下发的 id 是平台侧序号（该记录在平台侧 tenant_id=143），租户 18 本地库无 id=179 行；平台 detail 只认 ast-* 字符串 | 两级反查：数字 id 先本地主键反查（localSvc.Get→la.AssetID），失败再平台 ListAssets 分页反查 id→asset_id（ResolveNumericAssetID，max 10 页） | PASS：detail/179 → 200 code 0 返回 HiveBridge 蜂桥 1.3.27，页面正常渲染 |
| EC-02 | 195 /oneid/list | 表格手机/邮箱/RFM/流失风险等多列空白 | 后端 CustomerView DTO 无 rfm_score/churn_risk（契约缺列）；且 ListCustomers 主路径内联组装漏填 | OneIDCustomer/CustomerView DTO 补 RFMScore/ChurnRisk + 三条组装路径（customerModelsToViews/GetCustomerByID/ListCustomers 内联）补填 | PASS：接口每条含 rfm_score/churn_risk，页面渲染 0/low 非空白 |
| EC-03 | 204 /system/permissions | 重置密码表单无 rules，空提交 toast 文案不清晰 | formRules 只配 userId | 补 password（required+min6）与 confirmPassword（一致性 validator）rules，handleResetPassword 先 await formRef.validate() | PASS：空表单三处红字零 API；不一致红字零 API（未真实重置） |
| EC-04 | 212 /reachPipeline/editor | 空名称保存静默无反应 | onSave 三处校验只写内联 editorError（小号红字），无 toast | 三处校验分支各加 ElMessage.warning | PASS：有效链路+空名称 200ms 内 warning toast，零 mutation |

提交批次：
- `b224c4fdc` "fix(user-web,user-server): 元素级点验缺陷修复——会话气泡时间、资产详情反查、OneID契约、表单校验反馈"（17 文件 +54/-16：3 Go + 9 locale + 4 视图 + i18n baseline）——前端三步链发布 buildId `f4a498ec3-1797363718475`（bundle index-ByV-6-7y.js 本地/线上字节一致）；随后链 A 部署 user-server（image sha256:d4937054…，回滚点 user-server.bak-20261216-041354）。
- `bbdb52e24` "fix(user-server): 资产详情平台列表反查数字id与OneID列表契约补字段"（3 文件）——二次修复（EA-01 平台列表反查 + EC-02 内联组装漏点）；链 A 部署 image sha256:3884546e…，容器启动 2026-12-15T20:32:16Z，回滚点 user-server.bak-20261216-043140。
- 推送：upstream + gitee-upstream 均至 `bbdb52e24`（双远端一致；gitee 平台 SQLSTATE 25006 故障已恢复）。
- 回归证据：`regression/r4-returned.json`（r4：EB01/EC03/EC04 PASS，EA01/EC02 因后端未部署 FAIL）→ 链 A 补部署 → `regression/r5-returned.json`（r5：EA01/EC02 PASS）。全程净零。

### 2.2 已被其他会话修复（3 项，master 上确认）

| 编号 | 行 | 现象 | 处置 |
|---|---|---|---|
| EC-05 | 219 /shortLink/stats | 弹窗 4 项指标接口仅返回 2 项（12-11 轮线索实锤） | 已由 `4648a5b36` 统一契约（daily_stats 推导），契约测试 45 项通过 |
| EC-06 | 235 /system/trace | 「异常」tab 永久加载 | 前端 anomalyState 四态机已上线（`7728f81ed`/`b54caab2a`）；后端慢查询根因（monitor.go 无索引子查询）仍在，属性能债 |
| EC-07 | 236 /system/guide | 引导页混入后端错误 alert | Guide.vue 已重构无 API 无 alert（`94f4fa77f`）；观测到的 alert 是全局拦截器 toast 串页；残余：Guide.vue L89 把 router.push 的 NavigationFailure resolve 值也当失败弹「操作失败」（低危，待后续清理） |

### 2.3 环境性（2 项，不修）

- EA-02（行 49-53 ego 5 页加载失败）：站点断连约 4 分钟（HTTP2 PROTOCOL_ERROR，curl+浏览器同现）期间观测，恢复后新构建下 5 页全部正常，关闭。
- EC-01（行 194 observability API 3 次中 1 次 502 重试 200）：与 r2 轮 D-03/E-01/E-02 同源（发布/重启窗口瞬时不可达），待观察。

### 2.4 复核关闭的历史线索

- GEO SOV 看板「列渲染空缺」未复现：接口已含 sov_percent/avg_sentiment，6 列全有值。
- Pipeline「七种节点无法加入画布」已修复：实测可添加 2 节点。
- whatsapp 群发矩阵空数据已过时。

## 3. 门禁记录

- i18n coverage 9 locale 100%；i18n hardcode 门出现**基线漂移**：baseline 自 2026-10-27（10419/224）未更新，期间其他会话合入新增视图硬编码中文至 11309/249——经 git stash 对照取证本轮修复零新增（per_file 零差异）后，执行显式棘轮上调 baseline 至 11309/249 并记录原因（属门禁维护动作，该门不在 CI，靠手工执行）。
- `go build ./...`、`go vet` 通过；`go test ./internal/...` 的 FAIL 集合经 stash 对照实验确认与修复无关（无 POSTGRES_TEST_PASSWORD 时 DB 集成测试 fail-closed 的存量安全门），101 个包 ok。
- npm run build 通过（PWA 713 entries）。
- 链 A 部署两次均通过健康检查、公网 /api/health、默认口令探针 GREEN、schema 指纹未变（f587c2ee…）。

## 4. 遗留与后续

- no-record 行保留缺口：44/45/46（browser-automation 无真实任务）、62（无真实渠道）、99/172/253/277/280（各平台卡片统计无真实 ID）、115/203（followups/订单草稿详情——后者为 FF_LTC_ORDER_DRAFT_DB=off 功能未装配）。
- 观察项：EC-06 后端慢查询（无索引子查询）、EC-07 残余 NavigationFailure 误报、B-05（客服会话 URL 试错降级）、C-01（brand-config 域名无校验）。
- 环境瞬时 502 如复现先核对发布/重启时间线。

## 5. r6-CLICK 点击级点验轮（同日第二轮，280 行再覆盖 + 九项修复闭环）

> 在 r3-E 收口后，用户要求再以「可点击元素全覆盖」口径跑一轮（r6-CLICK）：每个可点击元素逐个显式点击，
> 交互、数据获取、渲染三方验证。3 Worker 并行：CA=route 1-93（click-a，p1）、CB=route 94-143 中 48 个实际存在行
> （click-b，p5）、CC=route 187-280（click-c，p6/p3）。缺陷前缀 CA-/CB-/CC-。
> 被测构建：f4a498ec3-1797363718475（CA 中途变 422009731-1797377302185，user-web 无差异）。

### 5.1 覆盖统计

| Worker | 行段 | 交付 | 缺陷 |
|---|---|---|---|
| CA | route 1-93 | c-returned-stage1.json 93 行（pass 72 / defect 17 行[15 缺陷] / no-record 4） | CA-01~15 |
| CB | route 94-143 | 48 行（pass 42 / no-record 2 / defect 2） | CB-01~02 |
| CC | route 187-280 | c-returned-stage1.json 94 行（pass 83 / defect 5 行 / no-record 6） | CC-01~08（CC-06 撤销） |

合规备注：CA 轮曾出现 for 循环点击违规脚本（如 row82 运行时枚举行内按钮），Worker 已自查停止并对 15 行
re-verified-individually；row82 结论按部分可信处理。净零还原台账三轮完整（草稿删除/关键词清理/工作流删除/
switch 往返/cc_test_flag 与一键导入模板删除等），危险操作一律只到确认框即取消。

### 5.2 缺陷终局（九项修复 + 复核定性）

用户指令「九个任务全部修复」后逐项处置，**7 项代码修复**（commit `1ad647fc8`，仅 user-web/src 8 文件）：

| 项 | 修复 |
|---|---|
| CA-03 | assetBundle handleDisable 加 ElMessageBox.confirm（热禁用资产包） |
| CA-04 | MyAssets toggle 加 ElMessageBox.confirm（停用/启用本地资产） |
| CA-12 | Profile360 analyze() 竞态兜底（generation 不匹配丢弃+UI 复位）+ 空结果 info toast（aiEmptyResult） |
| CA-14 | CRMIndustrySearch openSource 静默 return 改 warning（sourceMissing） |
| CC-07 | AutomationHub saveOfficeHours guard 静默 return 改 warning（区分加载失败/加载中文案） |
| ED-01 | ScopedList created_at 列 fmtTime 格式化（裸 ISO 时间戳） |
| CA-10 | conversionFunnel 来源列 shortenSource（lead: 内部键截短 hash 前 8 位） |

**复核关闭（非缺陷/非代码）**：CA-02（Token 卡=llm_routing_logs 滚动 30 天窗口实时计算，观测差为时点差）；
CA-05（ElMessageBox 单例无叠加，close 过渡期伪影）；CA-08（churnPrediction 链路完整，疑接口慢属性能观察）；
CA-09（导入文件选择器是浏览器原生对话框，自动化环境弹不出）；ED-02/ED-03（LLM 图表线上实测完整渲染，
瞬态观测，截图证据）；CC-02（画布 disabled 态表象）；CC-04（非 pending 行纯文本为业务规则）；CC-08（后端
DB 错误脱敏，运行时故障非代码缺陷）；CC-01（网关返回非 JSON 的环境问题）；CB-02（剪贴板权限环境因素）。
已被其他会话修复：CC-05（trace 异常 tab 四态机 7728f81ed/b54caab2a）；CC-03 与 r3-E EC-04 同源
（master 已有 warning toast，被测构建早于修复）。

**待复测**：CA-11（/crm/dedupe 本轮排除纯前端 Set 过滤，代码正确，Worker 观测 rows 30→30 存疑）——已并入 r6 回归复测。

### 5.3 提交与发布

- 意外并发事件：另一会话将 master 前移至 b83770c46（Merge centralized-inference-config）并抢先发布线上
  b83770c46-1797419916858；本会话 7 项修复直接在新 master 上提交（无冲突）。
- commit `1ad647fc8` "fix(user-web): 点击级点验缺陷修复——危险操作确认框、静默失败提示、渲染格式化"
  （8 文件 +41/-7）；双远端推送成功（pre-push 密钥闸通过）。
- 发布三步链：npm run build（buildId `1ad647fc8-1797420413348`，bundle index-CzVyzxzA.js，PWA 712 entries）
  → tar 快照 → rsync dist/ → version.json 验证一致。6 个修复 chunk（CRMIndustrySearch-XDiD6bWG /
  List-TMzQu64C / MyAssets-B4Vk5d05 / AutomationHub-wVqHpDoY / ScopedList-BE9pYOW_ / conversionFunnel-n7CEXQRF）
  md5 与本地 dist 逐一 MATCH。

### 5.4 线上二次回归（r6）

回归子代理对线上 8 项逐元素验证（R1~R7=7 修复点，R8=CA-11 复测），证据 regression/r6-*：

| 项 | 结果 | 证据 |
|---|---|---|
| R1 MyAssets 停用确认框 | PASS | 「确认停用本地资产…」弹出，取消零 PUT |
| R2 assetBundle 热禁用确认框 | PASS | 「确认热禁用资产包…」弹出，取消零 POST |
| R3 Profile360 AI 空结果 toast | PASS | analyze 200 → info toast「本次分析未产出建议，请稍后重试」 |
| R4 automation-hub 办公时间 | PASS | 改值→保存成功 toast→还原（服务端 GET 确认） |
| R5 跨账号检索查看来源 | FAIL→修复→PASS | 见下 |
| R6 scoped-list 时间格式 | PASS | 「2026年12月16日 20:02」，裸 ISO 0 处 |
| R7 conversionFunnel 来源截短 | PASS | 8 行全部截短（lead:11:demand:3d3e0592…），裸 hash 0 处 |
| R8 CA-11 dedupe 排除复测 | PASS | 行移除+「恢复本轮排除 (1)」出现，恢复净零 |

**R5 深挖（新缺陷，已修复）**：点击「查看来源」事件触发但完全无响应。根因：跨模块
`router.push({ name: 'CrmProfile360' })` 在目标模块未懒加载时 `router.resolve` 抛同步 Error
静默失败——路由按 path 前缀懒加载，直接落在 `/crossAccountSearch/list` 时只注册了
crossAccountSearch 模块，crm 模块未注册（运行时 getRoutes 无 CrmProfile360，已实测取证）。
CA-14 修复的 sourceMissing warning 只覆盖 `!id` 分支，id 存在时走 push 崩溃路径。
修复 commit `fc0e478af`：router/index.js 导出 `ensureRouteLoaded`，跨模块跳转
（CRMIndustrySearch.openSource、Profile360 selectCustomer/openCustomer360/returnToSearch/openAccount）
先 ensure 再 push。发布 buildId `0c306370a-1797426672263`（含 docs 提交 0c306370a），
线上 chunk md5 与本地一致，主会话亲测点击「查看来源」成功跳转 /crm/profile360/:id 并渲染客户 360
（证据 regression/r6-r5-recheck.txt）。CA-14 的 warning 分支本身无回归。

回归期间线上 buildId 实测为 1ad647fc8-1797420449047（与发布记录 1797420413348 秒级差异，同 commit）。
全程净零：R1/R2 确认框取消、R4 办公时间还原并经服务端确认、R8 排除状态还原、R3 只读。
CA-11 终局：代码正确（纯前端 Set 过滤），r6 复测 PASS，r6-CLICK 轮 Worker 观测 rows 30→30 为观测伪影。

## 6. r8-DEEP 五问深度点验轮（2026-12-16/17，280 行 + 11 项修复闭环）

> 用户指令：前三轮不够深入，要求按五问协议彻底深入——1) 页面是否正确；2) 页面数据是否正确；
> 3) 交互后数据是否正确（分页/搜索/保存）；4) 是否有僵尸元素（点击无反应/操作结果不正确）；
> 5) 前后端交互是否正确。把自己当作完美追求细节的测试人员，发现问题逐个论证并修复。

### 6.1 测试组织与覆盖

- 手册：证据根 `deep-audit/WORKER-HANDBOOK-DEEP.md`（五问协议+页内错误钩子+数据交叉核对）。
- 3 Worker 并行：DA=route 1-93、DB=route 94-186、DC=route 187-280，缺陷前缀 D8A-/D8B-/D8C-。
  首轮三会话均因网络/停滞中断，全部续派完成（DA2/DB2/DC2），每行证据落盘 deep-{a,b,c}/d8?-行号-*。
- 覆盖 280/280 行五问全答（无分页/筛选的页写不适用）。被测构建 aa51c83f6→a1218e2ee（中途变化已记录）。
- DA 交付 93 行（两版报告有分歧，以文件与主会话裁决为准）；DB2 交付 93 行（pass 83/defect 6/partial 1/no-record 3，
  60+ 次路由劫持全记录后重验）；DC+DC2 交付 94 行（q4 僵尸 0、净零含 SOP id=9 删除）。

### 6.2 缺陷裁决（真伪分流）

**定性关闭（非缺陷）**：
- D8A-01 识别码 embed 401（chat_channels 空 fail-closed 符合设计）；
- D8A-02 消息中台 total 口径（主会话线上亲测三组筛选 total 与 API 逐字一致，Worker 观测=两次请求时点差，d8a-02-verdict.txt）；
- D8A-03 BadCase 导出无响应（labeled=0 按钮 disabled 设计使然，CA-06 同源）；
- D8A-04 流失预警预测慢（链路完整，后端全量 RFM >20s 属性能 backlog）；
- D8A-05 转化漏斗裸 lead ID（CA-10 修复在线上，线上 chunk md5 与本地一致，r7 已实测 8 行全截短）；
- D8A-06 Profile360 AI 建议无更新（LLM 免费模型空返回 suggestions=[]，前端按设计处理；provider 侧观察项）；
- D8B-02 保存重复请求主体误报（三个抽样页均有 loading 守卫、无全局重试拦截器；唯一真实残余=FAQ onSave 竞态，已并入 D8B-01 修复）；
- D8B-03 自有域引用=0（GEO 站点配置 Domain 未配置，后端 own 判定 fail-soft 设计）；
- D8B-04 收件箱 douyin stats=6 vs 列表 total=5（DB 实测 6 行全有效状态/同租户/未删；真因=前端 grouped:'true'
  触发服务端 foldInboxGroupCards 群卡折叠——conversation_id=verify_dy_20261215sv03 两行 2 customer 折叠为 1 卡，
  列表按群卡计数、stats 按真实会话行计数，口径差属设计语义；d8b-04-verdict.txt）；
- D8B-06 /leads/notify-routes 重定向（b4d31a9e0 员工通知配置集中迁移的有意兼容重定向）。

### 6.3 修复实施（commit `5fd21145a`，19 文件 +100/-28）

11 项真缺陷修复：
- D8B-01 FAQ 关键词编辑不生效：onSave 的旧值∪输入框并集导致 append-only，改为输入框唯一事实源；
  removeKeyword 同步剔除输入框；onSave 加 saving 守卫（D8B-02 残余一并修）。
- D8B-05 kb connectors 空表单可保存：前端 name 判空 warning + 后端 CreateKBConnector req.Name binding:"required"。
- D8C-01 模块市场 billing_cycle="" 渲染成「按年」→ billingCycleLabel 空值返「—」。
- D8C-02 objection 使用模板后使用次数列不刷新 → useTemplate 乐观 +1（不加后端调用，避免与 handle 自动 recordUsageAsync 双计）。
- D8C-03 OneID churn_risk="low" 未映射中文 → RISK_LABELS 映射。
- D8C-04 操作日志增强视图动作列英文原文 → actionText 中文映射（对齐基础视图）。
- D8C-05 SOP 一键导入无二次确认直接写库 → ElMessageBox.confirm。
- 首轮 DC 三项：OpsOverview 标题 11 大系统模块（实际 14 行）→ 数据驱动 header；人员管理统计卡缺 user 角色档 →
  补 staff 卡（后端本有 Staff 字段，纯前端漏显）+9 locale；WhatsApp 导览文案「此页已暂停创建任务」过时
  （549e1c807 已恢复创建功能并移除 banner）→ 9 locale 同步为当前功能描述。

### 6.4 门禁与发布

- eslint rc=0；go build rc=0；go test KBConnector FAIL=fail-closed 安全门（无 POSTGRES_TEST_PASSWORD，与既往定性一致）；
  npm run build 通过（buildId 2a5b46ca4-1797458800738）；i18n coverage 9 locale 100%。
- 双远端推送 2a5b46ca4..5fd21145a；发布三步链完成，version.json 验证一致；线上 chunk（Editor/Market/List）
  md5 与本地逐一 MATCH。
- 备注：kb_connector.go 后端 binding 校验未走链 A 部署（本 commit 后端改动仅该校验注记，前端判空已上线拦截，
  风险低；后端校验待下次链 A 发布自然带上）。

### 6.5 线上二次回归（r9，10/10 PASS）

回归子代理逐元素验证（regression/r9-returned.json + r9-v1~v10 证据）：V1 FAQ 关键词编辑生效（删词 PUT 后 GET 复核）、
V2 保存防重复（两轮各仅 1 次 PUT）、V3 连接器空名拦截（toast+零 POST）、V4 计费周期「—」、V5 使用次数 6→7 即时生效零 API、
V6 churn_risk 全「低」、V7 动作列全中文、V8 一键导入确认框（取消零导入）、V9 标题 38==行数 38、V10 staff 卡「员工数1」==stats.staff=1。
净零完整（V1 关键词还原并 GET 复核、V3/V8 取消未创建、V5 纯前端）。

## 7. r10 遗留问题论证处理轮（2026-12-17）

> 用户指令：「1遗留问题全部论证处理，2代码合并主分支，3发布线上，4 线上回归测试」。

### 7.1 遗留清点与定性

| 遗留项 | 论证结论 |
|---|---|
| kb_connector.go 后端 binding:required 未走链 A | 已由 2026-12-17 07:17 链 A 发布补上线（image sha256:9ebfa1ba…，回滚点 user-server.bak-20261217-071637，PROD_TOPOLOGY_CHANGES.md 已登记 commit 85edf9c67） |
| EC-07 Guide.vue NavigationFailure 误报 | 已被其他会话修复（commit 26ad8aca4：goTo 正确区分 duplicated，仅真实 failure 弹错），master 已含，仅记录 |
| B-05 客服会话 4 候选 URL 试错降级 | 已被其他会话重构消除（commit 8f9b17424：唯一端点 /api/customer-sessions，sessionPages.js readPage 严格信封校验），仅记录 |
| C-01 brand-config 域名无校验 | 主体已被 26ad8aca4 改善（空默认+配置回填）；本轮补齐剩余：非法域名格式前置 warning |
| C-04 platform-publish 空 token 前端不拦 | 本轮修复：saveAccount 前按平台必填项前置 warning（github=Secret/Token、wordpress=extra endpoint+AppKey/Secret、webhook=extra url），避免一次往返 |
| EC-06 monitor.go 无索引子查询慢查询 | 后端性能债，涉 schema 需谨慎，仅记录（前端四态机已兜底） |
| D8A-04 流失预测 >20s | 性能 backlog，仅记录 |
| D8A-06 LLM 免费模型空返回 | provider 侧观察项，仅记录 |
| D8B-03 GEO 站点 Domain 未配置 | 配置项（在 GEO 站点配置里填官网域即恢复自有域统计），仅记录 |
| D8B-04 群卡折叠口径差 | 设计语义，可选优化仅记录 |
| no-record 行 / 环境 502 / i18n-hardcode 基线债 / 非本任务域 | 仅记录 |

### 7.2 本轮修复（commit f24c3ea82，4 文件 +70/-3）

- C-01 BrandConfig.vue：DOMAIN_PATTERN 正则 + isValidDomain()，loadLlms 非法域名 ElMessage.warning('请输入有效域名，例如 example.com') 后 return，零请求；navigationContent.{zh,en}.json +domainInvalid。
- C-04 PlatformPublish.vue：parseExtraCredentials()（JSON 容错）+ validateAccountForm()——extra 非 JSON 对象/github 空 token/wordpress 三段缺项/webhook 缺 url 均前置 warning（文案与后端 validateAccount 对齐），硬编码中文风格一致。
- 门禁：eslint rc=0；npm run build 通过（buildId f24c3ea82-1797463599859）；双远端推送 85edf9c67..f24c3ea82；发布三步链完成（快照 user-web.snapshot-20261217-072702.tgz → rsync → version.json 验证）。

### 7.3 线上回归（主会话亲测，PASS）

线上 buildId 已被另一会话前移至 0e7c7e9fa-1797463646765（f24c3ea82 为其祖先，修复在线上；关键 chunk BrandConfig-CrOgw7zI.js / PlatformPublish-OKOhf6aL.js 线上与本地 md5 MATCH，含修复文案与正则）：
- C-01 PASS：brand-config 输「not a domain」→点生成预览→warning toast + apis=[]（零请求）；恢复合法域名正常生成预览。
- C-04 PASS：platform-publish GitHub 行配置账号全空保存→warning「GitHub 平台需要在 Secret/Token 填写 access_token」+ 零请求；WordPress 行全空保存→三段式 warning + 零请求。全程未写入生产数据。
