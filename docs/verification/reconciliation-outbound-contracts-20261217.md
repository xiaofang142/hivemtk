# 延迟回复、人工接管与出站路由对账（2026-12-17）

基线 `40b8d5536`，分支 `fix/reconciliation-outbound-contracts-20261217`，工作树 `/Users/xiaofang/worktrees/hivemtk-reconciliation-outbound-contracts-20261217`。本会话负责 R4/R5/R6/R10/R14；集成、Go/DB 验证与发布由主协调负责。本会话不占用重型槽、不连接数据库、不发送真实消息、不恢复 paused 循环、不安装依赖、不操作部署。运行时状态为 **not-run**。

## 逐项证据、方案与决策

| 项目 | 根因证据 | 比较与决定 | 验收条件 |
| --- | --- | --- | --- |
| R4 follow-flush | `bridge_follow_flush_test.go` 固定账号 41，未建账号策略；复活 SQL 现检查可信来源、批次与授权；开关未显式设置。 | 补真实 enabled 渠道账号、回复策略、custom edition、显式 follow-flush 开关；保持来源与认领谓词。 | 仅目标合法失败行恢复；保留已投递、历史、其他会话与已用预算；quiet_hours 不成熟。 |
| R5 延迟契约 | `delayed_reply_fixture_test.go` 固定 quiet=false，却按传入 kind 校验；`delayed_outbound_delivery_policy.go` quietHours=FALSE；StageQuietHoursReply 在事务读回失败。 | 保留退役。拒绝 quiet=true 或放宽仓储通绿；安全租约/权限/ACK 用合法 send_retry，退役 quiet_hours 独立负例从可信正式来源构造历史数据。 | quiet_hours 不暂存、不认领、不派发；合法 send_retry 原身份一次交接；unknown、partial、缺回执、过期租约均不可重发。 |
| R6 人工接管 | `inbox_ingress.go:677–687` 记录 human_locked/skipped，持久化后返回，未 registerReplyMessage；旧用例要求 pending。 | 比较人工期非 AI 候选与登记 skipped 收据：前者符合当前入口且不会新增调度状态，选前者。skipped 终态需跨入口/共享收据改动，未证明必要，不实施。 | 锁期入站持久化、收据零新增、AI 零增量；释放本身不补答，之后批次仅包含新消息，人工已答不补发。 |
| R10 WeCom 回退 | `outbound_impl_wecom.go` 先按 isWeComExternalRecipient 分路由，成员应用确定失败又调用 externalcontact；golden api_err 明确多一次副作用。 | 保留明确外部联系人标记或 wm/wo 路由；成员应用失败不能改变接收人类型，删除后置跨路由回退。golden 保持原冻结契约。 | 成员确定失败仅调用 message/send，unknown/缺回执不回退；外部联系人仅调用其已识别路由；配额仅结算一次。 |
| R14 WhatsApp 缺回执 | 手工 sending 行缺 correlation、origin、HubExtra、来源、batch，被 ConfirmReplayLease 正确拒绝，未触及 HTTP。 | 从正式来源/批次/AI 出站生成 send_retry 并取得完整租约，替换 sender 为真实 WhatsApp 实现但 HTTP 全量本地 stub；静默分支归退役负例。 | 本地 HTTP 恰一次，原任务与原出站 unknown、无 SentAt、不增加预算、不产生新出站；再次 replay/claim 均不再调用。 |

R5 产品裁决来源为 [线上拓扑台账](../operations/PROD_TOPOLOGY_CHANGES.md) 的 2026-12-16 删除静默记录：删除 AI 回复静默活跃调用，v3.157 将旧 pending quiet_hours 标记 superseded；reach 营销 quiet-hours 是独立链路，本轮不修改。保留历史负例只用于合成测试数据，不重放生产历史。

## 实施顺序与所有权

先收敛 R5/R14，再处理 R4/R6/R10。每文件全文阅读后明确修改，测试保持本地 stub，不启动新后台消费者来替代断言。唯一拟改生产文件为 `outbound_impl_wecom.go`；若发现需要修改 `inbox_ingress.go` 或共享入站夹具，交主协调裁决，不自行编辑。主报告保持只读；本文件保留决策与实际验证证据。

## 验证状态

实施前评估完成，Go/DB/build/vet 均未执行。后续逐段记录 gofmt 与差异结果；静态检查不代表运行时通过，候选未经主协调执行相关 Go 检查前不得视为验收绿灯。

### 第一段：R5/R14 静态实施

执行租约夹具只接受 send_retry；新增专用历史 quiet_hours 构造器，使用真实账号、入站、回复批次与正式出站后直接插入合成历史任务，不走已退役暂存正例。旧 quiet-hours 的通用租约、权限、ACK、启动、TTL 与身份测试改用 send_retry；静默入队测试改断言拒绝并回滚，历史静默测试断言不可认领、不交接且原身份不变。

`TestSendRetry_OnlyConfirmedHandoffIsSent` 保留旧确认/确定失败/空类别/重复/旧令牌分支，并增加 unknown 与部分回执均不重发；retryable 错误只在原任务增加一次退避预算。`TestSendRetry_BridgeClaimsGeneratedSourceWithSeparateFIFOReceipt` 保留来源收据与计数收据不同的 FIFO 保护。R14 使用完整租约的 WhatsApp 正式出站，HTTP 替身返回空 messages，再断言两端 unknown、同租约不重复、不可再认领且仅原任务/原出站各一条。共享延迟 DB 夹具显式清理被授权谓词读取的 AgentQualityPolicy/ReplyGroupGrant，避免前序策略污染。

实际检查：14 个修改 Go 测试文件 `gofmt -w` 退出 0；`git diff --check` 退出 0。graphify 命令在导入时退出 1（`ModuleNotFoundError: No module named 'graphify'`），未开始重建；遵守不安装依赖限制。Go/DB/build/vet 未执行，运行时仍 not-run。

### 第二段：R4/R6 与 R14 夹具复核

R4 复用延迟测试库，创建 enabled 渠道、真实账号与回复策略，以 custom edition 和显式 `bridge.follow_flush_backlog_enabled=true` 进入生产刷新入口。保留历史、已投递、其他会话及 9 次已用预算断言；新增来源与批次完整但未开启回复策略的账号，刷新后仍须 send_failed，预算及失败原因不变。未修改任何来源、授权或认领谓词。

R6 显式配置参数中心的 `bridge.ai_debounce_seconds=0`，替换已退役的环境变量输入。人工期入站通过真实入口持久化，分别在人工回复前、释放后、新消息批次消费后验证它的回复收据始终为零；释放后触发总数仍为 1，只有新消息将其增至 2。复用 `requireClaim` 确认新批次恰含新入站一条，与首轮批次不同。保持接管、释放、人工回复及坐席计数的原断言；未编辑入站实现或共享入站夹具。

R14 追加静态隔离修正：原测试只 AutoMigrate WhatsApp 账号表，不清理前序用例数据；现将 `WhatsAppCloudAccount` 纳入已认领的 `outboundParityDB`，避免正式租约准备后插入本地凭据账号时主键碰撞。保持租户、channel 命名空间、渠道账号、回复策略、来源与批次的一致性；真实 sender 只读取同租户、同数值账号的合成 WhatsApp 凭据，所有 HTTP 仍由本地 transport 截获。

实际检查：本段四个 Go 测试文件 `gofmt -l` 退出 0、无输出；`git diff --check` 退出 0。逐文件静态复核后未修改生产入站、来源守卫或共享入站夹具。Go/DB/build/vet 未执行，运行时仍 not-run。

### 第三段：R10 成员应用路由

删除 `outbound_impl_wecom.go` 中成员应用发送确定失败后的 externalcontact 二次发送，仍按原有群聊、明确外部联系人、成员顺序分路由。`wecom_outbound_routing_test.go` 使用本地 goldenRouter，九个场景覆盖成员成功、API 明确拒绝、无效成员、缺回执、无效 JSON、HTTP 故障和三种明确外部联系人身份；每次恰一条 token 请求和一条选定路由发送，检查正文收件人类型，成员使用 touser 字符串，外部联系人使用 external_userid 数组。日用量从 3、累计量从 9 开始，确定失败净增 0，成功及未知净增 1，防止零值掩盖多次退款。

主协调提供的新基线日志 `contact-action-combination-full-go-20261217.log:7489` 再次记录 golden 期望 2 次、实际 3 次，第三次为将 `staff` 放入 external_userid 的 externalcontact 发送。本段未更新 golden；主协调复验时须继续核对原冻结序列。按用户限制没有执行先红后绿或任何 Go/DB，生产修复仍是待运行时验证的最小候选。

实际检查：两个 Go 文件 `gofmt -l` 退出 0、无输出；`git diff --check` 退出 0。生产差异仅删除五行后置回退。运行时仍 not-run。

## 新基线日志的只读追加归因

主协调报告基线 `40b8d5536` 完整 Go 退出 2。仅按批准路径读取 `/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/contact-action-combination-full-go-20261217.log`，SHA-256 为 `9ff74dcbac0eaa11f3ee814e618e5cd477b289b841d6c8bbf8dabfa85dd6a9a1`。该日志不含本分支候选，不是候选运行时结果。

### 提交许可与许可失联两项

两项均位于 `inbox_outbound_commit_test.go`。日志 2442–2447 行分别出现 `correlation_id=reply-quiet_hours`、随后报“未生成同一身份、范围和正文的待处理任务，错误 <nil>”。测试入口是第 47、116 行，均先调用 `queuedBridgeReplyForTest`；基线该函数第 38 行请求 quiet_hours，但 `delayed_reply_fixture_test.go` 固定 `quiet := false`，注入可重试错误后实际形成 send_retry，第 111 行按请求类别校验时终止。因 t.Helper，上报的是两条顶层调用位置。两项本次均未走到认领、授权撤销、提交许可或恢复断言。

只读核对下游未发现本日志能证明的新生产缺陷：`inbox_outbound_commit.go:33` 在当前栅栏查行后重新核对 capability；`message_hub_outbound_commit.go:58` 只允许当前 inflight 租约原子转 committing，重复许可应拒绝。`outbound_delivery.go:136` 对 Reclaim 页的 committing 行直接进入安全收口，`message_hub_delivery.go:45` 允许其独立于已撤销授权进入过期回收；`message_hub_inbox_outbound.go:99` 调用 `ReclaimCommittingOutbound`，写 unknown/outbound_commit_expired，后续认领资格和 ACK 条件均排除该终态。因此本次首因仍归 R5 夹具冲突；下游契约是否通过须先准备合法 send_retry 后实跑两项，不能根据准备阶段失败放宽授权或恢复逻辑。

所有权说明：用户追加只读要求前，第一段 `a9d7bde4a` 已将该文件共享 helper 的类别一行改为 send_retry，两条测试体未改；追加指令后不再编辑该文件，也未修改提交、ACK、恢复生产实现。主协调可先审核这笔已有的一行差异，再选择是否纳入组合验证。

### WeComApplicationMemberReplyAndTakeover

新日志 10180–10181 行仍在首次 dispatch（`wecom_application_test.go:85`）报配置无效。测试第 64 行的手工 WebhookService 仅有 wecomRepo/ingressSvc；`webhook.go:374` 的 connected 要求 eventRepo 已装配且 Connected，`webhook_channel_wecom.go:433` 在验签前检查该条件，第 485 行统一返回配置无效。故尚未触及成员入站、回复批次和接管断言，此为原报告 R13 的独立装配缺口，不属于 R10 后置出站路由回退。

建议 R13/主协调在自己的文件内显式装配连接的 eventRepo 并补 WebhookEvent 测试表，使用参数中心显式关闭测试 debounce；不需放宽生产 connected/验签。随后仍须核对 platform 账号映射和人工期非候选与后续 recheck 的契约，当前日志尚不能给出这些后续断言的结论。本分支未编辑 `wecom_application_test.go` 或 recovery 实现。

## 主协调运行时验收入口

基线 `40b8d5536`，按本分支提交顺序应用候选。以下命令仅供主协调在 `user-server/`、既有安全测试库与本地 HTTP 替身环境、唯一 Go 槽内执行；本会话未执行这些命令。

```bash
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^(TestFlushConversationBacklog_|TestOfflineReplayService_|TestDelayedReplayPermission_|TestReplayDelayedOutbound_|TestOutboundLifecycleParity_|TestNewWebhookService_(DrainsDueDelayed|ExpiresStaleDelayed)|TestEnqueueDelayedOutbound|TestDispatchDueDelayedOutbound|TestSendRetry_|TestQuietReplay_|TestReplayLease_)' -count=1
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^(TestCS04_TakeoverStateChain_FullJourney|TestWhatsAppMissingReceiptStopsDelayedReplay|TestWeComOutboundRouting_MemberFailureCannotBecomeExternalContact|TestOutboundBehaviorFreezeGolden)$' -count=1
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^(TestInboxOutboundCommit_GrantRechecksAuthorization|TestInboxOutboundRecovery_LostPermissionResponseCannotRedispatch|TestInboxOutboundAck_)' -count=1
GOMAXPROCS=2 go test -p 1 ./internal/service -run '^(TestWecomSender_|TestWeComApplication|TestWhatsApp)' -count=1
GOMAXPROCS=2 go build -p 1 ./internal/service
GOMAXPROCS=2 go vet -p 1 ./internal/service
```

第一条已补入改名后的 `TestSendRetry_`，不能只沿用旧 C5 的 `TestQuietReplay_`。第二条保留冻结 golden；第三条为追加只读两项与同文件 ACK 消费者；第四条覆盖发送器、R13 装配与 WhatsApp 同表消费者，其中 R13 仍由主协调负责。编译范围仍为整个 service 包；未完成相应运行时验证前不集成、不发布。
