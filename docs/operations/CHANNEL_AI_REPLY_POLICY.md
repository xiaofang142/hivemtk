# 渠道 AI 自动回复策略：服务端统一配置

本文件记录 `2026-12-03` 审计确认的现网行为与 `2026-12-03` 起生效的统一拦截实现，避免把“消息入库但不回复”误判为故障。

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

显式设置为空字符串表示清空该列表（例如 `AI_AUTO_REPLY_DENIED_MARKERS=` 会放行 SageX 标记事件）。两个列表均为空时，所有渠道都进入账号级策略。此配置只控制生成入口。出站认领、发送前提交和延迟重试还会独立检查入站来源，SageX 通知不具备出站资格。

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
- 入站消息、会话、线索分析照常进行，只是不产生 AI 回复。

## 若未来需要开启

修改配置放开 SageX 前，必须重新验证：

1. SageX 侧是否具备可用的出站发送通道（该客户端当前以入站上报为主）。
2. 账号级开关、私信/群聊阈值在 personal_wx 场景的实际取值与预期是否一致。
3. 回复落库、去重、失败重试队列在 SageX 通道的端到端行为。
4. 在真实微信客户端上完成收件与展示验收，不以桥接 ACK 或本地气泡代替。

在完成上述验收前，保持默认 `AI_AUTO_REPLY_DENIED_MARKERS=sagex`。
