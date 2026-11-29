# 06_DEEP_AUDIT_LEDGER — 主线与四支线深审计台账

- 审计时间：2026-11-28 13:30–18:30（CST）
- 基线：`46aa8411b` + 在途未提交补丁（上一轮 11 文件）
- 环境：PG 8202（业务）/8217（测试）、Redis 8203、user-server 8204（本轮源码构建 `bin/user-server-deep.exe`）、Vite 8211
- 权限：本地 admin 全权；写操作使用 `deepaudit/audit-*` 前缀测试数据，结束后清理
- 口径：每条缺陷有「可复现证据 → 根因 → 补丁 → 回归证据」；外部依赖不可达单列，不冒充代码缺陷

## A. 旅程与分支映射

| 编号 | 分支 | 管理端配置旅程 | 用户消息旅程 |
|---|---|---|---|
| M1 | 主线：消息总线多渠道上报 | 渠道账号可用、识别码可用 | Widget / Bridge / Webhook 入站 → message_hub |
| M2 | 主线：统一收件箱 | — | 入站 → 会话列表/消息/发送/已读 |
| M3 | 主线：用户识别入库 | — | 入站 → OneID/客户档案/来源 |
| M4 | 主线：线索/客服智能体 | 渠道账号绑定自动回复/线索智能体 | 入站 → 选智能体 → 回复 |
| M5 | 主线：线索入库 | 线索规则、通知路由、线索智能体 | 入站 → 判定 → clues / 通知 |
| B1 | 支线1：渠道/账号/智能体配置 | 渠道目录、账号 CRUD、智能体绑定 | 配置生效验证 |
| B2 | 支线2：RBAC 与线索通知人员 | 角色菜单、操作权限、通知收件人 | 受限角色边界 |
| B3 | 支线3：触达与 GEO | 触达闸门、GEO 配置/报表 | 校验/阻断/报表 |
| B4 | 支线4：系统功能与统计 | 参数、LLM、备份、监控 | 统计口径 |

## B. 缺陷清单（最终）

| ID | 严重度 | 分支 | 现象（实测） | 根因 | 状态 |
|---|---|---|---|---|---|
| D-01 | P0 | M5 | 任意渠道入站线索发掘均被拒：`渠道身份无法自证`；判定/线索长期 0 行 | `lead_history_scope.go` 按租户查 `channels`，预设渠道是 `tenant_id=0` 全局模板；未复用 `ChannelResolver` 的全局回退 | **FIXED** |
| D-02 | P1 | M2/M3 | Widget 同一会话收件箱两行：`account_id=<渠道UUID>` + `default` | `reportToMessageBus` 未写 `Extra.account_id`；`syncToInbox` 用 `Create` 非幂等 | **FIXED** |
| D-03 | P1 | M2 | `message_count=4`，实际 2 条消息 | Visitor 与 Orchestrator 对同一消息各 `UpdateLastMessage` 一次 | **FIXED** |
| D-04 | P1 | M2 | 收件箱最后消息仍是客户提问，AI 回复不进预览/总数 | Widget 出站未同步 `inbox_conversations` | **FIXED** |
| D-05 | P1 | M3 | 访客带 name/phone/timezone，客户档案仍空 | Controller 未绑定 timezone；`ensureVisitorCustomer` 只写 UnifiedID+tags | **FIXED** |
| D-06 | P1 | M1/M3 | Bridge 入站只写 hub+inbox，不建客户；`customer_channels=0` | 只有 Orchestrator 对 3 个渠道建档，TikTok/快手/闲鱼/TG/WA/邮件无入口 | **FIXED** |
| D-07 | P1 | B1 | `GET /api/channels` 恒空，渠道管理页 0 行 | 仓储只查租户行，预设渠道为全局模板 | **FIXED** |
| D-08 | P2 | M4/B1 | web/default、telegram/default 绑定指向已不存在的 agent 12 | seed 按切片下标硬编码绑定，重跑后 ID 漂移且 default 绑定未清理 | **FIXED** |
| D-09 | P2 | M4 | 转人工链每 5 分钟刷 duplicate key | `applyRule` 对 `(tenant_id, decision_id)` 无幂等 | **FIXED** |
| D-10 | P2 | M1 | 监控 `sync_gap` 常驻 5–10 条 | seed message_hub 与 inbox 的平台/账号/客户三元组不一致；群聊标记错误 | **FIXED** |
| D-11 | P2 | B1 | 新建渠道账号 `identify_code=""`，扩展端无法立即上报 | Create 不生成识别码 | **FIXED** |
| D-12 | P3 | B3 | `/api/geo/entity/list?page_size=10` 返回 page_size=20 | **误报**：后端契约为 `limit`，前端 `geoEntity.js` 也传 `limit`；用错参数才回默认 20 | CLOSED（非缺陷） |
| D-13 | P3 | B4 | 客户旅程 `total_customers=1`，客户 360 为 78 行 | 总览只统计 journey 索引成员，未索引客户被完全漏掉 | **FIXED**：未索引客户按陌生客户计入总量；实测 78 客户 / 78 总数、stranger 77 |
| D-14 | P3 | B1 | 停用渠道后无法从管理页恢复 | 列表不含停用预设 + 全局渠道读取缺失 | **FIXED** |
| D-15 | P2 | B1 | opensource 下 `/api/channels` 暴露微信公众号/个微/钉钉/京东/B站/微博/拼多多/淘宝/抖店/快手小店 | `edition.domesticChannelCodes` 只覆盖 7 个码 | **FIXED** |
| D-16 | P1 | B2 | 线索通知投递失败：`authorization_denied: recipient disabled/status/role` | `IsValidSystemUserRole` 只认 admin/user，不认 v3.1 的 customer_service/staff | **FIXED** |
| D-17 | P2 | M5/B3 | GEO 公开留资线索 `customer_id` 为空、`source_channel=unknown` | `geoCaptureLeadPort` 只写 OneID，不回填客户与来源 | **FIXED** |
| D-18 | P1 | B1 | `PUT /api/channels/:id/tenant-enabled` 对预设渠道返回 404 | `ChannelMasterService.Get` 只按租户查，未回退全局模板 | **FIXED** |
| D-19 | P2 | M1 | 每次重跑 seed，`seed-sess-*` 消息累加（单会话 140+ 条），收件箱 total 膨胀 | sessionsSeeder Clean 只按 `sender_id LIKE seed_%`，实际发送者是客户 UUID | **FIXED** |
| D-20 | P1 | M5 | 慢速 LLM 返回 98 分 demand 判定，仍被标 degraded、不落线索 | `lead_react.go` 硬编码 8s ReAct 超时；代理单次约 46s，ReAct 必超时，`ReactOutcome.Degraded` 再否决全部副作用 | **FIXED（120s，测试边界同步为 ≤2m）** |
| D-21 | P1 | M5 | Structured judge 被 Pollinations 400 拒绝：`messages must contain the word json` | `DispatchStructured` 只设 `response_format=json_object`，中文提示只写「JSON」大写；OpenAI 兼容网关硬校验小写字面量 | **FIXED（自动补 json 指令 + 单测）** |

## C. 外部依赖阻塞（不是代码缺陷）

| ID | 依赖 | 证据 | 影响 |
|---|---|---|---|
| X-01 | LLM 供应商延迟/额度 | 当前 provider `tokenrouter-free`（deepseek-v4.1-flash）单次意图 9–18 秒；健康检查旧 5s 误判 down，已把 `agent_llm.default_health_check_timeout` 调到 15s，`/health inference=up`；回复生成已可用。模型偶发用阿拉伯语回复中文提问，属模型质量问题 | 已用配置修正健康误判；语言漂移记模型质量风险 |
| X-02 | 真实渠道凭证/扩展登录态 | 本机无抖音/企微/TG/WA 账号 | 只验证协议入口与模拟上报，不做真实外发；触达闸门实测拦截 |

## D. 修复与回归证据

| 缺陷 | 回归证据 | 结果 |
|---|---|---|
| D-01 | 新增 `TestLeadHistoryScope_GlobalPresetChannel`；bridge 入站后 `lead_mining_judgements=1`（修复前 0），日志不再出现“渠道身份无法自证” | PASS |
| D-02 | Widget 新访客：`inbox_conversations` 恰好 1 行，`account_id=<渠道UUID>` | PASS |
| D-03 | 同会话 `message_count=2` == `session_messages=2`（修复前 4） | PASS |
| D-04 | 收件箱 `last_message_from=ai`、`total_count=2`、`unread_count=1` | PASS |
| D-05 | 客户档案 `name/phone/source_*/custom_attributes.timezone` 全部非空 | PASS |
| D-06 | Bridge 入站后 `customers.tik_tok_open_id` 建档，来源/会话/首触时间齐全 | PASS |
| D-07 | `/api/channels` 返回 10 条非国内渠道；渠道页渲染 10 行 | PASS |
| D-08 | seed 重跑成功 5/0；`channel_agent_bindings` 无悬挂 agent | PASS |
| D-09 | 连续多轮 cron 无 duplicate key；同规则第二次返回“已应用”跳过 | PASS |
| D-10 | `/api/monitor/health sync_gap_count=0`；anomalies 列表空 | PASS |
| D-11 | 新建账号响应直接返回 `cid_...` | PASS |
| D-14/D-18 | UI 停用 TikTok → 列表仍显示 enabled=false、options 移除；再启用恢复；API 200 | PASS |
| D-15 | `/api/channels` 由 20 条降至 10 条（国内渠道全部过滤） | PASS |
| D-16 | 线索归档 → `lead_notify_outbox=delivered`，cs01 通知中心出现“发现新线索（已归档）” | PASS |
| D-17 | GEO 留资线索 `customer_id` 非空、`source_channel=geo` | PASS |
| D-19 | seed 后单会话消息 ~30 条（修复前 140+），收件箱 total 不再膨胀 | PASS |
| D-20 | 干净复测（清空队列 + 关闭自动回复竞争）：判定 95 分 demand、`clues` 落库为 candidate、`customer_id` 已关联；候选按设计不自动通知。代理串行仍偶发 degraded，属 X-01 吞吐限制 | FIXED（线索已入库） |
| D-21 | `TestDispatchStructuredEnsuresLowercaseJSONWord` / `TestDispatchEnsuresLowercaseJSONWordForDirectJSONMode` PASS；代理日志 json 400 消失 | PASS |

## E. 测试门禁

| 命令 | 结果 |
|---|---|
| `go build ./...` | PASS |
| `go vet ./...` | PASS |
| `go test ./internal/router` | PASS（34.4s） |
| `go test ./cmd/seed` | PASS |
| 新增定向测试（channel resolver/global、channel master global、tenant toggle、inbox customer、handoff idempotent、role validation、edition list） | 全部 PASS |
| `go test ./internal/app` | PASS（37.5s） |
| `go test ./internal/controller` | FAIL 2 项 QQ fullchain（等待 AI 外发超时，受 X-01/测试环境限制）；桥接唤醒鉴权测试已修正为账号级识别码并 PASS |
| `go test ./internal/repository` | 仍有存量失败：`TestChannelIdentifyAccount_ValidCodesUnionAndGrace`（测试期望旧渠道级码，架构文档称已退出鉴权链，语义待产品确认）、`TestLeadNotifyDurableRepositoryRetryStaleAndFence`（微秒精度断言）、`TestLiveCodeQRRepository_GetByLiveCodeID`（排序）、`TestMessageHub...dedupHash`；本轮已修 `TestWebhookDelivery...StaleClaim` 的微秒精度问题 |
| 前端 | 本轮未改前端代码；UI 只做只读渲染验证 |

## F. UI 实测（IAB）

| 页面 | 结果 |
|---|---|
| 登录 → `/messageHub/list` | PASS（顶栏 9 菜单、侧栏系统管理） |
| `/channels/manage` | PASS：10 个渠道，TikTok/WhatsApp/Telegram/Shopee… |
| `/channels/accounts` | PASS：账号行、识别码、启停/编辑操作可见 |
| `/inbox/list` | PASS：18 会话、预览/未读/等待时长；点首条显示 2 条消息与“共 2 条” |
| `/lead-mining/index` | PASS：运行中、队列 0、账号级配置与规则状态 |
| `/leads/rules` | PASS：空态 + 新增规则弹窗（粒度/范围/关键词/语义/描述/启用） |

> IAB 标签页未获得系统焦点时 `requestAnimationFrame` 被暂停，SPA 路由切换的 0.25s 淡出动画会卡在 `fade-leave-active`，表现为“URL 变了但内容没换”；整页刷新后正常。这是浏览器自动化焦点限制，不是产品缺陷（`document.hasFocus()=false`、rAF 2s 未回调已实测）。

## G. 存量测试债务清偿（2026-11-28 晚）

| 失败 | 归因 | 处理 |
|---|---|---|
| `TestChannelIdentifyAccount_ValidCodesUnionAndGrace` | 测试仍期望历史渠道级识别码；现行架构只认账号级 | 更新测试与注释，移除 legacy 期望，不改产品 fail-closed 行为 |
| `TestLeadNotifyDurableRepositoryRetryStaleAndFence` / `TestLeadNotifyOutboxBackoffAndManualRetry` | PostgreSQL 微秒精度 vs 测试纳秒 `next` | 测试时间戳按 `time.Microsecond` 截断 |
| `TestLiveCodeQRRepository_GetByLiveCodeID` | `created_at DESC` 同微秒并列时顺序不稳定 | 仓储排序补 `id DESC`，顺序确定 |
| `TestQQFullchain_GroupAtMessage_SignToReply` / `ReplayIdempotent` | 群回复硬门要求已验证 ContextView；测试未注入上下文构建器 | 测试注入与生产同构的 `ConversationContextBuilder + UnifiedMessageReader`；安全门未放宽 |
| `TestMerchantCallbackLogging_*` / `TestMerchantConnectionLogging_*` | Windows 下 `logger.InitLogger` 重复初始化未关闭旧文件句柄，TempDir 清理失败 | `rotatingWriter.Close` + InitLogger 关闭旧句柄（生产同样受益） |

### G.1 全量包状态（2026-11-29）

| 包 | 状态 | 说明 |
|---|---|---|
| `internal/repository` | ✅ GREEN | 575.8s（并发跑批下变慢），识别码/精度/排序/FAQ 专属优先测试通过 |
| `internal/controller` | ⚠️ 6 条失败（并发改动中） | 291.8s；失败集中在 05:15–05:49 被并发修改的 platform/customer/security/sms 路由（状态码/必填/租户 ctx 语义），不属于本轮 service 出站/测试债务补丁；待对应模块收口后复跑 |
| `internal/middleware` | ✅ GREEN | 14.7s，logger 关闭旧文件句柄后 TempDir 清理不再失败 |
| `internal/service` | ✅ GREEN | 90m 快照全量跑 45m：仅 `TestAssetStoreOnModeTenantCtx` 旧断言失败（平台审核队列改跨租户视图）；修正后单测 PASS，其余全部通过 |

### G.2 service 剩余失败根因与处置

| 根因 | 处置 | 状态 |
|---|---|---|
| 桥接出站双写：`outboundLifecycle.Begin` 建 canonical pending 行后，`outboundBridge` 又建一条 pending 行 | bridge sender 复用 ctx 中的 canonical 行，只发 SSE 唤醒并返回 `Queued=true`；`Settle` 把 Queued 保持为 pending，等扩展 ack | ✅ |
| canonical 行缺少 `handler_type/scenario/degraded/cards_fallback_count/turn_id/answer_attempt`，CS01/02/04 口径丢失 | 新增 `outboundLifecycleRequest.Extra`，Begin 时合并 `bridgeOutboundExtra`；enqueue span 恢复为落库前开始并以 canonical msg_id 收口 | ✅ |
| 旧测试夹具未接 lifecycle：直接 `&WebhookService{}` 的 DB-free transport 用例在 Begin 直接失败，HTTP 0 次 | 无 store 或无会话目标时按历史语义把原始 hub 交给 sender，不伪造 canonical 行；DB-backed 夹具保留 canonical 路径 | ✅ |
| `session_messages` 缺表把 canonical 出站打成硬失败 | 对齐只对有 `session_id` 的回复执行；仓储在缺表时跳过投影对齐 | ✅ |
| quiet hours 在 canonical 落库后判断，桥接延迟回复留下 pending 行（扩展会领取） | 桥接族在 Begin 前分流 quiet hours；直发渠道仍先建 canonical pending 再延迟，重放沿用同一行 | ✅ |
| canonical msg_id 改为 correlation 后，同会话同文案的重复回复不再被内容唯一键挡住 | 入队前按会话+账号+正文查近期出站行，命中则落 `:dup` 审计行并不可重试拒绝；重放路径不过此门 | ✅ |
| Begin 失败时 `canRetryPersist` 尚未置位，回复既没出库也没进重试队列 | Begin 失败即置可重试并让 defer 用入站 hub 补齐 conversation_id 入队 | ✅ |
| 多租户 debounce 缓存键只用 session_id：A 租户的窗口吞掉 B 租户消息 | gate/pending 键统一加已确认租户前缀（`aiDebounceScopedKey`） | ✅ |
| `recordAITriggerDecision` 调 `LinkInboundTraceID` 会原地改写调用方 Carrier，回调持有的 trace 被改成 ingest trace | 只取 `NodeTraceID` 值，不再回写 Carrier | ✅ |
| CRM 草稿 ID 用 `UnixNano`，同纳秒内连续创建触发“草稿已存在” | ID 追加 UUID 片段 | ✅ |
| 能力测试用 `douyin_shop` 但默认 opensource 版本门挡住国内账号；预检期望仍停留在未登记格时代 | 测试显式切 custom edition；预检按现行六渠道登记面更新 | ✅ |
| `newOutboundParityService` 未注入 OneBot 仓储，分块回执用例拿不到账号 | 夹具注入 `NewOneBotAccountRepositoryWithDB` | ✅ |
| CS01/CS04 样本事件时间冻结在进程起点；全量 suite 跑过 5 分钟后入站被判“历史消息”，AI 不触发 | 样本帧改用每帧当前时刻并截断到秒；时序断言改为“在回复窗内” | ✅ |
| 延迟重放 EventID 固定 `delayed-<rec.ID>`，跨用例撞全局 `ClaimReply` 键，重放被误判重复静默丢弃 | EventID 带本次认领令牌（无令牌时带 correlation），canonical 幂等仍由 correlation 收口 | ✅ |
| 官网 FAQ：智能体专属答案与全局种子同层同强度时，种子靠历史 `hit_count` 压过专属答案 | 排序在层/强度之后加“智能体专属优先于全局共享”，最后才比分数 | ✅ |
| `BatchImportClues` 的 ON CONFLICT 依赖迁移 v3.118.0 的部分唯一索引，service 夹具只 AutoMigrate 不建索引 | 夹具显式创建 `uq_clue_tenant_type_account`（谓词与迁移逐字一致） | ✅ |
| 并发认领用例一次领 100 条，撞产品侧 60/min 下发限速；限速本身有独立用例 | 该用例测试内显式关闭限速（0=停用），限速判定仍由 `deliver_rate_limit_test` 覆盖 | ✅ |
| 平台审核队列改为显式系统作用域（S034-04 跨租户视图），旧断言仍要求无租户 fail-closed | 测试改为验证平台审核队列允许跨租户系统视图（路由侧由平台运营中间件守卫） | ✅ |
