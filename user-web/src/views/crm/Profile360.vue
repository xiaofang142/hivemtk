<template>
  <div class="crm-page">
    <div class="page-head">
      <div>
        <h2 class="page-title">
          {{ t('profile') }}
        </h2>
        <span class="page-sub">{{ t('profileGuide') }}</span>
      </div>
      <el-button
        v-if="route.query.from_search"
        class="crm-search-return"
        @click="returnToSearch"
      >
        {{ t('back') }}
      </el-button>
      <el-button
        type="primary"
        :loading="aiLoading"
        :disabled="!view || !customerId.trim()"
        @click="analyze"
      >
        {{ t('generate') }}
      </el-button>
    </div>
    <el-card shadow="never">
      <el-form
        inline
        @submit.prevent="selectCustomer"
      >
        <el-form-item :label="t('customerId')">
          <el-input
            v-model="customerId"
            :placeholder="t('customerId')"
            clearable
            style="width: min(320px, 70vw)"
            @keydown.enter.prevent="selectCustomer"
          />
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            native-type="submit"
            :disabled="!customerId.trim()"
            :loading="loading"
          >
            {{ t('load') }}
          </el-button>
        </el-form-item>
      </el-form>
      <el-alert
        v-if="error"
        :title="t(error)"
        :type="error === 'failed' ? 'error' : 'warning'"
        :closable="false"
      >
        <el-button
          v-if="error === 'failed'"
          link
          @click="loadView"
        >
          {{ t('retry') }}
        </el-button>
      </el-alert>
    </el-card>
    <template v-if="view">
      <el-card
        shadow="never"
        class="crm-profile-summary"
      >
        <template #header>
          {{ t('summary') }}
        </template>
        <el-alert
          v-if="sectionError('profile')"
          :title="t(sectionError('profile'))"
          :closable="false"
          type="warning"
        >
          <el-button
            v-if="sectionError('profile') === 'failed'"
            link
            @click="loadView"
          >
            {{ t('retry') }}
          </el-button>
        </el-alert>
        <el-descriptions
          :column="2"
          border
        >
          <el-descriptions-item :label="t('customerId')">
            {{ view.customer_id }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('name')">
            {{ sectionError('profile') ? t(sectionError('profile')) : basic.user_name || '—' }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('industry')">
            {{ basic.industry || '—' }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('business_type')">
            {{ basic.business_type || '—' }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('requirement_category')">
            {{ basic.requirement_category || '—' }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('source_account_id')">
            <el-button
              v-if="basic.source_account_id"
              type="primary"
              link
              @click="openAccount(basic.source_account_id)"
            >
              {{ catalog.accountLabel(basic.source_account_id) }}
            </el-button>
            <span v-else>—</span>
          </el-descriptions-item>
          <el-descriptions-item :label="t('first')">
            {{ basic.first_touch_at || '—' }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('last')">
            {{ basic.last_touch_at || '—' }}
          </el-descriptions-item>
          <el-descriptions-item
            v-for="section in sections"
            :key="section.key"
            :label="t(section.type)"
          >
            {{ sectionError(section.key) ? t(sectionError(section.key)) : view.sub_states[section.key].total }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('tags')">
            <el-button
              v-for="tag in tags"
              :key="tag"
              link
              type="primary"
              @click="openAccount(basic.source_account_id, tag)"
            >
              {{ tag }}
            </el-button>
            <span v-if="!tags.length">{{ t(sectionError('profile') || 'missing') }}</span>
          </el-descriptions-item>
          <el-descriptions-item :label="t('timeline')">
            <el-button
              class="crm-open-timeline"
              link
              type="primary"
              @click="openTimeline"
            >
              {{ t('timeline') }}
            </el-button>
            <el-button
              class="crm-customer-360"
              link
              type="primary"
              :title="t('timelineInfo')"
              @click="openCustomer360"
            >
              {{ t('customer360') }}
            </el-button>
          </el-descriptions-item>
        </el-descriptions>
      </el-card>
      <el-dialog
        v-model="timelineVisible"
        :title="t('timeline')"
        width="min(600px, 94vw)"
      >
        <div
          v-loading="busy.timeline"
          class="crm-timeline"
        >
          <div v-if="timelineError">
            {{ t(timelineError) }}
            <el-button
              v-if="timelineError === 'failed'"
              class="crm-timeline-retry"
              link
              type="primary"
              @click="openTimeline"
            >
              {{ t('retry') }}
            </el-button>
          </div>
          <el-timeline v-else-if="events.length">
            <el-timeline-item
              v-for="event in events"
              :key="event.id"
              :timestamp="event.occurred_at || event.created_at"
            >
              <strong>{{ event.event_type }}</strong>
              <p>{{ [event.event_source, event.event_data].filter(Boolean).join(' · ') }}</p>
            </el-timeline-item>
          </el-timeline>
          <span v-else-if="!busy.timeline">{{ t('missing') }}</span>
        </div>
        <template #footer>
          <el-button
            type="primary"
            @click="openCustomer360"
          >
            {{ t('customer360') }}
          </el-button>
        </template>
      </el-dialog>
      <div class="crm-resources">
        <el-card
          v-for="section in sections"
          :key="section.key"
          :class="`crm-${section.key}`"
          shadow="never"
        >
          <template #header>
            {{ t(section.type) }}
            <span v-if="!sectionError(section.key)"> · {{ view.sub_states[section.key].total }}</span>
          </template>
          <div v-loading="busy[section.key]">
            <div
              v-if="sectionError(section.key)"
              role="status"
            >
              {{ t(sectionError(section.key)) }}
              <el-button
                v-if="sectionError(section.key) === 'failed'"
                link
                @click="loadSection(section.key, view.sub_states[section.key]?.page || 1)"
              >
                {{ t('retry') }}
              </el-button>
            </div>
            <template v-else>
              <div v-if="!view.sub_states[section.key].total">
                {{ t('missing') }}
              </div>
              <div
                v-else
                class="resource-list"
              >
                <el-button
                  v-for="row in view[section.key]"
                  :key="row.id"
                  class="crm-resource-detail"
                  link
                  type="primary"
                  @click="selected = row"
                >
                  {{ row.name }} · {{ catalog.accountLabel(row.channel_account_id || row.source_account_id || basic.source_account_id) || '—' }}
                </el-button>
              </div>
              <el-pagination
                v-if="view.sub_states[section.key].total > view.sub_states[section.key].page_size"
                :current-page="view.sub_states[section.key].page"
                :page-size="view.sub_states[section.key].page_size"
                :total="view.sub_states[section.key].total"
                layout="prev, pager, next"
                :disabled="busy[section.key]"
                @current-change="page => loadSection(section.key, page)"
              />
            </template>
          </div>
        </el-card>
      </div>
      <CRMRecordDetail
        :record="selected"
        @close="selected = null"
      >
        <el-button
          type="primary"
          @click="showSource"
        >
          {{ t('openSource') }}
        </el-button>
      </CRMRecordDetail>
      <section
        id="crm-sources"
        ref="sourcesPanel"
      >
        <el-card shadow="never">
          <template #header>
            {{ t('sourceTitle') }}
          </template>
          <div v-if="view.sub_states.sources && sectionError('sources')">
            {{ t(sectionError('sources')) }}
            <el-button
              v-if="sectionError('sources') === 'failed'"
              link
              @click="loadView"
            >
              {{ t('retry') }}
            </el-button>
          </div>
          <div
            v-else
            class="source-list"
          >
            <span v-if="!sources.length">{{ t('missing') }}</span>
            <el-button
              v-for="(source, index) in sources"
              :key="index"
              link
              type="primary"
              @click="openAccount(source.account_id)"
            >
              {{ catalog.channelLabel(source.channel) }} {{ catalog.accountLabel(source.account_id) }} · {{ source.conversation_id || source.message_id || t('missing') }}
            </el-button>
          </div>
          <CRMSourceHistory
            v-if="!view.sub_states.sources || !sectionError('sources')"
            :key="view.customer_id"
            :customer-id="view.customer_id"
          />
        </el-card>
      </section>
      <div class="crm-resources">
        <el-card shadow="never">
          <template #header>
            {{ t('suggestions') }}
          </template>
          <el-empty
            v-if="!suggestions.length"
            :description="t('emptySuggestions')"
            :image-size="50"
          />
          <div
            v-for="(suggestion, index) in suggestions"
            :key="index"
            class="suggestion"
          >
            <el-tag
              size="small"
              type="info"
            >
              {{ suggestion.kind }}
            </el-tag>
            <b>{{ suggestion.title }}</b>
            <span>{{ t('confidence') }} {{ Math.round((suggestion.confidence || 0) * 100) }}%</span>
            <p>{{ suggestion.content }}</p>
            <div
              v-for="(item, position) in suggestion.evidence"
              :key="position"
            >
              {{ item.type }}:{{ item.ref }} = {{ item.snippet }}
            </div>
          </div>
        </el-card>
        <el-card shadow="never">
          <template #header>
            供应链资料库（需求 / 服务）
          </template>
          <div v-loading="supplyLoading">
            <div style="font-weight:600;margin:8px 0;">需求资料库（买方）</div>
            <el-table :data="supplyBuyerItems" size="small" empty-text="暂无需求资料" style="margin-bottom:16px;">
              <el-table-column prop="title" label="需求标题" min-width="160" />
              <el-table-column prop="product_service_type" label="类型" min-width="120" />
              <el-table-column prop="description" label="需求描述" min-width="220" show-overflow-tooltip />
              <el-table-column prop="price_summary" label="价格/预算" min-width="140" />
              <el-table-column prop="status" label="状态" min-width="90" />
              <el-table-column prop="source_account_id" label="来源账号" min-width="100" />
            </el-table>
            <div style="font-weight:600;margin:8px 0;">服务/产品资料库（卖方）</div>
            <el-table :data="supplySellerItems" size="small" empty-text="暂无服务资料">
              <el-table-column prop="title" label="服务标题" min-width="160" />
              <el-table-column prop="product_service_type" label="类型" min-width="120" />
              <el-table-column prop="description" label="服务描述" min-width="220" show-overflow-tooltip />
              <el-table-column prop="price_summary" label="报价" min-width="140" />
              <el-table-column prop="status" label="状态" min-width="90" />
              <el-table-column prop="source_account_id" label="来源账号" min-width="100" />
            </el-table>
          </div>
        </el-card>
        <el-card shadow="never">
          <template #header>
            {{ t('history') }}
          </template>
          <div v-if="sectionError('merge_history')">
            {{ t(sectionError('merge_history')) }}
            <el-button
              v-if="sectionError('merge_history') === 'failed'"
              link
              @click="loadSection('merge_history', 1)"
            >
              {{ t('retry') }}
            </el-button>
          </div>
          <el-table
            v-else
            :data="view.merge_history || []"
            size="small"
            :empty-text="t('missing')"
          >
            <el-table-column
              prop="merge_id"
              label="ID"
              min-width="130"
            />
            <el-table-column
              prop="rule_name"
              :label="t('rule')"
              min-width="110"
            />
            <el-table-column
              prop="operator_name"
              :label="t('operator')"
              min-width="100"
            />
            <el-table-column
              prop="created_at"
              :label="t('created')"
              min-width="160"
            />
          </el-table>
        </el-card>
      </div>
    </template>
    <CRMIndustrySearch />
  </div>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { parseQuery, useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { crmApi } from '@/api/crm'
import { getCustomerEvents } from '@/api/customer360'
import { listSupplyChainItems } from '@/api/supplyChain'
import { useChannelCatalogStore } from '@/stores/channelCatalog'
import { isUserReportedError } from '@/utils/errorReporting'
import CRMIndustrySearch from './CRMIndustrySearch.vue'
import CRMRecordDetail from './CRMRecordDetail.vue'
import CRMSourceHistory from './CRMSourceHistory.vue'
import { crmFailure, crmTags, useCRMSearchLocale } from './crmSearchLocale'
import { ensureRouteLoaded } from '@/router'

const { t } = useCRMSearchLocale()
const catalog = useChannelCatalogStore()
const route = useRoute()
const router = useRouter()
const sections = [
  { key: 'companies', type: 'company' }, { key: 'contacts', type: 'contact' },
  { key: 'suppliers', type: 'supplier' }, { key: 'service_providers', type: 'service_provider' },
]
const customerId = ref('')
const view = ref(null)
const loading = ref(false)
const busy = ref({})
const error = ref('')
const selected = ref(null)
const sourcesPanel = ref(null)
const timelineVisible = ref(false)
const timelineError = ref('')
const events = ref([])
const suggestions = ref([])
const aiLoading = ref(false)
const supplyBuyerItems = ref([])
const supplySellerItems = ref([])
const supplyLoading = ref(false)
let generation = 0

async function loadSupplyChainMaterials(id) {
  supplyBuyerItems.value = []
  supplySellerItems.value = []
  if (!id) return
  supplyLoading.value = true
  try {
    const [buyer, seller] = await Promise.all([
      listSupplyChainItems({ customer_id: id, role: 'buyer', page: 1, page_size: 20 }),
      listSupplyChainItems({ customer_id: id, role: 'seller', page: 1, page_size: 20 })
    ])
    const norm = (res) => (res?.items || res?.data?.items || res?.list || []).map((it) => {
      const rev = it.current_revision || it.revision || it
      const price = rev.price || rev.price_json || it.price || {}
      const raw = typeof price === 'string' ? price : (price.raw || [price.currency, price.amount || price.min_amount, price.unit].filter(Boolean).join(' '))
      return {
        ...it,
        title: rev.title || it.title || '',
        product_service_type: rev.product_service_type || it.product_service_type || '',
        description: rev.description || it.description || '',
        price_summary: raw || it.price_summary || '',
        status: it.status || rev.status || ''
      }
    })
    supplyBuyerItems.value = norm(buyer)
    supplySellerItems.value = norm(seller)
  } catch (_) {
    supplyBuyerItems.value = []
    supplySellerItems.value = []
  } finally {
    supplyLoading.value = false
  }
}

function sectionError(key) {
  const state = view.value?.sub_states?.[key]
  if (state?.status === 'out_of_scope') return 'denied'
  if (state?.available === false || state?.status === 'failed') return 'failed'
  if (!state && key !== 'profile') return 'failed'
  return ''
}

const basic = computed(() => sectionError('profile') ? {} : view.value?.profile?.basic_info || {})
const tags = computed(() => sectionError('profile') ? [] : [...new Set([...crmTags(basic.value.tags), ...crmTags(view.value?.profile?.user_profile?.tags)])])
const sources = computed(() => (view.value?.sources || [view.value?.source]).filter(source => source && source.status !== 'out_of_scope'))
const account = computed(() => String(route.query.profile_account ?? route.query.source_account_id ?? ''))

function selectCustomer() {
  const id = customerId.value.trim()
  if (!id || loading.value) return
  if (id === route.params.id) loadView()
  else ensureRouteLoaded('/crm/profile360').then(() => {
    router.push({ name: 'CrmProfile360', params: { id }, query: route.query })
  })
}

function clearView() {
  generation++
  selected.value = null
  timelineVisible.value = false
  timelineError.value = ''
  events.value = []
  suggestions.value = []
  aiLoading.value = false
  busy.value = {}
  view.value = null
  error.value = ''
  loading.value = false
}

function profileAccessRevoked(response) {
  return response?.sub_states?.profile?.status === 'out_of_scope' || response?.sub_states?.sources?.status === 'out_of_scope'
}

async function loadView() {
  if (route.name !== 'CrmProfile360') return
  const id = String(route.params.id || route.query.id || '').trim()
  if (customerId.value === id) clearView()
  else customerId.value = id
  if (!id) return
  const current = generation
  loading.value = true
  try {
    const response = await crmApi.view360(id, { page: 1, page_size: 50, source_account_id: account.value || undefined })
    if (generation !== current) return
    if (response?.customer_id !== id || !response.sub_states) throw new Error()
    if (profileAccessRevoked(response)) {
      error.value = 'denied'
      return
    }
    view.value = response
    loadSupplyChainMaterials(id)
    if (route.hash === '#crm-sources') await showSource()
  } catch (failure) {
    if (generation !== current) return
    error.value = crmFailure(failure)
    if (failure?.message && !isUserReportedError(failure)) ElMessage.error(failure.message)
  } finally {
    if (generation === current) loading.value = false
  }
}

async function loadSection(key, page) {
  if (!view.value || busy.value[key]) return
  const current = generation
  const id = view.value.customer_id
  const pageSize = view.value.sub_states[key]?.page_size || 50
  busy.value[key] = true
  selected.value = null
  try {
    const response = await crmApi.view360(id, { section: key, page, page_size: pageSize, source_account_id: account.value || undefined })
    if (generation !== current) return
    if (profileAccessRevoked(response)) {
      clearView()
      error.value = 'denied'
      return
    }
    if (response?.customer_id !== id || !response.sub_states?.[key]) throw new Error()
    const state = response.sub_states[key]
    view.value.sub_states[key] = state
    view.value[key] = state.available && !sectionError(key) ? response[key] || [] : []
  } catch (failure) {
    if (generation !== current) return
    const status = crmFailure(failure)
    if (status !== 'failed') {
      clearView()
      error.value = status
      return
    }
    view.value.sub_states[key] = { page, page_size: pageSize, available: false, status }
    view.value[key] = []
  } finally {
    if (generation === current) busy.value[key] = false
  }
}

async function showSource() {
  selected.value = null
  await nextTick()
  sourcesPanel.value?.scrollIntoView?.({ block: 'start' })
}

function openAccount(source, tag) {
  ensureRouteLoaded('/crossAccountSearch/list').then(() => {
    router.push({ name: 'CrossAccountSearchList', query: { source_account_id: source || undefined, tag, entity_types: 'customer' } })
  })
}

async function openTimeline() {
  if (!view.value || busy.value.timeline) return
  const current = generation
  timelineVisible.value = true
  busy.value.timeline = true
  timelineError.value = ''
  events.value = []
  try {
    const response = await getCustomerEvents(view.value.customer_id, { limit: 50 })
    if (generation !== current) return
    if (!Array.isArray(response?.events)) throw new Error()
    events.value = response.events
  } catch (failure) {
    if (generation !== current) return
    const status = crmFailure(failure)
    if (status === 'denied') {
      clearView()
      error.value = status
    } else timelineError.value = status
  } finally {
    if (generation === current) busy.value.timeline = false
  }
}

function openCustomer360() {
  ensureRouteLoaded('/customer360/list').then(() => {
    router.push({ name: 'Customer360List', query: { id: view.value.customer_id, source_account_id: account.value || basic.value.source_account_id } })
  })
}

function returnToSearch() {
  const { from_search, search_query, search_customer, search_profile_account } = route.query
  const query = parseQuery(String(search_query || ''))
  if (from_search === 'profile') {
    query.profile_account = search_profile_account || ''
    ensureRouteLoaded('/crm/profile360').then(() => {
      router.push({ name: 'CrmProfile360', params: { id: search_customer || '' }, query })
    })
  } else ensureRouteLoaded('/crossAccountSearch/list').then(() => {
    router.push({ name: 'CrossAccountSearchList', query })
  })
}

async function analyze() {
  if (!view.value || aiLoading.value) return
  const current = generation
  aiLoading.value = true
  suggestions.value = []
  try {
    const response = await crmApi.aiAnalyze({ customer_id: view.value.customer_id })
    if (generation !== current) return
    suggestions.value = Array.isArray(response?.suggestions) ? response.suggestions : []
    if (!suggestions.value.length) ElMessage.info(t('aiEmptyResult'))
  } catch (failure) {
    if (generation !== current) return
    if (crmFailure(failure) === 'denied') {
      clearView()
      error.value = 'denied'
    } else if (!isUserReportedError(failure)) ElMessage.error(failure?.message || t('aiFailure'))
  } finally {
    if (generation === current) aiLoading.value = false
  }
}

watch(customerId, clearView, { flush: 'sync' })
watch([() => route.params.id, () => route.query.id, account], loadView, { immediate: true })
watch(() => route.hash, hash => {
  if (hash === '#crm-sources' && view.value) showSource()
})
onBeforeUnmount(clearView)
</script>

<style scoped>
.crm-page { display: grid; gap: 12px; padding: 16px; grid-template-columns: minmax(0, 1fr); }
.page-head, .source-list { display: flex; align-items: center; flex-wrap: wrap; gap: 12px; }
.page-head > div { flex: 1; min-width: 220px; }
.page-title { font-size: 18px; margin: 0 0 4px; }
.page-sub { font-size: 13px; color: var(--el-text-color-secondary); }
.crm-resources { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(390px, 100%), 1fr)); gap: 12px; }
.resource-list { display: flex; flex-direction: column; align-items: flex-start; gap: 8px; max-height: 255px; overflow: auto; }
.resource-list .el-button { margin: 0; white-space: normal; text-align: start; }
.el-pagination, .suggestion { margin-top: 12px; }
.crm-timeline { min-height: 60px; max-height: 55vh; overflow: auto; overflow-wrap: anywhere; }
.source-list { margin-bottom: 12px; }
#crm-sources { scroll-margin-top: 70px; }
</style>
