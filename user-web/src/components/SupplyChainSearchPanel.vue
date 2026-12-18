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
        @click="load"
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
          <strong>{{ group.customerName || group.customerId }}</strong>
          <span class="muted">#{{ group.customerId }} · {{ t('supplyChain.workspace.search.hitCount', { count: group.items.length }) }}</span>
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
            <el-tag size="small">{{ roleLabel(item.role) }}</el-tag>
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
            {{ t('supplyChain.workspace.common.specification') }}: {{ item.specification || t('supplyChain.workspace.common.unset') }} ·
            {{ t('supplyChain.workspace.common.price') }}: {{ item.price || t('supplyChain.workspace.common.unset') }} ·
            {{ t('supplyChain.workspace.common.sourceAccount') }}: {{ item.source_account_id || t('supplyChain.workspace.common.unset') }}
          </div>
          <div
            v-for="(evidence, index) in item.evidence || []"
            :key="index"
            class="evidence-line"
          >
            <span>{{ evidence.excerpt || t('supplyChain.workspace.common.unset') }}</span>
            <span class="muted">
              {{ t('supplyChain.workspace.common.session') }}: {{ evidence.session_id }} ·
              {{ t('supplyChain.workspace.common.message') }}: {{ evidence.message_id }}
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
            <span>{{ roleLabel(match.counterpart?.role) }} · {{ match.counterpart?.customer_name }} · {{ match.counterpart?.title }}</span>
            <span class="muted">{{ match.counterpart?.specification || t('supplyChain.workspace.common.unset') }} / {{ match.counterpart?.price || t('supplyChain.workspace.common.unset') }}</span>
          </div>
        </div>
      </div>
    </template>
  </section>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import * as supplyChainApi from '@/api/supplyChain'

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
  role: '',
  status: 'active',
  includeHistorical: false
})
const loading = ref(false)
const loaded = ref(false)
const error = ref('')
const result = ref(normalizeProjection({}))

function normalizePage(page) {
  return {
    total_items: Number(page?.total_items) || 0,
    total_customers: Number(page?.total_customers) || 0,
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
  return role || t('supplyChain.workspace.common.unset')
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
      if (filters.role && (item.role || role) !== filters.role) continue
      const customerId = String(item.customer_id || '')
      if (!map.has(customerId)) {
        map.set(customerId, { customerId, customerName: item.customer_name || customerId, items: [] })
      }
      map.get(customerId).items.push({ ...item, role: item.role || role })
    }
  }
  return Array.from(map.values())
})

function params() {
  const request = {
    page: 1,
    page_size: 20,
    buyer_page: 1,
    buyer_page_size: 20,
    seller_page: 1,
    seller_page_size: 20,
    include_historical: filters.includeHistorical
  }
  if (filters.role) request.role = filters.role
  if (filters.status) request.status = filters.status
  for (const key of ['keyword', 'specification', 'price']) {
    const value = String(filters[key] || '').trim()
    if (value) request[key] = value
  }
  return request
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    result.value = normalizeProjection(await supplyChainApi.searchSupplyChain(params()))
    loaded.value = true
  } catch (failure) {
    result.value = normalizeProjection({})
    loaded.value = false
    error.value = errorText(failure)
  } finally {
    loading.value = false
  }
}

function reset() {
  filters.keyword = ''
  filters.specification = ''
  filters.price = ''
  filters.role = ''
  filters.status = 'active'
  filters.includeHistorical = false
  return load()
}

function openCustomer360(customerId) {
  if (!customerId) return
  Promise.resolve(router?.push?.({ path: '/customer360/list', query: { id: String(customerId) } })).catch(() => {})
}

function openWorkspace() {
  const query = { mode: 'search' }
  if (filters.keyword.trim()) query.keyword = filters.keyword.trim()
  if (filters.role) query.role = filters.role
  if (filters.status) query.status = filters.status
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
