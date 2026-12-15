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
      <p>{{ t('csvGuide') }}</p>
      <p class="muted">
        {{ t('mappingGuide') }}
      </p>
      <el-form
        class="upload-form"
        label-position="top"
        @submit.prevent
      >
        <el-form-item :label="t('strategy')">
          <el-select
            v-model="uploadForm.dedup_strategy"
            :disabled="uploadLocked"
          >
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
            :disabled="uploadLocked"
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
            <template #tip>
              <div class="el-upload__tip">
                {{ i18n.t('importAudit.fileTip') }}
              </div>
            </template>
          </el-upload>
        </el-form-item>
        <el-form-item
          class="mapping"
          :label="t('mapping')"
        >
          <el-input
            v-model="uploadForm.mapping_json"
            :disabled="uploadLocked"
            type="textarea"
            :rows="2"
            :placeholder="t('mappingHint')"
          />
          <span class="muted">{{ i18n.t('importAudit.mappingTip', { example: mappingExample }) }}</span>
        </el-form-item>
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
          <el-button
            v-if="canExecuteCurrent"
            type="success"
            :disabled="executing || loading || prechecking || !jobVersion(precheckReport.updated_at)"
            @click="doExecute(currentJobId)"
          >
            {{ t('execute') }}
          </el-button>
          <template v-if="currentJobId">
            <el-button @click="viewErrors(currentJobId)">
              {{ t('viewErrors') }}
            </el-button>
            <el-button @click="downloadErrors(currentJobId)">
              {{ t('downloadErrors') }}
            </el-button>
          </template>
        </div>
      </el-form>
      <template v-if="precheckReport">
        <el-alert
          :title="summarize(precheckReport)"
          :type="reportType(precheckReport)"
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
            {{ precheckReport.job_id }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('status')">
            {{ statusText(precheckReport.status) }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('strategy')">
            {{ t(precheckReport.dedup_strategy) }}
          </el-descriptions-item>
          <el-descriptions-item
            v-for="[key, label] in reportStats"
            :key="key"
            :label="t(label)"
          >
            {{ precheckReport[key] }}
          </el-descriptions-item>
          <el-descriptions-item :label="precheckReport.status === 'prechecked' ? i18n.t('importAudit.precheckTime') : i18n.t('importAudit.completionTime')">
            {{ fmtTime(precheckReport.completed_at || precheckReport.generated_at) }}
          </el-descriptions-item>
        </el-descriptions>
        <el-collapse
          v-if="Object.keys(reportMapping).length"
          class="block"
        >
          <el-collapse-item :title="t('mapping')">
            <el-tag
              v-for="(field, header) in reportMapping"
              :key="header"
              class="mapped-column"
            >
              {{ header }} → {{ field }}
            </el-tag>
          </el-collapse-item>
        </el-collapse>
        <template v-if="reportErrors.length">
          <p>{{ t('preview', { count: Math.min(reportErrors.length, 50) }) }}</p>
          <ImportErrors :rows="reportErrors.slice(0, 50)" />
          <p v-if="reportErrors.length > 50">
            {{ t('more', { count: reportErrors.length }) }}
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
          prop="total_rows"
          :label="t('total')"
          min-width="85"
        />
        <el-table-column
          :label="i18n.t('importAudit.rowDetails')"
          min-width="270"
        >
          <template #default="{ row }">
            {{ rowSummary(row) }}
          </template>
        </el-table-column>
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
              :disabled="loading || executing || prechecking || !canExecuteHistory(row)"
              @click="executeHistory(row)"
            >
              {{ actionLabel(row) }}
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
          <el-descriptions-item :label="t('total')">
            {{ detail.total_rows }}
          </el-descriptions-item>
          <el-descriptions-item :label="i18n.t('importAudit.rowDetails')">
            {{ rowSummary(detail, verifiedPrecheck(detail)) }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('updated')">
            {{ fmtTime(detail.updated_at) }}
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
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import { isUserReportedError } from '@/utils/errorReporting'
import { driver } from 'driver.js'
import { customerImportJobApi } from '@/api/customerImportJob'
import { crmCustomerFileMessages } from '@/i18n/crmCustomerFileMessages'
import { saveCustomerFile, validCustomerUpload } from '../crm/customerFiles'
import ImportErrors from './ImportErrors.vue'

const i18n = useI18n({ useScope: 'global' })
const { t, locale } = useI18n({ useScope: 'local', messages: crmCustomerFileMessages, fallbackLocale: 'en', missingWarn: false, fallbackWarn: false })

const loading = ref(false)
const prechecking = ref(false)
const executing = ref(false)
const rows = ref([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const uploadRef = ref()
const selectedFile = ref(null)
const precheckReport = ref(null)
const detailVisible = ref(false)
const detail = ref(null)
const errorsVisible = ref(false)
const errorRows = ref([])
const currentErrorJobId = ref('')
const executionStats = [['total_rows', 'total'], ['success_rows', 'success'], ['failed_rows', 'failed'], ['skipped_rows', 'skipped'], ['updated_rows', 'changed']]
const reportStats = computed(() => [...executionStats, ['valid_rows', 'valid'], ['invalid_rows', 'invalid'], ['duplicate_rows', 'duplicates'], ['denied_rows', 'denied']].filter(([key]) => precheckReport.value?.[key] != null))
let guide
const mappingExample = computed(() => JSON.stringify(locale.value === 'en' ? { client: 'name', mobile: 'phone' } : { 客户名: 'name', 手机号: 'phone' }))
const identityFields = new Set(['phone', 'email', 'wechat_open_id', 'douyin_open_id', 'xiaohongshu_id', 'whatsapp_phone', 'telegram_chat_id'])
const templateFields = new Set([...identityFields, 'name', 'tags', 'profile_tags', 'source_channel', 'source_account_id', 'company_id', 'owner_user_id', 'industry', 'business_type', 'requirement_category'])
const templateAliases = new Map(Object.entries({
  姓名: 'name', 客户名: 'name', 客户名称: 'name', 手机号: 'phone', 电话: 'phone', 邮箱: 'email',
  微信openid: 'wechat_open_id', 抖音openid: 'douyin_open_id', 小红书id: 'xiaohongshu_id', whatsapp: 'whatsapp_phone', telegram_chatid: 'telegram_chat_id',
  标签: 'tags', '标签(逗号分隔)': 'tags', 画像标签: 'profile_tags', '画像标签(逗号分隔)': 'profile_tags',
  来源渠道: 'source_channel', 来源账号: 'source_account_id', 来源账号id: 'source_account_id', 负责人: 'owner_user_id', 负责人id: 'owner_user_id',
  公司: 'company_id', 公司id: 'company_id', company: 'company_id', 行业: 'industry', 业务类型: 'business_type', 需求分类: 'requirement_category',
}))
const submittedJobs = new Map()
const conflictingJobs = new Set()
let formVersion = 0
let listRequest = 0
let detailRequest = 0
let errorsRequest = 0
let disposed = false

const uploadForm = reactive({
  entity_type: 'customer',
  dedup_strategy: 'skip',
  mapping_json: '{}',
})

function invalidatePrecheck() {
  formVersion++
  prechecking.value = false
  precheckReport.value = null
}

watch([selectedFile, uploadForm], invalidatePrecheck, { flush: 'sync' })

const currentJobId = computed(() => precheckReport.value?.job_id || '')
const uploadLocked = computed(() => prechecking.value || precheckReport.value?.status === 'running')
const reportMapping = computed(() => precheckReport.value?.resolved_mapping ?? precheckReport.value?.mapping ?? {})
const canExecuteCurrent = computed(() => precheckReport.value?.status === 'prechecked' && precheckReport.value.valid_rows > 0)
const reportErrors = computed(() => parseErrors(precheckReport.value?.errors))
const activeStep = computed(() => {
  if (!precheckReport.value) return 0
  if (precheckReport.value.status === 'prechecked') return 1
  return precheckReport.value.status === 'completed' && !precheckReport.value.failed_rows ? 3 : 2
})

function rowSummary(job, report = job.checkedReport) {
  if (job.status === 'prechecked') {
    if (report?.valid_rows == null) return i18n.t('importAudit.unverified')
    const counts = i18n.t('importAudit.checkedCounts', { valid: report.valid_rows, invalid: report.invalid_rows, duplicates: report.duplicate_rows })
    return report.denied_rows ? `${counts} · ${t('denied')} ${report.denied_rows}` : counts
  }
  if (job.status === 'uncertain') return i18n.t('importAudit.checkOutcome')
  if (!['completed', 'failed'].includes(job.status)) return i18n.t('importAudit.waiting')
  if (!matchesOutcome(job, job)) return i18n.t('importAudit.checkOutcome')
  const counts = i18n.t('importAudit.resultCounts', {
    inserted: job.total_rows - job.failed_rows - job.skipped_rows - job.updated_rows,
    updated: job.updated_rows, skipped: job.skipped_rows, failed: job.failed_rows,
  })
  return job.denied_rows ? `${counts} · ${t('denied')} ${job.denied_rows}` : counts
}

function summarize(report) {
  return i18n.t('importAudit.summary', {
    id: report.job_id, status: statusText(report.status), total: report.total_rows, counts: rowSummary(report, report),
  })
}

function reportType(report) {
  if (!report || report.status === 'running') return 'info'
  if (report.status === 'failed') return 'error'
  if (report.status === 'uncertain' || report.failed_rows || report.invalid_rows || report.valid_rows === 0) return 'warning'
  return 'success'
}

function showGuide() {
  guide?.destroy()
  guide = driver({ showProgress: true, steps: [
    { element: '.upload-form', popover: { title: t('upload'), description: t('csvGuide') } },
    { element: '.mapping', popover: { title: t('mapping'), description: t('mappingGuide') } },
    { element: '.job-history', popover: { title: t('history'), description: t('downloadErrors') } },
  ] })
  guide.drive()
}

function statusText(status) {
  const map = {
    pending: i18n.t('importAudit.pending'),
    prechecked: i18n.t('importAudit.checked'),
    running: i18n.t('importAudit.running'),
    uncertain: i18n.t('importAudit.uncertain'),
    completed: i18n.t('importAudit.completed'),
    failed: i18n.t('importAudit.failed'),
  }
  return Object.hasOwn(map, status) ? map[status] : status || '-'
}

function statusTag(status) {
  const map = { pending: 'info', prechecked: 'warning', running: 'warning', uncertain: 'warning', completed: 'success', failed: 'danger' }
  return Object.hasOwn(map, status) ? map[status] : 'info'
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

function replaceFile(files) {
  if (uploadLocked.value) return
  uploadRef.value.clearFiles()
  selectedFile.value = null
  uploadRef.value.handleStart(files[0])
}

function onFileChange(file) {
  selectedFile.value = null
  if (!validCustomerUpload(file.raw)) {
    uploadRef.value?.clearFiles?.()
    ElMessage.warning(i18n.t('importAudit.fileTip'))
    return
  }
  selectedFile.value = file.raw
}

function onFileRemove() {
  selectedFile.value = null
}

function jobVersion(timestamp) {
  if (typeof timestamp !== 'string') return null
  const parts = timestamp.match(/^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2})(?:\.(\d{1,9}))?(Z|[+-]\d{2}:\d{2})$/)
  if (!parts) return null
  const milliseconds = Date.parse(parts[1] + parts[3])
  if (!(milliseconds > 0)) return null
  return BigInt(milliseconds) * 1000000n + BigInt((parts[2] || '').padEnd(9, '0'))
}

function reconcileJob(job) {
  const submitted = submittedJobs.get(job.job_id)
  if (!submitted) return job
  if (submitted.status !== 'completed' && submitted.status !== 'running' && matchesOutcome(job, submitted) &&
      (job.status === 'completed' || jobVersion(job.updated_at) > jobVersion(submitted.updated_at))) {
    if (job.status === 'failed') submittedJobs.delete(job.job_id)
    else submittedJobs.set(job.job_id, job)
    return job
  }
  return { ...job, ...submitted }
}

function reconcileHistory(records) {
  const seen = new Set()
  for (const { job_id: jobId } of records) {
    if (seen.has(jobId)) conflictingJobs.add(jobId)
    seen.add(jobId)
  }
  rows.value = records.map(record => {
    const job = reconcileJob(record)
    return { ...job, checkedReport: conflictingJobs.has(job.job_id) ? null : verifiedPrecheck(job) }
  })
  const report = precheckReport.value
  if (!report || !['prechecked', 'running', 'uncertain'].includes(report.status)) return
  const current = rows.value.find(row => row.job_id === report.job_id)
  if (!current) return
  if (report.status === 'prechecked' && current.status === 'prechecked') {
    if (!samePrecheck(current.checkedReport, report) ||
        (Object.hasOwn(report, 'updated_at') && jobVersion(report.updated_at) !== jobVersion(current.updated_at))) {
      conflictingJobs.add(report.job_id)
      current.checkedReport = null
      invalidatePrecheck()
      ElMessage.warning(i18n.t('importAudit.changed'))
    } else {
      report.updated_at = current.updated_at
    }
    return
  }
  if (current.status === 'running' || current.status === 'uncertain' || matchesOutcome(current, report)) {
    precheckReport.value = { ...current, errors: parseErrors(current.errors ?? current.error_report) }
  } else if (report.status === 'prechecked') {
    invalidatePrecheck()
    ElMessage.warning(i18n.t('importAudit.changed'))
  }
}

async function load() {
  const request = ++listRequest
  loading.value = true
  try {
    const res = await customerImportJobApi.list({ page: page.value, page_size: pageSize.value })
    if (request !== listRequest) return
    if (!Array.isArray(res?.list) || !Number.isSafeInteger(res.total) || res.total < res.list.length) throw new Error()
    reconcileHistory(res.list)
    total.value = res.total
  } catch (error) {
    if (request !== listRequest) return
    rows.value = []
    total.value = 0
    if (!isUserReportedError(error)) ElMessage.error(i18n.t('importAudit.listFailed'))
  } finally {
    if (request === listRequest) loading.value = false
  }
}

function resetPage() {
  page.value = 1
  return load()
}

async function downloadTemplate() {
  try {
    saveCustomerFile(await customerImportJobApi.template('customer'), 'csv', 'customer_import_template')
  } catch (error) {
    if (!isUserReportedError(error)) ElMessage.error(t('downloadFailed'))
  }
}

function normalizeHeader(header) {
  return header.trim().toLowerCase().replaceAll(' ', '_')
}

function csvHeaders(contents) {
  if (contents.includes('\0') || contents.includes('\uFFFD') || contents.startsWith('PK\x03\x04')) throw new Error(i18n.t('importAudit.fileTip'))
  const text = contents.replace(/^\uFEFF?(?:\r?\n)*/, '')
  const column = /(?:[^\S\r\n]*"((?:[^"]|"")*)"|([^",\r\n]*))(,|\r?\n|$)/y
  const headers = new Set()
  while (true) {
    const match = column.exec(text)
    if (!match) throw new Error(i18n.t('importAudit.badHeader'))
    const header = normalizeHeader(match[1]?.replaceAll('""', '"').replaceAll('\r\n', '\n') ?? match[2])
    if (!header || headers.has(header)) throw new Error(i18n.t('importAudit.badHeader'))
    headers.add(header)
    if (match[3] !== ',') return headers
  }
}

function parseMapping(text) {
  const parsed = JSON.parse(text)
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) throw new Error(i18n.t('importAudit.badMapping'))
  const mapping = new Map()
  const targets = new Set()
  for (const [key, value] of Object.entries(parsed)) {
    const source = normalizeHeader(key)
    const target = typeof value === 'string' && value.trim().toLowerCase()
    if (!source || !target) throw new Error(i18n.t('importAudit.badMapping'))
    if (!templateFields.has(target)) throw new Error(i18n.t('importAudit.badTarget', { field: target }))
    if (mapping.has(source) || targets.has(target)) throw new Error(i18n.t('importAudit.duplicateMapping'))
    if (templateFields.has(source) && source !== target) throw new Error(i18n.t('importAudit.fixedColumn', { field: source }))
    mapping.set(source, target)
    targets.add(target)
  }
  const stringTokens = text.match(/"(?:\\.|[^"\\])*"/g) || []
  if (stringTokens.length !== mapping.size * 2) throw new Error(i18n.t('importAudit.duplicateMapping'))
  return Object.fromEntries(mapping)
}

function resolveColumns(headers, mapping) {
  for (const source of Object.keys(mapping)) {
    if (!headers.has(source)) throw new Error(i18n.t('importAudit.badSource', { field: source }))
  }
  const targets = new Set()
  const columns = new Map()
  for (const header of headers) {
    const target = Object.hasOwn(mapping, header) ? mapping[header] : templateAliases.get(header) || header
    if (!templateFields.has(target)) throw new Error(i18n.t('importAudit.unmapped', { column: targets.size + 1, field: header }))
    if (targets.has(target)) throw new Error(i18n.t('importAudit.duplicateMapping'))
    targets.add(target)
    columns.set(header, target)
  }
  if (![...targets].some(field => identityFields.has(field))) throw new Error(i18n.t('importAudit.missingIdentity'))
  return Object.fromEntries(columns)
}

function sameMapping(actual, expected) {
  return actual && typeof actual === 'object' && !Array.isArray(actual) &&
    Object.keys(actual).length === Object.keys(expected).length &&
    Object.entries(expected).every(([key, value]) => Object.hasOwn(actual, key) && actual[key] === value)
}

function validCounts(...counts) {
  return counts.every(count => Number.isSafeInteger(count) && count >= 0)
}

function matchesPrecheck(report, expected, mapping, columns) {
  return typeof report?.job_id === 'string' && report.job_id.trim() && report.job_id === report.job_id.trim() &&
    (!Object.hasOwn(report, 'status') || report.status === 'prechecked') &&
    report.entity_type === 'customer' && report.entity_type === expected.entity_type &&
    typeof report.file_name === 'string' && /\.csv$/i.test(report.file_name) && report.file_name === expected.file_name &&
    ['skip', 'update', 'error'].includes(report.dedup_strategy) && report.dedup_strategy === expected.dedup_strategy &&
    sameMapping(report.mapping, mapping) && (!Object.hasOwn(report, 'resolved_mapping') || sameMapping(report.resolved_mapping, columns)) &&
    validCounts(report.total_rows, report.valid_rows, report.invalid_rows, report.duplicate_rows) &&
    (!Object.hasOwn(report, 'denied_rows') || (validCounts(report.denied_rows) && report.denied_rows <= report.invalid_rows)) &&
    report.total_rows <= 10000 && report.total_rows === report.valid_rows + report.invalid_rows && report.duplicate_rows <= report.total_rows
}

function verifiedPrecheck(job) {
  if (!['prechecked', 'failed'].includes(job.status) || !jobVersion(job.updated_at)) return null
  try {
    const report = JSON.parse(job.precheck_report)
    const mapping = parseMapping(job.mapping_json)
    const columns = report.resolved_mapping && resolveColumns(new Set(Object.keys(report.resolved_mapping)), mapping)
    if (!matchesPrecheck(report, job, mapping, columns) || report.job_id !== job.job_id || report.total_rows !== job.total_rows) return null
    if (job.status === 'failed' && !matchesOutcome(job, job)) return null
    if (job.status === 'prechecked' && (job.failed_rows !== report.invalid_rows || job.success_rows !== 0 || job.updated_rows !== 0 || job.skipped_rows !== 0)) return null
    return report
  } catch {
    return null
  }
}

async function doPrecheck() {
  if (disposed || prechecking.value || executing.value) return
  invalidatePrecheck()
  const version = formVersion
  const file = selectedFile.value
  if (!validCustomerUpload(file)) {
    ElMessage.warning(i18n.t('importAudit.fileTip'))
    return
  }
  prechecking.value = true
  let mapping
  let columns
  try {
    mapping = parseMapping(uploadForm.mapping_json.trim() || '{}')
    const contents = await file.text()
    if (version !== formVersion) return
    columns = resolveColumns(csvHeaders(contents), mapping)
  } catch (error) {
    if (version !== formVersion) return
    prechecking.value = false
    ElMessage.warning(error instanceof SyntaxError ? i18n.t('importAudit.badMapping') : error.message)
    return
  }
  try {
    const form = new FormData()
    form.append('file', file)
    form.append('entity_type', 'customer')
    form.append('dedup_strategy', uploadForm.dedup_strategy)
    form.append('mapping_json', JSON.stringify(mapping))
    const report = await customerImportJobApi.precheck(form)
    if (version !== formVersion) return
    if (!matchesPrecheck(report, { ...uploadForm, file_name: file.name }, mapping, columns) || submittedJobs.has(report.job_id) || conflictingJobs.has(report.job_id)) {
      ElMessage.error(i18n.t('importAudit.badReport'))
      return
    }
    precheckReport.value = { ...report, status: 'prechecked' }
    if (report.valid_rows) ElMessage.success(i18n.t('importAudit.prechecked'))
    else ElMessage.warning(i18n.t('importAudit.noValidRows'))
    await resetPage()
  } catch (error) {
    if (version === formVersion && !isUserReportedError(error)) ElMessage.error(i18n.t('importAudit.precheckFailed'))
  } finally {
    if (version === formVersion) prechecking.value = false
  }
}

function actionLabel(job) {
  return job.status === 'failed' ? i18n.t('importAudit.retry') : i18n.t('importAudit.execute')
}

function canExecuteHistory(row) {
  return ['prechecked', 'failed'].includes(row.status) && row.checkedReport?.valid_rows > 0 && !submittedJobs.has(row.job_id)
}

function executeHistory(row) {
  if (!rows.value.includes(row) || !canExecuteHistory(row)) return
  return executeJob(row.checkedReport, row)
}

function doExecute(jobId) {
  if (!canExecuteCurrent.value || jobId !== currentJobId.value || !jobVersion(precheckReport.value.updated_at)) return
  return executeJob(precheckReport.value)
}

function matchesOutcome(result, job) {
  if (!result || result.job_id !== job.job_id || result.dedup_strategy !== job.dedup_strategy || result.total_rows !== job.total_rows) return false
  const { total_rows: total, success_rows: success, failed_rows: failed, updated_rows: updated, skipped_rows: skipped } = result
  if (!validCounts(total, success, failed, updated, skipped)) return false
  if (Object.hasOwn(result, 'denied_rows') && (!validCounts(result.denied_rows) || result.denied_rows > failed)) return false
  const legacyCounts = !Object.hasOwn(result, 'denied_rows') && total === success + failed && updated + skipped <= success
  return (legacyCounts || (total === success + failed + skipped && updated <= success)) &&
    (!updated || job.dedup_strategy === 'update') && (!skipped || job.dedup_strategy === 'skip') &&
    result.status === (failed && !success && !skipped ? 'failed' : 'completed')
}

function samePrecheck(report, selected) {
  return report && report.job_id === selected.job_id &&
    report.file_name === selected.file_name && report.dedup_strategy === selected.dedup_strategy &&
    report.total_rows === selected.total_rows && report.valid_rows === selected.valid_rows &&
    report.invalid_rows === selected.invalid_rows && (report.denied_rows ?? 0) === (selected.denied_rows ?? 0) &&
    report.duplicate_rows === selected.duplicate_rows && report.generated_at === selected.generated_at &&
    sameMapping(report.mapping, selected.mapping) && sameMapping(report.resolved_mapping ?? {}, selected.resolved_mapping ?? {})
}

function matchesSelection(latest, selected, historyRow) {
  return latest?.status === (historyRow?.status || 'prechecked') &&
    jobVersion((historyRow || selected).updated_at) === jobVersion(latest.updated_at) && samePrecheck(verifiedPrecheck(latest), selected)
}

function confirmExecution(selected, historyRow) {
  const job = historyRow || selected
  const action = actionLabel(job)
  const message = i18n.t('importAudit.confirm', {
    action, id: job.job_id, file: job.file_name, total: job.total_rows, strategy: job.dedup_strategy,
    impact: job.dedup_strategy === 'update' ? i18n.t('importAudit.overwrite') : '',
  })
  let title = i18n.t('importAudit.currentTitle')
  if (historyRow) title = job.status === 'failed' ? i18n.t('importAudit.retryTitle') : i18n.t('importAudit.confirmTitle')
  return ElMessageBox.confirm(message, title, {
    type: 'warning', confirmButtonText: action, cancelButtonText: i18n.t('importAudit.cancel'),
  })
}

async function executeJob(selected, historyRow) {
  const jobId = selected.job_id
  if (disposed || loading.value || prechecking.value || executing.value || submittedJobs.has(jobId) || conflictingJobs.has(jobId)) return
  const version = formVersion
  const listVersion = listRequest
  const selectionChanged = () => disposed || version !== formVersion || listVersion !== listRequest
  executing.value = true
  try {
    const decision = await confirmExecution(selected, historyRow)
    if (decision !== 'confirm' || selectionChanged()) return
    const latest = await customerImportJobApi.get(jobId)
    if (selectionChanged()) return
    if (!latest || !matchesSelection(latest, selected, historyRow)) {
      ElMessage.warning(i18n.t('importAudit.changed'))
      if (currentJobId.value === jobId) invalidatePrecheck()
      await load()
      return
    }
    await submitExecution(latest, version)
  } catch (error) {
    if (!selectionChanged() && !isUserReportedError(error)) ElMessage.error(i18n.t('importAudit.detailFailed'))
  } finally {
    executing.value = false
  }
}

async function submitExecution(job, version) {
  const jobId = job.job_id
  const running = { job_id: jobId, status: 'running', dedup_strategy: job.dedup_strategy, total_rows: job.total_rows, updated_at: job.updated_at }
  submittedJobs.set(jobId, running)
  if (currentJobId.value === jobId) precheckReport.value = running
  const listed = rows.value.find(row => row.job_id === jobId)
  if (listed) listed.status = 'running'
  let result
  try {
    const response = await customerImportJobApi.execute(jobId, {
      action: job.status === 'failed' ? 'retry' : 'execute',
      expected_updated_at: job.updated_at,
    })
    if (matchesOutcome(response, job)) result = { ...response, updated_at: job.updated_at }
  } catch {
    result = null
  }
  if (disposed) return
  const outcome = result || { ...running, status: 'uncertain' }
  submittedJobs.set(jobId, outcome)
  if (version === formVersion && currentJobId.value === jobId) precheckReport.value = outcome
  ElMessage[reportType(outcome)](summarize(outcome))
  await load()
}

async function loadDetail(jobId) {
  const request = ++detailRequest
  detailVisible.value = false
  detail.value = null
  try {
    const job = await customerImportJobApi.get(jobId)
    if (request !== detailRequest) return
    if (job?.job_id !== jobId) throw new Error()
    detail.value = job
    detailVisible.value = true
  } catch (error) {
    if (request === detailRequest && !isUserReportedError(error)) ElMessage.error(i18n.t('importAudit.detailFailed'))
  }
}

async function viewErrors(jobId) {
  const request = ++errorsRequest
  errorsVisible.value = false
  currentErrorJobId.value = ''
  errorRows.value = []
  try {
    const res = await customerImportJobApi.errors(jobId)
    if (request !== errorsRequest) return
    if (res?.job_id !== jobId) throw new Error()
    currentErrorJobId.value = jobId
    errorRows.value = parseErrors(res.errors)
    errorsVisible.value = true
  } catch (error) {
    if (request === errorsRequest && !isUserReportedError(error)) ElMessage.error(i18n.t('importAudit.errorsFailed'))
  }
}

async function downloadErrors(jobId) {
  try {
    saveCustomerFile(await customerImportJobApi.downloadErrors(jobId), 'csv', `customer_import_${jobId}_errors`)
  } catch (error) {
    if (!isUserReportedError(error)) ElMessage.error(t('downloadFailed'))
  }
}

onMounted(load)
onBeforeUnmount(() => {
  guide?.destroy()
  disposed = true
  formVersion++
  listRequest++
  detailRequest++
  errorsRequest++
})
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
.mapping, .report-actions { grid-column: 1 / -1; }
.muted { color: var(--el-text-color-secondary); font-size: 12px; }
.upload-form :deep(.el-upload) { width: 100%; }
</style>
