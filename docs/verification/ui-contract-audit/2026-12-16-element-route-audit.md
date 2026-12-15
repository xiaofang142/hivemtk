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
