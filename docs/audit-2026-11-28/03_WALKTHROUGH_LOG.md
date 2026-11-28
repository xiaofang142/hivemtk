# 03_WALKTHROUGH_LOG — Persona 走查日志

- 时间：2026-11-28 10:35–10:55 CST
- 环境：本地 user-web 8211 + user-server 8204 + PG 8202（种子库）+ Redis 8203
- 角色：admin / cs01（customer_service）/ staff01（staff），口令来自 `.env` 的 `SEED_PASSWORD`（不落日志）
- 工具：Playwright Chromium（显式元素操作）、curl（只读）、psql（只读）、服务日志
- 预算：28 步主走查 + 5 步定向复测 = 33 步（上限 80）
- 证据目录：`C:\Users\xiaohp\hivemtk-runtime\audit-1128\screens\`（截图）、`walk-log.json`、`walk-retest.json`

## 1. 逐步日志

| STEP | 动作 | 前态 | 后态 | 推进 | 备注 |
|---:|---|---|---|---|---|
| 1 | 打开 `/#/login` | blank | 登录框渲染（欢迎登录系统 / 用户名 / 密码 / 登录） | 是 | AC-01 起点 |
| 2 | 空表单点「登录」 | 空表单 | `inlineErrors=["请输入用户名","请输入密码"] toasts=[]` | 是 | **AC-01 PASS**；未误报"登录失败" |
| 3 | 填 admin + 口令 | 校验提示 | 输入框已填 | 是 | 口令不记录 |
| 4 | 点「登录」 | 已填 | `#/messageHub/list` | 是 | **AC-02 PASS**；落地为消息中台 |
| 5 | 关闭新手导览 | 导览遮罩 | `tourShown=true`，关闭成功 | 是 | 遮罩会拦截菜单点击（POLISH-01） |
| 6 | 读顶栏 | messageHub | `topCount=9`：工作台/客户与销售/线索智能体/客服智能体/触达运营/知识中心/GEO 增长/数据分析/系统管理 | 是 | **AC-03 PASS** |
| 7 | 点顶栏「工作台」 | messageHub | `#/inbox/list` | 是 | 菜单导航可用 |
| 8 | 观察收件箱 | /inbox/list | `convRows=18`，无空态 | 是 | **AC-07 PASS** |
| 9 | 点第一条会话 | 列表 18 行 | `msgRows=0`，空态「该会话暂无消息」 | 是 | **AC-09 FAIL**（有预览却无消息） |
| 10 | 昵称筛选输入不存在值（未回车） | 18 行 | 仍 18 行 | **否** | 输入框仅 `@keyup.enter` 触发；按换路规则转 RETEST-1 |
| 11 | 打开客户 360 | goto | `rows=20` | 是 | **AC-12 PASS** |
| 12 | 点第一条客户 | 20 行 | `basicLen=141` | 是 | **AC-14 PASS** |
| 13 | 搜索不存在客户 | 20 行 | `rows=0`，空态「暂无客户」 | 是 | **AC-15 PASS** |
| 14 | 打开知识库 | goto | `rows=0`（RAG 标签为空） | 是 | 初始 RAG 库无条目；页面正常 |
| 15 | 切「FAQ 知识库」标签 | RAG 0 行 | `rows=1`，tags=["FAQ","启用"] | 是 | **AC-16 PASS** |
| 16 | 打开 FAQ 列表 | goto | `rows=20` | 是 | AC-19 起点 |
| 17 | FAQ 搜索「退款」 | 20 行 | 0 行 | 是 | 关键词无匹配（非缺陷，RETEST-3 用已存在词验证） |
| 18 | FAQ 搜索不存在词 | 0 行 | 0 行，空态「暂无 FAQ 数据」 | 是 | **AC-19 空态 PASS** |
| 19 | 打开系统用户 | goto | `rows=10` | 是 | **AC-20 PASS** |
| 20 | admin 深链未开通模块 | goto `/browser-automation/tasks` | 页面正常加载，`is403=false`，`textLen=259` | 是 | **AC-25 FAIL**（应拒绝/引导购买） |
| 21 | cs01 关闭新手导览 | app shell | `tourShown=true` | 是 | 每个新浏览器会话都会出现 |
| 22 | cs01 登录读顶栏 | 登录 | `#/inbox/list`，`topCount=8`（无 GEO 增长） | 是 | **AC-05 部分 PASS** |
| 23 | cs01 点「系统管理」 | 顶栏 | 落地 `#/asset-market`，侧栏=资产市场/我的资产/同步日志，无用户/角色 | 是 | 无越权入口（POLISH-03 标签语义） |
| 24 | cs01 深链 `/system/users` | — | `#/?status=403&from=/system/users`，页面 403 | 是 | **AC-06 PASS（UI）** |
| 25 | cs01 深链未开通模块 | — | 403 页面 | 是 | **AC-25 cs01 PASS** |
| 26 | staff01 关闭新手导览 | app shell | `tourShown=true` | 是 | — |
| 27 | staff01 登录读顶栏 | 登录 | `#/inbox/list`，`topCount=8` | 是 | 角色隔离生效 |
| 28 | staff01 深链 `/system/users` | — | 403 页面 | 是 | **AC-06 staff PASS** |

### 定向复测（连续 2 步无进展后的换路）

| RETEST | 动作 | 结果 | 判定 |
|---:|---|---|---|
| 1 | 收件箱昵称筛选 + **Enter** | `baseRows=18 → filteredRows=0`，空态 1 块 | **AC-11 PASS**（第 10 步非缺陷，触发方式为回车） |
| 2 | 点第二条会话 | `rowCount=18，msgRows=0`，空态 1 块 | **AC-09 FAIL 复现**（非单条数据问题） |
| 3 | FAQ 搜索已存在词「AI 销冠」 | `baseRows=20 → hitRows=1` | **AC-19 PASS**（正向搜索有效） |
| 4 | admin 未开通模块页内容 | 页面完整渲染：任务表格 + 「暂无数据」+ 新手导览文案「浏览器自动化任务列表是…」 | **AC-25 FAIL 复现**（功能对 admin 实际可用） |
| 5 | 系统角色页 | 页面为角色卡片（非表格），`table rows=0` 属选择器误判 | 不计失败 |

## 2. AC 状态表（覆盖 STAGE 2 全部 25 条）

| AC-ID | 旅程 | 类型 | 状态 | 证据 |
|---|---|---|---|---|
| AC-01 | J1 | UI | **PASS** | STEP 2：`["请输入用户名","请输入密码"]`，`toasts=[]` |
| AC-02 | J1 | UI | **PASS** | STEP 4：URL 离开 `/login` → `#/messageHub/list` |
| AC-03 | J1 | UI | **PASS** | STEP 6：9 个顶级菜单，页面有数据（42 条消息统计） |
| AC-04 | J1 | MACHINE | **PASS** | `/api/menus`：`all=true`，节点 246 |
| AC-05 | J1 | UI | **PASS** | STEP 22/23：cs01 顶栏 8 项；系统侧栏无用户/角色 |
| AC-06 | J1 | MACHINE+UI | **PASS** | curl `/api/system/users`=403；STEP 24/28 UI 403 |
| AC-07 | J2 | UI | **PASS** | STEP 8：`convRows=18` |
| AC-08 | J2 | MACHINE | **PASS** | `/api/inbox/conversations`：`list=array(18)`，`total=18` |
| AC-09 | J2 | UI | **FAIL** | STEP 9 + RETEST-2：两条会话均 `msgRows=0` / 「该会话暂无消息」 |
| AC-10 | J2 | MACHINE | **FAIL** | conv id=6（有 preview、total_count=31）→ `/messages` 200 但 `list=[] total=0` |
| AC-11 | J2 | UI | **PASS** | RETEST-1：18→0 + 空态 |
| AC-12 | J3 | UI | **PASS** | STEP 11：`rows=20` |
| AC-13 | J3 | MACHINE | **PASS** | `/api/customer-360/list`：`list` 为 UUID→DTO 对象，total>0（DRIFT-05 已适配） |
| AC-14 | J3 | UI | **PASS** | STEP 12：基本信息区 `basicLen=141` |
| AC-15 | J3 | UI | **PASS** | STEP 13：0 行 + 「暂无客户」 |
| AC-16 | J4 | UI | **PASS** | STEP 15：FAQ 标签 1 行，类型标签 `FAQ` |
| AC-17 | J4 | MACHINE | **PASS** | `/api/knowledge-bases?type=faq`：total=1，types={faq} |
| AC-18 | J4 | MACHINE | **PASS** | `/api/faqs?kb_id=1` → **400** `INVALID_PARAM_1001` + 可操作提示 |
| AC-19 | J4 | UI | **PASS** | RETEST-3 正向 1 行；STEP 18 空态 |
| AC-20 | J5 | UI | **PASS** | STEP 19：用户表 10 行 |
| AC-21 | J5 | MACHINE | **FAIL** | 菜单无 `browserAutomation`（246/258），但 cs01/staff01 `/api/browser-automation/tasks`=**200** |
| AC-22 | J5 | MACHINE | **FAIL** | `/api/channelbus/selector-health` GET=**405**；旧 `/api/bridge/selector-health` GET=**200** |
| AC-23 | 线上 | ONLINE | **PASS** | `work.xapptool.cn/api/health` 200，`code=0` |
| AC-24 | 线上 | ONLINE | **PASS** | `version.json` buildId `a0725250e-...` 可读；与本地 `46aa8411b-...` 差异已记 DRIFT-01 |
| AC-25 | J5 | UI | **FAIL** | admin 深链完整加载（STEP 20 + RETEST-4）；cs01/staff 正确 403 |

**统计：PASS 20 / FAIL 5（AC-09、AC-10、AC-21、AC-22、AC-25）/ UNREACHABLE 0 / OMITTED 0 / DEFERRED 0。**

## 3. FAIL 详情与最小复现

### F-01（AC-09 + AC-10）收件箱"有预览、无消息"

- 用户看到：列表 18 条会话均有"最近消息预览/总消息数"；点开任意会话，右侧固定「该会话暂无消息」。
- 期望：点开会话应看到历史消息（至少与 `total_count` 一致的种子消息）。
- 最小复现：
  1. admin 登录 → 工作台 → 统一收件箱；
  2. 点第 1 条或第 2 条会话；
  3. 消息区 `msg-row=0`，显示「该会话暂无消息」。
- 数据证据：
  - `inbox_conversations.id=6`：`platform=whatsapp, account_id=seed-account-6, customer_id=0cf3a4c8-..., conversation_id=seed-conv-6, last_message_id=6, preview="最近消息预览 #6 [seed-demo..."`, `total_count=31`；
  - `GET /api/inbox/conversations/6/messages` → `{"list":[],"total":0}`；
  - 表计数：`message_hub=42`、`session_messages=675`，但 `message_hub` 的 `account_id` 为 `seed-douyin-acc-01` 等，`inbox_conversations` 为 `seed-account-6`；`session_messages.session_id` 为 `seed-sess-0001`，不是 `seed-conv-6`。
- 最早产生错误状态的位置（根因）：
  - `user-server/cmd/seed/seed_reach.go` `buildInboxConversations()`：凭空生成 `AccountID=seed-account-N`、`ConversationID=seed-conv-N`、`LastMessageID=i+1`、`LastMessagePreview="最近消息预览 #N"`，**没有写入任何可被收件箱查询命中的消息**；
  - 查询侧 `user-server/internal/service/inbox.go:838` `GetMessagesByConversation` 按 `message_hub(platform, account_id, sender_id/receiver_id)` 与 `session_messages(session_id=conversation_id)` 两路合并，两路都无匹配。
  - 判定：**种子数据契约断裂**（首次启动演示环境的核心页面不可用），非真实渠道数据问题。
- 数据来源：本地（种子库）。

### F-02（AC-21 + AC-25）未开通模块的菜单/接口/深链不同口径

- 用户看到：
  - 侧栏没有「浏览器自动化」；`/api/modules/my` 显示 `owned=23/24`，`browser-automation` 未开通；
  - 但 cs01/staff01 直接请求 `GET /api/browser-automation/tasks` 返回 **200** `{list:[],total:0}`；
  - admin 直接访问 `/#/browser-automation/tasks` 完整加载任务页（含新手导览与"暂无数据"表格）。
- 期望：未开通模块在菜单、接口、深链三处同口径；至少接口返回 4301（或深链落到购买引导），不能实际可用。
- 最小复现：
  1. cs01 登录后 `curl -b cookie /api/browser-automation/tasks` → 200；
  2. admin 地址栏输入 `/#/browser-automation/tasks` → 页面渲染。
- 根因（ROOT-CAUSE-GROUP：MODULE-GATE-OFF-BYPASS）：
  - 后端 `user-server/internal/middleware/module_gate.go` `GuardModulePath()`：`if enabled || !tenant.IsMultiTenant() { c.Next(); return }`——`TENANT_MODE=off` 时无条件放行，即使该模块没有开通行；
  - 前端 `user-web/src/stores/permission.js:canAccessPath()`：`if (allAccess.value || role.value === 'admin') return true`——admin 深链绕过菜单校验；
  - 菜单侧 `service/menu.go:GetUserMenuTree` 仍按 `ModuleGateService.EnabledKeys(ctx)` 剪枝，故出现"菜单没有、接口能调"。
  - 矛盾证据：`service/module_catalog.go` `offlineGiftModuleRows()` 明确把 `browser-automation` 排除在离线赠送之外（"¥1 买断，本地无支付通道 → 保持不可购不可用"）。
- 数据来源：本地。

### F-03（AC-22）channelbus 选择器健康读侧路径漂移

- 用户看到（桥接运营/扩展）：canonical 文档路径 `GET /api/channelbus/selector-health` 返回 **405**；旧 `GET /api/bridge/selector-health` 返回 200。
- 期望：文档/注解声明的 canonical 路径可用，旧路径已删除（基线测试 `TestSetup_SelectedBridgeRoutesRegisteredExactlyOnce` 的明确要求）。
- 根因：`user-server/internal/router/router.go:856` 仍注册 `auth.GET("/bridge/selector-health", selectorHealthCtrl.List)`；控制器注解 `internal/controller/bridge_selector_health.go:95` 已写 `/api/channelbus/selector-health`。
- 数据来源：本地（curl + 基线测试）。

## 4. POLISH 清单（低严重度，不阻断）

| ID | 现象 | 证据 | 建议 |
|---|---|---|---|
| POLISH-01 | 首次登录自动启动 driver.js 导览，全屏遮罩拦截所有点击；只能点右上角 ×，无"跳过"文字 | STEP 5/21/26：`tourShown=true`；第二次尝试点击菜单被 `driver-overlay` 拦截 | 增加显式"跳过导览"按钮，或首屏不自动启动全屏遮罩 |
| POLISH-02 | admin 登录后固定落到「消息中台 MQ」（系统管理域），而非「工作台/统一收件箱」 | STEP 4：`#/messageHub/list`；`router/index.js:127` | 与产品确认默认落地页；新用户优先工作台 |
| POLISH-03 | cs01/staff01 顶栏「系统管理」点开后只有「资产市场/我的资产/同步日志」，标签语义不符 | STEP 23 | 该分组改名为「资产市场」或移出系统域 |
| POLISH-04 | 登录页品牌文案三处不一致：标题 `AI营销套件`、登录框副标题 `营销管理系统`、顶栏 `营销管理系统` | 登录页 aria 快照 + STEP 6 | 统一品牌名 |
| POLISH-05 | 403 页 URL 为 `#/?status=403&from=...`（落在根路径），非稳定 `/403` 路由 | STEP 24/25/28 | 增加独立 403 路由，便于排障与埋点 |
| POLISH-06 | cs01 登录期间 3 条 403 控制台错误（后台轮询/未授权接口） | `walk-log.json` consoleErrors | 确认是否可降噪为静默/跳过 |

## 5. 线上样本（只读）

| 目标 | 结果 | 用途 |
|---|---|---|
| `https://work.xapptool.cn/api/health` | 200 `{"code":0,"message":"ok","data":{"status":"ok"}}` | AC-23 PASS |
| `https://work.xapptool.cn/version.json` | `buildId=a0725250e-1795785173858`，`buildTime=2026-11-27T13:13:00Z` | AC-24 PASS；DRIFT-01 |
| `https://xapptool.cn/` | 200 nginx | 官网可达 |
| 线上登录后旅程 | 无凭据，未尝试 | **UNREACHABLE**（不作为 PASS） |

## 6. 走查结论

1. 登录、菜单、客户 360、知识库/FAQ、系统用户、RBAC 边界六条主路径可走通；25 条 AC 中 20 条 PASS。
2. 5 条 FAIL 集中在三组：收件箱种子消息断裂（F-01）、off 模式模块闸三处口径不一致（F-02）、channelbus 路由漂移（F-03）。
3. 无 UNREACHABLE/OMITTED/DEFERRED 的 AC；不可达区域已在 `00_BASELINE.md` §7 与 GAP-01~05 记录。
4. 6 条 POLISH 均不阻断主流程，其中 POLISH-01（导览遮罩）会实际拦截新用户第一次点击，建议优先处理。
