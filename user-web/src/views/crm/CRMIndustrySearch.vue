<template>
  <el-card
    class="crm-industry-search"
    shadow="never"
  >
    <template #header>
      <div class="search-head">
        <strong>{{ t('cross') }}</strong>
        <el-popover
          trigger="click"
          :width="280"
          :content="t('searchGuide')"
        >
          <template #reference>
            <el-button
              link
              type="primary"
            >
              {{ t('scopeHelp') }}
            </el-button>
          </template>
        </el-popover>
      </div>
    </template>
    <el-form
      inline
      class="crm-search-filters"
      @submit.prevent="submit()"
    >
      <el-form-item :label="t('category')">
        <el-select
          v-model="filters.types"
          multiple
          collapse-tags
          collapse-tags-tooltip
          :placeholder="t('all')"
          clearable
        >
          <el-option
            v-for="type in types"
            :key="type"
            :value="type"
            :label="t(type)"
          />
        </el-select>
      </el-form-item>
      <el-form-item :label="t('keyword')">
        <el-input
          v-model="filters.keyword"
          :placeholder="t('terms')"
          clearable
          @keyup.enter="submit()"
        />
      </el-form-item>
      <el-form-item :label="t('source_account_id')">
        <el-select
          v-model="filters.source_account_id"
          clearable
          filterable
          :placeholder="t('all')"
          @visible-change="loadAccounts"
        >
          <el-option
            v-for="account in accounts"
            :key="account.value"
            :value="String(account.value)"
            :label="account.label"
          />
        </el-select>
      </el-form-item>
      <el-form-item
        v-for="field in dictionaryFields"
        :key="field"
        :label="t(field)"
      >
        <el-select
          v-model="filters[field]"
          :placeholder="t('all')"
          clearable
          filterable
          allow-create
          default-first-option
        >
          <el-option
            v-for="item in dictionaries[field]"
            :key="item.code"
            :value="item.code"
            :label="item.name || item.code"
          />
        </el-select>
      </el-form-item>
      <el-form-item :label="t('tag')">
        <el-input
          v-model="filters.tag"
          clearable
          @keyup.enter="submit()"
        />
      </el-form-item>
      <el-form-item>
        <el-button
          type="primary"
          :loading="loading"
          @click="submit()"
        >
          {{ t('search') }}
        </el-button>
        <el-button @click="reset">
          {{ t('reset') }}
        </el-button>
      </el-form-item>
    </el-form>
    <el-alert
      v-if="dictionaryFailed"
      :title="t('dictFailure')"
      type="warning"
      :closable="false"
    />
    <el-alert
      v-if="scopeTitle"
      :title="scopeTitle"
      type="info"
      show-icon
      :closable="false"
    />
    <el-alert
      v-if="error"
      :title="t(error)"
      type="error"
      show-icon
      :closable="false"
    >
      <el-button
        v-if="error === 'failed'"
        link
        @click="load(applied)"
      >
        {{ t('retry') }}
      </el-button>
    </el-alert>
    <div
      v-loading="loading"
      class="crm-search-results"
    >
      <template v-if="result">
        <div class="summary">
          <span v-if="available.length">{{ t('pageInfo', { total: visibleTotal }) }}</span>
          <el-tag
            v-for="stat in available"
            :key="stat.entity_type"
          >
            {{ t(stat.entity_type) }} · {{ stat.total }}
          </el-tag>
        </div>
        <el-alert
          v-for="stat in failures"
          :key="stat.entity_type"
          :closable="false"
          type="warning"
          show-icon
          :title="t(stat.status === 'out_of_scope' ? 'forbidden' : 'unavailable', { type: t(stat.entity_type) })"
        >
          <el-button
            v-if="stat.status !== 'out_of_scope'"
            link
            @click="load(applied)"
          >
            {{ t('retry') }}
          </el-button>
        </el-alert>
        <el-table
          v-if="available.length"
          :data="rows"
          :empty-text="t('missing')"
          stripe
        >
          <el-table-column
            :label="t('category')"
            min-width="110"
          >
            <template #default="{ row }">
              {{ t(row.entity_type) }}
            </template>
          </el-table-column>
          <el-table-column
            prop="id"
            :label="t('id')"
            min-width="135"
            show-overflow-tooltip
          />
          <el-table-column
            prop="name"
            :label="t('name')"
            min-width="140"
            show-overflow-tooltip
          />
          <el-table-column
            prop="phone"
            :label="t('phone')"
            min-width="130"
          />
          <el-table-column
            prop="email"
            :label="t('email')"
            min-width="165"
            show-overflow-tooltip
          />
          <el-table-column
            prop="industry"
            :label="t('industry')"
            min-width="105"
          />
          <el-table-column
            :label="t('source_channel')"
            min-width="120"
          >
            <template #default="{ row }">
              {{ catalog.channelLabel(row.source_channel) || '-' }}
            </template>
          </el-table-column>
          <el-table-column
            :label="t('source_account_id')"
            min-width="135"
            show-overflow-tooltip
          >
            <template #default="{ row }">
              {{ catalog.accountLabel(row.source_account_id) || '-' }}
            </template>
          </el-table-column>
          <el-table-column
            prop="company_id"
            :label="t('company_id')"
            min-width="115"
          >
            <template #default="{ row }">
              {{ row.company_id ?? '-' }}
            </template>
          </el-table-column>
          <el-table-column
            :label="t('actions')"
            fixed="right"
            width="185"
          >
            <template #default="{ row }">
              <el-button
                link
                type="primary"
                class="crm-search-detail"
                @click="selected = row"
              >
                {{ t('details') }}
              </el-button>
              <el-button
                link
                type="primary"
                class="crm-search-source"
                @click="openSource(row)"
              >
                {{ t('openSource') }}
              </el-button>
            </template>
          </el-table-column>
        </el-table>
        <div class="summary">
          <el-tag
            v-for="cell in visibleCounts"
            :key="`${cell.industry}-${cell.source_account_id}`"
            type="info"
          >
            {{ cell.industry || t('unclassified') }} / {{ catalog.accountLabel(cell.source_account_id) || t('noAccount') }} · {{ cell.count }}
          </el-tag>
        </div>
        <el-pagination
          v-if="available.length"
          :current-page="applied.page"
          :page-size="applied.page_size"
          :total="largestTotal"
          layout="prev, pager, next, sizes"
          :page-sizes="[10, 20, 50, 100]"
          @current-change="changePage"
          @size-change="size => changePage(1, size)"
        />
      </template>
    </div>
    <CRMRecordDetail
      :record="selected"
      @close="selected = null"
    >
      <el-button
        v-if="selected"
        type="primary"
        @click="openSource(selected)"
      >
        {{ t('openSource') }}
      </el-button>
    </CRMRecordDetail>
  </el-card>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { stringifyQuery, useRoute, useRouter } from 'vue-router'
import { crmApi } from '@/api/crm'
import { crossAccountSearchApi } from '@/api/crossAccountSearch'
import { useChannelCatalogStore } from '@/stores/channelCatalog'
import CRMRecordDetail from './CRMRecordDetail.vue'
import { crmFailure, useCRMSearchLocale } from './crmSearchLocale'
import { ensureRouteLoaded } from '@/router'
import { ElMessage } from 'element-plus'

const props = defineProps({ standalone: Boolean })
const { t } = useCRMSearchLocale()
const catalog = useChannelCatalogStore()
const route = useRoute()
const router = useRouter()
const types = ['customer', 'company', 'contact', 'supplier', 'service_provider']
const dictionaryFields = ['industry', 'business_type', 'requirement_category']
const fields = ['keyword', 'source_account_id', 'tag', ...dictionaryFields]
const dictionaries = reactive({})
const dictionaryFailed = ref(false)
const result = ref(null)
const selected = ref(null)
const loading = ref(false)
const error = ref('')
const allowed = ref(null)
const accounts = computed(() => catalog.accountOptions().filter(option => allowed.value === 'all' || allowed.value?.includes(String(option.value))))
const available = computed(() => result.value?.per_type?.filter(stat => stat.available) || [])
const failures = computed(() => result.value?.per_type?.filter(stat => !stat.available) || [])
const visibleTotal = computed(() => available.value.reduce((total, stat) => total + Number(stat.total || 0), 0))
const visibleCounts = computed(() => {
  if (!failures.value.length) return result.value?.cross_tab || []
  const counts = new Map()
  for (const stat of available.value) {
    for (const cell of stat.cross_tab || []) {
      const key = JSON.stringify([cell.industry, cell.source_account_id])
      counts.set(key, { ...cell, count: (counts.get(key)?.count || 0) + cell.count })
    }
  }
  return [...counts.values()]
})
const largestTotal = computed(() => Math.max(0, ...available.value.map(stat => stat.total)))
const rows = computed(() => result.value?.items?.filter(row => available.value.some(stat => stat.entity_type === row.entity_type)) || [])
const scopeTitle = computed(() => {
  const scope = result.value?.scope
  if (!scope) return ''
  if (!scope.all_accounts && !scope.authorized_account_count) return t('denied')
  const label = scope.all_accounts ? t('scopeAll') : t('scopeSome', { count: scope.authorized_account_count })
  return props.standalone || !scope.all_accounts ? `${label} · ${t('masked')}` : label
})

function readFilters(query) {
  const selectedTypes = String(query.entity_types || 'customer').split(',').filter(type => types.includes(type))
  return { types: [...new Set(selectedTypes)], ...Object.fromEntries(fields.map(key => [key, String(query[key] || '')])) }
}

const filters = reactive(readFilters(route.query))
const applied = ref({})
let sequence = 0

function searchParams(page, size) {
  const params = { entity_types: (filters.types.length ? filters.types : types).join(','), page, page_size: size }
  for (const key of fields) {
    if (filters[key]?.trim()) params[key] = filters[key].trim()
  }
  return params
}

async function loadAccounts(open) {
  if (!open || allowed.value) return
  const current = sequence
  try {
    const response = await crmApi.crossIndustry({ entity_types: 'customer', page: 1, page_size: 1, mask_contacts: true })
    if (current === sequence) allowed.value = response.scope.all_accounts ? 'all' : response.authorized_account_ids || []
  } catch (failure) {
    if (current === sequence) error.value = crmFailure(failure)
  }
}

function clearSearch() {
  sequence++
  selected.value = null
  result.value = null
  allowed.value = null
  error.value = ''
  loading.value = false
}

async function load(params) {
  clearSearch()
  const current = sequence
  loading.value = true
  applied.value = params
  try {
    const legacy = props.standalone && params.entity_types === 'customer' && !params.source_account_id && !params.business_type && !params.requirement_category && !params.tag
    let response
    if (legacy) {
      const { keyword, industry, page, page_size } = params
      const customers = await crossAccountSearchApi.searchCustomers({ keyword, industry, page, page_size })
      const denied = customers.scope?.restricted && !customers.scope?.authorized_account_count && !customers.scope?.all_accounts
      response = { scope: customers.scope, total: customers.total, cross_tab: [],
        items: (customers.list || []).map(row => ({ ...row, entity_type: 'customer' })),
        per_type: [{ entity_type: 'customer', available: !denied, status: denied ? 'out_of_scope' : 'available', total: customers.total }],
      }
    } else {
      response = await crmApi.crossIndustry({ ...params, mask_contacts: props.standalone })
    }
    if (current !== sequence) return
    if (!Array.isArray(response?.per_type) || !Array.isArray(response.items)) throw new Error()
    allowed.value = response.scope?.all_accounts ? 'all' : response.authorized_account_ids || null
    result.value = response
  } catch (failure) {
    if (current === sequence) error.value = crmFailure(failure)
  } finally {
    if (current === sequence) loading.value = false
  }
}

function restore() {
  if (route.name !== (props.standalone ? 'CrossAccountSearchList' : 'CrmProfile360')) return
  Object.assign(filters, readFilters(route.query))
  if (!props.standalone && !route.query.entity_types) {
    clearSearch()
    applied.value = {}
    return
  }
  const size = Number(route.query.page_size)
  const page = Number(route.query.page)
  load(searchParams(Number.isSafeInteger(page) && page > 0 ? page : 1, [10, 20, 50, 100].includes(size) ? size : 20))
}

function navigate(params) {
  const query = { ...route.query }
  if (!props.standalone) query.profile_account ??= query.source_account_id || ''
  for (const key of fields) delete query[key]
  const target = { query: { ...query, ...params } }
  if (router.resolve(target).fullPath === route.fullPath) load(params)
  else router.replace(target)
}

function changePage(page, size = applied.value.page_size) {
  navigate({ ...applied.value, page, page_size: size })
}

function submit() {
  navigate(searchParams(1, applied.value.page_size || 20))
}

function reset() {
  const defaults = readFilters({})
  filters.types = [...defaults.types]
  for (const key of fields) filters[key] = defaults[key]
  submit()
}

function openSource(row) {
  const id = row.entity_type === 'customer' ? row.id : row.customer_id
  if (!id) {
    ElMessage.warning(t('sourceMissing'))
    return
  }
  selected.value = null
  const query = {
    from_search: props.standalone ? 'list' : 'profile',
    source_account_id: row.customer_source_account_id || row.source_account_id || undefined,
    search_query: stringifyQuery(applied.value),
    search_customer: props.standalone ? undefined : route.params.id || route.query.id,
    search_profile_account: props.standalone ? undefined : route.query.profile_account ?? route.query.source_account_id ?? '',
  }
  ensureRouteLoaded('/crm/profile360').then(() => {
    router.push({ name: 'CrmProfile360', params: { id }, query, hash: '#crm-sources' })
  })
}

watch(filters, clearSearch, { flush: 'sync' })
watch(() => route.query, restore)
onBeforeUnmount(clearSearch)
onMounted(() => {
  catalog.ensure()
  restore()
  for (const field of dictionaryFields) {
    crmApi.businessDictionary(`crm_${field}`).then(response => { dictionaries[field] = response.list || [] }).catch(() => { dictionaryFailed.value = true })
  }
})
</script>

<style scoped>
.search-head, .summary { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.search-head { justify-content: space-between; }
.crm-search-filters :deep(.el-select) { width: 195px; }
.crm-search-filters :deep(.el-input) { width: 230px; }
.crm-search-results { min-height: 45px; overflow-x: auto; }
.summary:not(:empty), .el-alert { margin: 6px 0 12px; }
.el-pagination { margin: 12px 0 0; justify-content: flex-end; }
</style>
