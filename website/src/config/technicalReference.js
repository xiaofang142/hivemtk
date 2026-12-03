export const sourceRevision = '05118928b8e5b498121b3fe94d0160d9c50fd1f5'
export const sourceBase = `https://github.com/xiaofang142/hivemtk/blob/${sourceRevision}/`
export const reviewedAt = '2026-12-03'

export const referenceTopics = [
  { id: 'architecture', title: '架构模块', description: '部署单元、五层后端与组件调用边界。' },
  { id: 'modules', title: '功能清单', description: '24 个功能模块的能力域与依赖关系。' },
  { id: 'business-logic', title: '业务逻辑', description: '实时、历史、人工、AI 与出站许可的处理分支。' },
  { id: 'data-flow', title: '数据流向', description: '消息落点、派生视图与外部模型和渠道的数据边界。' },
  { id: 'message-bus', title: '消息总线机制', description: '统一入站、逐事件确认、投递状态与内存事件边界。' },
  { id: 'message-api', title: '消息总线 API', description: '字段、请求示例、响应信封、错误恢复与访客令牌。' },
]

export const technicalReference = {
  architecture: [
    {
      title: '部署单元与调用边界',
      columns: ['组件', '调用关系与边界'],
      rows: [
        ['user-web', '管理端调用 user-server 业务 API；页面显示不替代服务端权限检查。'],
        ['user-server', '承载业务 API、统一 ingress、投递状态与数据访问；PostgreSQL 保存消息和业务记录。'],
        ['Bridge / SageX', '作为渠道执行端上报消息，并通过 HTTP 领取与确认出站任务；不是数据库访问端。'],
        ['embed-sdk / WebEmbed', '嵌入访客聊天界面，经公开 chat API 读写会话；访客令牌与管理端登录态分离。'],
        ['website', '独立构建的静态官网；技术参考页面不需要访问租户业务数据。'],
        ['platform-link / llm-self / llm-cloud', '平台同步与模型调用各有配置边界；自有模型接入属于基础模块，平台模型算力依赖自有模型接入模块。'],
      ],
      sources: ['docs/architecture/CODE_ARCHITECTURE.md', 'user-server/internal/router/router.go', 'user-server/internal/router/chat_routes.go', 'embed-sdk/package.json'],
    },
  ],
  modules: [
    {
      title: '从功能域读懂依赖',
      columns: ['功能域', '模块 key', '组合关系'],
      codeColumns: [1],
      rows: [
        ['运行与内容底座', 'core / customer / inbox / knowledge / asset / llm-self / platform-link', '客户、会话、知识与模型提供基础上下文；资产依赖知识库，会话依赖客户中心。'],
        ['AI 与销售', 'ai-agent / ai-sales / llm-cloud / sales-crm', '智能体依赖客户、会话、知识和模型；AI 销冠在其上组合销售策略；销售工作台依赖 AI 销冠。'],
        ['触达与渠道', 'reach-auto / reach-sms / reach-email / reach-social / reach-link / im-wecom / im-intl', '短信、邮件和社媒卡片依赖营销自动化；短链活码仅依赖 core，不依赖自动化模块。'],
        ['分析与治理', 'analytics / experiment / approval / i18n', '分析依赖客户与会话；实验依赖分析；审批与多语言管理各自依赖 core。'],
        ['浏览器与搜索', 'browser-automation / geo', '浏览器自动化依赖客户中心；GEO 依赖知识库。实际执行仍受渠道、账号与部署配置限制。'],
      ],
      paragraphs: ['注册分类、依赖声明与实际开通是三个不同概念。基础模块与可选模块不等同于免费与收费套餐；平台运行时配置和租户状态决定可用性。'],
      sources: ['user-server/internal/model/module_bindings.go'],
    },
  ],
  businessLogic: [
    {
      title: '同一入口中的不同业务分支',
      columns: ['分支', '服务端行为', '客户端应如何理解'],
      rows: [
        ['实时上报', '实时事件进入 HandleIngressMessage，归一化并执行后续业务处理。', 'accepted 表示入站被接收，不表示 AI 已回答或平台消息已送达。'],
        ['重复事件', '服务端识别重复事件并返回 duplicate。', '保留稳定 event_id，重试时不要生成一个新事件。'],
        ['history', '历史条目独立补录，避免把历史上下文作为新消息触发 AI。', '历史补录与本批实时消息的 ACK 不能混为一谈。'],
        ['internal_only=true', '走历史持久化分支，不触发正常实时 AI 处理。', '仅用于相应的内部历史入库场景。'],
        ['投递许可与结果', 'commit 控制器定义领取校验与发送许可，当前未注册 HTTP 路由；ACK 按实际发送结果更新状态。', '领取、发送许可和平台送达是不同状态；commit 许可接口尚未开放。'],
      ],
      sources: ['user-server/internal/bridge/handler_http.go', 'user-server/internal/service/inbox_ingress.go', 'user-server/internal/service/gateway_group_ai_policy.go', 'user-server/internal/service/inbox_outbound_commit.go'],
    },
  ],
  dataFlow: [
    {
      title: '持久化记录与派生视图',
      columns: ['数据对象', '上游与下游', '边界'],
      codeColumns: [0],
      rows: [
        ['message_hub → inbox_conversations', '统一入站消息形成消息记录，再更新面向工作台的会话投影。', '会话列表是派生视图，不能替代原始消息记录。'],
        ['webhook_events → ingress', '第三方回调先进入可恢复队列，再由渠道适配器转为统一事件。', '收到 HTTP 回调不等于异步业务处理已经完成。'],
        ['session_messages ↔ WebEmbed', '访客消息与回复供聊天窗读取，访客消息同时报告到总线。', '聊天窗读取使用会话令牌，不复用管理端权限。'],
        ['outbox → claim → commit → ACK', '客户端领取任务，获取发送许可后执行平台发送并上报回执；commit 许可接口尚未开放。', '数据库状态与外部平台副作用之间仍可能存在结果不确定窗口。'],
      ],
      sources: ['docs/architecture/MESSAGE_BUS.md', 'user-server/internal/service/chat_visitor.go', 'user-server/internal/bridge/handler_http.go'],
    },
    {
      title: '哪些数据可能离开部署环境',
      columns: ['连接', '数据方向', '评估重点'],
      rows: [
        ['渠道平台', '平台消息入站；客户端或适配器把回复发送到平台。', '核对平台接口权限、账号范围与实际发送内容。'],
        ['模型服务', '启用外部模型时，请求内容发送至所配置的模型服务。', '核对模型端点、会话上下文、知识引用和密钥管理。'],
        ['平台对接', '启用平台连接时发生心跳、模块与开通状态同步。', '按实际配置审核同步字段，不能把私有化部署等同于所有连接离线。'],
      ],
      sources: ['user-server/internal/model/module_bindings.go', 'docs/architecture/MESSAGE_BUS.md'],
    },
  ],
  messageBus: [
    {
      title: '身份、版本与确认不是同一层',
      paragraphs: [
        '账号身份由识别码及服务端绑定解析。请求中的 tenant_id、channel、account_id 或 installation_id 不能自行授予权限；出站 claim 必须与已验证身份一致。',
        'Gateway 信封使用 schema_version=hivemtk.channel.v1；出站领取使用 delivery_protocol=4，commit 与 ACK 使用 v=4。它们是不同契约，不能用一个版本号互相替代。',
      ],
      columns: ['入站 ACK', '含义与恢复'],
      codeColumns: [0],
      rows: [
        ['accepted', '本条事件已被 ingress 接收；不代表出站送达。'],
        ['duplicate', '本条被识别为重复；保持原 event_id，避免重复业务动作。'],
        ['retry', '处理失败或缺少处理结果；保留事件，按退避策略重试并检查服务端错误。'],
        ['rejected', '本条未被业务入口接受；先核对身份、字段与规则，不要直接视为成功。'],
      ],
      sources: ['user-server/internal/pkg/channelbus/protocol.go', 'user-server/internal/bridge/handler_http.go', 'user-server/internal/dto/bridge_outbound.go'],
    },
    {
      title: '渠道消息总线与进程内 EventBus',
      paragraphs: [
        '渠道链路包含持久化消息、可恢复 Webhook 队列和出站状态契约；当前 commit 路由缺失。即使完成装配，网络重试、服务重启与平台结果不确定仍需恢复，不能承诺端到端 exactly-once。',
        'internal/event/bus.go 是进程内订阅发布：事件进入内存队列，由 worker 调用订阅者。队列满或总线停止时 Publish 会丢弃事件；进程重启不会恢复队列。独立的 critical 队列也不等于持久化或必达保证。',
      ],
      sources: ['user-server/internal/event/bus.go', 'docs/architecture/MESSAGE_BUS.md'],
    },
  ],
  messageApi: [
    {
      title: '接口路由与接入状态',
      paragraphs: ['使用账号绑定的识别码接入，并遵循各接口的协议版本。commit 发送许可尚未注册 HTTP 路由，暂不可调用。'],
      columns: ['方法与路径', '接入状态'],
      codeColumns: [0],
      rows: [
        ['POST /api/bridge/gateway', '按 action 分派 report、ack、heartbeat。'],
        ['GET /api/bridge/gateway', '通过 outbox 领取处理器获取任务。'],
        ['GET /api/bridge/outbox', '领取出站任务，要求 delivery_protocol=4。'],
        ['POST /api/bridge/outbox/ack', '携带完整 claim 逐项确认投递结果。'],
        ['BridgeOutboundController.Commit', '控制器已实现，但没有 HTTP 路由注册。'],
        ['/api/channelbus/*', '未注册，请使用 /api/bridge/* 接口。'],
      ],
      sources: ['user-server/internal/router/router.go', 'user-server/internal/controller/bridge_outbound.go'],
    },
    {
      title: '6.6 Gateway 信封与消息字段',
      paragraphs: ['使用已绑定的账号与租户身份。outbox 返回的 claim 字段必须原样带入 ACK；claimed_at 和 push_attempts 使用服务端返回值。'],
      columns: ['字段', '位置 / 类型', '契约'],
      codeColumns: [0, 1],
      rows: [
        ['schema_version', 'envelope / string', '必须为 hivemtk.channel.v1。'],
        ['action', 'envelope / string', '使用 report、ack 或 heartbeat；集成时明确传入动作。'],
        ['channel / account_id', 'envelope / string', '需与识别码所绑定的规范账号一致；服务端把规范身份应用到每条消息。'],
        ['messages', 'envelope / array', '实时事件数组。批次超限会截断，需核对 acks、truncated 与 dropped_event_ids 并补投未确认事件。'],
        ['event_id', 'messages[] / string', '客户端应提供稳定去重标识；缺失时服务端尝试补齐，不应依赖随机重发。'],
        ['conversation_id / sender_id', 'messages[] / string', '会话标识与发送者标识；会话缺省时可从信封补齐，身份仍由服务端校验。'],
        ['msg_type / content / media_url', 'messages[] / string', '消息类型、文本与媒体地址；具体发送能力取决于渠道实现。'],
        ['timestamp', 'messages[] / int64', 'Unix 毫秒时间戳；为 0 时服务端使用接收时间。'],
        ['sender_name / sender_avatar / sender_type', 'messages[] / string', '发送者显示信息和类型，不是授权凭据。'],
        ['direction / is_group / group_id / group_name', 'messages[]', '方向与群聊上下文仍需经过服务端归一化。'],
        ['history / extra / content_hash', 'messages[]', '历史上下文、受白名单限制的扩展字段和内容哈希；extra 不是任意字段透传。'],
      ],
      sources: ['user-server/internal/channelgw/protocol.go', 'user-server/internal/bridge/handler_http.go'],
    },
    {
      title: '6.7 Outbox 参数、结果与恢复',
      columns: ['接口 / 结果', '处理要求'],
      codeColumns: [0],
      rows: [
        ['GET outbox: limit', '缺省 50，最大 200；delivery_protocol=4。轮询成功返回原生 status/messages 信封。'],
        ['POST commit: claim', 'v=4，加 tenant_id、platform、account_id、msg_id、conversation_id、claimed_at、push_attempts；query 指定 channel/account_id。'],
        ['POST commit: 409 / 426', '409 表示 claim 已被拒绝；不要发送。426 表示协议版本不受支持；更新客户端契约。'],
        ['POST ACK: items[]', 'v=4；每项包含完整 claim 与 status。只支持 delivered、failed、unknown；不使用旧式 msg_ids 或顶层 status。'],
        ['delivered → acked', '仅在真实平台发送成功后上报 delivered；成功应用的响应项状态为 acked。'],
        ['failed / unknown', '失败与结果不确定分开报告；unknown 不能当作成功，也不能据此盲目重复平台发送。'],
        ['duplicate / stale_claim', '逐项核对响应；duplicate 是重复终态，stale_claim 表示旧领取已失效并计入 not_in_scope_count。'],
      ],
      paragraphs: ['Gateway、outbox 与 ACK 成功响应使用原生 status 信封；公开 chat API 与 commit 控制器使用 code/message/data。commit 尚未开放 HTTP 接口，409/426 为其许可校验状态。'],
      sources: ['user-server/internal/dto/bridge_outbound.go', 'user-server/internal/controller/bridge_outbound.go', 'user-server/internal/service/inbox_outbound_commit.go', 'user-server/internal/bridge/handler_http.go'],
    },
    {
      title: '6.8 心跳与 Gateway ACK',
      paragraphs: ['心跳更新账号在线状态，不表示某条消息已送达。Gateway action=ack 复用 outbox ACK 逻辑：仍须带 v=4、完整 items 和 query 中的账号范围，不能只传 schema_version。'],
      code: JSON.stringify({ action: 'heartbeat', schema_version: 'hivemtk.channel.v1', channel: 'wxwork', account_id: 'acc_123' }, null, 2),
      sources: ['user-server/internal/bridge/handler_gateway_heartbeat.go', 'user-server/internal/bridge/handler_http.go'],
    },
    {
      title: '6.9 WebEmbed 开会话与读取',
      paragraphs: [
        '先携带 X-Channel-Identify-Code 调用 POST /api/chat/public/sessions，提交 visitor_id。响应 data 返回 session、is_new_session、online_agent_num、welcome_message、visitor_token；使用 session.session_id 访问后续接口。',
        '发送和读取会话消息时同时携带 X-Channel-Identify-Code、X-Chat-Visitor-Id、X-Chat-Visitor-Token。请求体中的 channel_id 或任意 session_id 都不能替代令牌绑定。',
        'GET messages?after_id=N 按消息 ID 增量读取，单次最多 50 条；after_id 必须为无符号整数。不传 after_id 时走 page/page_size 分页，page_size 默认 50，有效范围 1–200，越界恢复默认值。响应 data 包含 list 和 total。',
      ],
      code: JSON.stringify({ visitor_id: 'visitor_001', visitor_name: 'Visitor', resume: true }, null, 2),
      sources: ['user-server/internal/router/chat_routes.go', 'user-server/internal/controller/chat_public.go', 'user-server/internal/service/chat_visitor.go'],
    },
  ],
}
