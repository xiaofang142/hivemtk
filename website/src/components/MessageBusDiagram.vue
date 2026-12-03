<script setup>
const inboundSteps = [
  { title: '身份与租户解析', detail: '识别码、渠道账号或访客令牌' },
  { title: '统一入站与协议归一', code: 'InboxIngressService', detail: '统一事件标识、会话键与消息内容' },
  { title: '统一消息存储', code: 'message_hub', core: true, detail: '归一后的权威消息记录' },
  { title: '收件箱会话视图', code: 'inbox_conversations', detail: '路由规则 · 人工处理 · 可选 AI' },
]
const outboundSteps = [
  { title: '人工、AI 或系统回复', code: 'outbox', detail: '写入出站消息与投影' },
  { title: '客户端领取', code: 'GET /api/bridge/outbox', detail: '领取凭据绑定租户、账号与投递次数' },
  { title: '发送许可边界', code: 'commit', detail: '尚未注册 HTTP 路由', unavailable: true },
  { title: '投递结果回执', code: 'POST /api/bridge/outbox/ack', detail: 'delivered / failed / unknown' },
  { title: '校验并更新状态', code: 'fence', detail: '拒绝过期、越权或不匹配的确认' },
]
</script>

<template>
  <figure class="bus-diagram" :aria-label="$t('消息总线数据流向图')">
    <div class="bus-lanes">
      <div class="bus-lane">
        <div class="lane-heading"><span>IN</span><h3>{{ $t('入站数据流') }}</h3></div>
        <div class="ingress-sources"><span>SageX</span><span>Bridge</span><span>Webhook</span><span>WebEmbed</span></div>
        <svg class="flow-arrow" viewBox="0 0 24 26" aria-hidden="true"><path d="M12 0v22m-5-5 5 5 5-5" /></svg>
        <ol class="flow-steps">
          <li v-for="(step, index) in inboundSteps" :key="step.title">
            <div class="flow-node" :class="{ 'hub-node': step.core }"><strong>{{ $t(step.title) }}</strong><code v-if="step.code">{{ step.code }}</code><p>{{ $t(step.detail) }}</p></div>
            <svg v-if="index < inboundSteps.length - 1" class="flow-arrow" viewBox="0 0 24 26" aria-hidden="true"><path d="M12 0v22m-5-5 5 5 5-5" /></svg>
          </li>
        </ol>
        <div class="side-views"><p><code>webhook_events</code><span>{{ $t('Webhook 先入队，支持异步恢复') }}</span></p><p><code>session_messages</code><span>{{ $t('WebEmbed 独立聊天视图与增量轮询') }}</span></p></div>
      </div>
      <div class="bus-lane outbound-lane">
        <div class="lane-heading"><span>OUT</span><h3>{{ $t('出站与回执') }}</h3></div>
        <ol class="flow-steps">
          <li v-for="(step, index) in outboundSteps" :key="step.title">
            <div class="flow-node" :class="{ 'unavailable-node': step.unavailable }"><strong>{{ $t(step.title) }}</strong><code>{{ step.code }}</code><p>{{ $t(step.detail) }}</p></div>
            <svg v-if="index < outboundSteps.length - 1" class="flow-arrow" :class="{ 'boundary-arrow': step.unavailable || outboundSteps[index + 1].unavailable }" viewBox="0 0 24 26" aria-hidden="true"><path d="M12 0v22m-5-5 5 5 5-5" /></svg>
          </li>
        </ol>
        <p class="permit-boundary">{{ $t('虚线表示未接通的许可环节；接入客户端发送前，须先完成许可接口装配与验证。') }}</p>
      </div>
    </div>
    <figcaption>{{ $t('入站处理与出站回执使用独立路径；unknown 表示结果未知，不能作为投递成功。') }}</figcaption>
  </figure>
</template>

<style scoped>
.bus-diagram { margin: 28px 0 0; padding: clamp(16px, 3vw, 30px); border: 1px solid var(--border); border-radius: 20px; background: var(--bg-surface); }
.bus-lanes { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: clamp(18px, 4vw, 48px); }
.bus-lane { min-width: 0; display: flex; flex-direction: column; align-items: center; }
.lane-heading { width: 100%; display: flex; gap: 12px; align-items: center; margin-bottom: 18px; }
.lane-heading > span { font: 0.75rem var(--font-mono); color: var(--primary); padding: 5px 8px; background: var(--primary-soft); border-radius: 5px; direction: ltr; }
.lane-heading h3 { margin: 0; font-size: 1rem; }
.ingress-sources { width: 100%; display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
.ingress-sources span { padding: 10px 6px; text-align: center; background: var(--bg-base); border: 1px solid var(--border); border-radius: 8px; font: 0.76rem var(--font-mono); overflow-wrap: anywhere; }
.flow-steps { width: 100%; margin: 0; padding: 0; list-style: none; }
.flow-steps li { display: flex; flex-direction: column; align-items: center; }
.flow-node { box-sizing: border-box; width: 100%; padding: 14px 16px; background: var(--bg-base); border: 1px solid var(--border); border-radius: 10px; }
.flow-node strong { display: block; font-size: 0.88rem; }
.flow-node code { display: block; margin-top: 7px; color: var(--primary); font: 0.74rem var(--font-mono); overflow-wrap: anywhere; direction: ltr; text-align: start; }
.flow-node p { margin: 7px 0 0; color: var(--text-soft); font-size: 0.78rem; line-height: 1.7; overflow-wrap: anywhere; }
.hub-node { background: var(--primary-soft); border-color: var(--primary); }
.unavailable-node { border: 1px dashed var(--text-muted); }
.unavailable-node p { font-weight: 600; color: var(--text); }
.flow-arrow { display: block; width: 24px; height: 26px; fill: none; stroke: var(--primary); stroke-width: 1.6; flex-shrink: 0; }
.boundary-arrow { stroke: var(--text-muted); stroke-dasharray: 3 3; }
.side-views { width: 100%; margin-top: 18px; border-inline-start: 2px solid var(--border); padding-inline-start: 12px; box-sizing: border-box; }
.side-views p { margin: 0 0 10px; }
.side-views code, .side-views span { display: block; font-size: 0.73rem; line-height: 1.7; overflow-wrap: anywhere; }
.side-views code { direction: ltr; }
.side-views span, .permit-boundary { color: var(--text-soft); }
.permit-boundary { margin: 16px 0 0; font-size: 0.78rem; line-height: 1.8; }
figcaption { margin-top: 22px; padding-top: 14px; border-top: 1px solid var(--border); color: var(--text-soft); font-size: 0.78rem; line-height: 1.7; }
@media (max-width: 640px) { .bus-lanes { grid-template-columns: minmax(0, 1fr); gap: 30px; } .outbound-lane { border-top: 1px solid var(--border); padding-top: 24px; } }
</style>
