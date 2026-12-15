<template>
  <div class="crm-page">
    <div class="page-head">
      <div>
        <h2 class="page-title">
          {{ t('title') }}
        </h2>
        <span class="page-sub">{{ t('subtitle') }}</span>
      </div>
      <el-button @click="showGuide">
        {{ t('guide') }}
      </el-button>
    </div>
    <el-row :gutter="16">
      <el-col
        :xs="24"
        :md="9"
      >
        <el-card
          shadow="never"
          class="import-guide"
        >
          <template #header>
            {{ t('importTitle') }}
          </template>
          <el-alert
            :title="t('csvGuide')"
            type="info"
            :closable="false"
            show-icon
          />
          <p class="page-sub">
            {{ t('mappingGuide') }}
          </p>
          <el-button
            type="primary"
            @click="router.push('/customerImportJob/list')"
          >
            {{ t('wizard') }}
          </el-button>
        </el-card>
      </el-col>
      <el-col
        :xs="24"
        :md="15"
      >
        <el-card shadow="never">
          <template #header>
            {{ t('exportTitle') }}
          </template>
          <el-form
            class="export-filters"
            label-position="top"
            :disabled="exporting"
            @submit.prevent
          >
            <el-form-item :label="t('keyword')">
              <el-input
                v-model="filters.keyword"
                clearable
              />
            </el-form-item>
            <el-form-item :label="t('source_account_id')">
              <ChannelAccountSelect
                v-model="filters.source_account_id"
                :placeholder="t('source_account_id')"
              />
            </el-form-item>
            <el-form-item
              v-for="field in classificationFields"
              :key="field"
              :label="t(field)"
            >
              <CRMClassificationSelect
                v-model="filters[field]"
                :field="field"
                :options="dictionaries[field]"
                searchable-history
              />
            </el-form-item>
            <el-form-item :label="t('owner_user_id')">
              <EntitySelect
                v-model="filters.owner_user_id"
                entity="user"
                :placeholder="t('owner_user_id')"
              />
            </el-form-item>
            <el-form-item :label="t('company_id')">
              <CRMVisibleSelect
                v-model="filters.company_id"
                kind="company"
              />
            </el-form-item>
            <el-form-item :label="t('tags')">
              <el-input
                v-model="filters.tag"
                clearable
              />
            </el-form-item>
            <el-form-item
              class="export-columns"
              :label="t('fields')"
            >
              <el-select
                v-model="filters.fields"
                multiple
                clearable
                :placeholder="t('allFields')"
              >
                <el-option
                  v-for="field in customerExportFields"
                  :key="field"
                  :label="t(field)"
                  :value="field"
                />
              </el-select>
              <span class="page-sub">{{ t('columnsGuide') }}</span>
            </el-form-item>
          </el-form>
          <el-alert
            v-if="!supportedFilters"
            type="warning"
            :title="t('exportFailed')"
            :closable="false"
          />
          <div class="export-actions">
            <el-button
              type="primary"
              :loading="exporting"
              :disabled="!supportedFilters"
              @click="doExport('csv')"
            >
              {{ t('exportCSV') }}
            </el-button>
            <el-button
              :disabled="exporting || !supportedFilters"
              @click="doExport('json')"
            >
              {{ t('exportJSON') }}
            </el-button>
            <el-button
              :disabled="exporting"
              @click="reset"
            >
              {{ t('clear') }}
            </el-button>
          </div>
          <div
            v-if="result"
            class="result"
            role="status"
          >
            <el-tag>{{ t('count', { count: result.total }) }}</el-tag>
            <el-tag
              v-if="result.sensitive_masked"
              type="warning"
            >
              {{ t('masked') }}
            </el-tag>
            <span v-if="result.job_id">{{ t('batch') }} {{ result.job_id }}</span>
          </div>
        </el-card>
      </el-col>
    </el-row>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import { driver } from 'driver.js'
import { crmApi } from '@/api/crm'
import { crmCustomerFileMessages } from '@/i18n/crmCustomerFileMessages'
import ChannelAccountSelect from '@/components/ChannelAccountSelect.vue'
import EntitySelect from '@/components/EntitySelect.vue'
import { isUserReportedError } from '@/utils/errorReporting'
import CRMClassificationSelect from './CRMClassificationSelect.vue'
import CRMVisibleSelect from './CRMVisibleSelect.vue'
import { classificationFields, emptyCustomerFilters, useCRMClassifications } from './resourceFields'
import { customerExportFields, customerExportParams, saveCustomerFile } from './customerFiles'

const { t } = useI18n({ useScope: 'local', messages: crmCustomerFileMessages, fallbackLocale: 'en' })
const router = useRouter()
const { dictionaries } = useCRMClassifications(t)
const exporting = ref(false)
const result = ref(null)
const filters = reactive({ ...emptyCustomerFilters(), keyword: '', fields: [] })
const supportedFilters = computed(() => {
  try {
    customerExportParams(filters, 'csv')
    return true
  } catch {
    return false
  }
})
let guide
let exportVersion = 0

watch(filters, () => {
  exportVersion++
  result.value = null
}, { flush: 'sync' })

function showGuide() {
  guide?.destroy()
  guide = driver({ showProgress: true, steps: [
    { element: '.import-guide', popover: { title: t('importTitle'), description: t('csvGuide') } },
    { element: '.export-filters', popover: { title: t('exportTitle'), description: t('subtitle') } },
    { element: '.export-columns', popover: { title: t('fields'), description: t('columnsGuide') } },
  ] })
  guide.drive()
}

onBeforeUnmount(() => {
  exportVersion++
  guide?.destroy()
})

function reset() {
  Object.assign(filters, emptyCustomerFilters(), { keyword: '', fields: [] })
}

async function doExport(format) {
  if (exporting.value || !supportedFilters.value) return
  const version = exportVersion
  exporting.value = true
  result.value = null
  try {
    let batch = null
    const response = await crmApi.exportRows(customerExportParams(filters, format), metadata => { batch = metadata })
    if (version !== exportVersion) return
    if (format === 'json') {
      batch = { job_id: response.job_id, sensitive_masked: response.sensitive_masked, total: response.total }
    }
    saveCustomerFile(response, format, batch?.job_id ? `customers-${batch.job_id}` : 'crm-customers')
    result.value = batch
    ElMessage.success(t('downloaded'))
  } catch (error) {
    if (version === exportVersion && !isUserReportedError(error)) ElMessage.error(t('exportFailed'))
  } finally {
    exporting.value = false
  }
}
</script>

<style scoped>
.crm-page { padding: 16px; }
.page-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-bottom: 16px; }
.page-title { font-size: 20px; margin: 0 0 4px; }
.page-sub { font-size: 13px; line-height: 1.6; color: var(--el-text-color-secondary); }
.import-guide { margin-bottom: 16px; }
.export-filters { display: grid; gap: 0 16px; grid-template-columns: repeat(auto-fit, minmax(min(200px, 100%), 1fr)); }
.export-columns { grid-column: 1 / -1; }
.export-actions, .result { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; }
.export-actions .el-button { margin-left: 0; }
.result { margin-top: 12px; }
</style>
