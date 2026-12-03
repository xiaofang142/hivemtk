# 渠道 AI 自动回复策略：SageX / 个人微信仅入库

本文件记录 `2026-12-03` 审计确认的现网行为，避免把“消息入库但不回复”误判为故障。

## 结论

SageX 客户端上报的入站消息**不会**触发 AI 自动回复。这是 `triggerAIForEvent` 的首个硬性分支，不是账号开关、阈值或环境变量造成的结果。

## 代码位置与判定

`user-server/internal/service/inbox_ingress.go` 的 `triggerAIForEvent` 开头：

```go
if event.Extra != nil {
    if _, ok := event.Extra["sagex"]; ok {
        logger.Ctx(ctx).Info().
            Str("channel", event.Channel).
            Str("event_id", event.EventID).
            Msg("[Inbox] SageX notification event: AI auto-reply disabled by default")
        s.recordAITriggerDecision(ctx, event, "skipped", "sagex_notification")
        return
    }
}
```

SageX Android 客户端以 `ctx.sagex` 字段上报，网关按 `ctx.*` 白名单透传为 `event.Extra["sagex"]`。该键存在即命中分支，与取值无关。

## 与其它闸门的顺序

1. `event.Extra["sagex"]` 存在 → 跳过（reason `sagex_notification`）。
2. 缺少 `account_id` → 跳过（reason `missing_account_id`）。
3. `AutoReplyService.Enabled` 为假 → 跳过（账号级私信/群聊开关、状态、绑定智能体）。
4. 回复消息批次阈值未达到 → 跳过（reason `reply_message_threshold_not_reached`）。
5. 以上通过后才进入 `TriggerInboundAI`，再按会话与 AI 并发上限处理。

因此 SageX 消息在第 1 步即返回，账号级开关与阈值对它们不生效。

## 生产证据（2026-12-03）

- 客户端上报 `schema_version: "hivemtk.channel.v1"`，网关返回 HTTP 200，消息正常入库。
- 个人微信群消息合并后日志出现 `[Inbox][Debounce] window active → window closed, triggering AI with merged messages`，紧接着 `[Inbox] SageX notification event: AI auto-reply disabled by default`，没有任何模型调用。
- 浏览器桥接（douyin）走 `v=4` outbox 轮询，与本策略无关，不受影响。

## 影响范围

- 仅影响带 `sagex` 标记的入站链路（个人微信/SageX 通知）。
- 抖音、企业微信等非 SageX 渠道仍按账号开关与阈值正常触发 AI。
- 入站消息、会话、线索分析照常进行，只是不产生 AI 回复。

## 若未来需要开启

移除或参数化该硬禁用分支前，必须重新验证：

1. SageX 侧是否具备可用的出站发送通道（该客户端当前以入站上报为主）。
2. 账号级开关、私信/群聊阈值在 personal_wx 场景的实际取值与预期是否一致。
3. 回复落库、去重、失败重试队列在 SageX 通道的端到端行为。
4. 在真实微信客户端上完成收件与展示验收，不以桥接 ACK 或本地气泡代替。

在完成上述验收前，保持“仅入库不回复”的现状。
