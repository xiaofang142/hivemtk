<template>
  <div class="page">
    <div class="page-head">
      <h2 class="page-title">
        {{ t('jobs') }}
      </h2>
      <div>
        <el-button @click="showGuide">
          {{ t('guide') }}
        </el-button>
        <el-button
          :loading="loading"
          @click="load"
        >
          {{ t('refresh') }}
        </el-button>
      </div>
    </div>
    <el-card
      shadow="never"
      class="block"
    >
      <template #header>
        {{ t('importWizard') }}
      </template>
      <el-steps
        :active="activeStep"
        finish-status="success"
        simple
        class="block"
      >
        <el-step :title="t('upload')" />
        <el-step :title="t('review')" />
        <el-step :title="t('results')" />
      </el-steps>
      <el-alert
        :title="t('csvGuide')"
        :description="t('mappingGuide')"
        type="info"
        :closable="false"
        show-icon
        class="block"
      />
      <el-form
        class="upload-form"
        :disabled="prechecking || executing"
        label-position="top"
        @submit.prevent
      >
        <el-form-item :label="t('strategy')">
          <el-select v-model="strategy">
            <el-option
              v-for="option in ['skip', 'update', 'error']"
              :key="option"
              :label="t(option)"
              :value="option"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="CSV">
          <el-upload
            ref="uploadRef"
            :auto-upload="false"
            :limit="1"
            accept=".csv,text/csv"
            :on-change="onFileChange"
            :on-remove="onFileRemove"
            :on-exceed="replaceFile"
          >
            <el-button
              type="primary"
              plain
            >
              {{ t('selectFile') }}
            </el-button>
          </el-upload>
        </el-form-item>
        <el-form-item
          class="mapping"
          :label="t('mapping')"
        >
          <el-input
            v-model="mapping"
            type="textarea"
            :rows="2"
            :placeholder="t('mappingHint')"
          />
        </el-form-item>
      </el-form>
      <div class="report-actions block">
        <el-button @click="downloadTemplate">
          {{ t('template') }}
        </el-button>
        <el-button
          type="primary"
          :loading="prechecking"
          :disabled="!selectedFile || executing"
          @click="doPrecheck"
        >
          {{ t('precheck') }}
        </el-button>
        <template v-if="report?.job_id">
          <el-button
            v-if="canExecute(report)"
            type="success"
            :loading="executing"
            @click="doExecute(report.job_id)"
          >
            {{ t('execute') }}
          </el-button>
          <el-button @click="viewErrors(report.job_id)">
            {{ t('viewErrors') }}
          </el-button>
          <el-button @click="downloadErrors(report.job_id)">
            {{ t('downloadErrors') }}
          </el-button>
        </template>
      </div>
      <template v-if="report">
        <el-alert
          :title="reportSummary"
          :type="alertType"
          show-icon
          :closable="false"
          class="block"
        />
        <el-descriptions
          :column="3"
          border
          size="small"
          class="block"
        >
          <el-descriptions-item :label="t('batch')">
            {{ report.job_id }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('status')">
            {{ t(report.status || 'prechecked') }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('strategy')">
            {{ t(report.dedup_strategy || strategy) }}
          </el-descriptions-item>
          <el-descriptions-item
            v-for="[key, label] in reportStats"
            :key="key"
            :label="t(label)"
          >
            {{ report[key] }}
          </el-descriptions-item>
          <el-descriptions-item :label="t(report.completed_at ? 'finished' : 'created')">
            {{ fmtTime(report.completed_at || report.generated_at) }}
          </el-descriptions-item>
        </el-descriptions>
        <el-collapse
          v-if="report.mapping"
          class="block"
        >
          <el-collapse-item :title="t('mapping')">
            <el-tag
              v-for="(field, header) in report.mapping"
              :key="header"
              class="mapped-column"
            >
              {{ header }} → {{ field }}
            </el-tag>
          </el-collapse-item>
        </el-collapse>
        <template v-if="report.errors?.length">
          <p>{{ t('preview', { count: Math.min(report.errors.length, 50) }) }}</p>
          <ImportErrors :rows="report.errors.slice(0, 50)" />
          <p v-if="report.errors.length > 50">
            {{ t('more', { count: report.errors.length }) }}
          </p>
        </template>
      </template>
    </el-card>
    <el-card
      shadow="never"
      class="job-history"
    >
      <template #header>
        <div class="page-head">
          <span>{{ t('history') }}</span><span>{{ t('count', { count: total }) }}</span>
        </div>
      </template>
      <el-table
        v-loading="loading"
        :data="rows"
        :empty-text="t('empty')"
      >
        <el-table-column
          prop="job_id"
          :label="t('batch')"
          min-width="185"
          show-overflow-tooltip
        />
        <el-table-column
          prop="file_name"
          :label="t('filename')"
          min-width="155"
          show-overflow-tooltip
        />
        <el-table-column
          :label="t('status')"
          min-width="110"
        >
          <template #default="{ row }">
            <el-tag :type="statusTag(row.status)">
              {{ statusText(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          v-for="[key, label] in executionStats"
          :key="key"
          :prop="key"
          :label="t(label)"
          min-width="76"
        />
        <el-table-column
          :label="t('strategy')"
          min-width="130"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ t(row.dedup_strategy) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('created')"
          min-width="170"
        >
          <template #default="{ row }">
            {{ fmtTime(row.created_at) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('actions')"
          width="245"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              @click="loadDetail(row.job_id)"
            >
              {{ t('detail') }}
            </el-button>
            <el-button
              link
              type="success"
              :disabled="!canExecute(row) || executing || prechecking"
              @click="doExecute(row.job_id)"
            >
              {{ t('execute') }}
            </el-button>
            <el-button
              link
              @click="viewErrors(row.job_id)"
            >
              {{ t('errors') }}
            </el-button>
            <el-button
              link
              @click="downloadErrors(row.job_id)"
            >
              {{ t('download') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
      <div class="pager">
        <el-pagination
          v-model:current-page="page"
          v-model:page-size="pageSize"
          :total="total"
          layout="total, prev, pager, next, sizes"
          :page-sizes="[20, 50, 100]"
          @current-change="load"
          @size-change="resetPage"
        />
      </div>
    </el-card>
    <el-dialog
      v-model="detailVisible"
      :title="t('record')"
      width="min(820px, 95vw)"
      destroy-on-close
    >
      <template v-if="detail">
        <el-descriptions
          :column="3"
          border
          size="small"
          class="block"
        >
          <el-descriptions-item :label="t('batch')">
            {{ detail.job_id }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('status')">
            {{ statusText(detail.status) }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('filename')">
            {{ detail.file_name }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('strategy')">
            {{ t(detail.dedup_strategy) }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('created')">
            {{ fmtTime(detail.created_at) }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('updated')">
            {{ fmtTime(detail.updated_at) }}
          </el-descriptions-item>
          <el-descriptions-item
            v-for="[key, label] in executionStats"
            :key="key"
            :label="t(label)"
          >
            {{ detail[key] }}
          </el-descriptions-item>
        </el-descriptions>
        <el-tabs>
          <el-tab-pane :label="t('precheckReport')">
            <pre class="report-json">{{ prettyJson(detail.precheck_report) }}</pre>
          </el-tab-pane>
          <el-tab-pane :label="t('errors')">
            <el-button
              class="block"
              @click="downloadErrors(detail.job_id)"
            >
              {{ t('downloadErrors') }}
            </el-button>
            <ImportErrors :rows="parseErrors(detail.error_report)" />
          </el-tab-pane>
          <el-tab-pane label="JSON">
            <pre class="report-json">{{ prettyJson(detail) }}</pre>
          </el-tab-pane>
        </el-tabs>
      </template>
    </el-dialog>
    <el-dialog
      v-model="errorsVisible"
      :title="t('errors')"
      width="min(820px, 95vw)"
      destroy-on-close
    >
      <div class="block report-actions">
        <el-button @click="downloadErrors(currentErrorJobId)">
          {{ t('downloadErrors') }}
        </el-button>
        <span>{{ currentErrorJobId }}</span>
      </div>
      <ImportErrors :rows="errorRows" />
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import { driver } from 'driver.js'
import { customerImportJobApi } from '@/api/customerImportJob'
import { crmCustomerFileMessages } from '@/i18n/crmCustomerFileMessages'
import { saveCustomerFile, validCustomerUpload } from '../crm/customerFiles'
import ImportErrors from './ImportErrors.vue'

const { t, locale, te } = useI18n({ useScope: 'local', messages: crmCustomerFileMessages, fallbackLocale: 'en' })
const loading = ref(false)
const prechecking = ref(false)
const executing = ref(false)
const rows = ref([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const uploadRef = ref()
const selectedFile = ref(null)
const strategy = ref('skip')
const mapping = ref('')
const report = ref(null)
const detailVisible = ref(false)
const detail = ref(null)
const errorsVisible = ref(false)
const errorRows = ref([])
const currentErrorJobId = ref('')
const executionStats = [['total_rows', 'total'], ['success_rows', 'success'], ['failed_rows', 'failed'], ['skipped_rows', 'skipped'], ['updated_rows', 'changed']]
const reportStats = computed(() => [...executionStats, ['valid_rows', 'valid'], ['invalid_rows', 'invalid'], ['duplicate_rows', 'duplicates'], ['denied_rows', 'denied']].filter(([key]) => report.value?.[key] != null))
const activeStep = computed(() => !report.value ? 0 : report.value.completed_at ? 3 : 1)
const alertType = computed(() => report.value?.status === 'failed' ? 'error' : report.value?.failed_rows || report.value?.invalid_rows ? 'warning' : 'success')
const reportSummary = computed(() => {
  const r = report.value
  return r.completed_at
    ? t('executionSummary', { total: r.total_rows, success: r.success_rows, updated: r.updated_rows, skipped: r.skipped_rows, failed: r.failed_rows, denied: r.denied_rows || 0 })
    : t('precheckSummary', { total: r.total_rows, valid: r.valid_rows, invalid: r.invalid_rows, dup: r.duplicate_rows, denied: r.denied_rows || 0 })
})
let guide
let listVersion = 0

function showGuide() {
  guide?.destroy()
  guide = driver({ showProgress: true, steps: [
    { element: '.upload-form', popover: { title: t('upload'), description: t('csvGuide') } },
    { element: '.mapping', popover: { title: t('mapping'), description: t('mappingGuide') } },
    { element: '.job-history', popover: { title: t('history'), description: t('downloadErrors') } },
  ] })
  guide.drive()
}

function canExecute(job) {
  return (!job.status || ['prechecked', 'failed'].includes(job.status)) && (!job.entity_type || job.entity_type === 'customer') && (!job.file_name || /\.csv$/i.test(job.file_name))
}

function statusText(status) {
  return status && te(status) ? t(status) : status || '—'
}

function statusTag(status) {
  return { prechecked: 'warning', running: 'warning', completed: 'success', failed: 'danger' }[status] || 'info'
}

function fmtTime(value) {
  if (!value) return '—'
  return new Date(value).toLocaleString(locale.value, { hour12: false })
}

function parseErrors(raw) {
  if (!raw) return []
  try {
    const entries = typeof raw === 'string' ? JSON.parse(raw) : raw
    return Array.isArray(entries) ? entries : []
  } catch {
    return [{ row: 0, message: raw }]
  }
}

function prettyJson(raw) {
  if (!raw) return '—'
  try { return JSON.stringify(typeof raw === 'string' ? JSON.parse(raw) : raw, null, 2) } catch { return raw }
}

watch([strategy, mapping, selectedFile], () => { report.value = null }, { flush: 'sync' })

function replaceFile(files) {
  if (executing.value || prechecking.value) return
  uploadRef.value.clearFiles()
  selectedFile.value = null
  uploadRef.value.handleStart(files[0])
}

function onFileChange(file) {
  selectedFile.value = null
  if (!validCustomerUpload(file.raw)) {
    uploadRef.value?.clearFiles()
    ElMessage.warning(t('csvOnly'))
    return
  }
  selectedFile.value = file.raw
}

function onFileRemove() {
  selectedFile.value = null
}

async function load() {
  const version = ++listVersion
  loading.value = true
  try {
    const response = await customerImportJobApi.list({ page: page.value, page_size: pageSize.value })
    if (version !== listVersion) return
    rows.value = response.list || []
    total.value = Number(response.total || 0)
  } catch {
    if (version !== listVersion) return
    rows.value = []
    total.value = 0
    ElMessage.error(t('detailFailed'))
  } finally {
    if (version === listVersion) loading.value = false
  }
}

function resetPage() {
  page.value = 1
  return load()
}

async function downloadTemplate() {
  try {
    saveCustomerFile(await customerImportJobApi.template('customer'), 'csv', 'customer_import_template')
  } catch {
    ElMessage.error(t('downloadFailed'))
  }
}

async function doPrecheck() {
  if (prechecking.value || executing.value || !validCustomerUpload(selectedFile.value)) return
  report.value = null
  let columns
  try {
    columns = JSON.parse(mapping.value.trim() || '{}')
    if (!columns || typeof columns !== 'object' || Array.isArray(columns) || Object.values(columns).some(value => typeof value !== 'string')) throw new TypeError()
  } catch {
    ElMessage.warning(t('invalidMapping'))
    return
  }
  prechecking.value = true
  try {
    const file = selectedFile.value
    const dedupStrategy = strategy.value
    const mappingInput = mapping.value
    const form = new FormData()
    form.append('file', file)
    form.append('entity_type', 'customer')
    form.append('dedup_strategy', dedupStrategy)
    form.append('mapping_json', JSON.stringify(columns))
    const preview = await customerImportJobApi.precheck(form)
    if (selectedFile.value !== file || dedupStrategy !== strategy.value || mappingInput !== mapping.value) return
    report.value = preview
    ElMessage.success(t('previewDone'))
    await resetPage()
  } catch (error) {
    ElMessage.error(error?.message || t('previewFailed'))
  } finally {
    prechecking.value = false
  }
}

async function doExecute(jobId) {
  if (!jobId || executing.value || prechecking.value) return
  executing.value = true
  try {
    report.value = await customerImportJobApi.execute(jobId)
    if (report.value.status === 'failed') ElMessage.error(t('importFailed'))
    else if (report.value.failed_rows) ElMessage.warning(t('partial'))
    else ElMessage.success(t('importDone'))
  } catch (error) {
    ElMessage.error(error?.message || t('importFailed'))
  } finally {
    executing.value = false
    await load()
  }
}

async function loadDetail(jobId) {
  try {
    detail.value = await customerImportJobApi.get(jobId)
    detailVisible.value = true
  } catch {
    ElMessage.error(t('detailFailed'))
  }
}

async function viewErrors(jobId) {
  try {
    const response = await customerImportJobApi.errors(jobId)
    currentErrorJobId.value = jobId
    errorRows.value = parseErrors(response.errors)
    errorsVisible.value = true
  } catch {
    ElMessage.error(t('errorsFailed'))
  }
}

async function downloadErrors(jobId) {
  try {
    saveCustomerFile(await customerImportJobApi.downloadErrors(jobId), 'csv', `customer_import_${jobId}_errors`)
  } catch {
    ElMessage.error(t('downloadFailed'))
  }
}

onMounted(load)
onUnmounted(() => guide?.destroy())
</script>

<style scoped>
.page { padding: 16px; }
.page-head, .report-actions { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
.page-head { justify-content: space-between; margin-bottom: 16px; }
.page-title { margin: 0; font-size: 20px; font-weight: 600; }
.block { margin-bottom: 16px; }
.mapped-column { margin: 4px; }
.report-actions .el-button { margin-left: 0; }
.report-json { background: var(--el-fill-color-light); padding: 12px; max-height: 360px; overflow: auto; font-size: 12px; }
.pager { margin-top: 12px; display: flex; justify-content: flex-end; overflow: auto; }
.upload-form { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(250px, 100%), 1fr)); column-gap: 16px; }
.mapping { grid-column: 1 / -1; }
</style>
