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
- 后续修复已提交 `f136a0fcc`。交接的最终回归506个顶层测试通过、1跳过，包含CS06与10项HTTP ACK栅栏；build、vet及8项静态检查退出0，lint退出2的45项均为既存unused问题。父会话已核对提交范围、报告与源码指纹。CS06通过依赖共享工作区中保留的其他会话夹具修改，不能表述为该提交的干净检出验证。证据为 `029-outbound-final-verified-summary.json`、对应manifest及 `029-outbound-final-commit.json`。

## v4隔离HTTP、故障与并发验收

- 命令：`GOMAXPROCS=2 go test -tags=integration -p 1 ./internal/controller -run '^TestBridgeOutboundAcceptance_' -count=1 -timeout=10m -json`。
- 真实TCP连接生产Gin入口，使用独立PostgreSQL测试库和当前Bridge核心源码；执行器记录合成发送，未操作真实平台、DOM或客户会话。本项不覆盖管理端JWT、菜单授权、真实入站收件箱或SageX设备。
- 结果：exit 0，23.110s，3个顶层测试、含子例6项通过，0失败、0跳过；运行期间所有纳入检查的Go及Bridge源码指纹无变化。
- 32账号、64个并发轮询、2048条Unicode消息全部一次领取、一次许可、一次合成执行并持久为delivered；无重复、丢失或跨账号执行，4160个请求均200，非注入异常为0。客户端处理3.890s，约526.44条/秒、1069.32请求/秒。

| 入口 | 请求数 | 完整响应体p50 / p95 / p99（ms） |
| --- | --- | --- |
| poll | 64 | 654.56 / 887.37 / 1135.52 |
| commit | 2048 | 39.83 / 103.23 / 249.25 |
| ACK | 2048 | 33.31 / 78.97 / 242.52 |

| 故障 | 核验结果 |
| --- | --- |
| 服务端许可成功后丢弃响应 | commit仅1次、执行0次，最终unknown；再次轮询不执行 |
| 服务端ACK成功后丢弃响应 | 执行1次、commit 1次、ACK 2次，最终delivered且本地settled |
| 许可前执行器失败 | commit 0次、执行0次，最终failed，不再次交付 |
| 许可后执行并SIGKILL | Go确认子进程被SIGKILL，数据库停在committing；新Node进程仅补unknown ACK，commit与执行均0次，磁盘累计执行仍为1次 |

- 响应丢失在应用边界消费真实成功响应后抛错，不能表述为真实网络链路丢包。并发日志保存在内存，进程恢复用例同步落盘。
- 并发结束Go heap-in-use约25.47MiB、Sys约62.86MiB、8个goroutine；Node结束RSS约218.28MiB。测试进程树采样峰值约780.48MiB，包含Go编译和Node客户端，不等于生产服务常驻占用。连接池最大32，累计等待15320次、86.646s；这是并发请求累计等待，不能作为单请求延迟。
- 原始证据目录：`029-http-acceptance-run-20261202-140100/`，含 `manifest.json`、`summary.json`、`test.jsonl`、`resources.json`、`clients/concurrent/load-report.json`、各故障报告及恢复日志。报告目录位于上述临时证据根目录。

## 账号策略真实HTTP与权限验收

- 测试文件：`user-server/internal/controller/channel_account_policy_acceptance_test.go`。独立真实TCP、专用PostgreSQL测试库、生产Controller/Service/Repository及JWT、TenantMiddleware、RoutePolicyGuard、DataScopeGuard；`middleware.IsTestMode=false`，多租户模式开启，菜单和归属查询使用生产provider。
- 命令：`GOMAXPROCS=2 GOFLAGS=-p=1 go test -tags=integration -p 1 ./internal/controller -run '^TestChannelAccountPolicyAcceptance_' -count=1 -timeout=10m -json`。
- 最终exit 0，14.105s；3个顶层测试通过，含子例18项通过，0失败、0跳过。运行前后Go及Bridge源码指纹一致，新增账号测试SHA-256与manifest一致。
- 53次真实HTTP请求：200共33次、400共10次、401共6次、403共2次、404共2次。默认四开关关闭、群/单聊阈值20/2；回复与线索开关独立保存；显式false、关闭保留37/7以及省略字段保持原值均经GET和数据库重新读取核验。
- 服务端接受阈值1与10000，拒绝0、10001、负数、小数和字符串，拒绝后数据库不变。缺令牌、错误签名及缺租户claim均401；即使数据库手动授予staff账号菜单，角色上限仍拒绝GET/PUT为403；其他租户admin的GET/PUT均404，即使请求体指定目标tenant_id也不改变原记录。
- 首轮负例因新夹具把错误响应code误设为int而失败，生产HTTP拒绝状态符合预期。修正夹具以核对既有字符串错误码及数值403后复测通过，未修改或放宽生产认证授权。首轮证据目录 `029-account-http-acceptance-run-20261202-140835/`；最终证据目录 `029-account-http-acceptance-run-20261202-140927/`，含manifest、完整JSONL、summary与资源采样。
- 此验收不覆盖完整router装配、订阅/模块守卫、登录流程、浏览器实际保存或收件箱。账号菜单及其父菜单均仅允许admin，不能将GET/PUT内部权限检查形式不同直接判定为越权漏洞。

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

- 补齐真实平台执行、真实网络中断与服务进程重启边界；上述跨进程验收只覆盖Node客户端SIGKILL及恢复。旧随机ACK脚本不作为证据。
- 完整管理端路由与真实后端联验、统一收件箱及时性及恢复、实际路由引导、SageX设备和账号身份边界。上述账号HTTP验收不能替代这些运行时验证。
- 汇总最终Go全包、SPA、Bridge、SageX、迁移和静态门禁；审查共享工作树及已记录跳过项。定向通过不等于全量通过。
- 完成上述验收后，再取得推送或发布等不可逆操作的明确批准。
