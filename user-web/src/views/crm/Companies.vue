<template>
  <div class="crm-companies-page">
    <div class="page-head">
      <div>
        <h2 class="page-title">
          {{ t('title') }}
        </h2>
        <span class="page-sub">{{ t('subtitle') }}</span>
      </div>
      <div>
        <el-button
          text
          @click="showGuide"
        >
          {{ t('guide') }}
        </el-button>
        <el-button
          class="company-create"
          type="primary"
          @click="openEditor()"
        >
          {{ t('add') }}
        </el-button>
      </div>
    </div>
    <el-card shadow="never">
      <el-form
        class="company-filters"
        inline
        @submit.prevent="reload"
      >
        <el-form-item :label="t('keyword')">
          <el-input
            v-model.trim="filters.keyword"
            :placeholder="t('keywordHint')"
            clearable
          />
        </el-form-item>
        <el-form-item :label="t('industry')">
          <el-select
            v-model="filters.industry"
            clearable
            filterable
            :disabled="dictionaryFailed"
          >
            <el-option
              v-for="entry in industries"
              :key="entry.code"
              :value="entry.code"
              :label="industryName(entry.code)"
            />
          </el-select>
        </el-form-item>
        <el-form-item
          :label="t('tags')"
          class="company-tag-filter"
        >
          <el-input
            v-model.trim="filters.tag"
            :placeholder="t('tagHint')"
            clearable
          />
        </el-form-item>
        <el-form-item>
          <el-button
            class="company-search"
            native-type="submit"
            type="primary"
            :loading="loading"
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
        :title="t('dictFailed')"
        type="warning"
        :closable="false"
      >
        <el-button
          link
          @click="loadIndustries"
        >
          {{ t('retry') }}
        </el-button>
      </el-alert>
      <div class="company-reverse">
        <CRMVisibleSelect
          v-model="customerID"
          kind="customer"
          :placeholder="t('selectCustomer')"
        />
        <el-button
          :disabled="!customerID"
          @click="openCustomerLinks"
        >
          {{ t('companies') }}
        </el-button>
      </div>
      <el-alert
        v-if="failed"
        type="error"
        :title="t('loadFailed')"
        :closable="false"
      >
        <el-button
          link
          @click="fetchList"
        >
          {{ t('retry') }}
        </el-button>
      </el-alert>
      <el-table
        v-else
        v-loading="loading"
        class="company-rows"
        :data="rows"
        border
        stripe
        row-key="id"
        :empty-text="t('noCompanies')"
      >
        <el-table-column
          prop="id"
          label="ID"
          width="90"
        />
        <el-table-column
          prop="name"
          :label="t('name')"
          min-width="180"
          show-overflow-tooltip
        />
        <el-table-column
          prop="region"
          :label="t('region')"
          min-width="110"
        />
        <el-table-column
          :label="t('industry')"
          min-width="130"
        >
          <template #default="{ row }">
            {{ industryName(row.industry) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('tags')"
          min-width="160"
        >
          <template #default="{ row }">
            <el-tag
              v-for="tag in resourceTags(row.tags)"
              :key="tag"
              size="small"
            >
              {{ tag }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('actions')"
          width="240"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              class="company-relations"
              link
              type="primary"
              @click="openCompanyLinks(row)"
            >
              {{ t('contacts') }}
            </el-button>
            <el-button
              class="company-edit"
              link
              type="primary"
              @click="openEditor(row)"
            >
              {{ t('edit') }}
            </el-button>
            <el-button
              link
              type="danger"
              @click="remove(row)"
            >
              {{ t('remove') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
      <el-pagination
        v-if="total > 0"
        v-model:current-page="page"
        :page-size="pageSize"
        :total="total"
        layout="prev, pager, next, total"
        class="pagination"
        @current-change="fetchList"
      />
    </el-card>
    <el-dialog
      v-model="dialogVisible"
      class="company-editor"
      :title="t(currentID ? 'editCompany' : 'add')"
      width="min(560px, 94vw)"
      destroy-on-close
      :show-close="!saving"
      :close-on-click-modal="!saving"
      :close-on-press-escape="!saving"
    >
      <el-form
        :model="form"
        :disabled="saving"
        label-width="auto"
        @submit.prevent="save"
      >
        <el-form-item
          :label="t('name')"
          required
          :error="checkName && !form.name.trim() ? $t('请输入名称') : ''"
        >
          <el-input
            v-model.trim="form.name"
            maxlength="200"
            @blur="checkName = true"
          />
        </el-form-item>
        <el-form-item :label="t('region')">
          <el-input
            v-model.trim="form.region"
            maxlength="64"
          />
        </el-form-item>
        <el-form-item :label="t('industry')">
          <el-select
            v-model="form.industry"
            class="company-industry-editor"
            popper-class="company-industry-options"
            clearable
            filterable
            :disabled="dictionaryFailed"
          >
            <el-option
              v-if="historicalIndustry"
              :value="historicalIndustry"
              :label="`${historicalIndustry} (${t('history')})`"
              disabled
            />
            <el-option
              v-for="entry in industries"
              :key="entry.code"
              :value="entry.code"
              :label="industryName(entry.code)"
              :disabled="!entry.enabled"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="t('tags')">
          <el-select
            v-model="form.tags"
            multiple
            filterable
            allow-create
            default-first-option
            clearable
            :placeholder="t('editTags')"
          >
            <el-option
              v-for="tag in availableTags"
              :key="tag"
              :value="tag"
              :label="tag"
            />
          </el-select>
        </el-form-item>
        <el-form-item
          :label="t('website')"
          class="company-domain"
        >
          <el-input
            v-model.trim="form.domain"
            maxlength="200"
          />
        </el-form-item>
        <el-form-item :label="t('note')">
          <el-input
            v-model="remark"
            :disabled="!companyMetadata"
            :placeholder="companyMetadata ? '' : $t('crmFeedback.unavailable')"
            type="textarea"
          />
        </el-form-item>
        <el-form-item
          v-if="!currentID"
          :label="t('customer')"
        >
          <CRMVisibleSelect
            v-model="initialCustomer"
            kind="customer"
          />
          <small>{{ t('createGuide') }}</small>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button
          :disabled="saving"
          @click="dialogVisible = false"
        >
          {{ t('cancel') }}
        </el-button>
        <el-button
          class="company-save"
          type="primary"
          :loading="saving"
          @click="save"
        >
          {{ t('save') }}
        </el-button>
      </template>
    </el-dialog>
    <CompanyRelations
      ref="relations"
      @changed="fetchList"
    />
  </div>
</template>

<script setup>
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import { driver } from 'driver.js'
import { crmCompanyMessages } from '@/i18n/crmCompanyMessages'
import { companyApi } from '@/api/company'
import { crmApi } from '@/api/crm'
import CRMVisibleSelect from './CRMVisibleSelect.vue'
import CompanyRelations from './CompanyRelations.vue'
import { resourceTags } from './resourceFields'
import { isUserReportedError } from '@/utils/errorReporting'

const { t } = useI18n({ useScope: 'local', messages: crmCompanyMessages })
const route = useRoute()
const relations = ref(null)
const customerID = ref('')
const loading = ref(false)
const failed = ref(false)
const saving = ref(false)
const rows = ref([])
const total = ref(0)
const page = ref(1)
const pageSize = 20
const filters = reactive({ keyword: '', industry: '', tag: '' })
const industries = ref([])
const dictionaryFailed = ref(false)
const dialogVisible = ref(false)
const originalCompany = ref({})
const currentID = computed(() => originalCompany.value.id || 0)
const checkName = ref(false)
const initialCustomer = ref('')
const remark = ref('')
const companyMetadata = computed(() => readMetadata(originalCompany.value.metadata))
const form = reactive({ name: '', domain: '', region: '', industry: '', tags: [] })
const historicalIndustry = computed(() => industries.value.some(entry => entry.code === form.industry) ? '' : form.industry)
const availableTags = computed(() => resourceTags(rows.value.flatMap(company => resourceTags(company.tags))))
let listRequest = 0
let relationRequest = 0
let guide

function showGuide() {
  guide?.destroy()
  guide = driver({
    showProgress: true,
    steps: [
      { element: '.company-filters', popover: { title: t('search'), description: t('guideFilters') } },
      { element: '.company-rows', popover: { title: t('contacts'), description: t('guideRows') } },
      { element: '.company-reverse', popover: { title: t('companies'), description: t('guideReverse') } },
      { element: '.company-create', popover: { title: t('add'), description: t('guideCreate') } },
    ],
  })
  guide.drive()
}

async function loadIndustries() {
  try {
    const result = await crmApi.businessDictionary('crm_industry')
    industries.value = result.list || []
    dictionaryFailed.value = false
  } catch {
    dictionaryFailed.value = true
  }
}

function industryName(code) {
  const entry = industries.value.find(item => item.code === code)
  if (!entry) return code || '—'
  return entry.enabled ? entry.name : `${entry.name} (${t('retired')})`
}

function readMetadata(metadata) {
  try {
    const parsed = typeof metadata === 'string' ? JSON.parse(metadata || '{}') : metadata ?? {}
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return null
    if (parsed.remark != null && typeof parsed.remark !== 'string') return null
    return parsed
  } catch {
    return null
  }
}

async function fetchList() {
  const request = ++listRequest
  relationRequest++
  loading.value = true
  failed.value = false
  try {
    const result = await companyApi.listCompanies({ ...filters, page: page.value, page_size: pageSize })
    if (request !== listRequest) return
    rows.value = Array.isArray(result?.list) ? result.list : (Array.isArray(result) ? result : [])
    total.value = Number(result?.total ?? rows.value.length)
    const lastPage = Math.max(1, Math.ceil(total.value / pageSize))
    if (!rows.value.length && page.value > lastPage) {
      page.value = lastPage
      return fetchList()
    }
  } catch (error) {
    if (request !== listRequest) return
    failed.value = true
    rows.value = []
    total.value = 0
    if (!isUserReportedError(error)) ElMessage.error(error?.message || t('loadFailed'))
  } finally {
    if (request === listRequest) loading.value = false
  }
}

function reload() {
  page.value = 1
  fetchList()
}

function reset() {
  Object.assign(filters, { keyword: '', industry: '', tag: '' })
  reload()
}

function openEditor(row = {}) {
  if (saving.value) return
  relationRequest++
  checkName.value = false
  originalCompany.value = row
  initialCustomer.value = ''
  remark.value = companyMetadata.value?.remark || ''
  Object.assign(form, {
    name: row.name || '', region: row.region || '', industry: row.industry || '',
    domain: row.domain || '', tags: resourceTags(row.tags),
  })
  dialogVisible.value = true
}

async function save() {
  if (saving.value) return
  checkName.value = true
  if (!form.name.trim()) return ElMessage.warning(t('companyGuide'))
  saving.value = true
  try {
    const payload = {
      ...form, name: form.name.trim(), industry: form.industry || '', tags: JSON.stringify(resourceTags(form.tags)),
    }
    if (companyMetadata.value && remark.value !== (companyMetadata.value.remark || '')) {
      payload.metadata = JSON.stringify({ ...companyMetadata.value, remark: remark.value })
    }
    if (currentID.value) {
      for (const field of ['domain', 'industry', 'region']) {
        if (!payload[field] && !(field in originalCompany.value)) delete payload[field]
      }
      if (payload.tags === '[]' && !('tags' in originalCompany.value)) delete payload.tags
      await companyApi.updateCompany(currentID.value, payload)
    } else {
      await companyApi.createCompany({ ...payload, customer_id: initialCustomer.value || undefined })
    }
    dialogVisible.value = false
    ElMessage.success(t('saved'))
    if (currentID.value) fetchList()
    else reload()
  } catch (error) {
    if (!isUserReportedError(error)) ElMessage.error(error?.message || t('saveFailed'))
  } finally {
    saving.value = false
  }
}

async function remove(row) {
  relationRequest++
  try {
    await ElMessageBox.confirm(t('confirmRemove'), t('confirm'), { type: 'warning' })
    await companyApi.deleteCompany(row.id)
    ElMessage.success(t('removed'))
    fetchList()
  } catch (error) {
    if (!isUserReportedError(error)) ElMessage.error(error?.message || t('removeFailed'))
  }
}

function openCompanyLinks(row) {
  relationRequest++
  relations.value.open(row)
}

function openCustomerLinks() {
  relationRequest++
  relations.value.open({ id: customerID.value }, 'customer')
}

async function openRouteLinks() {
  const request = ++relationRequest
  customerID.value = String(route.query.customer_id || '').trim()
  const companyID = Number(route.query.company_id || route.query.id)
  if (Number.isSafeInteger(companyID) && companyID > 0) {
    try {
      const company = await companyApi.getCompany(companyID)
      if (request !== relationRequest) return
      if (Number(company?.id) !== companyID) throw new Error(t('loadFailed'))
      openCompanyLinks(company)
    } catch (error) {
      if (request === relationRequest && !isUserReportedError(error)) ElMessage.error(error?.message || t('loadFailed'))
    }
  } else if (customerID.value) openCustomerLinks()
}

watch(() => route.query, openRouteLinks)
onMounted(() => {
  loadIndustries()
  fetchList()
  openRouteLinks()
})

onUnmounted(() => {
  listRequest++
  relationRequest++
  guide?.destroy()
})
</script>

<style scoped>
.crm-companies-page { padding: 16px; }
.page-head, .company-reverse { display: flex; align-items: center; flex-wrap: wrap; margin-bottom: 16px; gap: 12px; }
.page-head { justify-content: space-between; }
.page-title { margin: 0; font-size: 18px; }
.page-sub, small { color: var(--el-text-color-secondary); font-size: 12px; }
.company-filters .el-select, .company-filters .el-input { width: 185px; }
.company-reverse .el-select { width: min(320px, 100%); }
.el-tag { margin: 2px 4px 2px 0; }
.pagination { margin-top: 12px; justify-content: flex-end; overflow-x: auto; }
</style>
