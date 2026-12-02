# 029 验证记录

## 验收状态

2026-12-02，029尚未完成全链路验收。以下结果只适用于各自记录的源码和环境，不能替代真实后端、跨端运行时、故障承载或设备验证。未推送、未发布，未向真实客户发送测试消息。

## 完整 service 回归

- 命令：`GOMAXPROCS=2 go test -p 1 ./internal/service -count=1 -timeout=30m -json`。
- 结果：exit 0，377.768s，5571个顶层测试通过、0失败、10跳过；含子例8398通过。
- 源码边界：运行期间service/repository源码指纹无变化，结束HEAD `c7e15afdc44c5ccc5c4e3e036041416184cbb4eb`。共享工作区的后续修改不自动包含在该结果中。
- 父会话已读取完成的summary和JSONL重新核对统计；未重复启动同一重任务。
- 证据根目录：`/private/var/folders/xw/pd_rr_z54w38gq41yfm8h7sm0000gn/T/opencode/`。
- 证据：`029-reply-followup-service-coordinated.summary.json`、同前缀 `.manifest.json`、`.jsonl`、`.queue.log`。
- 跳过项：`TestAIAgent_AssetBundleBinding`、`TestAIAgent_FullChain`、`TestDeliverBridgeOutboundSanitizesDouyinText`、`TestPlatformAccountService_Login`、`TestGCRABasicAllow`、`TestGCRASmoothOutput`、`TestGCRAFallbackOnRedisDown`、`TestGCRAZeroLimit`、`TestGCRAReset`、`TestWebsiteE2E_ProductQuestionAnsweredByFAQ`。不将跳过项视为通过。

回复夹具的分项记录见 [默认关闭夹具报告](../../bugs/reply-default-off-fixtures/test.md) 和 [SageX回复夹具报告](../../bugs/sagex-reply-policy-fixture/test.md)，报告提交 `0004541c1`。

## 独立复核与出站回归状态

- 父会话已独立阅读 `ebaf71855`、`d8a566c65` 的生产差异、历史仓储及冻结测试。历史读取同时约束租户、namespace、规范账号、平台及群聊或单聊作用域；客户会话需唯一关联消息证明，列表和计数共用只读RepeatableRead快照；任务身份漂移及降级不得继续判定。
- 复核时五个相关Go文件的SHA-256均与上述完整service回归manifest一致，JSONL中八个相关顶层测试及其子例通过。本项为代码及既有运行证据复核，未重复启动重测试。
- Bridge当前源码使用独立的 `OUTBOUND_PROTOCOL=4`，claim保留原始RFC3339Nano字符串；提交许可只发起一次请求，ACK可重试。持久恢复将prepared转failed，其他未决阶段转unknown，只补ACK。此项静态复核不能代替跨进程及真实HTTP验收。
- 后续出站最终定向回归曾以exit 1结束，114.854s，运行期间Go源码未变化。repository、service、bridge、controller包通过，channelgw的四个CS06用例超时且均观察到模型调用为0；原负责会话继续定位。该次失败后build、vet、lint未执行，不能记录为通过。证据为临时目录的 `029-outbound-owned-final-summary.json`、同前缀regression manifest及JSONL。

## 账号组件浏览器证据

环境为当前 `user-web/src/views/channels/account-manage.vue`，本机 `127.0.0.1:8239`，ego-browser固定空间 `hivemtk-local` 的 `p1`。夹具使用合成规范账号91、渠道3、回复智能体9、线索智能体10和内存接口；未连接真实后端、生产认证或客户数据。浏览器逐元素点击、填值、失焦并记录快照，无枚举批量点击。

| 操作 | 观察结果 | 临时证据文件 |
| --- | --- | --- |
| 新建账号 | 四开关均false，两个阈值均隐藏；取消新建 | 历史操作输出；后续编辑起始状态见 `029-account-edit-start.snapshot.txt` |
| 开启群聊线索 | 默认20 | `029-account-edit-group-on.snapshot.txt` |
| 群聊输入0、10001并失焦 | 分别限制为1、10000 | `029-account-edit-group-min.snapshot.txt`、`029-account-edit-group-max.snapshot.txt` |
| 群聊阈值37后开启群聊回复 | 阈值仍为37 | `029-account-edit-group-independent.snapshot.txt` |
| 开启单聊线索 | 默认2 | `029-account-edit-private-default.snapshot.txt` |
| 单聊输入0、10001并失焦 | 分别限制为1、10000 | `029-account-edit-private-min.snapshot.txt`、`029-account-edit-private-max.snapshot.txt` |
| 单聊阈值改7后关闭并保存 | 阈值隐藏，PUT包含显式false和保留值7，提示“保存成功” | `029-account-edit-private-seven.snapshot.txt`、`029-account-edit-private-off.snapshot.txt`、`029-account-edit-saved.snapshot.txt`、`029-account-browser-api.json` |
| 重新打开再启用单聊线索 | 群聊37、单聊7，群聊回复true、单聊回复false | `029-account-reopened.snapshot.txt`、`029-account-private-retained.snapshot.txt` |
| 切换英文 | 029新增策略说明、四开关标签、阈值说明显示英文 | `029-account-english-guide.snapshot.txt`、`029-account-english-edit.snapshot.txt` |
| 取消编辑、切回中文 | 结束时页面显示中文，未新增合成账号 | `029-account-component-final.snapshot.txt` |

保存时观察的六字段：

```json
{
  "group_reply_enabled": true,
  "group_lead_enabled": true,
  "group_lead_message_threshold": 37,
  "private_reply_enabled": false,
  "private_lead_enabled": false,
  "private_lead_message_threshold": 7
}
```

上述输入边界结果仅证明组件限制行为，不证明服务端越界拒绝；保存与回显仅证明组件请求和合成接口往返，不证明数据库持久化或权限。原管理页既有中文不纳入本次029翻译范围。真实路由的driver.js引导未在该夹具运行。

本轮结束组件验证后，已先读取agent自有页面的真实快照，确认对话框关闭、中文恢复、只有一个合成账号，再完成 `taskSpace(4).finish({keep:[]})`。仅在核对PID13816确为本轮组件服务后发送SIGTERM，旧服务退出143符合预期。证据为 `029-browser-cleanup-inspect.json`、`029-browser-cleanup-finished.json`、`029-component-server-cleanup.json`；组件服务现已停止。

关键证据SHA-256：

| 文件 | SHA-256 |
| --- | --- |
| `029-account-browser-api.json` | `e634a5a1e595e9ead98583a78d53ee6abb3770dc8eb0746ead61c0b87f2a66bf` |
| `029-account-edit-saved.snapshot.txt` | `854187d52ad0550c01fb1ac363d6f02d3947ff036a7e3efd04ce6edd93465998` |
| `029-account-private-retained.snapshot.txt` | `951e5d6c8d163e23cdb8dc88c2b11fd04d7323140110f75c62d51352e3473c81` |
| `029-account-english-edit.snapshot.txt` | `2b0b656209fed4401e3a94f59300c400745a8addd79276c49d3714b1db9f6f40` |

## 尚需闭环

- 闭环CS06定向回归失败及服务端出站最终生产差异，核验Bridge v4与 `committing → unknown` 的跨进程不重发契约。
- 当前协议下隔离真实后端故障与承载验证，记录吞吐、延迟、错误、去重和资源数据；旧随机ACK脚本不作为证据。
- 真实后端账号接口与权限、统一收件箱及时性及恢复、实际路由引导、SageX设备和账号身份边界。
- 汇总最终Go全包、SPA、Bridge、SageX、迁移和静态门禁；审查共享工作树及已记录跳过项。定向通过不等于全量通过。
- 完成上述验收后，再取得推送或发布等不可逆操作的明确批准。
