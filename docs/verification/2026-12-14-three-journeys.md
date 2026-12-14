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

生产版本、健康检查与回滚依据见[生产变更记录](../operations/PROD_TOPOLOGY_CHANGES.md)。
