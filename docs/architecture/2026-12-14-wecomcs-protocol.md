# 微信客服消息协议核查（2026-12-14）

**微信客服按客服账号收发消息。** `kf_msg_or_event` 通知有更新，`sync_msg` 按 `open_kfid` 拉取正文。普通回复还要同时满足会话状态、客户主动发消息后的时限和条数限制。[接收消息和事件](https://developer.work.weixin.qq.com/document/path/94670) · [发送消息](https://developer.work.weixin.qq.com/document/path/94677)

## 接入范围

| 场景 | 官方接口覆盖范围 |
| --- | --- |
| [微信客服](https://developer.work.weixin.qq.com/document/path/94638) | 企业微信接管微信客服并开启 API。自建应用须列入「可调用接口的应用」，指定客服账号由 API 管理，接待人员在应用可见范围内。接管后该账号的原生接待规则暂不生效。 |
| [外部联系人私聊](https://developer.work.weixin.qq.com/document/path/92109) | 成员与外部联系人之间的聊天不属于客服账号会话。[客户联系事件](https://developer.work.weixin.qq.com/document/path/92130)覆盖客户关系、群和标签等变更。[企业群发](https://developer.work.weixin.qq.com/document/path/92135)须成员确认。[会话内容存档](https://developer.work.weixin.qq.com/document/path/91360)另有开启范围，不授予代成员回复权限。 |
| 企微自建应用消息 | [接收应用消息](https://developer.work.weixin.qq.com/document/path/90238)面向用户在应用内发送的消息。[`/cgi-bin/message/send`](https://developer.work.weixin.qq.com/document/path/90236) 用 `agentid` 标识应用，`touser` 指成员。应用经授权调用客服 API 时，收发对象改为客服账号和微信客户。 |

## 回调与增量拉取

按[回调配置](https://developer.work.weixin.qq.com/document/path/90930)验签、解密。GET 验证 URL 时在 1 秒内原样返回 `echostr` 解密明文。POST 收到通知后应尽快应答并异步拉取，平台等待 5 秒，回调可能重复或遗漏。[客服通知示例](https://developer.work.weixin.qq.com/document/path/94670)中 `ToUserName` 为企业 CorpID，`MsgType=event`，`Event=kf_msg_or_event`，`OpenKfId` 标识有更新的客服账号。

[`POST /cgi-bin/kf/sync_msg`](https://developer.work.weixin.qq.com/document/path/94670) 的参数如下。

| 位置与参数 | 规则 |
| --- | --- |
| URL `access_token` | 必填，使用[对应应用的接口凭证](https://developer.work.weixin.qq.com/document/path/91039)。 |
| JSON `open_kfid` | 必填，指定单个客服账号，对应通知中的 `OpenKfId`。可从[客服账号列表](https://developer.work.weixin.qq.com/document/path/94661)核对自建应用的 `manage_privilege`。 |
| JSON `token` | 取解密后事件的 `Token`，10 分钟有效，最多 128 字节。回调说明要求携带，接口参数表标为可选，省略会严格限频。回调配置中的固定 `Token` 仅参与签名。 |
| JSON `cursor` | 上次的 `next_cursor`，最多 64 字节。省略时从最近 3 天内最早的消息开始。 |
| JSON `limit`、`voice_format` | 均可选。`limit` 默认及上限均为 1000。语音默认 `0`（AMR），`1` 为 Silk。 |

**分页与来源。** 按[返回参数和事件示例](https://developer.work.weixin.qq.com/document/path/94670)，`has_more=1` 时即使 `msg_list` 为空也要续拉。`origin=3` 为客户上行，`4` 为系统事件，`5` 为接待人员在企微客户端发送的消息。`msgtype=event` 时顶层不返回客服和客户 ID，按 `event.event_type` 读取嵌套字段。接口不回读 `send_msg` 发出的正文。

**接入建议。** 按租户、企业和客服账号分别保存游标，每页处理成功后再更新。只把 `origin=3` 作为客户来信。在同一租户和客服账号内，按 `external_userid` 区分会话，在会话内按 `msgid` 去重。

## 会话与回复

- [会话状态](https://developer.work.weixin.qq.com/document/path/94669)通过 `/cgi-bin/kf/service_state/get` 按 `open_kfid` 和 `external_userid` 查询。`0` 未处理、`1` 智能助手接待允许普通 API 回复。`2` 排队、`3` 人工接待、`4` 已结束或未开始均不允许。`service_state/trans` 转人工须指定正在接待的 `servicer_userid`。状态 `4` 不能通过 API 改变，客户发消息后进入 `0`。
- [普通回复](https://developer.work.weixin.qq.com/document/path/94677)使用 `POST /cgi-bin/kf/send_msg`，指定 `open_kfid`、`touser=external_userid`、`msgtype` 和对应内容。客户主动发消息后 **48 小时内最多 5 条**，客户继续发消息后可再次下发。`text.content` 超过 2048 字节会截断。可选 `msgid` 须在客服账号内唯一，最多 32 字节，仅限英数字、下划线和连字符。
- `errcode=0` 仅表示接口调用成功。保留返回的 `msgid`，用[发送失败事件](https://developer.work.weixin.qq.com/document/path/94670) `msg_send_fail` 的 `event.fail_msgid` 关联原消息，按 `fail_type` 判因。`session_status_change` 的 `change_type` 表示接待人员的操作，不能直接当作 `service_state`。
- 仅进入会话不触发普通回复额度。符合条件的 `enter_session` 事件可携带 `welcome_code`，填入[事件响应接口](https://developer.work.weixin.qq.com/document/path/95122) `send_msg_on_event` 的 `code`，20 秒内可发 1 条欢迎语。

## 在本项目配置

客户从微信客服入口发起咨询时，选择 `wecomcs`。员工在企微自建应用内收发消息用 `wecom`，群内智能机器人用 `wecombot`。普通外部联系人向员工发的私聊不能通过这套客服接口代回。

| 入口 | 用途与参数 |
| --- | --- |
| 管理员 `/channels/accounts`（旧路径 `/wecomcs/account`、`/wecomAccount/list` 已重定向） | 查看渠道账号与微信客服配置、获取回调路径、编辑客服账号并前往完整策略编辑。自建应用使用 `/api/adapter-accounts`（`group_code=wecom`）；客服账号使用 `/api/adapter-accounts`（`group_code=wecomcs`）。 |
| 管理员 `POST /api/adapter-accounts`（请求体 `group_code=wecomcs`） | 在当前租户的同一个事务中创建客服账号、关联私聊渠道账号和识别码。渠道目录为空时也能创建。同一租户内 `corp_id` 和 `open_kfid` 的组合不可重复。 |
| 管理员 `GET /api/adapter-accounts?group_code=wecomcs` | 查当前租户账号、开关、回调路径和 `cursor_updated_at`。响应不含 Secret、固定回调 Token、EncodingAESKey 和游标正文。回调路径包含账号识别码。 |
| 管理员 `PUT /api/adapter-accounts/wecomcs/{id}` | 至少更新 `secret`、`callback_token`、`encoding_aes_key`、`ai_agent_enabled`、`status` 中的一项。编辑框内凭据留空时页面省略对应字段，直接调用接口时也应省略未更换的凭据。`status` 取 `1` 启用或 `0` 停用，轮换凭据保留拉取进度。 |
| 「配置私聊策略」与 `/channels/accounts?channel_account_id={id}` | 跳转并自动打开关联渠道账号的完整编辑弹窗：核对负责人和数据范围、启用渠道账号、选择自动回复智能体、打开单聊回复并设置触发条数。通用渠道和账号接口限制直接建号、改绑、改为群聊或删除关联，允许编辑已有私聊策略。 |

### 接通一个客服账号

1. 在企业微信管理后台的微信客服中开启 API 管理，给应用授予目标客服账号的管理权限。核对企业 ID、允许调用客服接口的应用 Secret 和客服账号 ID。准备平台回调页上的固定 Token 和 EncodingAESKey。
2. 当前租户管理员进入「渠道账号管理」→「微信客服配置」→「添加客服账号」。也可向 `POST /api/adapter-accounts`（请求体 `group_code=wecomcs`） 提交下方 JSON。替换占位符，名称和两个 ID 各不超过 100 个字符，Secret 和固定 Token 各不超过 200 个字符，字段首尾不得有空白。`encoding_aes_key` 为 43 个字符，Base64 解码后为 32 字节。账号创建时启用，AI 默认关闭。

   ```json
   {
     "account_name": "售前咨询",
     "corp_id": "<企业 CorpID>",
     "open_kfid": "<微信客服账号 OpenKfId>",
     "secret": "<获授权应用的 Secret>",
     "callback_token": "<固定回调 Token>",
     "encoding_aes_key": "<EncodingAESKey>",
     "ai_agent_enabled": false
   }
   ```

3. 记下返回的 `data.id` 和 `data.channel_account_id`。前者定位客服账号，后者定位回复策略。将本项目对外的 HTTPS 服务地址与 `data.callback_path` 拼接，整段填回企微回调 URL，包括 `/api/webhook/wecomcs/{id}?identify_code=...` 中的查询参数。保存时平台会发 GET 验证。每条回调路径绑定一个客服账号，通知中的 `OpenKfId` 必须与之相符。
4. 在客服账号下点「配置私聊策略」，跳转到渠道账号完整编辑弹窗并自动打开关联的私聊渠道账号，核对负责人、数据授权和渠道账号启用状态，绑定可用的自动回复智能体 `auto_reply_agent_id`，开启单聊回复 `private_reply_enabled`。`private_reply_message_threshold` 默认 `2`，设为 `1` 可在首条符合条件的客户文字后触发。保存后返回「微信客服配置」→「编辑配置」，开启「客服 AI」。对应请求为 `PUT /api/adapter-accounts/wecomcs/{id}`，请求体为 `{"ai_agent_enabled":true}`。
5. 渠道账号列表综合两个账号的状态、客服 AI、智能体绑定和单聊开关显示自动回复状态。渠道侧满足条件但无法读取客服配置时显示「待确认」。平台实时会话状态和发送额度在投递时检查。关闭「客服 AI」仍可接收客户消息。停用整个客服账号后，回调、补拉与发送都会受限。
6. 管理员从 `/channels/accounts` 或 `/channels/identify-codes` 重置客服识别码后，重新打开「微信客服配置」核对新路径，立即同步更新企业微信中的完整回调 URL。更换固定 Token 或 EncodingAESKey 时也需保持两端一致。普通成员不能重置微信客服识别码。

## 消息总线如何工作

| 阶段 | 处理与可观察结果 |
| --- | --- |
| 接收通知 | `WebhookController` 用 `identify_code` 绑定租户和平台账号。GET 验签后返回解密明文。POST 验签、解密，核对接收企业、事件类型和客服号，将加密信封按该租户写入 `webhook_events`，接受后返回纯文本 `success`。同一账号的重复密文按事件 ID 去重。 |
| 拉取正文 | 后台任务用应用 `access_token`、客服号、已保存游标和通知中的临时 Token 调用 `sync_msg`。定时补拉或恢复已过期通知时省略临时 Token。进程内同一账号同时只拉一次，每轮最多 50 页，每页最多 1000 条。`has_more=1` 时空页也继续拉取。 |
| 入站 | `origin=3` 的客户消息经 `InboxIngressService` 写入 `message_hub`。平台账号 ID 对应 `account_id`，`external_userid` 对应私聊 `conversation_id`。小程序、链接、位置和未知类型分别显示「[小程序]」「[链接]」「[位置]」「[未知消息]」，`extra.msg_type` 保留平台原始类型。客户手打的「[图片]」仍是文字。系统事件和客服回声不触发回复。 |
| 生成回复 | 收件箱对最近 5 分钟内符合条件的未回复客户文本执行防抖和回复批次认领，再由 `TriggerInboundAI` 校验渠道策略和客服 AI 开关。人工接管期间暂停 AI，恢复流程也只接受符合条件的文字。补拉保留原始发送时间。 |
| 认领与下发 | `sendOutbound` 保留原始 `msgid`，用 `BusinessTurnID` 按租户、渠道、账号、会话和消息 ID 认领出站。`outboundWeComCS` 复核账号、收件人、最近来信和平台实时会话状态，仅发送不超过 2048 字节的文本。AI 发送复查客服 AI 开关。人工发送同样受窗口、额度及会话状态限制。 |
| 预占名额 | 调用 `send_msg` 前，`ReserveWeComCSReply` 在 PostgreSQL 短事务中按租户、客服账号和客户取得事务级 advisory lock，再锁定本条出站记录。重新核对最近来信后的 48 小时窗口和 5 条额度，写入唯一预占编号 `extra.wecomcs_reply_reserved`。提交后才发网络请求。 |
| 记录结果 | 平台返回 HTTP 200、`errcode=0` 和非空 `msgid` 后记为 `sent`。回执无法确认时记为 `unknown`，不自动重发。只有持有对应预占编号的任务可结算和清除预占。明确失败释放名额。最近一次来信后的 `sent`、`delivered`、`unknown` 和已预占的 `pending` 都计入额度。最终额度由平台裁定。 |

### 故障定位与恢复

- **URL 验证失败**。检查识别码、路径里的客服账号 ID、固定 Token、EncodingAESKey、企业 ID 和服务器时间。当前验签允许时间戳与服务器相差最多 5 分钟。
- **已收到通知，收件箱没有消息**。`success` 表示已接收通知。先看 `webhook_events.processed` 和恢复次数，再查 `cursor_updated_at`、`[WeComCS]` 拉取日志及应用授权。每 60 秒按租户扫描启用账号补拉。首次无游标最多回看最近三天。
- **游标不动**。仅在整页入站成功后保存进度。检查客户消息的 `msgid`、`external_userid`、`open_kfid` 和 `send_time`，以及分页是否返回推进的游标。网关异常、入站失败或游标写入失败时，从上次成功的游标恢复，重复消息由收件箱去重。
- **收件箱有消息但未回复**。依次检查是否为近期客户文本、是否达到私聊阈值、账号与智能体是否启用、是否已有回复批次或人工接待。生成窗口为 5 分钟，平台的 48 小时窗口只决定普通消息能否发送。仅会话状态 `0`、`1` 放行，状态查询异常时停止发送。
- **发送回执不完整**。管理员从 `GET /api/inbox/outbound-unknown` 查 `unknown` 记录。先核对平台侧结果，避免重复发送。
- **进程在发送期间中断**。预占后、结算前中断的记录可能仍是 `pending`，不会列入 `unknown`。在 `message_hub` 按租户、客服账号和客户会话核对出站记录，检查 `extra.wecomcs_reply_reserved`。预占只表明任务取得发送名额，平台是否受理仍需单独核对。
- **客户反馈未收到**。`sent` 只表示平台已受理，可用出站记录中的 `platform_msg_id` 核对平台返回的 `msgid`。当前流程不消费 `msg_send_fail` 更新最终送达状态，也不使用进入会话事件发送欢迎语。

## 本地验证

在 `user-server` 下使用本地 PostgreSQL 隔离测试库和 `httptest` 模拟平台。2026-12-15 的定向回归覆盖数据库迁移、路由、控制器、仓储、服务及两个企业微信客户端包。7 个包共 77 项顶层测试通过，0 失败，0 跳过。

```text
go test -p 1 -json ./internal/pkg/db ./internal/router ./internal/controller ./internal/repository ./internal/service ./internal/channelbot/wecomcs ./internal/channelbot/wecombot -run 'WeComCS|FAWecomCS|ChannelAccount|ChannelMaster|ChannelPreset|ChannelIdentify|PlatformAccountLinker|OutboundLifecycle|QuietReplay' -count=1 -timeout 180s
go build -trimpath -p 1 ./internal/router ./internal/controller ./internal/service
go vet -p 1 ./internal/router ./internal/controller ./internal/service
```

路由、控制器和服务包的构建与 `go vet` 均通过。46 个变更的 Go 文件均符合 `gofmt` 格式。分层检查扫描了 1941 个非测试 Go 文件，跨层违规为 0。

| 场景 | 模拟结果 |
| --- | --- |
| 识别码重置 | 普通成员重置微信客服识别码返回 HTTP 403，原回调路径不变。管理员重置返回 HTTP 200，配置列表显示包含新识别码的回调路径。普通成员重置普通渠道识别码仍返回 HTTP 200。 |
| 建号后直接使用返回的回调路径 | 客服账号和渠道账号 ID 不同。握手返回原文，同一通知提交两次，事件与唯一一条客户消息都落在租户 7，客服回声未入箱。 |
| 混合类型与人工接管 | 同页重复拉取两次，保留全部 7 条消息，仅未接管会话中的「营业时间」触发一次回复。末条为卡片时恢复任务未触发回复。 |
| 多客户与并发额度 | 4 个客户共用同一个消息 ID 时，模拟平台为每位客户各收到 1 次请求。同一客户已有 4 条回复，两个任务争用最后一个名额时，仅 1 次请求到达平台，累计 5 条。 |
| 中断和重放 | 首次拉取遇到 HTTP 502 后，从已保存游标继续。静默时段暂存不占额度，同一延迟任务重放两次只发送一次。平台已受理但本地结算中断时，清除进程内认领记录后仍未重发。 |

在 `user-web` 下运行账号、策略、导航引导和识别码回归。

```text
npm test -- tests/unit/wecom_channel_accounts.test.js tests/unit/channel_account_policy.test.js tests/unit/channel_account_agent_types.test.js tests/unit/channel_semantics.test.js tests/unit/onboarding_pageTours.test.js tests/unit/identify_code_manage.test.js --reporter=dot
```

前端 6 个文件共 81 项通过，涉及空目录建号、管理员配置、凭据更新、回调路径刷新、详情加载失败、切换账号时迟到的响应和策略保存。浏览器打开本地模拟的管理页，保存客服 AI 后，渠道账号 67 的自动回复从「关闭」变为「启用」。平台账号 9 点击配置私聊策略跳转到渠道账号 67 的完整编辑弹窗，弹窗显示负责人 11、绑定的客服智能体和单聊回复阈值 1。

前端定向 ESLint 和生产构建通过，中英文客服配置各有 38 个非空文案键。以上使用本地测试数据与模拟平台，真实企业授权、生产回调和客户收发尚未验收。

## 证据边界

2026-12-14 通过公开 HTTPS GET 读取上述企业微信开发者中心页面，均返回 HTTP 200 且正文可读。核查限于公开协议，未登录、未调用业务接口、未验证具体企业授权或真实收发。`sync_msg` 参数表未给出省略 `token` 时的具体频率上限，游标隔离和去重方案属于接入建议。
