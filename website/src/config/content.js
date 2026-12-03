export const CLOUD_URL = 'https://work.xapptool.cn'

export const brand = {
  name: 'HiveMTK',
  fullName: 'HiveMTK · 私域运营系统',
  slogan: '模块化架构 · 统一消息总线 · 私有化部署',
  logoText: 'HiveMTK',
}

export const contact = {
  wechatId: 'xiao142000',
  wechatQrPath: `${import.meta.env.BASE_URL}wechat.jpg`,
  email: '',
  phone: '',
  serviceHours: '工作日 09:00-18:00',
}

export const hero = {
  eyebrow: [
    { text: 'AGPL-3.0 开源 · 私有化部署', type: 'primary' },
    { text: 'Go 后端 · Vue 管理端', type: 'accent' },
  ],
  title: ['HiveMTK', '私域运营系统'],
  gradientIndex: 1,
  description:
    '连接多渠道消息、客户与会话工作台，按业务需要组合知识库、AI 和营销模块，支持在企业自有环境部署。',
  primaryCta: { text: '查看技术说明', href: '/docs' },
  secondaryCta: { text: '查看功能模块', href: '/modules' },
  cloudCta: { text: '在线体验', href: CLOUD_URL },
  stats: [
    { value: '24', label: '功能模块', sub: '7 基础 + 17 可选' },
    { value: '5', label: '后端分层', sub: 'Router 到 Model' },
    { value: '4', label: '入站链路', sub: 'SageX / Bridge / Webhook / WebEmbed' },
    { value: 'HTTP', label: '出站传输', sub: 'outbox poll + ack' },
  ],
  differentiators: [
    { icon: '01', title: '统一消息总线', desc: '不同客户端协议归一为 channelgw.IngestMessage，进入统一 ingress 处理。' },
    { icon: '02', title: '开放接入', desc: '通过 Gateway、Webhook 和 WebEmbed 接入渠道消息与访客会话。' },
    { icon: '03', title: '模块化能力', desc: '模块注册表定义基础与可选能力，依赖与启用状态由后端控制。' },
  ],
}

export const whyHiveMTK = {
  tag: '技术特点',
  title: ['面向企业运营的', '模块化系统'],
  gradientIndex: 1,
  subtitle: '统一渠道接入、会话处理与数据管理，让业务能力按需组合。',
  pillars: [
    { icon: 'A', title: '五层后端架构', desc: 'Router、Controller、Service、Repository、Model 职责分离，业务逻辑不下沉到路由或仓储。' },
    { icon: 'B', title: '统一入站语义', desc: 'SageX、Bridge、Webhook、WebEmbed 经过适配后进入统一消息处理入口。' },
    { icon: 'C', title: '权威消息落点', desc: 'message_hub 作为统一消息落点，inbox_conversations 提供收件箱投影。' },
    { icon: 'D', title: '投递状态管理', desc: 'HTTP outbox 提供领取与逐项 ACK；commit 发送许可接口尚未开放。' },
    { icon: 'E', title: '按需启用模块', desc: '7 个基础模块与 17 个可选模块，按业务场景组合能力与依赖。' },
    { icon: 'F', title: '连接自主配置', desc: '按部署需要配置外部模型、渠道和平台连接。' },
  ],
  comparison: {
    title: '评估关注点',
    subtitle: '了解渠道接入、消息处理与模块组合方式',
    headers: ['能力', '处理方式', '业务用途'],
    rows: [
      ['入站协议', 'Gateway/Webhook/WebEmbed 多入口归一', '统一接收渠道与访客消息'],
      ['消息落点', 'message_hub + inbox_conversations', '集中管理消息与会话'],
      ['出站机制', 'HTTP outbox / ACK；commit 未装配', '领取任务并记录投递结果'],
      ['模块清单', '7 基础 + 17 可选模块', '按业务场景组合功能'],
      ['身份校验', 'Identify-Code / visitor_token / 租户上下文', '隔离账号、访客与租户访问'],
    ],
  },
}

export const featuresSection = {
  tag: '功能清单',
  title: ['模块化能力', '按业务组合'],
  gradientIndex: 1,
  subtitle: '从客户与会话到知识库、AI 和营销触达，按租户模块配置启用。',
  features: [
    { id: 'f-arch', icon: '01', tag: '架构', title: '五层后端架构', desc: 'user-server 按 Router、Controller、Service、Repository、Model 分层组织，控制 API 暴露、业务编排和数据访问边界。', highlights: ['Router 装配', 'Controller 参数校验', 'Service 业务编排', 'Repository 数据访问', 'Model 数据映射'] },
    { id: 'f-bus', icon: '02', tag: '消息总线', title: '统一消息入站', desc: 'SageX、Bridge、Webhook、WebEmbed 等链路经适配后进入统一 ingress，归一字段并写入 message_hub。', highlights: ['channelgw.IngestMessage', 'NormalizeInboundContract', 'message_hub', 'inbox_conversations'] },
    { id: 'f-outbox', icon: '03', tag: '出站', title: 'HTTP Outbox 投递', desc: '轮询处理器领取消息，ACK 处理器校验实际投递状态；发送许可契约已实现，但 commit 路由仍未装配。', highlights: ['delivery_protocol=4', 'claim fence', 'commit 路由未装配', 'delivered/failed/unknown'] },
    { id: 'f-modules', icon: '04', tag: '模块', title: '24 个功能模块', desc: '模块注册表定义 7 个基础模块和 17 个可选模块，包含能力摘要与依赖关系。', highlights: ['module_bindings.go', '基础模块', '可选模块', '依赖声明'] },
    { id: 'f-inbox', icon: '05', tag: '收件箱', title: '会话工作台', desc: '收件箱与会话视图围绕统一消息落点构建，支持人工处理与业务路由。', highlights: ['inbox_conversations', '会话路由', '人工处理', '渠道账号绑定'] },
    { id: 'f-webembed', icon: '06', tag: 'WebEmbed', title: '访客聊天接入', desc: '访客会话使用公开 chat API，visitor_token 绑定 channel、visitor、session，消息可增量轮询。', highlights: ['visitor_token', 'after_id', 'session_messages', '公开 chat API'] },
    { id: 'f-webhook', icon: '07', tag: 'Webhook', title: '回调队列接入', desc: 'Webhook 请求先进入可恢复队列，再异步适配为统一入站消息，降低回调处理耦合。', highlights: ['webhook_events', '异步适配', '统一 ingress', '重试恢复'] },
    { id: 'f-ai', icon: '08', tag: 'AI 可选', title: '可选 AI 模块', desc: '自有模型接入是基础模块；智能体、AI 销冠与平台模型算力属于可选模块。实际调用受配置与模块状态约束。', highlights: ['ai-agent', 'ai-sales', 'llm-self', 'llm-cloud'] },
    { id: 'f-knowledge', icon: '09', tag: '知识库', title: '知识与资产能力', desc: '知识库、资产与话术模块为业务内容管理和检索提供基础能力。', highlights: ['knowledge', 'asset', 'RAG 评测', '内容管理'] },
    { id: 'f-crm', icon: '10', tag: '业务', title: '客户与销售模块', desc: '客户中心、销售工作台、审批与分析等模块可按业务需要启用。', highlights: ['customer', 'sales-crm', 'approval', 'analytics'] },
    { id: 'f-security', icon: '11', tag: '边界', title: '身份与租户边界', desc: '账号级识别码、访客 token、租户上下文和 fail-closed 校验用于限制跨租户或无身份访问。', highlights: ['X-Channel-Identify-Code', 'visitor_token', 'tenant context', 'fail-closed'] },
    { id: 'f-deploy', icon: '12', tag: '部署', title: '私有化部署', desc: '用户端可在客户环境部署。外部模型或第三方渠道是否联网取决于客户配置。', highlights: ['user-server', 'user-web', 'PostgreSQL', '可选 Redis'] },
  ],
}

export const toolchainSection = {
  tag: '技术架构',
  title: ['后端分层与', '消息总线实现'],
  gradientIndex: 1,
  subtitle: '五层后端连接统一入站、消息存储、HTTP outbox 与业务模块。',
  layers: [
    { id: 'L1', name: '路由层', role: '协议入口', source: 'internal/router', points: ['Gateway report/ack/heartbeat', 'Webhook 回调', 'WebEmbed 公开会话消息', '管理端业务 API'], accent: '#2563eb' },
    { id: 'L2', name: '控制层', role: '参数与响应', source: 'internal/controller', points: ['请求校验', '身份上下文解析', '统一响应封装', '错误边界处理'], accent: '#0ea5e9' },
    { id: 'L3', name: '服务层', role: '业务编排', source: 'internal/service', points: ['NormalizeInboundContract', 'InboxIngressService', '路由决策', '出站状态流转'], accent: '#16a34a' },
    { id: 'L4', name: '仓储层', role: '数据访问', source: 'internal/repository', points: ['message_hub', 'inbox_conversations', 'webhook_events', '会话与模块数据'], accent: '#f59e0b' },
    { id: 'L5', name: '模型层', role: '结构与映射', source: 'internal/model', points: ['模块注册', '表结构映射', '消息 DTO/模型', '领域常量'], accent: '#8b5cf6' },
  ],
  categories: [
    { name: '入站链路', count: '4', desc: 'SageX、Bridge、Webhook、WebEmbed 四类入口归一到统一消息语义。' },
    { name: '消息落点', count: '3', desc: 'message_hub 为权威落点，inbox_conversations 与 session_messages 提供视图。' },
    { name: '出站流程', count: '3', desc: '出站分为领取、许可与确认；commit 许可接口尚未开放。' },
  ],
  example: {
    title: '出站投递链路',
    desc: '使用 HTTP 领取与确认路由；commit 发送许可尚未注册 HTTP 路由。',
    code: `GET  /api/bridge/outbox?channel=wxwork&account_id=acc_123&delivery_protocol=4
POST /api/bridge/outbox/ack?channel=wxwork&account_id=acc_123`,
  },
  metrics: [
    { label: '协议归一', value: 'IngestMessage' },
    { label: '消息落点', value: 'message_hub' },
    { label: '出站协议', value: 'v4' },
    { label: '回执状态', value: 'delivered/failed/unknown' },
  ],
}

export const workflowSection = {
  tag: '业务流程',
  title: ['消息从入站到回执', '的处理链路'],
  gradientIndex: 1,
  subtitle: '了解消息接入、身份校验、统一处理、存储与投递回执的流转过程。',
  steps: [
    { title: '接入与身份校验', description: '渠道客户端或回调请求进入对应入口，服务端校验识别码、账号绑定、访客 token 或租户上下文。', points: ['X-Channel-Identify-Code', 'visitor_token', 'tenant fail-closed'] },
    { title: '协议归一', description: '不同链路的 payload 被转换为统一 IngestMessage/事件结构，补齐 event_id、会话键、方向和内容字段。', points: ['NormalizeInboundContract', 'event_id 补齐', 'history/internal_only 规则'] },
    { title: '消息落库与投影', description: '消息写入 message_hub，收件箱投影更新到 inbox_conversations；Webhook 和 WebEmbed 有各自队列或会话视图。', points: ['message_hub', 'inbox_conversations', 'webhook_events / session_messages'] },
    { title: '路由与处理', description: '服务层根据规则决定放行、人工处理、忽略或可选 AI 处理；不是每条消息都自动触发 AI。', points: ['路由决策', '人工收件箱', '可选 AI 模块'] },
    { title: '出站与回执', description: '客户端通过 outbox 领取任务，并携带完整 claim 上报 ACK；commit 许可接口尚未开放。', points: ['poll claim', 'commit 路由未装配', 'ack fence 校验'] },
  ],
}

export const faqSection = {
  tag: '常见问题',
  title: ['技术评估常见问题'],
  gradientIndex: 0,
  subtitle: '了解接入方式、模块启用与部署数据边界。',
  faqs: [
    { q: 'HiveMTK 的消息总线是否使用 MQ 或 WebSocket 下行？', a: 'Bridge 使用 HTTP outbox 轮询与 ACK，WebEmbed 使用 HTTP 增量轮询。SSE/wake 兼容路由的可用性取决于部署版本。' },
    { q: '所有入站消息都会自动触发 AI 吗？', a: '不会。消息进入统一 ingress 后，会经过归一化、路由决策、去重、人工/自动规则等处理。是否触发 AI 取决于路由、模块配置和具体链路逻辑。' },
    { q: '消息总线的权威落点是什么？', a: 'message_hub 是统一消息落点；inbox_conversations 是收件箱会话视图。WebEmbed 另有 session_messages 作为聊天窗视图，webhook_events 是 Webhook 可恢复队列。' },
    { q: 'Bridge 出站为什么有 commit 和 ack 两步？', a: 'commit 是发送前许可，ACK 是发送后确认。commit 尚未注册 HTTP 路由；ACK 须携带服务端返回的完整 claim。' },
    { q: '私有化部署的数据会发送到外部吗？', a: '消息与业务数据可保存在企业自有环境。启用外部模型、第三方渠道、Webhook 或平台连接时，相关数据会按配置发送至对应服务。' },
    { q: '如何选择功能模块？', a: '7 个基础模块提供系统运行、客户、会话、知识、资产、模型接入和平台对接；17 个可选模块按业务需要启用，并满足相应依赖。' },
  ],
}

export const techSpecs = {
  tag: '技术规格',
  title: ['技术栈与接入方式'],
  gradientIndex: 0,
  subtitle: 'Go 与 Vue 构建业务服务和管理端，通过 HTTP 接入渠道与访客会话。',
  groups: [
    { name: '后端', items: ['Go', 'Gin', 'GORM', 'PostgreSQL', 'Redis（按配置）'] },
    { name: '前端', items: ['Vue 3', 'Vite', '管理端 user-web', 'Bridge 扩展'] },
    { name: '消息总线', items: ['channelgw.IngestMessage', 'InboxIngressService', 'message_hub', 'HTTP outbox'] },
    { name: '认证', items: ['X-Channel-Identify-Code', 'visitor_token', '租户上下文', 'fail-closed'] },
  ],
}

export const deploySection = {
  tag: '部署',
  title: ['私有化部署', '连接企业业务'],
  gradientIndex: 1,
  subtitle: '准备运行环境，配置数据库与渠道，启动企业自有的运营系统。',
  steps: [
    { title: '准备环境', desc: '准备 Linux 服务器、Docker 或源码运行环境、PostgreSQL/Redis 等依赖。' },
    { title: '配置环境变量', desc: '根据 .env.example 和部署文档填写数据库、服务地址、密钥和模块配置。' },
    { title: '启动服务', desc: '启动 user-server、user-web 及所需依赖服务，确认健康检查通过。' },
    { title: '配置渠道', desc: '按渠道类型配置识别码、Webhook 或 WebEmbed，并验证消息入站与出站回执。' },
  ],
}

export const footer = {
  brandLine: '连接渠道、客户与会话，按需组合企业私域运营能力。',
  groups: [
    { title: '产品', links: [{ label: '技术说明', href: '/docs' }, { label: '功能模块', href: '/modules' }, { label: '业务流程', href: '/workflow' }, { label: '技术架构', href: '/toolchain' }] },
    { title: '资源', links: [{ label: '在线体验', href: CLOUD_URL }, { label: '部署指南', href: '/deploy' }, { label: '常见问题', href: '/faq' }, { label: 'GitHub', href: 'https://github.com/xiaofang142/hivemtk' }, { label: 'Gitee', href: 'https://gitee.com/xhpmayun/hivemtk' }] },
  ],
  copyright: '© 2026 HiveMTK. AGPL-3.0.',
}

export const nav = {
  links: [
    { label: '首页', href: '/' },
    { label: '技术说明', href: '/docs' },
    { label: '功能模块', href: '/modules' },
    { label: '技术架构', href: '/toolchain' },
    { label: '业务流程', href: '/workflow' },
    { label: '部署指南', href: '/deploy' },
  ],
  cta: { label: '在线体验', href: CLOUD_URL },
}

export { moduleCatalog } from './moduleCatalog.js'

export const modulesPage = {
  kicker: '功能架构',
  title: ['24 个功能模块', '按能力域组织'],
  gradientIndex: 1,
  subtitle: '7 个基础模块与 17 个可选模块，覆盖客户、会话、知识、AI、营销与运营管理。',
  stats: [
    { value: '7', label: '基础模块', sub: '系统运行基础能力' },
    { value: '17', label: '可选模块', sub: '按业务场景启用' },
    { value: '24', label: '模块总数', sub: '按能力域组织' },
    { value: '5', label: '后端分层', sub: 'Router 到 Model' },
  ],
  modeTitle: '部署与启用说明',
  modes: [
    { title: '私有化部署', desc: '用户端可部署在客户环境中，模块启用状态、外部模型和渠道连接由客户配置决定。' },
    { title: '模块化启用', desc: '基础模块提供运行底座，可选模块按业务需要启用；依赖关系由后端模块注册表声明。' },
  ],
  baseTitle: '基础模块',
  baseDesc: '提供系统运行、客户、会话、知识、资产、模型接入和平台对接等基础能力。',
  paidTitle: '可选模块',
  paidDesc: '按业务场景选择启用的能力域，具体可用性以部署配置和模块状态为准。',
  depTitle: '依赖关系',
  depDesc: '模块依赖用于表达能力前置条件，不代表商业套餐。',
  depNote: '模块启用、接口权限和前端菜单应以后端注册与校验为准。',
  priceTitle: '部署与交付',
  priceDesc: '按模块组合、部署环境和服务范围制定交付方案。',
  priceItems: [
    { title: '模块组合', desc: '根据业务流程选择模块，并配置相应依赖。' },
    { title: '启用控制', desc: '租户模块状态、后端权限和部署配置共同决定实际可用能力。' },
    { title: '外部依赖', desc: '云模型、Webhook 平台、浏览器站点等外部交互由客户配置决定。' },
  ],
  contactCta: '联系团队',
  contactDesc: '联系团队，了解适合业务的模块组合与部署方案。',
  cycleBase: '基础',
  cycleYearly: '可选',
  cycleOnce: '可选',
  cycleMetered: '可选',
}

export const pricingPage = {
  kicker: '功能模块',
  title: ['模块能力', '与启用边界'],
  gradientIndex: 1,
  subtitle: '按业务场景选择基础与可选模块，组合适合团队的运营能力。',
  plans: [
    { name: '基础能力', price: '7', cycle: '个基础模块', desc: '系统运行、客户、会话、知识、资产、模型接入与平台对接。', items: ['系统基座', '客户中心', '会话工作台', '知识库', '资产与话术', '自有模型接入', '平台对接'], cta: '查看模块', href: '/modules', featured: false },
    { name: '可选能力', price: '17', cycle: '个可选模块', desc: '按业务场景启用 AI、触达、分析、浏览器自动化等能力。', items: ['AI 智能体 / AI 销冠', '触达与渠道接入', '数据分析与实验', '审批、多语言、GEO'], cta: '查看技术说明', href: '/docs', featured: true },
  ],
  faqTitle: '说明',
  faqs: [
    { q: '如何获取报价？', a: '联系团队说明模块需求、部署环境与服务范围，获取对应方案。' },
    { q: '可选模块是否默认开启？', a: '模块是否可用由部署配置、租户开通状态和后端校验决定；可选分类不表示统一的默认开关或收费规则。' },
  ],
}

export const featuresBand = {
  title: ['从架构到接口', '了解系统全貌'],
  desc: '了解功能模块、消息流向与 API 接入方式，规划企业的私域运营系统。',
  ctaArchitecture: { label: '查看技术说明', href: '/docs' },
  ctaPricing: { label: '查看功能模块', href: '/modules' },
}
