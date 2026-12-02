<script setup>
const layers = [
  {
    id: 'L1',
    name: '路由层',
    desc: 'Router / 入口装配',
    items: [
      { t: 'SageX / Bridge Gateway', s: 'POST /api/bridge/gateway' },
      { t: 'Webhook 回调', s: 'POST /api/webhook/:channel/:account_id' },
      { t: 'WebEmbed 访客消息', s: 'POST /api/chat/public/sessions/:session_id/messages' },
      { t: '管理端与业务 API', s: 'Vue user-web + /api/*' },
    ],
    note: '入口协议不同，统一归一为 channelgw.IngestMessage',
  },
  {
    id: 'L2',
    name: '控制层',
    desc: 'Controller / Bridge HTTP',
    items: [
      { t: '路由装配', s: 'internal/router' },
      { t: '参数解析与响应', s: 'internal/controller' },
      { t: '身份与租户校验', s: 'IdentifyCode / visitor_token / middleware' },
    ],
    note: '业务 Controller 位于 internal/controller；Bridge HTTP 入口位于 internal/bridge。',
  },
  {
    id: 'L3',
    name: '服务层',
    desc: '业务编排与消息总线',
    core: true,
    items: [
      { t: '入站归一', s: 'NormalizeInboundContract' },
      { t: '统一入口', s: 'InboxIngressService.HandleIngressMessage/Batch' },
      { t: '路由决策', s: '规则路由 / 人工 / 可选 AI 处理' },
      { t: '出站编排', s: 'Outbox claim / ACK; commit: no HTTP route' },
    ],
    note: 'message_hub 是统一消息落点，inbox_conversations 是收件箱视图',
  },
  {
    id: 'L4',
    name: '仓储层',
    desc: 'Repository / 数据访问',
    items: [
      { t: '消息持久化', s: 'message_hub / inbox_conversations' },
      { t: 'Webhook 队列', s: 'webhook_events' },
      { t: '访客会话视图', s: 'session_messages / customer_sessions' },
    ],
    note: 'Repository 负责数据访问，不承载业务规则',
  },
  {
    id: 'L5',
    name: '模型与基础设施',
    desc: 'Model / PostgreSQL / Redis / 可选外部服务',
    items: [
      { t: '数据模型', s: 'internal/model' },
      { t: 'PostgreSQL', s: '业务数据与消息存储' },
      { t: 'Redis / 配置服务', s: '按部署配置启用' },
      { t: '外部模型与渠道', s: '由客户配置决定' },
    ],
    note: '外部数据流向取决于部署和连接器配置',
  },
]
</script>

<template>
  <section class="arch" id="architecture">
    <div class="container">
      <header class="arch-head">
        <div class="head-meta">
          <span class="tag-line">{{ $t('架构模块') }}</span>
          <span class="head-counter">
            <span class="counter-num">05</span>
            <span class="counter-label">{{ $t('层后端职责') }}</span>
          </span>
        </div>
        <h2 class="arch-title">
          <span>{{ $t('从接入到投递，') }}</span>
          <span class="ink-mark">{{ $t('以消息总线为核心') }}</span>
        </h2>
        <p class="arch-subtitle">{{ $t('基于当前 user-server 五层架构与 MESSAGE_BUS.md 整理，展示 HiveMTK 用户端的真实模块边界与消息处理路径。') }}</p>
      </header>

      <div class="arch-stack">
        <article v-for="(layer, idx) in layers" :key="layer.id" class="layer" :class="{ core: layer.core }">
          <div class="layer-index">
            <span class="layer-id">{{ layer.id }}</span>
            <span v-if="idx < layers.length - 1" class="layer-line" />
          </div>
          <div class="layer-body">
            <div class="layer-header">
              <div>
                <h3 class="layer-name">{{ $t(layer.name) }}</h3>
                <p class="layer-desc">{{ $t(layer.desc) }}</p>
              </div>
              <span v-if="layer.core" class="core-badge">{{ $t('核心链路') }}</span>
            </div>
            <div class="layer-items">
              <div v-for="it in layer.items" :key="it.t" class="layer-item">
                <div class="item-title">{{ $t(it.t) }}</div>
                <div class="item-src">{{ it.s }}</div>
              </div>
            </div>
            <p class="layer-note">{{ $t(layer.note) }}</p>
          </div>
        </article>
      </div>
    </div>
  </section>
</template>

<style scoped>
.arch { padding: 96px 0; background: var(--bg); }
.arch-head { margin-bottom: 36px; }
.head-meta { display: flex; align-items: center; gap: 12px; margin-bottom: 14px; }
.tag-line { font-size: 0.76rem; font-weight: 700; letter-spacing: 0.08em; text-transform: uppercase; color: var(--primary); }
.head-counter { display: inline-flex; align-items: baseline; gap: 6px; color: var(--muted); font-size: 0.78rem; }
.counter-num { font-family: var(--font-mono); font-size: 1rem; color: var(--text); font-weight: 700; }
.arch-title { font-family: var(--font-display); font-size: clamp(1.8rem, 4vw, 3rem); line-height: 1.2; margin-bottom: 12px; }
.ink-mark { color: var(--primary); }
.arch-subtitle { color: var(--text-secondary); line-height: 1.8; max-width: 760px; }
.arch-stack { display: flex; flex-direction: column; gap: 14px; }
.layer { display: grid; grid-template-columns: 72px 1fr; gap: 16px; align-items: stretch; }
.layer-index { display: flex; flex-direction: column; align-items: center; }
.layer-id { width: 44px; height: 44px; border-radius: 12px; display: grid; place-items: center; font-family: var(--font-mono); font-weight: 700; background: rgba(255,255,255,0.04); border: 1px solid var(--border); color: var(--text); }
.layer-line { flex: 1; width: 1px; background: var(--border); margin-top: 10px; }
.layer-body { background: var(--bg-card); border: 1px solid var(--border); border-radius: 16px; padding: 20px; }
.layer.core .layer-body { border-color: rgba(var(--primary-rgb, 99,102,241), 0.35); box-shadow: 0 0 0 1px rgba(var(--primary-rgb, 99,102,241), 0.08) inset; }
.layer-header { display: flex; justify-content: space-between; gap: 12px; align-items: flex-start; margin-bottom: 14px; }
.layer-name { font-size: 1.1rem; margin: 0 0 4px; }
.layer-desc { margin: 0; color: var(--text-secondary); font-size: 0.9rem; }
.core-badge { font-size: 0.72rem; font-weight: 700; color: var(--primary); background: var(--primary-soft); padding: 6px 10px; border-radius: 999px; white-space: nowrap; }
.layer-items { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 10px; }
.layer-item { padding: 12px; border-radius: 12px; background: rgba(255,255,255,0.02); border: 1px solid rgba(255,255,255,0.04); }
.item-title { font-size: 0.88rem; color: var(--text); font-weight: 600; margin-bottom: 4px; }
.item-src { font-family: var(--font-mono); font-size: 0.74rem; color: var(--muted); line-height: 1.5; word-break: break-word; }
.layer-note { margin: 14px 0 0; font-size: 0.84rem; color: var(--text-secondary); }
@media (max-width: 720px) { .layer { grid-template-columns: 1fr; } .layer-index { flex-direction: row; justify-content: flex-start; } .layer-line { display: none; } }
</style>
