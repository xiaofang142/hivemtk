<template>
  <section
    v-loading="loading"
    class="supply-chain-customer-panel"
    data-testid="supply-chain-customer-panel"
  >
    <div class="panel-head">
      <div>
        <strong>{{ t('supplyChain.workspace.customer360.title') }}</strong>
        <span class="panel-hint">{{ t('supplyChain.workspace.customer360.hint') }}</span>
      </div>
      <el-button
        link
        type="primary"
        data-testid="supply-chain-workspace-link"
        @click="openWorkspace"
      >
        {{ t('supplyChain.entries.openWorkspace') }}
      </el-button>
    </div>
    <div class="panel-actions">
      <el-checkbox
        v-model="includeHistorical"
        data-testid="supply-chain-customer-history"
        @change="reload"
      >
        {{ t('supplyChain.workspace.search.includeHistorical') }}
      </el-checkbox>
      <el-button
        :loading="loading"
        data-testid="supply-chain-customer-refresh"
        @click="reload"
      >
        {{ t('supplyChain.workspace.library.refresh') }}
      </el-button>
    </div>
    <el-alert
      v-if="error"
      data-testid="supply-chain-customer-error"
      :title="error"
      type="error"
      :closable="false"
      show-icon
    >
      <el-button
        link
        type="primary"
        data-testid="supply-chain-customer-retry"
        @click="reload"
      >
        {{ t('supplyChain.workspace.customer360.retry') }}
      </el-button>
    </el-alert>
    <el-alert
      v-else-if="restricted"
      data-testid="supply-chain-customer-restricted"
      :title="t('supplyChain.workspace.customer360.restrictedTitle')"
      :description="t('supplyChain.workspace.customer360.restrictedDescription')"
      type="warning"
      :closable="false"
      show-icon
    />
    <template v-else-if="loaded">
      <el-alert
        v-if="data.status === 'failed'"
        data-testid="supply-chain-customer-failed"
        :title="t('supplyChain.workspace.customer360.failedTitle')"
        type="error"
        :closable="false"
        show-icon
      />
      <el-alert
        v-else-if="data.status === 'processing'"
        data-testid="supply-chain-customer-processing"
        :title="t('supplyChain.workspace.customer360.processingTitle')"
        :description="t('supplyChain.workspace.customer360.processingDescription')"
        type="info"
        :closable="false"
        show-icon
      />
      <el-alert
        v-else-if="data.status === 'no_visible_match'"
        data-testid="supply-chain-customer-empty"
        :title="noVisibleItemsHint ? t('supplyChain.workspace.customer360.noVisibleItemsTitle') : t('supplyChain.workspace.customer360.noMatchTitle')"
        type="info"
        :closable="false"
        show-icon
      />
      <div
        v-if="data.status !== 'failed' && data.status !== 'processing'"
        class="dual-lists"
      >
        <div
          class="role-list"
          data-testid="supply-chain-buyer-list"
        >
          <div class="list-head">
            <span>{{ t('supplyChain.workspace.customer360.buyerList') }}</span>
            <span data-testid="supply-chain-buyer-count">
              {{ t('supplyChain.workspace.common.buyerCount', { customers: data.buyer.total_customers, items: data.buyer.total_items }) }}
            </span>
          </div>
          <div
            v-if="!data.buyer.items.length"
            class="empty-text"
          >
            {{ t('supplyChain.workspace.customer360.empty') }}
          </div>
          <div
            v-for="item in data.buyer.items"
            :key="item.item_id"
            class="item-card"
            data-testid="supply-chain-buyer-item"
          >
            <div class="item-head">
              <strong>{{ item.title }}</strong>
              <el-tag
                size="small"
                :type="item.historical ? 'info' : 'success'"
              >
                {{ item.historical ? t('supplyChain.workspace.common.historicalYes') : t('supplyChain.workspace.common.historicalNo') }}
              </el-tag>
              <el-tag
                v-if="item.source_restricted"
                size="small"
                type="warning"
              >
                {{ t('supplyChain.workspace.common.sourceRestricted') }}
              </el-tag>
            </div>
            <div class="muted">
              <el-button
                link
                type="primary"
                data-testid="supply-chain-item-customer"
                @click="openCustomer(item.customer_id)"
              >
                {{ customerNameLabel(item.customer_name) }}
              </el-button>
              · {{ t('supplyChain.workspace.common.specification') }}: {{ readableSpecification(item.specification) || t('supplyChain.workspace.common.unset') }} ·
              {{ t('supplyChain.workspace.common.price') }}: {{ priceText(item) || t('supplyChain.workspace.common.unset') }} ·
              {{ t('supplyChain.workspace.common.sourceAccount') }}: {{ sourceAccountLabel(item.source_account_id, item.source_account_name) }}
            </div>
            <div
              v-if="itemLocationText(item) || itemValidityText(item)"
              class="muted"
              data-testid="supply-chain-item-meta"
            >
              <span v-if="itemLocationText(item)">{{ t('supplyChain.workspace.common.location') }}: {{ itemLocationText(item) }}</span>
              <span v-if="itemLocationText(item) && itemValidityText(item)"> · </span>
              <span v-if="itemValidityText(item)">{{ t('supplyChain.workspace.common.validity') }}: {{ itemValidityText(item) }}</span>
            </div>
            <div
              v-for="(evidence, index) in item.evidence || []"
              :key="index"
              class="evidence-line"
            >
              <CollapsibleText :text="evidence.excerpt || t('supplyChain.workspace.common.unset')" />
              <span class="muted">
                {{ t('supplyChain.workspace.common.account') }}: {{ sourceAccountLabel(evidence.source_account_id || item.source_account_id, evidence.source_account_name || item.source_account_name) }} ·
                {{ t('supplyChain.workspace.common.author') }}: {{ evidenceAuthorLabel(evidence, item.customer_name) }} ·
                {{ t('supplyChain.workspace.common.sourceTime') }}: {{ evidenceTimeLabel(evidence) }}
              </span>
              <el-button
                link
                type="primary"
                data-testid="supply-chain-evidence-source"
                @click="openSourceHistory(item.customer_id, evidence)"
              >
                {{ t('supplyChain.workspace.common.sourceHistory') }}
              </el-button>
              <el-button
                link
                type="primary"
                data-testid="supply-chain-evidence-message-hub"
                @click="openMessageHub(evidence)"
              >
                {{ t('supplyChain.workspace.common.messageHub') }}
              </el-button>
            </div>
            <div class="match-line">
              {{ t('supplyChain.workspace.common.visibleMatchCount', { count: item.visible_match_count ?? (item.matches || []).length }) }}
            </div>
            <div
              v-for="match in item.matches || []"
              :key="match.pair_id"
              class="match-line"
            >
              <span>
                {{ roleLabel(match.counterpart?.role) }} ·
                <el-button
                  link
                  type="primary"
                  data-testid="supply-chain-match-counterpart"
                  @click="openCustomer(match.counterpart?.customer_id)"
                >
                  {{ customerNameLabel(match.counterpart?.customer_name) }}
                </el-button>
                · {{ match.counterpart?.title }}
              </span>
              <span class="muted">{{ readableSpecification(match.counterpart?.specification) || t('supplyChain.workspace.common.unset') }} / {{ priceText(match.counterpart) || t('supplyChain.workspace.common.unset') }}</span>
            </div>
          </div>
          <div
            v-if="data.buyer.total_items > data.buyer.page_size"
            class="pager"
            data-testid="supply-chain-buyer-pagination"
          >
            <el-pagination
              small
              layout="prev, pager, next"
              :current-page="data.buyer.page"
              :page-size="data.buyer.page_size"
              :total="data.buyer.total_items"
              :disabled="loading"
              @current-change="changeBuyerPage"
            />
          </div>
        </div>
        <div
          class="role-list"
          data-testid="supply-chain-seller-list"
        >
          <div class="list-head">
            <span>{{ t('supplyChain.workspace.customer360.sellerList') }}</span>
            <span data-testid="supply-chain-seller-count">
              {{ t('supplyChain.workspace.common.sellerCount', { customers: data.seller.total_customers, items: data.seller.total_items }) }}
            </span>
          </div>
          <div
            v-if="!data.seller.items.length"
            class="empty-text"
          >
            {{ t('supplyChain.workspace.customer360.empty') }}
          </div>
          <div
            v-for="item in data.seller.items"
            :key="item.item_id"
            class="item-card"
            data-testid="supply-chain-seller-item"
          >
            <div class="item-head">
              <strong>{{ item.title }}</strong>
              <el-tag
                size="small"
                :type="item.historical ? 'info' : 'success'"
              >
                {{ item.historical ? t('supplyChain.workspace.common.historicalYes') : t('supplyChain.workspace.common.historicalNo') }}
              </el-tag>
              <el-tag
                v-if="item.source_restricted"
                size="small"
                type="warning"
              >
                {{ t('supplyChain.workspace.common.sourceRestricted') }}
              </el-tag>
            </div>
            <div class="muted">
              <el-button
                link
                type="primary"
                data-testid="supply-chain-item-customer"
                @click="openCustomer(item.customer_id)"
              >
                {{ customerNameLabel(item.customer_name) }}
              </el-button>
              · {{ t('supplyChain.workspace.common.specification') }}: {{ readableSpecification(item.specification) || t('supplyChain.workspace.common.unset') }} ·
              {{ t('supplyChain.workspace.common.price') }}: {{ priceText(item) || t('supplyChain.workspace.common.unset') }} ·
              {{ t('supplyChain.workspace.common.sourceAccount') }}: {{ sourceAccountLabel(item.source_account_id, item.source_account_name) }}
            </div>
            <div
              v-if="itemLocationText(item) || itemValidityText(item)"
              class="muted"
              data-testid="supply-chain-item-meta"
            >
              <span v-if="itemLocationText(item)">{{ t('supplyChain.workspace.common.location') }}: {{ itemLocationText(item) }}</span>
              <span v-if="itemLocationText(item) && itemValidityText(item)"> · </span>
              <span v-if="itemValidityText(item)">{{ t('supplyChain.workspace.common.validity') }}: {{ itemValidityText(item) }}</span>
            </div>
            <div
              v-for="(evidence, index) in item.evidence || []"
              :key="index"
              class="evidence-line"
            >
              <CollapsibleText :text="evidence.excerpt || t('supplyChain.workspace.common.unset')" />
              <span class="muted">
                {{ t('supplyChain.workspace.common.account') }}: {{ sourceAccountLabel(evidence.source_account_id || item.source_account_id, evidence.source_account_name || item.source_account_name) }} ·
                {{ t('supplyChain.workspace.common.author') }}: {{ evidenceAuthorLabel(evidence, item.customer_name) }} ·
                {{ t('supplyChain.workspace.common.sourceTime') }}: {{ evidenceTimeLabel(evidence) }}
              </span>
              <el-button
                link
                type="primary"
                data-testid="supply-chain-evidence-source"
                @click="openSourceHistory(item.customer_id, evidence)"
              >
                {{ t('supplyChain.workspace.common.sourceHistory') }}
              </el-button>
              <el-button
                link
                type="primary"
                data-testid="supply-chain-evidence-message-hub"
                @click="openMessageHub(evidence)"
              >
                {{ t('supplyChain.workspace.common.messageHub') }}
              </el-button>
            </div>
            <div class="match-line">
              {{ t('supplyChain.workspace.common.visibleMatchCount', { count: item.visible_match_count ?? (item.matches || []).length }) }}
            </div>
            <div
              v-for="match in item.matches || []"
              :key="match.pair_id"
              class="match-line"
            >
              <span>
                {{ roleLabel(match.counterpart?.role) }} ·
                <el-button
                  link
                  type="primary"
                  data-testid="supply-chain-match-counterpart"
                  @click="openCustomer(match.counterpart?.customer_id)"
                >
                  {{ customerNameLabel(match.counterpart?.customer_name) }}
                </el-button>
                · {{ match.counterpart?.title }}
              </span>
              <span class="muted">{{ readableSpecification(match.counterpart?.specification) || t('supplyChain.workspace.common.unset') }} / {{ priceText(match.counterpart) || t('supplyChain.workspace.common.unset') }}</span>
            </div>
          </div>
          <div
            v-if="data.seller.total_items > data.seller.page_size"
            class="pager"
            data-testid="supply-chain-seller-pagination"
          >
            <el-pagination
              small
              layout="prev, pager, next"
              :current-page="data.seller.page"
              :page-size="data.seller.page_size"
              :total="data.seller.total_items"
              :disabled="loading"
              @current-change="changeSellerPage"
            />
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
import { itemLocationText, itemValidityText, priceText } from '@/utils/supplyChainItem'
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
  sourceAccountId: { type: String, default: '' },
  autoLoad: { type: Boolean, default: true },
  inlineWorkspace: { type: Boolean, default: false }
})

const emit = defineEmits(['open-workspace'])
const { t } = useI18n({ useScope: 'global' })
const router = useRouter()
const instance = getCurrentInstance()
const loading = ref(false)
const loaded = ref(false)
const error = ref('')
const includeHistorical = ref(false)
const buyerPage = ref(1)
const sellerPage = ref(1)
const data = ref(normalizeProjection({}))
let loadVersion = 0

const restricted = computed(() => data.value.status === 'restricted')
const noVisibleItemsHint = computed(() => data.value.status === 'no_visible_match' && Boolean(data.value.hint))

function normalizePage(page) {
  return {
    page: Math.max(1, Number(page?.page) || 1),
    page_size: Math.max(1, Number(page?.page_size) || 20),
    total_items: Number(page?.total_items) || 0,
    total_customers: Number(page?.total_customers) || 0,
    has_more: Boolean(page?.has_more),
    items: Array.isArray(page?.items) ? page.items : []
  }
}

function normalizeProjection(payload) {
  return {
    status: payload?.status || '',
    task_status: payload?.task_status || 'none',
    hint: payload?.hint || '',
    buyer: normalizePage(payload?.buyer),
    seller: normalizePage(payload?.seller)
  }
}

function errorText(failure) {
  const status = failure?.status || failure?.response?.status
  if (status === 401 || status === 403) return t('supplyChain.workspace.errors.permissionDenied')
  return failure?.message || t('supplyChain.workspace.customer360.loadFailed')
}

async function load() {
  const customerId = String(props.customerId || '').trim()
  const version = ++loadVersion
  error.value = ''
  if (!customerId) {
    data.value = normalizeProjection({})
    loaded.value = false
    loading.value = false
    return
  }
  loading.value = true
  try {
    const params = {
      customer_id: customerId,
      include_historical: includeHistorical.value,
      buyer_page: buyerPage.value,
      buyer_page_size: 20,
      seller_page: sellerPage.value,
      seller_page_size: 20
    }
    if (String(props.sourceAccountId || '').trim()) params.account_id = String(props.sourceAccountId).trim()
    const projection = normalizeProjection(await supplyChainApi.getSupplyChainCustomer360(params))
    if (version !== loadVersion) return
    data.value = projection
    buyerPage.value = projection.buyer.page
    sellerPage.value = projection.seller.page
    loaded.value = true
  } catch (failure) {
    if (version !== loadVersion) return
    data.value = normalizeProjection({})
    loaded.value = false
    error.value = errorText(failure)
  } finally {
    if (version === loadVersion) loading.value = false
  }
}

function reload() {
  buyerPage.value = 1
  sellerPage.value = 1
  return load()
}

function changeBuyerPage(page) {
  const target = Math.max(1, Number(page) || 1)
  if (target === buyerPage.value) return
  buyerPage.value = target
  return load()
}

function changeSellerPage(page) {
  const target = Math.max(1, Number(page) || 1)
  if (target === sellerPage.value) return
  sellerPage.value = target
  return load()
}

function roleLabel(role) {
  if (role === 'buyer' || role === 'seller') return t(`supplyChain.workspace.roles.${role}`)
  return t('supplyChain.workspace.common.unset')
}

function pushRoute(location) {
  Promise.resolve(router?.push?.(location)).catch(() => {})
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

function hasOpenWorkspaceListener() {
  return Boolean(instance?.vnode?.props?.onOpenWorkspace)
}

function openWorkspace() {
  emit('open-workspace', {
    customerId: String(props.customerId || ''),
    sourceAccountId: String(props.sourceAccountId || ''),
    mode: 'customer360'
  })
  if (props.inlineWorkspace || hasOpenWorkspaceListener()) return
  const query = { mode: 'customer360' }
  if (props.customerId) query.customer_id = String(props.customerId)
  if (props.sourceAccountId) query.source_account_id = String(props.sourceAccountId)
  pushRoute({ path: '/supplyChain/workspace', query })
}

function openCustomer(customerId) {
  const id = String(customerId || '').trim()
  if (!id) return
  pushRoute({ path: '/customer360/list', query: { id, tab: 'supplyChain' } })
}

function sourceQuery(evidence) {
  const query = {}
  if (evidence?.source_account_id) query.account_id = evidence.source_account_id
  if (evidence?.session_id) query.session_id = evidence.session_id
  if (evidence?.message_id) query.message_id = evidence.message_id
  if (evidence?.author_id) query.author_id = evidence.author_id
  return query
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

onMounted(() => {
  if (props.autoLoad) load()
})

watch(() => [props.customerId, props.sourceAccountId], () => {
  buyerPage.value = 1
  sellerPage.value = 1
  data.value = normalizeProjection({})
  loaded.value = false
  error.value = ''
  if (props.autoLoad) load()
  else loadVersion++
})
</script>

<style scoped>
.supply-chain-customer-panel { margin-top: 12px; min-height: 80px; }
.panel-head, .list-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap; }
.panel-hint, .muted { color: #909399; font-size: 12px; }
.panel-actions { display: flex; align-items: center; gap: 8px; margin: 8px 0; }
.dual-lists { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
.role-list { border: 1px solid #ebeef5; border-radius: 6px; padding: 10px; min-width: 0; }
.item-card { border-top: 1px solid #ebeef5; margin-top: 8px; padding-top: 8px; font-size: 13px; overflow-wrap: anywhere; }
.item-head, .evidence-line, .match-line { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin-top: 4px; }
.empty-text { padding: 12px 0; color: #909399; text-align: center; }
.pager { display: flex; justify-content: flex-end; margin-top: 8px; }
@media (max-width: 900px) { .dual-lists { grid-template-columns: minmax(0, 1fr); } }
</style>
