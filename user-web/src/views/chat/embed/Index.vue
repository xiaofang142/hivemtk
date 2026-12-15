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
      <button
        v-if="channelId"
        type="button"
        @click="reopen"
      >
        {{ $t('开始对话吧') }}
      </button>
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

import { computed, ref, watch, onUnmounted } from 'vue'
import { useRoute } from 'vue-router'
import ChatWindow from './ChatWindow.vue'

const route = useRoute()

const channelId = computed(() => String(route.params.channel_ref || route.params.app_key || '').trim())
const channelTitle = computed(() => String(route.query.title || '在线客服'))
const widgetColor = computed(() => String(route.query.color || '#1989fa'))
const source = computed(() => String(route.query.source || ''))
const cardId = computed(() => String(route.query.card_id || ''))
const welcomeMessage = computed(() => String(route.query.welcome || ''))
const embedLang = computed(() => String(route.query.lang || ''))
const widgetKey = computed(() => JSON.stringify([channelId.value, channelTitle.value, widgetColor.value, source.value, cardId.value, welcomeMessage.value]))

const loaded = ref(false)
const closed = ref(false)

const resolveWidgetParentOrigin = () => {
  let refOrigin
  try { refOrigin = new URL(document.referrer).origin } catch { return '' }
  var q = new URLSearchParams(window.location.search).get('mcwParent')
    || new URLSearchParams((window.location.hash.split('?')[1] || '')).get('mcwParent')
  if (q) {
    try {
      var qOrigin = new URL(q).origin
      if (refOrigin && qOrigin === refOrigin) return qOrigin
    } catch { return refOrigin }
  }
  return refOrigin
}

const onClose = () => {
  closed.value = true
  loaded.value = false
  try {
    if (window.parent && window.parent !== window) {
      var targetOrigin = resolveWidgetParentOrigin()
      if (targetOrigin) window.parent.postMessage({ type: 'chat-widget-close' }, targetOrigin)
    }
  } catch { return }
}

const reopen = () => {
  closed.value = false
  loaded.value = true
}
const originalLocale = i18n.global.locale.value
watch(widgetKey, reopen, { immediate: true })
watch(embedLang, lang => {
  const requested = lang.split('-')[0].toLowerCase()
  i18n.global.locale.value = i18n.global.availableLocales.includes(requested) ? requested : originalLocale
}, { immediate: true })
onUnmounted(() => { i18n.global.locale.value = originalLocale })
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

