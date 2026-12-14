# 自动回复、线索发现与客户画像回归记录

2026-12-14。编号沿用 12 月 13 日的三个智能体审计清单。以下列出可重复的检查及其判据。服务端用例默认位于 `user-server/internal/service`，管理端用例位于 `user-web/tests/unit`。专用 PostgreSQL 测试库只使用合成数据。线上仅核对自然流量、配置、结构和页面。平台接收、访客已读和负责人实际收到通知均需要相应回执。

## 配置与触发

| 编号 | 验收判据 | 可复查的用例或文件 |
| --- | --- | --- |
| X01 | 新建账号默认单聊累计 2 条、群聊累计 20 条。临界值前重复上报不增加收据，达到阈值只触发一次，批次逐条对应原收据 | `TestChannelAccountPolicy_CreateDefaultsAndReadback`、`TestInboxIngress_ReplyThresholdTriggersOnlyAfterPersistedBatch`、`channel_account_policy.test.js` |
| X02 | 创建或修改启用策略时校验绑定、状态和类别，旧记录无关字段可单独编辑 | `TestChannelAccountBinding_` |
| X03 | 三个选择器独立取数，单个请求失败时其他列表可用，已有绑定可以回显 | `channel_account_agent_types.test.js` |
| X04 | 引导按账号绑定顺序覆盖三个入口和同一段测试单聊，九个语言包可解析 | `onboarding_pageTours.test.js` |
| X05 | 关闭自动回复时，命中缓存也不标记已回复，不提交外发 | `TestSmartCSOrchestrator_DisabledAutoReply` |
| X06 | 采用最终智能体的连续回复上限，无智能体时读取全局值。耗尽后转人工，禁止继续生成，计数归零 | `TestSmartCSOrchestrator_ConsecutiveLimit`、`TestCacheSession_AutomaticHitRequiresAtomicAccounting` |

## 回复与接管

| 编号 | 验收判据 | 可复查的用例或文件 |
| --- | --- | --- |
| R01、R05 | 本地写入、免打扰暂存、桥接受理和平台确认分别展示。外部收件人不可信时拒绝提交。网页等待访客回执，结算结果未知时禁止诱导重发 | `TestCustomerSessionDelivery_`、`TestInboxReplyDelayedStatus`、`customer_session_delivery_contract.test.js` |
| R02 | 渠道账号直接引用会阻止删除，其他租户不干扰。解绑并删除后运行缓存失效 | `TestAIAgentDirectBinding_` |
| R03 | 话术开关同时控制串行、并行生成及失败降级 | `TestSalesEngine_ScriptMatchPolicy` |
| R04 | 批次认领出错时 AI 调用为零，保存补偿任务。恢复后沿用原任务和收据 | `TestInboxIngress_ReplyClaimFailureSchedulesRecoveryWithoutGeneration`、`TestAIReplyRecovery_ReplyClaimFailureRetriesOriginalTask` |

正式出站核验租户、账号、会话、收件人及可信入站。AI 回复还要核验已消费的批次，并分别核对计数收据和实际生成来源。结果未知的消息只能对账。超出五分钟且租约已失效的回复批次保留原收据和批次号供复核。可查 `TestUnknownRow_InvisibleToAllResendPaths`、`TestUnknownRace_ReconcileVsAck_SingleWinner` 和仓储层 `TestReplyMessageBatch_ExpiredHistoricLeasePreservesReceiptsAndAdvances`。

## 线索发现

| 编号 | 验收判据 | 可复查的用例或文件 |
| --- | --- | --- |
| L01 | 人工选择客户后，先提交线索关联和审计再发通知。冲突或审计失败可回滚，通知重试不重复 | `TestLeadManualArchive_` |
| L02 | 两层判断失败时禁止通知、摘要和选定客户，保留重试机会 | `TestLeadVerdictFailure_` |
| L03 | 明确停用的规则同时阻断两个解析入口和新周期 | `TestLeadRuleBinding_` |
| L04 | 存储渠道编码，兼容原有中文显示名，别名受租户约束 | `TestLeadRouteDeliveryPolicy_`、`lead_notify_routes.test.js` |
| L05 | 发送前复核发送账号、渠道、租户及当前负责人，外部发送配置不完整时保留站内通知 | `TestLeadRouteDeliveryPolicy_`、`lead_notify_routes.test.js` |

同一消息集合累计三次超龄后，收据保留原周期号并进入复核，后续消息可继续处理。仓储层回归入口为 `TestLeadAnalysisClaim_RepeatedExpiryRetainsEvidenceAndUnblocksNextMessage`。

## 客户画像

| 编号 | 验收判据 | 可复查的用例或文件 |
| --- | --- | --- |
| C01 | 队列满、会话锁忙、租约过期及重启后可继续处理，重复唤醒不重复判断 | `TestCustomerProfileRecovery_` |
| C02 | 第二次模型调用失败保留成功游标，恢复后再推进，过时任务不能回写旧位置 | `TestCustomerProfileProcess_RetryFailurePreservesCursorUntilRecovery`、`TestCustomerProfileProcess_StaleTaskCannotRewindCursor` |
| C03 | 过滤表情占位，保留带方括号的业务文本 | `TestLeadAndProfileEnqueue_BracketedBusinessText` |
| C04 | 人工标签增删在刷新和再次分析后仍有效，按租户隔离 | `TestCustomerJourneyTags_` |
| C05 | 新建和编辑均保留显式停用的智能体和规则 | 控制器层 `TestAgentStatusPersistence_CreateAndEdit` |
| C06 | 初判及重试传递偏好模型，记录请求模型、实际模型与回退原因 | `TestCustomerProfileJudge_PassesModelPreferenceOnFirstAndRetry`、`TestCustomerProfileProcess_PersistsModelSelectionOnAcceptedTask` |
| C07 | 以新消息驱动分析，移除旧阈值输入，分别验证原阈值两侧的调用 | `TestCustomerProfileProcess_NewMessagesOnBothSidesOfLegacyThreshold` |
| C08 | 同账号同访客在咨询、线索归档、画像共用客户，旧别名保留历史，租户或账号冲突时禁止合并 | `TestCustomerJourneyIdentity_` |

## 迁移和环境差异

- `v3.139.0` 创建画像任务表。早期迁移将智能体类型转换为枚举时遗漏了 `customer_profile`，会导致写入报 `22P02`。修复覆盖新建、已有枚举列和重复升级。业务列仍为字符串时，升级不会修改闲置枚举。
- UTC 主机上，旧建表脚本的无时区时间被当作上海本地时间读取，群验证与检索观测出现八小时偏差。修正新建表的列类型，线上这些列已带时区。PostgreSQL 精确时间断言使用微秒。报表、成本、卡片、短链与看板统一采用上海业务日，覆盖前一微秒、当天首尾与次日零点。
- 只有正常结束且确实空白的模型响应会用原配置重试一次。工具调用、推理字段和截断响应单独判定。`TestInboxSummaryProviderCompletion` 覆盖摘要入口。

## 已核对的组合

| 被测输入 | 证据 |
| --- | --- |
| 文件树 `96c745e83cb7aee74ee640f8c6c55018375a9adf` | `go test -p 1 -tags integration -count=1 -v` 定向覆盖路由、控制器、服务、仓储、迁移和渠道网关，446 个顶层用例、742 个子例通过，零跳过 |
| `753be6bf8` | UTC 下重现并修正四项日期窗口偏差，`bash scripts/check-date-bucket-tz.sh` 的命中从 30 降到 19，基线由 21 收紧至 19 |
| `1552183b7` | `TZ=UTC go test -p 1 -count=1 -v` 定向检查迁移、检索、仓储和服务，24 个顶层用例通过，零跳过。`make lint`、`make vet` 和服务端 `go build ./...` 均通过 |
| `80499d994` | `go test -p 1 -count=1 -v` 定向验证单聊与群聊阈值、桥接积压、租约认领、结果未知对账和暂存状态，25 个顶层用例通过，零跳过 |
| 集成期间的静态检查 | `make audit` 中覆盖率检查前的 41 项脚本与分层、架构、业务日、资源接线、裸协程自测、发布及回滚脚本共 48 项均退出 0。覆盖率和依赖审计另行核对 |
| 管理端文件树 `01142373aac67ac7f6e7d8ab203007ee3f334de6` | `npm test -- --maxWorkers=2` 通过 212 个文件、2,036 项用例。`npm run lint:check`、`npm run build` 和 `python3 scripts/check-i18n-coverage.py` 通过 |
| Go 1.27.5，服务端文件树 `65f61847838fcc1dbc22f9e0a2f87841630fca62` | 七包定向回归包含此前失败的 50 项，共 593 个顶层用例和 829 个子例通过，零跳过。`bf5ddaaf2` 的六个包沿用实测结果，`6b0be050b` 只改仓储测试，该包按相同条件重跑 98 项。使用 `go test -p 1 -tags integration -count=1 -v` 与专用 PostgreSQL 测试库 |
| 合并 `c80bea9b7` 后的管理端文件树 `b58dcae038064f1aac253cb6c7724950fbc78ec8` | `npm test -- --maxWorkers=2` 通过 215 个文件、2,123 项用例。`npm run lint:check` 通过。`python3 scripts/check-i18n-coverage.py` 检查九种语言和 1,642 个实际使用的键，零缺失、零孤立。API 契约、组件类型、文本编码、资源接线、测试空指针、分层与架构七项复验均通过 |

## 桥接并发与重试时钟

- `TestBridgeOutboundAcceptance_ConcurrentHTTP` 使用 32 个首次登记的合成账号，每个账号并发发起两次拉取，共 2,048 条消息。旧路径先更新再查询、登记，首次并发请求有 9 次在线状态刷新超过两秒。另一次复现出现 3 次拉取 503，实际执行 2,046 条。测试补齐 `message_trace` 表，保留冷启动、请求超时和连接池上限。
- `bf5ddaaf2` 将已核验账号的在线状态写入改成按租户、渠道和账号的单次插入或更新。`TestHeartbeatRefreshesOnlyTheVerifiedTenantAccount` 在旧实现上复现无租户系统上下文新增记录，修复后验证拒绝无租户写入、跨租户同号隔离和账号归属保留。两次并发复验每次 64 次拉取、2,048 次提交、2,048 次执行和 2,048 次确认，HTTP 请求全部返回 200，32 个账号都有同步时间。使用的桥接客户端提交为 `0ce03b31c`，执行器只处理合成消息。
- `TestDelayedOutboundRetryRescheduleInvalidatesPreviousLease` 将 GORM 时钟调快一秒时，直接写入的任务创建时间晚于数据库当前时间，首次认领返回空。`6b0be050b` 改用 `CreatePending` 入队，以数据库签发的首次认领时间改排。旧令牌不能确认、改排或结案，新令牌可以完成一次重试。五项延迟任务用例各执行三次，15 次全部通过。

## 12 月 14 日发布验收

本轮发布了 API `82516dac4` 和管理端 `f43a3350f-1797221709321`。下列时间均为北京时间。生产核验使用 `user_db` 只读事务，统计租户 18 的自然流量。验收期间没有主动发消息、重放历史消息或改写业务记录。

### 构建与回归

- Go 1.27.5，服务端文件树 `0c7eead393ebc847b9260276343116d145d0d869`。全包覆盖率检查列出 201 个包，169 个有测试的包均有结果，总覆盖率 57.5%。报告 SHA-256 为 `961c75a0ff4ab8372eee207feac61d177683e67393daf7bd9117db5e5007e0b1`。保留原 44 条底线，按实测值向下取整补齐 15 条，59 个核心包全部达标。
- `make lint`、`make vet`、`go build ./...`、`make audit` 和分层检查通过。服务层定向 `-race -count=3` 共 36 次顶层用例通过，零跳过，未报告数据竞争。本机默认凭据探针因端口为 0 跳过。首次发布在全包测试期间中断，最终发布以 `82516dac4` 的完整 `make test-go` 退出码 0 为准。
- 管理端按锁文件安装依赖，`npm run build` 成功，`npm test -- --maxWorkers=2` 通过 215 个文件、2,124 项用例。测试前后 700 个产物的路径与 SHA-256 一致。首次 lint 检查误扫根目录历史构建产物。`00214d5fe` 将 `dist.old-*/**` 加入忽略范围，复验同一段非法语法在根目录历史产物中被忽略，在 `src/` 及其同名子目录中仍报错。合并后 `npm run lint:check` 通过。

### 自然流量与历史记录

本轮 API 观察窗口从 14:38:27.256225 起，到后续版本于 15:38:41.921395 启动前为止。任务创建、认领、完成和平台送达分别计数。

| 范围 | 只读结果 |
| --- | --- |
| 自动回复 | 窗口内 623 条 `ai_trigger_decision` 同时满足 `skipped`、`sagex_notification` 以及可信来源 `marker:sagex` 或 `marker:ctx.sagex`。14:52:01 观察到的 10 个租约超时的运行中回复批次均在本轮启动前创建，16:08 仍有 10 个旧批次处于该状态。 |
| 线索发现 | 截至 14:52:01，启动后创建的周期有 44 个已完成、5 个运行中。14 条复核收据关联 5 个原周期，逐条核对均命中同一消息集合至少三次超龄、原周期包含对应消息、活动周期已移开且模块一致。负责人收到通知仍需相应回执。 |
| 客户画像 | 14:52:01 的 171 个任务对应 171 个不同 Hub，98 个已完成且请求模型、实际模型和回退原因均有值。26 个待处理或重试任务超期五分钟。该批 166 个在版本切换前完成，另 5 个在切换后完成，最晚完成时间为 15:47:35。 |
| 画像积压 | 整个窗口创建 854 个任务，对应 854 个不同 Hub，切换前完成 473 个。16:22:25 复查累计完成 623 个，其余 231 个均为 `pending`、超过计划时间五分钟且尝试次数为零。其中 10 个会话各有 1 个到期队首，另 221 个受 `runnableCustomerProfileTasks` 的同会话前序限制。没有过期的处理租约。仍需按这批 Hub 的完成时间核实余量和队首等待时间。 |

**历史出站。** 12:16:08 与 14:52:01 两次快照中，固定集合的 4,861 条 AI 回复均为 `pending`，认领、尝试和平台消息号均为零。扩大到 12 月 13 日 20:20 前的历史待发集合，8,736 条中有 8,722 条规范 AI 回复，按主键排序的 ID 串 MD5 保持 `654b04c9984c9939448893fe7867ce1a`。累计尝试从 0 增至 100，全部对应 13:45:50 至 13:45:51 的小红书拉取，早于本轮 API 启动。16:08 复查该集合数量、指纹和累计尝试数仍相同，平台消息号为零。免打扰和发送重试的八组历史状态指纹也与发布前一致。

**新增出站。** 14:52:16 至 14:57:56 出现 102 次小红书 `downlink_fetch`。按租户、渠道、账号、会话和消息号关联，全部来自窗口内新建的 12 条 AI 回复，每条有 7 至 10 个连续认领序号。`RecordDownlinkClaimBatch` 按尝试序号记录认领。16:13 复查，10 条为 `inflight`、2 条为 `pending`，均无平台消息号，窗口内无 `delivered_ack`。实际送达情况未知，只能凭后续回执对账，不能以认领次数推算实际发送次数。

### 线上页面验收受阻

在 ego-browser 的 `hivemtk-online` 空间访问 `https://work.xapptool.cn/#/aiAgent/list`，两次页面快照均显示登录页，已有渠道管理标签页读取超时。随后该空间不再分配给本会话。未执行登录或清理站点数据。自动回复、线索发现和画像智能体三个页面均未通过登录后交互验收。恢复可用的已认证会话和浏览器空间后，按当时的线上构建逐页核对 `/aiAgent/list`、`/leads/mining-agents`、`/customer360/profile-agents`，分别记录控件操作前后的快照。

生产版本、健康检查与回滚依据见[生产变更记录](../operations/PROD_TOPOLOGY_CHANGES.md)。
