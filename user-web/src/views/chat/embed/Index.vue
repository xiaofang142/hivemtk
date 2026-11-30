<template>
  <div class="embed-chat-window">
    <ChatWindow
      v-if="loaded"
      :key="widgetKey"
      :channel-id="channelId"
      :channel-title="channelTitle"
      :widget-color="widgetColor"
      :source="source"
      :card-id="cardId"
      :initial-welcome="welcomeMessage"
      fullscreen
      @close="onClose"
    />
    <div
      v-else-if="closed"
      class="closed-container"
    >
      <p>{{ $t('会话已结束') }}</p>
    </div>
    <div
      v-else
      class="loading-container"
    >
      <div class="loading-spinner" />
      <p>正在加载...</p>
    </div>
  </div>
</template>

<script setup>
import i18n from '@/i18n'

import { computed, ref, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import ChatWindow from './ChatWindow.vue'

const route = useRoute()

// 路由参数/query 直接 computed 响应式读取：同文档 hash 导航（/chat/embed/A → /chat/embed/B）
// 组件复用时 onMounted 不再重跑，旧实现会把上一渠道的 channelId 残留进新页面
// （2026-11-10 J 轮 r5 实证：/chat/embed/uit 显示「渠道未配置或不可用: default」）。
// 不回落 'default'：后端已删除 default 回落（漏填直接拒绝）。
// 前端还塞 'default' 只会让请求带着一个不存在的渠道去撞 401/404，
// 错误信息离真正原因（URL 里没有 channel_ref）很远。
const channelId = computed(() => {
  const param = (route.params.channel_ref || route.params.app_key || '').toString().trim();
  return param
})
const channelTitle = computed(() => String(route.query.title || '在线客服'))
const widgetColor = computed(() => String(route.query.color || '#1989fa'))
const source = computed(() => String(route.query.source || ''))
const cardId = computed(() => String(route.query.card_id || ''))
// N-20：welcome/lang 经 URL query 生效（原 mcw-config 死协议承诺的三项配置）
const welcomeMessage = computed(() => String(route.query.welcome || ''))
const embedLang = computed(() => String(route.query.lang || ''))
// 渠道标识/配置任一变化整体重挂 ChatWindow：openSession 只在挂载时触发，
// key 变化才能让新渠道拿到干净会话，而不是复用旧渠道的会话态。
const widgetKey = computed(() => [channelId.value, channelTitle.value, widgetColor.value, source.value, cardId.value].join('|'))

const loaded = ref(false)
const closed = ref(false)

// 目标 origin 推导（2026-11-15 审计 L8 收紧）：mcwParent 协商参数只在其 origin
// 与宿主（document.referrer）一致时才被采纳——否则诱导访客打开
// ?mcwParent=https://evil.com 就能把 close/unread 事件定向投递到第三方。
// 采纳不了时回退 referrer origin；referrer 也没有（独立打开，无父窗口，本就无需
// 通知宿主）返回空串，调用方据此跳过 postMessage——绝不用 '*' 兜底（P3-4/P3-22）。
const resolveWidgetParentOrigin = () => {
  var refOrigin = ''
  try { refOrigin = new URL(document.referrer).origin } catch { /* referrer 无效：保持空串（refOrigin 初始值已是 ''，重复赋值属无效赋值） */ }
  var q = new URLSearchParams(window.location.search).get('mcwParent')
    || new URLSearchParams((window.location.hash.split('?')[1] || '')).get('mcwParent')
  if (q) {
    try {
      var qOrigin = new URL(q).origin
      if (refOrigin && qOrigin === refOrigin) return qOrigin
    } catch { /* fallthrough */ }
  }
  return refOrigin
}

const onClose = () => {
  try {
    if (window.parent && window.parent !== window) {
      // N-6③：目标 origin 推导（mcwParent 协商参数 → referrer 回退），消除 '*' 通配；
      // origin 推导不出来时直接不投递（fail-closed），绝不落 '*'
      var targetOrigin = resolveWidgetParentOrigin()
      if (targetOrigin) window.parent.postMessage({ type: 'chat-widget-close' }, targetOrigin)
    }
  } catch { /* 忽略：清理/存储/恢复类 best-effort 操作 */ }
  // 嵌入场景由宿主页面收起 iframe；独立打开时展示已结束态，不再跳到 404 页
  closed.value = true
  loaded.value = false
}

onMounted(() => {
  loaded.value = true
  // N-20：lang 覆盖（embed 独立 i18n 实例，非空才切，i18n 内部对未知 locale 回退）
  if (embedLang.value) {
    try { i18n.global.locale.value = embedLang.value } catch { /* 非法 locale 忽略 */ }
  }
})
</script>

<style>
html, body, #app {
  margin: 0;
  padding: 0;
  height: 100%;
  overflow: hidden;
  background: #fff;
}
</style>

<style scoped>
.embed-chat-window {
  height: 100vh;
  background: #fff;
}
.loading-container {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  height: 100%;
  color: #909399;
  font-size: 14px;
}
.closed-container {
  display: flex;
  align-items: center;
  justify-content: center;
  height: 100%;
  color: #909399;
  font-size: 14px;
}
.loading-spinner {
  width: 32px;
  height: 32px;
  border: 3px solid #f0f0f0;
  border-top-color: #1989fa;
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
  margin-bottom: 12px;
}
@keyframes spin {
  to { transform: rotate(360deg); }
}
</style>

