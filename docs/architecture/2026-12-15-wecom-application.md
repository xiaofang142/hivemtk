# 企业微信自建应用的成员私聊与消息总线

`wecom` 处理企业成员发给自建应用的消息。成员须在应用可见范围内。应用通过 `message/send` 以自己的身份向成员回复。此链路不提供代成员向普通外部联系人自动回复的权限。微信客服使用独立的 [wecomcs 协议](2026-12-14-wecomcs-protocol.md)。

## 配置与账号关联

1. 管理员进入 `/channels/accounts`（「触达运营 → 企业微信自建应用」旧路径 `/wecom/application` 已重定向到渠道账号页），打开「添加自建应用」，填写 CorpID、AgentID 和应用 Secret。接收回调时还需要 Token 和 43 位 EncodingAESKey。默认打开回调，关闭应用 AI。
2. 保存后，将公网 HTTPS 域名与显示的回调路径拼接，填到企业微信自建应用的「接收消息」配置中。路径为 `/api/webhook/wecom/{id}?identify_code={编码后的识别码}`。路径里的 `id` 来自应用账号，不能替换成 AgentID 或渠道账号 ID。
3. 点击「配置成员/群聊策略」跳转到 `/channels/accounts?channel_account_id={关联渠道账号 ID}`，自动打开完整渠道账号编辑弹窗，核对负责人和数据范围，启用渠道账号，选择自动回复智能体并开启单聊或群聊回复。需要线索分析时，另选线索智能体并启用单聊或多聊线索和租户的线索分析。两个模块各自累计消息，默认两条触发，首条触发需设为 1。确认策略后再打开应用 AI。关闭回调时同时关闭应用 AI。
4. 编辑时空白或掩码凭据保留原值。令牌优先使用应用 Secret，兼容历史 CorpSecret。切换已关联的企业或应用需新建账号。管理员重置识别码后应及时更新企业微信侧的 URL。
5. 管理员可对已启用的应用点击「刷新应用令牌」，强制向企业微信换取令牌。成功后核对有效期。应用授权、公网回调验证和实际成员收发需要分别验收。

应用配置读取与识别码重置需要管理员权限。健康度、风险和选号响应对凭据脱敏，普通成员查询渠道目录和账号时隐藏回调识别码。账号状态、负责人、数据范围、智能体绑定和私聊/群聊策略统一在渠道账号完整编辑入口配置，平台页只负责应用接入和跳转；禁止把应用关联改为群聊或改绑其他渠道。

轮换应用凭据会清空旧令牌。为防止异步任务继续使用旧账号快照，读取缓存令牌前按租户和账号重新加载配置，核对应用身份、启用状态和凭据。刷新结果只在租户、账号和凭据仍匹配时写回，避免轮换前发起的请求覆盖新令牌。

## 回调、入箱与回复

| 环节 | 核对依据 | 重复或异常处理 |
| --- | --- | --- |
| GET 验证 | 识别码绑定租户及账号，核对签名、解密和接收企业 | 原样返回挑战正文，保留 `%` 等字符 |
| POST 上报 | 在写入 `webhook_events` 前检查应用状态、签名、接收企业、明文中的企业和 AgentID，并校验外层提供的身份 | 拒绝明文、错应用和错租户。重复投递按租户、应用账号与消息 ID 去重，成功应答 `success` |
| 入箱 | `InboxIngressService` 将原始 `MsgId`、成员 `FromUserName`、发送时间和平台账号写入 `message_hub` | XML 和 JSON 使用相同身份，长数字 ID 保留精度。系统事件跳过消息入箱，群聊和非文本不登记自动回复批次 |
| 回复批次 | 只有来源身份齐全的成员私聊文本可以进入批次。入箱负责触发 `TriggerInboundAI` | 回调任务不再触发第二次。实时、延迟、补触发和恢复共用成员会话标识 |
| 出站 | `sendOutbound` 认领规范待发记录，核对租户、应用、私聊收件人、开关、接管状态和额度 | `touser` 取原成员 userid，`agentid` 取应用配置。拒绝广播、多收件人及不匹配的会话 |

复核中发现，同一成员在两个应用中曾复用会话，接管期间的补触发也可能绕过锁。当前会话为 `wecom-{应用账号ID}-{成员userid}`，接管键为 `sess_wecom_{应用账号ID}_{成员userid}`，并带租户作用域。接管期间继续入箱，发送前再次检查接管状态。解除后可按原私聊策略补触发。

## 回执与额度

平台请求发出后，原请求取消曾导致待发记录停留在 `pending`。现在发送日志、退款和总线结算分别保留租户上下文并使用最长 5 秒的独立超时。

| 平台结果 | 总线状态 | 额度与后续动作 |
| --- | --- | --- |
| `errcode=0`，收件人有效且有 `msgid` | `sent` | 保留一次预扣，记录租户、应用、收件人和平台回执。平台接受不代表成员已读 |
| 明确拒绝或收件人无效 | `send_failed` | 释放本次预扣。无效收件人不重试 |
| 请求发出后结果不明、响应损坏或成功响应缺少 `msgid` | `unknown` | 保留一次预扣，不自动重发。先核实平台记录，避免重复发送 |

## 本地复核依据

- [路由测试](../../user-server/internal/router/wecom_application_test.go)覆盖管理员、普通成员、跨租户读取、识别码和健康接口。
- [控制器测试](../../user-server/internal/controller/wecom_application_test.go)使用本地加密通知及测试数据库核对建号、握手、错误拒绝、重复通知、密文事件、入箱及凭据轮换。
- [服务测试](../../user-server/internal/service/wecom_application_test.go)使用模拟触发器和平台回执，核对成员批次、跨应用会话、接管、取消后的结算、日志和额度。
- [管理端测试](../../user-web/tests/unit/channels_module.test.js)与[渠道账号策略测试](../../user-web/tests/unit/channel_account_policy.test.js)覆盖渠道账号页、应用配置入口与策略编辑；原微信客服管理端测试已随后续渠道页收敛删除。

本地验证使用隔离测试库与模拟平台。生产结果见[上线记录](../operations/PROD_TOPOLOGY_CHANGES.md)。核对回调和令牌时仅记录状态、时间和计数，不记录凭据、完整 URL 或成员消息正文。

## 2026-12-15 本地验收结果

管理端提交 `ac6898396`，后端提交 `9bec0502b`。以下结果来自同一工作树。

| 场景 | 实测结果 |
| --- | --- |
| 账号和权限 | 普通成员可见应用名称，读取应用配置和重置识别码均返回 403，跨租户读取详情返回 404。管理员重置后，详情返回新识别码。健康摘要的五项凭据均脱敏，同一账号同时命中登录封禁和风险封禁时只计一次 |
| 回调和去重 | 缺签名、接收企业不符或 AgentID 不符均返回 401，未写入事件。相同 `MsgId` 分两次加密投递，两次均返回 200 和 `success`，只保存一条密文事件、一条入站消息 |
| 成员私聊 | 绑定智能体、首条触发且关闭应用 AI 时，加密事件处理完成，入站 1 条，出站 0 条。发送前发生人工接管时，平台调用和额度消耗均为 0 |
| 回执和取消 | 模拟平台响应时取消原请求，接受、明确拒绝、结果不明分别保留 1、0、1 份额度。缺少 `msgid` 时仅有一条 `unknown` 记录，延迟重试任务为 0 |
| 管理端点验 | 本地组件显示 `/api/webhook/wecom/23?identify_code=sim%2Ba%2Fb`。编辑时显示「留空保留原值」。关闭回调保存后显示「企业微信应用配置已保存」「接收回调 · 关闭」「应用 AI · 关闭」 |

后端定向回归通过 248 个顶层用例，路由 3 个、控制器 14 个、仓储 23 个、服务 208 个，跳过 0 个。四个包的 `go build -trimpath` 和 `go vet` 均通过。按[测试规范](../standards/TESTING-STANDARDS.md)配置隔离测试库后，可在 `user-server/` 复跑本轮用例。

```bash
GOMAXPROCS=2 GOMEMLIMIT=1100MiB GIN_MODE=release EMBEDDING_ALLOW_FALLBACK=true \
  bash ../scripts/check-build-budget.sh go test -p 1 -count=1 \
  ./internal/router ./internal/controller ./internal/repository ./internal/service \
  -run '(?i)wecom|TestN08|TestN17|TestBatchK|TestOutboundBehaviorFreezeGolden|TestInboxIngress.*Recheck|TestAIReplyRecovery|TestE2E_.*FourChannels|Test(ReportHealth|GetLatestHealth|ListHealthHistory|GetRiskAccounts|SelectHealthyAccount|ConsumeQuota|ResetDailyQuota|GetHealthSummary|ChannelAccount|ChannelIdentify|ChannelCatalog|ChannelMaster|ChannelManagement)'
```

管理端定向测试 85 个通过，全量 Vitest 通过 217 个文件、2,158 个用例。ESLint、`npm run lint:check`、`npm run build` 均通过。分层、架构和裸协程检查通过，严格接口契约检查覆盖 2,162 个后端接口和 1,312 个前端调用，未匹配调用为 0。

### 主干合入后的复核

`f8122765b` 曾将微信客服旧列迁移改为 GORM 列查询与改名，该旧列修复模块已随后续适配器账号迁移（`v3.212.0`）删除；历史兼容回填由迁移承接。`bash scripts/check-gorm-only.sh` 通过。`TestWeComCSLegacyColumnsPreserveAccountAndCursor` 在隔离库连续执行两次迁移后，账号、同步游标和更新时间均保留。

管理员刷新原先只清空内存对象，服务重新加载账号后仍可能命中数据库缓存，且响应缺少脱敏。现在手动刷新跳过缓存，仍检查租户、账号状态、应用身份和当前凭据，普通取令牌继续复用有效缓存。管理端不使用刷新响应覆盖已关联的渠道账号和回调路径。管理端六个相关文件的 44 个用例通过，严格接口检查匹配 1,311 个前端调用，未匹配数为 0。

线上排查时先从应用查 `platform_channel_accounts`，按租户和渠道核对 `channel_accounts` 的启用状态、`dm` 类型和识别码。应用与渠道账号的主键可能不同。再核对企业微信「接收消息」URL 的查询参数。缺少识别码或映射指向已删除的渠道账号时，回调在写入事件前即被拒绝。

验收时用同一可见成员连续发送达到策略阈值的私聊文本。按租户、应用和时间核对 `webhook_events`、`message_hub` 入站、客服会话、出站状态与平台回执。用入站消息 ID 关联 `lead_analysis_receipts` 和 `lead_analysis_cycles`，再核对 `lead_mining_judgements` 及命中记录。分析完成后是否生成线索取决于内容和评分条件。

本轮日志中的 `42P01` 来自 `TestSetup_WeComRoutes` 在空测试库上初始化完整路由，后台任务访问了未建表。`23505` 来自 `TestOutboundBehaviorFreezeGolden` 的飞书文本和卡片模拟回执共用 `om_golden_feishu`。两项用例均通过。macOS 冷构建的 `-Wgnu-folding-constant` 来自 `go-m1cpu@v0.1.6`，构建退出码为 0。
