# 后端完整回归失败归因与最小修复（2026-12-17）

首段交付三个测试文件的夹具／协议修复及 56 个顶层失败的静态归因；后续有限续修和四个获准 webhook 文件的归属修复见末节。运行时验证状态为 **partial / not-run**：本会话未执行 Go build、vet、test 或数据库操作，不能据此声称这 56 项已通过。model、其他共享生产实现及所有运行时验收由主协调接手。

## 范围与原始证据

- 基线：`63d7b7b5f6b8e9e0175e6f2e265700ea2ffe656d`。
- 工作树：`/Users/xiaofang/worktrees/hivemtk-backend-reconciliation-failures-20261217`。
- 分支：`fix/backend-reconciliation-failures-20261217`。
- 日志：`/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/contact-action-full-tests-20261216.log`。
- 日志 SHA-256：`72e0f5252359d12375d847d55890d183ffd5550eab1cc7c7da514a95681868bb`。
- 按行首 `--- FAIL:` 计数：channelgw 1、controller 4、model 2、service 49，共 56；不重复计算缩进的子用例。
- 首段没有修改 service；续修修改末节列明的 service 测试及四个获准 webhook 文件。协调工作树、CRM、customer_profile、ai_reply_recovery、reply_authorization、message_hub_inbox_ctx 及其他生产文件保持只读；没有推送、部署、浏览器操作、发送真实消息或恢复循环监测。

实施前已写 `.specify/bugs/backend-reconciliation-failures-20261217/assessment.md`，比较过复用真实夹具、放宽生产验证、跳过失败、跨领域修复四个选项。选择复用既有夹具和合法协议输入；其余选项会削弱安全断言或越过文件所有权。该目录被 Git 忽略，提交内的本文件保留评估、变更、证据和交接信息。

## 已实施的测试修复

| 历史日志行 | 失败 | 静态证据与改动 | 运行时状态 |
| --- | --- | --- | --- |
| 122–123 | `TestIngressPipeline_Contract_RealAdapter` | 原夹具只准备出站认领，事件缺 `SenderType`；`NormalizeInboundContract` 会将空类型写成 `unknown`，批次入站随后拒绝排入 AI。改为明确客户消息，并复用 `newChannelReplyPipeline` 的真实账号、回复策略、trigger 和 custom edition 上下文；继续迁移可信人工出站夹具所需表。 | 未运行 C1 |
| 883–885 | `TestTelegramWebhook_RegularMessage_E2E` | 日志 882 的 `agent_quality_receipts` 缺表使入站事务回滚。Telegram 公共夹具改用 `inboundfixture.NewTestDB`。 | 未运行 C2 |
| 891–893 | `TestTelegramWebhook_BotMembersSkipped` | 同一入站表缺失，另有日志 879/887 的 `channel_event_audits` 缺表。增加事件审计模型；保留消息数量与 bot 事件不落库断言。 | 未运行 C2 |
| 923–925 | `TestWebhookRoute_AdaptedChannelsNotCaughtByGate` | wecom/wecomcs 的无签名普通 JSON 被正确拒绝为 401；成功回执现为纯文本 `success`。改为真实账号、AES 加密 XML、SHA-1 平台签名。新增缺签／错签 401 和事件零写入断言；成功后检查事件落库及 worker 完成。wecomcs 仅使用本地 httptest 的取 token／同步接口，并断言同步一次。 | 未运行 C2 |
| 970–971 | `TestWebhookRoute_Douyin_MessageEventNotSwallowedByChallengeBranch` | 日志 968 同样缺 `agent_quality_receipts`，导致消息未落库。它复用 `newWebhookRouteEnv`；该公共夹具改用 `inboundfixture.NewTestDB`，无需修改抖音用例。 | 未运行 C2 |

改动文件：

- [pipeline_contract_test.go](../../user-server/internal/channelgw/pipeline_contract_test.go)：保留空批次、新帧／重复帧、错误返回、认领租约、提交与 ACK 幂等断言；契约调用显式传入夹具上下文。
- [telegram_account_test.go](../../user-server/internal/controller/telegram_account_test.go)：集中补齐入站事务表和事件审计表。
- [webhook_batchc_d03_http_test.go](../../user-server/internal/controller/webhook_batchc_d03_http_test.go)：补齐公共入站夹具与企微平台账号表，更新安全回调探针。

逐文件移除了这三个文件中的普通说明性注释，未批量处理其他源码。相对最初 assessment 的补充发现是空 `SenderType` 的明确拒绝链；修复仍在原定三个文件内，不放宽方向验证。未修改生产实现、增加 skip 或删去安全断言。

## model：交给主协调的两项

| 日志行 | 失败 | 证据／建议 | 归属 |
| --- | --- | --- | --- |
| 1192–1194 | `TestCustomerIDGuard` | `customer_origin_repair.go:37` 的 `CustomerOriginRepairItem.CustomerID` 仍为 `varchar(64)`，守卫要求 `varchar(128)`。由 CRM 负责人核对模型与迁移后收敛，保留守卫。 | CRM，禁止本轮修改；C3 |
| 1195–1217 | `TestEveryModelTableHasModuleOwner` | `module_tables.go` 未登记以下 21 张表。不能靠降低完整性检查或统一随意归 core 解决；共享登记由主协调一次集成。 | 共享基础／各域；C3 |

归属建议只作为集成输入，须核对模块停用后的实际读写生命周期：

| 表 | 建议归属与依据 |
| --- | --- |
| `agent_quality_policies`, `agent_quality_receipts`, `agent_quality_reviews`, `agent_quality_samples`, `agent_review_verdicts` | core 候选；reply、lead、profile 共用治理和审计，单一业务模块停用不应丢失裁决证据。 |
| `agent_scheduler_slots`, `agent_work_failures` | core 候选；跨智能体资源协调和失败结算。 |
| `customer_origin_repair_batches`, `customer_origin_repair_items` | customer；CRM 来源修复。 |
| `employee_notify_preferences`, `tenant_notify_senders` | core 候选；租户通知发送配置与员工偏好跨业务域。 |
| `lead_demand_evidence`, `lead_notice_events` | customer；与既有 `lead_analysis_*`、`lead_notify_*` 同域。 |
| `profile_batch_members`, `profile_batches`, `profile_subject_progress`, `profile_tag_evidence`, `profile_tag_suggestions`, `profile_tag_vocabulary` | customer；与既有画像规则、任务、执行记录同域，由画像负责人复核。 |
| `reply_dispatch_decisions`, `reply_group_grants` | inbox 候选；回复裁决与群授权。若入站审计在 inbox 停用后仍写入，则应按消息基座归 core，由生命周期证据确定。 |

## service：49 项初始只读调查

以下每项均为首段的历史失败与基线代码对照，**没有运行时复现**；后续授权范围内的测试修改见末节。表中的 R 编号对应下一节的具体建议；C4–C9 是主协调待执行的定向命令。路径均相对 `user-server/internal/service/`。

| # | 日志行 | 顶层失败 | 现象／当前代码结论 | 建议／命令 |
| --- | --- | --- | --- | --- |
| 1 | 1296–1309 | `TestAgentWorkFailure_LeadToolBackoffJitterDistinctClassesAndPreservedFirstFailure` | 注入 DeadlineExceeded 却记为 rate_limited；`agent_work_failure.go` 先限流后超时，且匹配任意 `429`；错误包装包含 chunk ID。存在随机 ID 误命中的明确路径，实际该次 ID 未在断言中输出。 | R1 / C8 |
| 2 | 1330–1331 | `TestAIAgentDirectBinding_OtherTenantReferenceDoesNotBlockDelete` | `ai_agent_direct_binding_test.go:235–240` 只在对照租户创建账号、未建其渠道；新增主数据检查在准备错绑前就拒绝，不是删除隔离断言失败。 | R2 / C8 |
| 3 | 1338–1339 | `TestAIDebounceTenant_CallbackRetainsIsolatedScope` | 日志 1334–1337 两租户窗口均关闭，但授权为 group_not_authorized；尚不能归因为 tenant 丢失。 | R3 / C4 |
| 4 | 1346–1347 | `TestAIDebounce_CoalesceWindow` | 窗口关闭后授权拒绝，trigger 0；`newDebounceFixture` 只注入缓存和 trigger。 | R3 / C4 |
| 5 | 1352–1353 | `TestAIDebounce_NaturalOrder` | 同一裸夹具，合并后授权拒绝。保留顺序内容断言。 | R3 / C4 |
| 6 | 1355–1356 | `TestAIDebounce_TransferKeywordExempt` | 立即触发路径仍须经过授权；日志 1354 拒绝。 | R3 / C4 |
| 7 | 1358–1359 | `TestAIDebounce_MediaExempt` | 日志 1357 授权拒绝，尚未走到媒体触发断言。 | R3 / C4 |
| 8 | 1361–1362 | `TestAIDebounce_DisabledByEnv` | 日志 1360 授权拒绝；不能通过关闭授权证明 debounce 开关。 | R3 / C4 |
| 9 | 1365–1366 | `TestAIDebounce_NewWindowAfterClose` | 首窗口已关闭但授权拒绝；新窗口断言尚未执行。 | R3 / C4 |
| 10 | 1509–1510 | `TestFlushConversationBacklog_RevivesAndMatures` | `bridge_follow_flush_test.go` 未准备真实账号／回复策略；复活 SQL 现要求 `outboundDeliveryEligibilityPredicate`，包括账号、渠道及批次授权。 | R4 / C5 |
| 11 | 1556–1557 | `TestOfflineReplayService_SkipsCardsAndClaimed` | `seedPendingAIReplay` 静默暂存即 record not found，未进入卡片／已认领分支。 | R5 / C5 |
| 12 | 2174–2175 | `TestHandleIngressCS01_ReplayNegative_SameEventIDNoSecondInbound` | queued=true 而 called=0；`cs01_douyin_samples_test.go:561–568` 只替换 autoReply gate，真实授权仍从主数据解析。 | R3 / C4 |
| 13 | 2593–2594 | `TestCS04_TakeoverStateChain_FullJourney` | 人工锁期消息无 pending receipt；`inbox_ingress.go:677–687` 此分支只持久化并提前返回，不调用注册批次。 | R6 / C8 |
| 14 | 2645–2657 | `TestDelayedReplayPermission_BothPathsRespectHumanAndNewReply` | 主重放多子用例在 `seedPendingAIReplay` 暂存即失败，未触及人工锁／新回复检查。 | R5 / C5 |
| 15 | 2660–2664 | `TestReplayDelayedOutbound_TenantLookupFailureAbandons` | 两子用例都在 `claimDelayedReplyForTest` 准备任务时失败，不能据此判断租户故障是否安全 abandon。 | R5 / C5 |
| 16 | 3151–3156 | `TestImportScopePagination` | `import_job_scope_test.go:46` 未设置 scope.UserID；`ListScoped` 要求其等于 actor，正例被安全拒绝。 | R7 / C9，CRM |
| 17 | 3157–3158 | `TestImportJobConcurrentExecutionKeepsFirstResult` | `import_job_scope_test.go:95` 对 failed 作业裸 Execute；`validateImportConfirmation` 明确要求 retry 动作和最新 UpdatedAt。 | R7 / C9，CRM |
| 18 | 3160–3161 | `TestInbox_NewMessageTriggersAI_HistoryDoesNot` | 裸 NewInboxIngressService、假账号 acc1、无真实回复策略／批次；日志触发 0。 | R3 / C4 |
| 19 | 3163–3164 | `TestInbox_GroupMessage_TriggersAI_WithMeta` | 同裸夹具；群授权和回复批次前提未成立。 | R3 / C4 |
| 20 | 3180–3181 | `TestIngress_WithoutMarker_StillTriggersAI` | `inbox_ingress_channel_owned_ai_test.go` 只证明无 channel-owned 标记，不能代替权威账号和授权。 | R3 / C4 |
| 21 | 3198–3208 | `TestInboxIngress_BatchMerge_Scenarios` | 多个合并场景均 trigger 0；当前批尾触发经过授权与批次认领，旧夹具不满足。另需显式区分 customer/user 与未知方向，不能把未知方向改成可触发。 | R3 / C4 |
| 22 | 3446–3447 | `TestReproduce_XhsWeb_NoAITrigger` | `inbox_ingress_repro_test.go` 裸构造服务与触发器；须先满足当前渠道身份、授权和方向契约。 | R3 / C4 |
| 23 | 3467–3468 | `TestInboxIngress_HandleIngressMessage_TriggersAITrigger` | `inbox_ingress_test.go` 旧触发正例没有完整授权／回复批次前提。 | R3 / C4 |
| 24 | 3525–3526 | `TestInboxOutboundCommit_GrantRechecksAuthorization` | 共享延迟夹具准备阶段找不到期望类别，未进入 grant 重验。 | R5 / C5 |
| 25 | 3528–3529 | `TestInboxOutboundRecovery_LostPermissionResponseCannotRedispatch` | 同夹具失败，未进入丢失许可响应的负例；不能删去不可重发断言。 | R5 / C5 |
| 26 | 7187–7188 | `TestLeadMiningConfigFromSnapshot_PreservesExplicitAnalysisFields` | 执行配置保留 77；`lead_mining_config.go:19` 明确复制旧 MinIntentScore，测试要求 0。 | R8 / C6 |
| 27 | 7217–7218 | `TestLeadMiningConfigFromSnapshot_OnlyUsesExplicitExecutionFields` | 同复制路径保留 99；Requirement 已为空。 | R8 / C6 |
| 28 | 7221–7222 | `TestP1ConfigSnapshotAppliedToConfig` | 同配置转换，测试要求移除历史阈值。 | R8 / C6 |
| 29 | 7226–7227 | `TestLeadMiningTenant_DurableCyclesIgnoreLegacyConfigAndRemainIsolated` | 两租户已执行，但执行配置仍含历史阈值；日志未报跨租户串读。 | R8 / C6 |
| 30 | 7269–7274 | `TestLeadQualification_CandidateHasNoBusinessEffects` | 无 judgement；enforce 模式按发言人分流，`cycleServiceMessage` 的前两条 SenderID 是 member-1/member-2，各不足阈值 2。 | R9 / C7 |
| 31 | 7423–7424 | `TestInboxTrigger_SeparatesSharedBusinessFactsFromAIContent` | `lead_shared_business_input_test.go` 的入站触发前提不完整，0 次时尚无法判断共享事实／AI 内容是否分离。 | R3 / C4 |
| 32 | 7425–7429 | `TestLeadAnalysisProcess_StaleFrozenPolicyAbandonsInsteadOfRetryingForever` | 首个正常周期没有触发，尚未准备到 stale cycle；公共周期夹具不清质量策略，可能受前序 enforce 策略影响后按 sender 分流。 | R9 / C7 |
| 33 | 7430–7434 | `TestLeadMining_CompletedCycleIsNotReplayed` | judge.contexts 为 0；同公共夹具／策略残留路径，尚未证明是已完成周期重放错误。 | R9 / C7 |
| 34 | 8565–8568 | `TestOutboundBehaviorFreezeGolden` | wecom/api_err 比 golden 多一次 externalcontact 发送；`outbound_impl_wecom.go:78–81` 在应用接口确定失败后尝试外部联系人接口。 | R10 / C8 |
| 35 | 8572–8573 | `TestOutboundLifecycleParity_QuietHoursAndReplayKeepIdentity` | `claimDelayedReplyForTest` 未得到所请求静默类别，身份／重放断言尚未执行。 | R5 / C5 |
| 36 | 10153–10154 | `TestTriggerInboundAI_HandsLockToOrderedGenerationWithoutRequestCancellation` | 入口策略查 1 次、队列 0；手工 WebhookService 没有 replyAuthorization、消息仓储／已登记来源；`triggerSmartOrchestrator` 在队列前会授权和绑定批次。 | R11 / C8 |
| 37 | 10771–10772 | `TestBatchK_QQHandleJobDoesNotDoubleTriggerAI` | 正例计数器为 0；控制腿 hub 缺 Direction/MsgID，`authorizeGroupReply` 提前拒绝，发布事件已不再是函数第一步。 | R12 / C8 |
| 38 | 10882–10883 | `TestNewWebhookService_DrainsDueDelayedOnBootWithoutShopAuthorization` | boot 前静默夹具暂存失败。 | R5 / C5 |
| 39 | 10922–10923 | `TestEnqueueDelayedOutbound` | 入队返回 false；同静默任务契约冲突，不宜只改成忽略错误。 | R5 / C5 |
| 40 | 10925–10926 | `TestDispatchDueDelayedOutbound` | seedPendingAIReplay 暂存失败，尚未进入到期派发。 | R5 / C5 |
| 41 | 10933–10945 | `TestQuietReplay_OnlyConfirmedHandoffIsSent` | 全部子用例在共享夹具的任务类别检查失败。 | R5 / C5 |
| 42 | 10947–10948 | `TestQuietReplay_BridgeClaimsGeneratedSourceWithSeparateFIFOReceipt` | 同夹具，未进入来源／FIFO 收据检查。 | R5 / C5 |
| 43 | 11000–11028 | `TestReplayLease_InvalidExecutionCannotCreateOutbound` | 合法及篡改租约子用例均未通过共享夹具准备；这些失败不能证明租约校验退化。 | R5 / C5 |
| 44 | 11035–11039 | `TestReplayLease_ReadMustRemainValidAtExecution` | 同共享夹具失败，尚未进入查询中到期／查询错误场景。 | R5 / C5 |
| 45 | 11073–11075 | `TestReplayDelayedOutbound_Outcomes` | 仅静默首发子用例在共享夹具准备阶段失败。 | R5 / C5 |
| 46 | 11076–11077 | `TestNewWebhookService_ExpiresStaleDelayedOnBoot` | boot TTL 前静默暂存失败。 | R5 / C5 |
| 47 | 11195–11205 | `TestTGGroupSpeakerVerifiedTransportAtHandleJob` | 各正例控制腿和未安装门控控制腿计数器均为 0；控制 hub 同样缺 Direction/MsgID，在授权前提处失败。 | R12 / C8 |
| 48 | 11253–11254 | `TestWeComApplicationMemberReplyAndTakeover` | `wecom_application_test.go:64` 手工服务只装 wecomRepo/ingressSvc，未装 eventRepo；`connected()` 为 false，合法回调也被配置检查拒绝。 | R13 / C8 |
| 49 | 11323–11327 | `TestWhatsAppMissingReceiptStopsDelayedReplay` | 手工建 sending 行但缺 correlation、origin、HubExtra、正式来源等；ConfirmReplayLease 在发送前正确拒绝，calls=0，尚未进入缺回执判断。 | R14 / C8 |

## service 的可执行建议与边界

首段将所有 R 项交给主协调；续修承接 R2/R3/R11/R12/R13 的限定测试夹具。R7 明确归 CRM，涉及画像／回复授权／恢复链的共享文件继续由已认领负责人处理。本轮未尝试通过修改这些文件换取测试通过。

- **R1：收窄错误分类证据。** `ModelDispatchFailure` 对 DeadlineExceeded 本身返回 timeout；但 `classifyAgentToolFailure` 在它之前检查整个错误字符串中的任意 `429`。`lead_analysis_budget.go:461` 又把 chunk.JudgementID 包进错误。建议增加确定性用例：`fmt.Errorf("chunk 429abc judgement: %w", context.DeadlineExceeded)`；先识别结构化错误／真正 HTTP 状态，禁止随机业务 ID 决定错误类别。保留 RateLimitError 与超时、退避抖动、FirstFailureAt 断言。此为静态可构造路径，尚未重现原次随机 ID。
- **R2：为历史错绑准备合法的异租户渠道。** 在对照租户（`bindingTenantID + 1`）建 enabled Channel，再创建引用本租户渠道、却引用另一租户 agent 的历史账号；这样隔离删除测试才真正到达删除逻辑。不得放开生产 ChannelAccount 的渠道归属检查。
- **R3：集中补正真实入站前提。** 优先复用 `inbox_ingress_recheck_test.go` 的 `newReplyIngressFixtureWithDB(t, testutil.NewTestDB, ...)`，保留真实渠道账号、custom edition、入站表、回复策略与批次。跨租户场景为每个租户分别准备主数据；群正例需满足群授权，未知方向负例仍必须拒绝。单条即时触发应显式配置 debounce，而非依赖已退役环境回退。不得把 replyAuthorization 设 nil、接受 0 次或删除历史不触发／幂等断言。
- **R4：补出站账号、授权与隔离。** `ReviveSendFailedByConversation` 现在复用认领资格 SQL；旧夹具只有 hub/batch 表，固定账号 41 没有可信账号策略。补齐入站／出站夹具与账号策略，显式设置 follow_flush 开关；保留已投递、历史、其他会话、重试预算均不变的断言。若仍失败，逐条件核对 SQL 资格，不能删除来源验证。
- **R5：先统一静默任务的最终契约。** `delayed_reply_fixture_test.go:90` 是 `quiet := false`，无论请求 kind 都生成 send_retry，所以要求 quiet_hours 的用例在准备阶段就失败。另一个独立冲突是 `repository/delayed_outbound_delivery_policy.go:50` 将静默意图条件固定为 FALSE；`StageQuietHoursReply` 随后按该条件读回，因此事务报 record not found。主协调须按正在集成的产品裁决决定：若静默补投已退役，更新这些测试为拒绝／保留原记录的断言；若仍支持，修复暂存／派发契约，并保留租户、来源、完整租约、一次投递、unknown 不重发与 ACK 栅栏。不能只把 quiet 改回来，或恢复旧自动重放来通绿。
- **R6：确认人工锁期收据语义。** 当前人工锁分支落库即返回，既不触发 AI 也不登记 pending receipt；用例却要求登记，后续还期望人工回复使其消费。由主协调确定人工期消息应为非回复候选还是应留下可终结收据，并让实现与断言一致；无论选择哪项都须保持人工锁期 AI 0 次、释放后只处理新消息、不追补人工已答内容。
- **R7：仅由 CRM 负责人更新导入夹具。** 分页正例补 scope.UserID=actor；异 actor 负例继续拒绝。并发重试使用新预检报告、最新 UpdatedAt 和明确 retry confirmation，仍证明旧快照不能覆盖首次结果；不得放宽 actor 绑定或 failed 状态确认检查。
- **R8：区分历史配置与质量策略。** 四项失败可静态定位到 `leadMiningConfigFromSnapshot` 复制旧 MinIntentScore。既有 `docs/operations/PROD_TOPOLOGY_CHANGES.md` 的 2026-12-13 记录明确清理该无效传参。建议先对齐该裁决，删除执行配置中的历史复制，保留独立质量策略的有效阈值、冻结规则身份与关键词复制断言；不要为了通绿把测试期望改为 77/99。
- **R9：修夹具隔离与主体阈值。** `cycleServiceFixture` 初始化 qualificationRepo 却未登记清理 AgentQualityPolicy；`testutil.NewTestDB` 只 TRUNCATE 显式模型，`CurrentPolicy` 会读取旧表当前策略。先把质量策略／收据纳入公共夹具。enforce candidate 用例将两条消息设为同一真实发言人，或显式推进 180 秒窗口；保留跨发言人不能拼成同一主体证据、candidate 零业务副作用、完成不重放和 stale abandon 的断言。以 C7 组合证明是否存在顺序依赖。
- **R10：审核新增外部联系人回退。** 当前应用接口确定错误会再调用 externalcontact，golden 与代码可静态确认不一致。先判断成员应用回复是否允许这种额外副作用；如不允许，限制到已证实的外部联系人路由。只有产品明确批准回退时才更新 golden，并必须保留 unknown／缺回执不回退、配额只结算一次等断言。
- **R11：完整装配顺序队列控制腿。** 手工服务缺 replyAuthorization，`authorizeGroupReply` 必然在调度前返回；入口虽验证一次，也尚未到第二次策略检查。装配真实授权、持久来源／回复批次及隔离缓存，再验证队列交接、取消不丢任务、执行时重验关闭策略并释放锁。
- **R12：修正总线计数器的前置假设。** `triggerSalesEngine` 先检查账号策略和 `authorizeGroupReply`，之后才 PublishCustomerMessage；QQ/TG 控制 hub 缺 inbound Direction 与 MsgID，必然提前返回。准备合法控制入站／持久来源与群授权后，继续要求控制腿恰 1、QQ handleJob 腿 0、非 QQ 腿 1，以及 TG 未验证成员 0。不能删掉“计数器必须活着”的保护。
- **R13：补企微服务装配。** 使用 `NewWebhookService` 并通过 setter 装 ingress，或显式装连接的 WebhookEventRepository；当前 `weComCallbackAccount` 依赖 `connected()`，不是仅有 wecomRepo 即就绪。随后保留跨租户回调拒绝、私聊文本一次触发、重复消息幂等和人工接管断言。
- **R14：从可信延迟夹具进入缺回执测试。** 使用完整正式出站、入站来源、batch、metadata、租约及 AI 会话，然后让本地 WhatsApp sender 返回无 message ID，才能验证 unknown 且不可自动再发。quiet_hours 分支先按 R5 最终契约处理。禁止从缺身份的 sending 行绕过 ConfirmReplayLease。

## 验证结果与主协调命令

遵循 `verification-before-completion` 的证据口径。已执行 `gofmt -w`（三个改动测试文件）和 `git diff --check`，退出均为 0。运行时检查因用户明确禁止而未执行，不将格式检查当作 Go 编译／测试通过。

| 本会话检查 | 实际结果 |
| --- | --- |
| 三个改动测试的 `gofmt -l` | 退出 0，无输出 |
| `git diff --check`、`git diff --cached --check` | 退出 0 |
| `python3 scripts/check-md-links-offline.py .` | 退出 0；扫描 400 个 md，断链 0 |
| 历史失败与报告逐名核对 | 56 项全部覆盖，service 49 行无缺项、无重复 |
| 暂存范围与测试入口核对 | 仅 4 个认领文件，原有 Test 函数全部保留；三个测试文件无普通说明性注释 |
| `python3 scripts/check-layer-boundary.py` | 退出 1；扫描 2039 个非测试 Go 文件，命中 controller/report.go 的既有 repository import |
| graphify 重建命令 | 退出 1；`ModuleNotFoundError: No module named 'graphify'`，未开始重建 |

架构门阻塞与本候选无关：`git diff --exit-code 63d7b7b5f6b8e9e0175e6f2e265700ea2ffe656d -- user-server/internal/controller/report.go scripts/check-layer-boundary.py scripts/layer-boundary.baseline` 退出 0，证明违规源文件、检查器和豁免基线均未变化。具体是 `controller/report.go:19` 导入 repository，并在第 153 行构造 `LLMUsageReportFilter`；后续由报表／共享分层负责人把入参类型移到合适边界，保持 Controller→Service→Repository。本轮不扩大到报表接口重构。主协调处理该所有权后重新运行架构门；在此之前不集成本候选。

以下命令全部由主协调在 `user-server/`、既有安全测试库环境、唯一重型 Go 槽空闲后顺序执行。不要打印环境变量或在此工作树恢复监测；仍须遵守测试库安全门和现有外发替身配置。

```bash
# C1：契约及复用夹具的直接回归
GOMAXPROCS=2 go test -p 1 ./internal/channelgw -run '^(TestIngressPipeline_Contract_|TestIngressCS01_PipelineDouyinSampleA_BatchPerEventContract|TestPersistBridgeCS01_SampleA_OutboundClaimAckReconciliation)' -count=1

# C2：共享控制器夹具的消费者与平台签名回调
GOMAXPROCS=2 go test -p 1 ./internal/controller -run '^(TestTelegram|TestWebhookRoute_|TestWeCom|TestOneBot|TestSlack)' -count=1

# C3：共享模型／CRM 负责人完成修改后
GOMAXPROCS=2 go test -p 1 ./internal/model -run '^(TestCustomerIDGuard|TestEveryModelTableHasModuleOwner)$' -count=1

# C4：授权、方向、合并与消息重放
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^(TestAIDebounce|TestInbox_NewMessageTriggersAI_HistoryDoesNot|TestInbox_GroupMessage_TriggersAI_WithMeta|TestIngress_WithoutMarker_StillTriggersAI|TestInboxIngress_BatchMerge_Scenarios|TestReproduce_XhsWeb_NoAITrigger|TestInboxIngress_HandleIngressMessage_TriggersAITrigger|TestHandleIngressCS01_ReplayNegative_SameEventIDNoSecondInbound|TestInboxTrigger_SeparatesSharedBusinessFactsFromAIContent)' -count=1

# C5：静默契约、延迟夹具及租约安全
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^(TestFlushConversationBacklog_|TestOfflineReplayService_|TestDelayedReplayPermission_|TestReplayDelayedOutbound_|TestInboxOutboundCommit_|TestInboxOutboundRecovery_|TestOutboundLifecycleParity_|TestNewWebhookService_(DrainsDueDelayed|ExpiresStaleDelayed)|TestEnqueueDelayedOutbound|TestDispatchDueDelayedOutbound|TestQuietReplay_|TestReplayLease_)' -count=1

# C6：历史配置阈值不进入执行配置
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^(TestLeadMiningConfigFromSnapshot_|TestP1ConfigSnapshotAppliedToConfig|TestLeadMiningTenant_DurableCyclesIgnoreLegacyConfigAndRemainIsolated)' -count=1

# C7：包含质量策略前序用例，核对污染与主体流阈值
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^(TestLeadQualification_|TestLeadAnalysisProcess_|TestLeadMining_CompletedCycleIsNotReplayed|TestLeadSubject)' -count=1

# C8：其余服务单项与安全控制腿
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^(TestAgentWorkFailure_LeadToolBackoffJitterDistinctClassesAndPreservedFirstFailure|TestAIAgentDirectBinding_OtherTenantReferenceDoesNotBlockDelete|TestCS04_TakeoverStateChain_FullJourney|TestOutboundBehaviorFreezeGolden|TestTriggerInboundAI_HandsLockToOrderedGenerationWithoutRequestCancellation|TestBatchK_QQHandleJobDoesNotDoubleTriggerAI|TestTGGroupSpeakerVerifiedTransportAtHandleJob|TestWeComApplicationMemberReplyAndTakeover|TestWhatsAppMissingReceiptStopsDelayedReplay)$' -count=1

# C9：CRM 负责人处理后
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^(TestImportScopePagination|TestImportJobConcurrentExecutionKeepsFirstResult)$' -count=1

# C10：三个改动包的构建／vet，以及夹具消费者的包级组合
GOMAXPROCS=2 go build -p 1 ./internal/channelgw ./internal/controller ./internal/model
GOMAXPROCS=2 go vet -p 1 ./internal/channelgw ./internal/controller ./internal/model
GOMAXPROCS=2 go test -p 1 ./internal/channelgw ./internal/controller ./internal/model -count=1
```

C1/C2 是首段候选的首要运行时验收；C3–C9 是初始归因复现入口，续修的范围与限制见末节。C10 只覆盖首段直接包面，最终完整验收由主协调按 [测试规范](../standards/TESTING-STANDARDS.md) §1 选择。`-run` 不缩小 service 包的编译范围，不得占用第二个重型槽。

图谱辅助检查发现当前 Python 无 `graphify` 模块，且本任务工作树无 `graphify-out`；不安装依赖、不扩大修改范围。静态报告不能替代运行时验证；在上述检查及共享问题验收前，本候选不作为主干绿灯。

## R2/R3/R11/R12/R13 有限续修评估

本段从 `003689d4edc2c3293dd62ebbc811cff7d61b450f` 继续，仅处理用户指定的 service 测试夹具及本报告，生产实现和明确排除的共享文件保持只读。Go／DB、外网模型、真实渠道、监测、部署和推送均不执行；运行时状态仍为 **not-run**。

逐文件核实后的实施方案：

| R 项 | 实际文件 | 原因与最小方案 |
| --- | --- | --- |
| R2 | `ai_agent_direct_binding_test.go` | 历史错绑准备必须先有可见渠道。为异租户创建独立 enabled 渠道，保留 agent 的跨租户错绑及删除隔离断言。 |
| R3 | `ai_debounce_test.go`, `ai_debounce_tenant_test.go` | 裸服务只有缓存和 trigger；回调现要求真实账号、授权与已登记收据。复用现有入站夹具；多租户分别准备主数据和来源，保留取消、版本、追踪及内容隔离。 |
| R3 | `cs01_douyin_samples_test.go` | 重放正例只替换 autoReply gate，授权仍读真实主数据；替换为真实渠道账号和完整回复夹具，保留首帧一次、重放零增量。 |
| R3 | `inbox_ingress_test.go`, `inbox_ingress_channel_owned_ai_test.go`, `inbox_ingress_repro_test.go`, `lead_shared_business_input_test.go` | 触发正例没有可解析账号和批次来源；补齐合法上下文、账号、时间、收据，保留参数与非触发断言。 |
| R11 | `webhook_ai_handoff_test.go` | 原授权服务和来源仓储均未装，空 eventID 也无法查来源。真实授权、持久来源和批次先就绪，再验证一次入口检查、排队后重验、请求取消与锁释放。此文件是 rg 定位的实际名称。 |
| R12 | `webhook_batchk_qq_dual_trigger_test.go`, `webhook_batchk_nonqq_trigger_test.go`, `webhook_tg_group_quiet_test.go` | 总线发布前已要求授权及完整 inbound hub；控制腿补持久来源、账号策略、必要群授权，继续断控制恰一次、QQ 回调零次和未验证 TG 零次。TG 文件是 rg 定位的实际名称。 |
| R13 | `wecom_application_test.go` | 手工 WebhookService 缺 eventRepo，connected() 必定 false。显式补连接仓储，不为测试启动新后台循环，保留跨租户、幂等和接管断言。 |

另经 rg 确认：`TestInbox_NewMessageTriggersAI_HistoryDoesNot`、`TestInbox_GroupMessage_TriggersAI_WithMeta` 实际在 `inbox_ingress_ai_test.go`；`TestInboxIngress_BatchMerge_Scenarios` 实际在 `inbox_ingress_dedup_test.go`。这两者最初不匹配明确文件清单，前三段保持只读；收到主协调的 40b8 组合日志与这三项点名续修后，第四段补齐其夹具，见末节。`inbox_ingress_batch_echo_test.go` 覆盖回声／内容重复留痕，不是历史合并失败的文件，仍不修改。若需改动共享基建或产品契约，保留失败断言并交主协调。

第一段实施：R2 创建对照租户自己的 Telegram 渠道，避免原国内渠道在未携带 custom edition 的上下文中不可见；账号仍引用待删除的本租户 agent，不放宽生产校验。R13 给手工服务补 `WebhookEventRepository` 并将 `WebhookEvent` 纳入夹具迁移，不调用带后台循环的构造器。两文件逐页完整审核，原测试入口和断言保留。只执行 gofmt 和 diff 静态检查；**尚未运行 Go／DB**。R13 的人工锁期收据／解锁语义若仍受 R6 影响，交主协调裁决，不改断言通绿。

第二段 R3 实施：

- `inbox_ingress_test.go` 内新增限定于已认领文件消费者的 `newAuthorizedReplyIngressFixture`，包装只读公共夹具，补真实 agent 与 enforce 策略。WhatsApp 正例改用数值平台账号主键 41 并创建对应平台行，保留渠道／账号／正文／eventID 断言，新增强制授权与真实批次认领断言。新增同一合法账号下未知方向、过期入站不触发，并以可信实时消息恰一次作为正控制。
- `inbox_ingress_channel_owned_ai_test.go` 两臂共用同等真实账号／策略：有标记仍仅持久化并占 AI 标记，无标记仍恰一次；不再依赖前序用例数据库和全局缓存。
- `inbox_ingress_repro_test.go`、`lead_shared_business_input_test.go` 保留原消息身份／业务事实断言，改接真实账号、隔离缓存、租户和 custom edition，并核对实际认领来源。
- `cs01_douyin_samples_test.go` 仅调整重放测试的准备：canonical 账号、真实 agent、单条阈值、enforce 策略及隔离缓存，删除原 autoReply gate 替身；首帧一次、重复帧零增量及原消息行幂等断言均保留。
- `ai_debounce_test.go` 的文本正例先持久化并登记 pending receipt，再直接调用被测防抖入口；三条合并场景配置阈值 3，核对批次恰包含三条来源。两窗口／禁用窗场景先 consume 已完成的第一批，再释放处理中标记，保留第二次触发必须为 2。`newDebounceFixture` 原签名和旧接缝保留，避免要求编辑 recovery 的调用方。
- `ai_debounce_tenant_test.go` 用共同的全局 Telegram 模板、channel namespace 下各租户自己的账号／agent／enforce 策略及两条来源。选择非国内渠道使 custom／opensource 两种真实 edition 均可见；保留同名账号／同会话／共享缓存下的版本、追踪、取消和内容隔离，并要求批次归属本租户且恰两条。

R3 契约阻塞：`TestAIDebounce_MediaExempt` 原空正文正例要求一次 trigger，但 `inbox_reply_message_batch.go:54–58` 明确排除空正文／非文本，且 `attemptAITrigger` 要求存在可认领的持久来源。无法用合法空正文收据到达原正例；保留该用例和原 `count != 1` 断言，交主协调决定媒体只入箱规则与旧防抖豁免测试的边界。不得通过伪造不相符的来源、设授权／批次仓储为 nil、改期望 0 或 skip 来通绿。该项 **未修复、未复验**。

R13 补充核实：当前 `weComApplicationReplyEligible` 支持群文本，公共夹具默认同时打开群回复，而成员私聊测试要求群文本不回复且只一条收据。将该测试账号明确配置为仅私聊回复，并补真实 agent、enforce 策略及强制授权断言，使控制与输入策略一致；不修改全局群能力或授权验证。解锁后重查人工锁期消息的旧断言仍依赖 R6／recovery 的最终裁决。

第二段静态检查：上述 8 个测试文件 `gofmt -l` 无输出，暂存差异检查退出 0；保留 43 个原 Test 入口，新增 1 个方向／历史对照，无新增 skip。文档门扫描 400 个 Markdown，断链 0。重试 graphify 重建仍在导入阶段报 `ModuleNotFoundError: No module named 'graphify'`，未安装依赖、未生成产物。Go build／vet／test、数据库重现均 **未运行**；不能据此标记 R3 或 R13 运行时通过。

第三段 R11/R12 实施：

- `webhook_ai_handoff_test.go`：为租户 18 创建真实 QQ 渠道、channel namespace 账号 41、agent 9、enforce 策略、单条阈值和持久来源 `ordered-source`，先核对 pending receipt；手工服务装真实授权及消息仓储。计数接缝包装真实账号解析，排队后通过 DB 关闭账号回复开关；仍要求入口检查 1 次、排队 1 项、取消后执行重验至 2 次并释放交接锁。原变更 agent 的另一测试保持原样。
- `webhook_batchk_qq_dual_trigger_test.go`：控制腿补完整 inbound hub、非空正文、明确 namespace 和 MsgID，改用入站表集合；真实账号策略切 enforce，单条阈值，并给 QQ 目标群建立内容匹配的群授权。控制腿仍必须总线恰一次，并新增已强制授权、来源收据 frozen、批次 running 且只含该来源的断言。QQ 入箱触发一次／回调零增量原断言保留。抖音反向腿补非空正文和真实策略、批次证据，并要求中台计数不再增加。
- `webhook_tg_group_quiet_test.go`：`r49TGSetup` 只补全入站／批次表，不改接口；控制腿使用真实群授权、完整持久来源及单条阈值，核对授权 metadata 和冻结批次。每格缓存隔离，销售引擎用既有 fault 接缝终止推理；未验证、无台账、无门控、非问话和日志 reason 的原断言均保留。历史时间的门控样本不改，控制来源使用当前可信时间。
- `webhook_batchk_nonqq_trigger_test.go`：公共库清理补入站政策与收据表，账号均切 enforce／单条阈值，各自缓存隔离；WhatsApp 改实时平台时间、飞书补实时 `create_time`。整个测试明确关闭防抖，防止延迟窗口掩盖第二入口；保留原本地 HTTP 捕获，再用既有 fault 接缝终止推理。企微仍要求入箱一次／回调零次，飞书和 WhatsApp 仍要求入箱零次／回调一次，新增真实来源与批次断言。

R12 产品路径阻塞（静态推断，**未运行时复现**）：`webhook_channel_feishu.go` 的 `dispatchFeishu` 和 `webhook_channel_douyin.go` 的 `dispatchDouyinGeneric` 都用未标记的上下文调用入箱，而 `webhook.go` 的 `handleJob` 仍将这两个渠道送入 `triggerSalesEngine`。真实账号／实时来源／即时防抖下，入箱正例能够进入假 trigger，随后回调又发布一次总线；已有批次还可能阻止第二次生成，但这不构成唯一触发归属。R12 保留零增量断言，不人为给测试调用加 channel-owned 标记、不靠延迟窗口维持表面绿色。由主协调核对最新主干是否已有归属修复或产品裁决，再运行下列组合；本轮不改上述生产文件。

续修运行时交接（均由主协调使用既有安全测试库、唯一 Go 槽顺序执行；本会话没有执行这些命令）：

```bash
# C11：本轮入箱正负控制、文本防抖、租户隔离和重放
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^(TestAIDebounce|TestIngress_(WithChannelOwnedAITrigger_PersistsButSkipsAI|WithoutMarker_StillTriggersAI)|TestInboxIngress_(HandleIngressMessage_TriggersAITrigger|AuthorizedAccountStillRejectsUnknownDirectionAndHistory)|TestReproduce_XhsWeb_NoAITrigger|TestHandleIngressCS01_ReplayNegative_SameEventIDNoSecondInbound|TestInboxTrigger_SeparatesSharedBusinessFactsFromAIContent)' -count=1

# C12：顺序交接、各渠道唯一触发和接管；先保留契约冲突的真实失败
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^(TestAIAgentDirectBinding_OtherTenantReferenceDoesNotBlockDelete|TestTriggerInboundAI_HandsLockToOrderedGenerationWithoutRequestCancellation|TestRunAIGeneration_RejectsChangedCanonicalAgentBeforeInference|TestBatchK_|TestTGGroupSpeakerVerifiedTransportAtHandleJob|TestWeComApplicationMemberReplyAndTakeover)' -count=1
```

前三段交接状态：R2、R3 文本／身份控制及 R11 的夹具补充已提交，运行时全部 **not-run**。待主协调处理或明确裁决的仍有空正文媒体正例、人工锁期消息的解锁追补、飞书／抖音唯一触发归属。当时清单外的 `inbox_ingress_ai_test.go`／`inbox_ingress_dedup_test.go` 三项历史失败转入第四段授权续修。没有修改共享授权／恢复基建、生产实现、主运维报告或其他工作树；本分支不作为可直接集成的绿色候选。

分段范围：`9474bd8d3` 为 R2 与 R13 连接装配（2 个测试 + 本报告），`9dd5cc6f6` 为 R3 与 R13 策略补充（8 个测试 + 本报告）；`dc049dd86` 为 R11/R12（上述 4 个测试 + 本报告）。最初 `003689d4e` 的渠道／控制器修复保留，未 merge／rebase／fetch，未推送或部署。

第三段静态检查：4 个测试的 `gofmt -l` 无输出，`git diff --cached --check` 退出 0；14 个原 Test 入口全部保留，无新增 skip；文档门扫描 400 个 Markdown、断链 0。只核对过源码和暂存差异，未执行 Go 编译、vet、测试或 DB。主协调应先完成上述产品／共享契约裁决，再验证最终组合，不能把本报告的静态通过当作运行时验收。

## 40b8 组合日志续修与发送域只读归因

证据输入是主协调提供的 `contact-action-combination-full-go-20261217.log`，位于同一批准临时目录；SHA-256 为 `9ff74dcbac0eaa11f3ee814e618e5cd477b289b841d6c8bbf8dabfa85dd6a9a1`。主协调报告其基线为 40b8；日志没有本分支候选 SHA，不能把它作为 `9474bd8d3`、`9dd5cc6f6`、`dc049dd86` 的复验结果。其失败位置仍与续修前夹具一致，例如 R2 报 `ai_agent_direct_binding_test.go:240` 创建账号失败，而候选已在创建账号前增加独立渠道。

本会话只读核对日志：第 73／89／201 行分别为 channelgw、controller、repository 的 `ok`；第 140 行 model 失败，第 10302 行 service 失败。行首顶层失败共 51 项，其中 model 2 项、service 49 项。这是主协调已执行的结果，本会话没有重跑。

第四段仅修改以下两个测试文件及本报告，保留原来的 3 个顶层 Test 和 7 个合并子场景：

- [inbox_ingress_ai_test.go](../../user-server/internal/service/inbox_ingress_ai_test.go)：两项失败分别在新日志 2078–2079、2081–2082 行，原正例为无租户／真实账号／策略的裸服务。复用已提交的授权入站夹具，仍要求新消息／群消息各触发一次、参数和群元数据一致；核对原来源的真实批次与 enforce 授权。历史对照必须实际入库且零回复收据；群正例通过真实内容匹配 grant，并增加同账号未授权群零增量；私聊对照也必须真实触发且无群元数据。共享 `fakeAITrigger` 的实现及字段不变。
- [inbox_ingress_dedup_test.go](../../user-server/internal/service/inbox_ingress_dedup_test.go)：新日志 2116–2126 行中五个正例都在触发计数 0 处失败。补单租户 custom edition、隔离缓存、真实小红书／抖音账号、agent、enforce 策略和可信发生时间；三条／两条合并场景分别配置阈值 3／2，独立会话用阈值 1。保留原 1／2 次触发、原顺序正文与各渠道内容隔离断言，逐来源核对冻结收据、命名空间／账号／会话作用域及 running 批次恰含对应来源。`customer` 与 `user` 按既有入站契约作为合法客户类型对照，新增独立 `self`／未知方向／过期消息零触发、零收据与同账号实时正控制；同批次重放仍必须零新增触发且返回 duplicate。

过期帧的负控制不依赖 `QueuedForAI` 文案：`handleIngressSingleForBatch` 对文本可能返回 queued，但 `registerReplyMessage` 的时间门拒绝收据，批尾无法认领。因此检查实际触发、持久来源与收据是否为零，不修改生产返回值，也不将历史帧伪装为实时帧。未知方向和 self 仍要求不入队。

发送授权两项只读结论：

| 新日志行 | 失败与实际停点 | 归因／交接边界 |
| --- | --- | --- |
| 2443–2444 | `TestInboxOutboundCommit_GrantRechecksAuthorization` 在 `inbox_outbound_commit_test.go:47` 的 `queuedBridgeReplyForTest` 失败 | 该包装器第 38 行请求 `DelayedKindQuietHours`，而 `claimDelayedReplyForTest` 第 90 行固定 `quiet := false` 并注入可重试发送错误。第 103–104 行校验任务 kind 与请求不一致而 Fatal；尚未执行第 60 行认领或第 67 行撤权重验。 |
| 2446–2447 | `TestInboxOutboundRecovery_LostPermissionResponseCannotRedispatch` 在同文件第 116 行相同准备过程失败 | 同一静默／send_retry 夹具冲突；尚未执行第 136 行首次提交、第 140 行重启重复许可拒绝、第 151 行 unknown 收敛及之后轮询／推送不得重发。不能据此判定提交授权栅栏退化。 |

两项归发送域／共享延迟夹具负责人，关联 R5。当前 `delayedOutboundIntentPredicate` 第 50 行仍将 quiet_hours 固定 FALSE，仅把 `quiet` 改回 true 不能证明安全契约成立。主协调按最终静默退役／允许的产品契约处理，继续保留撤权重验、不可重复许可、unknown 不重发及迟到 ACK 不覆写断言；此处不恢复旧重放、不改上述共享或 outbound 文件。解除条件是合法来源与授权能够准备出当前支持类别的正式待发记录，然后运行既有 C5。

第四段交给主协调的最小追加命令（未执行）：

```bash
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^(TestInbox_NewMessageTriggersAI_HistoryDoesNot|TestInbox_GroupMessage_TriggersAI_WithMeta|TestInboxIngress_BatchMerge_Scenarios)$' -count=1
```

随后由主协调合并选择 C11／C12 及最终 service 组合。空正文媒体、人工锁期追补、飞书／抖音触发归属依旧是保留原断言的产品／共享路径阻塞，第四段没有用测试改写消除。Go build／vet／test、DB 及外部请求均 **not-run**；没有占用 Go 槽。

第四段静态检查：15 个续修测试文件的 `gofmt -l` 无输出，`git diff --cached --check` 退出 0；400 个 Markdown 扫描断链 0。相对 `003689d4e` 只改 15 个授权 service 测试及本报告，65 个原顶层 Test 全部保留，新增 1 个顶层方向／历史对照；本段保留 7 个原合并子场景并增加 1 个负控制场景，无新增 skip。graphify 重建仍在导入阶段失败：`ModuleNotFoundError: No module named 'graphify'`，未安装依赖或生成产物。运行时验证仍未执行。

## R13 人工接管契约明确后的独立候选

主协调再次明确 `wecom_application_test.go` 归本会话，只改测试夹具；其他候选保持原 SHA 可取。第四段已提交为 `0f073c369`（新消息／群聊和批量合并两个测试 + 本报告）。本段在全文阅读企微测试 328 行后最小修改 `TestWeComApplicationMemberReplyAndTakeover`，其他测试函数不变。

新组合日志 10180–10181 行在原 `wecom_application_test.go:85` 报“企业微信应用配置无效”。只读调用链与发送域提供的归因一致：`verifiedWeComPayload` 先调用 `weComCallbackAccount`，后者在 `!connected()` 时失败；手工服务原本缺少 `eventRepo`，因此尚未验证签名和成员入站。`9474bd8d3` 已将 `model.WebhookEvent` 纳入真实测试 schema 并装入 `repository.NewWebhookEventRepository()`；本段保留该装配，增加 `connected()` 前提断言，不用 nil 仓储或假连接代替。

本段把参数中心的 `bridge.ai_debounce_seconds` 显式设为 0，通过现有 `SetGlobalForTest` 注入带当前参数租户前缀的缓存，并断言 `BridgeAIDebounceSeconds` 返回 0；清空本测试的环境覆盖并在 cleanup 恢复原参数实例。没有改生产默认值，也不以休眠等待窗口回避即时次数断言。

用户给定的当前契约是“人工期非候选按现行入口无 receipt，释放不自动重放，只允许未来新消息”。据此替换旧的解锁后追补人工期 MsgID 5 的正例：

- 原成员私聊文本／重复帧仍只触发一次，保持 group／image／event 不能新增回复、真实 enforce 授权及一条来源批次的断言。
- 人工期 MsgID 5 必须真实入箱、无回复收据；原实时／恢复／延迟／recheck 禁止触发和其他应用隔离断言保留。
- 解锁后 recheck 触发总数仍为 1，MsgID 5 仍无 receipt；随后未来 MsgID 6 必须使总数恰为 2，且新批次只认领 MsgID 6，不能混入人工期消息。
- 新增错误签名与不存在的应用账号拒绝，保留逐次跨租户拒绝，再以同一合法回调继续证明验证入口有效。
- 撤销真实 canonical 账号的私聊回复开关后，未来 MsgID 7 仍入箱但不能触发；全程回复收据只能是两条获准的新私聊。

R13 的旧解锁追补冲突已按用户明确契约在本测试闭环，不再要求共享生产入口登记人工期 receipt；本段没有修改 `ai_reply_recovery*`、`inbox_ingress_recheck_test.go`、其他 R6 用例、发送域或生产实现。空正文媒体与飞书／抖音归属仍交主协调处理；R13 本身的运行时状态仍为 **not-run**。

主协调追加验证命令（本会话未执行，使用既有 Go 槽和安全测试库）：

```bash
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^TestWeComApplicationMemberReplyAndTakeover$' -count=1
```

第五段静态检查：`gofmt -l user-server/internal/service/wecom_application_test.go` 无输出，`git diff --cached --check` 退出 0；文档门扫描 400 个 Markdown、断链 0。暂存范围仅该测试与本报告；8 个原 Test 入口保留，只有成员回复／接管函数体改变，其他函数逐字不变，无新增 skip。schema／eventRepo、原租户／权限／接管负例与新增签名／错账号／撤权／人工期零收据反例已静态核对；graphify 重建仍因缺模块在导入阶段失败。没有执行 Go／DB，运行时结果等主协调统一组合验证。

## 媒体契约与唯一入箱触发：测试先行续修

协调端组合已纳入归属实现和恢复夹具；恢复夹具的收据装配等价改用已合架构构造器 `NewMessageHubRepositoryWithInboundReceipts`，不改变 builder、history、来源或任何业务断言。新媒体契约、回调归属及 FA 恢复待本次组合运行时验证；以下独立分支 not-run 记录保留原时点。

协调端首次组合定向日志 `contact-action-ingress-owner-green-3e76422dc-20261217.log` 实际执行 Service 22.424 秒，唯一失败为 FA 恢复测试读取从未写入的 `reply_auth_enforced` 字段。该次已到达恢复后的生成一次、通知一次及所有持久计数检查，但未运行失败断言之后的快照和重复投递检查，不能记 FA 通过。现按生产 `writeReplyAuthorizationMetadata` 和既有 QQ 控制腿核对正式 `reply_authorization_checked`，并进一步核对 canonical 账号、agent 与策略版本；后续 enforce 资格快照、批次、事件重复投递与未读计数断言全部保留。该变化仅纠正测试字段，不向生产添加标记或放宽授权。

协调端以 `3e76422dc` 加上述两文件修正实跑同一入站组合，日志 `contact-action-ingress-owner-green-corrected-20261217.log`：安全配置预检通过 0.030 秒，Service 定向通过 17.799 秒，退出 0。命令为 `LC_ALL=C GOCACHE=<批准临时目录>/contact-action-go-cache GOFLAGS='-p=1 -run=TestAIDebounce_|TestBatchK_|TestFAChannel03_|TestWeComApplicationMemberReplyAndTakeover|TestQQ_|TestWebhook.*Telegram|TestWebhook.*WhatsApp' GOMAXPROCS=2 make test-service-fast`。这次包含 FA 后半 enforce 资格快照、重复 Receive 零增量与批次／lease／未读保护，以及媒体、五渠道入箱归属、人工期、防抖和 QQ／TG／WA 控制腿；没有 skip，不代表完整 Service 或全 Go 已通过。下文各独立分支 not-run 保留原时点。

用户明确采用只读调查结论，授权本树修改原媒体／BatchK 测试、本报告及 `webhook.go`、`webhook_ai.go`、`webhook_channel_feishu.go`、`webhook_channel_douyin.go`。来源、回复结果、恢复、模型配置、前端及其他 owner 文件不改；Go／DB／build／vet、生产、真实消息、秘密配置、推送部署及监测仍不执行。旧候选 SHA 全部保留，不 merge／rebase／fetch 主干。

媒体权威依据是 [官方媒体留存评估](../../.specify/bugs/official-media-placeholder-loss-20261202/assessment.md) 与现行 `replyMessageEventEligible`：官方非文本保留原始引用供异步下载，不恢复非文本推理；空正文不具备回复收据资格。`v3.128.0` 建立收据／冻结批次，`9a83010db` 引入资格函数时已排除空正文、非文本和占位；[12 月 16 日发布记录](../operations/PROD_TOPOLOGY_CHANGES.md) 继续补批量非文本门禁。旧 MediaExempt 实际是空正文 text 和无租户直接调用，不能作为媒体豁免依据。

第一段先新增 `TestAIDebounce_OnlyEligibleTextCountsTowardReplyThreshold`，完整阅读防抖、公共回复夹具、canonical 策略／映射夹具、入站表集合及来源持久化后复用现有真实 Telegram 账号 41、租户、agent、enforce 策略、独立缓存；阈值设 2，显式即时防抖。四条非候选分别为空 text、blank 原文、无 URL 且带 file_id 的官方图片、带说明和 URL 的图片，逐条核对持久原文／类型／资源／零收据／零触发。后续两条文本仅第二条触发一次，批次来源精确为两条文本；六条重放后仍六行、两收据、一批次、一次触发。旧 MediaExempt 在测试提交中保留，下一适配提交单独退役；不修改生产资格或共享夹具，不用零 trigger 单断言替换旧契约。运行时由主协调统一执行，本树 **not-run**。

归属方案比较：channel-owned 标记可阻止入箱那一臂，却把生成留给 `handleJob → triggerSalesEngine → ensureReplyMessageBatch`；回调不接收 ingress 的人工锁、媒体、去重等完整退出结果，还能绕过入站资格自行 Register，并跳过入箱防抖。选择飞书、抖音及共用 TikTok 官方／generic 分支统一入箱生成，回调只保留独立通知；不扩域接口，不复制销售触发业务。必要通知复用现有 `PublishCustomerMessage` 边界，保留内容审查、GEO 及已有订阅字段；通知不得调用 ensure／Claim 或启动生成，同一权威入站仅一次。TG／WA 的 channel-owned 门控／元数据／合并，QQ／WeCom 的入箱归属保持原状。

归属测试先行段只新增于原 `webhook_batchk_nonqq_trigger_test.go`，旧 BatchK 归属断言留到后续适配。五条真实分发路径为 Feishu、Douyin 官方／generic、TikTok 官方／generic。使用真实渠道账号／映射、agent、enforce 策略、群 grant、持久 webhook 事件及收据批次；零值 WebhookService 仅装配本测试所需仓储，避免构造器后台恢复／投递循环。回调生成计数由既有 SalesEngine 故障注入点记录，先经真实账号授权和单来源批次命中一次证明计数器有效；不把总线计数当作生成次数。

正例核对入箱一次、回调生成零、真实批次精确一条、群／会话／消息／方向／时间／飞书引用及抖音官方信封元数据完整。总线订阅在 `bus.Stop()` 排空后核对一次通知及原租户／账号／客户／会话／正文／事件字段；同一 job 重放后零通知增量，消息／收据／批次／触发不增加。人工锁、撤权、媒体、异租户各自核对零收据／零生成；人工解锁后仅未来文本入批次。人工／媒体保留原账号及私聊授权下的通知，撤权／异租户保持零通知。generic 无媒体类型字段，以真实占位正文验证其归一为非文本。

防抖和阈值均设真实账号阈值 2；首条收据必须 pending 且零批次，第二条仅由入箱冻结精确两来源。防抖对真实缓存 `PopAll` 加同步屏障，仅控制窗口回调放行时刻；不伪造账号 gate、来源或归属标记，放行后等待触发完成并在清理阶段回收回调。等待期间每条新入站仍各通知一次。静态预期 RED 位于重复通知、人工／媒体被回调补登记、窗口关闭前 callback 认领；尚未运行，不声称已观察 RED。主协调负责运行时 RED／GREEN，命令从 `user-server/` 执行：

```bash
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^TestBatchK_IngressOwned' -count=1
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^(TestAIDebounce_|TestBatchK_|TestWeComApplicationMemberReplyAndTakeover$|TestQQ_|TestWebhook.*Telegram|TestWebhook.*WhatsApp)' -count=1
```

媒体测试提交 `40a696499` 保留旧 MediaExempt，可独立取测；随后适配仅删除该无租户、空 text 冒充媒体的陈旧测试，所有有效文本防抖正例与共享 `newDebounceFixture` 签名／实现不变。替代用例具备两条文本正控制和真实冻结来源，并非把旧断言改成 0；无需改变已符合契约的生产媒体门禁。gofmt／暂存差异检查通过，文档门 400 文件零断链；Go／DB 状态仍为 **not-run**。

归属测试提交为 `06b9ea522`，保留旧 BatchK 断言供协调端独立 RED；实现／适配从该提交继续。`webhook_ai.go` 把原销售入口的账号策略、群授权和 Publish 原样抽到 `publishAuthorizedCustomerMessage`，返回原授权上下文供 TG／WA 等既有入口继续使用，业务代码不复制。`webhook.go` 对 Feishu／Douyin／TikTok 只调用该边界并结束回调，完全不进入 ensure／Claim／生成。三个 dispatch 分支改用既有带结果适配器，拒绝或重复即不返回 hub，从而不通知、不重复下载；仍保留原媒体引用和入箱后的首次异步下载。未扩展 IngressPipeline 接口；error-only 管线继续沿用成功即返回 nil result 的既有兼容语义，生产当前使用可返回结果的 concrete ingress。

旧 NonQQ 断言适配为 WeCom 入箱一次／通知零、Feishu 入箱一次／通知一次、WA 入箱零／通知一次；通知通过总线排空后检查。QQ 的原入箱／回调隔离腿保留，Douyin 对照改为两渠道累计入箱两次并保留一次通知和精确来源批次；新归属测试的断言及夹具不因实现改变。四个生产文件的改动只涉及上述控制流与抽取，TG 专用门控／元数据、WA 多消息合并、QQ／WeCom 分发、回复资格、结果和恢复 owner 文件未修改。

实现段静态检查：七个本轮 Go 文件 `gofmt -l` 无输出，`git diff --check` 退出 0。额外运行 `python3 scripts/check-layer-boundary.py` 扫描 2039 个非测试 Go 文件，退出 1，唯一命中 `controller/report.go` 的 repository import；该文件从起始基线 `63d7b7b5f6b8e9e0175e6f2e265700ea2ffe656d` 至本轮无差异，最近来源为 `3fb4aac50a294878040369ce6f2ef7a555b7516e`，不在当前 owner 范围，未改写。协调端需由该领域 owner 修复并重跑此门后才可集成，不能把本段视为候选组合绿灯。Graphify 重建仍在导入阶段报 `ModuleNotFoundError: No module named 'graphify'`，无依赖安装或生成物；补齐既有工具环境后再执行仓内重建命令。本会话 Go／DB／build／vet 仍为 **not-run**，RED／GREEN 和 TG／WA 等运行时回归均由主协调统一执行。

## 70fb 组合新增 FA-CHANNEL-03 夹具续修

主协调报告完整 Service 用时 706.357 秒，原 49 项降为 5 项，并追加授权本会话修改 [webhook_channel03_fa_test.go](../../user-server/internal/service/webhook_channel03_fa_test.go)。本次只读证据为批准临时目录中的 `contact-action-service-combination-70fb68144-final-20261217.log`，SHA-256 `1331616662c8f562a34b0d782de322a559fe14d36652a2cc1b7cd202cfdab664`。第 9507 行故障注入后保持未处理，第 9508 行恢复被 `reply_binding_changed` 拒绝，第 9509–9510 行原测试报生成入口 0。该日志来自协调端运行，本会话没有重跑，也不据此判定后续候选已绿。

全文审核原 152 行测试及授权、策略、入站收据、批次、会话事务和事件去重调用链：原 `NewTestDB` 未包含 `AgentQualityPolicy` 等共享入站表，清理账号却保留按 canonical ID 查询的旧 current policy，存在绑定不同 agent／platform 的残留策略被正确拒绝的路径；日志仅证明拒绝原因，不声称已查 DB 确认残留行。原正文为空，修好策略后也无法证明生成正例；总线通知发生在批次和引擎之前，其计数不能代替 AI 入口计数。生产 guard、来源资格与公共夹具全部保持原样。

本段最小夹具改用已有 `inboundfixture.NewTestDB` 入站表集合，加本测试所需事件、Custom 账号、agent、会话及回复批次三表；真实 platform→canonical 映射、私聊绑定、单条阈值和当前 enforce 策略由既有只读夹具建立。手工装配真实仓储／授权／绑定服务，不启动构造器的恢复或投递后台任务。保持 `dispatchChannelFn` 故障注入，成功分支调用现有 `WithInboundReceipts(buildAgentQualityReceipts, false).CreateWithInboxTx` 事务，一次持久化权威 hub、资格快照和收件箱会话；回调自行经过真实授权、Register 和 Claim，不伪造批次或放松入箱标准。

首次事件通过真实 `Receive` 持久接受；分发失败后，同一个事件仍 `processed=false`／无 processed_at／待恢复数 1，权威消息、会话、回复收据／批次和回复资格快照均 0，通知与引擎入口均 0。解除故障后重用同一事件 ID 与原始正文，要求 processed=true、待恢复数 0、权威 hub／会话／回复收据／批次各 1，当前租户、canonical 账号、agent、enforce/version 1 资格快照匹配；通知恰一次，既有 SalesEngine fault 接缝必须真实命中一次并核对请求身份和精确单来源 frozen 收据／running 批次，再终止推理，避免模型或真实出站。通过 `Receive` 再投同一事件必须 accepted+duplicate，分发、通知、生成和各持久计数无增量，批次 ID／lease token 及会话未读数保持原值。此处只覆盖正式 admission 的重放，不冒充恢复扫描器或出站投递验收。

协调端可在已纳入 `06b9ea522`／`962e96978` 的候选组合中追加（本会话 **not-run**）：

```bash
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^TestFAChannel03_DispatchFailureStaysRecoverableThenRecovers$' -count=1
```

仅修改该独立测试及本报告；媒体测试 `40a696499`／适配 `ecd97c0ef`、归属测试 `06b9ea522`／实现 `962e96978` 保持可分别取测。另复核 Douyin 的无 peer／self 证据路径：`ApplyInboundDirection` 对 unknown 只降级 self／agent，保留官方／generic 的 customer，不会阻断本轮正例；未修改方向门或插入测试归属标记。graphify 在本段代码修改后仍因缺模块于导入阶段失败，解除条件沿用上节；不安装依赖、不生成产物。Go／DB／build／vet、生产与外部消息仍未执行，运行时验证由主协调统一安排。

本段静态证据：`gofmt -l user-server/internal/service/webhook_channel03_fa_test.go` 无输出；`git diff --cached --check` 退出 0，具名暂存仅上述两文件；`python3 scripts/check-md-links-offline.py .` 扫描 400 个 Markdown、断链 0。唯一原 Test 入口保留，无新增 skip、说明性注释、生产改动或公共夹具变更；尚不具备运行时通过结论。

## eba5292ca 组合：抖音重复分发旧断言适配

主协调报告原 BatchK／AIDebounce／FA／QQ／TG／WA 定向组合实跑 17.799 秒通过，随后完整 Go `eba5292ca` 结束 exit 2。本会话只读批准日志 `contact-action-full-go-eba5292ca-20261217.log`，SHA-256 `20afc5724de7f3e0766cc855eb39090c1b24758aa48deeb0aff9d60d7de9891d`：25903–25904、25908–25909、26065–26066、26080–26081 行分别为两条 BatchG 和 generic 的稳定键／空内容测试，均停在重复分发要求第二个 hub 非 nil 的旧断言。主协调的定向结果不覆盖本段新文件树，本会话不重跑、不将其记作本候选 GREEN。

获准范围仅 [webhook_batchg_douyin_test.go](../../user-server/internal/service/webhook_batchg_douyin_test.go)、[webhook_channel_douyin_test.go](../../user-server/internal/service/webhook_channel_douyin_test.go) 和本报告；原两个文件分别 574／104 行已全文阅读。调用链核实：`962e96978` 已使官方／generic dispatch 读取 concrete ingress 的 duplicate 结果，并返回 `(nil, nil, nil)`，`handleJob` 因无 hub 不再通知；这是既定控制流。真正稳定的对象是同一租户／账号／会话／消息 ID 的持久来源，不能再通过返回第二个内存 hub 来验键稳定。`InboxIngressService` 在重复退出前会尝试幂等 Register，因此同时核对 receipt、scope、batch 和 lease，避免只验 hub 数量造成假绿。

四项测试改用两文件内新增的 `douyinReplayFixture`，复用只读的真实授权入箱夹具，具备 custom edition、租户、真实 canonical 账号／agent、current enforce 策略、单条阈值和独立内存缓存。显式防抖 0；会话写入走真实 InboxService＋仓储事务，客户档案增强未装配；WebhookService 手工装配，不启动 worker、恢复扫描或投递循环。既有 `dispatchChannelFn` 只包裹实际 `dispatchDouyin` 来读取返回值，真实 `handleJob` 负责授权通知；不伪造入箱结果、guard 或归属标记。原 `gDySetup`、`newDouyinGenericTestService` 和未点名的其他 17 项原测试体保持原样，其他文件 owner 不改。

文本正例首次必须真实入箱、认领精确单来源 frozen receipt／running batch、只入箱触发一次；官方样本保留原报文形态并将发生时间明确更新为实时，避免以 2023 年历史消息冒充生成正控制。长账号用真实账号名称解析，仍验证键包含原长账号、无官方 base64 特殊字符、长度 ≤100 及原官方 ID 留在 extra；沿用现有数值账号通知门，其通知计数 0，其他数值账号正例各通知 1。首次保存整个持久状态，重复消息必须返回 nil hub／extra、零通知，并逐字段比较原 hub（包括 ID、MsgID、source／sender、时间、extra）、三模块 quality receipts、会话未读／总数、reply scope／receipt／batch、lease token／until 以及入箱／回调生成次数，必须完全不变。

四项均有第三个不同来源的正控制：官方 ID 测试仅替换 server_message_id，缺 ID 与 generic 按不同正文生成独立内容键；必须真实新增第二条 hub、会话未读累计到 2，且不改写原来源。前三项保留首批活动 lease，此后的新来源只增加 pending receipt，仍一批次／一次入箱触发，不通过手动结束批次改变被测状态。空内容后则投递有效新文本，要求新批次仅包含该文本，原占位来源不得计入。

空内容还有一个独立的静态产品缺口，不能用旧的无账号夹具掩盖：本树 `dispatchDouyinGeneric` 先把空正文转换成 `[douyin generic event]`，将该占位文案作为 `text` 传给 ingress；它不在现有 `PlaceholderMsgType`／`isPlaceholderOnlyMessage`／平台系统通知词表中，且没有保留原空正文标记。当前有效账号、实时来源和阈值 1 下，现行 `replyMessageEventEligible` 会把它视为文本并登记收据，随后可能认领／触发。因此 `TestDispatchDouyinGeneric_EmptyContentStable` 保留“首条占位来源持久化、重放 nil／零增量、空内容零 reply receipt／scope／batch／生成、未来新文本正常”的强断言；预计会暴露该缺口，尚未运行，不能声称已观察 RED。没有将期望放宽为生成 1、删除空内容断言、关闭 AI、抬高阈值、加人工锁、伪造媒体或缺失仓储来获得表面通过。

本次授权明确禁止改生产 dispatch 或其他 owner 文件，因此本段只提交可复验测试与证据，不修上述产品缺口；也不将此候选标记为可直接集成的绿色结果。闭环触发条件：主协调在候选组合中运行下列命令确认实际空内容行为，再由其指定生产 owner 保留原占位来源并确保原始空正文不能登记回复收据／触发生成；仍须保留新文本正例和唯一入箱生成边界后复验。

```bash
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^(TestBatchG_DispatchDouyin_(MsgIDDeterministicAndWithinColumnLimit|MissingServerMessageIDFallsBackToContentKey)|TestDispatchDouyinGeneric_(MsgIDStable|EmptyContentStable))$' -count=1
```

本段 Go／DB／build／vet、真实消息、生产配置、主工作树、监测与推送均 **not-run／未操作**。已交付候选链至 `81a5b0c92` 保留原提交，不重写历史；本段验证命令仅供主协调使用。

收尾静态核对：两个改动测试文件 `gofmt -l` 无输出，`git diff --check` 退出 0；只读范围检查确认仅三个授权文件、21 个原 Test 入口全部保留，17 个未点名 Test 与原共享 helper 逐字不变，无新增 skip 或说明性注释。所有持久来源增加非空／≤100 字符消息键检查，已有 running 批次必须有非空 lease token 且到期时间晚于创建时间；重放前后继续比较整个 lease。代码修改后再次执行 graphify 重建命令，仍在导入阶段退出 1：`ModuleNotFoundError: No module named 'graphify'`，未安装依赖或生成产物；由主协调补齐既有工具环境后再重建。

具名暂存后三文件 `git diff --cached --check` 退出 0，工作区与暂存内容一致；`python3 scripts/check-md-links-offline.py .` 按 Git 索引扫描 400 个 Markdown，断链 0，退出 0。以上均为静态证据，不替代主协调的 Go 编译及运行时验收。

## 73bf69d93 组合：实际空内容 RED 与抖音家族夹具补齐

主协调已将 `c2e67b4f1` 纳入主干为 `73bf69d93`，并授权本树继续修复上述产品缺口与 legacy 夹具。本次完整只读批准日志 `contact-action-evidence-contract-red-73bf69d93-20261217.log`（362 行），SHA-256 `cf14e935039dd30d184828c021c05b985a551af086b142078fa8cc68f9fd99fa`。第 354–358 行证明 `TestDispatchDouyinGeneric_EmptyContentStable` 在原测试第 253 行实际 RED：首条占位来源及会话各 1、资格快照 3、reply 资格 `eligible/qualified`，reply receipt／scope／running batch／ingress trigger 各 1、callback generation 0。首次一次授权通知和重放 nil／零通知／完整持久状态不变断言均已先走过，失败是合成占位被当成有效正文，不能归因于缺表。

同一日志第 238–325 行的 TikTok 平台隔离、BatchG 官方信封／群聊／出站／两种 content／媒体词表／跨账号测试则停在 `agent_quality_receipts` 缺表，导致入站事务回滚；同段 `[WebhookRecovery] scanner started` 与 `reach_delayed_outbound` 缺表来自旧 `NewWebhookService` 构造器启动的后台任务。二者独立于空内容产品缺陷；LLM、迁移、线索 HTTP 重试等日志失败由主协调和对应 owner 收口，本树未修改这些领域。

本段先只改 [webhook_channel_douyin_test.go](../../user-server/internal/service/webhook_channel_douyin_test.go)、[webhook_batchg_douyin_test.go](../../user-server/internal/service/webhook_batchg_douyin_test.go)、[webhook_batchc_tiktok_test.go](../../user-server/internal/service/webhook_batchc_tiktok_test.go) 和本报告。三个测试文件均全文审核。`newDouyinGenericTestService` 使用标准 `inboundfixture` 表集合，补齐本场景的 webhook、会话、路由、reply scope／receipt／batch 和延迟回复表；真实租户 501／Custom edition、独立内存 cache、防抖 0、真实入站及会话仓储，手工装配带 stop channel 的 WebhookService，不启动 worker／恢复扫描器／延迟派发循环。所有共享 helper 消费方和 TikTok 文件的三个直接构造点统一复用该装配；全局 ingress 在测试后恢复原实例，数据库检查带实际租户上下文。旧平台标记、平台／账号键隔离、媒体类型词表、官方字段与时间断言保留。

官方出站控制另补真实 canonical 账号的 `self_identify_name=seller-open-id`，通过现有 `ChannelAccountIdentitySource` 从真实账号表读取，防止缺少自身证据时 `agent` 被服务端方向判定正确降级为 unknown。原返回 hub 的 outbound／sender／source 断言保留，并增加真实持久来源的对应断言；未更改方向生产 guard。

原四项强回归继续保留；`douyinReplayFixture` 仅参数化平台，以同一真实授权装配覆盖 Douyin／TikTok。新增两项 Test 入口（六个子场景）：两平台的空字符串／仅空白正文必须按原平台合成固定占位、保存 text 类型来源与 `synthetic_content=true`，通知一次，三模块快照保留但 reply 资格 excluded，reply scope／receipt／batch／两条生成入口为零；重放返回 nil 且完整持久状态不变；随后有效新文本必须独立入箱、通知一次、资格 eligible、认领只含该文本的真实来源并从 ingress 触发一次。两平台用户实际输入相同占位字面值时，则要求不带合成标记、正常 eligible／冻结收据／running 批次／精确来源认领／单次 ingress 和授权通知，防止字符串黑名单或关闭账号 AI 造成假绿。

本段尚未修改生产实现。既有实际 RED 来自主协调；新六个子场景与夹具修复均未本地运行，不能声称新增测试已观察 RED 或已转 GREEN。后续最小修复需在适配器真正合成正文时写入来源标记，复用持久化后的非用户文本门与回复收据资格门；不能把该占位加入持久化前丢弃集合。对比依据：`source_placeholder` 是归一化原文，官方 `dy_message_type` 和媒体类型用于保留媒体，`isPlaceholderOnlyMessage` 却会在持久化前提前返回，不能用于本场景。当前 checkout 不含 `graphify-out/`；spec-kit 三命令体目录亦缺失，沿用既有 assessment 和本报告记录根因、修复边界及验证状态，不新建或覆盖历史报告。

主协调可先对本测试提交独立运行，再纳入随后实现提交复验（本会话全部 **not-run**）：

```bash
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^(TestDispatchDouyinGeneric_|TestDispatchDouyin_|TestBatchG_|TestDispatchToChannel_DouyinFamilyKeepsChannel$|TestTriggerBridgeDMOutreach_EnqueuesUnderOwnChannel$|TestLeadAdapterForTikTokIsNotDouyin$)' -count=1
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^TestDispatchDouyinGeneric_SyntheticContentDoesNotQualifyForReply$' -count=1
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^TestBatchG_DispatchDouyin_MsgTypesInsideHubVocabulary$/^emoji$' -count=1
```

独立选择用于确认夹具不依赖此前测试残留表；按既有测试规范由主协调持有 Go 槽、测试数据库配置和候选组合验收。本树不运行 Go／DB／build／vet，不操作生产、API、秘密、主工作树、监测、推送或发布。

夹具段静态证据：三个改动 Go 文件 `gofmt -w` 退出 0，随后 `gofmt -l` 无输出；`git diff --check` 退出 0。只读范围与 Test 入口检查确认仅上述四文件有差异，原 27 个 Test 入口全部保留，新增两项，无新增 skip／说明性注释／构造器后台任务。代码改动后执行要求的 graphify 重建命令，在导入阶段退出 1：`ModuleNotFoundError: No module named 'graphify'`；未安装依赖或生成产物，解除条件仍为主协调补齐既有工具环境后重建。

## 2ecf9cf50 后续：合成正文排除的最小生产修复

夹具／测试已先独立提交为 `2ecf9cf50`；该段具名暂存四文件 `git diff --cached --check` 退出 0，Markdown 门扫描 400 个文件、断链 0。之后的生产修改仅落在已全文审核的 [webhook_channel_douyin.go](../../user-server/internal/service/webhook_channel_douyin.go)、[message_kind.go](../../user-server/internal/service/message_kind.go)、[agent_quality_receipt.go](../../user-server/internal/service/agent_quality_receipt.go)；本段不再调整测试期望或夹具。

通用适配器按原始 `ParsedPayload.Content` 的 TrimSpace 结果判断是否真正需要合成正文；仅此时沿用 `[douyin generic event]`／`[tiktok generic event]` 原占位文案、既有平台／账号／sender 内容哈希键和 text 类型，并向返回 hub 及入站 event 写入布尔 `synthetic_content=true`。真实非空文本（包括与占位完全相同的用户原文）不带该标记。空内容的原稳定键不变，仅空白输入归入同一空内容路径；未改官方信封解析、媒体词表、账号隔离、时间和资源下载逻辑。

共享 `isNonTextMessage` 增加该来源标记判据，使既有 `replyMessageEventEligible` 在首次及 duplicate 分支均拒绝登记 reply receipt／scope，且单条与批量 ingress 在持久化之后即停止回复触发，不进入防抖／认领／生成。`isPlaceholderOnlyMessage` 和其字面集合原样保留，因此合成占位不会在持久化前被丢弃；消息的展示 text 类型也不被伪装成 image 等媒体。持久资格构建只在 reply 模块明确将该来源保留为 `excluded/synthetic_content`，继续保存三模块审计快照及账号／agent／策略信息；未更改其他模块资格、账户开关、阈值或历史数据。回调继续只保留原授权通知边界，首条新占位可通知、duplicate nil 不再通知，不恢复回调生成。

上述是静态调用链与代码差异结论，尚无本候选的运行时 GREEN。主协调需按上节命令验证实际 RED 转绿，再覆盖共享谓词、归属、防抖和通知链路（本会话 **not-run**）：

```bash
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^(TestIsNonText|TestIsPlaceholder|TestNormalizeEventRewritesPlaceholderMsgType|TestBatchK_IngressOwned|TestAIDebounce_)' -count=1
```

实现段三个 Go 文件 `gofmt -l` 无输出、`git diff --check` 退出 0。代码修改后再次尝试 graphify 重建，仍在导入阶段因缺少模块退出 1；无依赖安装或生成物。完整编译、Go／DB／build／vet、API、生产、秘密、主树、监测、推送和发布继续未执行；对应验收与工具环境解除条件由主协调持有，不能据此静态证据直接集成或发布。

额外静态范围检查确认只修改上述三个生产文件与本报告，imports 全部不变，无新增 SQL／goroutine／说明性注释；官方分支、`isPlaceholderOnlyMessage`／占位字面集合和已提交测试逐字不变。分层门再次扫描 2039 个非测试 Go 文件，退出 1，仍仅命中 `controller/report.go` 的 repository import。`git diff 63d7b7b5f6b8e9e0175e6f2e265700ea2ffe656d -- user-server/internal/controller/report.go` 无输出，最近提交仍是 `3fb4aac50a294878040369ce6f2ef7a555b7516e`；确认是原基线、对应 owner 未收口的范围外阻塞，未接管其文件。主协调需先处理该分层门，并在最终候选组合执行上文动态验证，才可解除集成阻塞。
