# 下行投递器

把 `message_hub` 里 `status=pending` 的出站消息按桥接协议真正投递出去。

## 三段式协议（缺一段都不算发出）

| 步骤 | 接口 | 作用 |
|---|---|---|
| 1 认领 | `GET /api/channelbus/outbox?channel=&account_id=&delivery_protocol=4` | pending/超时 inflight → `inflight`，写 `claimed_at`、`push_attempts+1`，**租期 30 秒** |
| 2 提交 | `POST /api/channelbus/outbox/commit` | `inflight` → `committing`。**不能省**：`AckOutboundClaim` 明确拒绝「inflight 直接 ack delivered」，只接受 `committing`，跳过必然全是 `stale_claim` |
| 3 回执 | `POST /api/channelbus/gateway`（`action=ack`, `v=4`） | `committing` → `delivered` |

回执项必须**完整复述**本次认领的全部字段（`tenant_id` / `platform` / `account_id` /
`msg_id` / `conversation_id` / `claimed_at` / `push_attempts`）——
`validateOutboundClaim` 逐项比对，缺一项整批 400 `invalid outbound scope`；
`outboundClaimQuery` 用 `claimed_at = ? AND push_attempts = ?` 做乐观锁等值匹配。
这些值都来自本次 outbox 响应，原样带回，不能自己拼。

注意：**每次拉取都会重新认领并刷新 `claimed_at`**，所以拉取和提交必须在同一次运行里完成。
反复 dry-run 会把消息的 `push_attempts` 推高，甚至耗尽预算变成 `failed`。

## 渠道差异

- **微信 / QQ（`--mode api`）**：没有公开的"给个人发消息"接口，用本脚本模拟客户端消费，
  走完整三段协议验证服务端链路。
- **抖音 / 小红书（`--mode browser`）**：真实下发必须在**已登录的浏览器页面里操作 DOM**
  （输入框注入 + 点发送，见 `user-web/bridge/src/channels/douyin.js`、`xhs.js`）。
  本脚本负责认领并输出待发清单，**不做提交与回执** —— 没真发出去就标 delivered 是造假。

## 用法

```bash
# 微信（API 模拟消费）
python3 deliver_outbox.py --channel personal_wx --account-id 10 \
  --code cid_t18_wx_maagex --mode api --limit 20

# 抖音（拉取 + 输出待发清单，交给浏览器侧发送）
python3 deliver_outbox.py --channel douyin --account-id 12 \
  --code cid_t18_douyin_hivemtk --mode browser --manifest /tmp/douyin_pending.json

# 只看不发
python3 deliver_outbox.py --channel xiaohongshu --account-id 13 \
  --code cid_t18_xhs_hivemtk --mode dry_run
```
