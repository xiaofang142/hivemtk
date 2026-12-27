<template>
  <section
    class="crm-source-history"
    :aria-label="text.title"
    :aria-busy="loading"
  >
    <div
      ref="controls"
      class="crm-history-controls"
    >
      <el-select
        v-if="sources.length"
        :model-value="selectedKey"
        :aria-label="text.source"
        :placeholder="text.source"
        filterable
        @change="changeSource"
      >
        <el-option
          v-for="source in sources"
          :key="source.source_key"
          :value="source.source_key"
          :label="sourceLabel(source)"
        />
      </el-select>
      <el-button
        v-if="selected"
        class="crm-history-origin"
        type="primary"
        plain
        :disabled="!selected.verified || loading"
        @click="load('origin')"
      >
        {{ text.locate }}
      </el-button>
      <el-button
        v-if="located"
        :disabled="loading"
        @click="load('latest')"
      >
        {{ text.latest }}
      </el-button>
      <el-button
        link
        type="primary"
        @click="showGuide"
      >
        {{ text.help }}
      </el-button>
    </div>
    <dl
      v-if="selected"
      class="crm-history-evidence"
    >
      <div><dt>{{ text.identity }}</dt><dd>{{ selected.verified ? text.verified : text.unverified }}</dd></div>
      <div><dt>{{ text.channel }}</dt><dd>{{ channelName(selected.source_channel) }}</dd></div>
      <div><dt>{{ text.account }}</dt><dd>{{ sourceAccountLabel(selected.source_account_id) }}</dd></div>
      <div><dt>{{ text.first }}</dt><dd>{{ formatDisplayTime(selected.first_touch_at) || '—' }}</dd></div>
      <div><dt>{{ text.last }}</dt><dd>{{ formatDisplayTime(selected.last_touch_at) || '—' }}</dd></div>
    </dl>
    <el-alert
      v-if="selected && !selected.verified"
      type="warning"
      :closable="false"
      :title="text.review"
    />
    <div
      v-if="failed"
      role="alert"
      class="crm-history-status"
    >
      {{ text.failed }}
      <el-button
        link
        type="primary"
        @click="retry"
      >
        {{ text.retry }}
      </el-button>
    </div>
    <div
      v-if="loaded && !failed && locateQuery && !locatedMessageId && messages.length"
      role="status"
      class="crm-history-status"
    >
      {{ text.locateMissing }}
    </div>
    <el-empty
      v-if="!failed && !loading && !messages.length"
      :description="emptyDescription"
      :image-size="72"
    />
    <el-timeline
      v-if="messages.length"
      class="crm-history-list"
    >
      <el-timeline-item
        v-for="item in messages"
        :key="item.id"
        :type="isTarget(item) ? 'success' : item.is_origin ? 'warning' : inbound(item) ? 'primary' : 'success'"
        :class="{ 'crm-history-target-item': isTarget(item) }"
        :timestamp="formatDisplayTime(item.created_at)"
        placement="top"
      >
        <article
          :class="{ 'crm-history-original': item.is_origin, 'crm-history-target': isTarget(item) }"
          :data-target-message="isTarget(item) ? 'true' : undefined"
        >
          <div class="crm-history-speaker">
            <strong>{{ channelName(item.group_code) }} - {{ speakerLabel(item) }}</strong>
            <span v-if="identityLabel(item.sender_name, item.sender_id)">{{ identityLabel(item.sender_name, item.sender_id) }}</span>
            <el-tag
              v-if="item.is_origin"
              size="small"
              type="warning"
            >
              {{ text.original }}
            </el-tag>
            <el-tag
              v-if="isTarget(item)"
              size="small"
              type="success"
            >
              {{ text.target }}
            </el-tag>
            <span v-if="item.is_group">{{ text.group }}</span>
          </div>
          <div
            v-if="item.quote_author_name || item.quote_author_id || item.reply_to_event_id || item.reply_to_seq"
            class="crm-history-quote"
          >
            {{ text.quoted }} {{ identityLabel(item.quote_author_name, item.quote_author_id) || text.unknown }}
          </div>
          <p>{{ item.content || item.content_type || '—' }}</p>
        </article>
      </el-timeline-item>
    </el-timeline>
    <div
      v-if="loading || cursor"
      class="crm-history-status"
      role="status"
    >
      <el-button
        v-if="cursor"
        class="crm-history-older"
        :loading="loading"
        @click="load('older')"
      >
        {{ text.older }}
      </el-button>
      <span v-else>{{ text.loading }}</span>
    </div>
  </section>
</template>

<script setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { ElMessageBox } from 'element-plus'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { getCustomerMessages } from '@/api/customer360.js'
import { useChannelCatalogStore } from '@/stores/channelCatalog'
import { formatDisplayTime, readableAccountName, readableAuthorName } from '@/utils/supplyChainDisplay'

const props = defineProps({
  customerId: { type: String, required: true },
  accountId: { type: String, default: '' },
  sourceAccountId: { type: String, default: '' },
  profileAccount: { type: String, default: '' },
  sessionId: { type: String, default: '' },
  messageId: { type: String, default: '' },
  authorId: { type: String, default: '' }
})
const route = useRoute()
const catalog = useChannelCatalogStore()
const { locale } = useI18n({ useScope: 'global' })
const text = computed(() => locale.value.startsWith('zh') ? {
  title: '沟通记录', source: '选择来源账号和会话', locate: '定位原文', latest: '回到最新',
  identity: '来源身份', channel: '沟通渠道', account: '来源账号', first: '首次触达', last: '末次触达',
  verified: '来源已核实', unverified: '来源待复核', review: '来源待复核，暂时无法核实原消息。', failed: '加载沟通记录失败', retry: '重试',
  empty: '暂无沟通记录', customer: '客户', team: '我方', ai: '我方 AI', system: '系统',
  speaker: '群聊发言人', group: '群', quoted: '引用作者', unknown: '未知', original: '原消息',
  target: '目标消息', locateMissing: '未找到目标消息，可能无权查看或消息不存在',
  older: '查看更早消息', loading: '正在加载沟通记录…', help: '使用说明',
  guide: '选择来源账号和会话，核对原身份与触达时间。定位原文后可继续查看更早消息，或回到最新。'
} : {
  title: 'Message history', source: 'Choose source account and conversation', locate: 'Find original', latest: 'Back to latest',
  identity: 'Source identity', channel: 'Channel', account: 'Source account', first: 'First contact', last: 'Last contact',
  verified: 'Source verified', unverified: 'Source pending review', review: 'Source pending review. The original message could not be verified.', failed: 'Could not load history', retry: 'Retry',
  empty: 'No messages', customer: 'Customer', team: 'Our team', ai: 'Our AI', system: 'System',
  speaker: 'Group speaker', group: 'Group', quoted: 'Quoted author', unknown: 'Unknown', original: 'Original message',
  target: 'Target message', locateMissing: 'Target message not found. It may be inaccessible or no longer exist.',
  older: 'Show older messages', loading: 'Loading messages…', help: 'How to use',
  guide: 'Choose the account and conversation to check the original identity and contact dates. Find the original message, then view older messages or return to the latest.'
})
const routeScopedQuery = key => {
  const routeCustomerId = typeof route.params?.id === 'string' && route.params.id
    ? route.params.id
    : route.query?.id
  if (routeCustomerId && routeCustomerId !== props.customerId) return ''
  const value = route.query?.[key]
  return typeof value === 'string' ? value.trim() : ''
}
const resolvedValue = (propValue, key) => {
  const direct = typeof propValue === 'string' ? propValue.trim() : ''
  return direct || routeScopedQuery(key)
}
const resolvedQuery = computed(() => {
  const sourceAccount = resolvedValue(props.sourceAccountId, 'source_account_id')
  const account = resolvedValue(props.accountId, 'account_id')
  const profileAccount = resolvedValue(props.profileAccount, 'profile_account')
  const accountKey = sourceAccount ? 'source_account_id' : account ? 'account_id' : profileAccount ? 'source_account_id' : ''
  const accountValue = sourceAccount || account || profileAccount
  return {
    accountKey,
    accountValue,
    sessionId: resolvedValue(props.sessionId, 'session_id'),
    messageId: resolvedValue(props.messageId, 'message_id'),
    authorId: resolvedValue(props.authorId, 'author_id')
  }
})
const sources = ref([])
const selectedKey = ref('')
const selected = computed(() => sources.value.find(source => source.source_key === selectedKey.value))
const messages = ref([])
const cursor = ref('')
const located = ref(false)
const locatedMessageId = ref('')
const loaded = ref(false)
const failed = ref(false)
const loading = ref(false)
const retryMode = ref('latest')
const controls = ref(null)
let pending

const locateQuery = computed(() => Boolean(resolvedQuery.value.messageId))
const emptyDescription = computed(() => locateQuery.value && loaded.value && !failed.value
  ? text.value.locateMissing
  : text.value.empty)

const channelName = channel => catalog.channelLabel(channel) || channel || '—'
const sourceAccountLabel = accountId => {
  const label = catalog.accountLabel(accountId)
  if (!label || label === String(accountId)) return text.value.unknown
  return readableAccountName(label, text.value.unknown)
}
const sourceLabel = source => [
  channelName(source.source_channel),
  sourceAccountLabel(source.source_account_id),
  source.verified ? text.value.verified : text.value.unverified,
  formatDisplayTime(source.first_touch_at || source.last_touch_at, '')
].filter(Boolean).join(' · ')
const identityLabel = (name, id) => readableAuthorName(name, id, '', '')
const inbound = item => item.direction ? item.direction === 'inbound' : ['customer', 'visitor', 'user'].includes(item.sender_type?.toLowerCase())
const isTarget = item => Boolean(item?.is_target) || Boolean(locatedMessageId.value && item?.id === locatedMessageId.value)
function speakerLabel(item) {
  if (item.sender_type === 'system') return text.value.system
  if (item.is_group) return text.value.speaker
  if (item.sender_type === 'ai') return text.value.ai
  return inbound(item) ? text.value.customer : text.value.team
}
function showGuide() {
  ElMessageBox.alert(text.value.guide, text.value.title, {
    confirmButtonText: locale.value.startsWith('zh') ? '知道了' : 'OK',
    customClass: 'crm-source-guide-dialog'
  }).catch(() => {})
}
function changeSource(key) {
  selectedKey.value = key
  messages.value = []
  cursor.value = ''
  located.value = false
  locatedMessageId.value = ''
  loaded.value = false
  failed.value = false
  load('latest')
}
function resetHistory() {
  pending?.abort()
  sources.value = []
  selectedKey.value = ''
  messages.value = []
  cursor.value = ''
  located.value = false
  locatedMessageId.value = ''
  loaded.value = false
  failed.value = false
  loading.value = false
  retryMode.value = resolvedQuery.value.messageId ? 'message' : 'latest'
}
function buildParams(mode) {
  const query = resolvedQuery.value
  const params = { limit: 50 }
  if (selectedKey.value) params.source_key = selectedKey.value
  else if (query.accountValue) params[query.accountKey] = query.accountValue
  if (mode === 'message') {
    if (query.sessionId) params.session_id = query.sessionId
    params.message_id = query.messageId
    if (query.authorId) params.author_id = query.authorId
  }
  if (mode === 'origin') params.locate_origin = true
  if (mode === 'older') params.cursor = cursor.value
  return params
}
function retry() {
  return load(retryMode.value || 'latest')
}
async function load(mode) {
  pending?.abort()
  const request = new AbortController()
  pending = request
  retryMode.value = mode
  const params = buildParams(mode)
  failed.value = false
  loading.value = Boolean(props.customerId)
  if (!props.customerId) return
  try {
    const page = await getCustomerMessages(props.customerId, params, request.signal)
    if (request.signal.aborted) return
    if (!Array.isArray(page?.message_history) || (params.source_key && params.source_key !== page.source_key)) {
      throw new Error('Invalid message history')
    }
    sources.value = page.sources || []
    if (mode === 'older') {
      if (!selectedKey.value) selectedKey.value = page.source_key || ''
    } else {
      selectedKey.value = page.source_key || ''
    }
    messages.value = mode === 'older' ? messages.value.concat(page.message_history) : page.message_history
    cursor.value = page.next_cursor || ''
    if (mode !== 'older') {
      locatedMessageId.value = typeof page.located_message_id === 'string' ? page.located_message_id : ''
      if (mode === 'message') located.value = Boolean(locatedMessageId.value)
      else if (mode === 'origin') located.value = true
      else located.value = false
    }
    loaded.value = true
  } catch {
    if (request.signal.aborted) return
    failed.value = true
    if (mode !== 'older') {
      messages.value = []
      cursor.value = ''
      located.value = false
      locatedMessageId.value = ''
      loaded.value = false
    }
  } finally {
    if (!request.signal.aborted) loading.value = false
  }
}
watch(
  [
    () => props.customerId,
    () => resolvedQuery.value.accountKey,
    () => resolvedQuery.value.accountValue,
    () => resolvedQuery.value.sessionId,
    () => resolvedQuery.value.messageId,
    () => resolvedQuery.value.authorId
  ],
  () => {
    resetHistory()
    if (props.customerId) load(retryMode.value)
  },
  { immediate: true }
)
onBeforeUnmount(() => {
  pending?.abort()
})
</script>

<style scoped>
.crm-source-history { overflow-wrap: anywhere; min-width: 0; }
.crm-history-controls, .crm-history-speaker, .crm-history-status { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; }
.crm-history-controls .el-select { flex: 1 1 260px; min-width: 0; }
.crm-history-controls .el-button { margin-left: 0; }
.crm-history-evidence { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(170px, 100%), 1fr)); gap: 12px; font-size: 13px; }
.crm-history-evidence dd { margin: 4px 0 0; }
.crm-history-evidence dt, .crm-history-quote, small { color: var(--el-text-color-secondary); }
.crm-history-list { margin-top: 18px; padding-left: 6px; }
.crm-history-original { border-left: 3px solid var(--el-color-warning); padding-left: 12px; }
.crm-history-target { border-left: 3px solid var(--el-color-success); padding-left: 12px; background: var(--el-color-success-light-9); border-radius: 4px; }
.crm-history-quote { padding: 4px 8px; margin-top: 6px; background: var(--el-fill-color-light); }
.crm-history-status { margin-top: 12px; justify-content: center; }
p { white-space: pre-wrap; margin: 6px 0; }
</style>
