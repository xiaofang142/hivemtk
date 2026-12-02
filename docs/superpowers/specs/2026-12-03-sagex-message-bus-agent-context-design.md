# SageX 授权、统一消息总线与智能体上下文整改设计

**日期**：2026-12-03

**状态**：设计稿 v1.0，等待用户确认；确认前不修改产品行为代码

**任务**：工作区 `docs/未完成任务清单.md` §3.40 / `BUS-CONTEXT-LICENSE-01`
**本稿边界**：跨仓目标架构与验收方案；不是现网安全认证、迁移执行记录或发布授权。

## 1. 目的与结论摘要

本设计把 SageX 设备授权、所有渠道进入 HiveMtk 的消息处理、以及从入站事实到 AI 回复/线索动作/平台回执的链路放在同一个信任模型里审视。目标是让每一项身份、会话、上下文事实和送达状态都能说明由谁认证、由哪个组件生成、作用于哪个租户/账号/会话，以及证据保存多久。

本轮代码审查已看到可复用的生产能力：服务端有统一 Inbox/Ingress 与出站 claim/ack 实现；消息 Hub 保存入站事实；上下文视图、scope 派生、若干上下文感知意图/销售/线索调用和 SageX V2 challenge/proof、设备绑定、撤销、artifact 记录均有实现。它们的存在不等于全部入口已经接线，也不证明生产配置、迁移和设备行为已验收。

最重要的设计结论：

1. **授权不是 APK 内的秘密或不可复制的机器码。**服务端签发的账号/许可证权益、服务器原子绑定的持久设备公钥和可验证的 app/设备证明共同决定是否可用。重装、恢复和换机的绝对阻止不可承诺；恢复应走受审计的管理员解绑/重新激活流程。
2. **设备证明必须证明实际用于签名的持久密钥。**客户端长期实例签名密钥与临时 attestation 密钥目前分离，而严格服务端路径要求 attestation 叶证书公钥等于 proof 公钥；必须统一密钥生命周期，不能删除服务端比对来“修复”正常客户端。
3. **渠道消息身份由服务端从认证绑定确定。**客户端上报的 channel/account/installation/session 字段都不是租户或账号授权凭据。消息协议可以接受客户端提供的平台消息标识用于去重，但不能让客户端指定跨作用域的 Bus LLM 会话身份。
4. **七天是业务会话的滑动空闲期限，不是聊天历史、provider prompt cache 或模型原生 session 的期限。**业务会话、渠道会话、provider continuation、prompt prefix cache 和最终答案 cache 分开建模、配置和清理。
5. **上下文按作用域和来源授权后最小化投影到每个阶段。**上下文构建/租户/可见性校验失败时不能退回到缺上下文的模型路径；允许有限的确定性规则回复、人工接管或拒绝处理。
6. **ACK 是分层事实，不统一伪装成“送达”。**服务端持久受理、渠道发送端 API 受理、平台回执以及最终用户可见是不同状态；不确定结果不得盲目重发。

## 2. 目标、非目标与安全承诺边界

### 目标

- SageX 仅采集设备可见的 Android 通知、持久排队并上报；在服务端账户绑定后将通知转换为统一消息事实。SageX 不抓取微信/QQ DOM、不解析平台数据库、不直接向渠道发送回复。
- Bridge、Embed、Telegram、飞书、企微、QQ、WhatsApp 等入口将各自厂商消息映射到同一内部事件模型和 Hub；各渠道仍拥有自己的连接、Webhook 验签/解密、限流、发送 SDK 和回执映射。
- 服务端从可信租户、渠道账号、会话参与者、群/私聊根和当前消息派生会话作用域；做去重、无效/回环/权限门禁、持久收件箱、AI 编排和出站投递。
- 为意图、情绪、拟人评估、销售回复、线索 Detect/Judge/ReAct 等每一个真实执行的模型阶段定义输入视图、来源、范围、预算、模型/工具权限与审计证据；不把“有类型/有测试”当作“生产已接线”。
- 提供跨仓可分批实施的模块边界、负向安全测试和真实环境验收条件。

### 非目标

- 不将平台控制面数据库改造成客户会话/订单/CRM 数据库；平台只存授权、发布、租户权益和设备绑定等控制面元数据。
- 不把提示词缓存当会话持久化、答案缓存当事实来源，也不要求所有规则型阶段都转成 LLM 调用。
- 不试图靠混淆、安装 ID、ANDROID_ID、设备指纹或客户端时钟建立不可伪造身份。
- 不统一抹平渠道特性，不以一个“delivered”字段取代渠道实际能证明的状态。
- 不在本设计阶段改代码、初始化实现脚手架、修改生产环境变量、执行生产迁移、修改仓库可见性、发布客户端或发送真实客户消息。

### 可对外承诺的授权边界

建议产品承诺表述为：**许可证在服务端绑定到一个当前有效的安装密钥；复制激活码或使用另一把密钥通常不能复用同一席位。卸载、备份恢复、设备迁移、系统重置或硬件更换后，是否能恢复取决于该设备的 Keystore/备份行为和授权策略；无法承诺对所有厂商设备绝对禁止迁移。需要换机/恢复时由管理员审查后释放旧绑定并重新激活。**

这比“一机一码、重装必失效、绝对不可迁移”准确。攻击者若能控制已解锁设备或应用进程，可能调用硬件密钥、Hook 客户端、伪造未被服务器验证的字段或利用合法运行时；硬件证明提升攻击成本，不代表无法攻击。

## 3. 代码基线与证据等级

### 本轮观察到的版本

| 仓库 | 本轮观察基线 | 备注 |
|---|---|---|
| `hivemtk-user` | 设计初始审查基线 `a6a430237d6a5453bf373b25bfe97558c0481cc0`；合并前复核本地 `master`=`d4f5d87d507560e9638415a8320d452dee243b47` | 产品原主工作树有其他会话修改 `user-server/internal/service/webhook_wechat_fix_test.go`；本工作树未携带或修改该文件。`d4f5d87d` 尚未完成相关定向测试；任何行为模块实施前仍须重新核对主干。 |
| `sagex` | 本轮此前观察 `main`=`01aba80`，比 `origin/main` 本地领先 4 个提交 | 不是本设计分支；实施前重新检查当前 main/工作区。 |
| `hivemtk-platform` | 本轮此前观察 `master`=`4cc7c08`，比 `origin/master` 本地领先 3 个提交 | 不是本设计分支；实施前重新检查当前 master/工作区。 |

这些是静态检查时的本地代码版本记录，不代表远端最新、生产部署版本或跨仓同一时点发布版本。产品任务清单旧基线已过时；本稿记录替代基线。每个实际实施模块的起点都必须再次更新远端引用、记录精确 commit，并审阅当前工作树和相邻在途任务。

### 初始审查后的主干差异复核

合并准备期间，本地 `master` 从设计初始审查基线推进到 `d4f5d87d`。差异复核确认 `b943d65c` 在 `IngestMessage` 增加 `client_source`、`source_package`，并为 `IngestAck` 增加可选 `code`；没有改变顶层 `llm_session_id` 字段或统一 gateway 响应不返回 `SessionID` 的观察。`d4f5d87d` 调整 `lead_mining.go`，此前记录为编译错误原因的五个缺失成员引用已不在该文件中；由于复核时另一会话正在运行 Go 测试，尚未在该最新基线上重跑 channelgw 定向测试，故不再将旧错误描述为当前阻塞。其他 §3.3 代码事实未见上述两个提交修改；仍须在各行为模块施工前以当时主干重新验证。

### 证据标记

- **代码可见**：在记录的代码基线上读到实现/调用；不代表运行环境已启用。
- **测试覆盖**：有对应测试代码或本轮指定测试实际通过；测试存在但未执行不得标为通过。
- **运行态未验证**：没有生产环境变量、数据库迁移运行记录、真实设备或真实渠道回执证据。
- **设计建议**：本稿目标行为，尚未实现，须用户批准后分模块落地。

### 现状矩阵

| 能力 | 当前核验 | 证据边界/缺口 |
|---|---|---|
| 统一入站 | **代码可见**：`InboxIngressService`、`IngressPipeline`、统一网关；Router 有相关依赖装配。Bridge/Embed/部分 Webhook 最终可进入共享 ingress。 | §3.39 当前另有渠道/网关施工。其合并前后的最终调用拓扑需要实施时重新核对；本设计不改该范围、不把未合并施工当已验收。
| 认证账号身份 | **代码可见**：统一网关由 bridge 凭据/身份绑定确定 tenant/channel/account，并覆盖消息自报的部分渠道字段。 | `installation_id` 是设备/安装元数据，不是鉴权凭据。各平台 Webhook 的租户/账号解析仍需按实际渠道逐个复核；不得只凭路由装配推断全渠道一致。
| 入站统一协议 | **部分可见**：`channelgw.IngestMessage`、event 转换、history、重复/无效 ACK 类型已定义。 | 顶层 `llm_session_id` 可由上报事件透传；服务端持久化 helper 对非空值原样接受。服务端统一网关响应当前未返回定义中的 `SessionID`。协议定义与真实接线不完全一致。
| 历史与会话 | **部分可见**：Hub 可存消息事实，存在渠道 `SessionIDForInbound` 与 ContextView。 | 未找到 Bus LLM session 生产持久状态创建、七天过期清理/轮换闭环；`chat_history_redis` 的工具历史 TTL 不能证明业务会话或 provider continuation TTL。
| Scope 身份校验 | **代码可见**：tenant/platform/account、group/DM 根参与 scope hash；dispatcher 有 `validatedLLMSessionRef`。 | `DeriveScopeIdentity` 保留非空 scope `BusLLMSessionID`，其校验是对已带入的值做一致性比较，并不建立上游 ID 的授权权威。尚未证明跨租户实际数据泄漏。
| Agent context | **部分可见**：统一 ContextView、事实 provider、部分 intent/sales/lead 上下文感知调用。 | Smart CS 构建上下文失败可 warning 后退化；销售旧路径可不带 view；fine-intent 独立入口传 nil；Humanize evaluator 调用漏传已有 ContextView；具体 ReAct/fallback/情绪等生产阶段仍要按真实调用逐一登记。
| ACK / 下行 | **代码可见**：Inbox 出站 claim、租约/fencing 与 Bridge ACK；通道有自己的 sender。 | 上行 accepted 不是下行 delivery；各渠道能证明到哪一层不同。未知发送结果、平台 API 接受与最终用户可见要保留为不同状态。
| SageX V2 授权 | **代码可见**：challenge/proof、公钥摘要绑定、撤销/心跳、artifact 字段、唯一索引/迁移脚本。 | 长期签名 key 与临时 attestation key 分离，与严格服务端 leaf==proof 公钥检查冲突；默认严格开关、锚点和现网迁移状态未验证；挑战去重为进程内状态。
| 设备证明 | **代码可见**：服务端校验挑战、签名、包名/签名摘要、证书链和根等。 | 代码检查未见完整 CRL 状态与 TEE/StrongBox 级别强制；客户端/平台生产配置、真实设备证书链、Android 新根证书覆盖均未做现场验证。
| 生产/设备 | **运行态未验证** | 未读取真实 `.env`/密钥、未查询生产数据库或迁移记录、未重装/备份迁移真机、未触发真实渠道回执；本稿不宣称现网已安全或已升级。

## 4. 目标分层架构

```mermaid
flowchart LR
  subgraph Clients[渠道与采集端]
    SX[SageX Android 通知监听]
    BR[Bridge 渠道适配器]
    EM[Embed HTTP/WebSocket]
    WH[Telegram/飞书/企微/QQ/WhatsApp Webhook 或 SDK]
  end

  subgraph Auth[平台控制面]
    REL[签名发布制品与版本登记]
    LIC[许可证权益/账号/席位]
    CH[一次性 challenge 与设备公钥绑定]
    ATT[Attestation 根/撤销/应用完整性策略]
    REV[撤销/管理员重置审计]
  end

  subgraph Product[HiveMtk 用户服务端]
    AD[渠道适配与凭据验证]
    N[规范化/账号解析/无效与回环门禁]
    HUB[(Durable Inbox / MessageHub)]
    SCOPE[服务端 scope 与业务会话解析]
    CTX[来源证明事实集与最小上下文投影]
    ORCH[Intent / Sales / Lead / ReAct 编排]
    OUT[(Transactional Outbox / Claim / Fencing)]
    SEND[渠道专属发送适配器]
  end

  SX -->|已绑定授权的通知事件| AD
  BR --> AD
  EM --> AD
  WH --> AD
  AD --> N --> HUB --> SCOPE --> CTX --> ORCH --> OUT --> SEND
  SEND -->|渠道实际能力范围内的 receipt| Clients
  SX <-->|challenge/proof/heartbeat/revoke metadata| LIC
  REL --> LIC
  CH --> ATT
  LIC --> REV
```

平台控制面与用户业务面分离：控制面可存许可证、账户绑定、设备公钥摘要、证明状态、构建制品摘要、心跳时间、撤销和审计元数据；不得存通知/聊天正文、客户画像、线索或订单。设备消息正文只进入用户服务端授权租户范围内的 Inbox/Hub，且按产品数据保留策略管理。

### 当前与目标数据边界

```mermaid
sequenceDiagram
  participant C as 渠道适配器 / SageX
  participant G as 用户服务端 Gateway
  participant I as Inbox / Hub
  participant A as AI 与规则编排
  participant O as Outbox / Sender
  participant P as 渠道平台

  C->>G: 上报原始渠道事件 + 认证凭据
  G->>G: 从凭据得 tenant/account；规范化字段；门禁/去重
  G->>I: 原子持久化规范事件与上下文事实
  I-->>C: accepted/duplicate/retry/rejected（服务端受理语义）
  I->>A: 只投递已持久化且可处理的事件
  A->>A: 作用域校验、构建来源化 ContextView、阶段化推理
  A->>O: 原子创建有幂等键的出站意图
  O->>C: claim 带租约与 fencing token
  C->>P: 渠道专属 API/SDK 发送
  P-->>C: 平台实际返回的受理/回执（若提供）
  C->>O: ACK 结果与平台证据
  O-->>A: 可观察的发送状态；不确定态不冒充 delivered
```

入站确认需在可靠持久化之后返回。若现行适配器/数据库无法把“持久化消息”和“后续处理任务”放进同一事务，可在服务端引入可恢复的 Inbox 状态机或事务 outbox；具体存储方案由实施阶段按现有 DB/队列决定，不允许先 ACK 再依赖内存 goroutine 才保证处理。

## 5. 统一入站协议与身份权威

### Canonical Inbound Event

内部事件必须具备以下语义字段；对外 JSON 可按渠道兼容映射，不要求一次性重命名所有现存字段：

| 字段语义 | 来源与规则 |
|---|---|
| `schema_version`、`event_id` | 版本可协商；event ID 由渠道稳定消息 ID、服务端账号作用域和必要的内容/方向信息确定，缺少平台 ID 时使用服务端生成并记录幂等证据。不能把来自另一账号的相同平台 ID 当全局重复。 |
| `tenant_id`、`channel`、`channel_account_id` | 从已验证的 bridge token、Webhook 账号绑定、Embed visitor token/会话等认证上下文解析。载荷自报值仅供交叉检查；不匹配拒绝或隔离，不能用载荷覆盖凭据推导的值。 |
| `conversation_id`、`group_id`、`sender_id` | 由适配器按厂商稳定 ID 映射。DM 作用域用会话 ID 或稳定 peer ID；群聊 scope 根必须是 group ID，thread/reply ID 不得把群拆成互不相关的会话。昵称、显示名和通知 title 不作身份 key。 |
| `platform_message_id`、`correlation_id`、`direction`、`occurred_at` | 保存原始厂商回执/关联证据及服务端接收时间；客户端时间需标记为不可信观察值。入站、历史回填和本机回环具有不同 direction/source。 |
| `content`、`attachments`、`content_hash` | 原始正文按租户数据政策存储/访问；附件保存受控引用、MIME/大小/安全扫描结果，不把外部 URL 当可直接抓取授权。内容哈希只协助同账号范围的去重，不替代事件身份。 |
| `provenance`、`visibility`、`audience` | 每项事实标记来源组件、源记录 ID、来源可信等级、作用域、采集/接收时间和可见性。群聊只以群成员可见信息组成 audience；不把个人私聊画像默认带入群上下文。 |
| `history` | 历史导入必须标记为 context-only/backfill、保留原始时间和发送方；不可被当作实时用户消息再次触发 AI、销售副作用或出站回复。 |
| `session_id` | 仅为服务端按 channel/account/DM-or-group-root 计算的渠道会话键；可为兼容客户端缓存返回，但不是授权凭据、模型 continuation 或客户可控 ID。 |
| `bus_llm_session_id` | 仅由服务端从可信 scope 及服务器 session store 解析/签发。兼容旧字段时，客户端自报非空值必须忽略或严格比对后拒绝；不得直接写为 Hub 权威值。默认不向采集端下发该业务会话 ID。 |

### 入站处理状态机

1. **Authenticate**：验证渠道 webhook 签名/secret、bridge 凭据、Embed 身份或 SageX 许可证会话；从认证记录得到 tenant 与 account。installation ID 只是审计/关联字段。
2. **Normalize**：适配器转换成 canonical event；规范化方向、群/私聊根、稳定 sender、平台消息 ID 与内容类型。未知/缺失账号不可落到默认租户。
3. **Gate**：校验租户与账号状态、消息类型/大小、来源允许列表、时间窗口、回环、撤销、群可见性、重复和历史回填语义。拒绝需分类、可观察且不暴露租户内部信息。
4. **Persist**：事务写入 Inbox/Hub、去重键和待处理状态；必要时一并写任务 outbox。只在此后返回 `accepted`。唯一键/事务处理并发重复。
5. **Dispatch**：后台/可恢复 worker 从持久状态推进；推理超时不丢失已接收消息。人工接管/无回复门禁也是明确的终态。

目标 ACK 状态：

| 状态 | 含义 | 发送端动作 |
|---|---|---|
| `accepted` | 服务端已可靠持久化该事件，后续工作由服务端负责 | 不再重传相同事件；可查询处理状态 |
| `duplicate` | 同 tenant/channel/account 的幂等键已持久化 | 停止重复投递 |
| `retry` | 可恢复性服务端错误，未承诺持久受理 | 依 `retry_after`/指数退避重试同一幂等键 |
| `rejected` | 鉴权、schema、账号、策略或内容门禁永久拒绝 | 停止自动重试；客户端仅按错误码决定人工修复 |

**不变量**：ACK 是对入站服务端责任的确认，不代表 Agent 完成、出站已尝试、渠道平台已接受或用户已看到回复。ACK 响应应带稳定 `event_id`、服务端时间和可机器判别的安全错误码；不回显秘密、proof、原文或账号凭据。

### 兼容与切换策略

- 保持现存 SageX/Bridge 客户端要求的 schema 字段和逐事件 ACK 兼容。新增字段采用 additive 方式；删除或改变 `llm_session_id` 语义必须经协议版本/能力协商，且 server 先部署兼容读取但不信任，再升级客户端，最后移除旧字段。
- `SessionIDForInbound` 可作为渠道 session 规范实现，但必须由服务端规范化后的认证账号与会话根计算。若既有客户端缓存该值，明确它只是恢复会话路由的提示，不可据其授权或访问跨账号历史。
- History/backfill 先只作为 context source，不触发 live dispatch；回填任务需独立 idempotency namespace，限制最大跨度/条数并有审计。
- 不把整段历史或服务器派生内部 `BusLLMSessionID` 作为 ACK 的隐式契约；真实网关 response 与协议类型必须有契约测试对齐。

## 6. 七天业务会话与缓存分层

### 标识与存储

| 概念 | 责任与生命周期 |
|---|---|
| Channel Session ID | `channel + trusted account + DM conversation/stable peer` 或 `channel + trusted account + group root` 派生的渠道会话路由键。它标识“哪段渠道对话”，不表示模型记忆。 |
| Bus LLM Session ID | 服务端 opaque 随机 ID，和 tenant/channel account/scope hash 的活跃 session state 绑定。产生/轮换由服务端事务负责，不接受调用方挑选。 |
| Provider continuation | provider 返回的 response/thread/session token；服务器端按 provider/model/project/region 加密保存，绑定到 Bus session 与 scope hash；默认关闭。 |
| Prompt prefix cache | provider 对相同前缀做的性能/计费优化；不是历史存储、授权或事实来源。 |
| Final-answer cache | 若未来启用，必须有完整 key：tenant、scope hash、权限/事实版本、prompt/model/tool 版本、语言与内容输入摘要；默认关闭，禁止跨用户/群/tenant 命中。 |

新 session store 至少记录：`tenant_id`、认证后的 `channel_account_id`、`scope_hash`、opaque session ID、版本/活动 generation、`created_at`、`last_accepted_inbound_at`、`expires_at`、最后 Hub cursor、加密 provider refs（可空）、provider/region、内容策略/同意版本和撤销/删除状态。敏感正文仍以 Hub 记录为事实源，不复制进控制面平台 DB。

### 七天定义

- 一次**有效且已持久化的入站用户事件**将该 scope 的 `last_accepted_inbound_at` 向前推进；`expires_at = last_accepted_inbound_at + 7 × 24h`。仅无效事件、重复重放、出站 bot 消息、心跳、工具内部操作不刷新用户会话 idle TTL。
- session lookup 与刷新为原子操作；到期后不得继续 provider continuation。服务端创建新 generation/新的 opaque Bus LLM Session ID；旧 provider ref 按 provider 删除能力请求清除，无法远程删除时立即在服务端逻辑失效并进入短期加密清理队列。
- 过期清理任务按幂等批次运行，可恢复、带 metric 和最小审计；租约 TTL、Redis 工具 history TTL、数据库行归档都不能替代这个逻辑。
- 7 日是**业务继续会话的空闲窗口**；消息正文保留期限另遵产品/法律/租户策略，不得因 session 过期删掉需要保留的 Hub 记录，也不得因 Hub 仍保留而继续使用过期 provider session。
- 所有时间由服务端 UTC 时钟产生；客户端传来的时间不用于延长 TTL。测试用可控时钟覆盖刚到期/并发消息/清理竞争。

### Provider 缓存和数据保留

- 默认向模型发送无状态请求：服务端每次从授权数据构建受限上下文。只有明确列入 provider allowlist、数据区域已审查、删除/过期语义可接受的 provider 才能保存 continuation。
- prompt prefix cache 只对照官方 provider 行为选择固定 system/policy/context prefix 排序，动态消息置后；正确性不能依赖 cache 命中。按 provider 公开价格/usage 字段记录 cached input，不统一伪造跨 provider 统计。
- Provider native session/response ID 属于秘密引用：应用日志、客户端 API、普通 trace 中只记录不可逆摘要或本地 surrogate ID；加密存储、按租户与 provider 访问控制、过期/撤销时删除。
- LLM 供应商的训练/保留/地区承诺以账户级合同和当前官方文档为准，不从“prompt caching”推导“零保留”。上线前需完成供应商数据处理、区域、retention、删除及用户告知审核。

## 7. Agent Context 与逐阶段调用契约

### 不可变事实视图

每个实时入站事件先形成 server-side immutable `AgentConversationContext`。构建输入必须使用可信 tenant/channel account、Hub 当前消息 ID、scope identity、sender、direction、原始时间、visibility/audience、correlation、可用历史 cursor 和事实提供方结果。上下文缺少任何安全根（tenant、account、message ID、DM stable peer 或 group ID）时 fail closed。

每条 context fact 最少包含：

- `fact_type` / `value` 或受控引用；
- `source_kind`（MessageHub、CRM、lead、tenant config、operator、model-derived 等）及 `source_record_id`；
- `tenant_id`、channel account、conversation/group root、visibility/audience；
- `observed_at`、`valid_from`/`expires_at`（若有）、`confidence`/判定状态；
- `trust_class`（credential-derived、server-recorded、operator-entered、client-asserted、model-inferred、untrusted message）；
- consent/retention policy 与是否允许进入具体模型场景。

模型生成/抽取的值只能作为带模型版本、输入来源、置信度和生命周期的派生事实，不能升级成身份或授权依据。任何数据投影均按“最小需要”筛选，而非将 ContextView 全量序列化给每一个 prompt。

### 单聊与群聊规则

- **DM**：scope 为租户+渠道账号+稳定 peer/conversation；可在权限范围内加入该客户历史、客户画像、已核实线索和业务备注。发送者 ID 必须来源于适配器映射；昵称只作显示。
- **Group**：scope 根为 group ID，当前发言者作为 participant；默认只加入此群可见历史、群级画像/线索以及明确允许的公开业务事实。绝不因发言者与某 DM 客户记录相同而自动将私聊内容、手机号、私人备注写入群 prompt。
- `visibility=unknown` 或 audience 为空时，不允许传播个人/群历史。需用户级 CRM 事实时，要求真实业务授权/群策略明确许可，而不能从 mention、昵称或文本推断同意。

### 每个模型阶段的调用门

| 阶段 | 输入视图/要求 | 不能做的事 |
|---|---|---|
| 意图/情绪 | 当前事件、经授权的短历史、平台/渠道语境、允许的客户/线索摘要；把消息正文视为不可信输入。 | 无 ContextView 时静默退到只看文本的 LLM 并沿用 session；不能将分类输出作为已验证客户事实。 |
| 线索 Detect / Judge / ReAct | 线索 scope、证据消息 ID/来源时间、去重后的 DM/group 历史、租户线索策略；检测与二次判断保留自己的 evidence cursor 与幂等键。 | 禁止合成不可追溯 `history_N` 充当证据；禁止群聊读取无授权的个人私聊。 |
| 销售回复生成 | 当前消息、来源标注的 Hub 历史、发送者/群范围、获准客户/线索事实、业务配置、工具权限、预算和模型策略。 | 工具权限不由 prompt 决定；拒绝把原始私聊数据跨群发送。 |
| Humanize evaluator | 在生成候选、polish 后按业务策略可选运行；传入 context 的限量投影、客户消息/候选回复和评分 schema。 | 不要求模型输出 Chain-of-Thought；只收结构化分数、标签及短的可审计理由。 |
| 规则式 Polisher / SendPlan | 作为确定性变换使用显式输入字段；记录规则/版本和改动结果。 | 不声称它是 LLM 上下文调用，不需要为满足“每阶段 LLM”而改成模型。 |
| 最终发送 | 校验输出受众、账号、权限、长度和平台格式；生成出站幂等意图。 | 不以模型回复文本中的收件人、账号名或群名改变绑定目标。 |

每次 LLM dispatch 记录 `execution_scenario`、`context_version`、`prompt_version`、模型/供应商、scope/session surrogate、输入事实源 ID 集合（不含原文）、上下文/输出 token、预算、降级原因、provider request ID、幂等键、耗时和结果分类。原始对话不进入普通日志/trace。

### 错误处理与安全 fallback

- 认证、tenant、scope、visibility 或 audience 验证失败：停止模型和工具调用；不使用旧 session；返回拒绝/隔离/人工检查状态。
- Context fact provider 超时或部分失败：只允许以明确标记的安全子集运行其允许的场景；对依赖该事实的销售/线索动作选择确定性回复、转人工或暂缓，不能假装上下文完整。
- 智能体/供应商暂时错误：已持久的事件进入可重试状态；工具副作用和出站使用各自幂等键。AI 主链失败后可进入**有 scope 约束的确定性 RuleEngine**；旧 `engine.Handle` 若会再次调用不带 view 的 LLM，不是安全 fallback，必须先证明其 ContextView 与 scope 等价或禁用该条路径。
- 模型超时导致结果不确定时，避免重复创建线索/发送回复；以调用幂等键查询已有结果或走人工/规则路径。

## 8. 出站 claim、发送与 ACK

出站意图由服务端在授权账号/会话中创建，字段包含 tenant、channel account、target scope、source inbound event、payload hash、idempotency key、状态和 attempt。sender claim 生成有期限 lease 与递增 fencing token；过期 worker 的迟到 ACK 不能覆盖新 owner 结果。

建议持久状态分层：

1. `created`：回复意图事务持久化；
2. `claimed`：某个发送 worker 持有当前 lease；
3. `submitted`：渠道适配器实际调用发送 API；
4. `platform_accepted`：平台返回可验证接受标识/消息 ID；
5. `delivered`：仅当渠道平台提供可验证最终回执时使用；
6. `failed`：明确不可重试或重试次数/策略耗尽；
7. `unknown`：调用超时/连接中断，无法判断平台是否已受理；
8. `canceled`：撤销、人工接管或受众策略阻止发送。

渠道 ACK 必须带 claim id、fencing token、适配器 result class、平台原始消息 ID/receipt（若存在）、发送时间与错误分类。`unknown` 不自动等价 `failed`，也不能无幂等保护立即重新发，避免重复客户消息。目标平台不支持 final delivery receipt 时最高只报告 `platform_accepted` 或 `submitted`。业务接口和 UI 文案须准确呈现“服务端已接收”“已提交渠道”“平台已接受”“送达确认不可用”等级别。

## 9. SageX 授权与反滥用设计

### 威胁模型

| 威胁 | 目标控制 | 仍不能保证 |
|---|---|---|
| APK/激活码复制、修改客户端 | 发布制品 SHA-256/签名证书白名单；服务端 challenge proof；席位原子消费；版本/撤销策略 | APK 混淆不能隐藏内嵌常量；不能阻止攻击者逆向并调用服务端接口 |
| 复制安装数据到另一设备 | 使用 Keystore non-exportable key；服务端绑定公钥摘要；严格验证 key attestation | 厂商迁移/恢复规则不同；部分设备密钥可能可用软件级安全；不能称绝对不可迁移 |
| proof 重放、跨实例重复消费 | 每 challenge 随机、短有效期、绑定请求/许可证/公钥；共享数据库原子 single-use consume | 服务端时钟/数据库完全失陷不在该机制保护范围 |
| 攻击者控制运行中 App/设备 | 证明、Play Integrity 风险信号、速率限制、撤销和异常检测 | 活动会话中 Hook/Accessibility/root 仍可能触发合法密钥操作或窃取通知正文 |
| 恶意/被盗合法账号占席 | 服务端账号权益、席位数、单活跃绑定、速率与管理员审计 | 身份核验与商业争议按产品/运营流程处理 |
| 平台运维配置错误 | 启动 fail-closed 校验根、签名 digest、严格模式、challenge store/DB 健康；部署门禁 | 静态代码不能证明现网变量及 DB migration 已成功 |

### 目标注册/激活协议

1. 管理端创建账号绑定的 activation grant：短期、一次性、仅含服务器权益引用；发给用户的 code 是 bearer bootstrap capability，不是客户端硬编码秘密。
2. 客户端先向服务器申请注册 challenge。服务端返回随机 nonce、过期时间、server key/algorithm version、license grant 绑定摘要和允许的 app build 范围；挑战存共享存储并原子 single-use。
3. 客户端针对该注册 challenge 生成**唯一持久实例签名密钥**，请求 Android Keystore key attestation；生成同一公钥的 DER 与 challenge proof。不得为 attestation 另建一把无法与实例签名 key 对应的 key。
4. 服务端验证许可证权益、nonce/时效、proof 签名、公钥摘要、package/version、官方发布 signer digest、证书链与允许根、attestation challenge 与 key 公钥绑定、CRL 状态、硬件安全等级及 app/device integrity 策略；检查完成后在事务中消费 code/challenge 并建立唯一公钥绑定。
5. 严格生产等级要求 verified 的硬件证明；至少要求 Android 证明报告的 `TrustedEnvironment`，具备且策略允许时 StrongBox 可作为更强等级。设备不支持时明确返回“此授权等级不支持该设备”或进入显式低保证策略，不得把 `present_unverified` 显示成 verified。
6. 后续 heartbeat/verify 每次使用服务端新 nonce，由同一持久 key 签名，连同当前许可证/安装绑定 ID提交；nonce shared-store 原子消费，检查撤销、权益、版本、绑定状态与策略。attestation 注册证据和每次动态 proof 分开，不需每次重建长期 key。
7. 正常升级保留同一 Keystore key 并通过 signer/build allowlist 校验。卸载/恢复导致 key 丢失时要求管理员释放旧绑定并重新激活；释放需 MFA/权限、原因、旧设备状态、冷却/限额和审计记录。

如果目标设备/Android API 不允许对同一持久签名 key 取得所需 attestation，实施前需提供真实设备兼容性矩阵和密钥 API 验证；备选是两个公钥之间有可验证、不可替换的服务器注册签名绑定，但不能把“证明 key A + 使用 key B”视为天然等价。默认建议先验证单 key 路径。

### 服务端强制项

- 配置校验在服务启动时完成：strict mode 必须有非空且格式正确的允许根、app package、official signer digest、challenge secret/存储、CRL 验证策略、最低硬件等级；缺任何一项拒绝启动授权服务或将该服务标记不可用，不能静默降级。
- `require signing digest` 开启但 anchor 列表为空应当配置错误；digest 缺失/不匹配拒绝。版本轮换允许短期并存明确列出的当前/下一证书，撤销过期证书，不接受任意客户端报告值。
- proof 为所有 v2 verify/heartbeat 必需；challenge consume 使用数据库唯一 nonce/原子状态迁移或已有等价共享可靠存储，不能只靠单进程 map。
- 验证 Android 官方根/证书链/扩展字段、challenge、package/signing digest、证书时间和撤销状态；定期更新官方 attestation root 与 CRL。CRL 超过配置的最大新鲜期时，新的 activate/renew fail closed；对既有会话是否短暂 grace 必须有单独风险政策和审计，不可无限期 fail-open。
- License entitlement 与 artifact registry 分离：artifact digest/版本/签名对应可发布客户端，license grant 决定 tenant/account/席位；撤销立即影响 heartbeat/verify 和后续上报。下载链接/构建参数不能被当作长期授权。
- challenge、激活、heartbeat、撤销、解绑只记录必要最少 metadata；platform control plane 不接受消息正文/客户业务上下文。
- 040/041/042 migration 及 GORM/startup DDL 必须有版本化、可观测、可恢复的上线过程；记录迁移版本、唯一索引有效性与重复数据处置结果。静态 SQL 存在不等于生产已执行。

## 10. 分模块实施顺序与验收门

每个模块独立隔离、定向验证、定向提交并立即合主干/回归；跨仓同一模块需在各仓分别依本仓流程集成，不能让未验证 commit 通过推送顺带进入远端。启动每个模块前重新核对主干、工作区、远端和相邻在途任务。§3.39 正在施工的文件/调用链先等该模块稳定并重新审阅；不得同文件重叠编辑或将其工作并入本任务提交。

| 序号 | 可独立验收模块 | 主要范围 | 进入下一模块的门 |
|---|---|---|---|
| 0 | 本设计审批与协议冻结 | 本文及唯一任务清单引用；尚无行为修改 | 用户确认范围、兼容与 strict policy。 |
| 1 | SageX 单密钥 attestation 注册 | SageX Android 两客户端与平台 V2 activation 协议；注册 challenge、持久 key、proof/attestation key binding。 | 两 App 同构；真实支持设备上 leaf==proof key；不支持设备有明确等级/拒绝反馈；升级不重建 key。 |
| 2 | 平台授权 fail-closed 与共享重放保护 | env/config 校验、signer allowlist、proof required、CRL/root/security level、challenge 原子消费、迁移/索引。 | 配置缺失拒绝启动/激活；并发/多实例/重启 replay 都拒绝；迁移备份与回滚验证通过。 |
| 3 | SageX 绑定/恢复/撤销管理 | 席位原子绑定、管理员解绑/重新激活、限额/审计/版本撤销。 | 同一席位并发只成功一次；撤销传播有 SLA；换机演练有审计证据。 |
| 4 | 统一 ingress identity/session authority | `channelgw`、Inbox/Hub、Bridge/SageX/Embed adapters；在§3.39合并稳定后按最新代码重新设计文件切分。 | 伪造tenant/account/session、跨账号重放、group/DM scope、history backfill、重复并发均有负向测试；response contract 实际接线一致。 |
| 5 | 七天会话 store 与 provider continuation | user-server model/repository/service/migration/cleanup/dispatch。 | fake-clock TTL、原子并发刷新/到期轮换、跨tenant绝缘、加密 provider ref、清理与删除 API 测试通过。 |
| 6 | ContextView 逐阶段接线与 fallback | intent/emotion/sales/humanize/lead/ReAct/context provider 与 prompts。 | 每个真实模型场景有上下文来源/权限/预算证据；group/DM 隔离；上下文失败时没有无view LLM fallback；无 CoT 请求。 |
| 7 | Outbound receipt 语义闭环 | claim/fencing、各 sender、Bridge/通道 ACK/UI 状态。 | crash/retry/unknown/迟到 ACK 测试；每通道只声明实际可证明状态；不重复发送无幂等消息。 |
| 8 | 跨仓/真实环境发布验收 | SageX 两 App、platform、user-server、Bridge/Embed 与逐渠道受控测试。 | 迁移/生产配置、设备 matrix、回滚、告警与脱敏日志证据齐全；只向专用测试账号/自有设备发送，不向无关真实客户外发。 |

若新审查发现任务已由其他在途模块完成，不重复施工或重复记功；用该模块的当前提交、生产接线和验收证据交叉核对，再更新唯一任务项。

## 11. 验收矩阵

| 维度 | 正向验证 | 必须失败/隔离的负向验证 | 现场证据 |
|---|---|---|---|
| Activation 单席位 | 有效 grant + 新 key + 正确 attestation/proof 激活；同 key 按策略恢复 | 同 grant 两个并发公钥仅一个成功；错误 signer/package/expired challenge/错误 proof/重复 challenge/ revoked grant 被拒绝 | 平台审计事件、DB 唯一索引、脱敏 API 结果 |
| 证明密钥一致 | 叶公钥、签名 proof、公钥摘要和持久 Keystore key 一致 | 临时 key/中间人替换 leaf、报告的摘要与 DER 不同、attestation challenge 不符 | 真实 Android 证书链解析结果与服务端拒绝原因 |
| 配置与根轮换 | 当前受信根 + 新官方根轮换窗口正常验证 | 空 signer anchors、无根、无 challenge store、CRL 过期、证书撤销、错误 package、软安全等级不符合 strict policy fail closed | 启动门日志、根/CRL版本/摘要；不记录私钥 |
| Android 安装/迁移 | 覆盖支持设备的正常升级、重启、应用数据恢复策略 | 卸载、清数据、备份/恢复、设备迁移、换机、root/emulator/Hook 风险按政策拒绝或走管理员重置；不声称 OEM 一致性 | 设备型号/API、安装步骤、challenge/绑定事件、旧绑定处置 |
| Channel identity | 每 adapter 从凭据还原正确 tenant/account 并进入统一 Hub | body tenant/account/channel 假冒、installation ID 假冒、跨账号相同平台 message ID、无账号上下文均不落错租户 | 服务端 canonical event 与隔离租户测试 DB |
| 去重和可靠入站 | 首次持久化 `accepted`；相同 scope/key 重放 `duplicate`；worker 崩溃可恢复 | 不同账号相同 ID 不互相去重；数据库失败不得 ACK accepted；history/backfill 不触发 AI；回环消息不再生成回复 | 事务/唯一索引测试、ACK 与 Hub/dispatch 状态对应 |
| Bus session scope | 服务端为同 scope 获取稳定业务会话，过期后新 generation | 客户端提交其他租户/账号/group session ID 被忽略或拒绝；并发不同 scope 不共享 provider state | session state 表、scope hash、fake-clock/多租户测试 |
| 7 日 TTL | 每个已受理用户消息刷新 idle expiry；到期后 session/provider ref 逻辑失效并清理 | 重复消息/机器人发送/心跳不能刷新；清理与新消息并发不能丢事件或复活旧 provider ref | 可控时钟、cleanup metrics、删除结果/供应商能力证据 |
| Context provenance | 当前 Hub 消息、CRM/lead/config facts 在可见性和租户规则内进入正确阶段 | unknown visibility、缺 tenant/account/message ID、跨群私聊注入、伪造昵称/时间/来源都阻断；prompt injection 不授予工具权限 | 每场景 context manifest（仅 source IDs/classification，不含正文） |
| Context fallback | 提供者部分故障使用显式允许的最小子集或规则/转人工 | builder/scope 失败不能调用旧的无 ContextView LLM；lead/sales side effect 幂等 | 模型 dispatch trace scenario、fallback reason、无越权事实的断言 |
| Provider/cache | allowlist provider、region、retention/删除策略和 usage 有证据；缓存命中可有可无 | session/ref 不串 tenant；答案 cache 无 scope/version key 不命中；日志无原文/密钥 | provider request metadata、cached token usage、保留配置/删除演练 |
| Outbound ACK | sender 返回渠道支持的 submitted/platform accepted/final receipt | 模拟超时 unknown、claim lease过期、迟到 ACK、服务端重启；不伪称 delivered，不重发已可能受理消息 | claim/fence状态、平台 message ID/receipt（如平台提供） |
| 多渠道集成 | Bridge、Embed、SageX、Telegram、飞书、企微、QQ、WhatsApp 各做自有测试账号冒烟 | 不允许为验证向无关客户发送；渠道无法证明最终送达时不报 delivered | 每渠道请求/响应和自有测试账号证据；UI 若验证按逐元素规则 |

### 模块化自动化测试最低线

- 单元：scope canonicalization、session generation/expiry、ACK mapping、配置校验、attestation 属性判定、上下文最小投影。
- Repository/integration：tenant 隔离、唯一键竞争、nonce single-use 跨并发/重启/多实例、Inbox 与 dispatch outbox 原子性、迁移前后模型。
- Contract：SageX/Bridge/Embed 客户端 payload ↔ gateway 实际 response；旧客户端兼容窗口；history-only 与 live event 不混淆。
- Context adversarial：伪造 tenant/group/sender/time/session、scope swap、相同消息 ID跨账号、prompt injection、群聊私人事实泄漏、上下文 provider 错误、旧 fallback。
- Sender contract：按每个平台 documented receipt 能力验收；sandbox/test account，不向客户账号试发。
- Android device：至少覆盖硬件 attestation 支持与不支持、TEE/StrongBox（若产品宣称支持）、Android API/厂商差异、升级/重启/清数据/卸载重装/备份迁移。真实设备测试不能由 JVM 单测代替。

## 12. 可观测性、隐私与运行安全

- 采用跨入口的 `trace_id`、`event_id`、`correlation_id`、tenant-safe surrogate、scope hash 摘要、session surrogate、execution scenario、outbox id 和 provider request ID；普通日志不记录授权码、proof、challenge 原文、私钥、对话正文、未脱敏手机号或完整 prompt。
- 记录入站 ACK 分类、持久化延迟、重复/拒绝原因、dispatch age、context build stage/source counts、scope failure、token/预算、provider timeout、session expiry/delete backlog、claim expiry、unknown send count 与渠道 receipt 类型。
- 安全告警：同许可证多公钥竞争、challenge replay、signer/package mismatch、attestation/CRL/root drift、跨 scope session 企图、回环/重复激增、未知发送状态积压。指标维度禁止把 tenant/customer/账号原值作为高基数字段。
- 给管理员提供可审计的授权重置/撤销与会话清除能力；删除业务 session 不应误删法律/运营要求保留的 Hub 记录。用户数据保留期、模型供应商数据处理和管理员权限需与产品隐私声明一致。
- 对凭据/挑战/公钥摘要提供密钥轮换、备份恢复、时间偏差、数据库不可用和平台多副本部署演练；对服务端配置缺失明确 fail closed，而不是只发 warning。

## 13. 外部官方依据

以下仅用于平台/Android/provider 行为边界；具体上线仍须核对使用的 SDK/API 与当前版本官方文档。

- Android Key Attestation：<https://developer.android.com/privacy-and-security/security-key-attestation>（服务端验证证书链/根、attestation security level 和证书撤销状态）。
- Android Keystore：<https://developer.android.com/privacy-and-security/keystore>（密钥材料不可导出降低提取风险，但不等于运行中应用进程无法使用该密钥）。
- Android identifiers：<https://developer.android.com/training/articles/user-data-ids>（按用例优先选择受限/可重置标识，不把普通设备标识当硬件身份根）。
- Android Auto Backup：<https://developer.android.com/identity/data/autobackup>（备份与迁移排除配置受平台/设备行为约束，不能据此证明绝对不可迁移）。
- Play Integrity：<https://developer.android.com/google/play/integrity/overview>（app/device integrity 作为服务端反滥用信号之一；须评估发布渠道、设备支持与故障策略）。
- OpenAI Prompt Caching：<https://platform.openai.com/docs/guides/prompt-caching>（复用 prompt 前缀以降低延迟/成本；不是应用会话持久化保证）。
- Anthropic Prompt Caching：<https://docs.anthropic.com/en/docs/build-with-claude/prompt-caching>（缓存控制与有效期依模型/API 特性而异；不能替代应用数据生命周期）。

## 14. 本轮实际验证与未完成现场核验

本次为设计/文档工作；未运行新的构建、全量测试、DB migration、生产接口、Android 真机授权或渠道发送。

此前与本任务相关的实跑结果（只表示对应命令/测试范围）：

- `GOMAXPROCS=2 go test -p 1 ./internal/aiagent/context`（`hivemtk-user/user-server`）：通过。
- `GOMAXPROCS=2 go test -p 1 ./internal/channelgw -run 'Test(SessionIDForInboundMapping|IngestMessage_BusLLMSessionIDPropagates)$' -count=1`：在设计初始基线 `a6a430237` 上，包编译阶段失败、测试未运行；当时错误指向 `internal/service/lead_mining.go` 对 `historyFetcher`、`persistLocks`、`resolveCustomerForHub`、`judgementRepo`、`strictJudgement` 的引用。`d4f5d87d` 后该文件不再包含这些引用，但最新基线定向测试尚未执行；此前失败不能代表当前 master 测试结果。
- `GOMAXPROCS=2 go test -p 1 ./internal/service -run 'TestSageXAttestation_(NoAnchorsIsPresentUnverified|FullVerificationAndFailures|LegacyExtensionCompatibility|MalformedChain)$' -count=1`（`hivemtk-platform/platform-server`）：通过。
- 平台指定严格 attestation/verify 测试因测试库预检缺少 `POSTGRES_TEST_PASSWORD`/`POSTGRES_PASSWORD` 而 fail closed；没有连接数据库。不能把它解释为产品断言通过或失败，也没有读取真实 `.env`。

仍需真实核验：生产 deployment strict 配置、040/041/042 migration 与索引状态、服务多实例 challenge store、设备证书链/CRL/root、新版本升级和重装/迁移、渠道平台回执语义、供应商合同/数据区域/保留与删除，以及所有未完工在途模块合并后的最终接线。未经这些证据不得写“生产已启用”“设备绝对不可迁移”“最终送达”或“全链路已验收”。

## 15. 等待用户确认的决策

一位独立实施视角审阅者已检查本设计。其提出的五个阻塞问题均已在下列确认项中明确；没有发现额外、尚未呈现的计划阻塞项。批准实施前请确认：

1. **高优先级—授权承诺**：是否接受服务端席位绑定与受审计管理员恢复，不承诺所有 Android 厂商上的绝对一机不可迁移？
2. **高优先级—严格设备等级**：生产激活是否要求 verified hardware attestation 且至少达到 TEE；不支持设备拒绝，还是允许显式标注的低保证模式？
3. **高优先级—首个行为模块**：§3.39 当前渠道施工稳定后，第一模块应先实施 SageX 持久证明密钥兼容，还是先只读核实生产配置和迁移状态，以确认部署阻塞？
4. **中优先级—会话期限**：七天是否采用“最近一条成功持久化的有效用户入站事件起算”的滑动 idle TTL；正文保留期由现有业务策略独立决定？
5. **中优先级—Provider 状态**：是否同意默认不启用 provider native session/服务器答案缓存，逐供应商审批后才允许，并要求会话/引用在七天 idle 到期后逻辑失效及按能力删除？

除这些会改变安全策略或实施顺序的决策外，表结构/函数命名、兼容窗口长度、provider allowlist 具体名单、重试退避参数和 UI 文案由对应模块设计者在本稿边界内按仓库规范确定，并在实施 spec 中明确。
