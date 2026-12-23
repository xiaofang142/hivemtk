# 渠道 AI 自动回复策略：服务端统一配置

本文件区分入站上报、AI 生成和出站投递。排查空队列时，分别确认消息是否入库、是否生成正式回复，以及领取时是否仍具备投递资格。

## 结论

是否允许某条入站消息触发 AI 自动回复，由**服务端统一策略**判定，不再有渠道专属的硬编码分支。默认策略拒绝 SageX 标记事件（个人微信入站为“仅入库不回复”），可通过后端环境变量调整。

## 统一判定入口

`user-server/internal/service/channel_auto_reply_policy.go`

```go
if decision := ResolveChannelAutoReplyPolicy(event); !decision.Allowed {
    s.recordAITriggerDecision(ctx, event, "skipped", decision.Reason)
    return
}
```

判定顺序固定，所有渠道共用：

1. 事件 `Extra` 命中拒绝标记列表 → 拒绝，reason `<marker>_notification`（默认 `sagex_notification`）。默认只匹配顶层 `sagex` 标记；`ctx.sagex` 是桥接上下文元数据，单独存在时不再触发 `sagex` 拒绝（如确需拒绝 `ctx.sagex`，须显式把 `ctx.sagex` 加入拒绝标记列表）。
2. 事件渠道命中拒绝渠道列表 → 拒绝，reason `channel_policy_disabled`；
3. 其余放行，继续走账号级策略。

## 后端配置

| 变量 | 默认值 | 说明 |
|---|---|---|
| `AI_AUTO_REPLY_DENIED_MARKERS` | `sagex` | 逗号分隔；事件 Extra 出现同名键即拒绝，reason 为 `<marker>_notification`；默认 `sagex` 只匹配顶层 `sagex` 键 |
| `AI_AUTO_REPLY_DENIED_CHANNELS` | 空 | 逗号分隔；按 `event.Channel` 匹配，命中即拒绝，reason 为 `channel_policy_disabled` |

显式设置为空字符串表示清空该列表（例如 `AI_AUTO_REPLY_DENIED_MARKERS=` 会放行 SageX 标记事件）。两个列表均为空时，所有渠道都进入账号级策略。此配置只控制生成入口。

## 抖音、小红书、QQ 私信投递（2026-12-23）

1. SageX 上报的 `sagex`、`ctx.sagex` 保留在原始入站记录中。服务端丢弃入站指定的 `delivery_route`，仅对有发送人昵称、匹配当前租户、渠道账号、会话与服务端回复批次的三渠道 AI 私信，在新建正式出站时写入 `delivery_route=channelbus`，不把两个来源标记复制为发送端身份。缺少昵称时沿用原出口规则，带 SageX 标记的入站仍不能领取。
2. 对带来源标记的入站消息，仅上述出口可投递。数据库核对 gateway 入站、channel 账号、客户身份、私信文本、目标昵称与原发送者、规范账号与批次收据。领取、发送前提交和延迟重试复用相同的来源检查，并复核账号开关、权限、业务轮次和五分钟时效。延迟任务和出站行自身仍受禁发标记约束。
3. 不回填旧记录，不重新领取未知结果，不开放群聊或其他渠道。历史、补录、时间不可信、重复、撤回和失效批次仍然拦截。客户端继续使用 v4 领取、提交和回执。`pending` 仅表示待处理；查询时没有合格消息，返回空数组。

## 与账号级策略的顺序

1. 统一渠道策略（本节）→ 拒绝即返回；
2. 缺少 `account_id` → 跳过（reason `missing_account_id`）；
3. 群聊未 @ 或未开启 → 跳过（reason `gateway_group_requires_mention`）；
4. `AutoReplyService.Enabled` 为假 → 跳过（reason `auto_reply_disabled`，按私信/群聊开关、状态、绑定智能体判定）；
5. 回复消息批次阈值未达到 → 跳过（reason `reply_message_threshold_not_reached`）；
6. 以上通过后进入 `TriggerInboundAI`，再按会话与 AI 并发上限处理。

账号级 6 个字段（群聊回复开关/条数、群聊线索介入开关/条数、单聊回复开关/条数、单聊线索介入开关/条数）位于渠道账号页，由 `AccountMessageGate.Decide` 按 `AccountMessageReply` / `AccountMessageLead` 两个模块分别执行。

## 生产证据（2026-12-03）

- 客户端上报 `schema_version: "hivemtk.channel.v1"`，网关返回 HTTP 200，消息正常入库。
- 个人微信群消息合并后日志出现 `[Inbox][Debounce] window active → window closed, triggering AI with merged messages`，紧接着渠道策略拒绝日志，没有任何模型调用。
- 浏览器桥接（douyin）走 `v=4` outbox 轮询，与本策略无关，不受影响。

## 影响范围

- 默认配置对个人微信、QQ、抖音、小红书等渠道的 SageX 通知一律生效。轨迹的 `policy_source` 区分 `marker:sagex` 与 `marker:ctx.sagex`。
- 抖音、企业微信等非 SageX 渠道仍按账号开关与阈值正常触发 AI。
- 命中生成拒绝策略时，入站消息、会话、线索分析照常进行，跳过 AI 回复。

## 若未来需要开启个人微信

个人微信接入独立发送出口前，必须重新验证：

1. SageX 侧是否具备可用的出站发送通道（该客户端当前以入站上报为主）。
2. 账号级开关、私信/群聊阈值在 personal_wx 场景的实际取值与预期是否一致。
3. 回复落库、去重、失败重试队列在 SageX 通道的端到端行为。
4. 在真实微信客户端上完成收件与展示验收，不以桥接 ACK 或本地气泡代替。

个人微信沿用原有投递限制。部署时单独核对生成配置；代码默认值为 `AI_AUTO_REPLY_DENIED_MARKERS=sagex`。
