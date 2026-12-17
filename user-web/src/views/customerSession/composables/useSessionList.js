import { ref, computed, nextTick, onUnmounted, reactive, watch } from 'vue'
import { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import { isUserReportedError } from '@/utils/errorReporting'
import {
  getSessionMessages,
  sendMessage as sendMsg,
  getCustomerStats,
  getCustomerTags
} from '@/api/customerSession.js'
import {
  getSessionTags,
  getQuickReplies,
  getQuickReplyCategories,
  getAISuggestions,
  useAISuggestion
} from '@/api/customerService.js'
import AgentSocket from '@/utils/agentSocket'
import { formatTime, mapSession } from './useSessionFilters'
import { useUserStore } from '@/stores/user'

const replyStatuses = new Set(['local', 'queued', 'delayed', 'platform_confirmed', 'delivered', 'failed', 'no_route'])

function replyStatus(status) {
  if (status === 'accepted') return 'local'
  return replyStatuses.has(status) ? status : 'unknown'
}

function reportDelivery(status) {
  const text = i18n.global.t('sessionReply.' + status)
  if (status === 'failed' || status === 'no_route') ElMessage.error(text)
  else if (status === 'delivered') ElMessage.success(text)
  else if (status === 'unknown') ElMessage.warning(text)
  else ElMessage.info(text)
}

export function useSessionList({ sessions: _sessions, inputMsg, findSession, upsertSession }) {
  const userStore = useUserStore()
  let scopeVersion = 0
  const currentSession = ref(null)
  const messages = ref([])
  const messagesRef = ref()
  const messagePagination = reactive({ page: 1, pageSize: 50, total: 0 })
  const drafts = new Map()
  const pendingReplies = reactive(new Set())
  const switchingSessions = reactive(new Set())
  const awaitingConfirmation = new Map()
  const adoptingSuggestions = new Set()
  const knownMessageIds = new Set()
  const knownCorrelations = new Set()
  const messageArrivals = new Map()
  let messageTotalKnown = false
  let messageReadTotal = 0
  let messageReadVersion = 0
  let messageArrivalVersion = 0
  let messageStateVersion = 0
  let messageCountNeedsReconciliation = false
  let messageCountReconciliation = null
  const replySending = computed(() => pendingReplies.has(currentSession.value?.id))
  const isSessionClosed = computed(() => ['closed', 'resolved'].includes(currentSession.value?.status))

  const currentHandler = computed(() => {
    return currentSession.value?.handlerType === 'human' ? 'human' : 'ai'
  });

  const allTags = ref([]);
  const sessionTags = ref([]);
  const tagToAdd = ref(null)

  const quickReplies = ref([]);
  const allQuickReplies = ref([]);
  const quickReplySearch = ref('')

  const aiSuggestions = ref([]);

  const myAgentId = ref(null)

  const profileStats = ref({ messageCount: 0, sessionCount: 0, aiReplyCount: 0 });
  const profileTags = ref([])
  let loadCustomerProfileHook = () => {}
  const setActions = ({ loadCustomerProfile: lcp }) => {
    if (lcp) loadCustomerProfileHook = lcp
  }

  const mapMessage = (m) => {
    const st = m.SenderType ?? m.sender_type
    const delivery = m.delivery?.delivery_status ?? m.delivery_status
    const isVisitor = st === 'visitor' || st === 'user'
    return {
      id: m.ID ?? m.id,
      correlationId: m.CorrelationID ?? m.correlation_id,
      deliveryStatus: st === 'agent' && delivery ? replyStatus(delivery) : '',
      direction: isVisitor ? 'in' : 'out',
      senderType: st,
      from: m.SenderName || m.sender_name || (st === 'ai' ? 'AI 助手' : isVisitor ? '访客' : '客服'),
      content: m.Content ?? m.content,
      createdAt: formatTime(m.CreatedAt ?? m.created_at),
      rawCreatedAt: m.CreatedAt ?? m.created_at ?? ''
    }
  }

  const addMessage = (message) => {
    const existing = messages.value.find(item => (message.id && item.id === message.id) ||
      (message.correlationId && item.correlationId === message.correlationId && item.senderType === message.senderType))
    if (!existing) messages.value.push(message)
    else if (message.deliveryStatus !== 'unknown' && existing.deliveryStatus !== 'delivered') Object.assign(existing, message)
  }

  const rememberMessage = (message) => {
    const id = message.id == null ? '' : String(message.id)
    const correlation = message.correlationId ? `${message.senderType}:${message.correlationId}` : ''
    const known = (id && knownMessageIds.has(id)) || (correlation && knownCorrelations.has(correlation))
    if (id) knownMessageIds.add(id)
    if (correlation) knownCorrelations.add(correlation)
    return !!(id || correlation) && !known
  }

  const recordArrival = (message) => {
    const added = rememberMessage(message)
    const key = message.id == null ? `${message.senderType}:${message.correlationId}` : String(message.id)
    const previous = messageArrivals.get(key)
    if (!added && !previous) return messages.value.some(item => item.id === message.id ||
      (message.correlationId && item.correlationId === message.correlationId && item.senderType === message.senderType))
    if (added) {
      messagePagination.total++
      messageArrivalVersion++
    }
    const position = previous?.position ?? (added && messageTotalKnown ? messagePagination.total : undefined)
    messageArrivals.set(key, {
      message,
      position
    })
    return position == null || position > (messagePagination.page - 1) * messagePagination.pageSize
  }

  let agentSocketInst = null;

  const onAgentNewSession = (payload) => {
    const session = mapSession(payload?.session ?? payload)
    if (!session) return
    const isCurrent = currentSession.value?.sessionId === session.sessionId
    upsertSession(session)
    if (!isCurrent) ElMessage.info(`新会话接入：${session.customerName || '访客'}`)
  }

  const onAgentNewMessage = async (payload) => {
    const sid = payload.session_id
    const session = findSession(sid)
    const raw = payload.message
    const msg = raw ? mapMessage(raw) : null
    if (session) {
      session.lastMessage = msg ? msg.content : (payload.content || session.lastMessage)
      session.lastTime = msg ? (raw.CreatedAt ?? raw.created_at) : new Date().toISOString()
    }
    const isCurrent = currentSession.value && currentSession.value.sessionId === sid
    if (isCurrent && msg) {
      const state = messageStateVersion
      const currentMessage = messageCountNeedsReconciliation ? await reconcileMessageArrival(msg) : recordArrival(msg)
      if (state !== messageStateVersion) return
      const lastPage = Math.max(1, Math.ceil(messagePagination.total / messagePagination.pageSize))
      if (currentMessage && messagePagination.page === lastPage) {
        addMessage(msg)
        nextTick(scrollToBottom)
      }
    } else if (session) {
      session.unread = (session.unread || 0) + 1
    }
  }

  const onAgentSessionUpdate = (payload) => {
    const session = findSession(payload.session_id)
    if (!session) return
    if (payload.handler_type) session.handlerType = payload.handler_type
    if (payload.handlerType) session.handlerType = payload.handlerType
    if (payload.status) session.status = payload.status
    if (payload.transferred) session.transferred = payload.transferred
    if (currentSession.value && currentSession.value.sessionId === payload.session_id) {
      if (payload.handler_type) currentSession.value.handlerType = payload.handler_type
      if (payload.handlerType) currentSession.value.handlerType = payload.handlerType
      if (payload.status) currentSession.value.status = payload.status
    }
  };

  const onAgentAISuggestion = () => {
    if (currentSession.value) loadAiSuggestions()
  }

  const setupAgentSocket = () => {
    if (!myAgentId.value || agentSocketInst) return
    const scope = scopeVersion
    const inScope = callback => payload => {
      if (scope === scopeVersion) callback(payload)
    }
    agentSocketInst = new AgentSocket(myAgentId.value, undefined, {
      onNewSession: inScope(onAgentNewSession),
      onNewMessage: inScope(onAgentNewMessage),
      onSessionUpdate: inScope(onAgentSessionUpdate),
      onAISuggestion: inScope(onAgentAISuggestion),
      onError: (e) => { console.warn('[agentSocket]', e) }
    })
    agentSocketInst.connect()
  }

  let profileRequestVersion = 0
  let suggestionsRequestVersion = 0
  let messageRequestVersion = 0

  const loadMessages = async (latest = false) => {
    const sid = currentSession.value?.id
    if (!sid) return
    const version = ++messageRequestVersion
    const isCurrent = () => currentSession.value?.id === sid && version === messageRequestVersion
    try {
      let response = await getSessionMessages(sid, { page: messagePagination.page, page_size: messagePagination.pageSize })
      if (!isCurrent()) return
      let total = Array.isArray(response) ? response.length : Number(response?.total || 0)
      const pageSize = Number(response?.page_size) || messagePagination.pageSize
      const lastPage = Math.max(1, Math.ceil(Math.max(total, messagePagination.total) / pageSize))
      if (latest && lastPage > messagePagination.page) {
        messagePagination.page = lastPage
        response = await getSessionMessages(sid, { page: lastPage, page_size: pageSize })
        if (!isCurrent()) return
        total = Array.isArray(response) ? response.length : Number(response?.total || 0)
      }
      const rows = Array.isArray(response) ? response : response?.list || []
      messages.value = rows.map(mapMessage)
      messages.value.forEach(rememberMessage)
      const arrivals = [...messageArrivals.values()]
      for (const arrival of arrivals) {
        const index = messages.value.findIndex(row => row.id === arrival.message.id ||
          (row.correlationId && row.correlationId === arrival.message.correlationId && row.senderType === arrival.message.senderType))
        if (index >= 0) arrival.position = (messagePagination.page - 1) * pageSize + index + 1
      }
      const missing = arrivals.filter(({ message }) => !messages.value.some(row => row.id === message.id ||
        (message.correlationId && row.correlationId === message.correlationId && row.senderType === message.senderType)))
      if (messageTotalKnown && total > messageReadTotal && total > messagePagination.total) messageCountNeedsReconciliation = true
      messageReadVersion++
      messageReadTotal = Math.max(messageReadTotal, total)
      if (!messageTotalKnown && messagePagination.page === Math.max(1, Math.ceil(total / pageSize))) {
        total += missing.length
      }
      messageTotalKnown = true
      messagePagination.total = Math.max(total, messagePagination.total)
      messagePagination.pageSize = pageSize
      const currentLastPage = Math.max(1, Math.ceil(messagePagination.total / pageSize))
      if (latest && messagePagination.page < currentLastPage) {
        await loadMessages(true)
        return
      }
      if (messagePagination.page === currentLastPage) {
        const offset = (messagePagination.page - 1) * pageSize
        arrivals.filter(arrival => arrival.position == null || arrival.position > offset).forEach(({ message }) => addMessage(message))
        messages.value = messages.value.slice(-(messagePagination.total - offset || pageSize))
      }
      await nextTick()
      if (isCurrent()) scrollToBottom()
    } catch (error) {
      if (isCurrent() && !isUserReportedError(error)) ElMessage.error(i18n.global.t('加载会话消息失败'))
    }
  }

  const reconcileMessageArrival = async (message) => {
    const key = message.id == null ? `${message.senderType}:${message.correlationId}` : String(message.id)
    const added = rememberMessage(message)
    const previous = messageArrivals.get(key)
    if (added) messageArrivalVersion++
    if (added || previous) messageArrivals.set(key, {
      message,
      position: previous?.position
    })
    messageCountNeedsReconciliation = true
    if (!messageCountReconciliation) {
      const sid = currentSession.value.id
      const state = messageStateVersion
      const inScope = () => state === messageStateVersion && currentSession.value?.id === sid
      messageCountReconciliation = (async () => {
        let page = Math.max(1, Math.ceil(messageReadTotal / messagePagination.pageSize))
        while (inScope()) {
          const watermark = messageArrivalVersion
          const readWatermark = messageReadVersion
          const response = await getSessionMessages(sid, { page, page_size: messagePagination.pageSize })
          if (!inScope()) return
          const total = Array.isArray(response) ? response.length : Number(response?.total || 0)
          const pageSize = Number(response?.page_size) || messagePagination.pageSize
          const lastPage = Math.max(1, Math.ceil(total / pageSize))
          if (page !== lastPage || watermark !== messageArrivalVersion || readWatermark !== messageReadVersion) {
            page = Math.max(lastPage, Math.ceil(messageReadTotal / pageSize))
            continue
          }
          const rows = (Array.isArray(response) ? response : response?.list || []).map(mapMessage)
          rows.forEach(rememberMessage)
          for (const [arrivalKey, arrival] of messageArrivals) {
            const index = rows.findIndex(row => row.id === arrival.message.id ||
              (row.correlationId && row.correlationId === arrival.message.correlationId && row.senderType === arrival.message.senderType))
            if (index < 0) messageArrivals.delete(arrivalKey)
            else arrival.position = (page - 1) * pageSize + index + 1
          }
          messageReadTotal = total
          messageTotalKnown = true
          messagePagination.total = total
          messagePagination.pageSize = pageSize
          messageCountNeedsReconciliation = false
          return
        }
      })().catch(error => {
        if (inScope() && !isUserReportedError(error)) ElMessage.error(i18n.global.t('加载会话消息失败'))
      }).finally(() => {
        if (inScope()) messageCountReconciliation = null
      })
    }
    await messageCountReconciliation
    const arrival = messageArrivals.get(key)
    return arrival != null && arrival.position > (messagePagination.page - 1) * messagePagination.pageSize
  }

  const changeMessagePage = async (page) => {
    messagePagination.page = page
    messages.value = []
    await loadMessages()
  }

  const selectSession = async (session) => {
    const previous = currentSession.value
    if (previous?.id !== session.id) {
      if (previous && inputMsg.value) drafts.set(previous.id, inputMsg.value)
      inputMsg.value = drafts.get(session.id) || ''
      drafts.delete(session.id)
    }
    currentSession.value = session
    knownMessageIds.clear()
    knownCorrelations.clear()
    messageArrivals.clear()
    messageTotalKnown = false
    messageReadTotal = 0
    messageReadVersion = 0
    messageArrivalVersion = 0
    messageStateVersion++
    messageCountNeedsReconciliation = false
    messageCountReconciliation = null
    messages.value = []
    aiSuggestions.value = []
    sessionTags.value = []
    profileStats.value = { messageCount: 0, sessionCount: 0, aiReplyCount: 0 }
    profileTags.value = []
    Object.assign(messagePagination, { page: 1, pageSize: 50, total: 0 })
    const sidebar = Promise.allSettled([loadSessionTags(), loadAiSuggestions(), loadCustomerProfileHook()])
    await Promise.all([loadMessages(true), sidebar])
  }

  const sendMessage = async () => {
    const originalDraft = inputMsg.value
    const content = inputMsg.value.trim()
    const sid = currentSession.value?.id
    if (!content || !sid || replySending.value || switchingSessions.has(sid) || isSessionClosed.value) return
    if (currentHandler.value === 'ai') {
      ElMessage.warning(i18n.global.t('sessionReply.takeoverRequired'))
      return
    }
    const previous = awaitingConfirmation.get(sid)
    if (previous?.content === content) {
      reportDelivery(previous.status)
      return
    }
    const sessionId = currentSession.value.sessionId
    const scope = scopeVersion
    const messageVersion = messageRequestVersion
    const isCurrent = () => scope === scopeVersion && currentSession.value?.id === sid && currentSession.value.sessionId === sessionId
    const restoreDraft = () => {
      if (scope !== scopeVersion) return
      if (isCurrent()) {
        if (!inputMsg.value) inputMsg.value = originalDraft
      } else if (!drafts.has(sid)) drafts.set(sid, originalDraft)
    }
    pendingReplies.add(sid)
    inputMsg.value = ''
    try {
      const requestId = globalThis.crypto.randomUUID?.() || Array.from(globalThis.crypto.getRandomValues(new Uint32Array(4))).join('-')
      const result = await sendMsg({ sessionId: sid, content, requestId })
      if (scope !== scopeVersion) return
      const message = result?.message ?? result
      const mismatch = (result?.message && result.session_id != null && String(result.session_id) !== String(sid)) ||
        (message?.session_id && sessionId && message.session_id !== sessionId)
      const status = mismatch ? 'unknown' : replyStatus(result?.delivery?.delivery_status ?? result?.delivery_status)
      if (status === 'failed' || status === 'no_route') restoreDraft()
      else if (status !== 'delivered') awaitingConfirmation.set(sid, { content, status, id: message?.id })
      if (!isCurrent()) return
      reportDelivery(status)
      if (mismatch || !message?.id || status === 'failed' || status === 'no_route') return
      const mappedMessage = { ...mapMessage(message), deliveryStatus: status }
      const currentMessage = messageVersion !== messageRequestVersion || messageCountNeedsReconciliation
        ? await reconcileMessageArrival(mappedMessage)
        : recordArrival(mappedMessage)
      if (!isCurrent()) return
      let latestPageRequest
      const lastPage = Math.max(1, Math.ceil(messagePagination.total / messagePagination.pageSize))
      if (messagePagination.page < lastPage) {
        messagePagination.page = lastPage
        messages.value = []
        latestPageRequest = loadMessages(true)
      }
      if (!latestPageRequest && currentMessage) addMessage(mappedMessage)
      await latestPageRequest
      await nextTick()
      if (isCurrent()) scrollToBottom()
    } catch (e) {
      if (scope !== scopeVersion) return
      const rejected = e?.status >= 400 && e.status < 500 && e.status !== 408
      if (rejected) restoreDraft()
      else awaitingConfirmation.set(sid, { content, status: 'unknown' })
      if (isCurrent() && (!rejected || !isUserReportedError(e))) reportDelivery(rejected ? 'failed' : 'unknown')
    } finally {
      if (scope === scopeVersion) pendingReplies.delete(sid)
    }
  }

  const scrollToBottom = () => {
    if (messagesRef.value) {
      messagesRef.value.scrollTop = messagesRef.value.scrollHeight
    }
  }

  const loadAllTags = async () => {
    try {
      const res = await getSessionTags()
      const data = res || [];
      allTags.value = Array.isArray(data) ? data : data.list || []
      loadSessionTags()
    } catch {
      allTags.value = []
    }
  };

  const loadSessionTags = () => {
    if (!currentSession.value) {
      sessionTags.value = []
      return
    }
    const raw = currentSession.value.tags
    let ids
    try {
      ids = typeof raw === 'string' ? JSON.parse(raw || '[]') : raw || []
    } catch {
      ids = []
    }
    const idSet = new Set((Array.isArray(ids) ? ids : []).map((x) => String(x)))
    sessionTags.value = (allTags.value || []).filter((t) => idSet.has(String(t.id)))
  };

  let tagsSaving = false
  const saveSessionTags = async (nextTags) => {
    if (!currentSession.value || tagsSaving) return
    tagsSaving = true
    const session = currentSession.value
    try {
      const tagService = await import('@/api/customerService.js')
      const ids = nextTags.map(tag => String(tag.id))
      await tagService.tagSession(session.id, { tags: ids })
      session.tags = ids
      if (currentSession.value === session) {
        sessionTags.value = nextTags
        tagToAdd.value = null
      }
      ElMessage.success(i18n.global.t('保存成功'))
    } catch (error) {
      if (!isUserReportedError(error)) ElMessage.error(error?.message || i18n.global.t('保存失败'))
    } finally {
      tagsSaving = false
    }
  }
  const addSessionTag = async (tagId) => {
    if (!tagId || !currentSession.value) return
    if (sessionTags.value.some(tag => String(tag.id) === String(tagId))) {
      ElMessage.warning(i18n.global.t('标签已存在'))
      return
    }
    const tag = allTags.value.find(item => String(item.id) === String(tagId))
    if (tag) await saveSessionTags([...sessionTags.value, tag])
  }
  const removeSessionTag = async (tag) => {
    await saveSessionTags(sessionTags.value.filter(item => String(item.id) !== String(tag.id)))
  }

  const loadQuickReplies = async () => {
    try {
      const [rRes] = await Promise.all([
        getQuickReplies().catch(() => ({ data: [] })),
        getQuickReplyCategories().catch(() => ({ data: [] }))
      ])
      const data = Array.isArray(rRes) ? rRes : (rRes?.data || rRes?.list || [])
      allQuickReplies.value = Array.isArray(data) ? data : data.list || []
      quickReplies.value = allQuickReplies.value
    } catch {
      allQuickReplies.value = []
      quickReplies.value = []
    }
  };

  const onQuickReplySearch = () => {
    const kw = quickReplySearch.value.trim().toLowerCase()
    if (!kw) {
      quickReplies.value = allQuickReplies.value
      return
    }
    quickReplies.value = allQuickReplies.value.filter(
      (r) =>
        r.title?.toLowerCase().includes(kw) ||
        r.content?.toLowerCase().includes(kw) ||
        r.category?.toLowerCase().includes(kw)
    );
  }

  const insertQuickReply = (reply) => {
    if (!reply) return
    inputMsg.value = reply.content
    ElMessage.success(`已插入：${reply.title}`)
  }

  const loadAiSuggestions = async () => {
    if (!currentSession.value) {
      aiSuggestions.value = []
      return
    }
    const sid = currentSession.value.id
    const version = ++suggestionsRequestVersion
    try {
      const res = await getAISuggestions(currentSession.value.sessionId || sid)
      if (currentSession.value?.id !== sid || version !== suggestionsRequestVersion) return
      const data = res || [];
      aiSuggestions.value = Array.isArray(data) ? data : data.list || []
    } catch {
      if (currentSession.value?.id === sid && version === suggestionsRequestVersion) aiSuggestions.value = []
    }
  };

  const useAiSuggestion = async (suggestion) => {
    if (!suggestion || suggestion.is_used || !currentSession.value || adoptingSuggestions.has(suggestion.id)) return
    const version = messageRequestVersion
    const initialDraft = inputMsg.value
    adoptingSuggestions.add(suggestion.id)
    try {
      if (useAISuggestion) {
        await useAISuggestion(suggestion.id)
      }
      if (version !== messageRequestVersion || inputMsg.value !== initialDraft) return
      inputMsg.value = suggestion.suggestion;
      suggestion.is_used = true
      ElMessage.success(i18n.global.t('已采纳，可直接发送'))
    } catch (e) {
      if (!isUserReportedError(e)) ElMessage.error(i18n.global.t('采纳失败'))
    } finally {
      adoptingSuggestions.delete(suggestion.id)
    }
  }

  const loadCustomerProfile = async () => {
    if (!currentSession.value) return
    const customerId = currentSession.value.customerId
    const sid = currentSession.value.id
    const version = ++profileRequestVersion
    if (typeof customerId !== 'string' || !customerId.trim()) {
      profileStats.value = { messageCount: 0, sessionCount: 0, aiReplyCount: 0 }
      profileTags.value = []
      return
    }
    try {
      const queryId = encodeURIComponent(customerId)
      const [statsRes, tagsRes] = await Promise.all([
        getCustomerStats(queryId).catch(() => null),
        getCustomerTags(queryId).catch(() => null)
      ])
      if (currentSession.value?.id !== sid || currentSession.value.customerId !== customerId || version !== profileRequestVersion) return
      const stats = statsRes?.session_stats || statsRes || {}
      profileStats.value = {
        messageCount: Number(stats.total_messages ?? stats.messageCount ?? 0),
        sessionCount: Number(stats.total_sessions ?? stats.sessionCount ?? 0),
        aiReplyCount: Number(stats.ai_replies ?? stats.aiReplyCount ?? 0)
      }
      const tagsData = Array.isArray(tagsRes) ? tagsRes : (tagsRes?.tags || tagsRes?.list || [])
      profileTags.value = Array.isArray(tagsData) && (tagsRes?.user_id == null || tagsRes.user_id === customerId) ? tagsData : []
    } catch (e) {
      if (currentSession.value?.id === sid && version === profileRequestVersion) console.warn('[profile] load failed:', e)
    }
  };

  const clearScope = () => {
    scopeVersion++
    currentSession.value = null
    messageRequestVersion++
    profileRequestVersion++
    suggestionsRequestVersion++
    inputMsg.value = ''
    messages.value = []
    drafts.clear()
    pendingReplies.clear()
    switchingSessions.clear()
    awaitingConfirmation.clear()
    adoptingSuggestions.clear()
    knownMessageIds.clear()
    knownCorrelations.clear()
    messageArrivals.clear()
    messageTotalKnown = false
    messageReadTotal = 0
    messageReadVersion = 0
    messageArrivalVersion = 0
    messageStateVersion++
    messageCountNeedsReconciliation = false
    messageCountReconciliation = null
    Object.assign(messagePagination, { page: 1, pageSize: 50, total: 0 })
    aiSuggestions.value = []
    sessionTags.value = []
    profileTags.value = []
    profileStats.value = { messageCount: 0, sessionCount: 0, aiReplyCount: 0 }
    myAgentId.value = null
    if (agentSocketInst) { agentSocketInst.close(); agentSocketInst = null }
  }
  watch(() => JSON.stringify([userStore.userInfo.tenant_id, userStore.userInfo.id]), clearScope, { flush: 'sync' })
  onUnmounted(clearScope)

  return {
    currentSession,
    messages,
    messagesRef,
    messagePagination,
    changeMessagePage,
    currentHandler,
    replySending,
    switchingSessions,
    isSessionClosed,
    allTags,
    sessionTags,
    tagToAdd,
    quickReplies,
    quickReplySearch,
    aiSuggestions,
    myAgentId,
    profileStats,
    profileTags,
    setActions,    setupAgentSocket,
    selectSession,
    sendMessage,
    scrollToBottom,
    loadAllTags,
    addSessionTag,
    removeSessionTag,
    loadSessionTags,
    loadQuickReplies,
    onQuickReplySearch,
    insertQuickReply,
    loadAiSuggestions,
    useAiSuggestion,
    loadCustomerProfile
  }
}
