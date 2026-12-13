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
                  CSV 文件最大 10 MiB，替换文件后请重新预检。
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
            placeholder="可选，JSON 格式，如 {&quot;客户名&quot;:&quot;name&quot;,&quot;手机号&quot;:&quot;phone&quot;}；留空使用模板表头"
          />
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
            v-if="precheckReport?.status === 'prechecked'"
            type="success"
            :disabled="executing || loading"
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
        <el-descriptions-item label="行数明细">
          {{ rowSummary(precheckReport) }}
        </el-descriptions-item>
        <el-descriptions-item label="去重策略">
          {{ precheckReport.dedup_strategy || uploadForm.dedup_strategy }}
        </el-descriptions-item>
        <el-descriptions-item :label="precheckReport.completed_at ? '完成时间' : '预检时间'">
          {{ fmtTime(precheckReport.completed_at || precheckReport.generated_at) }}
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
              {{ row.status === 'failed' ? '重试' : '执行' }}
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
          <el-descriptions-item label="行数明细">
            {{ rowSummary(detail) }}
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
import { ElMessage } from 'element-plus'
import { customerImportJobApi } from '@/api/customerImportJob'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()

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
let formVersion = 0
let listRequest = 0
let detailRequest = 0
let errorsRequest = 0
let disposed = false
const submittedJobs = new Map()

const uploadForm = reactive({
  entity_type: 'customer',
  dedup_strategy: 'skip',
  mapping_json: '{}',
})

function resetPrecheck() {
  formVersion++
  prechecking.value = false
  precheckReport.value = null
}

watch([selectedFile, uploadForm], resetPrecheck, { flush: 'sync' })

const currentJobId = computed(() => precheckReport.value?.job_id || '')
const reportErrors = computed(() => normalizeErrors(precheckReport.value?.errors))
const reportErrorsPreview = computed(() => reportErrors.value.slice(0, 50))
const activeStep = computed(() => {
  if (!precheckReport.value) return 0
  if (precheckReport.value.status === 'completed' && !precheckReport.value.failed_rows) return 3
  if (precheckReport.value.status !== 'prechecked') return 2
  return 1
})
const reportSummary = computed(() => precheckReport.value ? summarize(precheckReport.value) : '')
const reportAlertType = computed(() => reportType(precheckReport.value))

function rowSummary(report) {
  if (report.status === 'prechecked') {
    if (report.valid_rows == null) return `预检无效 ${report.failed_rows}`
    return `有效 ${report.valid_rows}，无效 ${report.invalid_rows}，重复 ${report.duplicate_rows}`
  }
  if (report.status === 'uncertain') return '请核实任务详情，避免重复导入'
  if (!['completed', 'failed'].includes(report.status)) return '等待执行结果'
  const inserted = report.success_rows - report.skipped_rows - report.updated_rows
  return `新增 ${inserted}，更新 ${report.updated_rows}，跳过 ${report.skipped_rows}，失败 ${report.failed_rows}`
}

function summarize(report) {
  return `任务 ${report.job_id} ${statusText(report.status)}，总行 ${report.total_rows}，${rowSummary(report)}`
}

function reportType(report) {
  if (!report || report.status === 'running') return 'info'
  if (report.status === 'failed') return 'error'
  if (report.status === 'uncertain' || report.invalid_rows || report.failed_rows) return 'warning'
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
    pending: '待处理',
    prechecked: '已预检',
    running: '执行中',
    uncertain: '结果待核实',
    completed: '已完成',
    failed: '失败',
  }
  return map[status] || status || '-'
}

function statusTag(status) {
  const map = { pending: 'info', prechecked: 'warning', running: 'warning', uncertain: 'warning', completed: 'success', failed: 'danger' }
  return map[status] || 'info'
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

function reconcileJob(row) {
  const submitted = submittedJobs.get(row.job_id)
  if (!submitted) return row
  if (row.status === 'completed') {
    submittedJobs.set(row.job_id, row)
    return row
  }
  if (row.status === 'failed' && submitted.status !== 'completed' && (submitted.status === 'failed' || (row.updated_at && row.updated_at !== submitted.updated_at))) {
    submittedJobs.delete(row.job_id)
    return row
  }
  return { ...row, ...submitted }
}

async function load() {
  const request = ++listRequest
  loading.value = true
  try {
    const res = await customerImportJobApi.list({ page: page.value, page_size: pageSize.value })
    if (request !== listRequest) return
    if (!Array.isArray(res?.list) || !Number.isSafeInteger(res.total) || res.total < res.list.length) throw new Error()
    rows.value = res.list.map(reconcileJob)
    total.value = res.total
    const current = rows.value.find(row => row.job_id === currentJobId.value)
    if (current && ['prechecked', 'uncertain', 'running'].includes(precheckReport.value?.status) && ['running', 'completed', 'failed'].includes(current.status)) {
      precheckReport.value = { ...current, errors: normalizeErrors(current.error_report) }
    }
  } catch {
    if (request !== listRequest) return
    rows.value = []
    total.value = 0
    ElMessage.error('导入任务列表加载失败，请刷新后核实任务状态')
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

function parseMapping() {
  const parsed = JSON.parse(uploadForm.mapping_json.trim() || '{}')
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) throw new Error('字段映射必须是 JSON 对象')
  const mapping = new Map()
  const targets = new Set()
  for (const [key, value] of Object.entries(parsed)) {
    const source = key.trim().toLowerCase()
    const target = typeof value === 'string' && value.trim().toLowerCase()
    if (!source || !target) throw new Error('映射的来源列和目标字段必须是非空文本')
    if (mapping.has(source) || targets.has(target)) throw new Error('字段映射的来源列和目标字段不能重复')
    mapping.set(source, target)
    targets.add(target)
  }
  return Object.fromEntries(mapping)
}

function validCounts(...counts) {
  return counts.every(count => Number.isSafeInteger(count) && count >= 0)
}

function matchesPrecheck(report, mapping) {
  return typeof report?.job_id === 'string' && report.job_id.trim() &&
    report.file_name === selectedFile.value.name && report.entity_type === uploadForm.entity_type &&
    report.dedup_strategy === uploadForm.dedup_strategy &&
    report.mapping && typeof report.mapping === 'object' && !Array.isArray(report.mapping) &&
    Object.keys(report.mapping).length === Object.keys(mapping).length &&
    Object.entries(mapping).every(([key, value]) => report.mapping[key] === value) &&
    validCounts(report.total_rows, report.valid_rows, report.invalid_rows, report.duplicate_rows) &&
    report.total_rows === report.valid_rows + report.invalid_rows && report.duplicate_rows <= report.total_rows
}

async function doPrecheck() {
  if (disposed || prechecking.value || executing.value) return
  resetPrecheck()
  const version = formVersion
  if (!selectedFile.value) {
    ElMessage.warning('请先选择 CSV 文件')
    return
  }
  if (selectedFile.value.size > 10 * 1024 * 1024) {
    ElMessage.warning('CSV 文件不能超过 10 MiB')
    return
  }
  let mapping
  try {
    mapping = parseMapping()
  } catch (e) {
    ElMessage.warning(e instanceof SyntaxError ? '字段映射的 JSON 格式有误' : e.message)
    return
  }
  prechecking.value = true
  try {
    const fd = new FormData()
    fd.append('file', selectedFile.value)
    fd.append('entity_type', uploadForm.entity_type)
    fd.append('dedup_strategy', uploadForm.dedup_strategy)
    fd.append('mapping_json', JSON.stringify(mapping))
    const res = await customerImportJobApi.precheck(fd)
    if (version !== formVersion) return
    if (!matchesPrecheck(res, mapping)) throw new Error('预检报告与当前文件或配置不一致，请重新预检')
    precheckReport.value = { ...res, status: 'prechecked' }
    ElMessage.success('预检完成')
    await load()
  } catch (e) {
    if (version === formVersion) ElMessage.error(e?.message || '预检失败')
  } finally {
    if (version === formVersion) prechecking.value = false
  }
}

function canExecuteHistory(row) {
  return !!row.job_id && ['prechecked', 'failed'].includes(row.status) && !submittedJobs.has(row.job_id)
}

function executeHistory(row) {
  if (rows.value.includes(row) && canExecuteHistory(row)) return executeJob(row)
}

function doExecute(jobId) {
  if (!jobId || jobId !== currentJobId.value || precheckReport.value.status !== 'prechecked') return
  return executeJob(precheckReport.value)
}

function matchesOutcome(report, job) {
  if (!report || report.job_id !== job.job_id || report.dedup_strategy !== job.dedup_strategy || report.total_rows !== job.total_rows) return false
  const { total_rows: totalRows, success_rows: success, failed_rows: failed, updated_rows: updated, skipped_rows: skipped } = report
  return validCounts(totalRows, success, failed, updated, skipped) && totalRows === success + failed &&
    updated + skipped <= success && (!updated || job.dedup_strategy === 'update') && (!skipped || job.dedup_strategy === 'skip') &&
    report.status === (failed && !success ? 'failed' : 'completed')
}

async function executeJob(job) {
  if (disposed || executing.value || prechecking.value || loading.value || !canExecuteHistory(job)) return
  const jobId = job.job_id
  const version = formVersion
  const current = jobId === currentJobId.value
  const listed = rows.value.find(row => row.job_id === jobId)
  const running = { ...job, status: 'running', errors: [], updated_at: listed?.updated_at || job.updated_at }
  executing.value = true
  submittedJobs.set(jobId, running)
  if (current) precheckReport.value = running
  if (listed) listed.status = 'running'
  let outcome
  try {
    const res = await customerImportJobApi.execute(jobId)
    if (matchesOutcome(res, job)) outcome = res
  } catch {
    outcome = null
  }
  if (disposed) return
  const result = outcome || { ...running, status: 'uncertain' }
  submittedJobs.set(jobId, result)
  if (current && version === formVersion) precheckReport.value = result
  ElMessage[reportType(result)](summarize(result))
  executing.value = false
  await load()
}

async function loadDetail(jobId) {
  const request = ++detailRequest
  detailVisible.value = false
  detail.value = null
  try {
    const job = await customerImportJobApi.get(jobId)
    if (request !== detailRequest) return
    if (job?.job_id !== jobId) throw new Error('任务详情与所选任务不一致')
    detail.value = job
    detailVisible.value = true
  } catch (e) {
    if (request === detailRequest) ElMessage.error(e?.message || '获取任务详情失败')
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
    if (res?.job_id !== jobId) throw new Error('错误报告与所选任务不一致')
    currentErrorJobId.value = jobId
    errorRows.value = normalizeErrors(res.errors)
    errorsVisible.value = true
  } catch (e) {
    if (request === errorsRequest) ElMessage.error(e?.message || '获取错误报告失败')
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
      if (res?.job_id !== jobId) throw new Error('错误报告与所选任务不一致')
      const errs = normalizeErrors(res?.errors)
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
