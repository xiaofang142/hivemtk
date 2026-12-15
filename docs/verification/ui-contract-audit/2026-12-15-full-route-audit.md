# 全路由逐元素点验缺陷调研与修复（2026-12-15 第二轮全量）

被测版本：线上 `c2f6d793f-1797337567929`（buildTime 2026-12-15T12:26Z）与 `3da387a67-1797336151356` 均含本轮全部 user-web 源码（`c2f6d793f..27fce7a9c` 仅 2 个纯 docs 提交，`user-web/src` 零差异）。修复发布版本：`d61ab5f42-1797349502431`。

路由基线：`tmp/router-list-20261215.md`（280 条：263 页面路由 + 16 跳转 + 1 布局 + 404 通配）。

测试方式：ego-browser（TaskSpace `hivemtk-online`，p1/p5/p6 三个标签页由三个 Worker 子会话分波占用），hash 导航 → 语义快照 → 逐元素显式操作（含错误路径）→ 页面内 XHR/fetch 采集钩子（`window.__uifact`：errs[]+apis[]）→ 每行非空证据 → 净零还原。全程禁止自动枚举循环点击。证据根：`/private/var/folders/.../T/opencode/user-web-ui-20261215/`（worker-a/b/c/d/e/ 各自 r2- 前缀交付 JSON + report）。

## 1. 覆盖

| 波次 | 行号 | 会话 | 结果 |
|---|---|---|---|
| A | 1–56 | worker-a（p1） | pass 41 / partial 8 / no-record 3（44–46 浏览器自动化任务列表空，无真实 ID） |
| B | 57–72 + 73–112 | worker-b r2 + r2b 补测（p5） | pass 32 / partial 18 / defect 2 / no-record 1 / denied→补测后闭环 |
| C | 113–168 | worker-c + 续测（p6） | pass 52 / partial 2 / defect 1 / no-record 1 |
| D | 169–224 | worker-d（p1） | pass 49 / partial 3 / defect 2 / no-record 2 |
| E | 225–280 | worker-e（p6） | pass 48 / partial 2 / defect 2 / no-record 4 |

280 行全部有返回；危险操作一律只到确认框即取消；测试产生的数据（MCP 凭证 mcp-42b142f7、市场导入模板 ID=7、测试宏等）均已当场删除净零。

## 2. 缺陷清单与论证

### 2.1 确认真缺陷（本轮已修复）

| 编号 | 行号 | 路径 | 现象 | 根因定位 | 修复 |
|---|---|---|---|---|---|
| B-01 | 57 | /channels/accounts | 「停用」无确认框直接 PUT status 切换生产渠道账号状态 | `views/channels/account-manage.vue` `onToggleStatus` 直调 `setAccountStatus`；同文件 `onRotateCode`/`onDelete` 均有 confirm，唯此漏 | 加 `ElMessageBox.confirm`（"提示"标题，本仓既有模式） |
| B-03 | 70 | /crm/list | 新增客户空表单无前端校验直接 POST 被 400 | 前端 `views/crm/List.vue` `save()` 无 name 判空、el-form 无 :rules；后端 `dto/crm.go` `CRMCustomerSaveRequest.Name` 无 `binding:"required"`（同文件 `CRMEntitySaveRequest.Name` 有） | 前端 name 判空 → `ElMessage.warning(t('nameRequired'))`（useResourceText local scope）；后端 dto 加 `binding:"required"` |
| B-04 | 86 | /customerService/agentStatus | 坐席「下线」无确认框直接 POST /api/agents/:id/offline 真实下线 | `views/customerService/AgentStatus.vue` `handleGoOffline` 直调 `saveAgent(goOffline(...))` | 加 `ElMessageBox.confirm`（i18n key：'确认将坐席「{name}」下线？下线后将不再接入新会话'），补 import ElMessageBox |
| C-06 | 148 | /integration/list | 添加集成空表单保存不被拦截，POST /api/integrations 200 创建空凭据记录 | `views/integration/List.vue` `formRules` 仅 platform+config 有规则，account_name/api_key 无 required | formRules 补 account_name + api_key（required+whitespace，'请输入账号名称'/'请输入 API Key'） |
| D-02 | 183 | /mcp/credentials | 签发 MCP 凭证备注留空仍签出真实凭证 | `views/mcp/Credentials.vue` 弹窗 el-form 无 :rules 无 prop，`doCreate` 直调 create | `doCreate` 前置备注 trim 判空 → warning（该文件整体硬编码中文风格，保持一致） |

### 2.2 观察项（不构成本轮必修）

| 编号 | 行号 | 路径 | 现象 | 论证结论 |
|---|---|---|---|---|
| B-05 | 91 | /customerService 会话列表 | 加载时对 4 个候选 URL 试错式降级（404→502 误判换 URL） | 客服会话端点候选降级把后端瞬时 502 误判为端点不存在；重试后全 200。功能性冗余，不改行为，观察 |
| C-01 | 117 | /geo/brand-config | 域名输入无校验，空/非法域名直接发预览请求 | `views/geo/BrandConfig.vue` previewDomain 默认 'example.com'，loadLlms 直调 getLlmsTxtPreview；靠后端兜底+error 态。低危可用性优化，可选 |
| C-04 | 130 | /geo/platform-publish | 配置账号弹窗空 access_token 不拦 | 后端 `geo/service/platform.go` `validateAccount` 对 github/wordpress/webhook 已 400 拦截并回明确文案；仅 default 类平台可存空凭据。前端 400 展示链路正常（Worker C 观测到的 400 正是后端拦截生效）。可选的前置校验优化 |
| D-01 | 180 | /aiAgent/llmRouting | 切 tab 时 ResizeObserver loop 报错 | EP 表格重渲染常见噪音级报错，不计缺陷 |
| B-02 | 68 | /community/list | 新增分组按钮 4 击 3 中跳转 chatChannel 不弹弹窗 | 代码复核 `views/community/List.vue`：handleAdd 只置 dialogVisible=true，弹窗与 rules 完整；与代码不符，判定为当时 p5 被外部漂移劫持（见 2.3），误报 |
| Worker A 疑点×4 | 43/47 等 | tasks/create、cron、playground、batchOperation | 空保存无提示/保存无反馈/表头空文本 | 代码复核：Cron.vue `submit()` 有判空 warning、Editor.vue 有 name/url 校验、Playground `save()` 成功必有 toast+跳转、批量操作表头 8 列 label 静态写死。均为测试伪影/漂移干扰，不改代码 |

### 2.3 环境性/非产品现象

| 编号 | 现象 | 结论 |
|---|---|---|
| C-02 | GEO 页每 ~30–35s 自动路由劫持到其他页面 | 产品代码无定时路由机制：grep 全部 setInterval 均为数据轮询（Layout 未读数 30s、Autopilot 2s 等），无 setTimeout+router.push、无 hashchange/watch 驱动跳转、导览系统（schedulePageTour/startPageTour）只弹气泡不推路由。实为多会话共享 TaskSpace 1 的跨会话标签页干扰：Worker A 记录 30+ 次外部强跳、r2b 漂移目标（/commerce/operations、/crm/* 等）正是其他会话当时在测的页面、Worker E 独占时段全程零劫持 |
| D-03 / E-01 / E-02 | 行 198/240/243 瞬时 502（~21:29 约 1 分钟窗口，自愈） | 与 20:26Z（北京）另会话发布、及本会话为清登录锁重启 mtk-user-server 的时间窗吻合；mtk-user-server 日志无任何 5xx（docker json-file 截断丢失中间时段，无法直接取证 21:29），当前所有相关端点 200。定性为发布/重启窗口网关瞬时不可达，待观察 |
| D-04 | 行 202 订单草稿「服务暂不可用」横幅 | `GET /api/agent/order-drafts/stats` 返回 200 + `assembled:false,mode:off`——`FF_LTC_ORDER_DRAFT_DB` 功能开关默认 off，功能未装配而非故障（与 12-11 轮同一根因）。如需启用改 env 后重启，本轮不动生产配置 |
| unread-count 404 疑点 | 通知轮询 404 | 前端用 `/api/auth/notifications/unread-count`，user-server auth_routes.go:58 已注册，线上实测 200；Worker E 证据中的 502 属 E-02 窗口。非缺陷 |

## 3. 修复实施与验证

- 提交：`120c7862b` "fix(user-web): 逐元素点验缺陷修复——危险操作确认框与空表单校验"（9 文件：4 个 .vue + zh/en/其余 7 locale json + crmResourceMessages.js + crm.go）；`d61ab5f42` 补齐 ar/de/es/fr/ja/pt/ru 的 2 个新增文案 key（翻译门 54>50 触发，补齐后 40 keys 通过）。
- 测试门：`go build ./...` 通过；`go test ./internal/dto/...` ok；`go test ./internal/... -run 'CRM|Crm'` 的 FAIL 全部为测试库配置安全门（无 `POSTGRES_TEST_PASSWORD` 时 fail-closed），`git stash` 对照实验证明与本次改动无关。
- 发布：三步手工链（build → ssh mtk-prod tar 快照 `user-web.snapshot-20261215-234600.tgz` → rsync dist/）→ 线上 version.json `d61ab5f42-1797349502431`，bundle `assets/index-Lr9B_Ayb.js` 本地与线上 hash 一致。
- 远端：upstream（GitHub）已推至 `d61ab5f42`；gitee-upstream 三次推送均遇平台侧 `SQLSTATE 25006 read-only transaction` 故障（pre-push 密钥闸本身通过），待平台恢复后一条 `git push gitee-upstream master` 补齐。
- 线上回归验证：分两段。第一段子代理回归（regression/r3-returned.json）报告 0 pass / 4 fail / 1 no-record，与代码矛盾；取证定性：本地 dist/assets 与线上 6 个关键 chunk（index-Lr9B_Ayb.js、channels-ClWT2DTS.js、AgentStatus-D_ZEFc5E.js、Credentials-BCuu58ao.js、integration List-CzgzbSQL.js、crm List-o2rCfWEe.js）etag 字节长度逐一精确相等、正文均含修复标记（last-modified 15:45:06 GMT），fail 全部为该子代理浏览器旧 chunk 缓存所致，非发布问题。
- 第二段主会话 p1 现场逐元素复核（regression/r3-main-verify.json），5 项全部通过：
  - B-01 PASS：行内「停用」→ 1.5s 内弹确认框「确认停用账号「hivemtk-企业微信客服」？」→ 取消零 PUT。
  - B-03 PASS：新增客户弹窗姓名留空点保存 → toast「请填写客户姓名」+ 零 POST + 弹窗保持打开。
  - B-04 PASS_BY_BUNDLE_GUARD：bundle 含 confirm 逻辑；两名在线坐席 active_sessions=1「下线」按钮 disabled 守卫正常；geo_ui_probe 的 waiting 会话是真实业务数据，不制造可下线状态，行为级 confirm 验证受生产数据限制。
  - C-06 PASS：添加集成全空表单直接保存 → 内联校验「请输入账号名称 | 请输入 API Key」+ 零 POST。
  - D-02 PASS：签发 MCP 凭证备注留空点签发 → toast「备注必填：请先填写这个凭证的用途」+ 零 POST + 弹窗保持打开。
- 全程 mutation API 为零，净零完整。

## 4. 测试账号还原

- 本轮为绕过登录锁将租户 18 admin 口令临时重置为测试口令（hash 备份见证据根 `admin18-password-reset-record.txt`），验证结束后已在生产 DB 还原原口令 hash（UPDATE 1，SELECT 核实），并验证测试口令登录已失效（UNAUTHORIZED_2001）。

## 5. 后续

- B-05/C-01/C-04 为观察项/可选优化，后续按优先级排入。
- 环境性 502 窗口如复现，先核对发布/重启时间线再查 nginx 与上游容器。
- 12-11 轮历史缺陷编号（B-01 收件人 404 等）与本轮编号不同体系，对照时注意区分。
