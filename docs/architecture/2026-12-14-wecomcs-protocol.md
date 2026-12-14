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

**接入建议。** 按租户、企业和客服账号分别保存游标，每页处理成功后再更新。按账号和 `msgid` 去重，只把 `origin=3` 作为客户来信。会话再按 `external_userid` 区分，避免同一客户跨客服账号串线。

## 会话与回复

- [会话状态](https://developer.work.weixin.qq.com/document/path/94669)通过 `/cgi-bin/kf/service_state/get` 按 `open_kfid` 和 `external_userid` 查询。`0` 未处理、`1` 智能助手接待允许普通 API 回复。`2` 排队、`3` 人工接待、`4` 已结束或未开始均不允许。`service_state/trans` 转人工须指定正在接待的 `servicer_userid`。状态 `4` 不能通过 API 改变，客户发消息后进入 `0`。
- [普通回复](https://developer.work.weixin.qq.com/document/path/94677)使用 `POST /cgi-bin/kf/send_msg`，指定 `open_kfid`、`touser=external_userid`、`msgtype` 和对应内容。客户主动发消息后 **48 小时内最多 5 条**，客户继续发消息后可再次下发。`text.content` 超过 2048 字节会截断。可选 `msgid` 须在客服账号内唯一，最多 32 字节，仅限英数字、下划线和连字符。
- `errcode=0` 仅表示接口调用成功。保留返回的 `msgid`，用[发送失败事件](https://developer.work.weixin.qq.com/document/path/94670) `msg_send_fail` 的 `event.fail_msgid` 关联原消息，按 `fail_type` 判因。`session_status_change` 的 `change_type` 表示接待人员的操作，不能直接当作 `service_state`。
- 仅进入会话不触发普通回复额度。符合条件的 `enter_session` 事件可携带 `welcome_code`，填入[事件响应接口](https://developer.work.weixin.qq.com/document/path/95122) `send_msg_on_event` 的 `code`，20 秒内可发 1 条欢迎语。

## 证据边界

2026-12-14 通过公开 HTTPS GET 读取上述企业微信开发者中心页面，均返回 HTTP 200 且正文可读。核查限于公开协议，未登录、未调用业务接口、未验证具体企业授权或真实收发。`sync_msg` 参数表未给出省略 `token` 时的具体频率上限，游标隔离和去重方案属于接入建议。
