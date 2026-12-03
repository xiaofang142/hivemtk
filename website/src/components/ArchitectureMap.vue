<script setup>
const backendLayers = [
  { name: 'Router', title: '路由层', detail: 'API 入口与中间件装配' },
  { name: 'Controller', title: '控制层', detail: '请求解析、身份与租户校验' },
  { name: 'Service', title: '服务层', detail: '统一消息总线、业务编排与模块能力', core: true },
  { name: 'Repository', title: '仓储层', detail: '数据读写与持久化访问' },
  { name: 'Model', title: '模型层', detail: '领域模型、表映射与模块注册' },
]
</script>

<template>
  <figure class="architecture-map" :aria-label="$t('多层级系统架构图')">
    <div class="map-band">
      <div class="band-heading"><span>01</span><h3>{{ $t('接入与工作台') }}</h3></div>
      <div class="client-nodes">
        <div><strong>user-web</strong><small>{{ $t('运营管理与人工收件箱') }}</small></div>
        <div><strong>SageX / Bridge</strong><small>{{ $t('移动端与浏览器渠道') }}</small></div>
        <div><strong>WebEmbed</strong><small>{{ $t('网站访客聊天窗') }}</small></div>
        <div><strong>Webhook</strong><small>{{ $t('渠道事件回调') }}</small></div>
      </div>
    </div>
    <div class="map-connector"><svg viewBox="0 0 24 30" aria-hidden="true"><path d="M12 1v25m-6-6 6 6 6-6" /></svg><span>HTTP API</span></div>
    <div class="map-band backend-band">
      <div class="band-heading"><span>02</span><h3>{{ $t('用户端后端') }}</h3><code>user-server</code></div>
      <ol class="backend-layers">
        <li v-for="(layer, index) in backendLayers" :key="layer.name" :class="{ 'service-layer': layer.core }">
          <div class="backend-node"><code>{{ layer.name }}</code><strong>{{ $t(layer.title) }}</strong><span>{{ $t(layer.detail) }}</span></div>
          <svg v-if="index < backendLayers.length - 1" class="layer-arrow" viewBox="0 0 24 22" aria-hidden="true"><path d="M12 0v18m-5-5 5 5 5-5" /></svg>
        </li>
      </ol>
    </div>
    <div class="map-connector"><svg viewBox="0 0 24 30" aria-hidden="true"><path d="M12 1v25m-6-6 6 6 6-6" /></svg><span>{{ $t('持久化与配置连接') }}</span></div>
    <div class="map-band">
      <div class="band-heading"><span>03</span><h3>{{ $t('数据与连接服务') }}</h3></div>
      <div class="storage-nodes">
        <div><strong>PostgreSQL</strong><small>{{ $t('业务数据、消息与会话') }}</small></div>
        <div><strong>Redis</strong><small>{{ $t('按部署配置启用') }}</small></div>
        <div class="optional-node"><strong>{{ $t('外部模型与渠道') }}</strong><small>{{ $t('由客户配置决定') }}</small></div>
      </div>
    </div>
    <figcaption>{{ $t('箭头表示请求与数据访问方向；外部模型和渠道仅通过已配置的连接器访问。') }}</figcaption>
  </figure>
</template>

<style scoped>
.architecture-map { margin: 28px 0 0; padding: clamp(16px, 3vw, 30px); border: 1px solid var(--border); border-radius: 20px; background: var(--bg-surface); }
.map-band { display: grid; grid-template-columns: 160px minmax(0, 1fr); gap: 20px; align-items: center; }
.band-heading { min-width: 0; }
.band-heading > span { font: 0.75rem var(--font-mono); color: var(--primary); }
.band-heading h3 { margin: 5px 0; font-size: 1rem; }
.band-heading > code { color: var(--text-muted); font-size: 0.76rem; }
.client-nodes, .storage-nodes { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; }
.storage-nodes { grid-template-columns: repeat(3, minmax(0, 1fr)); }
.client-nodes > div, .storage-nodes > div { min-width: 0; border: 1px solid var(--border); border-radius: 10px; padding: 13px; background: var(--bg-base); }
.architecture-map strong, .architecture-map small { display: block; overflow-wrap: anywhere; }
.architecture-map strong { font-size: 0.86rem; }
.architecture-map small { margin-top: 5px; font-size: 0.76rem; color: var(--text-soft); line-height: 1.6; }
.storage-nodes .optional-node { border-style: dashed; }
.map-connector { display: flex; justify-content: center; align-items: center; gap: 10px; padding: 10px 0; color: var(--text-muted); font-size: 0.72rem; }
svg { fill: none; stroke: var(--primary); stroke-width: 1.6; flex-shrink: 0; }
.map-connector svg { width: 24px; height: 30px; }
.backend-layers { margin: 0; padding: 0; list-style: none; }
.backend-layers li { display: flex; flex-direction: column; align-items: center; }
.backend-node { width: 100%; box-sizing: border-box; display: grid; grid-template-columns: 110px 76px minmax(0, 1fr); align-items: center; gap: 12px; padding: 12px 16px; border: 1px solid var(--border); border-radius: 10px; background: var(--bg-base); }
.backend-node code { direction: ltr; text-align: start; font-size: 0.78rem; color: var(--primary); }
.backend-node span { font-size: 0.78rem; line-height: 1.6; color: var(--text-soft); overflow-wrap: anywhere; }
.service-layer .backend-node { background: var(--primary-soft); border-color: var(--primary); }
.layer-arrow { width: 24px; height: 22px; }
figcaption { margin-top: 22px; padding-top: 14px; border-top: 1px solid var(--border); color: var(--text-soft); font-size: 0.78rem; line-height: 1.7; }
@media (max-width: 760px) {
  .map-band { grid-template-columns: minmax(0, 1fr); gap: 12px; }
  .band-heading { display: flex; flex-wrap: wrap; align-items: baseline; gap: 10px; }
  .band-heading h3 { margin: 0; }
  .backend-node { grid-template-columns: 100px minmax(0, 1fr); gap: 6px 10px; padding: 12px; }
  .backend-node span { grid-column: 1 / -1; }
  .storage-nodes { grid-template-columns: minmax(0, 1fr); }
}
</style>
