<template>
  <div class="page">
    <div class="page-head">
      <div>
        <h2 class="page-title">
          客户导入任务
        </h2>
        <span class="page-sub">{{ t('businessCopy.customerImport.subtitle') }}</span>
      </div>
      <div class="head-actions">
        <el-button
          :loading="loading"
          @click="load"
        >
          刷新
        </el-button>
      </div>
    </div>

    <el-card
      shadow="never"
      class="block"
    >
      <template #header>
        <div class="card-head">
          <span>导入向导</span>
          <el-tag
            size="small"
            type="info"
          >
            1. 上传预检  2. 查看报告  3. 执行导入
          </el-tag>
        </div>
      </template>

      <el-steps
        :active="activeStep"
        finish-status="success"
        simple
        class="mb16"
      >
        <el-step title="上传预检" />
        <el-step title="确认报告" />
        <el-step title="执行结果" />
      </el-steps>

      <el-form
        :model="uploadForm"
        label-width="100px"
        class="upload-form"
      >
        <el-row :gutter="16">
          <el-col
            :xs="24"
            :sm="12"
            :md="8"
          >
            <el-form-item label="实体类型">
              <el-select
                v-model="uploadForm.entity_type"
                style="width: 100%"
              >
                <el-option
                  label="客户 customer"
                  value="customer"
                />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col
            :xs="24"
            :sm="12"
            :md="8"
          >
            <el-form-item label="去重策略">
              <el-select
                v-model="uploadForm.dedup_strategy"
                style="width: 100%"
              >
                <el-option
                  label="跳过 skip（保留已有）"
                  value="skip"
                />
                <el-option
                  label="更新 update（覆盖已有）"
                  value="update"
                />
                <el-option
                  label="报错 error（重复即失败）"
                  value="error"
                />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col
            :xs="24"
            :sm="24"
            :md="8"
          >
            <el-form-item label="CSV 文件">
              <el-upload
                ref="uploadRef"
                :auto-upload="false"
                :limit="1"
                accept=".csv,text/csv"
                :on-change="onFileChange"
                :on-remove="onFileRemove"
                :on-exceed="replaceFile"
                style="width: 100%"
              >
                <el-button
                  type="primary"
                  plain
                >
                  选择文件
                </el-button>
                <template #tip>
                  <div class="el-upload__tip">
                    {{ t('importAudit.fileTip') }}
                  </div>
                </template>
              </el-upload>
            </el-form-item>
          </el-col>
        </el-row>

        <el-form-item label="字段映射">
          <el-input
            v-model="uploadForm.mapping_json"
            type="textarea"
            :rows="2"
            :placeholder="mappingExample"
          />
          <span class="muted">{{ t('importAudit.mappingTip', { example: mappingExample }) }}</span>
        </el-form-item>

        <el-form-item>
          <el-button @click="downloadTemplate">
            下载模板
          </el-button>
          <el-button
            type="primary"
            :loading="prechecking"
            :disabled="!selectedFile || executing"
            @click="doPrecheck"
          >
            预检
          </el-button>
          <el-button
            v-if="canExecuteCurrent"
            type="success"
            :disabled="executing || loading || prechecking || !jobVersion(precheckReport.updated_at)"
            @click="doExecute(currentJobId)"
          >
            执行导入
          </el-button>
          <el-button
            v-if="currentJobId"
            @click="viewErrors(currentJobId)"
          >
            查看错误报告
          </el-button>
          <el-button
            v-if="currentJobId"
            @click="downloadErrors(currentJobId)"
          >
            下载错误报告
          </el-button>
        </el-form-item>
      </el-form>

      <el-alert
        v-if="precheckReport"
        :title="reportSummary"
        :type="reportAlertType"
        show-icon
        :closable="false"
        class="mb12"
      />

      <el-descriptions
        v-if="precheckReport"
        :column="4"
        border
        size="small"
        class="mb12"
      >
        <el-descriptions-item label="任务ID">
          {{ precheckReport.job_id || '-' }}
        </el-descriptions-item>
        <el-descriptions-item label="状态">
          <el-tag :type="statusTag(precheckReport.status)">
            {{ statusText(precheckReport.status) }}
          </el-tag>
        </el-descriptions-item>
        <el-descriptions-item label="总行数">
          {{ num(precheckReport.total_rows) }}
        </el-descriptions-item>
        <el-descriptions-item :label="t('importAudit.rowDetails')">
          {{ rowSummary(precheckReport, precheckReport) }}
        </el-descriptions-item>
        <el-descriptions-item label="去重策略">
          {{ precheckReport.dedup_strategy || uploadForm.dedup_strategy }}
        </el-descriptions-item>
        <el-descriptions-item :label="precheckReport.status === 'prechecked' ? t('importAudit.precheckTime') : t('importAudit.completionTime')">
          {{ fmtTime(precheckReport.status === 'prechecked' ? precheckReport.generated_at : precheckReport.completed_at) }}
        </el-descriptions-item>
      </el-descriptions>

      <div
        v-if="reportErrors.length"
        class="mb12"
      >
        <div class="section-title">
          错误/预检明细（前 {{ reportErrorsPreview.length }} 条）
        </div>
        <el-table
          :data="reportErrorsPreview"
          size="small"
          border
          max-height="260"
        >
          <el-table-column
            prop="row"
            label="行号"
            width="80"
          />
          <el-table-column
            prop="field"
            label="字段"
            width="140"
          />
          <el-table-column
            prop="message"
            label="说明"
            min-width="260"
            show-overflow-tooltip
          />
        </el-table>
        <div
          v-if="reportErrors.length > reportErrorsPreview.length"
          class="muted mt8"
        >
          共 {{ reportErrors.length }} 条，已截断显示；可点击“下载错误报告”获取完整 CSV。
        </div>
      </div>
    </el-card>

    <el-card shadow="never">
      <template #header>
        <div class="card-head">
          <span>导入任务列表</span>
          <span class="muted">共 {{ total }} 条</span>
        </div>
      </template>
      <el-table
        v-loading="loading"
        :data="rows"
        empty-text="暂无导入任务"
      >
        <el-table-column
          prop="job_id"
          label="任务ID"
          min-width="180"
          show-overflow-tooltip
        />
        <el-table-column
          prop="entity_type"
          label="实体"
          width="90"
        />
        <el-table-column
          prop="file_name"
          label="文件名"
          min-width="160"
          show-overflow-tooltip
        />
        <el-table-column
          prop="status"
          label="状态"
          width="110"
        >
          <template #default="{ row }">
            <el-tag :type="statusTag(row.status)">
              {{ statusText(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="行数"
          min-width="220"
        >
          <template #default="{ row }">
            <span class="stat">总 {{ num(row.total_rows) }}</span>
            {{ rowSummary(row) }}
          </template>
        </el-table-column>
        <el-table-column
          prop="dedup_strategy"
          label="去重策略"
          width="100"
        />
        <el-table-column
          prop="created_at"
          label="创建时间"
          min-width="170"
        >
          <template #default="{ row }">
            {{ fmtTime(row.created_at) }}
          </template>
        </el-table-column>
        <el-table-column
          label="操作"
          width="240"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              @click="loadDetail(row.job_id)"
            >
              详情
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
              错误
            </el-button>
            <el-button
              link
              @click="downloadErrors(row.job_id)"
            >
              下载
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
          @size-change="() => { page = 1; load() }"
        />
      </div>
    </el-card>

    <el-dialog
      v-model="detailVisible"
      title="任务详情"
      width="820px"
      destroy-on-close
    >
      <template v-if="detail">
        <el-descriptions
          :column="3"
          border
          size="small"
          class="mb12"
        >
          <el-descriptions-item label="任务ID">
            {{ detail.job_id }}
          </el-descriptions-item>
          <el-descriptions-item label="状态">
            <el-tag :type="statusTag(detail.status)">
              {{ statusText(detail.status) }}
            </el-tag>
          </el-descriptions-item>
          <el-descriptions-item label="实体">
            {{ detail.entity_type }}
          </el-descriptions-item>
          <el-descriptions-item label="文件名">
            {{ detail.file_name || '-' }}
          </el-descriptions-item>
          <el-descriptions-item label="去重策略">
            {{ detail.dedup_strategy || '-' }}
          </el-descriptions-item>
          <el-descriptions-item label="创建时间">
            {{ fmtTime(detail.created_at) }}
          </el-descriptions-item>
          <el-descriptions-item label="总行数">
            {{ num(detail.total_rows) }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('importAudit.rowDetails')">
            {{ rowSummary(detail, verifiedPrecheck(detail)) }}
          </el-descriptions-item>
          <el-descriptions-item label="更新时间">
            {{ fmtTime(detail.updated_at) }}
          </el-descriptions-item>
        </el-descriptions>

        <el-tabs>
          <el-tab-pane label="预检报告">
            <pre class="report-json">{{ prettyJson(detail.precheck_report) }}</pre>
          </el-tab-pane>
          <el-tab-pane label="错误报告">
            <div class="mb12">
              <el-button
                size="small"
                @click="downloadErrors(detail.job_id)"
              >
                下载错误 CSV
              </el-button>
            </div>
            <el-table
              :data="parseErrors(detail.error_report)"
              size="small"
              border
              max-height="320"
            >
              <el-table-column
                prop="row"
                label="行号"
                width="80"
              />
              <el-table-column
                prop="field"
                label="字段"
                width="140"
              />
              <el-table-column
                prop="message"
                label="说明"
                min-width="260"
                show-overflow-tooltip
              />
            </el-table>
          </el-tab-pane>
          <el-tab-pane label="原始JSON">
            <pre class="report-json">{{ JSON.stringify(detail, null, 2) }}</pre>
          </el-tab-pane>
        </el-tabs>
      </template>
    </el-dialog>

    <el-dialog
      v-model="errorsVisible"
      title="错误报告"
      width="820px"
      destroy-on-close
    >
      <div class="mb12 report-actions">
        <el-button
          size="small"
          @click="downloadErrors(currentErrorJobId)"
        >
          下载错误 CSV
        </el-button>
        <span class="muted">任务: {{ currentErrorJobId }}</span>
      </div>
      <el-table
        :data="errorRows"
        size="small"
        border
        max-height="420"
        empty-text="无错误记录"
      >
        <el-table-column
          prop="row"
          label="行号"
          width="80"
        />
        <el-table-column
          prop="field"
          label="字段"
          width="140"
        />
        <el-table-column
          prop="message"
          label="说明"
          min-width="260"
          show-overflow-tooltip
        />
      </el-table>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { customerImportJobApi } from '@/api/customerImportJob'
import { isUserReportedError } from '@/utils/errorReporting'
import { useI18n } from 'vue-i18n'

const { t, locale } = useI18n()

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
const mappingExample = computed(() => JSON.stringify(locale.value === 'en' ? { client: 'name', mobile: 'phone' } : { 客户名: 'name', 手机号: 'phone' }))
const identityFields = new Set(['phone', 'email', 'wechat_open_id', 'douyin_open_id', 'xiaohongshu_id', 'whatsapp_phone', 'telegram_chat_id'])
const templateFields = new Set([...identityFields, 'name', 'tags', 'profile_tags', 'source_channel', 'source_account_id', 'company_id'])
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
const canExecuteCurrent = computed(() => precheckReport.value?.status === 'prechecked' && precheckReport.value.valid_rows > 0)
const reportErrors = computed(() => normalizeErrors(precheckReport.value?.errors))
const reportErrorsPreview = computed(() => reportErrors.value.slice(0, 50))
const activeStep = computed(() => {
  if (!precheckReport.value) return 0
  if (precheckReport.value.status === 'prechecked') return 1
  return precheckReport.value.status === 'completed' && !precheckReport.value.failed_rows ? 3 : 2
})
const reportSummary = computed(() => precheckReport.value ? summarize(precheckReport.value) : '')
const reportAlertType = computed(() => reportType(precheckReport.value))

function rowSummary(job, report = job.checkedReport) {
  if (job.status === 'prechecked') {
    if (report?.valid_rows == null) return t('importAudit.unverified')
    return t('importAudit.checkedCounts', { valid: report.valid_rows, invalid: report.invalid_rows, duplicates: report.duplicate_rows })
  }
  if (job.status === 'uncertain') return t('importAudit.checkOutcome')
  if (!['completed', 'failed'].includes(job.status)) return t('importAudit.waiting')
  if (!matchesOutcome(job, job)) return t('importAudit.checkOutcome')
  return t('importAudit.resultCounts', {
    inserted: job.success_rows - job.skipped_rows - job.updated_rows,
    updated: job.updated_rows, skipped: job.skipped_rows, failed: job.failed_rows,
  })
}

function summarize(report) {
  return t('importAudit.summary', {
    id: report.job_id, status: statusText(report.status), total: report.total_rows, counts: rowSummary(report, report),
  })
}

function reportType(report) {
  if (!report || report.status === 'running') return 'info'
  if (report.status === 'failed') return 'error'
  if (report.status === 'uncertain' || report.failed_rows || report.invalid_rows || report.valid_rows === 0) return 'warning'
  return 'success'
}

function num(v) {
  const n = Number(v)
  return Number.isFinite(n) ? n : 0
}

function fmtTime(v) {
  if (!v) return '-'
  const d = new Date(v)
  if (Number.isNaN(d.getTime())) return String(v)
  return d.toLocaleString('zh-CN', { hour12: false })
}

function statusText(status) {
  const map = {
    pending: t('importAudit.pending'),
    prechecked: t('importAudit.checked'),
    running: t('importAudit.running'),
    uncertain: t('importAudit.uncertain'),
    completed: t('importAudit.completed'),
    failed: t('importAudit.failed'),
  }
  return Object.hasOwn(map, status) ? map[status] : status || '-'
}

function statusTag(status) {
  const map = { pending: 'info', prechecked: 'warning', running: 'warning', uncertain: 'warning', completed: 'success', failed: 'danger' }
  return Object.hasOwn(map, status) ? map[status] : 'info'
}

function normalizeErrors(raw) {
  if (Array.isArray(raw)) return raw
  if (typeof raw === 'string' && raw.trim()) {
    try {
      const parsed = JSON.parse(raw)
      return Array.isArray(parsed) ? parsed : []
    } catch {
      return [{ row: 0, field: '', message: raw }]
    }
  }
  return []
}

function parseErrors(raw) {
  return normalizeErrors(raw)
}

function prettyJson(raw) {
  if (!raw) return '无'
  if (typeof raw === 'string') {
    try { return JSON.stringify(JSON.parse(raw), null, 2) } catch { return raw }
  }
  try { return JSON.stringify(raw, null, 2) } catch { return String(raw) }
}

function onFileChange(file) {
  selectedFile.value = file?.raw || null
}

function onFileRemove() {
  selectedFile.value = null
}

function replaceFile(files) {
  onFileRemove()
  uploadRef.value.clearFiles()
  uploadRef.value.handleStart(files[0])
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
      ElMessage.warning(t('importAudit.changed'))
    } else {
      report.updated_at = current.updated_at
    }
    return
  }
  if (current.status === 'running' || current.status === 'uncertain' || matchesOutcome(current, report)) {
    precheckReport.value = { ...current, errors: normalizeErrors(current.errors ?? current.error_report) }
  } else if (report.status === 'prechecked') {
    invalidatePrecheck()
    ElMessage.warning(t('importAudit.changed'))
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
    if (!isUserReportedError(error)) ElMessage.error(t('importAudit.listFailed'))
  } finally {
    if (request === listRequest) loading.value = false
  }
}

async function downloadTemplate() {
  try {
    const blob = await customerImportJobApi.template(uploadForm.entity_type)
    const data = blob instanceof Blob ? blob : new Blob([blob], { type: 'text/csv;charset=utf-8' })
    const url = URL.createObjectURL(data)
    const a = document.createElement('a')
    a.href = url
    a.download = `customer_import_${uploadForm.entity_type}_template.csv`
    a.click()
    URL.revokeObjectURL(url)
  } catch (e) {
    ElMessage.error(e?.message || '下载模板失败')
  }
}

function normalizeHeader(header) {
  return header.trim().toLowerCase().replaceAll(' ', '_')
}

function csvHeaders(contents) {
  const text = contents.replace(/^\uFEFF?(?:\r?\n)*/, '')
  const column = /(?:[^\S\r\n]*"((?:[^"]|"")*)"|([^",\r\n]*))(,|\r?\n|$)/y
  const headers = new Set()
  while (true) {
    const match = column.exec(text)
    if (!match) throw new Error(t('importAudit.badHeader'))
    const header = normalizeHeader(match[1]?.replaceAll('""', '"').replaceAll('\r\n', '\n') ?? match[2])
    if (!header || headers.has(header) || header.includes('\uFFFD')) throw new Error(t('importAudit.badHeader'))
    headers.add(header)
    if (match[3] !== ',') return headers
  }
}

function parseMapping(text) {
  const parsed = JSON.parse(text)
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) throw new Error(t('importAudit.badMapping'))
  const mapping = new Map()
  const targets = new Set()
  for (const [key, value] of Object.entries(parsed)) {
    const source = normalizeHeader(key)
    const target = typeof value === 'string' && value.trim().toLowerCase()
    if (!source || !target) throw new Error(t('importAudit.badMapping'))
    if (!templateFields.has(target)) throw new Error(t('importAudit.badTarget', { field: target }))
    if (mapping.has(source) || targets.has(target)) throw new Error(t('importAudit.duplicateMapping'))
    if (templateFields.has(source) && source !== target) throw new Error(t('importAudit.fixedColumn', { field: source }))
    mapping.set(source, target)
    targets.add(target)
  }
  const stringTokens = text.match(/"(?:\\.|[^"\\])*"/g) || []
  if (stringTokens.length !== mapping.size * 2) throw new Error(t('importAudit.duplicateMapping'))
  return Object.fromEntries(mapping)
}

function validateColumns(headers, mapping) {
  for (const source of Object.keys(mapping)) {
    if (!headers.has(source)) throw new Error(t('importAudit.badSource', { field: source }))
  }
  const targets = new Set()
  for (const header of headers) {
    const target = Object.hasOwn(mapping, header) ? mapping[header] : header
    if (!templateFields.has(target)) throw new Error(t('importAudit.unmapped', { column: targets.size + 1, field: header }))
    if (targets.has(target)) throw new Error(t('importAudit.duplicateMapping'))
    targets.add(target)
  }
  if (![...targets].some(field => identityFields.has(field))) throw new Error(t('importAudit.missingIdentity'))
}

function sameMapping(actual, expected) {
  return actual && typeof actual === 'object' && !Array.isArray(actual) &&
    Object.keys(actual).length === Object.keys(expected).length &&
    Object.entries(expected).every(([key, value]) => Object.hasOwn(actual, key) && actual[key] === value)
}

function validCounts(...counts) {
  return counts.every(count => Number.isSafeInteger(count) && count >= 0)
}

function matchesPrecheck(report, expected, mapping) {
  return typeof report?.job_id === 'string' && report.job_id.trim() && report.job_id === report.job_id.trim() &&
    (!Object.hasOwn(report, 'status') || report.status === 'prechecked') &&
    report.entity_type === 'customer' && report.entity_type === expected.entity_type &&
    typeof report.file_name === 'string' && /\.csv$/i.test(report.file_name) && report.file_name === expected.file_name &&
    ['skip', 'update', 'error'].includes(report.dedup_strategy) && report.dedup_strategy === expected.dedup_strategy &&
    sameMapping(report.mapping, mapping) && validCounts(report.total_rows, report.valid_rows, report.invalid_rows, report.duplicate_rows) &&
    report.total_rows === report.valid_rows + report.invalid_rows && report.duplicate_rows <= report.total_rows
}

function verifiedPrecheck(job) {
  if (!['prechecked', 'failed'].includes(job.status) || !jobVersion(job.updated_at)) return null
  try {
    const report = JSON.parse(job.precheck_report)
    const mapping = parseMapping(job.mapping_json)
    if (!matchesPrecheck(report, job, mapping) || report.job_id !== job.job_id || report.total_rows !== job.total_rows) return null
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
  if (!file?.size || file.size > 10 * 1024 * 1024 || !/\.csv$/i.test(file.name)) {
    ElMessage.warning(t('importAudit.fileTip'))
    return
  }
  prechecking.value = true
  let mapping
  try {
    mapping = parseMapping(uploadForm.mapping_json.trim() || '{}')
    const contents = await file.text()
    if (version !== formVersion) return
    validateColumns(csvHeaders(contents), mapping)
  } catch (error) {
    if (version !== formVersion) return
    prechecking.value = false
    ElMessage.warning(error instanceof SyntaxError ? t('importAudit.badMapping') : error.message)
    return
  }
  try {
    const form = new FormData()
    form.append('file', file)
    form.append('entity_type', uploadForm.entity_type)
    form.append('dedup_strategy', uploadForm.dedup_strategy)
    form.append('mapping_json', JSON.stringify(mapping))
    const report = await customerImportJobApi.precheck(form)
    if (version !== formVersion) return
    if (!matchesPrecheck(report, { ...uploadForm, file_name: file.name }, mapping) || submittedJobs.has(report.job_id) || conflictingJobs.has(report.job_id)) {
      ElMessage.error(t('importAudit.badReport'))
      return
    }
    precheckReport.value = { ...report, status: 'prechecked' }
    if (report.valid_rows) ElMessage.success(t('importAudit.prechecked'))
    else ElMessage.warning(t('importAudit.noValidRows'))
    await load()
  } catch (error) {
    if (version === formVersion && !isUserReportedError(error)) ElMessage.error(t('importAudit.precheckFailed'))
  } finally {
    if (version === formVersion) prechecking.value = false
  }
}

function actionLabel(job) {
  return job.status === 'failed' ? t('importAudit.retry') : t('importAudit.execute')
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
  return validCounts(total, success, failed, updated, skipped) && total === success + failed && updated + skipped <= success &&
    (!updated || job.dedup_strategy === 'update') && (!skipped || job.dedup_strategy === 'skip') &&
    result.status === (failed && !success ? 'failed' : 'completed')
}

function samePrecheck(report, selected) {
  return report && report.job_id === selected.job_id &&
    report.file_name === selected.file_name && report.dedup_strategy === selected.dedup_strategy &&
    report.total_rows === selected.total_rows && report.valid_rows === selected.valid_rows &&
    report.duplicate_rows === selected.duplicate_rows && report.generated_at === selected.generated_at &&
    sameMapping(report.mapping, selected.mapping)
}

function matchesSelection(latest, selected, historyRow) {
  return latest?.status === (historyRow?.status || 'prechecked') &&
    jobVersion((historyRow || selected).updated_at) === jobVersion(latest.updated_at) && samePrecheck(verifiedPrecheck(latest), selected)
}

function confirmExecution(selected, historyRow) {
  const job = historyRow || selected
  const action = actionLabel(job)
  const message = t('importAudit.confirm', {
    action, id: job.job_id, file: job.file_name, total: job.total_rows, strategy: job.dedup_strategy,
    impact: job.dedup_strategy === 'update' ? t('importAudit.overwrite') : '',
  })
  let title = t('importAudit.currentTitle')
  if (historyRow) title = job.status === 'failed' ? t('importAudit.retryTitle') : t('importAudit.confirmTitle')
  return ElMessageBox.confirm(message, title, {
    type: 'warning', confirmButtonText: action, cancelButtonText: t('importAudit.cancel'),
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
      ElMessage.warning(t('importAudit.changed'))
      if (currentJobId.value === jobId) invalidatePrecheck()
      await load()
      return
    }
    await submitExecution(latest, version)
  } catch (error) {
    if (!selectionChanged() && !isUserReportedError(error)) ElMessage.error(t('importAudit.detailFailed'))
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
    if (request === detailRequest && !isUserReportedError(error)) ElMessage.error(t('importAudit.detailFailed'))
  }
}

function downloadCsv(filename, rows) {
  const header = ['row', 'field', 'message']
  const escape = (v) => {
    const s = String(v ?? '')
    if (/[",\n]/.test(s)) return `"${s.replace(/"/g, '""')}"`
    return s
  }
  const lines = [header.join(',')]
  rows.forEach((r) => {
    lines.push([r.row ?? 0, r.field ?? '', r.message ?? ''].map(escape).join(','))
  })
  const blob = new Blob(['\uFEFF' + lines.join('\n')], { type: 'text/csv;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.click()
  URL.revokeObjectURL(url)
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
    errorRows.value = normalizeErrors(res.errors)
    errorsVisible.value = true
  } catch (error) {
    if (request === errorsRequest && !isUserReportedError(error)) ElMessage.error(t('importAudit.errorsFailed'))
  }
}

async function downloadErrors(jobId) {
  if (!jobId) return
  try {
    const blob = await customerImportJobApi.downloadErrors(jobId)
    const data = blob instanceof Blob ? blob : new Blob([blob], { type: 'text/csv;charset=utf-8' })
    const url = URL.createObjectURL(data)
    const a = document.createElement('a')
    a.href = url
    a.download = `customer_import_${jobId}_errors.csv`
    a.click()
    URL.revokeObjectURL(url)
  } catch {
    try {
      const res = await customerImportJobApi.errors(jobId)
      if (res?.job_id !== jobId) throw new Error(t('importAudit.errorsFailed'))
      const errs = normalizeErrors(res.errors)
      downloadCsv(`customer_import_${jobId}_errors.csv`, errs)
    } catch (e) {
      ElMessage.error(e?.message || '下载错误报告失败')
    }
  }
}

onMounted(load)
onBeforeUnmount(() => {
  disposed = true
  formVersion++
  listRequest++
  detailRequest++
  errorsRequest++
})
</script>

<style scoped>
.page { padding: 16px; }
.page-head { display: flex; justify-content: space-between; align-items: flex-start; margin-bottom: 16px; gap: 12px; }
.page-title { margin: 0; font-size: 20px; font-weight: 600; }
.page-sub { color: var(--el-text-color-secondary); font-size: 13px; }
.head-actions { display: flex; gap: 8px; align-items: center; }
.block { margin-bottom: 16px; }
.mb12 { margin-bottom: 12px; }
.mb16 { margin-bottom: 16px; }
.mt8 { margin-top: 8px; }
.card-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.muted { color: var(--el-text-color-secondary); font-size: 12px; }
.section-title { font-size: 13px; font-weight: 600; margin-bottom: 8px; }
.report-actions { display: flex; align-items: center; gap: 12px; }
.report-json { background: #f6f8fa; border: 1px solid #e5e7eb; padding: 12px; border-radius: 6px; max-height: 360px; overflow: auto; font-size: 12px; line-height: 1.5; margin: 0; }
.pager { margin-top: 12px; display: flex; justify-content: flex-end; }
.stat { margin-right: 8px; font-size: 12px; color: var(--el-text-color-regular); }
.upload-form :deep(.el-upload) { width: 100%; }
</style>
