<template>
  <section
    class="supply-chain-search-panel"
    data-testid="supply-chain-search-panel"
  >
    <div class="panel-head">
      <div>
        <strong>{{ t('supplyChain.workspace.search.title') }}</strong>
        <span class="panel-hint">{{ t('supplyChain.workspace.search.hint') }}</span>
      </div>
      <el-button
        link
        type="primary"
        data-testid="supply-chain-search-workspace-link"
        @click="openWorkspace"
      >
        {{ t('supplyChain.entries.openWorkspace') }}
      </el-button>
    </div>
    <div class="filter-row">
      <el-input
        v-model="filters.keyword"
        data-testid="supply-chain-search-keyword"
        :placeholder="t('supplyChain.workspace.search.keywordPlaceholder')"
        clearable
        style="width: 180px"
      />
      <el-input
        v-model="filters.specification"
        data-testid="supply-chain-search-specification"
        :placeholder="t('supplyChain.workspace.search.specificationPlaceholder')"
        clearable
        style="width: 140px"
      />
      <el-input
        v-model="filters.price"
        data-testid="supply-chain-search-price"
        :placeholder="t('supplyChain.workspace.search.pricePlaceholder')"
        clearable
        style="width: 130px"
      />
      <el-input
        v-model="filters.priceMin"
        data-testid="supply-chain-search-price-min"
        :placeholder="t('supplyChain.workspace.search.priceMin')"
        clearable
        style="width: 130px"
      />
      <el-input
        v-model="filters.priceMax"
        data-testid="supply-chain-search-price-max"
        :placeholder="t('supplyChain.workspace.search.priceMax')"
        clearable
        style="width: 130px"
      />
      <el-input
        v-model="filters.currency"
        data-testid="supply-chain-search-currency"
        :placeholder="t('supplyChain.workspace.search.currency')"
        clearable
        style="width: 100px"
      />
      <el-input
        v-model="filters.unit"
        data-testid="supply-chain-search-unit"
        :placeholder="t('supplyChain.workspace.search.unit')"
        clearable
        style="width: 100px"
      />
      <el-input
        v-model="filters.location"
        data-testid="supply-chain-search-location"
        :placeholder="t('supplyChain.workspace.search.locationPlaceholder')"
        clearable
        style="width: 140px"
      />
      <el-input
        v-model="filters.validFrom"
        data-testid="supply-chain-search-valid-from"
        :placeholder="t('supplyChain.workspace.search.validFrom')"
        clearable
        style="width: 140px"
      />
      <el-input
        v-model="filters.validUntil"
        data-testid="supply-chain-search-valid-until"
        :placeholder="t('supplyChain.workspace.search.validUntil')"
        clearable
        style="width: 140px"
      />
      <el-select
        v-model="filters.role"
        data-testid="supply-chain-search-role"
        style="width: 140px"
      >
        <el-option
          :label="t('supplyChain.workspace.search.allRoles')"
          value=""
        />
        <el-option
          :label="t('supplyChain.workspace.roles.buyer')"
          value="buyer"
        />
        <el-option
          :label="t('supplyChain.workspace.roles.seller')"
          value="seller"
        />
      </el-select>
      <el-select
        v-model="filters.status"
        data-testid="supply-chain-search-status"
        style="width: 140px"
      >
        <el-option
          :label="t('supplyChain.workspace.status.all')"
          value=""
        />
        <el-option
          v-for="status in itemStatuses"
          :key="status"
          :label="statusLabel(status)"
          :value="status"
        />
      </el-select>
      <el-checkbox
        v-model="filters.includeHistorical"
        data-testid="supply-chain-search-history"
      >
        {{ t('supplyChain.workspace.search.includeHistorical') }}
      </el-checkbox>
      <el-button
        type="primary"
        :loading="loading"
        data-testid="supply-chain-search-submit"
        @click="submitSearch"
      >
        {{ t('supplyChain.workspace.search.submit') }}
      </el-button>
      <el-button
        data-testid="supply-chain-search-reset"
        @click="reset"
      >
        {{ t('supplyChain.workspace.search.reset') }}
      </el-button>
    </div>
    <el-alert
      v-if="error"
      data-testid="supply-chain-search-error"
      :title="error"
      type="error"
      :closable="false"
      show-icon
    />
    <template v-if="loaded && !error">
      <el-alert
        v-if="result.status === 'restricted'"
        data-testid="supply-chain-search-restricted"
        :title="t('supplyChain.workspace.search.restrictedTitle')"
        :description="t('supplyChain.workspace.search.restrictedDescription')"
        type="warning"
        :closable="false"
        show-icon
      />
      <el-alert
        v-else-if="result.status === 'failed' || result.task_status === 'failed'"
        data-testid="supply-chain-search-failed"
        :title="t('supplyChain.workspace.search.failedTitle')"
        type="error"
        :closable="false"
        show-icon
      />
      <el-alert
        v-else-if="result.status === 'processing' || result.task_status === 'pending' || result.task_status === 'running'"
        data-testid="supply-chain-search-processing"
        :title="t('supplyChain.workspace.search.processingTitle')"
        :description="t('supplyChain.workspace.search.processingDescription')"
        type="info"
        :closable="false"
        show-icon
      />
      <div
        class="summary"
        data-testid="supply-chain-search-summary"
      >
        {{ t('supplyChain.workspace.search.totalSummary', {
          buyerCustomers: result.buyer.total_customers,
          buyerItems: result.buyer.total_items,
          sellerCustomers: result.seller.total_customers,
          sellerItems: result.seller.total_items
        }) }}
      </div>
      <el-alert
        v-if="result.truncated || result.coverage !== 'complete'"
        data-testid="supply-chain-search-coverage"
        :title="coverageLabel(result.coverage)"
        :description="result.truncated ? t('supplyChain.workspace.search.truncated') : ''"
        type="info"
        :closable="false"
        show-icon
      />
      <div
        v-if="result.status === 'no_visible_match' && !groups.length"
        class="empty-text"
        data-testid="supply-chain-search-empty"
      >
        {{ t('supplyChain.workspace.search.noMatchTitle') }}
      </div>
      <div
        v-for="group in groups"
        :key="group.customerId"
        class="group-card"
        data-testid="supply-chain-search-group"
      >
        <div class="group-head">
          <strong>{{ customerNameLabel(group.customerName) }}</strong>
          <span class="muted">· {{ t('supplyChain.workspace.search.hitCount', { count: group.items.length }) }}</span>
          <el-button
            link
            type="primary"
            data-testid="supply-chain-search-customer360"
            @click="openCustomer360(group.customerId)"
          >
            {{ t('supplyChain.workspace.common.customer360') }}
          </el-button>
        </div>
        <div
          v-for="item in group.items"
          :key="`${item.role}-${item.item_id}`"
          class="item-card"
          data-testid="supply-chain-search-item"
        >
          <div class="item-head">
            <el-tag size="small">
              {{ roleLabel(item.role) }}
            </el-tag>
            <strong>{{ item.title }}</strong>
            <el-tag
              v-if="item.source_restricted"
              size="small"
              type="warning"
            >
              {{ t('supplyChain.workspace.common.sourceRestricted') }}
            </el-tag>
          </div>
          <div class="muted">
            {{ t('supplyChain.workspace.common.specification') }}: {{ readableSpecification(item.specification) || t('supplyChain.workspace.common.unset') }} ·
            {{ t('supplyChain.workspace.common.price') }}: {{ priceText(item) || t('supplyChain.workspace.common.unset') }} ·
            {{ t('supplyChain.workspace.common.sourceAccount') }}: {{ sourceAccountLabel(item.source_account_id, item.source_account_name) }}
          </div>
          <div
            v-for="(evidence, index) in item.evidence || []"
            :key="index"
            class="evidence-line"
          >
            <CollapsibleText :text="evidence.excerpt || t('supplyChain.workspace.common.unset')" />
            <span class="muted">
              {{ t('supplyChain.workspace.common.account') }}: {{ sourceAccountLabel(evidence.source_account_id || item.source_account_id, evidence.source_account_name || item.source_account_name) }} ·
              {{ t('supplyChain.workspace.common.sourceTime') }}: {{ evidenceTimeLabel(evidence) }}
            </span>
          </div>
          <div class="match-line">
            {{ t('supplyChain.workspace.common.visibleMatchCount', { count: item.visible_match_count ?? (item.matches || []).length }) }}
          </div>
          <div
            v-for="match in item.matches || []"
            :key="match.pair_id"
            class="match-line"
          >
            <span>{{ roleLabel(match.counterpart?.role) }} · {{ customerNameLabel(match.counterpart?.customer_name) }} · {{ match.counterpart?.title }}</span>
            <span class="muted">{{ readableSpecification(match.counterpart?.specification) || t('supplyChain.workspace.common.unset') }} / {{ priceText(match.counterpart) || t('supplyChain.workspace.common.unset') }}</span>
          </div>
        </div>
      </div>
      <div
        class="pager-row"
        data-testid="supply-chain-search-buyer-pager"
      >
        <el-button
          data-testid="supply-chain-search-buyer-prev"
          :disabled="pages.buyer <= 1"
          @click="changePage('buyer', -1)"
        >
          {{ t('supplyChain.workspace.common.prev') }}
        </el-button>
        <span data-testid="supply-chain-search-buyer-page">{{ t('supplyChain.workspace.search.rolePage', { role: roleLabel('buyer'), page: pages.buyer }) }}</span>
        <el-button
          data-testid="supply-chain-search-buyer-next"
          :disabled="!result.buyer.has_more"
          @click="changePage('buyer', 1)"
        >
          {{ t('supplyChain.workspace.common.next') }}
        </el-button>
      </div>
      <div
        class="pager-row"
        data-testid="supply-chain-search-seller-pager"
      >
        <el-button
          data-testid="supply-chain-search-seller-prev"
          :disabled="pages.seller <= 1"
          @click="changePage('seller', -1)"
        >
          {{ t('supplyChain.workspace.common.prev') }}
        </el-button>
        <span data-testid="supply-chain-search-seller-page">{{ t('supplyChain.workspace.search.rolePage', { role: roleLabel('seller'), page: pages.seller }) }}</span>
        <el-button
          data-testid="supply-chain-search-seller-next"
          :disabled="!result.seller.has_more"
          @click="changePage('seller', 1)"
        >
          {{ t('supplyChain.workspace.common.next') }}
        </el-button>
      </div>
    </template>
  </section>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'

import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import * as supplyChainApi from '@/api/supplyChain'
import { priceText } from '@/utils/supplyChainItem'
import { readableAccountName, readableCustomerName, readableEvidenceTime, readableSpecification } from '@/utils/supplyChainDisplay'
import CollapsibleText from '@/components/CollapsibleText.vue'

const props = defineProps({
  autoLoad: { type: Boolean, default: false }
})

const { t } = useI18n({ useScope: 'global' })
const router = useRouter()
const itemStatuses = ['active', 'review_required', 'paused', 'fulfilled', 'withdrawn', 'expired', 'archived']
const filters = reactive({
  keyword: '',
  specification: '',
  price: '',
  priceMin: '',
  priceMax: '',
  currency: '',
  unit: '',
  location: '',
  validFrom: '',
  validUntil: '',
  role: '',
  status: 'active',
  includeHistorical: false
})
const loading = ref(false)
const loaded = ref(false)
const error = ref('')
const result = ref(normalizeProjection({}))
const pages = reactive({ buyer: 1, seller: 1 })

function normalizePage(page) {
  return {
    total_items: Number(page?.total_items) || 0,
    total_customers: Number(page?.total_customers) || 0,
    page: Number(page?.page) || 1,
    page_size: Number(page?.page_size) || 20,
    has_more: Boolean(page?.has_more),
    items: Array.isArray(page?.items) ? page.items : []
  }
}

function normalizeProjection(payload) {
  return {
    status: payload?.status || '',
    task_status: payload?.task_status || 'none',
    coverage: payload?.coverage || 'keyword_structured_only',
    truncated: Boolean(payload?.truncated),
    buyer: normalizePage(payload?.buyer),
    seller: normalizePage(payload?.seller)
  }
}

function roleLabel(role) {
  if (role === 'buyer' || role === 'seller') return t(`supplyChain.workspace.roles.${role}`)
  return role || t('supplyChain.workspace.common.unset')
}

function sourceAccountLabel(accountId, accountName) {
  return readableAccountName(accountName, '') || t('supplyChain.workspace.common.unknownAccount')
}

function customerNameLabel(name) {
  return readableCustomerName(name, t('supplyChain.workspace.common.unknownCustomer'))
}

function evidenceTimeLabel(evidence) {
  return readableEvidenceTime(evidence?.occurred_at) || t('supplyChain.workspace.common.unset')
}

function statusLabel(status) {
  if (!status) return t('supplyChain.workspace.common.unset')
  const key = `supplyChain.workspace.status.${status}`
  const label = t(key)
  return label === key ? status : label
}

function errorText(failure) {
  const status = failure?.status || failure?.response?.status
  if (status === 401 || status === 403) return t('supplyChain.workspace.errors.permissionDenied')
  return failure?.message || t('supplyChain.workspace.errors.loadFailed')
}

const groups = computed(() => {
  const map = new Map()
  for (const role of ['buyer', 'seller']) {
    for (const item of result.value[role].items) {
      const customerId = String(item.customer_id || '')
      if (!map.has(customerId)) {
        map.set(customerId, { customerId, customerName: readableCustomerName(item.customer_name, ''), items: [] })
      }
      map.get(customerId).items.push({ ...item, role: item.role || role })
    }
  }
  return Array.from(map.values())
})

let loadVersion = 0
let appliedFilters = null
function snapshotFilters() {
  return {
    keyword: filters.keyword, specification: filters.specification, price: filters.price,
    priceMin: filters.priceMin, priceMax: filters.priceMax, currency: filters.currency,
    unit: filters.unit, location: filters.location, validFrom: filters.validFrom,
    validUntil: filters.validUntil, role: filters.role, status: filters.status,
    includeHistorical: filters.includeHistorical
  }
}
function params() {
  const source = appliedFilters || snapshotFilters()
  const request = {
    search_mode: 'keyword_structured',
    page: pages.buyer,
    page_size: 20,
    buyer_page: pages.buyer,
    buyer_page_size: 20,
    seller_page: pages.seller,
    seller_page_size: 20,
    include_historical: source.includeHistorical
  }
  if (source.role) request.role = source.role
  if (source.status) request.status = source.status
  for (const [key, value] of Object.entries({
    keyword: source.keyword, specification: source.specification, price: source.price,
    price_min: source.priceMin, price_max: source.priceMax, currency: source.currency,
    unit: source.unit, location: source.location, valid_from: source.validFrom,
    valid_until: source.validUntil
  })) {
    const trimmed = String(value || '').trim()
    if (trimmed) request[key] = trimmed
  }
  return request
}
async function load() {
  const version = ++loadVersion
  loading.value = true
  error.value = ''
  try {
    const projection = normalizeProjection(await supplyChainApi.searchSupplyChain(params()))
    if (version !== loadVersion) return
    result.value = projection
    pages.buyer = projection.buyer.page
    pages.seller = projection.seller.page
    loaded.value = true
  } catch (failure) {
    if (version !== loadVersion) return
    error.value = errorText(failure)
  } finally {
    if (version === loadVersion) loading.value = false
  }
}

function coverageLabel(coverage) {
  const key = `supplyChain.workspace.search.coverage.${coverage}`
  const label = t(key)
  return label === key ? t('supplyChain.workspace.search.coverage.partial') : label
}

async function changePage(role, delta) {
  const nextPage = pages[role] + delta
  if (nextPage < 1 || (delta > 0 && !result.value[role].has_more)) return
  const previous = pages[role]
  pages[role] = nextPage
  await load()
  if (error.value) pages[role] = previous
}

function submitSearch() {
  pages.buyer = 1
  pages.seller = 1
  appliedFilters = snapshotFilters()
  load()
}

function reset() {
  filters.keyword = ''
  filters.specification = ''
  filters.price = ''
  filters.priceMin = ''
  filters.priceMax = ''
  filters.currency = ''
  filters.unit = ''
  filters.location = ''
  filters.validFrom = ''
  filters.validUntil = ''
  filters.role = ''
  filters.status = 'active'
  filters.includeHistorical = false
  pages.buyer = 1
  pages.seller = 1
  appliedFilters = snapshotFilters()
  return load()
}

function openCustomer360(customerId) {
  if (!customerId) return
  Promise.resolve(router?.push?.({ path: '/customer360/list', query: { id: String(customerId), tab: 'supplyChain' } })).catch(() => {})
}

function openWorkspace() {
  const source = appliedFilters || filters
  const query = { mode: 'search' }
  if (source.keyword?.trim()) query.keyword = source.keyword.trim()
  if (source.specification?.trim()) query.specification = source.specification.trim()
  if (source.price?.trim()) query.price = source.price.trim()
  if (source.priceMin?.trim()) query.price_min = source.priceMin.trim()
  if (source.priceMax?.trim()) query.price_max = source.priceMax.trim()
  if (source.currency?.trim()) query.currency = source.currency.trim()
  if (source.unit?.trim()) query.unit = source.unit.trim()
  if (source.location?.trim()) query.location = source.location.trim()
  if (source.validFrom?.trim()) query.valid_from = source.validFrom.trim()
  if (source.validUntil?.trim()) query.valid_until = source.validUntil.trim()
  if (source.role) query.role = source.role
  if (source.status) query.status = source.status
  if (source.includeHistorical) query.include_historical = 'true'
  Promise.resolve(router?.push?.({ path: '/supplyChain/workspace', query })).catch(() => {})
}

onMounted(() => {
  if (props.autoLoad) load()
})
</script>

<style scoped>
.supply-chain-search-panel { margin-top: 16px; padding: 12px; border: 1px solid #ebeef5; border-radius: 6px; font-size: 13px; }
.panel-head, .filter-row, .group-head, .item-head, .evidence-line, .match-line, .summary { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.panel-head, .group-head { justify-content: space-between; }
.panel-hint, .muted { color: #909399; font-size: 12px; }
.filter-row { margin: 10px 0; }
.group-card, .item-card { margin-top: 8px; padding-top: 8px; border-top: 1px solid #ebeef5; overflow-wrap: anywhere; }
.empty-text { padding: 10px 0; color: #909399; text-align: center; }
</style>
