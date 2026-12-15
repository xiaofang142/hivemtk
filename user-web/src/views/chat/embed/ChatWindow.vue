<template>
  <div
    class="chat-window"
    :class="{ 'fullscreen': fullscreen }"
  >
    <VisitorHeader
      :title="channelTitle"
      :color="widgetColor"
      :is-online="agentOnline"
      :agent-count="agentCount"
      @close="onClose"
    />

    <div
      v-if="offlineBannerCount > 0"
      class="offline-banner"
    >
      <span><svg
        class="offline-ico"
        viewBox="0 0 24 24"
        width="16"
        height="16"
        fill="none"
        stroke="currentColor"
        stroke-width="2"
        stroke-linecap="round"
        stroke-linejoin="round"
      ><path d="M18 8A6 6 0 0 0 6 8c0 7-3 9-3 9h18s-3-2-3-9" /><path d="M13.73 21a2 2 0 0 1-3.46 0" /></svg> {{ $t('您有 {n} 条未读消息', { n: offlineBannerCount }) }}</span>
      <button @click="showOfflineList = true">
        {{ $t('查看') }}
      </button>
    </div>

    <div
      v-if="connected && offlineBannerCount === 0 && offlineSessions.length > 0"
      class="offline-banner"
    >
      <span>{{ $t('历史会话') }} · {{ offlineSessions.length }}</span>
      <button @click="showOfflineList = true">
        {{ $t('查看') }}
      </button>
    </div>

    <div
      v-if="initFailed"
      class="offline-banner error-banner"
    >
      <span>{{ initError || $t('会话连接失败，请检查网络') }}</span>
      <button
        v-if="effectiveChannelId"
        @click="openSession(true)"
      >
        {{ $t('重试') }}
      </button>
    </div>

    <ChatMessages
      v-show="!initFailed"
      ref="messagesRef"
      :messages="messages"
      :loading="loading"
      :typing="typing"
    />

    <ChatInput
      ref="inputRef"
      :color="widgetColor"
      :sending="sending"
      :connected="connected"
      :channel-id="effectiveChannelId"
      :visitor-id="visitorId"
      :visitor-token="visitorToken"
      :session-id="sessionId"
      @send="onSend"
    />

    
    <div
      v-if="showOfflineList"
      class="modal-mask"
    >
      <div
        class="modal-backdrop"
        role="presentation"
        @click="showOfflineList = false"
      />
      <div
        ref="offlineModalRef"
        class="modal"
      >
        <div class="modal-header">
          <h3>{{ $t('历史会话') }}</h3>
          <button @click="showOfflineList = false">
            ×
          </button>
        </div>
        <div class="modal-body">
          <div
            v-if="offlineSessions.length === 0"
            class="empty"
          >
            {{ $t('暂无历史会话') }}
          </div>
          <div
            v-for="s in offlineSessions"
            :key="s.id"
            class="session-item"
            role="button"
            tabindex="0"
            @click="resumeSession(s)"
            @keydown.enter.prevent="resumeSession(s)"
            @keydown.space.prevent="resumeSession(s)"
          >
            <div class="session-time">
              {{ formatTime(s.created_at) }}
            </div>
            <div class="session-preview">
              {{ s.last_message || '空会话' }}
            </div>
          </div>
        </div>
      </div>
    </div>

    
    <div
      v-if="showRating"
      class="modal-mask"
    >
      <div
        class="modal-backdrop"
        role="presentation"
        @click="showRating = false"
      />
      <div
        ref="ratingModalRef"
        class="modal"
      >
        <div class="modal-header">
          <h3>{{ $t('服务评价') }}</h3>
          <button @click="onClose">
            ×
          </button>
        </div>
        <div class="modal-body">
          <p>{{ $t('请对本次服务进行评价：') }}</p>
          <div class="rating-stars">
            <span
              v-for="n in 5"
              :key="n"
              class="star"
              role="button"
              tabindex="0"
              :aria-label="`${n} 星`"
              :class="{ active: rating >= n }"
              @click="rating = n"
              @keydown.enter.prevent="rating = n"
              @keydown.space.prevent="rating = n"
            >★</span>
          </div>
          <textarea
            v-model="ratingComment"
            class="reason-input"
            rows="3"
            aria-label="评价备注"
            :placeholder="$t('选填，您的宝贵建议...')"
          />
          <div class="modal-actions">
            <button
              class="primary"
              @click="submitRating"
            >
              {{ $t('提交') }}
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import i18n from '@/i18n'

import { ref, computed, onMounted, onUnmounted, watch, nextTick } from 'vue'
import { trapFocus } from '@/utils/a11y'
import VisitorHeader from './components/VisitorHeader.vue'
import ChatMessages from './components/ChatMessages.vue'
import ChatInput from './components/ChatInput.vue'
import { ElMessage } from 'element-plus'
import chatApi from '@/api/chatPublic'

const props = defineProps({
  appKey: { type: String, default: '' },
  channelId: { type: String, default: 'default' },
  channelTitle: { type: String, default: '在线客服' },
  widgetColor: { type: String, default: '#1989fa' },
  source: { type: String, default: '' },
  cardId: { type: String, default: '' },
  initialWelcome: { type: String, default: '' },
  fullscreen: { type: Boolean, default: false }
})

const emit = defineEmits(['close'])

const effectiveChannelId = computed(() => {
  if (props.channelId && props.channelId !== 'default') return props.channelId
  if (props.appKey) return props.appKey
  return ''
});

const visitorId = ref('');
const sessionId = ref('')
const visitorToken = ref('')
const messages = ref([])
const loading = ref(false)
const sending = ref(false)
const typing = ref(false)
const agentOnline = ref(false)
const agentCount = ref(0)
const _widgetTitle = ref(props.channelTitle)

const offlineSessions = ref([]);
const showOfflineList = ref(false)
const offlineBannerCount = ref(0)

const initFailed = ref(false);
const initError = ref('');
const closing = ref(false)
const connected = computed(() => !!sessionId.value && !!visitorToken.value && !loading.value && !initFailed.value && !closing.value)
let disposed = false
let transferTimer = null;
const clearTransferTimer = () => {
  if (transferTimer) { clearTimeout(transferTimer); transferTimer = null }
}
const startTransferWaiting = () => {
  clearTransferTimer()
  transferTimer = setTimeout(() => {
    messages.value.push({
      sender_type: 'system',
      content: i18n.global.t('暂无坐席在线，请留言，我们会尽快与您联系'),
      created_at: new Date().toISOString()
    })
  }, 30000)
}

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

watch(offlineBannerCount, (c) => {
  try {
    if (window.parent && window.parent !== window) {
      var targetOrigin = resolveWidgetParentOrigin()
      if (targetOrigin) window.parent.postMessage({ type: 'mcw-unread', count: c }, targetOrigin)
    }
  } catch (e) { console.warn("[request] 后台调用失败(已忽略):", e) }
});

const _humanHint = ref(false);

const showRating = ref(false);
const rating = ref(0)
const ratingComment = ref('')

const messagesRef = ref(null);
const inputRef = ref(null)
let pollTimer = null
let lastSeenId = 0
let sessionGeneration = 0

const initVisitorId = () => {
  let id = localStorage.getItem('chat_visitor_id')
  if (!id) {
    id = 'v_' + Math.random().toString(36).slice(2, 10) + Date.now().toString(36)
    localStorage.setItem('chat_visitor_id', id)
  }
  visitorId.value = id
};

const parseCitations = (raw) => {
  if (!raw) return null
  if (Array.isArray(raw)) return raw.length ? raw : null
  if (typeof raw === 'string') {
    try {
      const arr = JSON.parse(raw)
      return Array.isArray(arr) && arr.length ? arr : null
    } catch {
      return null
    }
  }
  return null
}

const buildUiMessage = (m) => ({
  id: m.id,
  sender_type: m.sender_type,
  sender_name: m.sender_name || '客服',
  content: m.content,
  content_type: m.content_type,
  card: m.card,
  ai_source: m.ai_source,
  confidence: m.confidence || m.ai_confidence,
  citations: parseCitations(m.citations),
  created_at: m.created_at
});

const openSession = async (resume = true) => {
  if (disposed || closing.value || loading.value) return
  loading.value = true
  initFailed.value = false
  initError.value = ''
  try {
    const agentRes = await chatApi.getAvailableAgents(effectiveChannelId.value);
    if (disposed || closing.value) return
    agentCount.value = agentRes?.data?.available || 0
    agentOnline.value = agentCount.value > 0

    const res = await chatApi.openSession({
      channel_id: effectiveChannelId.value,
      visitor_id: visitorId.value,
      resume: resume
    }, effectiveChannelId.value, visitorId.value);
    if (disposed || closing.value) return
    const opened = res?.data || res
    if (!opened?.session?.session_id || !opened.visitor_token) throw new Error(i18n.global.t('会话连接失败，请检查网络'))
    sessionId.value = opened.session.session_id
    visitorToken.value = opened.visitor_token
    if (opened.welcome_message || props.initialWelcome) {
      messages.value.push({
        sender_type: 'system',
        content: opened.welcome_message || props.initialWelcome,
        created_at: new Date().toISOString()
      })
    }
    if (opened.is_new_session === false || opened.session.is_new_session === false) {
      await loadHistory()
    }
    startPolling();
  } catch (err) {
    if (disposed || closing.value) return
    agentOnline.value = false
    agentCount.value = 0
    initError.value = err?.response?.data?.message || err?.response?.data?.error || ''
    initFailed.value = true
  } finally {
    loading.value = false
  }
};

const loadHistory = async () => {
  if (!sessionId.value) return
  const requestedSessionId = sessionId.value
  const requestedToken = visitorToken.value
  const requestedGeneration = sessionGeneration
  try {
    const res = await chatApi.getMessages(requestedSessionId, 1, 50, effectiveChannelId.value, visitorId.value, requestedToken)
    if (
      requestedGeneration !== sessionGeneration ||
      requestedSessionId !== sessionId.value ||
      requestedToken !== visitorToken.value
    ) return
    const list = res?.data?.list || res?.list || []
    const real = list.filter(m => m.sender_type !== 'system')
    if (real.length > 0) {
      messages.value.push(...real.map(buildUiMessage))
      for (const m of real) lastSeenId = Math.max(lastSeenId, Number(m.id) || 0)
    }
  } catch (err) {
    console.warn('加载历史消息失败：', err)
  }
}

const stopPolling = () => {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

const pollNewMessages = async () => {
  if (!sessionId.value || !visitorToken.value) return
  const requestedSessionId = sessionId.value
  const requestedToken = visitorToken.value
  const requestedGeneration = sessionGeneration
  const requestedAfterId = lastSeenId
  try {
    const res = await chatApi.getMessages(
      requestedSessionId, 1, 50,
      effectiveChannelId.value, visitorId.value, requestedToken, requestedAfterId
    )
    if (
      requestedGeneration !== sessionGeneration ||
      requestedSessionId !== sessionId.value ||
      requestedToken !== visitorToken.value
    ) return
    const list = res?.data?.list || res?.list || []
    if (!Array.isArray(list) || list.length === 0) return
    const fresh = list
      .filter(m => m && m.sender_type !== 'system' && Number(m.id) > lastSeenId)
      .sort((a, b) => Number(a.id) - Number(b.id))
    for (const m of fresh) {
      const uiMsg = buildUiMessage(m)
      if (m.citations?.length) uiMsg.citations = m.citations
      messages.value.push(uiMsg)
      lastSeenId = Math.max(lastSeenId, Number(m.id) || 0)
      if (m.sender_type === 'agent' || m.sender_type === 'ai') {
        agentOnline.value = true
        clearTransferTimer()
      }
    }
    if (fresh.length > 0) typing.value = false
    for (const m of list) lastSeenId = Math.max(lastSeenId, Number(m.id) || 0)
  } catch { return }
}

const startPolling = (immediate = true) => {
  stopPolling()
  if (!sessionId.value || disposed || closing.value) return
  if (immediate) pollNewMessages()
  pollTimer = setInterval(pollNewMessages, 3000)
}

const onSend = async (payload) => {
  if (!connected.value || sending.value) return
  const text = typeof payload === 'string' ? payload : (payload?.text || '');
  const attachment = typeof payload === 'object' ? payload?.attachment : null
  const userMsg = {
    id: Date.now(),
    sender_type: 'user',
    sender_name: '我',
    content: text,
    content_type: attachment ? attachment.mediaType : 'text',
    media_url: attachment?.url || '',
    created_at: new Date().toISOString()
  }
  messages.value.push(userMsg)
  sending.value = true
  typing.value = true
  try {
    const body = {
      content: text,
      content_type: attachment ? attachment.mediaType : 'text'
    }
    try {
      body.timezone = Intl.DateTimeFormat().resolvedOptions().timeZone || undefined
    } catch { body.timezone = undefined }
    if (attachment) {
      body.media_url = attachment.url
      body.media_type = attachment.mediaType
      body.media_name = attachment.name
      body.media_size = attachment.size
    }
    const res = await chatApi.sendMessage(sessionId.value, body, effectiveChannelId.value, visitorId.value, visitorToken.value)
    const data = res?.data || res
    if (data.delivery_pending) {
      messages.value.push({
        sender_type: 'system',
        content: i18n.global.t('消息已发送，正在同步至客服系统…'),
        created_at: new Date().toISOString()
      })
    }
    if (data.ai_response) {
      typing.value = false
      const uiMsg = buildUiMessage(data.ai_response)
      if (data.citations?.length) uiMsg.citations = data.citations
      messages.value.push(uiMsg)
    }
    if (data.ai_cards && data.ai_cards.length) {
      typing.value = false
      data.ai_cards.forEach((c) => {
        messages.value.push({
          id: 'card_' + Date.now() + '_' + Math.random().toString(36).slice(2, 6),
          sender_type: 'ai',
          content_type: 'card',
          card: c,
          created_at: new Date().toISOString()
        })
      })
    }
    if (!data.ai_response && !data.ai_cards?.length && data.transferred) {
      typing.value = false
      messages.value.push({
        sender_type: 'system',
        content: i18n.global.t('正在为您转接人工客服，请稍候...'),
        created_at: new Date().toISOString()
      })
      startTransferWaiting()
    }
  } catch (err) {
    typing.value = false
    messages.value.push({
      sender_type: 'system',
      content: i18n.global.t('消息发送失败：') + (err?.message || err),
      created_at: new Date().toISOString()
    })
  } finally {
    sending.value = false
  }
}

const _onTransfer = () => {}

const submitRating = async () => {
  if (rating.value === 0) return
  try {
    await chatApi.rateSession(sessionId.value, rating.value, ratingComment.value, effectiveChannelId.value, visitorId.value, visitorToken.value)
    showRating.value = false
    rating.value = 0
    ratingComment.value = ''
    ElMessage.success(i18n.global.t('感谢您的评价！'))
  } catch (err) {
    ElMessage.error('评价提交失败：' + (err?.message || ''))
  }
}

const loadOfflineSessions = async () => {
  try {
    const res = await chatApi.getRecentClosedSessions(effectiveChannelId.value, visitorId.value, 10)
    const list = res?.data?.list || res?.list || []
    offlineSessions.value = list
  } catch (err) {
    console.warn('加载历史会话失败：', err)
  }
}

const resumeSession = async (s) => {
  if (!connected.value || sending.value) return
  loading.value = true
  showOfflineList.value = false
  const previousSessionId = sessionId.value
  const previousVisitorToken = visitorToken.value
  const previousMessages = messages.value
  const previousLastSeenId = lastSeenId
  stopPolling()
  sessionGeneration += 1
  lastSeenId = 0
  messages.value = []
  try {
    const res = await chatApi.exchangeSessionToken(s.session_id, effectiveChannelId.value, visitorId.value)
    if (disposed || closing.value) return
    const token = res?.data?.visitor_token || res?.visitor_token || ''
    if (!token) throw new Error('响应里没有 visitor_token')
    visitorToken.value = token
  } catch (err) {
    console.warn('获取历史会话凭证失败：', err)
    sessionId.value = previousSessionId
    visitorToken.value = previousVisitorToken
    messages.value = previousMessages
    lastSeenId = previousLastSeenId
    messages.value.push({
      sender_type: 'system',
      content: i18n.global.t('历史会话加载失败，请稍后重试'),
      created_at: new Date().toISOString()
    })
    loading.value = false
    startPolling(false)
    return
  }
  sessionId.value = s.session_id
  initFailed.value = false
  await loadHistory()
  loading.value = false
  startPolling()
}

const onClose = async () => {
  if (closing.value) return
  closing.value = true
  sessionGeneration += 1
  stopPolling()
  if (sessionId.value) {
    try {
      await chatApi.closeSession(sessionId.value, effectiveChannelId.value, visitorId.value, visitorToken.value)
    } catch {
      if (!disposed) ElMessage.error(i18n.global.t('操作失败'))
    }
  }
  if (!disposed) emit('close')
}

const formatTime = (t) => {
  if (!t) return ''
  return new Date(t).toLocaleString('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })
}

const offlineModalRef = ref(null)
const ratingModalRef = ref(null)
let releaseOfflineTrap = null
let releaseRatingTrap = null

watch(showOfflineList, async (v) => {
  if (v) {
    await nextTick()
    releaseOfflineTrap = trapFocus(offlineModalRef.value)
  } else if (releaseOfflineTrap) {
    releaseOfflineTrap()
    releaseOfflineTrap = null
  }
})

watch(showRating, async (v) => {
  if (v) {
    await nextTick()
    releaseRatingTrap = trapFocus(ratingModalRef.value)
  } else if (releaseRatingTrap) {
    releaseRatingTrap()
    releaseRatingTrap = null
  }
})

onMounted(() => {
  if (!effectiveChannelId.value) {
    initFailed.value = true
    initError.value = '缺少渠道识别码，请检查挂件配置'
    return
  }
  initVisitorId()
  loadOfflineSessions()
  openSession(true)
})

onUnmounted(() => {
  disposed = true
  sessionGeneration += 1
  stopPolling()
  clearTransferTimer()
  if (releaseOfflineTrap) releaseOfflineTrap()
  if (releaseRatingTrap) releaseRatingTrap()
})
</script>

<style scoped>
.chat-window {
  display: flex;
  flex-direction: column;
  height: 100%;
  background: #fff;
  border-radius: 10px;
  overflow: hidden;
  box-shadow: 0 2px 12px rgba(0, 0, 0, 0.08);
}
.chat-window.fullscreen {
  height: 100vh;
  border-radius: 0;
  box-shadow: none;
}
.offline-banner {
  background: #fdf6ec;
  color: #b88230;
  padding: 8px 16px;
  font-size: 13px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  border-bottom: 1px solid #faecd8;
  flex-shrink: 0;
}
.offline-banner button {
  background: #F59E0B;
  color: #fff;
  border: none;
  border-radius: 4px;
  padding: 3px 10px;
  font-size: 12px;
  cursor: pointer;
}
.error-banner {
  margin-bottom: auto;
}
.modal-mask {
  position: fixed;
  top: 0;
  left: 0;
  right: 0;
  bottom: 0;
  background: rgba(0, 0, 0, 0.5);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 100;
}
.modal-backdrop {
  position: absolute;
  top: 0;
  left: 0;
  right: 0;
  bottom: 0;
}
.modal {
  position: relative;
  z-index: 1;
  background: #fff;
  border-radius: 8px;
  width: 320px;
  max-width: 90vw;
  max-height: 80vh;
  display: flex;
  flex-direction: column;
}
.modal-header {
  padding: 12px 16px;
  border-bottom: 1px solid #ebeef5;
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.modal-header h3 {
  margin: 0;
  font-size: 15px;
}
.modal-header button {
  background: transparent;
  border: none;
  font-size: 20px;
  color: #909399;
  cursor: pointer;
  width: 24px;
  height: 24px;
}
.modal-body {
  padding: 16px;
  overflow-y: auto;
  flex: 1;
}
.modal-body p {
  margin: 0 0 12px;
  font-size: 13px;
  color: #606266;
}
.modal-actions {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
  margin-top: 12px;
}
.modal-actions button {
  border: 1px solid #dcdfe6;
  background: #fff;
  border-radius: 4px;
  padding: 6px 14px;
  cursor: pointer;
  font-size: 13px;
}
.modal-actions button.primary {
  background: #1989fa;
  color: #fff;
  border-color: #1989fa;
}
.reason-input {
  width: 100%;
  border: 1px solid #dcdfe6;
  border-radius: 4px;
  padding: 8px 10px;
  font-size: 13px;
  font-family: inherit;
  resize: vertical;
  box-sizing: border-box;
}
.session-item {
  padding: 10px 0;
  border-bottom: 1px solid #f5f5f5;
  cursor: pointer;
}
.session-item:hover {
  background: #fafafa;
}
.session-time {
  font-size: 12px;
  color: #909399;
}
.session-preview {
  font-size: 13px;
  color: #303133;
  margin-top: 4px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.empty {
  text-align: center;
  color: #909399;
  padding: 30px 0;
  font-size: 13px;
}
.rating-stars {
  display: flex;
  gap: 6px;
  margin-bottom: 12px;
  justify-content: center;
}
.star {
  font-size: 28px;
  color: #dcdfe6;
  cursor: pointer;
  transition: color 0.2s;
}
.star.active {
  color: #f7ba2a;
}
</style>
