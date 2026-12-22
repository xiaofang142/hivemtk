<template>
  <section
    class="supply-chain-chat-panel"
    data-testid="supply-chain-chat-panel"
  >
    <div class="panel-head">
      <div>
        <strong>{{ t('supplyChain.workspace.chat.title') }}</strong>
        <span class="panel-hint">{{ t('supplyChain.workspace.chat.hint') }}</span>
      </div>
      <div class="panel-actions">
        <el-button
          size="small"
          :loading="loading"
          data-testid="supply-chain-chat-load"
          @click="load"
        >
          {{ t('supplyChain.workspace.chat.load') }}
        </el-button>
        <el-button
          link
          type="primary"
          data-testid="supply-chain-chat-workspace-link"
          @click="openWorkspace"
        >
          {{ t('supplyChain.entries.openWorkspace') }}
        </el-button>
      </div>
    </div>
    <el-alert
      v-if="error"
      data-testid="supply-chain-chat-error"
      :title="error"
      type="error"
      :closable="false"
      show-icon
    />
    <template v-if="loaded && !error">
      <el-alert
        v-if="result.status === 'restricted'"
        data-testid="supply-chain-chat-restricted"
        :title="t('supplyChain.workspace.chat.restricted')"
        :description="t('supplyChain.workspace.chat.restrictedDescription')"
        type="warning"
        :closable="false"
        show-icon
      />
      <el-alert
        v-else-if="result.status === 'failed' || result.task_status === 'failed'"
        data-testid="supply-chain-chat-failed"
        :title="t('supplyChain.workspace.chat.failedTitle')"
        type="error"
        :closable="false"
        show-icon
      />
      <div
        v-if="!groups.length && result.status !== 'restricted' && result.status !== 'failed' && result.task_status !== 'failed'"
        class="empty-text"
        data-testid="supply-chain-chat-empty"
      >
        {{ t('supplyChain.workspace.chat.empty') }}
      </div>
      <div
        v-for="group in groups"
        :key="group.key"
        class="group-card"
        data-testid="supply-chain-chat-group"
      >
        <div class="group-head">
          <CollapsibleText :text="group.evidence?.excerpt || t('supplyChain.workspace.common.noData')" />
          <span
            v-if="group.evidence"
            class="muted"
          >
            {{ t('supplyChain.workspace.chat.speaker') }}: {{ evidenceAuthorLabel(group.evidence, group.items[0]?.customer_name) }} ·
            {{ t('supplyChain.workspace.common.account') }}: {{ sourceAccountLabel(group.evidence.source_account_id, group.evidence.source_account_name) }} ·
            {{ t('supplyChain.workspace.common.sourceTime') }}: {{ evidenceTimeLabel(group.evidence) }}
          </span>
        </div>
        <div class="muted">
          {{ t('supplyChain.workspace.chat.itemsCount', { count: group.items.length }) }}
        </div>
        <div
          v-for="entry in group.items"
          :key="`${entry.role}-${entry.item_id}`"
          class="item-card"
          data-testid="supply-chain-chat-item"
        >
          <div class="item-head">
            <el-tag size="small">
              {{ roleLabel(entry.role) }}
            </el-tag>
            <strong>{{ entry.title }}</strong>
            <span class="muted">{{ customerNameLabel(entry.customer_name) }}</span>
          </div>
          <div class="muted">
            {{ t('supplyChain.workspace.common.specification') }}: {{ readableSpecification(entry.specification) || t('supplyChain.workspace.common.unset') }} ·
            {{ t('supplyChain.workspace.common.price') }}: {{ priceText(entry) || t('supplyChain.workspace.common.unset') }}
          </div>
          <div class="match-line">
            {{ t('supplyChain.workspace.common.visibleMatchCount', { count: entry.visible_match_count ?? (entry.matches || []).length }) }}
          </div>
          <div
            v-for="match in entry.matches || []"
            :key="match.pair_id"
            class="match-line"
          >
            <span>
              {{ roleLabel(match.counterpart?.role) }} ·
              <el-button
                link
                type="primary"
                data-testid="supply-chain-chat-match-counterpart"
                @click="openCustomer360(match.counterpart?.customer_id)"
              >
                {{ customerNameLabel(match.counterpart?.customer_name) }}
              </el-button>
              · {{ match.counterpart?.title }}
            </span>
            <span class="muted">{{ readableSpecification(match.counterpart?.specification) || t('supplyChain.workspace.common.unset') }} / {{ priceText(match.counterpart) || t('supplyChain.workspace.common.unset') }}</span>
          </div>
          <div class="link-row">
            <el-button
              link
              type="primary"
              data-testid="supply-chain-chat-customer360"
              @click="openCustomer360(entry.customer_id)"
            >
              {{ t('supplyChain.workspace.common.customer360') }}
            </el-button>
            <el-button
              v-if="group.evidence"
              link
              type="primary"
              data-testid="supply-chain-chat-source-history"
              @click="openSourceHistory(entry.customer_id, group.evidence)"
            >
              {{ t('supplyChain.workspace.common.sourceHistory') }}
            </el-button>
            <el-button
              v-if="group.evidence"
              link
              type="primary"
              data-testid="supply-chain-chat-message-hub"
              @click="openMessageHub(group.evidence)"
            >
              {{ t('supplyChain.workspace.common.messageHub') }}
            </el-button>
          </div>
        </div>
      </div>
    </template>
  </section>
</template>

<script setup>
import { computed, getCurrentInstance, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import * as supplyChainApi from '@/api/supplyChain'
import { priceText } from '@/utils/supplyChainItem'
import {
  readableAccountName,
  readableAuthorName,
  readableCustomerName,
  readableEvidenceTime,
  readableSpecification
} from '@/utils/supplyChainDisplay'
import CollapsibleText from '@/components/CollapsibleText.vue'

const props = defineProps({
  customerId: { type: String, default: '' },
  sessionId: { type: String, default: '' },
  messageId: { type: String, default: '' },
  refreshKey: { type: [String, Number], default: '' },
  autoLoad: { type: Boolean, default: false },
  inlineWorkspace: { type: Boolean, default: false }
})

const emit = defineEmits(['open-workspace'])
const { t } = useI18n({ useScope: 'global' })
const router = useRouter()
const instance = getCurrentInstance()
const loading = ref(false)
const loaded = ref(false)
const error = ref('')
const result = ref(normalizeProjection({}))

function normalizePage(page) {
  return {
    items: Array.isArray(page?.items) ? page.items : []
  }
}

function normalizeProjection(payload) {
  return {
    status: payload?.status || '',
    task_status: payload?.task_status || 'none',
    buyer: normalizePage(payload?.buyer),
    seller: normalizePage(payload?.seller)
  }
}

function roleLabel(role) {
  if (role === 'buyer' || role === 'seller') return t(`supplyChain.workspace.roles.${role}`)
  return t('supplyChain.workspace.common.unset')
}

function sourceAccountLabel(accountId, accountName) {
  return readableAccountName(accountName, '') || t('supplyChain.workspace.common.unknownAccount')
}

function customerNameLabel(name) {
  return readableCustomerName(name, t('supplyChain.workspace.common.unknownCustomer'))
}

function evidenceAuthorLabel(evidence, sideName) {
  return readableAuthorName(evidence?.author_name, evidence?.author_id, sideName, t('supplyChain.workspace.common.unknownSpeaker'))
}

function evidenceTimeLabel(evidence) {
  return readableEvidenceTime(evidence?.occurred_at) || t('supplyChain.workspace.common.unset')
}

function errorText(failure) {
  const status = failure?.status || failure?.response?.status
  if (status === 401 || status === 403) return t('supplyChain.workspace.errors.permissionDenied')
  return failure?.message || t('supplyChain.workspace.errors.loadFailed')
}

const groups = computed(() => {
  const map = new Map()
  const append = (item, role) => {
    const evidenceList = Array.isArray(item.evidence) && item.evidence.length ? item.evidence : [null]
    for (const evidence of evidenceList) {
      const key = evidence
        ? `${evidence.source_account_id}|${evidence.session_id}|${evidence.message_id}|${evidence.author_id}`
        : `item:${item.item_id}`
      if (!map.has(key)) map.set(key, { key, evidence, items: [] })
      map.get(key).items.push({ ...item, role: item.role || role })
    }
  }
  for (const role of ['buyer', 'seller']) {
    for (const item of result.value[role].items) append(item, role)
  }
  return Array.from(map.values())
})

let loadVersion = 0
async function load() {
  const sessionId = String(props.sessionId || '').trim()
  const messageId = String(props.messageId || '').trim()
  const customerId = String(props.customerId || '').trim()
  error.value = ''
  const params = {}
  if (sessionId && messageId) {
    params.session_id = sessionId
    params.message_id = messageId
  } else if (customerId) {
    params.customer_id = customerId
  } else if (sessionId || messageId) {
    error.value = t('supplyChain.workspace.errors.validationChatPair')
    return
  }
  const version = ++loadVersion
  loading.value = true
  try {
    const projection = normalizeProjection(await supplyChainApi.getSupplyChainChat(params))
    if (version !== loadVersion) return
    result.value = projection
    loaded.value = true
  } catch (failure) {
    if (version !== loadVersion) return
    error.value = errorText(failure)
  } finally {
    if (version === loadVersion) loading.value = false
  }
}

function sourceQuery(evidence) {
  const query = {}
  if (evidence?.source_account_id) query.account_id = evidence.source_account_id
  if (evidence?.session_id) query.session_id = evidence.session_id
  if (evidence?.message_id) query.message_id = evidence.message_id
  if (evidence?.author_id) query.author_id = evidence.author_id
  return query
}

function pushRoute(location) {
  Promise.resolve(router?.push?.(location)).catch(() => {})
}

function openCustomer360(customerId) {
  const id = String(customerId || '').trim()
  if (!id) return
  pushRoute({ path: '/customer360/list', query: { id, tab: 'supplyChain' } })
}

function openSourceHistory(customerId, evidence) {
  const id = String(customerId || '').trim()
  if (!id || !evidence) return
  pushRoute({ path: '/customer360/list', query: { id, tab: 'communications', ...sourceQuery(evidence) } })
}

function openMessageHub(evidence) {
  if (!evidence) return
  const query = {}
  if (evidence.source_account_id) query.account_id = evidence.source_account_id
  if (evidence.session_id) query.conversation_id = evidence.session_id
  if (evidence.author_id) query.sender_id = evidence.author_id
  pushRoute({ path: '/messageHub/list', query })
}

function hasOpenWorkspaceListener() {
  return Boolean(instance?.vnode?.props?.onOpenWorkspace)
}

function openWorkspace() {
  emit('open-workspace', {
    customerId: String(props.customerId || ''),
    sessionId: String(props.sessionId || ''),
    messageId: String(props.messageId || ''),
    mode: 'chat'
  })
  if (props.inlineWorkspace || hasOpenWorkspaceListener()) return
  const query = { mode: 'chat' }
  if (props.customerId) query.customer_id = String(props.customerId)
  if (props.sessionId && props.messageId) {
    query.session_id = String(props.sessionId)
    query.message_id = String(props.messageId)
  }
  pushRoute({ path: '/supplyChain/workspace', query })
}

onMounted(() => {
  if (props.autoLoad) load()
})

watch(() => [props.refreshKey, props.customerId, props.sessionId, props.messageId], () => {
  if (props.autoLoad) load()
})
</script>

<style scoped>
.supply-chain-chat-panel { margin: 10px 0; padding: 10px; border: 1px solid #ebeef5; border-radius: 6px; font-size: 13px; }
.panel-head, .panel-actions, .group-head, .item-head, .match-line, .link-row { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.panel-head, .group-head { justify-content: space-between; }
.panel-hint, .muted { color: #909399; font-size: 12px; }
.group-card, .item-card { margin-top: 8px; padding-top: 8px; border-top: 1px solid #ebeef5; overflow-wrap: anywhere; }
.empty-text { padding: 10px 0; color: #909399; text-align: center; }
</style>
