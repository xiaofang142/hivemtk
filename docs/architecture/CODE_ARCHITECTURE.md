# HiveMtk 用户端代码架构

> 观察点：2026-12-02 本地工作树。本文按仓库当前源码、路由装配和能力登记整理，不代表线上部署状态或测试结论。渠道实现和开关可能进一步限制某项能力；遇到差异时以链接源码为准。

## 1. 产品边界与运行组件

```mermaid
flowchart LR
    Visitor[访客浏览器] -->|嵌入 SDK / iframe| Embed[客服 Widget 与聊天窗]
    Staff[客服与运营人员] -->|SPA| Admin[管理端 user-web]
    WebPages[网页私信渠道] --> Bridge[Chrome MV3 扩展]
    Callbacks[官方 Webhook 回调] --> API
    SageX[SageX Android] -->|统一 gateway；旧 upload 已移除| API
    Companion[桌面伴生<br/>私有工程，按需接入] -.->|服务端预留通道| API

    subgraph Product[用户端产品仓]
        Admin -->|HTTP API| API[user-server Go / Gin]
        Embed -->|公开聊天 API| API
        API --> ServerModules[渠道接入 · 消息收件箱<br/>CRM · 智能体 · 知识库<br/>触达 · 营销 · 运营治理]
        ServerModules --> DB[(PostgreSQL / GORM)]
        ServerModules --> Cache[(Redis 与进程内状态<br/>按子系统装配)]
        ServerModules --> Inference[配置的 LLM / Embedding / Rerank 服务]
        BrowserCore[packages/browser-core] -.-> Bridge
        HTTPcore[packages/http-core] -.-> Admin
        Website[website 官网与文档]:::external
    end

    Bridge -->|HTTP channelbus| API
    PlatformControl[平台控制面<br/>独立服务，可选集成] -.-> API
    classDef external fill:#f5f5f5,stroke:#999,color:#333;
```

产品仓包含 Go API、Vue 管理 SPA、聊天嵌入 SDK、共享 JS 包、官网与数据库迁移。Chrome 扩展源码位于相邻独立私有仓 `../hivemtk-bridge/`；下文扩展导航链接指向本仓的协议和开发说明，代码路径按产品仓根目录定位。平台控制面和推理服务属于外部依赖；本图不指定部署主机、可用性或线上连通状态。模型服务提供推理能力；决策编排、能力校验、工具路由和工具执行由应用代码负责，不能把模型本身等同于工具执行器。

## 2. 代码分层与依赖方向

```mermaid
flowchart TB
    subgraph Clients[客户端]
        SPA[user-web 管理 SPA]
        EXT[Chrome MV3 Bridge<br/>content scripts · service worker · popup]
        SDK[embed-sdk<br/>浮标 · iframe · consent]
        SITE[website 官网与文档]
    end
    subgraph Server[user-server]
        Entry[cmd/api 启动与依赖装配]
        R[Router<br/>路由注册 / 中间件 / 组装]
        C[Controller<br/>HTTP 入参、鉴权结果、响应]
        S[Service<br/>业务规则、编排、事务边界]
        Repo[Repository<br/>GORM / SQL 读写]
        M[Model 与 DTO<br/>持久化实体 / 传输契约]
        AI[AI Runtime 与能力组件<br/>上下文 · Planner · Guard · Publisher]
        App[internal/app<br/>进程级能力和运行时装配]
    end
    DB[(PostgreSQL)]
    Redis[(Redis / 缓存)]
    LLM[LLM 与向量推理服务]
    Migrations[migrations SQL]

    SPA --> R
    EXT --> R
    SDK --> R
    Entry --> R
    R --> C --> S --> Repo --> DB
    Repo -.uses.-> M
    App -.注入依赖.-> R
    App -.装配.-> AI
    S --> AI
    S -.按能力使用.-> Redis
    AI --> LLM
    Migrations -.schema 变更.-> DB
```

后端业务主干遵循 **Router → Controller → Service → Repository → Model/DTO**；`internal/app` 承担跨服务初始化和运行时装配，AI runtime、事件、缓存、租户、观测等是被业务层组合的横向能力，不是新的线性层。Vue SPA 通过懒加载路由模块组合页面，再由 `src/api/` 调服务端；扩展由渠道适配器与 `core/` 共享队列、传输和投递能力；SDK 只负责宿主页内的浮标、iframe、安全消息与同意交互。

## 3. 消息入站、归一化与处理

```mermaid
flowchart LR
    WebPages[网页私信渠道] -->|扩展 content adapter| Uplink[扩展 Uplink<br/>短窗口合批 · 本地持久队列]
    Uplink -->|POST /api/channelbus/gateway<br/>action=report| Gateway
    SageX[SageX 通知 / Android] -->|POST 同一 gateway<br/>action=report| Gateway
    Desktop[personal_wx 伴生客户端<br/>如外部客户端部署] -.->|同一 gateway；客户端未交付| Gateway
    Callback[Webhook 渠道回调] -->|POST /api/webhook/:channel[/account_id]| Webhook[Webhook Service<br/>收取 · durable event · 异步适配]
    Visitor[WebEmbed 访客] -->|POST /api/chat/public/sessions/:id/messages| Chat[VisitorChatService<br/>session_messages 会话面]

    Gateway[HTTP channelbus gateway<br/>识别码 · 租户/账号绑定<br/>协议校验 · 批次/逐条 ACK]
    Gateway --> Convert[channelgw.IngestMessage<br/>规范化为 MessageEvent]
    Convert --> Ingress[InboxIngressService<br/>路由 · 幂等 · 回环/人工锁/内容闸门]
    Webhook --> Adapter[渠道解析 / dispatch<br/>按渠道适配与触发策略]
    Adapter -->|接入统一入口的渠道事件| Ingress
    Adapter -->|专用适配路径| Hub
    Chat -->|访客消息同步与线索发现| Ingress

    Ingress --> Hub[(message_hub<br/>全渠道消息权威记录)]
    Ingress --> Inbox[(inbox_conversations<br/>收件箱会话视图)]
    Chat --> Session[(customer_sessions<br/>session_messages)]
    Chat --> VisitorAI[访客聊天编排器<br/>独立于 ingress 的 AI 触发]
    VisitorAI --> AI
    Ingress --> Gates{是否满足处理条件}
    Gates -->|可触发且渠道未自管| Orchestrator[SmartCSOrchestrator / SalesEngine]
    Gates -->|系统、历史、重复、人工锁定等| PersistOnly[持久化或跳过 AI]
    Orchestrator --> AI[AI Runtime · RAG · 智能体策略]
    Ingress --> Mining[线索发现 / 异步 worker]
    Ingress --> AgentPush[坐席实时消息通知]
```

### 入站入口和边界

| 来源 | 当前入口与语义 | 源码证据 |
|---|---|---|
| Bridge 网页扩展 | `POST /api/channelbus/gateway`；`action=report` 上报、`ack` 确认、`heartbeat` 心跳；识别码由 `BridgeIngressGuard` 校验并解析租户/账号。 | [路由和装配](../../user-server/internal/router/router.go) · [识别码守卫](../../user-server/internal/middleware/bridge_ingress_guard.go) · [gateway 处理](../../user-server/internal/bridge/handler_http.go) |
| HTTP Bridge 三通道 | A 上报：`POST /api/channelbus/gateway`；B 状态确认：`POST /api/channelbus/outbox/ack`（也可由 gateway 的 `action=ack` 复用）；C 下发：`GET /api/channelbus/outbox`。出站另有 `POST /api/channelbus/outbox/commit` 提交许可，不是第四种消息方向。 | [Bridge 三通道契约](MESSAGE_BUS.md#22-bridge-扩展) · [服务端路由](../../user-server/internal/router/router.go)；扩展配置为 `../hivemtk-bridge/src/core/constants.js` |
| SageX | 消息使用与 Bridge 相同的 gateway 信封和识别码鉴权；原 `/integrations/sagex/upload` 上报端点不再注册。`/api/sagex/installations` 是登录后管理员的安装绑定管理 CRUD，不是消息上传入口。 | [gateway 协议分支](../../user-server/internal/bridge/handler_http.go) · [安装管理路由](../../user-server/internal/controller/sagex_upload.go) · [统一上报守卫](../../user-server/internal/router/ingress_unification_test.go) |
| 官方回调 / Webhook | `POST /api/webhook/:channel` 或 `POST /api/webhook/:channel/:account_id`；控制器先绑定识别码，service 持久化事件并异步交给渠道 adapter。不同 adapter 有的调用统一 ingress，有的走专用落库与 AI 触发路径；挑战应答、专用回调也可能不经过通用队列。 | [Webhook 路由与控制器](../../user-server/internal/controller/webhook.go) · [Webhook service](../../user-server/internal/service/webhook.go) · [渠道适配器](../../user-server/internal/service/webhook_channel_im_platforms.go) |
| WebEmbed | 访客 API 在 `/api/chat/public/*`；访客身份、会话 token 与渠道识别码独立校验。消息先保存到 `customer_sessions` / `session_messages`，再报告到统一 ingress 用于消息/收件箱同步与线索发现；访客服务自己调用会话编排器触发回复，避免 ingress 重复触发 AI。聊天窗通过 HTTP 增量拉取消息，不等同 Bridge outbox。 | [公开聊天路由与 ingress 接线](../../user-server/internal/router/chat_routes.go) · [访客 API 封装](../../user-web/src/api/chatPublic.js) · [访客服务](../../user-server/internal/service/chat_visitor.go) |
| personal_wx 桌面伴生 | 服务端能力登记允许 `personal_wx` 通过 bridge 形态接入，因此协议入口是统一 channelbus gateway；能力登记明确写明伴生客户端属于外部工程且当前未交付。本仓没有独立 desktop upload/ACK API，也不能据此声称桌面端可用。 | [渠道能力登记](../../user-server/internal/capregistry/channels.go) · [gateway 路由](../../user-server/internal/router/router.go) |

统一 gateway 使用 `schema_version=hivemtk.channel.v1`，逐条回执为 `accepted / duplicate / retry / rejected`；缺失 `event_id` 时服务端按消息身份补稳定幂等键。超批次输入会返回截断数量及可补报 ID。历史回填与 `internal_only` 仅留存，不作为新消息触发 AI。上述细节见 [gateway 请求与回执](../../user-server/internal/bridge/handler_http.go) 和 [统一协议](../../user-server/internal/pkg/channelbus/protocol.go)。

入站不是“每条消息都调用模型”：Bridge gateway 的新消息进入统一 ingress，随后可能受路由丢弃、重复/回环、人工接管、系统消息、非文本、历史时序和渠道自管 AI 等分支影响；Webhook 则由渠道 adapter 选择统一 ingress 或专用路径；WebEmbed 明确由访客服务触发回复。消息主记录写 `message_hub`，有会话时同步 `inbox_conversations`；访客会话另存 `customer_sessions` / `session_messages`；SageX installation 绑定不是消息存储。 | [入站业务分支](../../user-server/internal/service/inbox_ingress.go) · [消息持久化与同步](../../user-server/internal/service/inbox_ingress_persist.go) · [message_hub 模型](../../user-server/internal/model/ai_sales_champion.go) |

## 4. Bridge 下行、提交许可与 ACK 状态

```mermaid
sequenceDiagram
    participant AI as AI / 人工回复服务
    participant DB as message_hub（PostgreSQL）
    participant API as user-server channelbus
    participant SW as 扩展 polling-loop / downlink
    participant Adapter as 渠道 DOM adapter
    participant Platform as 渠道网页
    AI->>DB: 创建待投递出站记录（pending）
    SW->>API: GET /api/channelbus/outbox（协议 v4）
    API->>DB: 校验能力与租户，认领 pending → inflight
    DB-->>API: claim + claimed_at + push_attempts
    API-->>SW: 待投递消息
    SW->>SW: 本地租约/幂等记录，复核账号身份
    SW->>Adapter: 组织文本/媒体并调用 sendOutbound
    Adapter->>API: POST /api/channelbus/outbox/commit（beforeCommit）
    API->>DB: 校验租户、消息、租约与能力，inflight → committing
    API-->>Adapter: 返回提交许可
    Adapter->>Platform: 仅在许可通过后操作网页 DOM 发消息
    Adapter-->>SW: delivered / failed / unknown
    SW->>API: POST /api/channelbus/outbox/ack（逐条 claim + 终态）
    API->>DB: 栅栏校验后写终态；重复/过期 claim 不越权翻转
    API-->>SW: ACK 逐条结果
    API->>DB: 仅真实 delivered ACK 推进入站处置台账 replied
```

服务端出站通过 `GET /api/channelbus/outbox` 原子认领记录，当前扩展要求 `delivery_protocol=4`。扩展在 `beforeCommit` 请求服务端提交许可，获准后才操作渠道 DOM；ACK 带租户、渠道、账号、消息/会话、认领时间和推送次数等 fence 字段，终态为 `delivered / failed / unknown`。`unknown` 表示不能确定网页动作结果，不等同已送达；陈旧认领、重复 ACK 和能力证据缺失均受服务端条件更新/授权约束。实际状态以数据库行及回执为准。

| 环节 | 源码 |
|---|---|
| 调度与轮询 / 本地发送执行 | [Bridge 下行契约](MESSAGE_BUS.md#22-bridge-扩展)；私有仓 `../hivemtk-bridge/src/core/polling-loop.js`、`../hivemtk-bridge/src/core/downlink.js` |
| 限定 HTTP relay 目标和调用方 | [MV3 结构与 relay 边界](../standards/FRONTEND-CODING-STANDARDS.md#21-结构实测)；私有仓 `../hivemtk-bridge/src/background/http-relay.js`、`../hivemtk-bridge/manifest.json` |
| 服务端 outbox / ACK | [HTTP handler](../../user-server/internal/bridge/handler_http.go) · [服务端 gateway 路由](../../user-server/internal/router/router.go) |
| 提交许可 / claim fence | [Service 校验](../../user-server/internal/service/inbox_outbound_commit.go) · [Repository 条件更新](../../user-server/internal/repository/message_hub_outbound_commit.go) · [outbox claim 与回收](../../user-server/internal/repository/message_hub_inbox_outbound.go) |
| 能力与渠道执行声明 | [出站能力登记](../../user-server/internal/capregistry/channels.go) · [扩展开发规范](../standards/FRONTEND-CODING-STANDARDS.md)；渠道适配器位于私有仓 `../hivemtk-bridge/src/channels/` |

## 5. 智能体、模型与工具执行边界

```mermaid
flowchart LR
    Event[通过入站闸门的会话事件] --> Context[会话上下文 / 客户事实 / 知识检索]
    Context --> Orchestrator[SmartCSOrchestrator / SalesEngine]
    Orchestrator --> Runtime[Agent Runtime<br/>Perception · Planner · Gatekeeper<br/>Reviewer · Publisher 等阶段]
    Runtime <--> LLM[配置的 LLM / Embedding 服务]
    Runtime -->|结构化工具请求（若本轮需要）| Policy[工具策略 / 审批 / 审计 / 熔断]
    Policy --> Executor[应用层工具 Router / Executor]
    Executor --> Systems[已装配的内部能力或外部 API]
    Runtime --> Result[文本/结构化结果]
    Result -->|按渠道出站实现| Delivery[message_hub 或 WebEmbed session_messages]
```

模型服务负责生成或向量推理，Agent Runtime 编排感知、规划、门控、复核和发布阶段；工具调用经应用层注册的工具路由/执行器以及相应策略组件执行。审批、功能开关、DB/runtime 装配等可以使某条能力缺席或拒绝执行，故“仓库有模型/工具代码”不意味着任意对话会调用工具，也不构成部署就绪证明。

源码：[智能体编排器](../../user-server/internal/service/smart_cs_orchestrator.go) · [Agent Runtime](../../user-server/internal/aiagent/agent/runtime/runtime.go) · [阶段式数据流](../../user-server/internal/aiagent/agent/runtime/dataflow_orchestrator.go) · [工具执行器装配](../../user-server/internal/app/tool_executor_wiring.go) · [进程启动与组件装配](../../user-server/cmd/api/main.go)。

## 6. 功能模块清单图

```mermaid
flowchart TB
    subgraph Product[产品界面与接入]
        Admin[管理 SPA<br/>懒加载业务路由]
        InboxUI[统一消息中心 / 收件箱 / 客服工作台]
        CRMUI[客户主数据 / CRM / 线索]
        AIUI[智能体 / 知识库 / RAG / SOP / 工作流]
        GrowthUI[营销 / 触达 / 邮件短信 / 分析]
        ChannelUI[渠道账号 / Bridge / 集成]
        OpsUI[系统治理 / 权限 / 审批 / 观测]
        BridgeUI[Chrome 扩展<br/>网页渠道收发]
        WidgetUI[嵌入式访客客服 SDK]
        WebsiteUI[官网 / 定价 / 功能文档]
    end
    subgraph Domain[user-server 业务域]
        Conversation[渠道接入与会话消息]
        Customer[客户身份 / CRM / 线索发掘]
        Intelligence[智能体 / 上下文 / 知识检索 / 工具能力]
        Engagement[客户旅程 / SOP / 触达 / 营销]
        Commerce[电商消息 / 卡片 / 订单与售后域]
        Governance[租户 / 权限 / 审批 / 配置 / 计费]
        Observability[审计 / 指标 / Trace / 告警]
    end
    Data[(PostgreSQL · Redis · 外部服务)]

    Admin --> InboxUI
    Admin --> CRMUI
    Admin --> AIUI
    Admin --> GrowthUI
    Admin --> ChannelUI
    Admin --> OpsUI
    BridgeUI --> Conversation
    WidgetUI --> Conversation
    InboxUI --> Conversation
    CRMUI --> Customer
    AIUI --> Intelligence
    GrowthUI --> Engagement
    ChannelUI --> Conversation
    OpsUI --> Governance
    OpsUI --> Observability
    Conversation --> Customer
    Conversation --> Intelligence
    Conversation --> Engagement
    Customer --> Data
    Intelligence --> Data
    Engagement --> Data
    Commerce --> Data
    Governance --> Data
    Observability --> Data
```

下表是源码导航，不是功能完整度或开关状态清单。SPA 路由是懒加载入口之一，后端路由、服务、能力登记与持久化才共同决定运行时接线。

| 模块组 | 用户可见 / 接入能力 | 前端入口 | 服务端证据 |
|---|---|---|---|
| 消息与客服 | 全渠道消息中心、统一收件箱、分配/回复/人工接管、聊天会话 | [messageHub](../../user-web/src/router/modules/messageHub.js) · [inbox](../../user-web/src/router/modules/inbox.js) · [customerService](../../user-web/src/router/modules/customerService.js) | [消息与收件箱路由](../../user-server/internal/router/service_routes.go) · [共享入站处理](../../user-server/internal/service/inbox_ingress.go) |
| 渠道接入 | 渠道分组（`channel_groups` / `group_code`）、账号与识别码（`channel_accounts`）、平台适配器账号（`adapter_accounts`）、网页桥接、Webhook / 平台连接 | [channels](../../user-web/src/router/modules/channels.js) · [integration](../../user-web/src/router/modules/integration.js) · [Bridge 扩展结构](../standards/FRONTEND-CODING-STANDARDS.md#21-结构实测)；清单在私有仓 `../hivemtk-bridge/manifest.json` | [渠道路由](../../user-server/internal/router/channel_routes.go) · [HTTP 总线装配](../../user-server/internal/router/router.go) |
| CRM 与客户 | CRM、OneID、客户 360、客户事件与分群、客户生命周期 | [crm](../../user-web/src/router/modules/crm.js) · [oneid](../../user-web/src/router/modules/oneid.js) · [customer360](../../user-web/src/router/modules/customer360.js) | [CRM 路由](../../user-server/internal/router/crm_routes.go) · [Customer 模型](../../user-server/internal/model/customer.go) |
| 线索 | 线索收集、规则/判定、发掘智能体、通知与归档 | [leads](../../user-web/src/router/modules/leads.js) | [线索路由](../../user-server/internal/router/lead_routes.go) · [入站后处理](../../user-server/internal/service/inbox_ingress_persist.go) |
| AI 与知识 | 智能体配置、知识库/RAG、对话记忆、SOP 智能体、LLM/质量观测 | [aiAgent](../../user-web/src/router/modules/aiAgent.js) · [knowledgeBase](../../user-web/src/router/modules/knowledgeBase.js) · [sopAgent](../../user-web/src/router/modules/sopAgent.js) | [会话编排器](../../user-server/internal/service/smart_cs_orchestrator.go) · [Agent Runtime](../../user-server/internal/aiagent/agent/runtime/runtime.go) |
| 工作流与触达 | 工作流编排、营销流程、触达流水线、跟进任务、审批待办 | [workflowOrchestrator](../../user-web/src/router/modules/workflowOrchestrator.js) · [marketingFlow](../../user-web/src/router/modules/marketingFlow.js) · [reachPipeline](../../user-web/src/router/modules/reachPipeline.js) | [工作流路由装配](../../user-server/internal/router/router.go) · [审批路由](../../user-server/internal/router/approval_routes.go) · [延迟触达路由](../../user-server/internal/router/reach_deferred_routes.go) |
| 商业化与资产 | 电商消息、部分订单/售后操作入口、渠道卡片、短链、素材与模板市场；动作能力按渠道可能实验、未登记或未闭环 | [commerce](../../user-web/src/router/modules/commerce.js) · [assetMarket](../../user-web/src/router/modules/assetMarket.js) | [电商能力登记](../../user-server/internal/capregistry/channels.go) · [消息实体](../../user-server/internal/model/ai_sales_champion.go) |
| 身份与治理 | 登录、租户、用户/角色/权限、模块市场、配置、审计、备份、安全 | [system](../../user-web/src/router/modules/system.js) · [securityAudit](../../user-web/src/router/modules/securityAudit.js) | [认证路由](../../user-server/internal/router/auth_routes.go) · [系统路由装配](../../user-server/internal/router/router.go) |
| 观测与运营 | 运营总览、SLO/指标、告警、LLM 成本与执行记录 | [observabilityDashboard](../../user-web/src/router/modules/observabilityDashboard.js) | [健康与指标入口](../../user-server/internal/router/router.go) · [应用装配](../../user-server/cmd/api/main.go) |
| 访客入口与官网 | 可嵌入客服浮标/iframe、访客会话；官网介绍与功能信息 | [Widget SDK](../../embed-sdk/src/widget.js) · [访客 API](../../user-web/src/api/chatPublic.js) · [官网路由](../../website/src/router/index.js) | [公开聊天路由](../../user-server/internal/router/chat_routes.go) · [访客会话模型](../../user-server/internal/model/session_message.go) |

## 7. 持久化、共享包与源码索引

| 范围 | 职责与导航 |
|---|---|
| 权威消息与收件箱 | `message_hub` 保存统一消息记录及方向/认领/投递状态；`inbox_conversations` 保存会话工作台视图，不是消息 outbox。见 [MessageHub 与 InboxConversation 模型](../../user-server/internal/model/ai_sales_champion.go)、[消息出站 Repository](../../user-server/internal/repository/message_hub_inbox_outbound.go) 与 [收件箱同步](../../user-server/internal/service/inbox_ingress_persist.go)。 |
| 访客聊天数据 | `customer_sessions` / `session_messages` 保存访客会话和 Widget 展示所需的消息、已读/送达等字段；不应与渠道 outbox 混作一个队列。见 [SessionMessage 模型](../../user-server/internal/model/session_message.go) 与 [访客聊天 service](../../user-server/internal/service/chat_visitor.go)。 |
| Webhook 耐久接收 | `webhook_events` 承载回调处理状态和重试，不是全渠道消息权威表。见 [Webhook service](../../user-server/internal/service/webhook.go)。 |
| 数据库契约 | SQL 迁移和 Go Model 一起描述数据库演进；迁移按文件顺序/项目迁移器策略执行。示例：[统一消息迁移](../../migrations/003_unified_message.sql)、[SaaS 租户迁移](../../migrations/025_unify_system_users.sql)。 |
| 浏览器共享库 | `packages/browser-core` 提供 Bridge 与浏览器自动化之间共享的输入时序/轨迹逻辑；`packages/http-core` 提供管理端请求封装使用的响应信封/错误形状纯函数。见 [browser-core](../../packages/browser-core/index.js) 与 [http-core](../../packages/http-core/index.js) · [管理端使用处](../../user-web/src/utils/request.js)。扩展共享模块遵循[扩展开发规范](../standards/FRONTEND-CODING-STANDARDS.md)，Bridge 使用处为私有仓 `../hivemtk-bridge/src/core/humanize.js`。 |
| Bridge 前端核心 | [消息总线与模块地图](MESSAGE_BUS.md#5-模块地图)说明三通道及职责。私有仓 `../hivemtk-bridge/src/core/` 下的 `uplink.js` 负责上报队列与幂等、`uplink-outbox-store.js` 负责持久发送队列、`downlink.js` 负责下行状态与发送、`http-ingest.js` 封装 HTTP 契约；relay 为 `../hivemtk-bridge/src/background/http-relay.js`。 |
| Web Widget | [SDK 入口](../../embed-sdk/src/widget.js) · [iframe 安全与 URL](../../embed-sdk/src/iframe-panel.js) · [组件配置](../../embed-sdk/src/config.js) · [公开聊天 API](../../user-web/src/api/chatPublic.js)。 |

### 能力状态与理解限制

- 浏览器扩展 manifest 中存在的渠道不自动表示生产可用；[渠道能力登记](../../user-server/internal/capregistry/channels.go) 对若干渠道标为实验、选择器待真机校准或 fail-closed。订单/售后动作格也不是全渠道覆盖，部分渠道未登记 commerce 动作或仍未形成闭环。按实际账号、客户端渠道适配器和服务端 capability gate 判断。
- `personal_wx` 的服务端 capability entry 注明外部伴生未交付；本仓只记录统一 gateway 能力，不提供可验证的桌面应用实现。
- SageX 的消息上报入口已统一为 gateway；安装绑定 CRUD 仍存在，但不是独立消息上传协议。
- `channelgw` 目录仍保留消息类型转换、协议、registry 和 pipeline 等代码；Bridge 当前默认传输登记为 HTTP，路由装配的是 HTTP gateway/outbox/ACK/commit，未发现被 router 装配的 channelgw WebSocket 传输。服务端其他 WebSocket（如坐席推送、OneBot 或浏览器自动化）是各自独立用途，不等于 Bridge 消息总线使用 WebSocket。
- 有些 API、前端菜单或源码模块可能受租户、权限、能力证据、运行时 wiring、环境配置与渠道差异制约。本文是代码结构地图，不代表所有功能已启用、完成真机校准、发布或验收。
