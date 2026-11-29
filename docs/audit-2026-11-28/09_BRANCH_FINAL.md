# 09_BRANCH_FINAL — 主线/支线最终判定（R2）

- 时间：2026-11-28 16:30 CST
- 范围：`docs/audit-2026-11-28/06_BRANCH_CONTRACT.md` 的 20 条 AC
- 判定口径：PASS / FIXED / FAIL / UNREACHABLE / UNRESOLVED / DEFERRED

## 1. AC 状态总表

| AC-ID | 状态 | 结论与证据 |
|---|---|---|
| AC-R01 | **PASS** | UI 创建「审计线索挖掘智能体」，`agent_type=lead_mining`，id=26 |
| AC-R02 | **PASS** | UI 创建「审计TikTok账号」，绑定自动回复 19 / 线索 26 |
| AC-R03 | **PASS** | 重置识别码 toast 返回 `cid_pYyQ***`；账号/识别码页同步显示 |
| AC-R04 | **PASS** | 超管专属节点授权 400；撤销 badCase 后 cs01 60 节点、侧栏仅 2 项；恢复 200 |
| AC-R05 | **PASS** | 通知路由 POST 200，UI 行含账号/接收员工/in_app |
| AC-R06 | **PASS** | GEO 配置 PUT/GET 中文正常（数据修复） |
| AC-R07 | **PASS** | Steps 改字符串后无解析错误；UI 6 Pipeline/21 任务 |
| AC-R10 | **FIXED** | 首次上报 404 → **200 accepted**，`session_id=tiktok:1:...`，hub inbound 行 |
| AC-R11 | **PASS** | 重放 `duplicate=true`，hub 行数不增 |
| AC-R12 | **PASS** | 错误码 **401** |
| AC-R13 | **PASS** | inbox total/unread/preview 与 hub 一致 |
| AC-R14 | **FIXED** | customers 行 + 360 `source_account_id/source_conversation_id/first_touch/last_touch` 非空 |
| AC-R15 | **FIXED** | 线程同时含客户消息与 AI 回复；跨源去重后无重复 |
| AC-R16 | **FAIL** | 人工回复 200 且写入 session_messages，但外发 `capability_mapping_missing`，无 outbound hub 行 |
| AC-R17 | **UNREACHABLE** | 本地无 LLM，线索判定未完成，`clues` 无新行 |
| AC-R20 | **PASS** | cs01 侧栏「统一收件箱/待办中心」，无 Bad Case |
| AC-R21 | **PASS** | 通知路由 UI 可见 |
| AC-R22 | **PASS** | GEO 页面中文正常 |
| AC-R23 | **PASS** | 数据大屏/漏斗/LLM 用量/监控/消息中台均加载 |
| AC-R24 | **PASS** | 页面统计 21 任务/成功 4/失败 5，与 API `jobs=20/total` 口径一致（含 1 条并行审计任务） |

**合计：PASS 14 / FIXED 3 / FAIL 1 / UNREACHABLE 1 / UNRESOLVED 1（与 FAIL 同一事项）。**

## 2. 修复统计（R2）

| 类别 | 数量 | 明细 |
|---|---:|---|
| 代码修复 | 8 | 识别码全局渠道解析、收件箱 AI 回复合并+去重、off 模式上下文租户、客户 360 unified 回退、人工回复 session 回退、外发渠道解析、外发状态闸门、导览跳过 |
| 种子/数据修复 | 2 | Reach Steps 形状、GEO 配置乱码数据 |
| 测试新增 | 5 | resolver/lead scope/inbox merge/customer 360/context off-mode + onboarding 静态断言 |
| 并行审计改动验证 | 3 | ensureCustomerFromHub、LeadHistoryScope、RecordOutbound（代码存在） |
| 未闭合 | 2 | 外发能力绑定（UNRESOLVED）、真实 LLM/线索（UNREACHABLE） |

## 3. 头脑风暴决策记录

| 决策 | 结论 | 理由 |
|---|---|---|
| 用哪个渠道做主线 | **TikTok** | 开源版 edition 只暴露 4 个非国内渠道（tiktok/telegram/whatsapp/personal_wx）；抖音等国内渠道被 edition 过滤属既定策略，不修改 |
| 全局预设渠道问题修哪 | **修解析/闸门/状态读取的全局回退**，不改 `channels.tenant_id=0` 模型 | 预设是跨租户模板；账号属租户。改数据模型会波及市场/授权/迁移 |
| 客户主数据在哪建 | **入站收件箱侧建档（并行改动）+ 360 按 unified_id 回退** | 保证所有入站路径都有档案；360 不依赖手机号/邮箱 |
| 外发能力缺失是否放行 | **不放行** | `capability_mapping_missing` 是证据/授权缺失；默认放行会让未验证渠道真实外发，违反能力矩阵安全边界 |
| 线索判不出是否伪造 | **不伪造** | 本地无 LLM、公网不可达；标 UNREACHABLE，不以 mock 结果冒充真实判定 |
| Steps 解析失败修哪侧 | **修 seed 数据形状** | 领取逻辑与前端都按 `[]string` 消费；放宽解析会掩盖数据契约错误 |
| 导览遮罩 | **加显式“跳过导览”按钮** | 不改变导览内容，只给用户可退出路径；九语种补齐 |

## 4. 线上一致性（只读）

| 项 | 结果 |
|---|---|
| `https://work.xapptool.cn/api/health` | 200 `code=0`（复测） |
| `https://work.xapptool.cn/version.json` | `a0725250e-...`，仍落后本地 `46aa8411b`（DRIFT-01 未闭合） |
| 认证后线上主线 | **UNREACHABLE**（无线上凭证，未尝试） |

## 5. 对抗性复核

| 检查 | 结论 |
|---|---|
| 全局渠道回退是否放松租户隔离 | 回退只接受 `tenant_id=0` 的全局模板；租户行仍严格匹配；resolver 单测覆盖冲突租户拒绝 |
| AI 回复合并是否重复/越权 | 按 `sessionRepo.GetByUserID + platform/account` 过滤，再按内容/时间去重；scope 仍由 inbox 会话归属决定 |
| 人工回复 fallback 是否跨会话 | 候选键仅由该 inbox 会话的 platform/account/customer 派生，仍过 `GetSessionByIDStringScoped` scope |
| 导览 skip 是否影响完成标记 | 走 `driverInstance.destroy()`，由既有 `onDestroyed` 统一记“已看过/已完成” |
| Steps 修复是否影响旧数据 | 旧对象数组行仍会在领取时解析失败；本轮已重跑 reach seed 覆盖，生产升级需迁移/重灌 |
| 能力缺失是否被误判为代码 bug | 明确标 UNRESOLVED（配置/证据缺口），未用代码绕过 |

## 6. 未闭合项与下一步

| # | 项 | 归因 | 建议 |
|---|---|---|---|
| 1 | AC-R16 外发 `capability_mapping_missing` | 账号未建立 capability_source_bindings / merchant_connections 证据 | 在「业务账号授权 / 能力矩阵」完成该 TikTok 账号的发送能力登记与证据，随后重测 `/reply`；不要默认放行 |
| 2 | AC-R17 线索未入库 | 本地无 LLM；lead-mining 判定未完成 | 部署 llama.cpp 或配置可用云端 LLM 后重跑高意向消息；验证 `lead_mining_judgements`/`clues` |
| 3 | 真实渠道送达 | 无扩展/平台凭证 | 用 TikTok/抖音真机扩展或 webhook 测试账号做端到端 ack |
| 4 | 线上版本落后 | 部署 | 发布 `46aa8411b` 后再做线上认证后复核 |
| 5 | GEO 乱码 | 既有 DB 数据损坏 | 已用 PUT 修复本实例；生产需排查导入源编码 |
| 6 | 并行“深审计”改动 | 工作区同时存在其他 Agent 未提交改动 | 提交前统一 review diff，避免重复/冲突 |

## 7. 收敛判定

| 判据 | 结果 |
|---|---|
| 无未闭合 FAIL | ❌ AC-R16 外发未送达 |
| 测试全绿 | ✅ `router`/目标 service/`cmd/seed`/全量前端均通过；全量 service 仍有既有 2 项（见 04） |
| 对抗复核无新增问题 | ✅ |
| DRIFT 对齐 | ⚠️ R1 DRIFT-01/06 仍开放；R2 新增能力绑定缺口 |

### 最终判定：**NOT CONVERGED**

产品主线的**入站、收件箱、客户识别、AI 回复可见性、RBAC、通知、GEO、统计**已打通并修复 10 项问题；但**人工/AI 外发**仍被能力证据缺口阻断，**线索判定**因无 LLM 不可达。按 R4 分别归入 UNRESOLVED（承接：运营管理员完成业务账号授权）与 UNREACHABLE（承接：部署/推理负责人）。

---

## 8. 2026-11-29 更新（免费 API + 全链路复测）

| AC-ID | 旧状态 | 新状态 | 证据 |
|---|---|---|---|
| AC-R16 | FAIL | **FIXED（本地模拟桥接） / 真实平台 UNREACHABLE** | `message_hub.id=291`（AI）与 `id=289`（人工）均 pending→outbox 拉取→ack→`delivered`；收件箱 `last_message_from=ai/staff`、unread=0。无真实 TikTok 扩展，送达为模拟 ack。 |
| AC-R17 | UNREACHABLE | **PASS** | `lead_mining_judgements.id=144`：matched=true、intent=98、degraded=false、evidence_complete=true；`clues.id=40ba0112-...` 入库。 |

### 新增修复（详见 `11_FINAL_FULL_JOURNEY.md`）

- LLM 健康检查 `/health` 404 → `/models` 回退，修复可用 provider 被熔断
- “测试模型连通性”补 legacy 执行场景；fan-out 同修
- embedding 超时快速失败 + 查询向量化 10s 上限，避免检索拖死 AI
- 线索尾判每 5s 空转（forced 标志跨队列丢失 + 水位只清 exact seq）
- off 模式出站租户缺失（`outbound account tenant required` / `tenant_scope_invalid`）
- 桥接 outbox/ack off 模式 403
- AI/人工外发后收件箱预览不同步；人工回复用错会话键
- 桥接 Queued 被误判“未送达”；免打扰排队被误报 failed

### 测试状态

- `internal/aiagent/llm` 全量：**PASS**
- 目标 service / bridge / retrieval 用例：**PASS**
- 全量 `internal/service`：**FAIL / 10m 超时**，集中在并行改动中的外发生命周期/能力测试夹具（`outbound lifecycle store unavailable`、`explicit outbound account 1 not found`），不能宣称全绿。

### 最终判定（更新）

- **本地模拟全旅程：CONVERGED**（入站、AI 回复、非降级线索、线索入库、AI/人工外发、outbox/ack、收件箱回显）
- **生产/真实渠道：NOT CONVERGED**（真实平台送达、生产级能力证据、全量 service 测试绿均未闭合）

