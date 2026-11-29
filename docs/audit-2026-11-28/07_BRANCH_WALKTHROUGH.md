# 07_BRANCH_WALKTHROUGH — 主线/支线真实使用走查

- 时间：2026-11-28 13:00–16:20 CST
- 工具：ego-browser（真人 UI）、curl（真实上报）、psql（只读核对）、服务日志
- 角色：admin（配置/分析）、customer_service=cs01（受限）
- 说明：工作区存在并行的「深审计」改动（`channel_*`、`chat_visitor`、`smart_cs_orchestrator` 等），本轮在重启后纳入同一二进制验证；本轮自身改动见 `08_BRANCH_FIX_LOG.md`

## 1. 管理员配置旅程（P-A）

| STEP | 动作 | 观察 | 判定 |
|---:|---|---|---|
| A1 | admin 登录 | 落到 `#/messageHub/list`；顶栏 9 菜单 | PASS |
| A2 | 打开「线索智能体 → 线索发现智能体」 | 初始 0 行；点「新增智能体」填名称保存 | 行出现，`agent_type=lead_mining`，id=26 | **AC-R01 PASS** |
| A3 | 打开「系统管理 → 渠道 → 账号」 | 初始 0 行；「新增账号」选 TikTok、填名称/发送者标记、绑定自动回复（id19）与线索智能体（id26） | 保存成功，行出现 | **AC-R02 PASS** |
| A4 | 行内「重置识别码」→ 确认 | toast：`已重置，新识别码：cid_pYyQ***`（完整值不落报告） | 账号/识别码页均可见、复制按钮可用 | **AC-R03 PASS** |
| A5 | RBAC：API 给 customer_service 授 `knowledgeManagement`（超管专属） | **400**：`菜单 knowledgeManagement 是超管专属节点，不能授予角色 customer_service` | 越界授权被拒 | **AC-R04a PASS** |
| A6 | RBAC：撤销 customer_service 的 `badCase`，cs01 重新登录 | `/api/menus` 60 节点（原 62），`badCase` 消失；ego-browser 侧栏只剩「统一收件箱 / 待办中心」 | 撤销即时生效 | **AC-R04b/AC-R20 PASS** |
| A7 | 恢复 customer_service 原 62 节点 | PUT 200「保存角色菜单权限成功」 | 还原 | PASS |
| A8 | 创建线索通知路由 | POST 200；再打开 `/leads/notify-routes`，行显示 `audit-route-20261128 / 账号 / 审计TikTok账号 / 李美琪[seed-demo](#2) / in_app` | **AC-R05/R21 PASS** |
| A9 | GEO 品牌配置 | 页面原显示乱码（形如若干无效字节 + “AI ...” 的片段，DB 本身数据损坏）；PUT 正确中文后 GET/页面均正常 | **AC-R06/R22 PASS（数据修复）** |
| A10 | 触达 Pipeline | 初次页面统计样本 0；服务日志反复 `解析 Steps 失败: json: cannot unmarshal object into .0 of type string`；修复 seed 后重跑，页面显示 6 Pipeline / 21 任务 / 成功 4 / 失败 5，日志无新解析错误 | **AC-R07/R24 PASS（修复后）** |

## 2. 用户消息主线（P-B/P-D）

### 2.1 入站

| STEP | 动作 | 观察 | 判定 |
|---:|---|---|---|
| M1 | 用识别码 POST `/api/channelbus/ingest`（TikTok，conversation=`audit-conv-ms-1`） | 修复前 **404**：`该渠道账号尚未归属任何租户，首次上报请携带 tenant_code`（全局预设渠道 vs 租户账号解析失败）；修复后 **200**：`ok=true, acks=[accepted], session_id=tiktok:1:audit-conv-ms-1` | **AC-R10 PASS（修复后）** |
| M2 | 重复同一 `event_id` | 200，`duplicate=true`，`reason=msg_id already exists in DB; idempotent skip`；DB hub 行数不增 | **AC-R11 PASS** |
| M3 | 错误识别码 | **401** `账号识别码无效`，不落库 | **AC-R12 PASS** |
| M4 | 第二次消息（同会话） | inbox `total_count=2, unread_count=2`，preview 为最后一条；hub 2 行 | **AC-R13 PASS** |

### 2.2 识别与客户 360

| STEP | 动作 | 观察 | 判定 |
|---:|---|---|---|
| M5 | 查 `customers` | 新消息后生成 `unified_id=tiktok:audit-lead-customer`，`source_channel/account/conversation` 完整 | 客户主数据入库 |
| M6 | 打开客户 360 搜 `Audit Lead Customer` | 行出现；点开详情：来源渠道 TikTok、注册时间/最后活跃非空；修复前来源账号/会话/首次/末次触达为 `-`，修复后 API `source_account_id=1`、`source_conversation_id=audit-lead-1`、首末触达 `2026-11-28 14:56:13` | **AC-R14 PASS（修复后）** |

### 2.3 收件箱与 AI 回复

| STEP | 动作 | 观察 | 判定 |
|---:|---|---|---|
| M7 | 收件箱筛选 `Audit Customer MS` 并点开会话 | 线程显示客户消息 + `AI 助手` 回复「您好，已收到您的演示预约…」；修复前 AI 回复只落 `session_messages`、inbox 查不到；修复后合并可见，且客户消息不重复 | **AC-R15 PASS（修复后）** |
| M8 | 人工回复（`/api/inbox/conversations/39/reply`） | 修复前 **404**「客服会话不存在」（inbox conversation_id 与 AI session_id 不同）；修复后 **200**，session_messages 写入 agent 回复、线程可见；但 `delivery_status=failed`，错误 `capability_submit_denied: capability_mapping_missing`，message_hub 无 outbound 行 | **AC-R16 FAIL（外发未送达）** |
| M9 | 线索判定/线索入库 | 高意向消息触发 lead-mining，但本地无可用 LLM；未产生 `clues` 新行；日志出现 `[lead-discovery] 跳过未自证账号的共享上下文` / `防抖命中`，判定未完成 | **AC-R17 UNREACHABLE（LLM 不可达）** |

## 3. 支线页面巡检（P-D）

| 页面 | 结果 |
|---|---|
| `/system/users`、`/system/roles`、`/system/permissions` | 正常渲染；admin 可见人员管理/角色/授权 |
| `/leads/mining-agents`、`/leads/notify-routes` | 正常；新建项可见 |
| `/reachPipeline/list` | 修复 Steps 后 6 Pipeline/21 任务统计正常 |
| `/marketingFlow/list` | 正常渲染（0 行空态） |
| `/geo-tools/config`、`/geo-tools/audit-center` | 配置页中文正常；体检中心 rubric/历史可加载 |
| `/dashboardScreen/list`、`/conversionFunnel/list`、`/reports/llm` | 大屏/漏斗/LLM 用量有真实聚合数据；LLM 用量显示 16 调用/25% 错误（与本地无 LLM 一致） |
| `/system/monitor`、`/messageHub/list` | 正常渲染；消息中台显示平台分布与消息表 |

## 4. AC 状态表

| AC-ID | 状态 | 证据摘要 |
|---|---|---|
| AC-R01 | **PASS** | UI 创建线索智能体，id=26 |
| AC-R02 | **PASS** | UI 创建 TikTok 账号，绑定 auto=19/lead=26 |
| AC-R03 | **PASS** | 识别码 `cid_pYyQ***`，账号/识别码页可见 |
| AC-R04 | **PASS** | 越界授权 400；撤销 badCase 后 cs01 60 节点 |
| AC-R05 | **PASS** | 通知路由 POST 200 + UI 行 |
| AC-R06 | **PASS** | GEO 配置 PUT/GET 中文正常 |
| AC-R07 | **PASS** | 修复 Steps 后无解析错误，统计 21 任务 |
| AC-R10 | **PASS（FIXED）** | 404→200 accepted |
| AC-R11 | **PASS** | duplicate=true，行数不增 |
| AC-R12 | **PASS** | 401 错误码 |
| AC-R13 | **PASS** | inbox total/unread/preview 正确 |
| AC-R14 | **PASS（FIXED）** | customers 行 + 360 来源账号/会话/首末触达非空 |
| AC-R15 | **PASS（FIXED）** | 线程含客户 + AI 回复，无重复 |
| AC-R16 | **FAIL** | 人工回复 200，但 `capability_mapping_missing`，无 outbound hub |
| AC-R17 | **UNREACHABLE** | 本地无 LLM；未产生线索判定 |
| AC-R20 | **PASS** | cs01 侧栏仅 2 项 |
| AC-R21 | **PASS** | 通知路由 UI 行 |
| AC-R22 | **PASS** | GEO 页面中文正常 |
| AC-R23 | **PASS** | 大屏/漏斗/LLM/监控/消息中台均可加载 |
| AC-R24 | **PASS** | 页面 6 Pipeline/21 任务/成功率 19% |

**统计：PASS 18 / FAIL 1（AC-R16） / UNREACHABLE 1（AC-R17）。**

## 5. 发现的问题清单（供修复）

| ID | 现象 | 根因 |
|---|---|---|
| R2-P1 | 账号+识别码配好后首次上报 404「尚未归属任何租户」 | `channel_resolver.resolveAccountChannel` 只按 `acc.TenantID` 查渠道，预设渠道在 `channels.tenant_id=0` |
| R2-P2 | AI 回复在统一收件箱看不到 | inbox 只按 `conversation_id` 查 session_messages；AI 会话键是 `sess_<platform>_<account>_<customer>` |
| R2-P3 | 合并后客户消息出现两遍 | hub 与 session 各一份，无跨源去重 |
| R2-P4 | 人工从收件箱回复 404「客服会话不存在」 | 只用 inbox.conversation_id 查 customer_sessions |
| R2-P5 | 人工回复 200 但 `explicit outbound channel 13 not found` | `channel_dispatch.ResolveExplicitOutboundAccount` 只按租户查全局渠道 |
| R2-P6 | 同一回复继续失败「渠道已停用」 | `channelStatusReader.ChannelByID` 只按租户查全局渠道 |
| R2-P7 | 人工回复最终 `capability_mapping_missing` | 账号未建立 capability source binding（配置/证据缺口，非本轮代码可默认放行） |
| R2-P8 | 客户 360 来源账号/会话/首末触达为空 | 只按 phone/email 关联客户档案；渠道客户只有 user_id |
| R2-P9 | GEO 配置中文乱码 | DB 既有行数据损坏（非代码） |
| R2-P10 | 触达 Steps 解析失败 | seed 把 Steps 写成对象数组，领取逻辑按 `[]string` 解析 |
| R2-P11 | 导览遮罩拦截第一次点击且无“跳过” | driver.js 弹窗只有上一步/下一步/× |
| R2-P12 | 离线模式 Agent 上下文降级 | `buildIncomingContextView` 要求 ctx 绑定租户，off 模式未绑定 |

## 6. 不可达/未覆盖

- 真实 LLM 语义质量、线索判定、线索入库：本地无 llama.cpp，公网 `api.llm7.io` 不可达；用 mock 仅验证到 AI 回复生成，未验证判定质量 → **UNREACHABLE**
- 真实渠道（抖音/TikTok 真机、企微、WhatsApp）：无凭证/扩展登录态 → **UNREACHABLE**
- 线上认证后行为：无线上凭证 → **UNREACHABLE**
- 能力绑定（capability source binding）/业务账号授权：未完成配置，导致外发失败；下一步需在「业务账号授权/能力矩阵」建立证据行
