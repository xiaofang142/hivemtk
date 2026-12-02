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

## 入站真实HTTP、收件箱承载与Go进程恢复

- 测试文件：`user-server/internal/controller/inbox_inbound_acceptance_test.go`。专用PostgreSQL、真实TCP/HTTP/WebSocket、生产入站服务和JWT/租户/菜单/归属中间件；只终止验收启动的Go子进程，不连接真实客户平台。
- 命令：`GOMAXPROCS=2 GOFLAGS=-p=1 go test -tags=integration -p 1 ./internal/controller -run '^TestInboxInboundAcceptance_' -count=1 -timeout=10m -json`。最终exit 0、29.496s，3个顶层测试全部通过，无失败或跳过，运行前后Go及Bridge源码指纹一致。证据目录 `029-inbound-http-acceptance-retry-20261202-144347/`。
- 2租户、32账号、64并发批次、2048条唯一消息；不同账号刻意复用事件号和群会话键。实际2048次accepted，246次retry经有界逐事件重放收敛；146次交付请求后再发64次全量重复请求，2048次duplicate，数据库及各账号收件箱计数不增加。其他租户读取对应线程全部404。
- 每个成功ACK子集都立即通过真实HTTP列表和线程读取核对，145次检查均无需轮询或等待；最终32个账号各自完整保留64条消息，群成员消息合入同一群线程，Unicode正文、账号和来源状态正确。

| 指标 | p50 / p95 / p99 |
| --- | --- |
| 交付HTTP完整响应体（ms，146次） | 2503.18 / 8643.08 / 9469.90 |
| 成功ACK至首次完整列表及线程读完（ms，145次） | 215.28 / 619.81 / 803.81 |
| 每批全部消息确认且可读（s，64批） | 9.156 / 10.311 / 10.426 |

- 并发阶段10.606s，约193.10条唯一消息/秒；该耗时包含背压重试、成功ACK后的立即查询及全量重复验证，不能当作纯写入吞吐。最终32账号补读耗时0.782s。延迟为本机隔离环境实测，尚不能推导生产规模下的及时性承诺。
- PostgreSQL触发器注入收件箱写入失败时，入站ACK为retry，消息表和会话表共同回滚为0；解除故障后重试accepted，再次重报duplicate且计数为1。
- 两租户连接真实WebSocket；一方断线期间继续入库，随后专用Go子进程被SIGKILL，测试核对真实终止信号。原数据库上重启后HTTP补读完整、旧事件仍duplicate；重连后的新消息通知及补读正确，另一租户未收到该通知。WebSocket事件本身仍不具备持久重放语义。
- 首轮真实验收 `029-inbound-http-acceptance-run-20261202-142426/` 复现跨账号唯一索引冲突及群线程空列表。修复将唯一性扩为租户/渠道/账号/事件/会话/方向，旧三列及四列索引在事务内升级，升级失败保留旧约束；线程查询按群会话聚合，并排除成员私聊与其他群、账号、渠道、租户数据。
- 索引定向回归：`029-account-index-red-20261202-143000/` 为修复前失败证据；`029-account-index-green-20261202-143724/` 为3个顶层、含子例7项通过；真实启动迁移与同名非唯一索引守卫 `029-account-index-startup-20261202-143738/` 为3项通过。
- 线程定向回归：`029-inbox-thread-red-20261202-143403/` 复现群线程0条及私聊混入群消息；`029-inbox-thread-green-20261202-143617/` 为6个顶层、含子例10项通过，覆盖现代群、历史无标记群、仅group_id群和跨会话私聊。
- 更严格的首轮承载 `029-inbound-http-acceptance-green-20261202-144019/` 中，事务及重启项通过，但并发项因会话锁背压返回retry而失败。生产约束要求未落库事件不能ACK成功；最终夹具按协议仅重放retry项并要求全部持久化，未修改锁或放宽生产成功判据。这里运行的是遵循ACK协议的Go合成客户端，不能替代Bridge/SageX实际上传器运行时验收。
- 本项仍采用隔离路由夹具，未覆盖完整router装配、实际登录、订阅/模块守卫、管理端页面或SageX设备。

## 入站修复定向回归

- 仓储：`go test -tags=integration -p 1 ./internal/repository -run '^(TestMessageHub|TestInbox|TestSetInboundMediaURLs)' -count=1 -timeout=10m -json`，exit 0、14.075s，107个顶层测试、含子例122项通过，零失败、零跳过。证据目录 `029-inbox-repository-regression-20261202-144500/`。
- 服务：`go test -tags=integration -p 1 ./internal/service -run '^(TestInbox|TestIngress|TestIngest|TestGetMessagesByConversation)' -count=1 -timeout=10m -json`，最终exit 0、35.205s，135个顶层测试、含子例258项通过，零失败、零跳过。证据目录 `029-inbox-service-final-20261202-144900/`。
- 上述两次成功回归均使用 `GOMAXPROCS=2`、`GOFLAGS=-p=1` 及专用PostgreSQL，运行前后纳入检查的源码指纹一致。先前服务回归 `029-inbox-service-regression-20261202-144522/` 的两个失败用例仍假设跨账号同号消息应被旧索引拒绝，且期间其他会话修改了共享源码；该结果未计为通过。更新精确断言后，跨账号必须分别入库、同账号重报必须幂等，客户端序号身份冲突仍必须拒绝。
- 五层边界检查 `python3 scripts/check-layer-boundary.py` 扫描1872个非测试Go文件，零违规、零基线豁免；`git diff --check` 无输出。
- 全量构建：`GOMAXPROCS=2 GOFLAGS=-p=1 go build -p 1 ./...`，exit 0、65.147s，证据目录 `029-inbound-go-build-20261202-144958/`。全量静态分析：`GOMAXPROCS=2 GOFLAGS=-p=1 go vet -p 1 ./...`，exit 0、52.705s，证据目录 `029-inbound-go-vet-20261202-145125/`。两次运行期间纳入检查的源码指纹均未变化。
- 离线Markdown链接检查扫描242个文件，零断链。知识图谱刷新因本机缺少 `graphify` 模块失败，未安装依赖，不能宣称图谱已更新。

## 完整生产路由、稳定群身份与分页回归

- 测试文件：`user-server/internal/router/inbox_policy_acceptance_test.go`。隔离PostgreSQL仅允许本机8217及专用测试库；先执行生产基础 `db.AutoMigrate()`，再执行全部已注册版本迁移，最后调用生产 `router.Setup`。加密迁移使用隔离测试密钥，未跳过迁移或放宽生产校验。
- 实际用户名、密码和租户码登录取得JWT及HttpOnly认证cookie；验证匿名和错误密码拒绝、账号默认值及独立策略持久化、跨租户404、管理页真实账号列表、订阅过期4305、模块禁用4301，以及恢复模块后的读取。账号管理归 `core`、收件箱归 `inbox`，四条补充映射及相似前缀负例有独立回归。
- 实际 `/api/channelbus/gateway` 验证错误识别码拒绝、原生accepted/duplicate ACK与立即收件箱读取；实际 `/api/inbox/group-thread` 使用列表稳定 `group_key`。页面、Controller、Service、Repository贯通该键，校验租户、渠道、账号及坐席可见性。稳定键内部的竖线保留，无效作用域拒绝，不回退到展示群名。
- 旧群号仅在同一租户、渠道、账号内唯一对应一个稳定会话键时归并；歧义旧消息保留旧群键。群卡映射按完整数据库作用域聚合，不能受当前分页影响；消息、成员与坐席可见性使用相同身份范围。
- 分页修复前 `029-group-pagination-red-20261202-160554/` 的两个负例均复现错误：冲突稳定键在另一页时错误归并，唯一稳定键在另一页时未归并。最小修复后组合命令为 `go test -tags=integration -p 1 ./internal/service ./internal/repository ./internal/middleware ./internal/router -run '^(TestInboxGroupKey|TestInboxT10|TestInboxAccountPolicyRoutesHaveModuleOwners|TestInboxPolicyRouterAcceptance_ProductionAssembly$)' -count=1 -timeout=10m -json`。
- 最终组合exit 0，118.667s，9个顶层、含子例48项通过，0失败、0跳过，运行期间纳入检查的源码指纹无变化；覆盖同名群、同原生会话号、带竖线稳定键、跨账号/租户/渠道、伪造键、坐席权限、歧义旧群号和跨分页身份。证据目录 `029-group-pagination-green-20261202-160821/`。

## 真实后端管理页与浏览器断网补读

- ego-browser固定空间 `hivemtk-local`，真实Vue管理页连接上述完整迁移及生产路由后端；逐元素操作，未向真实平台或客户发消息。证据目录 `029-fullrouter-browser-v2/`、`029-fullrouter-browser-v3/`。
- v2验证回复开关独立于线索开关；群/单聊阈值37/7保存、关闭、重新打开均保留；四项全部关闭后再次读取仍为37/7。保存结果及真实后端读取见 `reply-only-saved.json`、`lead-thresholds-saved.json`、`all-policy-disabled-retained.json`，各次操作均保留对应snapshot。
- v2曾发现群卡有2条消息而群线程为空，该失败促成稳定键贯通修复；不能将该首轮空线程作为通过证据。修复后v3实际群线程显示2条Unicode消息和2名成员，实际单聊显示1条消息。
- v3通过目标页面CDP真实关闭浏览器网络，并核对浏览器fetch失败。断网期间由Node直接请求隔离后端写入新消息，同事件重报ACK为duplicate；浏览器恢复网络后逐元素点击“刷新”，实际群线程补读到3条唯一消息、2名成员。
- `029-fullrouter-browser-v3/group-recovered-http.json` 核对实际群线程HTTP 200、业务code 0、total 3、3个唯一消息ID、断网事件仅1条、2名成员且账号作用域正确。本项证明手动刷新后的HTTP补读；WebSocket是临时通知，既有30秒轮询仅更新列表与统计，不能表述为持久事件重放或自动线程恢复。
- v3结束已执行浏览器 `finish({keep:[]})`，隔离后端控制接口204正常停止，自己的Vite已停止。后端监督报告 `029-group-browser-backend-20261202-155743/` exit 0、232.785s，源码指纹无变化。

## 当前SPA、Bridge与静态门禁

- 首轮SPA全量161文件、1405测试中仅029新增导览键命名空间失败。导览改用 `setup.onboarding.page.channels.messagePolicyTitle/Hint`，九语言复制各自既有策略译文，未放宽测试。导览、策略、收件箱定向34项通过；修正后全量 `npm run test -- --maxWorkers=2` 为161文件、1405项通过，0失败，121.66s，日志 `029-final-spa-vitest-after-guide.log`。
- SPA `npm run build` exit 0，Vite构建4.11s；`npx eslint src --max-warnings 80` exit 0，0错误、5项既有警告。日志分别为 `029-final-spa-build.log`、`029-final-spa-eslint.log`。导览TypeScript文件被现有ESLint配置跳过，不将该文件记为ESLint已检查。
- Bridge `npm test` exit 0，113文件通过、1476项通过、7项跳过，17.16s；`npm run lint` exit 0，0错误、5项既有警告；`npm run build` exit 0。证据为 `029-final-bridge-vitest.log`、`029-final-bridge-eslint.log`、`029-final-bridge-build.log`、`029-final-bridge-build-lint.json`。跳过的服务端E2E仍不计为通过，构建不代表扩展已安装或实际平台已执行。
- 严格API契约检查1299个前端调用全部匹配，后端2140条路由零未解析；五层检查1872个非测试Go文件零违规。后续静态检查批次23项中21项exit 0，原始命令与各项日志见 `029-final-static-continuation/summary.json`；该批次不能替代整个 `make audit`。
- 批次中编码检查先发现029 Unicode边界测试的预期值含直接书写的替换字符。仅将该字符改为等值 `\ufffd` 转义，未修改测试语义、生产代码或基线；Bridge全量测试通过，重新执行编码门禁exit 0，见 `029-final-text-encoding-green.log`。
- 未闭环静态项：`make audit` 在i18n `locale_orphans=1`、基线0处exit 2；独立枚举检查因 `message_status_enum` 未匹配到对应模型常量而exit 1。二者均保留真实失败，未修改无关词条、枚举或门禁判据。后续门禁的独立通过不将整个audit改记为通过。
- 完整Go `make test-go` 已结束，exit 2、1286.261s，运行期间源码指纹未变化；实际输出为161个包通过、5个包失败、76个唯一顶层失败用例。证据目录 `029-final-test-go-20261202-161044/`，失败名单另存 `029-final-test-go-failed-names.txt`。命令输出不是Go JSON事件，监督summary的0计数不代表实际没有测试。失败包为channelgw、controller、model、repository、service；本轮结果保持失败，不继承此前build、vet、lint或定向通过结果。各次结果适用于共享工作树当时源码，不能当作干净检出验证。

## 出站账号维度回归修复

- 新增真实PostgreSQL回归，覆盖普通出站和审计两条写入路径：相同租户、渠道、事件、会话及方向下，不同账号分别持久化，同账号重报不能覆盖原文，审计行仍不可投递；另精确校验五张029新表的模块归属。修复前 `029-outbound-account-regression-red-20261202-163419/` exit 1、11.436s，两条写入均报SQLSTATE 42P10，五张表归属为空，源码指纹未变化。
- 两条延迟出站写入的冲突列补齐 `account_id`，规范平台账号映射表归core、四张线索分析表归customer。组合复验 `029-outbound-account-regression-green-20261202-163521/` 中这些仓储及模型用例通过，但整个命令仍exit 1：CS06暴露另一条规范出站入口的旧冲突列，QQ夹具暴露显式ID种子与新建规范账号的序列冲突。没有把部分通过记成命令成功。
- 针对规范出站入口另增回归，分别覆盖新建及已有其他账号行：不同账号允许同事件和同关联ID独立持久化，同账号重报保持原行，关联ID与群作用域漂移仍拒绝。`029-canonical-account-red-20261202-164016/` exit 1、10.728s：新建报42P10，已有其他账号行被错误判为scope mismatch，源码指纹未变化。
- 规范出站的首次读取、冲突列及冲突后重读均补齐账号维度。QQ局部夹具补迁移映射表、显式持久映射及智能体/回复开关配置，再通过生产Resolver核验；生产默认值和公共身份夹具未放宽。组合复验 `029-canonical-account-green-20261202-164101/` exit 0、78.892s，25个顶层、含子例51项通过，零失败、零跳过，源码指纹未变化；包括CS06、QQ全链路、三条账号维度写入、原有复活/租户/审计终态保护及模块归属检查。本项不替代最新全量Go门禁。

## 真实路由三步引导

- ego-browser固定空间 `hivemtk-local`，真实Vue页面连接完整迁移、生产 `router.Setup` 的隔离后端；页面使用实际认证会话和账号数据，逐元素点击用户菜单、“重看本页引导”、两次“下一步”及“完成”。没有改写认证状态或向真实平台发送消息。
- 三步分别为“渠道”“渠道账号”“群聊与单聊策略”，进度依次为1/3、2/3、3/3；实际高亮目标依次匹配渠道标签、账号卡片和策略说明。第三步完整显示四项默认关闭、群聊20条/单聊2条、回复与线索独立执行及绑定智能体的中文说明，无未解析翻译键。
- 完成后浮层消失、策略说明仍可见，`hivemtk_onboarding_page_seen` 包含 `/channels/accounts`；本项仅证明本页引导完成，不推导全局引导已完成。证据为 `029-router-guide-step1.json`、`029-router-guide-step2.json`、`029-router-guide-step3.json`、`029-router-guide-step3.png`、`029-router-guide-completed.json`。
- 本轮浏览器空间已关闭；隔离后端控制接口返回204，自己的Vite已停止。后端监督报告 `029-router-guide-backend-20261202-164535/` exit 0、249.164s，1项通过、零失败零跳过，源码指纹未变化。

## SageX设备只读核验

- 本机ADB可见一台Xiaomi M2101K9C，两个mDNS连接指向同一设备。仅查询安装包路径、包元数据及设备端APK散列，未安装、卸载、启动、清数据或切换账号。
- 设备微信监听包和QQ监听包均已安装，但其APK SHA-256与本轮已有debug构建分别不同，且安装包不是debuggable。不能把“设备已有应用”当作当前029构建的运行时证据。
- 具体包名、安装时间、设备端与本地APK散列及比较结果见 `029-sagex-device-installed-artifacts.json`。本次只读核验不覆盖真实采集、上传器断网恢复、来源账号验证或下行执行。

## 最新Go门禁复核

- 出站账号维度修复提交 `8a3fd6ab9` 后，`go build -p 1 ./...` exit 0、35.651s，报告 `029-current-go-build-20261202-165108/`；`make vet` exit 0、57.680s，报告 `029-current-go-vet-20261202-165300/`。两次运行期间源码指纹未变化，复核时5527个指纹文件与当前工作树一致。
- `make lint` exit 2、25.477s，报告 `029-current-go-lint-20261202-165411/`，运行期间源码指纹未变化。golangci-lint 2.14.0 / Go 1.27.4报告45项 `unused`，与此前 `f136a0fcc` 阶段记录的45项相同；这不是构建失败，也不能据此将lint记为通过。
- `run.tests=false` 是当前生产代码门禁的既定配置。正在按真实调用链核对旧模块门禁、旧线索历史/尾判/归档及测试引用；没有关闭unused、添加nolint或改为扫描测试来绕过问题。
- 修复后的完整 `make test-go` exit 0、1175.892s，报告 `029-current-test-go-20261202-165618/`。限制 `GOMAXPROCS=2`、`GOFLAGS=-p=1`，使用本机8217专用PostgreSQL，运行期间源码指纹未变化。普通日志逐行复核166个包通过、35个包没有测试文件、零失败包；没有列出跳过明细，不能将监督summary的0计数解释为零跳过或没有测试。解析记录为同目录 `plain-output-summary.json`。此前76个顶层失败的记录保留；本次全量通过对应旧实现清理前的源码。
- 首段移除旧 `ModuleGate*` 及渠道账号推断实现，将缺失、故障、身份漂移、独立绑定等有效场景迁移到当前 `AccountMessageGate.Decide`。`029-current-gate-cleanup-20261202-171918/` exit 0、27.950s，17顶层/44含子例通过、零失败/跳过、源码无漂移。
- 首段后的 `make lint` 报告 `029-gate-cleanup-lint-20261202-172009/`，exit 2、36.119s、源码无漂移，unused从45项降至40项，剩余均为旧线索路径；lint仍未通过。后续源码修改须重新验证，不能沿用清理前build、vet和完整Go的通过结果。
- 知识图谱刷新再次exit 1，`029-current-graphify-refresh.log` 为 `ModuleNotFoundError: No module named 'graphify'`；未安装依赖，未宣称图谱已更新。

## 任务与证据对应

| 任务 | 已核对实现与证据 | 验收边界 |
| --- | --- | --- |
| T008、T009 | 当前 `AccountMessageGate.Decide`、回复/线索独立策略、规范账号、入口命名空间及绑定测试；首段回归17顶层/44含子例通过，旧路径清理后完整Go165个独立测试包通过 | 已完成门禁实现及入口测试；完整Go计数、普通输出的跳过边界及后续新增用例另见下文，最终验收仍归T021 |
| T010、T011 | `lead_analysis_cycle_test.go` 的冻结收据、并发领取、失败重试、长周期、恢复分页和上界测试；提交 `a72a45c97`、`c7e15afdc` | 持久周期及服务端恢复契约，不替代实际客户端启动 |
| T012 | `TestLeadAnalysisContext_*`、`TestLeadAnalysisBudget_*`、`TestLeadAnalysisProcess_*`；完整service回归及提交 `0f08b0fcb`、`ebaf71855`、`d8a566c65` | 完整冻结上下文、低信任昵称/群名及分块合并；模型/证据不完整不消费 |
| T013—T016 | Bridge完整113文件、1476通过/7跳过；v4交付、取消等待、适配器隔离、队列与Unicode用例；提交 `4ab42002f`、`f136a0fcc` | 七项跳过不算通过；真实平台UI执行未验收 |
| T017 | `../sagex/docs/029-inbox-reliability-evidence-2026-12-02.md`；微信239通过/1跳过、QQ224通过/1跳过，debug构建通过；两项显式集成用例另在实际Go/PostgreSQL后端执行通过、零跳过 | Room/ACK/安装作用域/乱序及实际上传器断连/丢ACK/去重；未安装本轮APK，不证明设备、生产DI/Keystore、完整应用启动或可信平台账号 |
| T018 | v4出站真实HTTP/PostgreSQL/Bridge core、账号权限HTTP及入站故障验收；提交 `4ff552062`、`aa9eb2512`、`e04c84329`、`8a3fd6ab9` | 合成客户端及隔离路由，不替代真实平台或设备执行 |
| T019 | 入站去重、稳定群键及分页回归，完整生产路由、真实Vue收件箱与断网证据 | 恢复网络后手动刷新HTTP补读；不声称自动线程恢复或WebSocket持久重放 |
| T020 | 32账号、64并发、2048唯一消息，重报、事务回滚、ACK/许可丢失、SIGKILL及重启报告 | 仅本机隔离环境；吞吐、延迟及错误见对应实测表，不推导生产承诺 |
| T022 | `029-fullrouter-browser-v2/`、`029-fullrouter-browser-v3/`、`029-router-guide-*` | 逐元素实际表单、收件箱与本页三步导览；隔离服务均已关闭 |

## 旧上下文路径清理与当前快照回归

- 将旧构建器、历史转换和合并辅助测试迁移到当前 `buildLeadAnalysisContext`、`judgeLeadAnalysisContext`。保留多成员原文、双向消息、真实证据锚点、重复收据拒绝、群可见性、检测/判定/ReAct共享快照、规范会话及低信任昵称和角色前缀场景；缺失冻结快照必须拒绝，不能回退到空上下文。公开上下文提供器及路由装配保留。
- 迁移基线 `029-context-migration-baseline-fixed-20261202-173152/` exit 0、40.021s；移除旧生产实现后 `029-context-migration-cleanup-20261202-173442/` exit 0、45.547s。两次均42顶层/106含子例通过、零失败或跳过、源码指纹无漂移。首次迁移基线因测试用原始换行匹配JSON转义文本失败，已改为解码载荷后逐字段比较，未因此修改生产行为。
- 该段只证明相应上下文回归；完整Go、build、vet及lint仍需在剩余旧路径清理后复验。

## 商机接缝测试迁移

- 六项 `TestMining*` 已从旧 `persistLead` 迁移到当前 `processCycle`，使用真实PostgreSQL、客户/线索/商机仓储、持久通知与转换器，覆盖新建/已有线索归属、重复事件只转换一次、转换器缺失、归档失败回滚后恢复及越界置信度拒绝且收据保留；原商机读取失败、审计回滚及通知检查点恢复回归同时保留。
- 首次运行 `029-mining-conversion-migration-20261202-174118/` exit 1、42.307s，8项通过、已有线索夹具因缺少来源字段被当前身份校验拒绝。仅补齐夹具的真实归档字段，未放宽生产校验。复验 `029-mining-conversion-migration-fixed-20261202-174433/` exit 0、45.037s，9顶层/9含子例通过、零失败/跳过、源码指纹无漂移。
- 当前仅完成该段测试迁移；剩余旧生产实现、最终lint、build、vet及完整Go仍待闭环。

## 剩余历史、身份与判定覆盖迁移

- 将尾判完成的重复执行保护迁到持久周期；客户解析迁到当前规范账号归档路径，验证同账号别名稳定、跨账号隔离及原始来源字段保留。历史摘要改用当前会话上下文服务，保留别名、群/私聊、长会话及旧摘要键隔离；真实冻结周期同时验证双向历史、多成员和其他账号排除。
- ReAct覆盖使用当前父周期审计构造器；结构化模型失败保留ReAct错误与frozen收据，降级结果不得消费周期。raw fallback的直接审计写入仅验证机器状态序列化，不代表当前周期接受原始账号降级或消费其结果。
- 首轮 `029-remaining-coverage-migration-20261202-175751/` exit 1、31.263s，20顶层/29含子例通过，失败为误将带后缀分块ID写入周期判定键，以及显式主键夹具与自增序列冲突。仅修正夹具，从持久化策略与快照重建父周期上下文，并给克隆消息使用未占用主键，未扩列、截断ID或放宽生产校验。
- 中间复验 `029-remaining-coverage-migration-fixed-20261202-180401/` exit 1、40.548s，21顶层/32含子例通过；双向历史均通过，新增分块断言遗漏内容哈希后缀，按实际格式修正。最终相同四组定向命令 `029-remaining-coverage-migration-green-20261202-180645/` exit 0、32.411s，22顶层/33含子例通过，零失败/跳过、源码无漂移。
- 本段完成四个测试文件迁移；旧生产路径尚未删除，后续清理须复验。知识图谱刷新仍因缺少 `graphify` 模块失败。

## 旧尾判、历史及归档路径清理

- 删除已被当前持久周期替代的内存尾判、旧历史读取、降级兜底、归档、客户解析和审计实现，以及旧 `lead_compaction.go`。保留当前恢复worker、账号与规则解析、公共上下文装配、当前归档辅助和状态接口；已迁移覆盖不再引用被删入口。
- `029-durable-path-cleanup-regression-20261202-181554/` exit 0、43.839s，211顶层/393含子例通过，零失败/跳过、源码指纹无漂移。命令覆盖service及repository的 `TestLead*`、`TestConversationContext*`、`TestAccountMessageGate*`。补充报告 `029-durable-path-cleanup-mining-20261202-181833/` exit 0、11.053s，六项 `TestMining*` 与两项商机恢复共8项通过，零失败/跳过、源码无漂移；两组有重叠，不合并为独立测试总数。
- gofmt及差异检查通过；层边界检查1871个非测试Go文件、零命中、零新增。`029-durable-path-cleanup-lint-20261202-181708/` exit 0、61.269s，固定golangci-lint 2.14.0/go1.27.4，输出 `0 issues`，源码指纹无漂移；未禁用unused、减少检查范围或修改测试配置。build、vet和完整Go尚待复验；知识图谱刷新仍因缺少 `graphify` 模块失败。

## 清理后构建与静态门禁复验

- 清理提交 `f38305fc3` 后，`go build ./...` 报告 `029-pruned-go-build-20261202-181935/` exit 0、63.612s；`go vet ./...` 报告 `029-pruned-go-vet-20261202-182147/` exit 0、40.114s。两次源码指纹均无漂移；完整Go状态见后续记录，不能沿用清理前166包通过的记录。
- i18n根因为 `RfmMatrix.vue` 的“活跃”标签未消费九语言中已有的同名键；仅将该标签接入 `$t`，未修改其他会话在途的语言包、i18n基线或检查规则。`check-i18n-coverage.py` exit 0，`locale_orphans=0`、基线0，点分键未解析数0；raw键由1156增至1157，仍低于既有1167棘轮。
- `029-rfm-i18n-web-20261202-182712/` 中SPA的 `lint:check`、完整Vitest和构建均exit 0，源码无漂移；161文件/1405项测试通过。ESLint实际输出0错误、6警告，不沿用此前5警告的计数。本段未新增浏览器交互验收，也不将单独i18n通过记为整个 `make audit` 通过。
- 枚举误报已追溯至 `ab9d65fa4` 删除的旧 `UnifiedMessage` 模型及 `111_drop_unified_messages.sql`；保留未注册的047历史SQL设计稿，将过期的 `MessageStatus` 常量比对替换为退役契约：退役迁移必须保留明确DROP声明，生产模型不得恢复旧类型或表名。平台、嵌入、来源及意图词典的有效检查继续执行，未添加死常量或新增豁免。
- 新增8项隔离文件夹具回归：当前模型通过，丢失退役迁移、缺失DROP、改名恢复旧表、补死状态常量均失败；有效渠道值缺失、枚举解析失败、意图词条缺失仍失败。旧脚本基线 `029-enum-retirement-baseline-20261202-183239/` exit 1、8项中5项失败；新脚本 `029-enum-retirement-final-20261202-183058/` 8/8通过，独立枚举检查、Bash语法和ShellCheck均exit 0。首次绿色回归后ShellCheck发现未使用变量和未引用分词，已分别删除变量、显式拆分固定名单并复验；首次报告保留。
- 独立枚举检查仍明确报告两项既有警告（平台SQL额外 `system`、`IntentMajor` 无Go绑定）。本门仅做静态文本契约检查，不连接数据库、不执行迁移，也不证明数据库已经使用ENUM。翻译和枚举修复分别本地提交为 `d924ea926`、`c9abf0d57`。
- 完整Go首轮 `029-pruned-full-test-go-20261202-182249/` 的监督器因 `ps` 返回非法UTF-8字节而退出；日志只完成84个包及24个无测试包，结尾为 `make: *** [test-go] Terminated: 15`，没有最终测试退出码，记为未完成，不作为断言失败或通过证据。恢复核对时源码指纹无漂移。保留原日志及 `interrupted.json`；树外监督器仅为进程诊断文本启用替代解码，非法字节夹具修复前复现异常、修复后exit 0，未调整Go命令或测试范围。
- 完整静态审计 `029-pruned-static-audit-20261202-183544/` exit 0、99.001s，源码指纹无漂移；API契约未匹配0/1299、i18n孤立键0、200个shell文件ShellCheck error级及Bash 3.2语法检查通过。覆盖率门读取现有profile，本段未重新生成当前覆盖率；127.0.0.1:8204无实例，默认凭证探针明确跳过，不能记为运行时验收。
- 完整Go重试曾被另一会话Go任务占用名额阻止，待名额释放后串行完成：`029-pruned-full-test-go-retry-20261202-184258/` exit 0、1320.348s，165个独立测试包通过、35包无测试文件，Go与Bridge源码指纹无漂移。166条通过行包含认证预检包的重复执行；普通输出不能枚举逐项跳过，不将监督器JSON计数0解释为零测试或零跳过。该全量执行早于下节新增integration测试文件，后者另有实际运行和vet证据。

## SageX实际上传器到生产路由验收

- 新增Go integration用例 `TestInboxPolicySageXUploaderAcceptance`，串行启动微信、QQ两端的 `UploadBackendAcceptanceTest`；使用实际 `UploadEngine`、文件Room、`UploadHttpClient`、本机TLS、生产Go路由与完整迁移后的隔离PostgreSQL。仅新增三个测试文件，未修改生产上传器、处理器或模型。所有消息均为合成数据，TLS信任仅加入临时测试证书，保留默认主机名验证；识别码及许可使用隔离测试适配器。
- `029-sagex-backend-acceptance-20261202-190852/` exit 0、62.679s，1顶层/3含子例通过、零失败/跳过。两端JUnit各1项实际执行、零失败/错误/跳过，分别7.143s、5.506s；每端3次物理TLS POST，PostgreSQL行数为0→3→3。首次在入站前断连；第二次实际提交3条消息后丢失accepted ACK；Room关闭重开后第三次重报取得3项duplicate ACK并本地落地。
- 三次请求保留安装ID及逐条消息正文，批次ID每次更新；Room重开后退避到期前不重发，确认后再次重开也不重发。实际认证收件箱各有1个双成员群聊（2条）及1个单聊（1条），内容含中文和emoji、状态complete、计数无重复；租户/渠道/规范账号隔离、另一租户读取404及其账号空列表均通过。Go/Bridge监督源码指纹无漂移；该监督范围不含SageX源码，不能据此宣称整段跨仓指纹无漂移。
- 独立传输预验收 `029-sagex-client-transport-20261202-190458/` 中两端各1项、零跳过/失败/错误，实际TLS请求各3次、接收器内存行数0→3→3，两端源码无漂移。该记录与上述PostgreSQL验收分开保留，内存计数不作为数据库证据。
- 新增用例后 `go vet -tags=integration ./internal/router` 报告 `029-sagex-router-vet-20261202-191216/` exit 0、30.349s；`go build ./...` 报告 `029-sagex-post-acceptance-build-20261202-191313/` exit 0、64.145s；两次Go/Bridge源码均无漂移。普通生产lint配置不含测试文件，不将既有lint绿色记为新增integration测试的静态分析结果。
- 两应用随后串行完整复验 `./gradlew --no-daemon --max-workers=1 :app:testDebugUnitTest --rerun :app:assembleDebug`，报告 `029-sagex-uploader-full-20261202-191233/`。微信42套件/240项中239通过、1跳过；QQ43套件/225项中224通过、1跳过，均零失败/错误、debug构建成功，分别45.240s、46.223s。各自唯一跳过项为未配置端点时显式跳过的上述集成用例；它们已在真实后端验收中实际通过，不能将普通全量记为零跳过。两应用源码与构建配置指纹无漂移。
- 本段证明隔离凭证下的实际上传传输、生产后端持久化、业务去重及收件箱补读。它不证明真实平台来源账号、生产DI/Keystore、完整进程冷启动、设备通知链路或平台下行执行；安装UUID不是可信来源账号身份。两端debug APK仅构建，未安装、启动或切换设备账号。

## 提交前静态复核

- `029-uploader-final-review-20261202-192219/` 中层边界检查1871个非测试Go文件、零命中；裸goroutine检查2715个文件、零命中；新增Go测试gofmt及两仓差异检查均通过。两仓知识图谱刷新仍为 `ModuleNotFoundError: No module named 'graphify'`，未安装依赖或宣称刷新成功。
- 该轮独立架构检查exit 1，仅报029早先提交 `5eb1a6e98` 中 `account_message_gate_repository_test.go` 的冗余后缀。仅改名为 `account_message_gate_safety_test.go`，内容逐字节不变，SHA-256均为 `16e1b0ffb121041f1d9f9014a756237e28d5ca771d50e55cb795ef84cd4c2113`，未修改门禁或测试断言。复验 `029-policy-naming-architecture-20261202-192605/` exit 0、34.944s，保留四项既有Service接口启发式警告，不记为零警告。
- 改名后的五项顶层回归 `029-policy-naming-regression-20261202-193122/` exit 0、29.923s，5顶层/12含子例通过、零失败/跳过、源码指纹无漂移；覆盖仓储不可用、身份解析失败或漂移、回复与线索绑定独立、回复仓储故障及多租户缺租户时默认关闭。该轮复核时，改名归一化后的Go/Bridge源码与完整Go回归仅差随后新增、另行通过实际运行及vet的SageX integration测试；后续Bridge验收新增文件及结果见下节，不沿用旧指纹覆盖新文件。
- SageX两项新测试及更新后的证据文档已定向本地提交 `cce951e`；提交前核对与完整Gradle验证的源码及构建配置指纹一致，提交后三文件均入库、SageX工作树干净。未推送或发布。

## Bridge七项E2E修复与实际后端验收

- 既有 `p3h-e2e.test.js` 在模块收集时以初始false计算 `it.skipIf`，稍后 `beforeAll` 的健康检查无法撤销跳过。`029-bridge-e2e-skip-reproduction-20261202-193704/` 中临时健康服务实际返回200，但七项仍跳过、两个本地测试通过，仅一条GET `/healthz`，没有业务请求。按九项实际执行、零跳过的断言检查该结果明确失败；该复现不能解释为后端不可达。
- 已将这七个过时场景对齐当前认证和v4契约，保留目标白名单及两个本地协议测试：显式配置才启用；有配置时健康失败即失败，不再静默跳过。实际使用Bridge的 `getOutbox`、`commitOutbox` 和 `ackOutbox`，要求领取非空消息及完整七字段claim，校验上报重报、提交许可、正常/重复/不存在/过期ACK、识别码、账号/租户边界和旧协议拒绝。旧X-Request-Id场景没有有效回显断言，本段不宣称溯源透传通过。
- 新增 `TestInboxPolicyBridgeHTTPAcceptance`，复用完整迁移、实际JWT登录、账号API和生产路由，创建两个租户的三个隔离账号及同ID出站行。仅在 `BRIDGE_HTTP_ACCEPTANCE=1` 时执行，要求Vitest九项全部通过、零跳过，同时核验持久状态、其他作用域未消费及收件箱HTTP补读。子进程失败使用非致命断言，独立检查继续执行，整个用例仍保持失败；不会把部分结果折算为整体验收通过。临时配置含测试识别码，使用0600权限并随测试清理；报告另存本次JS源码散列，补足Go监督器不覆盖Bridge测试目录的边界。
- 首轮 `029-bridge-http-red-20261202-194502/` 因新夹具误用模型字段而编译失败，已修正，不作为预期断言失败的RED证据。等待其他会话Go任务正常结束后的 `029-bridge-http-red-20261202-195425/` 实际运行的是修复后的JS，9项中4通过、5失败、零跳过，不将目录名当作旧跳过实现的RED证据；其中夹具正文相同触发业务去重，现改为两条不同正文。MessageHub应为 `received`，收件箱来源状态才是 `complete`，两者分别断言。
- 最新实际后端报告 `029-bridge-http-final-blocked-20261202-200043/` exit 1、20.242s，Go一项顶层失败、零跳过，源码无漂移；子进程9项全部实际进入、5通过/4失败/零跳过。认证上报两条 `accepted`、相同事件重报两条 `duplicate` 通过；缺失或错误识别码401、跨账号/租户请求403及未知渠道400通过。出站领取失败后，许可与ACK相关场景缺少claim而继续失败，不能记为许可、交付或ACK通过。
- 阻断原因已定位：账号API成功创建绑定 `tenant_id=0` 全局 `douyin` 预设渠道的租户账号，但 `NewBridgeAccountOutboundAuthorizerWithRepositories` 对该渠道调用仅按租户查询的 `ChannelRepository.GetByID`，未命中全局渠道而返回403 `account_channel_mismatch`。该账号的出站行保持 `pending`、领取次数0；本轮未执行平台发送。授权器文件有其他会话在途修改，未改写该文件，也未改用租户私有渠道夹具绕开问题；须汇合全局渠道可见性修复并重跑这项验收。
- 同一失败用例中独立继续的数据库与实际收件箱HTTP断言通过：仅两条唯一入站、正文及emoji完整、MessageHub为 `received`；对正确租户和账号的会话列表及消息补读均200，两条不同消息的来源状态均 `complete`；另一租户读取同一会话404。其他账号与租户的同ID出站行未领取、未确认。这些局部结果不改变该用例整体失败状态。
- 最新完整Bridge复验 `029-bridge-http-web-final-20261202-195839/` 中测试、lint、构建均exit 0，分别27.705s、2.199s、0.557s：1483项中1476通过、7项显式集成跳过、零失败；lint为0错误、5项既有unused警告。源码、测试、脚本及构建配置指纹无漂移。普通全量未配置隔离端点，不能记为零跳过或实际后端验收通过。
- 新增用例后 `go vet -tags=integration ./...` 报告 `029-bridge-http-go-vet-20261202-195816/` exit 0、19.207s；`go build ./...` 报告 `029-bridge-http-go-build-20261202-195835/` exit 0、50.245s，两次源码无漂移。随后只调整新测试失败时继续独立检查的控制流，最终 `go vet -tags=integration ./internal/router` 报告 `029-bridge-http-final-router-vet-20261202-200104/` exit 0、2.804s、源码无漂移；不将此前165包全量结果当作新验收已经通过。
- 最终静态复核 `029-bridge-http-final-static-20261202-200313/` 的层边界、裸goroutine、架构、gofmt、JS语法和差异检查均exit 0，架构检查42.056s，两个本轮测试文件散列不变。graphify仍exit 1、缺少模块，不记为通过；静态绿色不抵消上述实际后端失败。
- 提交前再次比对实际后端报告的Go/Bridge源码指纹，本轮两个测试文件仍完全相同；共享树中的 `internal/repository/message_hub_inbox_ctx.go` 与 `internal/service/inbox_ingress.go` 已由并行工作继续修改。本轮保留这些变化，以上运行结果均对应各自记录的源码快照，不据此宣称当前共享工作树全量通过；全局渠道授权修复汇合后须在届时快照重跑实际后端验收。

## 尚需闭环

- 补齐真实平台执行、设备真实链路网络中断及完整应用启动恢复；现有跨进程验收覆盖Node交付客户端和隔离路由Go服务的SIGKILL，新增SageX验收覆盖实际TLS断连和Room关闭重开，均不能替代完整应用冷启动或实际平台执行。旧随机ACK脚本不作为证据。
- SageX设备、生产DI/Keystore和可信来源账号身份边界；微信/QQ模块仅有采集上传端，没有下行执行器，安装UUID不能作为已验证来源账号。实际上传器到隔离生产后端已通过，设备采集和真实平台执行仍未验收。
- Go全包、SPA、Bridge、SageX、迁移及静态证据已分段记录；Bridge九项实际执行已暴露全局渠道绑定账号出站403，必须修复并重新完成许可、交付和ACK验收。浏览器证据仍仅证明断网后手动HTTP补读，不证明自动线程恢复或持久WebSocket重放。T021、T023保持未完成。
- 完成上述验收后，再取得推送或发布等不可逆操作的明确批准。
