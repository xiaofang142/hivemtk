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

## 12 月 15 日画像恢复修复验收

### 缺陷与回归

- 12 月 14 日 16:35 的快照中，13 个任务的首次领取时间相同，只有 1 个进入模型处理。原扫描先领取整批再串行等待，慢会话占用了其他任务的租期。专用 PostgreSQL 上阻塞第一个模型请求，复现了其他会话等待、同会话后继延后和取消后重试写入失败。
- `3451a54af` 按空闲名额领取各会话队首，最多并发 8 个，每轮最多 20 条。完成一条即补位，保留租户、前序、令牌和租约校验。完成与退避写入各有独立的 5 秒期限。11 个恢复用例以 `-race -count=3` 执行，33 次均通过。
- 管理员菜单用例受此前 `InitAdmin` 同步的全局模块快照影响，主干 `cee506466` 已在用例内隔离并恢复过滤器，保留 9 项断言。合入后 `6343fb636` 的服务、桥接、渠道网关、仓储四包组合及 `make test-go` 通过。
- 合入自动回复批次修复后，`1c3aad1f2` 的 `-short -covermode=atomic` 覆盖 169/169 个可测试包，113,932/198,238 条语句，覆盖率 57.5%。报告 SHA-256 为 `f1cea57b6d68e9eb5380576ea2756602de243af9e664853a3b0b583450547573`。59 个核心包均达标，合计 55.9%。此后到发布版只变更文档和测试。
- 首次发布在上传前因 `TestBridgeObservation_EnqueueStartsAfterPersistence` 失败而停止。测试直接比较 PostgreSQL 的 `clock_timestamp()` 和 Go 的 `time.Now()`，8 轮中有 6 轮显示入队早于创建 335 至 601 微秒。`434c1672f` 在目标行成功插入后用进程时钟采样，核对落库 ID 与入队顺序，保留时长、轮次和去重断言。定向 12 轮均通过，桥接观测 `-race -count=2` 共 10 次通过，均无跳过。
- 发布版服务端文件树为 `7b0c160b814a957a709f40dc7c00d06e1900b1d6`。Go 1.27.5 下 `go build ./...`、`go vet ./...`、`make lint`、`USER_SERVER_PORT=0 make audit`、分层和架构检查通过。发布入口重新执行专用库全包 `make test-go`，退出码 0。版本、健康检查、切换期间的 502 和回滚依据见[生产变更记录](../operations/PROD_TOPOLOGY_CHANGES.md)。

### 画像积压与处理顺序

以 `mtk-user-server` 实际启动时间为界，按北京时间取前后各 15 分钟，含起点、不含终点。01:18:53 在生产 `user_db` 的可重复读只读事务中，按租户 18 的任务创建时间和完成时间重算各边界的未完成数。存量完成指该窗口开始前已创建、在窗口内完成的任务。

| 窗口 | 期初未完成 | 新增 | 完成 | 其中存量完成 | 期末未完成 | 净变化 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 00:48:40.997146 至 01:03:40.997146 | 7,028 | 102 | 67 | 64 | 7,063 | +35 |
| 01:03:40.997146 至 01:18:40.997146 | 7,063 | 55 | 285 | 282 | 6,833 | −230 |

发布后 15 分钟的完成量为发布前 15 分钟的 4.25 倍，新增量也减少了 47 个。发布后完成的 285 个任务分属 12 个会话，其中 3 个任务在本窗口内创建。按会话内 `hub_id` 顺序核对，未发现前序任务尚未完成就先完成后续任务的情况。同一会话内相邻两次完成间隔不足 15 秒的占比从 0/50 增至 171/273，涉及 9 个会话。两个窗口全部完成任务均记录了请求模型、实际模型和 `requested_model_unavailable`，均使用备用模型。

01:18:53 的会话最新运行记录中，微信 3 个、QQ 6 个、小红书 1 个状态为完成，均关联客户、已完成任务及摘要或标签。另有微信 2 个、QQ 4 个状态为失败。01:19:51 有 6 个画像任务待重试，其中 3 个错误含 JSON，3 个记录为「画像会话暂不可处理」，后者可能来自会话锁争用或失败后的退避。共 4 个已到重试时间。12 月 14 日原窗口的 854 个任务最晚于当日 22:36:35.471119 完成，全部早于本次发布。

**旧租约复查。** 01:08:54 固定了 8 个旧版处理任务，分属 8 个会话，按 Hub 编号排序并以逗号拼接的 MD5 为 `77dafd95aa2d0ffba7ce952fab5b2aea`。租约均于 01:12:52.466886 到期。6 个任务在 01:13:00.364114 至 01:13:10.249916 完成，尝试次数均为 2。余下 2 个没有未完成前序，01:14:54 在可领取队首中排第 8、9 位。`ClaimDue` 按 `next_attempt_at`、`hub_id` 升序领取，到期租约与待办、重试任务一起排序。窗口结束时这 2 个任务尚未重新领取，随后分别于 01:22:41.607153 和 01:24:08.565972 完成。

01:27:05 再次核对，集合指纹一致，8 个任务均已完成，尝试次数为 2 至 3 次。自发布起累计新增 113 个、完成 504 个，积压降至 6,672 个，画像处理租约超期 0 个，另有 3 个任务已到重试时间。

### 自然入站与业务处理

按后窗内创建且未删除的入站，关联同租户的回复收据、线索收据和画像任务。全部 55 条都带 `ctx.sagex` 且符合分析条件。决策按租户、渠道、账号、会话和消息号关联，统计有独立决策的入站条数。完成数限于窗口结束前。

| 渠道 | 入站 | 回复登记 | 来源策略跳过 | 线索收据 | 进入已完成周期 | 画像任务 | 画像完成 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 微信 | 2 | 2 | 2 | 2 | 0 | 2 | 0 |
| QQ | 52 | 52 | 50 | 52 | 1 | 52 | 3 |
| 小红书 | 1 | 1 | 1 | 1 | 0 | 1 | 0 |

**自动回复。** 53 条入站有 `skipped`、`sagex_notification` 与可信来源标记。另 2 条 QQ 入站均有 `ingest`、`inbox_sync` 成功记录。按租户、渠道、账号和会话生成的会话键匹配到 12 秒合并窗，入站后约 79 和 30 毫秒各有一次合并记录。01:04:43.740 和 01:05:00.447 关窗，分别合并 3 条和 2 条。两次关窗后均查到对应首条消息的来源策略跳过决策。窗口内没有新增回复批次或出站。01:18:53 仍有 11 个超租约运行中回复批次，均在本次发布前创建。历史小红书 12 条 AI 回复仍有 10 条 `inflight`、2 条 `pending`，共 102 次认领，平台消息号和 `delivered_ack` 均为零，送达情况未知。

**线索发现。** 后窗新建 5 个 QQ 分析周期，4 个在窗内完成，共含 12 条消息，仅 1 条来自本窗入站。另 1 个周期含 3 条消息，01:19:51 仍为 `running`。按租户 18 的周期号关联窗口内服务日志，13 个周期有 ReAct 分析不完整记录，其中 `tool_unavailable` 19 条，`invalid_response` 10 条。日志条数含重复尝试。01:20:34 复核本窗入站触及的 10 个群组，54 条未分配的收据中，49 条分布在已有活动周期的 5 个群组，另 5 条所在群组各自的队列均未达到 3 条门槛。前述 5 个活动周期在窗口内最后一次降级原因均为 `tool_unavailable`，复核时 4 个等待计划时间、1 个持有有效租约。

01:27:05 复查同一批 55 条入站，4 条已出现在完成周期的消息集合中，51 条线索收据仍为 `pending`，画像任务累计完成 5 个。

**通知。** 窗口内没有新增通知。飞书与企微历史通知各 63 条，均可关联到收件人脱敏值一致的成功发送记录，最近一次成功时间为 12 月 14 日 23:30:10。负责人实际收到仍需外部回执。验收只观察自然流量，没有主动发送、重放、重试或修改生产业务数据。

### 真机与页面

- 小米 M2101K9C（Android 13）通过 `adb -t 1` 请求公网 `/api/health`，返回 HTTP 200、`code=0`、`status=ok`。微信、QQ、小红书、抖音监听进程和权限均已核对，四个安装包与本地发布包的 SHA-256 逐一一致。
- 按 `UploadEngine` 的设备时间核对后窗，77 批上传中，QQ 66 批、微信 7 批、小红书 1 批收到可解析回执，QQ 2 批和小红书 1 批临时失败。抖音没有自然上传样本。按秒对齐公网 OkHttp 网关请求，前 3 次为 502，01:03:56 起连续 74 次为 200。设备与网关按批次计数，业务入站按落库消息计数。
- 四份安装包的 R8 映射均标明 `H` 对应 `Confirmed`，`J` 对应 `Temporary`。`Confirmed` 表示 HTTP 200 且 ACK 可解析，具体事件须返回 `ACCEPTED` 或 `DUPLICATE` 才能确认。每次打包重新生成批次号，现有日志无法将失败批次中的事件与后续回执逐条关联。
- iPhone 14、iPad 7 的设备状态均为 `unavailable`，缺少适用的 iOS 测试客户端。`hivemtk-online` 空间已停止分配，三个管理页面的登录后操作仍缺验收证据，恢复条件见上文「线上页面验收受阻」。
