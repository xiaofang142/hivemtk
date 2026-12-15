<template>
  <div class="ab-experiment">
    <el-card class="filter-container">
      <div
        v-if="stats"
        class="stats-row"
      >
        <div class="stat-card">
          <div class="stat-value">
            {{ stats.running }}
          </div>
          <div class="stat-label">
            {{ t('ab.running') }}
          </div>
        </div>
        <div class="stat-card">
          <div class="stat-value">
            {{ stats.completed }}
          </div>
          <div class="stat-label">
            {{ t('ab.completed') }}
          </div>
        </div>
        <div class="stat-card">
          <div class="stat-value">
            {{ stats.winner }}
          </div>
          <div class="stat-label">
            {{ t('ab.winner') }}
          </div>
        </div>
        <div class="stat-card">
          <div class="stat-value">
            {{ stats.totalUsers }}
          </div>
          <div class="stat-label">
            {{ t('ab.totalUsers') }}
          </div>
        </div>
      </div>

      <el-form
        :inline="true"
        class="filter-form"
        @submit.prevent="handleSearch"
      >
        <el-form-item :label="t('ab.status')">
          <el-select
            v-model="statusFilter"
            :placeholder="t('common.all')"
            clearable
            style="width: 140px"
          >
            <el-option
              :label="t('ab.statusDraft')"
              value="draft"
            />
            <el-option
              :label="t('ab.statusRunning')"
              value="running"
            />
            <el-option
              :label="t('ab.statusPaused')"
              value="paused"
            />
            <el-option
              :label="t('ab.statusCompleted')"
              value="completed"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="t('ab.experimentName')">
          <el-input
            v-model="searchKeyword"
            :placeholder="t('ab.experimentNamePlaceholder')"
            clearable
            style="width: 200px"
          />
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            @click="handleSearch"
          >
            {{ t('common.search') }}
          </el-button>
          <el-button @click="handleReset">
            {{ t('common.reset') }}
          </el-button>
          <el-button @click="refreshData">
            {{ t('common.refresh') }}
          </el-button>
          <el-button
            type="success"
            @click="showCreateDialog"
          >
            {{ t('ab.newExperiment') }}
          </el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <el-card>
      <el-table
        v-loading="loading"
        :data="visibleExperiments"
        stripe
      >
        <el-table-column
          prop="name"
          :label="t('ab.experimentName')"
          min-width="160"
        />
        <el-table-column
          :label="t('ab.sourceType')"
          min-width="160"
        >
          <template #default="{ row }">
            <span>{{ row.source_type || '-' }}</span>
            <span
              v-if="row.source_id"
              class="source-id"
            >#{{ row.source_id }}</span>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('ab.trafficSplit')"
          width="120"
        >
          <template #default="{ row }">
            {{ row.traffic_split || 0 }}%
          </template>
        </el-table-column>
        <el-table-column
          :label="t('ab.status')"
          width="120"
        >
          <template #default="{ row }">
            <el-tag :type="statusTagType(row.status)">
              {{ statusLabel(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('ab.startDate')"
          width="120"
        >
          <template #default="{ row }">
            {{ fmtDate(row.start_date) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('ab.endDate')"
          width="120"
        >
          <template #default="{ row }">
            {{ fmtDate(row.end_date) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('ab.operation')"
          width="240"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              size="small"
              @click="showDetail(row)"
            >
              {{ t('ab.detail') }}
            </el-button>
            <el-button
              v-if="row.status === 'draft'"
              size="small"
              type="primary"
              @click="showEditDialog(row)"
            >
              {{ t('ab.edit') }}
            </el-button>
            <el-button
              v-if="row.status === 'running'"
              size="small"
              type="warning"
              @click="handlePause(row)"
            >
              {{ t('ab.pause') }}
            </el-button>
            <el-button
              v-else-if="row.status !== 'completed'"
              size="small"
              type="success"
              @click="handleStart(row)"
            >
              {{ t('ab.resume') }}
            </el-button>
            <el-button
              v-if="row.status === 'draft'"
              size="small"
              type="danger"
              @click="handleDelete(row)"
            >
              {{ t('ab.delete') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
      <el-pagination
        v-if="filteredExperiments.length > pageSize"
        v-model:current-page="page"
        :total="filteredExperiments.length"
        :page-size="pageSize"
        layout="total, prev, pager, next"
      />
    </el-card>

    
    <el-dialog
      v-model="createDialogVisible"
      :title="editingId ? t('ab.edit') : t('ab.create')"
      width="720px"
    >
      <el-alert
        v-if="missingVariants"
        type="warning"
        :closable="false"
        title="未能读取原有变体。为避免覆盖原配置，本次仅可查看。"
      />
      <el-form
        :model="createForm"
        :disabled="missingVariants || submitting"
        label-width="120px"
      >
        <el-form-item
          :label="t('ab.experimentName')"
          required
        >
          <el-input
            v-model="createForm.name"
            :placeholder="t('ab.experimentNamePlaceholder')"
          />
        </el-form-item>
        <el-form-item
          :label="t('ab.sourceType')"
          required
        >
          <el-select
            v-model="createForm.source_type"
            :placeholder="t('ab.sourceTypePlaceholder')"
            style="width: 100%"
          >
            <el-option
              :label="t('ab.sourceTypePage')"
              value="page"
            />
            <el-option
              :label="t('ab.sourceTypeComponent')"
              value="component"
            />
            <el-option
              :label="t('ab.sourceTypeMessage')"
              value="message"
            />
            <el-option
              :label="t('ab.sourceTypeOther')"
              value="other"
            />
          </el-select>
        </el-form-item>
        <el-form-item
          :label="t('ab.sourceId')"
          required
        >
          <el-input
            v-model="createForm.source_id"
            :placeholder="t('ab.sourceIdPlaceholder')"
          />
        </el-form-item>
        <el-form-item :label="t('ab.description')">
          <el-input
            v-model="createForm.description"
            type="textarea"
            :rows="2"
            :placeholder="t('ab.descriptionPlaceholder')"
          />
        </el-form-item>
        <el-form-item :label="t('ab.trafficSplit')">
          <el-slider
            v-model="createForm.traffic_split"
            :min="0"
            :max="100"
            show-input
            style="width: 100%"
          />
        </el-form-item>
        <el-form-item :label="t('ab.startDate')">
          <el-date-picker
            v-model="createForm.start_date"
            type="date"
            :placeholder="t('ab.startDate')"
            value-format="YYYY-MM-DD"
          />
        </el-form-item>
        <el-form-item :label="t('ab.endDate')">
          <el-date-picker
            v-model="createForm.end_date"
            type="date"
            :placeholder="t('ab.endDate')"
            value-format="YYYY-MM-DD"
          />
        </el-form-item>
        <el-form-item :label="t('ab.addVariant')">
          <div class="variants">
            <div
              v-for="(v, idx) in createForm.variants"
              :key="idx"
              class="variant-row"
            >
              <el-input
                v-model="v.name"
                :placeholder="t('ab.variantName')"
                style="width: 140px"
              />
              <el-checkbox
                v-model="v.is_control"
                disabled
              >
                {{ t('ab.isControl') }}
              </el-checkbox>
              <el-input-number
                v-model="v.weight"
                :min="0"
                :max="100"
                :placeholder="t('ab.weight')"
              />
              <el-button
                type="danger"
                text
                :disabled="createForm.variants.length <= 2"
                @click="removeVariant(idx)"
              >
                {{ t('ab.removeVariant') }}
              </el-button>
            </div>
            <el-button @click="addVariant">
              {{ t('ab.addVariant') }}
            </el-button>
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createDialogVisible = false">
          {{ t('common.cancel') }}
        </el-button>
        <el-button
          type="primary"
          :loading="submitting"
          :disabled="missingVariants"
          @click="submitForm"
        >
          {{ t('common.confirm') }}
        </el-button>
      </template>
    </el-dialog>

    
    <el-dialog
      v-model="detailDialogVisible"
      :title="t('ab.detail')"
      width="760px"
    >
      <template v-if="detailData">
        <el-descriptions
          :column="2"
          border
        >
          <el-descriptions-item :label="t('ab.experimentName')">
            {{ detailData.name }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('ab.status')">
            <el-tag :type="statusTagType(detailData.status)">
              {{ statusLabel(detailData.status) }}
            </el-tag>
          </el-descriptions-item>
          <el-descriptions-item :label="t('ab.sourceType')">
            {{ detailData.source_type }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('ab.sourceId')">
            {{ detailData.source_id }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('ab.trafficSplit')">
            {{ detailData.traffic_split || 0 }}%
          </el-descriptions-item>
          <el-descriptions-item :label="t('ab.startDate')">
            {{ fmtDate(detailData.start_date) }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('ab.endDate')">
            {{ fmtDate(detailData.end_date) }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('ab.description')">
            {{ detailData.description || '-' }}
          </el-descriptions-item>
        </el-descriptions>

        <div class="results-title">
          {{ t('ab.results') }}
        </div>
        <el-table
          v-loading="resultsLoading"
          :data="results"
          stripe
          :empty-text="t('common.noData')"
        >
          <el-table-column
            prop="variant_name"
            :label="t('ab.resultVariant')"
          />
          <el-table-column
            prop="traffic_count"
            :label="t('ab.resultTraffic')"
          />
          <el-table-column
            prop="conversion_count"
            :label="t('ab.resultConversion')"
          />
          <el-table-column :label="t('ab.resultRate')">
            <template #default="{ row }">
              {{ (row.conversion_rate || 0).toFixed(2) }}%
            </template>
          </el-table-column>
          <el-table-column :label="t('ab.winner')">
            <template #default="{ row }">
              <el-tag
                v-if="row.is_winner"
                type="success"
              >
                {{ t('ab.winner') }}
              </el-tag>
              <span v-else>-</span>
            </template>
          </el-table-column>
        </el-table>

        <div class="results-title">
          {{ t('ab.advanced') }}
        </div>
        <div class="adv-actions">
          <el-button
            size="small"
            :loading="advLoading === 'stats'"
            @click="loadAdv('stats')"
          >
            {{ t('ab.advStats') }}
          </el-button>
          <el-button
            size="small"
            :loading="advLoading === 'bayes'"
            @click="loadAdv('bayes')"
          >
            {{ t('ab.advBayes') }}
          </el-button>
          <el-button
            size="small"
            :loading="advLoading === 'seq'"
            @click="loadAdv('seq')"
          >
            {{ t('ab.advSequential') }}
          </el-button>
          <el-button
            size="small"
            :loading="advLoading === 'cuped'"
            @click="loadAdv('cuped')"
          >
            {{ t('ab.advCuped') }}
          </el-button>
          <el-button
            size="small"
            :loading="advLoading === 'diag'"
            @click="loadAdv('diag')"
          >
            {{ t('ab.advDiagnostics') }}
          </el-button>
        </div>
        <div
          v-if="advError"
          class="adv-error"
        >
          {{ t('ab.advFailed') }}：{{ advError }}
        </div>
        <el-descriptions
          v-if="advResult"
          :column="1"
          border
          size="small"
          class="adv-result"
        >
          <el-descriptions-item
            v-for="(val, key) in advResult"
            :key="key"
            :label="String(key)"
          >
            <span v-if="val === null || val === undefined || val === ''">-</span>
            <span v-else-if="typeof val === 'object'">{{ JSON.stringify(val) }}</span>
            <span v-else>{{ val }}</span>
          </el-descriptions-item>
        </el-descriptions>
        <div
          v-else-if="!advLoading"
          class="adv-empty"
        >
          {{ t('ab.advEmpty') }}
        </div>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, reactive, computed, onMounted, onActivated, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  getExperiments,
  createExperiment,
  updateExperiment,
  deleteExperiment,
  startExperiment,
  pauseExperiment,
  getExperimentDetail,
  getExperimentResults,
} from '@/api/abExperiment.js'
import {
  getExperimentWithStats,
  getExperimentDiagnostics,
  getExperimentWithCUPED,
  sequentialTest,
  bayesianTest,
} from '@/api/abExperimentPlus.js'

const { t } = useI18n()

const experiments = ref([])
const loading = ref(false)
const statusFilter = ref('')
const searchKeyword = ref('')
const createDialogVisible = ref(false)
const detailDialogVisible = ref(false)
const editingId = ref(null)
const submitting = ref(false)
const detailData = ref(null)
const results = ref([])
const resultsLoading = ref(false)
const page = ref(1)
const pageSize = 20
const missingVariants = ref(false)
let listVersion = 0
let editorVersion = 0
let resultsVersion = 0
let analysisVersion = 0

const stats = reactive({ running: '—', completed: '—', winner: '—', totalUsers: '—' })

const advLoading = ref('')
const advResult = ref(null)
const advError = ref('')

const createForm = reactive({
  name: '',
  source_type: '',
  source_id: '',
  description: '',
  traffic_split: 50,
  start_date: null,
  end_date: null,
  variants: [
    { name: 'A', is_control: true, weight: 50 },
    { name: 'B', is_control: false, weight: 50 },
  ],
})

const filteredExperiments = computed(() => {
  return experiments.value.filter((e) => {
    if (statusFilter.value && e.status !== statusFilter.value) return false
    if (searchKeyword.value && !(e.name || '').toLowerCase().includes(searchKeyword.value.trim().toLowerCase())) return false
    return true
  })
})

const visibleExperiments = computed(() => filteredExperiments.value.slice((page.value - 1) * pageSize, page.value * pageSize))

watch([statusFilter, searchKeyword], handleSearch)

function computeStats() {
  stats.running = experiments.value.filter((e) => e.status === 'running').length
  stats.completed = experiments.value.filter((e) => e.status === 'completed').length
  stats.winner = experiments.value.length ? '—' : 0
  stats.totalUsers = experiments.value.length ? '—' : 0
}

async function refreshData() {
  const version = ++listVersion
  loading.value = true
  try {
    const byId = new Map()
    let requestedPage = 1
    while (true) {
      const res = await getExperiments({ page: requestedPage, page_size: 100 })
      if (version !== listVersion) return
      const rows = res?.list ?? res?.data ?? []
      const previousSize = byId.size
      for (const row of rows) byId.set(row.id, row)
      if (byId.size >= Number(res?.total ?? rows.length)) break
      if (previousSize === byId.size) throw new Error('实验列表不完整，请刷新重试')
      requestedPage += 1
    }
    experiments.value = [...byId.values()]
    page.value = Math.min(page.value, Math.max(1, Math.ceil(filteredExperiments.value.length / pageSize)))
    computeStats()
  } catch (e) {
    if (version === listVersion) ElMessage.error('加载失败：' + (e && e.message ? e.message : ''))
  } finally {
    if (version === listVersion) loading.value = false
  }
}

function handleSearch() {
  page.value = 1
}
function handleReset() {
  page.value = 1
  statusFilter.value = ''
  searchKeyword.value = ''
}

function statusTagType(status) {
  if (status === 'running') return 'success'
  if (status === 'paused') return 'warning'
  if (status === 'completed') return 'info'
  return 'info'
}
function statusLabel(status) {
  if (status === 'running') return t('ab.statusRunning')
  if (status === 'paused') return t('ab.statusPaused')
  if (status === 'completed') return t('ab.statusCompleted')
  if (status === 'draft') return t('ab.statusDraft')
  return status || '-'
}

const businessDate = new Intl.DateTimeFormat('sv-SE', { timeZone: 'Asia/Shanghai' })
function fmtDate(value) {
  if (!value) return '-'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? '-' : businessDate.format(date)
}

function addVariant() {
  createForm.variants.push({ name: '', is_control: false, weight: 50 })
}
function removeVariant(idx) {
  if (createForm.variants.length <= 2) return
  createForm.variants.splice(idx, 1)
  createForm.variants[0].is_control = true
}

function resetForm() {
  missingVariants.value = false
  createForm.name = ''
  createForm.source_type = ''
  createForm.source_id = ''
  createForm.description = ''
  createForm.traffic_split = 50
  createForm.start_date = null
  createForm.end_date = null
  createForm.variants = [
    { name: 'A', is_control: true, weight: 50 },
    { name: 'B', is_control: false, weight: 50 },
  ]
}

function showCreateDialog() {
  editorVersion += 1
  editingId.value = null
  resetForm()
  createDialogVisible.value = true
}

async function showEditDialog(row) {
  if (row.status !== 'draft') return
  const version = ++editorVersion
  try {
    const detail = await getExperimentDetail(row.id)
    if (version !== editorVersion) return
    if (detail?.id !== row.id || detail.status !== 'draft') throw new Error('实验状态已变化，请刷新列表')
    resetForm()
    editingId.value = row.id
    createForm.name = detail.name || ''
    createForm.source_type = detail.source_type || ''
    createForm.source_id = detail.source_id || ''
    createForm.description = detail.description || ''
    createForm.traffic_split = detail.traffic_split ?? 50
    createForm.start_date = detail.start_date ? fmtDate(detail.start_date) : null
    createForm.end_date = detail.end_date ? fmtDate(detail.end_date) : null
    missingVariants.value = !Array.isArray(detail.variants) || !detail.variants.length
    createForm.variants = missingVariants.value ? [] : detail.variants.map(variant => ({
      name: variant.name,
      weight: variant.weight,
      is_control: variant.is_control,
      config: typeof variant.config === 'string' ? JSON.parse(variant.config || 'null') : variant.config
    }))
    createDialogVisible.value = true
  } catch (e) {
    if (version === editorVersion) ElMessage.error('加载详情失败：' + (e && e.message ? e.message : ''))
  }
}

function buildPayload() {
  return {
    name: createForm.name.trim(),
    source_type: createForm.source_type,
    source_id: createForm.source_id.trim(),
    description: createForm.description,
    traffic_split: createForm.traffic_split || 0,
    start_date: createForm.start_date || null,
    end_date: createForm.end_date || null,
    variants: createForm.variants.map((v) => ({
      name: v.name.trim(),
      config: v.config,
      is_control: !!v.is_control,
      weight: v.weight || 0,
    })),
  }
}

async function submitForm() {
  if (missingVariants.value || submitting.value) return
  if (!createForm.name.trim()) return ElMessage.warning(t('ab.experimentNamePlaceholder'))
  if (!createForm.source_type) return ElMessage.warning(t('ab.sourceTypePlaceholder'))
  if (!createForm.source_id.trim()) return ElMessage.warning(t('ab.sourceIdPlaceholder'))
  if (createForm.start_date && createForm.end_date && createForm.start_date > createForm.end_date) {
    return ElMessage.warning('结束日期不能早于开始日期')
  }
  const names = createForm.variants.map(variant => variant.name?.trim())
  if (names.length < 2 || names.some(name => !name) || new Set(names).size !== names.length) {
    return ElMessage.warning('请填写至少两个名称不同的变体')
  }
  if (createForm.variants.some(variant => !Number.isInteger(variant.weight) || variant.weight <= 0)) {
    return ElMessage.warning('变体权重必须为正整数')
  }
  const version = editorVersion
  submitting.value = true
  try {
    const payload = buildPayload()
    const id = editingId.value
    const saved = id ? await updateExperiment(id, payload) : await createExperiment(payload)
    const dateMismatch = ['start_date', 'end_date'].some(field => {
      const actual = saved?.[field] ? fmtDate(saved[field]) : null
      return actual !== payload[field]
    })
    if (dateMismatch) {
      ElMessage.warning('实验已保存，日期与提交内容不符，请核对列表中的日期')
    } else {
      ElMessage.success(t(id ? 'common.updateSuccess' : 'common.createSuccess'))
    }
    if (version === editorVersion) createDialogVisible.value = false
    await refreshData()
  } catch (e) {
    ElMessage.error('保存失败：' + (e && e.message ? e.message : ''))
  } finally {
    submitting.value = false
  }
}

async function handleStart(row) {
  try {
    await startExperiment(row.id)
    ElMessage.success(t('common.operationSuccess'))
    await refreshData()
  } catch (e) {
    ElMessage.error('操作失败：' + (e && e.message ? e.message : ''))
  }
}

async function handlePause(row) {
  try {
    await pauseExperiment(row.id)
    ElMessage.success(t('common.operationSuccess'))
    await refreshData()
  } catch (e) {
    ElMessage.error('操作失败：' + (e && e.message ? e.message : ''))
  }
}

async function handleDelete(row) {
  try {
    await ElMessageBox.confirm(t('common.confirmDelete'), t('common.warning'), {
      type: 'warning',
      confirmButtonText: t('common.confirm'),
      cancelButtonText: t('common.cancel'),
    })
  } catch {
    return
  }
  try {
    await deleteExperiment(row.id)
    ElMessage.success(t('common.deleteSuccess'))
    await refreshData()
  } catch (e) {
    ElMessage.error('删除失败：' + (e && e.message ? e.message : ''))
  }
}

async function showDetail(row) {
  editorVersion += 1
  analysisVersion += 1
  const version = ++resultsVersion
  detailData.value = row
  detailDialogVisible.value = true
  resultsLoading.value = true
  results.value = []
  advResult.value = null
  advError.value = ''
  advLoading.value = ''
  try {
    const res = await getExperimentResults(row.id)
    if (version === resultsVersion) results.value = Array.isArray(res) ? res : (res?.list || [])
  } catch (error) {
    if (version === resultsVersion) ElMessage.error(error.message || t('ab.advFailed'))
  } finally {
    if (version === resultsVersion) resultsLoading.value = false
  }
}

async function loadAdv(kind) {
  if (!detailData.value) return
  const version = ++analysisVersion
  advLoading.value = kind
  advError.value = ''
  advResult.value = null
  const id = detailData.value.id
  try {
    let res
    if (kind === 'stats') res = await getExperimentWithStats(id)
    else if (kind === 'bayes') res = await bayesianTest(id)
    else if (kind === 'seq') res = await sequentialTest(id)
    else if (kind === 'cuped') res = await getExperimentWithCUPED(id)
    else if (kind === 'diag') res = await getExperimentDiagnostics(id)
    if (version === analysisVersion) advResult.value = res || {}
  } catch (e) {
    if (version === analysisVersion) advError.value = e && e.message ? e.message : String(e)
  } finally {
    if (version === analysisVersion) advLoading.value = ''
  }
}

onMounted(() => {
  refreshData()
})

onActivated(() => {
  if (!loading.value) refreshData()
})
</script>

<style scoped>
.filter-container { margin-bottom: 16px; }
.stats-row { display: flex; gap: 16px; margin-bottom: 16px; }
.stat-card {
  flex: 1;
  background: #f5f7fa;
  border-radius: 8px;
  padding: 16px;
  text-align: center;
}
.stat-value { font-size: 28px; font-weight: 600; color: #409eff; }
.stat-label { font-size: 13px; color: #909399; margin-top: 4px; }
.source-id { color: #909399; margin-left: 6px; font-size: 12px; }
.variants { display: flex; flex-direction: column; gap: 8px; }
.variant-row { display: flex; align-items: center; gap: 12px; }
.results-title { font-weight: 600; margin: 16px 0 8px; }
.adv-actions { display: flex; flex-wrap: wrap; gap: 4px; margin-bottom: 8px; }
.adv-result { margin-top: 8px; }
.adv-empty { color: #909399; font-size: 13px; }
.adv-error { color: #f56c6c; font-size: 13px; margin-bottom: 8px; }
</style>
