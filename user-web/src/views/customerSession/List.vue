<template>
  <div class="customer-session-page">
    <el-card class="header-card">
      <div>
        <h2>{{ $t('客户会话管理') }}</h2>
        <p class="subtitle">
          统一管理多渠道客户对话 · 集成坐席状态 / 快捷回复 / 标签 / AI 建议 / 三栏看板
        </p>
      </div>
      <div class="header-actions">
        <el-select
          v-model="myStatus"
          size="default"
          style="width: 130px"
          @change="handleStatusChange"
        >
          <el-option value="online">
            <span style="display:inline-block;width:8px;height:8px;border-radius:50%;background:#10B981;margin-right:8px;vertical-align:middle;" />{{ $t('在线') }}
          </el-option>
          <el-option value="busy">
            <span style="display:inline-block;width:8px;height:8px;border-radius:50%;background:#F59E0B;margin-right:8px;vertical-align:middle;" />{{ $t('忙碌') }}
          </el-option>
          <el-option value="offline">
            <span style="display:inline-block;width:8px;height:8px;border-radius:50%;background:#94A3B8;margin-right:8px;vertical-align:middle;" />{{ $t('离线') }}
          </el-option>
        </el-select>

        <el-button @click="openBlacklistDialog">
          <el-icon><Warning /></el-icon>
          黑名单管理
        </el-button>
        <el-button
          type="primary"
          @click="showCreateSession"
        >
          <el-icon><Plus /></el-icon>
          {{ $t('新建会话') }}
        </el-button>
      </div>
    </el-card>

    <div class="main-content">
      <div class="session-list">
        <el-card v-loading="sessionsLoading">
          <template #header>
            <div class="card-header">
              <span>{{ $t('会话列表') }}</span>
              <el-select
                v-model="filterStatus"
                :empty-values="[null, undefined]"
                size="small"
                style="width: 120px"
              >
                <el-option
                  :label="$t('全部')"
                  value=""
                />
                <el-option
                  :label="$t('进行中')"
                  value="__active__"
                />
                <el-option
                  :label="$t('待处理')"
                  value="pending"
                />
                <el-option
                  :label="$t('AI处理')"
                  value="ai_handling"
                />
                <el-option
                  :label="$t('人工')"
                  value="human_handling"
                />
                <el-option
                  :label="$t('等待')"
                  value="waiting"
                />
                <el-option
                  :label="$t('已解决')"
                  value="resolved"
                />
                <el-option
                  :label="$t('已关闭')"
                  value="closed"
                />
              </el-select>
            </div>
          </template>
          <div
            v-for="session in filteredSessions"
            :key="session.id"
            class="session-item"
            role="button"
            tabindex="0"
            :class="{ active: currentSession?.id === session.id, blacklisted: blacklistedSessionIds.includes(session.id) }"
            @click="selectSession(session)"
            @keydown.enter.prevent="selectSession(session)"
            @keydown.space.prevent="selectSession(session)"
          >
            <el-avatar :size="40">
              {{ session.customerName?.charAt(0) }}
            </el-avatar>
            <div class="session-info">
              <div class="session-top">
                <span class="name">{{ session.customerName }}</span>
                <span class="time">{{ formatTime(session.lastTime) }}</span>
              </div>
              <div class="preview">
                {{ session.lastMessage }}
              </div>
              <div class="session-meta">
                <el-tag
                  :type="session.handlerType === 'human' ? 'success' : 'info'"
                  size="small"
                  effect="plain"
                >
                  <el-icon style="vertical-align: middle">
                    <component :is="session.handlerType === 'human' ? User : MagicStick" />
                  </el-icon>
                  {{ session.handlerType === 'human' ? '人工' : 'AI' }}
                </el-tag>
                <el-tag
                  size="small"
                  effect="plain"
                >
                  {{ catalog.channelLabel(session.channel) }}
                </el-tag>

                <el-tag
                  v-if="blacklistedSessionIds.includes(session.id)"
                  size="small"
                  type="danger"
                  effect="dark"
                >
                  已拉黑
                </el-tag>
              </div>
            </div>
            <el-badge
              v-if="session.unread"
              :value="session.unread"
            />
          </div>
          <el-empty
            v-if="!sessionsLoading && filteredSessions.length === 0"
            description="暂无会话"
            :image-size="80"
          />
          <template #footer>
            <el-pagination
              size="small"
              layout="prev, pager, next, total"
              :pager-count="5"
              :current-page="sessionPage.page"
              :page-size="sessionPage.size"
              :total="sessionPage.total"
              @current-change="changeSessionPage"
            />
          </template>
        </el-card>
      </div>


      <div class="chat-area">
        <el-card v-if="currentSession">
          <template #header>
            <div class="chat-header">
              <div class="customer-info">
                <h3>{{ currentSession.customerName }}</h3>
                <span class="channel">{{ catalog.channelLabel(currentSession.channel) }}</span>

                <el-tag
                  :type="currentHandler === 'human' ? 'success' : 'info'"
                  size="small"
                  effect="dark"
                  class="handler-tag"
                >
                  <span
                    class="status-dot"
                    :class="currentHandler"
                  />
                  <el-icon style="vertical-align: middle">
                    <component :is="currentHandler === 'human' ? User : MagicStick" />
                  </el-icon>
                  {{ currentHandler === 'human' ? '人工接管' : 'AI 托管' }}
                </el-tag>

                <div class="session-tags">
                  <el-tag
                    v-for="tag in sessionTags"
                    :key="tag.id"
                    :color="tag.color || '#4F46E5'"
                    effect="dark"
                    size="small"
                    closable
                    style="color: #fff; margin-right: 6px"
                    @close="removeSessionTag(tag)"
                  >
                    {{ tag.name }}
                  </el-tag>
                  <el-select
                    v-model="tagToAdd"
                    placeholder="+ 添加标签"
                    size="small"
                    style="width: 110px"
                    clearable
                    filterable
                    @change="addSessionTag"
                  >
                    <el-option
                      v-for="tag in allTags"
                      :key="tag.id"
                      :label="tag.name"
                      :value="tag.id"
                    />
                  </el-select>
                </div>
              </div>
              <div class="header-actions">
                <el-button
                  v-if="currentHandler === 'ai'"
                  type="success"
                  size="small"
                  :icon="User"
                  :loading="actionPending"
                  :disabled="isSessionClosed || sending"
                  @click="runSessionAction('handleTakeover')"
                >
                  接管会话
                </el-button>
                <el-button
                  v-else
                  type="warning"
                  size="small"
                  :icon="MagicStick"
                  :loading="actionPending"
                  :disabled="isSessionClosed || sending"
                  @click="runSessionAction('handleRelease')"
                >
                  释放回 AI
                </el-button>
                <el-button
                  size="small"
                  :disabled="isSessionClosed || actionPending || sending"
                  @click="runSessionAction('closeSession')"
                >
                  结束会话
                </el-button>
              </div>
            </div>
          </template>


          <div
            v-if="aiSuggestions.length > 0"
            class="ai-suggestion-bar"
          >
            <div class="ai-bar-title">
              <el-icon style="color: #4F46E5">
                <MagicStick />
              </el-icon>
              <span>AI 建议 ({{ aiSuggestions.length }})</span>
              <el-button
                link
                size="small"
                style="margin-left: auto"
                @click="loadAiSuggestions"
              >
                刷新
              </el-button>
            </div>
            <div class="ai-suggestions">
              <div
                v-for="s in aiSuggestions.slice(0, 3)"
                :key="s.id"
                class="ai-suggestion-item"
                role="button"
                :aria-disabled="s.is_used || !canReply || adopting || sending"
                tabindex="0"
                @click="useAiSuggestion(s)"
                @keydown.enter.prevent="useAiSuggestion(s)"
                @keydown.space.prevent="useAiSuggestion(s)"
              >
                <div class="ai-text">
                  {{ s.suggestion }}
                </div>
                <div class="ai-meta">
                  <el-tag
                    size="small"
                    :type="s.is_used ? 'success' : 'info'"
                  >
                    {{ s.is_used ? $t('已采纳') : '置信度 ' + Math.round((s.confidence || 0) * 100) + '%' }}
                  </el-tag>
                  <el-button
                    v-if="!s.is_used"
                    link
                    type="primary"
                    size="small"
                    :disabled="!canReply || adopting || sending"
                    @click.stop="useAiSuggestion(s)"
                  >
                    {{ suggestionText('adoptToDraft') }}
                  </el-button>
                </div>
              </div>
            </div>
          </div>

          <el-pagination
            v-if="messagePage.total > messagePage.size"
            size="small"
            layout="prev, pager, next, total"
            :current-page="messagePage.page"
            :page-size="messagePage.size"
            :total="messagePage.total"
            @current-change="loadMessages"
          />
          <div
            ref="messagesRef"
            v-loading="messagesLoading"
            class="messages"
          >
            <div
              v-for="msg in messages"
              :key="msg.id"
              class="message"
              :class="{ mine: msg.direction === 'out' }"
            >
              <el-avatar
                :size="36"
                class="avatar"
              >
                <el-icon v-if="msg.senderType === 'ai'">
                  <MagicStick />
                </el-icon>
                <span v-else>{{ msg.from?.charAt(0) }}</span>
              </el-avatar>
              <div class="bubble">
                <div
                  v-if="msg.senderType === 'ai'"
                  class="sender-tag"
                >
                  AI 助手
                </div>
                <div
                  v-else-if="msg.senderType === 'agent'"
                  class="sender-tag agent"
                >
                  {{ msg.from }}
                </div>
                <div class="content">
                  {{ msg.content }}
                </div>
                <div class="time">
                  {{ fmtTime(msg.createdAt) }}
                </div>
              </div>
            </div>
          </div>


          <div
            :key="currentSession.id"
            class="input-area"
          >
            <div
              v-if="canReply && (quickReplies.length > 0 || quickReplySearch)"
              class="quick-replies-bar"
            >
              <el-dropdown
                trigger="click"
                @command="insertQuickReply"
              >
                <el-button
                  size="small"
                  plain
                >
                  <el-icon><ChatLineSquare /></el-icon>
                  快捷回复 ({{ quickReplies.length }})
                </el-button>
                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item
                      v-for="r in quickReplies"
                      :key="r.id"
                      :command="r"
                    >
                      <div class="quick-reply-item">
                        <div class="qr-title">
                          <el-tag size="small">
                            {{ r.category || '通用' }}
                          </el-tag>
                          <span>{{ r.title }}</span>
                        </div>
                        <div class="qr-content">
                          {{ r.content }}
                        </div>
                      </div>
                    </el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>
              <el-input
                v-model="quickReplySearch"
                size="small"
                placeholder="搜索关键词触发快捷回复..."
                style="flex: 1; margin-left: 10px"
                clearable
                @input="onQuickReplySearch"
              />
            </div>


            <el-alert
              v-if="currentHandler === 'ai' && !isSessionClosed"
              type="info"
              :closable="false"
              show-icon
              style="margin-bottom: 10px"
            >
              <template #title>
                AI 正在处理该会话。如需人工回复，请先点击右上角 <b>「接管会话」</b> 按钮。
              </template>
            </el-alert>

            <el-input
              v-model="inputMsg"
              type="textarea"
              :rows="3"
              :disabled="!canReply"
              :placeholder="isSessionClosed ? '会话已结束，无法再发送消息' : (currentHandler === 'ai' ? 'AI 托管中（请先接管）' : '输入消息... (Ctrl+Enter 发送)')"
              @keydown.ctrl.enter.prevent="sendMessage"
            />
            <div class="input-actions">
              <el-button
                :disabled="!canReply"
                @click="insertTemplate"
              >
                话术模板
              </el-button>
              <el-button
                type="primary"
                :loading="sending"
                :disabled="!inputMsg.trim() || !canReply || sending || adopting"
                @click="sendMessage"
              >
                发送 (Ctrl+Enter)
              </el-button>
            </div>
          </div>
        </el-card>
        <el-empty
          v-else
          description="请从左侧选择会话"
        />
      </div>


      <CustomerProfilePanel
        v-if="currentSession"
        v-model:sop-stage="sopStage"
        :current-session="currentSession"
        :profile-stats="profileStats"
        :profile-tags="profileTags"
        @refresh="loadCustomerProfile"
        @save-sop-stage="saveSopStage"
        @send-coupon="canReply && sendCoupon()"
        @send-product-card="canReply && sendProductCard()"
        @blacklist="runSessionAction('blacklist')"
        @close-session="runSessionAction('closeSession')"
        @ai-summary="aiSummaryCurrent"
        @export-transcript="exportTranscriptCurrent"
        @snooze="snoozeCurrent"
        @set-priority="runSessionAction('setPriorityCurrent')"
      />
    </div>


    <BlacklistDialog
      v-model="blacklistDialogVisible"
      :blacklist-items="blacklistItems"
      :blacklist-loading="blacklistLoading"
      @reload="loadBlacklist"
      @unblacklist="handleUnblacklist"
    />
  </div>
</template>

<script setup>
import { rtNum } from '@/utils/runtimeConfig'
import { computed, nextTick, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import { MagicStick, User, ChatLineSquare, Warning, Plus } from '@element-plus/icons-vue'
import { getMyAgent, getOnlineAgents, useAISuggestion } from '@/api/customerService.js'
import { getSessions, getSessionMessages, sendMessage as postMessage } from '@/api/customerSession.js'
import { isUserReportedError } from '@/utils/errorReporting'
import i18n from '@/i18n'
import { useChannelCatalogStore } from '@/stores/channelCatalog'
import { formatTime, mapSession, useSessionFilters } from './composables/useSessionFilters'
import { useSessionList } from './composables/useSessionList'
import { useSessionActions } from './composables/useSessionActions'
import CustomerProfilePanel from './components/CustomerProfilePanel.vue'
import BlacklistDialog from './components/BlacklistDialog.vue'
import { fmtTime } from '@/utils/time'

const t = (key) => i18n.global.t(key)
const { t: suggestionText } = useI18n({
  useScope: 'local',
  messages: {
    zh: { adoptToDraft: () => '采纳到草稿' },
    en: { adoptToDraft: () => 'Use as draft' }
  }
})
const route = useRoute()
const catalog = useChannelCatalogStore()
const sessions = ref([])
const { filterStatus, filteredSessions, findSession, upsertSession, ACTIVE_STATUSES } = useSessionFilters(sessions)
const drafts = reactive(new Map())
const sendingIds = reactive(new Set())
const adoptingIds = reactive(new Set())
const pendingActions = reactive(new Set())
const inputMsg = computed({
  get: () => drafts.get(currentSession.value?.id)?.text || '',
  set(text) {
    const id = currentSession.value?.id
    if (!id) return
    if (text || adoptingIds.has(id)) drafts.set(id, { text })
    else drafts.delete(id)
  }
})
const list = useSessionList({ sessions, inputMsg, findSession, upsertSession })
const {
  currentSession, messages: incomingMessages, messagesRef, currentHandler,
  allTags, sessionTags, tagToAdd,
  quickReplies, quickReplySearch,
  aiSuggestions, myAgentId, profileStats, profileTags,
  setupAgentSocket, scrollToBottom,
  loadAllTags, loadSessionTags, addSessionTag, removeSessionTag,
  loadQuickReplies, onQuickReplySearch, insertQuickReply,
  loadAiSuggestions, loadCustomerProfile
} = list

const isSessionClosed = computed(() => !ACTIVE_STATUSES.includes(currentSession.value?.status))
const sending = computed(() => sendingIds.has(currentSession.value?.id))
const adopting = computed(() => adoptingIds.has(currentSession.value?.id))
const actionPending = computed(() => pendingActions.has(currentSession.value?.id))
const canReply = computed(() => !!currentSession.value?.id && currentHandler.value === 'human' &&
  !isSessionClosed.value && !actionPending.value)

const actions = useSessionActions({ currentSession, currentHandler, inputMsg, myAgentId })
const {
  myStatus, sopStage, blacklistedSessionIds,
  blacklistDialogVisible, blacklistItems, blacklistLoading,
  setReload,
  aiSummaryCurrent, exportTranscriptCurrent, snoozeCurrent, showCreateSession,
  saveSopStage, sendCoupon, sendProductCard,
  openBlacklistDialog, loadBlacklist, handleUnblacklist, handleStatusChange
} = actions

setReload(loadSessions)

async function runSessionAction(action) {
  const session = currentSession.value
  if (!session || actionPending.value || sending.value) return
  if (isSessionClosed.value && action !== 'setPriorityCurrent' && action !== 'blacklist') return
  const target = ref(session)
  const boundActions = useSessionActions({ currentSession: target, inputMsg, myAgentId })
  pendingActions.add(session.id)
  try {
    await boundActions[action]()
    const blacklisted = boundActions.blacklistedSessionIds.value.includes(session.id)
    if (blacklisted && !blacklistedSessionIds.value.includes(session.id)) blacklistedSessionIds.value.push(session.id)
    if (!target.value || blacklisted) {
      session.status = 'closed'
      if (currentSession.value?.id === session.id) selectSession(null)
      await loadSessions()
    }
  } finally {
    pendingActions.delete(session.id)
  }
}

const insertTemplate = () => {
  inputMsg.value = '您好，请问有什么可以帮您？'
}

let selectionVersion = 0
async function useAiSuggestion(suggestion) {
  if (!canReply.value || sending.value || adopting.value || !suggestion?.id || suggestion.is_used ||
      !aiSuggestions.value.includes(suggestion)) return
  const { id, sessionId } = currentSession.value
  if (suggestion.session_id && String(suggestion.session_id) !== String(sessionId || id)) return
  const version = selectionVersion
  const original = drafts.get(id)
  adoptingIds.add(id)
  try {
    await useAISuggestion(suggestion.id)
    if (version !== selectionVersion) return
    const adopted = aiSuggestions.value.find(item => item.id === suggestion.id)
    if (adopted) adopted.is_used = true
    if (!canReply.value || drafts.get(id) !== original) return
    inputMsg.value = suggestion.suggestion
    ElMessage.success(t('已采纳，可直接发送'))
  } catch (error) {
    if (version === selectionVersion && !isUserReportedError(error)) ElMessage.error(t('采纳失败'))
  } finally {
    adoptingIds.delete(id)
    if (!drafts.get(id)?.text) drafts.delete(id)
  }
}

const messagePage = reactive({ page: 1, size: 50, total: 0 })
const messagesLoading = ref(false)
const messages = ref([])
let messageVersion = 0

function mapMessage(message) {
  const visitor = ['visitor', 'user'].includes(message.sender_type)
  return {
    id: message.id,
    direction: visitor ? 'in' : 'out',
    senderType: message.sender_type,
    from: message.sender_name || (visitor ? '访客' : message.sender_type === 'ai' ? 'AI 助手' : '客服'),
    content: message.content,
    createdAt: message.created_at
  }
}

const rowsOf = response => Array.isArray(response) ? response : response?.list || []
const lastMessagePage = () => Math.max(1, Math.ceil(messagePage.total / messagePage.size))

function appendIncoming() {
  if (messagesLoading.value || !incomingMessages.value.length) return
  const latest = messagePage.page === lastMessagePage()
  for (const message of incomingMessages.value.splice(0)) {
    if (messages.value.some(row => row.id === message.id)) continue
    messagePage.total++
    if (!latest) continue
    if (messages.value.length >= messagePage.size) {
      messages.value = []
      messagePage.page++
    }
    messages.value.push(message)
  }
  if (latest) nextTick(scrollToBottom)
}

watch(() => incomingMessages.value.length, appendIncoming)

async function loadMessages(page) {
  const session = currentSession.value
  if (!session) return
  const version = ++messageVersion
  messagesLoading.value = true
  messages.value = []
  try {
    let response = await getSessionMessages(session.id, page ? { page, page_size: messagePage.size } : undefined)
    if (version !== messageVersion) return
    const total = response?.total ?? rowsOf(response).length
    const latest = Math.max(1, Math.ceil(total / messagePage.size))
    if (!page && latest > 1) {
      response = await getSessionMessages(session.id, { page: latest, page_size: messagePage.size })
      if (version !== messageVersion) return
    }
    messagePage.page = page || latest
    messagePage.total = response?.total ?? total
    messages.value = rowsOf(response).map(mapMessage)
    await nextTick()
    if (version === messageVersion) scrollToBottom()
  } catch (error) {
    if (version === messageVersion && !isUserReportedError(error)) ElMessage.error(t('加载会话消息失败'))
  } finally {
    if (version === messageVersion) {
      messagesLoading.value = false
      appendIncoming()
    }
  }
}

async function sendMessage() {
  if (!canReply.value || sending.value || adopting.value) return
  const session = currentSession.value
  const draft = drafts.get(session.id)
  const content = draft?.text.trim()
  if (!content) return
  sendingIds.add(session.id)
  try {
    const message = await postMessage({ sessionId: session.id, content, sender_id: myAgentId.value })
    if (!message?.id || (message.session_id && session.sessionId && message.session_id !== session.sessionId)) {
      ElMessage.warning(t('commerce.actionError'))
      return
    }
    if (drafts.get(session.id) === draft) drafts.delete(session.id)
    session.lastMessage = message.content
    session.lastTime = message.created_at
    if (currentSession.value?.id === session.id) incomingMessages.value.push(mapMessage(message))
  } catch (error) {
    if (!isUserReportedError(error)) ElMessage.error(`${session.customerName} · ${t('发送失败')}`)
  } finally {
    sendingIds.delete(session.id)
  }
}

function selectSession(session) {
  selectionVersion++
  messageVersion++
  currentSession.value = session
  messagesLoading.value = false
  messagePage.page = 1
  messagePage.total = 0
  messages.value = []
  incomingMessages.value = []
  aiSuggestions.value = []
  tagToAdd.value = null
  sopStage.value = ''
  quickReplySearch.value = ''
  onQuickReplySearch()
  profileStats.value = { messageCount: 0, sessionCount: 0, aiReplyCount: 0 }
  profileTags.value = []
  loadSessionTags()
  if (!session) return
  loadAiSuggestions()
  loadCustomerProfile()
  loadMessages()
}

const sessionPage = reactive({ page: 1, size: 20, total: 0 })
const sessionsLoading = ref(false)
const maxPageSize = 100
let listVersion = 0
let disposed = false

function changeSessionPage(page) {
  selectSession(null)
  sessions.value = []
  sessionPage.page = page
  loadSessions()
}

watch(filterStatus, () => {
  sessionPage.size = 20
  changeSessionPage(1)
})

async function activeSessionPage(page, size, version) {
  const end = page * size
  const pageSize = Math.min(end, maxPageSize)
  const results = await Promise.all(ACTIVE_STATUSES.map(async status => {
    const rows = []
    let total = 0
    for (let index = 1; version === listVersion; index++) {
      const result = await getSessions({ status, page: index, page_size: pageSize })
      const batch = rowsOf(result)
      rows.push(...batch)
      total = result?.total ?? rows.length
      if (!batch.length || rows.length >= Math.min(total, end)) break
    }
    return { rows, total }
  }))
  const ordered = results.flatMap(result => result.rows).sort((left, right) =>
    (right.priority || 0) - (left.priority || 0) ||
    (Date.parse(right.last_message_at) || 0) - (Date.parse(left.last_message_at) || 0) || right.id - left.id)
  return { list: ordered.slice(end - size, end), total: results.reduce((sum, result) => sum + result.total, 0) }
}

function displaySessions(response, page, size) {
  const rows = rowsOf(response)
  sessions.value = rows.map(row => ({
    ...mapSession(row), customerName: row.user_name || '访客', channel: row.platform || 'web',
    status: row.status, priority: row.priority
  }))
  Object.assign(sessionPage, { page, size, total: response?.total ?? rows.length })
}

async function loadSessions() {
  const version = ++listVersion
  const { page, size } = sessionPage
  const status = filterStatus.value
  const params = { page, page_size: size }
  if (status) params.status = status
  sessionsLoading.value = true
  try {
    const response = status === '__active__'
      ? await activeSessionPage(page, size, version)
      : await getSessions(!status && page === 1 && size === 20 ? undefined : params)
    if (version !== listVersion) return
    displaySessions(response, page, size)
    return version
  } catch (error) {
    if (version === listVersion && !isUserReportedError(error)) ElMessage.error(t('加载失败'))
  } finally {
    if (version === listVersion) sessionsLoading.value = false
  }
}

async function openDeepLink(deepLinkId, version) {
  const first = findSession(deepLinkId)
  if (first) return selectSession(first)
  const selection = selectionVersion
  let size = rtNum('frontend_ui', 'deep_link_scan_page_size', 500)
  try {
    for (let page = 1; ; page++) {
      const response = await getSessions({ page, page_size: size })
      if (version !== listVersion || selection !== selectionVersion) return
      const rows = rowsOf(response)
      size = Math.min(size, maxPageSize)
      if (rows.some(row => row.session_id === deepLinkId || String(row.id) === String(deepLinkId))) {
        displaySessions(response, page, size)
        selectSession(findSession(deepLinkId))
        return
      }
      if (rows.length < size || page * size >= (response?.total ?? rows.length)) break
    }
    console.warn('[customerSession] 深链指定的会话不在当前列表内:', deepLinkId)
    ElMessage.warning(`未找到会话 ${deepLinkId}，它可能已不在可加载的会话范围内`)
  } catch (error) {
    if (version === listVersion && selection === selectionVersion && !isUserReportedError(error)) ElMessage.error(t('加载失败'))
  }
}

onUnmounted(() => {
  disposed = true
  listVersion++
  messageVersion++
  selectionVersion++
})

onMounted(async () => {
  catalog.ensure()
  const version = await loadSessions()
  const deepLinkId = route.query?.session_id
  if (deepLinkId && version === listVersion) await openDeepLink(deepLinkId, version)
  if (disposed) return
  await Promise.all([loadAllTags(), loadQuickReplies()]);
  if (disposed) return
  try {
    const res = await getMyAgent()
    if (disposed) return
    const me = res;
    if (me?.agent_id) {
      myAgentId.value = me.agent_id
      myStatus.value = me.status || 'offline'
      setupAgentSocket()
      return
    }
  } catch (e) { console.warn("[request] 后台调用失败(已忽略):", e) }
  try {
    const res = await getOnlineAgents()
    if (disposed) return
    const list = res || [];
    const arr = Array.isArray(list) ? list : list.list || []
    if (arr.length > 0) {
      myAgentId.value = arr[0].agent_id
      myStatus.value = arr[0].status || 'offline'
      setupAgentSocket()
    }
  } catch (e) { console.warn("[request] 后台调用失败(已忽略):", e) }
});

</script>

<style scoped lang="scss">
.customer-session-page {
  padding: 20px;
  height: calc(100vh - 100px);
  display: flex;
  flex-direction: column;
}
.header-card {
  margin-bottom: 20px;
  :deep(.el-card__body) {
    display: flex;
    justify-content: space-between;
    align-items: center;
  }
  h2 { margin: 0 0 8px 0; }
  .subtitle { color: #909399; margin: 0; }
  .header-actions { display: flex; gap: 10px; align-items: center; }
}
.main-content {
  flex: 1;
  display: grid;
  grid-template-columns: 320px 1fr 320px;
  gap: 16px;
  min-height: 0;
}
.session-list, .chat-area {
  display: flex;
  flex-direction: column;
  min-height: 0;
}
.session-list :deep(.el-card),
.chat-area :deep(.el-card) {
  flex: 1;
  display: flex;
  flex-direction: column;
}
.session-list :deep(.el-card__body) {
  flex: 1;
  overflow-y: auto;
  padding: 0;
}
.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.session-item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px 15px;
  border-bottom: 1px solid #ebeef5;
  cursor: pointer;
  &:hover { background: #f5f7fa; }
  &.active { background: #ecf5ff; }
  &.blacklisted {
    opacity: 0.7;
    border-left: 3px solid #F56C6C;
  }
  .session-info { flex: 1; min-width: 0; }
  .session-top { display: flex; justify-content: space-between; }
  .name { font-weight: bold; }
  .time { color: #909399; font-size: 12px; }
  .preview {
    color: #909399;
    font-size: 13px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    margin: 2px 0;
  }
  .session-meta {
    display: flex;
    gap: 4px;
    flex-wrap: wrap;
    margin-top: 2px;
  }
}
.chat-area :deep(.el-card__body) {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  padding: 0;
}
.chat-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  width: 100%;
  flex-wrap: wrap;
  gap: 8px;
  h3 { margin: 0; }
  .channel { color: #909399; font-size: 12px; }
  .customer-info { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
  .session-tags { display: flex; align-items: center; gap: 4px; flex-wrap: wrap; }
  .header-actions { display: flex; gap: 6px; }
  .handler-tag {
    font-weight: 600;
    display: inline-flex;
    align-items: center;
    gap: 4px;
    .status-dot {
      display: inline-block;
      width: 8px;
      height: 8px;
      border-radius: 50%;
      margin-right: 2px;
      &.ai {
        background: #10B981;
        box-shadow: 0 0 0 0 rgba(16, 185, 129, 0.6);
        animation: ai-pulse 1.6s ease-out infinite;
      }
      &.human {
        background: #3B82F6;
      }
    }
  }
}
@keyframes ai-pulse {
  0% { box-shadow: 0 0 0 0 rgba(16, 185, 129, 0.6); }
  70% { box-shadow: 0 0 0 6px rgba(16, 185, 129, 0); }
  100% { box-shadow: 0 0 0 0 rgba(16, 185, 129, 0); }
}
.ai-suggestion-bar {
  padding: 10px 20px;
  background: linear-gradient(180deg, #ecf5ff 0%, #f5f7fa 100%);
  border-bottom: 1px solid #ebeef5;
  .ai-bar-title {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 13px;
    font-weight: 600;
    color: #4F46E5;
    margin-bottom: 8px;
  }
  .ai-suggestions {
    display: flex;
    gap: 8px;
    overflow-x: auto;
  }
  .ai-suggestion-item {
    min-width: 220px;
    max-width: 320px;
    background: #fff;
    border: 1px solid #dcdfe6;
    border-radius: 6px;
    padding: 8px 10px;
    cursor: pointer;
    transition: all 0.2s;
    &:hover {
      border-color: #4F46E5;
      box-shadow: 0 2px 8px rgba(64, 158, 255, 0.15);
    }
    .ai-text {
      font-size: 13px;
      line-height: 1.4;
      color: #303133;
      margin-bottom: 6px;
      display: -webkit-box;
      -webkit-line-clamp: 2;
      -webkit-box-orient: vertical;
      overflow: hidden;
    }
    .ai-meta {
      display: flex;
      justify-content: space-between;
      align-items: center;
    }
  }
}
.messages {
  flex: 1;
  overflow-y: auto;
  padding: 20px;
}
.message {
  display: flex;
  gap: 10px;
  margin-bottom: 15px;
  &.mine {
    flex-direction: row-reverse;
    .bubble { background: #4F46E5; color: white; }
    .sender-tag { color: rgba(255,255,255,0.85); }
  }
}
.bubble {
  max-width: 60%;
  background: #f5f7fa;
  padding: 10px 15px;
  border-radius: 8px;
  .sender-tag {
    font-size: 11px;
    color: #909399;
    margin-bottom: 4px;
    font-weight: 600;
    &.agent { color: #10B981; }
  }
  .content { line-height: 1.5; }
  .time {
    font-size: 11px;
    color: #909399;
    margin-top: 5px;
    text-align: right;
  }
}
.input-area {
  padding: 15px;
  border-top: 1px solid #ebeef5;
  .quick-replies-bar {
    display: flex;
    align-items: center;
    margin-bottom: 10px;
  }
  .input-actions {
    margin-top: 10px;
    text-align: right;
  }
}
.quick-reply-item {
  padding: 4px 0;
  .qr-title {
    display: flex;
    align-items: center;
    gap: 6px;
    margin-bottom: 4px;
    span { font-weight: 500; }
  }
  .qr-content {
    font-size: 12px;
    color: #909399;
    max-width: 280px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}
</style>
