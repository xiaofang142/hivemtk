<script setup>
import i18n from '@/i18n'
import { ref, computed, onMounted, onUnmounted, watch, nextTick } from 'vue'
import { useRoute } from 'vue-router'

const route = useRoute()
const activeSection = ref('architecture')
const mobileNavOpen = ref(false)

const sections = computed(() => [
  { id: 'architecture', title: i18n.global.t('架构模块'), group: i18n.global.t('技术说明') },
  { id: 'modules', title: i18n.global.t('功能清单'), group: i18n.global.t('技术说明') },
  { id: 'business-logic', title: i18n.global.t('业务逻辑'), group: i18n.global.t('技术说明') },
  { id: 'data-flow', title: i18n.global.t('数据流向'), group: i18n.global.t('技术说明') },
  { id: 'message-bus', title: i18n.global.t('消息总线机制'), group: i18n.global.t('技术说明') },
  { id: 'message-api', title: i18n.global.t('消息总线 API'), group: i18n.global.t('技术说明') },
])

const groups = computed(() => {
  const map = new Map()
  for (const s of sections.value) {
    if (!map.has(s.group)) map.set(s.group, [])
    map.get(s.group).push(s)
  }
  return Array.from(map.entries()).map(([name, items]) => ({ name, items }))
})

function scrollTo(id) {
  const el = document.getElementById(id)
  if (el) {
    el.scrollIntoView({ behavior: 'smooth', block: 'start' })
    activeSection.value = id
    mobileNavOpen.value = false
  }
}

let observer = null
onMounted(async () => {
  await nextTick()
  const els = sections.value.map((s) => document.getElementById(s.id)).filter(Boolean)
  observer = new IntersectionObserver(
    (entries) => {
      for (const e of entries) {
        if (e.isIntersecting) activeSection.value = e.target.id
      }
    },
    { rootMargin: '-20% 0px -70% 0px', threshold: 0 }
  )
  els.forEach((el) => observer.observe(el))
  if (route.hash) {
    const id = route.hash.slice(1)
    if (sections.value.some((s) => s.id === id)) scrollTo(id)
  }
})

onUnmounted(() => {
  if (observer) observer.disconnect()
})

watch(
  () => route.hash,
  (h) => {
    if (!h) return
    const id = h.slice(1)
    if (sections.value.some((s) => s.id === id)) scrollTo(id)
  }
)

const moduleBase = [
  { key: 'core', name: i18n.global.t('系统基座'), summary: i18n.global.t('账号权限、站点配置、审计与备份等系统运行基础能力。'), deps: [] },
  { key: 'customer', name: i18n.global.t('客户中心'), summary: i18n.global.t('线索、客户档案、标签分层与身份归一。'), deps: ['core'] },
  { key: 'inbox', name: i18n.global.t('会话工作台'), summary: i18n.global.t('统一收件箱、客服会话、坐席状态与快捷回复。'), deps: ['core', 'customer'] },
  { key: 'knowledge', name: i18n.global.t('知识库'), summary: i18n.global.t('文档入库、分段检索、RAG 评测与对外知识 API。'), deps: ['core'] },
  { key: 'asset', name: i18n.global.t('资产与话术'), summary: i18n.global.t('资产市场、资产包与话术能力。'), deps: ['core', 'knowledge'] },
  { key: 'llm-self', name: i18n.global.t('自有模型接入'), summary: i18n.global.t('使用自有 API Key 接入模型并观测用量与成本。'), deps: ['core'] },
  { key: 'platform-link', name: i18n.global.t('平台对接'), summary: i18n.global.t('平台心跳、模块下发与开通状态同步；离线部署可保留基础能力。'), deps: ['core'] },
]

const moduleOptional = [
  { key: 'ai-agent', name: i18n.global.t('AI 智能体'), summary: i18n.global.t('智能体编排、工具调用、记忆与评测。'), deps: ['core', 'knowledge', 'llm-self'] },
  { key: 'ai-sales', name: i18n.global.t('AI 销冠'), summary: i18n.global.t('基于智能体的销售会话与业务策略能力。'), deps: ['core', 'customer', 'ai-agent'] },
  { key: 'llm-cloud', name: i18n.global.t('云模型接入'), summary: i18n.global.t('接入云端模型服务，由客户配置决定外部调用。'), deps: ['core'] },
  { key: 'reach-auto', name: i18n.global.t('自动触达'), summary: i18n.global.t('按规则执行触达任务与计划。'), deps: ['core', 'customer'] },
  { key: 'reach-sms', name: i18n.global.t('短信触达'), summary: i18n.global.t('短信渠道触达能力。'), deps: ['core', 'customer', 'reach-auto'] },
  { key: 'reach-email', name: i18n.global.t('邮件触达'), summary: i18n.global.t('邮件渠道触达能力。'), deps: ['core', 'customer', 'reach-auto'] },
  { key: 'reach-social', name: i18n.global.t('社媒触达'), summary: i18n.global.t('社媒渠道触达能力。'), deps: ['core', 'customer', 'reach-auto'] },
  { key: 'reach-link', name: i18n.global.t('链接触达'), summary: i18n.global.t('链接与落地页触达能力。'), deps: ['core', 'customer', 'reach-auto'] },
  { key: 'im-wecom', name: i18n.global.t('企微接入'), summary: i18n.global.t('企业微信相关接入与运营能力。'), deps: ['core', 'customer', 'inbox'] },
  { key: 'im-intl', name: i18n.global.t('国际 IM 接入'), summary: i18n.global.t('国际即时通讯渠道接入能力。'), deps: ['core', 'customer', 'inbox'] },
  { key: 'analytics', name: i18n.global.t('数据分析'), summary: i18n.global.t('运营数据统计、看板与分析。'), deps: ['core', 'customer'] },
  { key: 'experiment', name: i18n.global.t('实验与预测'), summary: i18n.global.t('A/B 实验与流失预警等分析能力。'), deps: ['core', 'customer', 'analytics'] },
  { key: 'browser-automation', name: i18n.global.t('浏览器自动化'), summary: i18n.global.t('通过浏览器自动化执行私信或评论等动作。'), deps: ['core', 'customer'] },
  { key: 'geo', name: i18n.global.t('GEO 智能优化'), summary: i18n.global.t('面向 AI 搜索可见性的内容与监控能力。'), deps: ['core', 'knowledge'] },
  { key: 'sales-crm', name: i18n.global.t('销售工作台'), summary: i18n.global.t('销售跟进、商机、报价与回款闭环。'), deps: ['core', 'customer', 'ai-sales'] },
  { key: 'approval', name: i18n.global.t('审批与待办'), summary: i18n.global.t('待办中心、审批流与人工任务分派。'), deps: ['core'] },
  { key: 'i18n', name: i18n.global.t('多语言管理'), summary: i18n.global.t('术语表与多语言监控能力。'), deps: ['core'] },
]
</script>

<template>
  <div class="docs-layout">
    <button class="mobile-nav-toggle" @click="mobileNavOpen = !mobileNavOpen">
      <span>{{ mobileNavOpen ? $t('关闭目录') : $t('查看目录') }}</span>
    </button>

    <aside class="docs-sidebar" :class="{ open: mobileNavOpen }">
      <div class="sidebar-inner">
        <div v-for="g in groups" :key="g.name" class="sidebar-group">
          <div class="sidebar-group-title">{{ g.name }}</div>
          <a
            v-for="s in g.items"
            :key="s.id"
            class="sidebar-link"
            :class="{ active: activeSection === s.id }"
            :href="'#' + s.id"
            @click.prevent="scrollTo(s.id)"
          >{{ s.title }}</a>
        </div>
      </div>
    </aside>

    <main class="docs-main">
      <div class="docs-content">
        <header class="docs-hero">
          <p class="docs-kicker">{{ $t('HiveMTK 技术文档') }}</p>
          <h1>{{ $t('架构、功能、业务逻辑、数据流与消息总线') }}</h1>
          <p class="docs-lead">{{ $t('本文面向企业技术评估者，基于当前 HiveMTK 用户端代码与消息总线文档整理。仅描述仓库中可核对的实现事实，不包含未经证实的性能承诺、价格信息或平台控制面能力。') }}</p>
        </header>

        <section id="architecture" class="doc-section">
          <h2>{{ $t('1. 架构模块') }}</h2>
          <p>{{ $t('HiveMTK 用户端由 Go 后端 user-server、Vue 管理端 user-web、浏览器扩展 bridge、可选嵌入式聊天窗 WebEmbed 与官网 website 组成。后端遵循 Router → Controller → Service → Repository → Model 五层分层；多租户访问要求携带租户上下文，缺失时应 fail-closed。') }}</p>
          <div class="table-wrap">
            <table>
              <thead><tr><th>{{ $t('模块') }}</th><th>{{ $t('职责') }}</th><th>{{ $t('关键代码位置') }}</th></tr></thead>
              <tbody>
                <tr><td>user-server</td><td>{{ $t('HTTP API、业务编排、数据访问、消息总线、出站 outbox、模块注册与权限。') }}</td><td><code>user-server/internal/router</code> <code>controller</code> <code>service</code> <code>repository</code> <code>model</code></td></tr>
                <tr><td>user-web</td><td>{{ $t('管理端界面、配置、收件箱、运营与运维操作。') }}</td><td><code>user-web/src</code></td></tr>
                <tr><td>bridge</td><td>{{ $t('浏览器扩展侧渠道接入、网页消息采集与投递执行。') }}</td><td><code>user-web/bridge</code></td></tr>
                <tr><td>WebEmbed</td><td>{{ $t('网站访客聊天窗，独立访客会话视图，通过公开 chat API 与总线交互。') }}</td><td><code>user-server/internal/controller/chat_public.go</code> <code>internal/service/chat_visitor.go</code></td></tr>
                <tr><td>PostgreSQL</td><td>{{ $t('消息落点、收件箱视图、会话、配置、模块与业务数据持久化。') }}</td><td><code>user-server/migrations</code> <code>internal/model</code></td></tr>
              </tbody>
            </table>
          </div>
          <h3>{{ $t('后端五层职责') }}</h3>
          <div class="arch-cards">
            <div class="arch-card"><div class="arch-card-title">Router</div><p>{{ $t('URL 映射与依赖装配，注册中间件与路由组。') }}</p></div>
            <div class="arch-card"><div class="arch-card-title">Controller</div><p>{{ $t('解析参数、鉴权上下文检查、调用 Service、返回统一响应。') }}</p></div>
            <div class="arch-card"><div class="arch-card-title">Service</div><p>{{ $t('业务编排、事务边界、消息归一化、路由决策、AI/人工处理分支。') }}</p></div>
            <div class="arch-card"><div class="arch-card-title">Repository</div><p>{{ $t('数据访问与 SQL/GORM 操作，不承载业务规则。') }}</p></div>
            <div class="arch-card"><div class="arch-card-title">Model</div><p>{{ $t('数据结构、表映射、模块注册与领域常量。') }}</p></div>
          </div>
        </section>

        <section id="modules" class="doc-section">
          <h2>{{ $t('2. 功能清单') }}</h2>
          <p>{{ $t('功能模块以 user-server/internal/model/module_bindings.go 的 ModuleCatalogMeta 为事实源。当前注册 24 个模块：7 个基础模块 + 17 个可选模块。下表描述能力域与依赖关系，不展示价格、菜单数量或未经核实的商业承诺。') }}</p>
          <h3>{{ $t('基础模块（7）') }}</h3>
          <div class="table-wrap">
            <table>
              <thead><tr><th>key</th><th>{{ $t('名称') }}</th><th>{{ $t('能力说明') }}</th><th>{{ $t('依赖') }}</th></tr></thead>
              <tbody>
                <tr v-for="m in moduleBase" :key="m.key">
                  <td><code>{{ m.key }}</code></td>
                  <td>{{ m.name }}</td>
                  <td>{{ m.summary }}</td>
                  <td>{{ m.deps.length ? m.deps.join(', ') : '-' }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <h3>{{ $t('可选模块（17）') }}</h3>
          <div class="table-wrap">
            <table>
              <thead><tr><th>key</th><th>{{ $t('名称') }}</th><th>{{ $t('能力说明') }}</th><th>{{ $t('依赖') }}</th></tr></thead>
              <tbody>
                <tr v-for="m in moduleOptional" :key="m.key">
                  <td><code>{{ m.key }}</code></td>
                  <td>{{ m.name }}</td>
                  <td>{{ m.summary }}</td>
                  <td>{{ m.deps.join(', ') }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <p class="note">{{ $t('模块是否启用由租户模块状态和后端权限控制决定；前端菜单、接口、任务与工具应以模块绑定和后端校验为准。') }}</p>
        </section>

        <section id="business-logic" class="doc-section">
          <h2>{{ $t('3. 业务逻辑') }}</h2>
          <h3>{{ $t('统一入站处理') }}</h3>
          <ol class="doc-list">
            <li>{{ $t('接入层接收 SageX/Bridge Gateway、Webhook 回调或 WebEmbed 公开消息。') }}</li>
            <li>{{ $t('请求先经过身份与租户解析；识别码、账号或访客 token 无法证明身份时 fail-closed。') }}</li>
            <li>{{ $t('消息转换为 channelgw.IngestMessage 或等效事件结构，进入 InboxIngressService。') }}</li>
            <li>{{ $t('NormalizeInboundContract 统一字段，补齐 event_id、方向、发送者、会话键和内容哈希等关键信息。') }}</li>
            <li>{{ $t('消息写入 message_hub，收件箱投影更新到 inbox_conversations。') }}</li>
            <li>{{ $t('路由决策根据规则决定放行、丢弃、人工处理或后续 AI 处理；并非所有入站消息都会触发 AI。') }}</li>
          </ol>
          <h3>{{ $t('出站投递') }}</h3>
          <ol class="doc-list">
            <li>{{ $t('人工回复、AI 回复或系统动作生成出站消息，进入出站 outbox/消息投影。') }}</li>
            <li>{{ $t('Bridge/SageX 等 HTTP 客户端轮询 GET /api/channelbus/outbox 获取待投递消息。') }}</li>
            <li>{{ $t('客户端在执行平台发送前调用 POST /api/channelbus/outbox/commit 获取提交许可。') }}</li>
            <li>{{ $t('平台发送完成后调用 POST /api/channelbus/outbox/ack 或 gateway action=ack 回执 delivered/failed/unknown。') }}</li>
            <li>{{ $t('服务端根据 fence（tenant/platform/account/msg/conversation/claimed_at/push_attempts）校验 ack，避免过期或越权确认。') }}</li>
          </ol>
          <h3>{{ $t('WebEmbed 特殊逻辑') }}</h3>
          <p>{{ $t('WebEmbed 先创建/续接访客会话并签发 visitor_token。访客发送消息时写入 session_messages 作为聊天窗视图，同时报告到统一消息总线。聊天窗通过 GET messages?after_id=N 增量轮询消息；服务端对会话级操作校验 visitor_token 绑定的 channel、visitor、session。') }}</p>
        </section>

        <section id="data-flow" class="doc-section">
          <h2>{{ $t('4. 数据流向') }}</h2>
          <div class="flow-grid">
            <div class="flow-card">
              <h3>{{ $t('入站数据流') }}</h3>
              <pre><code>{{ $t('SageX / Bridge / Webhook / WebEmbed') }}
  -> {{ $t('接入鉴权与租户解析') }}
  -> {{ $t('协议归一 channelgw.IngestMessage') }}
  -> InboxIngressService.HandleIngressMessage/Batch
  -> NormalizeInboundContract
  -> message_hub
  -> inbox_conversations
  -> {{ $t('路由规则 / 人工收件箱 / 可选 AI 处理') }}</code></pre>
            </div>
            <div class="flow-card">
              <h3>{{ $t('出站数据流') }}</h3>
              <pre><code>{{ $t('人工/AI/系统生成回复') }}
  -> {{ $t('出站消息与投影记录') }}
  -> GET /api/channelbus/outbox (claim)
  -> POST /api/channelbus/outbox/commit (permit)
  -> {{ $t('客户端执行平台发送') }}
  -> POST /api/channelbus/outbox/ack (delivered/failed/unknown)
  -> {{ $t('服务端校验 fence 并更新投递状态') }}</code></pre>
            </div>
          </div>
          <h3>{{ $t('关键数据对象') }}</h3>
          <div class="table-wrap">
            <table>
              <thead><tr><th>{{ $t('对象') }}</th><th>{{ $t('作用') }}</th><th>{{ $t('说明') }}</th></tr></thead>
              <tbody>
                <tr><td><code>message_hub</code></td><td>{{ $t('统一消息落点') }}</td><td>{{ $t('各入站链路归一后的权威消息记录。') }}</td></tr>
                <tr><td><code>inbox_conversations</code></td><td>{{ $t('收件箱会话视图') }}</td><td>{{ $t('面向会话列表与工作台的投影视图。') }}</td></tr>
                <tr><td><code>session_messages</code></td><td>{{ $t('WebEmbed 聊天窗视图') }}</td><td>{{ $t('访客聊天窗口的消息视图，不替代 message_hub。') }}</td></tr>
                <tr><td><code>webhook_events</code></td><td>{{ $t('Webhook 可恢复队列') }}</td><td>{{ $t('Webhook 先落队列再异步适配，便于重试与恢复。') }}</td></tr>
              </tbody>
            </table>
          </div>
        </section>

        <section id="message-bus" class="doc-section">
          <h2>{{ $t('5. 消息总线机制') }}</h2>
          <p>{{ $t('消息总线的目标是把不同客户端协议收敛为统一入站语义。权威文档为 docs/architecture/MESSAGE_BUS.md；接口细节以当前 user-server 代码为准。') }}</p>
          <div class="table-wrap">
            <table>
              <thead><tr><th>{{ $t('链路') }}</th><th>{{ $t('入口') }}</th><th>{{ $t('认证/身份') }}</th><th>{{ $t('处理特点') }}</th></tr></thead>
              <tbody>
                <tr><td>SageX</td><td><code>POST /api/channelbus/gateway</code></td><td><code>X-Channel-Identify-Code</code></td><td>{{ $t('Android 端上报，action=report；按 event_id 返回 ack。') }}</td></tr>
                <tr><td>Bridge</td><td><code>POST /api/channelbus/gateway</code></td><td><code>X-Channel-Identify-Code</code></td><td>{{ $t('浏览器扩展上报入站，轮询 outbox，commit 后发送，最后 ack。') }}</td></tr>
                <tr><td>Webhook</td><td><code>POST /api/webhook/:channel/:account_id</code></td><td>{{ $t('渠道回调签名/账号绑定') }}</td><td>{{ $t('先写 webhook_events 可恢复队列，再异步适配为统一 ingress。') }}</td></tr>
                <tr><td>WebEmbed</td><td><code>POST /api/chat/public/sessions/:session_id/messages</code></td><td><code>X-Channel-Identify-Code</code> + <code>X-Chat-Visitor-Id</code> + <code>X-Chat-Visitor-Token</code></td><td>{{ $t('访客会话消息写入 session_messages，同时报告到 message_hub；聊天窗增量轮询。') }}</td></tr>
              </tbody>
            </table>
          </div>
          <h3>{{ $t('统一契约') }}</h3>
          <p>{{ $t('统一入站对象核心字段包括：event_id、channel、account_id、conversation_id、conversation_key、client_seq、occurred_at、sender_id、sender_name、sender_type、sender_avatar、content、msg_type、media_url、timestamp、is_group、group_id、group_name、content_hash、direction、history、extra。服务端会补齐缺失字段并执行归一化。') }}</p>
          <h3>{{ $t('可靠性与边界') }}</h3>
          <ul class="doc-list">
            <li>{{ $t('出站传输使用 HTTP 轮询 + ack，不使用 WebSocket/SSE 作为渠道下行。') }}</li>
            <li>{{ $t('Gateway report 按单条事件返回 accepted/duplicate/retry/rejected；客户端应按 event_id 处理。') }}</li>
            <li>{{ $t('Bridge outbox ack 支持 delivered/failed/unknown；unknown 不等同 delivered。') }}</li>
            <li>{{ $t('身份解析失败、租户不匹配、账号歧义或 fence 不匹配应被拒绝。') }}</li>
            <li>{{ $t('外部模型、Webhook 平台、浏览器站点等数据流向取决于客户配置，官网不应宣称所有部署形态都零外发。') }}</li>
          </ul>
        </section>

        <section id="message-api" class="doc-section">
          <h2>{{ $t('6. 消息总线 API') }}</h2>
          <p>{{ $t('以下示例使用占位值，仅用于说明字段形状。生产环境请使用真实账号绑定的识别码，并通过 HTTPS 传输。不要在 URL、日志或前端示例中暴露真实凭据。') }}</p>

          <h3>{{ $t('6.1 Gateway 上报') }}</h3>
          <p><code>POST /api/channelbus/gateway</code></p>
          <pre><code>POST /api/channelbus/gateway
X-Channel-Identify-Code: &lt;identify_code&gt;
Content-Type: application/json

{
  "action": "report",
  "schema_version": "hivemtk.channel.v1",
  "channel": "wxwork",
  "account_id": "acc_123",
  "messages": [
    {
      "event_id": "evt_001",
      "conversation_id": "conv_001",
      "sender_id": "cust_001",
      "sender_name": "张三",
      "sender_type": "customer",
      "msg_type": "text",
      "content": "你好",
      "timestamp": 1760000000000
    }
  ]
}</code></pre>
          <pre><code>{
  "schema_version": "hivemtk.channel.v1",
  "status": "ok",
  "acks": [
    { "event_id": "evt_001", "status": "accepted" }
  ],
  "server_time": 1760000000100
}</code></pre>

          <h3>{{ $t('6.2 Bridge Outbox 轮询') }}</h3>
          <p><code>GET /api/channelbus/outbox?channel=wxwork&amp;account_id=acc_123&amp;delivery_protocol=4&amp;limit=50</code></p>
          <pre><code>{
  "status": "ok",
  "messages": [
    {
      "tenant_id": 1,
      "platform": "wxwork",
      "account_id": "acc_123",
      "msg_id": "msg_001",
      "conversation_id": "conv_001",
      "msg_type": "text",
      "content": "已收到您的消息",
      "is_ai_reply": false,
      "claimed_at": "2026-12-02T12:00:00Z",
      "push_attempts": 1
    }
  ]
}</code></pre>

          <h3>{{ $t('6.3 Bridge Outbox Commit Permit') }}</h3>
          <p><code>POST /api/channelbus/outbox/commit?channel=wxwork&amp;account_id=acc_123</code></p>
          <pre><code>{
  "v": 4,
  "tenant_id": 1,
  "platform": "wxwork",
  "account_id": "acc_123",
  "msg_id": "msg_001",
  "conversation_id": "conv_001",
  "claimed_at": "2026-12-02T12:00:00Z",
  "push_attempts": 1
}</code></pre>
          <pre><code>{
  "code": 0,
  "message": "ok",
  "data": { "granted": true }
}</code></pre>

          <h3>{{ $t('6.4 Bridge Outbox Ack') }}</h3>
          <p><code>POST /api/channelbus/outbox/ack?channel=wxwork&amp;account_id=acc_123</code></p>
          <pre><code>{
  "v": 4,
  "items": [
    {
      "tenant_id": 1,
      "platform": "wxwork",
      "account_id": "acc_123",
      "msg_id": "msg_001",
      "conversation_id": "conv_001",
      "claimed_at": "2026-12-02T12:00:00Z",
      "push_attempts": 1,
      "status": "delivered"
    }
  ]
}</code></pre>
          <pre><code>{
  "status": "ok",
  "affected_count": 1,
  "acked_items_count": 1,
  "failed_items_count": 0,
  "unknown_items_count": 0,
  "duplicate_count": 0,
  "not_found_count": 0,
  "not_in_scope_count": 0,
  "items": []
}</code></pre>

          <h3>{{ $t('6.5 WebEmbed 访客消息') }}</h3>
          <p><code>POST /api/chat/public/sessions/:session_id/messages</code></p>
          <pre><code>POST /api/chat/public/sessions/sess_001/messages
X-Channel-Identify-Code: &lt;identify_code&gt;
X-Chat-Visitor-Id: visitor_001
X-Chat-Visitor-Token: &lt;visitor_token&gt;
Content-Type: application/json

{
  "content": "请介绍一下产品部署方式",
  "content_type": "text"
}</code></pre>
          <p><code>GET /api/chat/public/sessions/:session_id/messages?after_id=123</code></p>
          <pre><code>{
  "code": 0,
  "message": "ok",
  "data": {
    "list": [],
    "total": 0
  }
}</code></pre>
          <p class="note">{{ $t('WebEmbed 增量轮询单次最多返回 50 条；分页读取 page_size 最大 200。访客 token 由开会话接口签发，并绑定 channel、visitor、session。') }}</p>
        </section>
      </div>
    </main>
  </div>
</template>

<style scoped>
.docs-layout { display: flex; min-height: calc(100vh - 64px); background: var(--bg); }
.docs-sidebar { width: 260px; flex-shrink: 0; border-right: 1px solid var(--border); background: var(--bg-card); position: sticky; top: 64px; height: calc(100vh - 64px); overflow-y: auto; }
.sidebar-inner { padding: 24px 16px; }
.sidebar-group { margin-bottom: 20px; }
.sidebar-group-title { font-size: 0.72rem; font-weight: 700; text-transform: uppercase; letter-spacing: 0.08em; color: var(--muted); padding: 0 12px; margin-bottom: 6px; }
.sidebar-link { display: block; padding: 7px 12px; font-size: 0.86rem; color: var(--text-secondary); border-radius: var(--radius-sm); transition: all 0.2s; text-decoration: none; margin-bottom: 2px; }
.sidebar-link:hover { color: var(--text); background: rgba(255,255,255,0.04); }
.sidebar-link.active { color: var(--primary); background: var(--primary-soft); font-weight: 600; }
.mobile-nav-toggle { display: none; position: fixed; bottom: 20px; right: 20px; z-index: 100; padding: 10px 20px; background: var(--primary); color: #fff; border: none; border-radius: 100px; font-weight: 600; font-size: 0.85rem; box-shadow: var(--shadow-primary); cursor: pointer; }
.docs-main { flex: 1; min-width: 0; padding: 40px 48px 80px; }
.docs-content { max-width: 980px; margin: 0 auto; }
.docs-hero { margin-bottom: 40px; padding-bottom: 28px; border-bottom: 1px solid var(--border); }
.docs-kicker { font-size: 0.78rem; font-weight: 700; color: var(--primary); letter-spacing: 0.08em; text-transform: uppercase; margin-bottom: 10px; }
.docs-hero h1 { font-family: var(--font-display); font-size: clamp(1.8rem, 4vw, 2.8rem); line-height: 1.2; margin-bottom: 14px; }
.docs-lead { color: var(--text-secondary); line-height: 1.8; font-size: 1rem; }
.doc-section { padding: 40px 0; border-bottom: 1px solid var(--border); scroll-margin-top: 80px; }
.doc-section:last-child { border-bottom: none; }
.doc-section h2 { font-family: var(--font-display); font-size: 1.7rem; margin-bottom: 16px; padding-bottom: 10px; border-bottom: 2px solid var(--primary-soft); }
.doc-section h3 { font-size: 1.08rem; margin: 28px 0 12px; color: var(--text); }
.doc-section p { color: var(--text-secondary); line-height: 1.8; margin-bottom: 12px; font-size: 0.95rem; }
.doc-list { color: var(--text-secondary); line-height: 1.8; padding-left: 20px; margin: 0 0 16px; font-size: 0.95rem; }
.doc-list li { margin-bottom: 8px; }
.table-wrap { overflow-x: auto; margin: 12px 0 18px; border: 1px solid var(--border); border-radius: var(--radius-sm); }
table { width: 100%; border-collapse: collapse; font-size: 0.88rem; }
th, td { padding: 10px 14px; text-align: left; border-bottom: 1px solid var(--border); vertical-align: top; }
th { background: rgba(255,255,255,0.03); color: var(--text); font-weight: 600; font-size: 0.8rem; white-space: nowrap; }
td { color: var(--text-secondary); }
tr:last-child td { border-bottom: none; }
pre { background: #0d1117; border: 1px solid var(--border); border-radius: var(--radius-sm); padding: 18px; overflow-x: auto; margin: 12px 0 18px; }
pre code { font-family: var(--font-mono); font-size: 0.8rem; line-height: 1.7; color: #c9d1d9; background: none; padding: 0; }
code { font-family: var(--font-mono); font-size: 0.84em; background: rgba(255,255,255,0.06); padding: 2px 6px; border-radius: 4px; color: var(--primary-light, var(--primary)); }
.note { font-size: 0.86rem; color: var(--text-secondary); background: var(--primary-soft); padding: 12px 16px; border-radius: var(--radius-sm); border-left: 3px solid var(--primary); margin: 16px 0; }
.arch-cards { display: grid; grid-template-columns: repeat(auto-fit, minmax(160px, 1fr)); gap: 12px; margin: 16px 0 8px; }
.arch-card { padding: 14px; background: var(--bg-card); border: 1px solid var(--border); border-radius: var(--radius-sm); }
.arch-card-title { font-weight: 700; color: var(--text); margin-bottom: 6px; font-family: var(--font-mono); font-size: 0.88rem; }
.arch-card p { margin: 0; font-size: 0.84rem; line-height: 1.6; }
.flow-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(280px, 1fr)); gap: 16px; margin: 12px 0 18px; }
.flow-card { background: var(--bg-card); border: 1px solid var(--border); border-radius: var(--radius-sm); padding: 16px; }
.flow-card h3 { margin-top: 0; }
.flow-card pre { margin: 0; }
@media (max-width: 960px) {
  .docs-sidebar { position: fixed; left: 0; top: 64px; bottom: 0; z-index: 90; transform: translateX(-100%); transition: transform 0.3s; width: 280px; }
  .docs-sidebar.open { transform: translateX(0); }
  .mobile-nav-toggle { display: block; }
  .docs-main { padding: 28px 20px 80px; }
}
</style>
