<template>
  <div class="custom-report-page">
    <el-card class="header-card">
      <div>
        <h2>{{ $t('自定义报表') }}</h2>
        <p class="subtitle">
          {{ $t('自定义维度、指标生成专属业务报表') }}
        </p>
      </div>
      <el-button
        type="primary"
        @click="showCreateDialog"
      >
        <el-icon><Plus /></el-icon>
        {{ $t('新建报表') }}
      </el-button>
    </el-card>

    <el-card>
      <el-table
        v-loading="loading"
        :data="reports"
        stripe
      >
        <el-table-column
          prop="name"
          :label="$t('报表名称')"
          min-width="180"
        />
        <el-table-column
          prop="data_source"
          label="数据源"
          width="120"
        >
          <template #default="{ row }">
            <el-tag>{{ dataSourceLabel(row.data_source) }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="chart_type"
          label="图表类型"
          width="110"
        >
          <template #default="{ row }">
            <el-tag type="info">
              {{ chartTypeLabel(row.chart_type) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="维度"
          min-width="200"
        >
          <template #default="{ row }">
            <el-tag
              v-for="d in parseDimensions(row.dimensions)"
              :key="d.field"
              class="tag-item"
              size="small"
            >
              {{ d.label }}
            </el-tag>
            <span
              v-if="!parseDimensions(row.dimensions).length"
              class="muted"
            >-</span>
          </template>
        </el-table-column>
        <el-table-column
          label="指标"
          min-width="200"
        >
          <template #default="{ row }">
            <el-tag
              v-for="m in parseMetrics(row.metrics)"
              :key="m.field"
              class="tag-item"
              size="small"
              type="warning"
            >
              {{ m.label }}
            </el-tag>
            <span
              v-if="!parseMetrics(row.metrics).length"
              class="muted"
            >-</span>
          </template>
        </el-table-column>
        <el-table-column
          prop="created_by"
          label="创建人"
          width="90"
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
          width="300"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              :disabled="row.data_source === 'orders'"
              @click="viewReport(row)"
            >
              查看
            </el-button>
            <el-button
              link
              type="primary"
              :disabled="row.data_source === 'orders'"
              @click="exportReport(row)"
            >
              导出
            </el-button>
            <el-button
              link
              type="primary"
              @click="editReport(row)"
            >
              编辑
            </el-button>
            <el-button
              link
              type="danger"
              @click="deleteReport(row)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>
      <el-pagination
        v-if="total > pageSize || page > 1"
        v-model:current-page="page"
        :total="total"
        :page-size="pageSize"
        layout="total, prev, pager, next"
        @current-change="refreshData"
      />
    </el-card>

    <el-dialog
      v-model="dialogVisible"
      :title="dialogTitle"
      width="820px"
      destroy-on-close
      :close-on-click-modal="!submitting"
      :close-on-press-escape="!submitting"
      :show-close="!submitting"
      @open="formRef?.clearValidate()"
    >
      <el-form
        ref="formRef"
        :model="form"
        :rules="formRules"
        :disabled="submitting"
        label-width="110px"
        @submit.prevent
      >
        <el-form-item
          label="报表名称"
          prop="name"
        >
          <el-input
            v-model.trim="form.name"
            maxlength="100"
            placeholder="请输入报表名称"
          />
        </el-form-item>
        <el-form-item
          label="数据源"
          prop="dataSource"
        >
          <el-select
            v-model="form.dataSource"
            style="width: 100%"
            @change="resetSourceFields"
          >
            <el-option
              label="会话数据"
              value="sessions"
            />
            <el-option
              label="消息数据"
              value="messages"
            />
            <el-option
              label="订单数据"
              value="orders"
              disabled
            />
            <el-option
              label="线索数据"
              value="clues"
            />
            <el-option
              label="用户数据"
              value="users"
            />
            <el-option
              label="RFM 数据"
              value="rfm"
            />
            <el-option
              label="客服数据"
              value="agents"
            />
          </el-select>
        </el-form-item>
        <el-form-item
          label="图表类型"
          prop="chartType"
        >
          <el-select
            v-model="form.chartType"
            style="width: 100%"
          >
            <el-option
              label="表格"
              value="table"
            />
            <el-option
              label="折线图"
              value="line"
            />
            <el-option
              label="柱状图"
              value="bar"
            />
            <el-option
              label="饼图"
              value="pie"
            />
            <el-option
              label="面积图"
              value="area"
            />
            <el-option
              label="卡片"
              value="card"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="reportText('dimension')">
          <el-select
            v-model="form.dimensions"
            multiple
            :multiple-limit="1"
            style="width: 100%"
            placeholder="请选择维度"
          >
            <el-option
              v-for="field in sourceFields.dimensions"
              :key="field"
              :label="fieldLabel(field)"
              :value="field"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="reportText('metric')">
          <el-select
            v-model="form.metrics"
            multiple
            :multiple-limit="sourceFields.metrics.length"
            style="width: 100%"
            placeholder="请选择指标"
          >
            <el-option
              v-for="field in sourceFields.metrics"
              :key="field"
              :label="fieldLabel(field)"
              :value="field"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="筛选条件">
          <div class="filters">
            <div
              v-for="(f, idx) in form.filters"
              :key="idx"
              class="filter-row"
            >
              <el-select
                v-model="f.field"
                placeholder="字段"
                style="width: 140px"
                @change="f.operator = 'eq'; f.value = ''"
              >
                <el-option
                  v-for="field in sourceFields.filters"
                  :key="field"
                  :label="fieldLabel(field)"
                  :value="field"
                />
              </el-select>
              <el-select
                v-model="f.operator"
                style="width: 110px"
              >
                <el-option
                  label="等于"
                  value="eq"
                />
                <el-option
                  label="不等于"
                  value="ne"
                />
                <el-option
                  label="大于"
                  value="gt"
                />
                <el-option
                  label="小于"
                  value="lt"
                />
                <el-option
                  label="包含"
                  value="like"
                  :disabled="!supportsLike(f.field)"
                />
              </el-select>
              <el-input
                v-model="f.value"
                placeholder="值"
                style="width: 140px"
              />
              <el-button
                type="danger"
                text
                @click="removeFilter(idx)"
              >
                移除
              </el-button>
            </div>
            <el-button
              :disabled="!sourceFields.filters.length"
              @click="addFilter"
            >
              + 添加筛选
            </el-button>
          </div>
        </el-form-item>
        <el-form-item label="备注">
          <el-input
            v-model="form.description"
            maxlength="500"
            type="textarea"
            :rows="2"
          />
        </el-form-item>
        <el-form-item label="公开">
          <el-switch v-model="form.isPublic" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button
          :disabled="submitting"
          @click="dialogVisible = false"
        >
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="submitting"
          @click="submitForm"
        >
          确定
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="viewDialogVisible"
      :title="`查看报表: ${currentReportName}`"
      width="1000px"
    >
      <el-table
        v-loading="viewLoading"
        :data="reportData"
        stripe
        border
        max-height="500px"
      >
        <el-table-column
          v-for="col in reportColumns"
          :key="col.key"
          :prop="col.key"
          :label="col.label"
          :min-width="col.minWidth"
          show-overflow-tooltip
        />
        <template #empty>
          <el-empty description="暂无报表数据" />
        </template>
      </el-table>
      <template #footer>
        <el-button @click="viewDialogVisible = false">
          关闭
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import i18n from '@/i18n'
import { computed, ref, onMounted, onActivated, onDeactivated } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus } from '@element-plus/icons-vue'
import { toList } from '@/utils/list.js'
import {
  getCustomReports,
  createCustomReport,
  updateCustomReport,
  deleteCustomReport,
  exportCustomReport,
  queryReportData,
} from '@/api/customReport.js'
import { fmtTime } from '@/utils/time'
import { isUserReportedError } from '@/utils/errorReporting'

const { t } = useI18n({ useScope: 'global' })
const { t: reportText } = useI18n({ useScope: 'local', messages: {
  zh: { dimension: () => '维度', metric: () => '指标', is_group: () => '是否群聊', handler_type: () => '处理者类型', avg_response_time: () => '平均响应时间' },
  en: { dimension: () => 'Dimension', metric: () => 'Metrics', is_group: () => 'Group chat', handler_type: () => 'Handler type', avg_response_time: () => 'Average response time' },
  ja: { dimension: () => 'ディメンション', metric: () => '指標', is_group: () => 'グループチャット', handler_type: () => '担当者の種類', avg_response_time: () => '平均応答時間' },
  ar: { dimension: () => 'البُعد', metric: () => 'المقاييس', is_group: () => 'دردشة جماعية', handler_type: () => 'نوع المعالج', avg_response_time: () => 'متوسط وقت الاستجابة' },
  es: { dimension: () => 'Dimensión', metric: () => 'Métricas', is_group: () => 'Chat grupal', handler_type: () => 'Tipo de responsable', avg_response_time: () => 'Tiempo medio de respuesta' },
  fr: { dimension: () => 'Dimension', metric: () => 'Indicateurs', is_group: () => 'Discussion de groupe', handler_type: () => 'Type de responsable', avg_response_time: () => 'Temps de réponse moyen' },
  de: { dimension: () => 'Dimension', metric: () => 'Kennzahlen', is_group: () => 'Gruppenchat', handler_type: () => 'Bearbeitertyp', avg_response_time: () => 'Durchschnittliche Antwortzeit' },
  ru: { dimension: () => 'Измерение', metric: () => 'Показатели', is_group: () => 'Групповой чат', handler_type: () => 'Тип обработчика', avg_response_time: () => 'Среднее время ответа' },
  pt: { dimension: () => 'Dimensão', metric: () => 'Métricas', is_group: () => 'Conversa em grupo', handler_type: () => 'Tipo de responsável', avg_response_time: () => 'Tempo médio de resposta' }
} })

const reportFields = {
  clues: { dimensions: ['type', 'is_verify', 'level', 'is_group'], metrics: ['count'], filters: ['type', 'is_verify', 'level', 'is_group'] },
  sessions: { dimensions: ['date', 'agent_name', 'group_code', 'status'], metrics: ['session_count', 'message_count'], filters: ['status', 'agent_name', 'group_code', 'handler_type'] },
  messages: { dimensions: ['date', 'group_code', 'msg_type'], metrics: ['message_count'], filters: ['group_code', 'status'] },
  users: { dimensions: ['date', 'churn_risk'], metrics: ['count'], filters: ['churn_risk'] },
  rfm: { dimensions: ['layer'], metrics: ['user_count'], filters: [] },
  agents: { dimensions: ['agent_name'], metrics: ['session_count', 'avg_response_time'], filters: [] }
}
const fieldLabels = {
  date: 'customReport.dimension.date', source: 'customReport.dimension.source', group_code: 'customReport.dimension.group_code',
  region: 'customReport.dimension.region', user_type: 'customReport.dimension.userType', count: 'customReport.metric.count',
  amount: 'customReport.metric.amount', conversion: 'customReport.metric.conversion', click_rate: 'customReport.metric.clickRate',
  open_rate: 'customReport.metric.openRate', agent_name: '客服', type: '线索类型', status: '状态', is_verify: 'knowledge.crawlerSource.verified',
  layer: '用户分层 RFM', churn_risk: '流失风险', content_type: '消息类型', msg_type: '消息类型', level: 'notifications.level',
  created_at: 'customReport.dimension.date',
  session_count: '会话', message_count: '消息数', clue_count: 'customReport.metric.count', user_count: 'customReport.metric.count'
}
function fieldLabel(field) {
  if (Object.hasOwn(fieldLabels, field)) return t(fieldLabels[field])
  if (['is_group', 'handler_type', 'avg_response_time'].includes(field)) return reportText(field)
  return field
}
const supportsLike = field => !['type', 'is_verify', 'is_group'].includes(field)
const DS_LABELS = {
  sessions: '会话数据', messages: '消息数据', orders: '订单数据', clues: '线索数据',
  users: '用户数据', rfm: 'RFM 数据', agents: '客服数据',
}
const CT_LABELS = { table: '表格', line: '折线图', bar: '柱状图', pie: '饼图', area: '面积图', card: '卡片' }

const loading = ref(false)
const reports = ref([])
const page = ref(1)
const pageSize = 20
const total = ref(0)
let listVersion = 0
let viewVersion = 0
const dialogVisible = ref(false)
const dialogTitle = ref('新建报表')
const submitting = ref(false)
const formRef = ref()
const viewDialogVisible = ref(false)
const viewLoading = ref(false)
const currentReportName = ref('')
const reportData = ref([])
const reportColumns = ref([])

const form = ref(emptyForm())
const sourceFields = computed(() => Object.hasOwn(reportFields, form.value.dataSource)
  ? reportFields[form.value.dataSource] : { dimensions: [], metrics: [], filters: [] })

function resetSourceFields() {
  form.value.originalColumns = []
  form.value.filters = []
  form.value.dimensions = form.value.dataSource === 'rfm' || form.value.dataSource === 'agents' ? [...sourceFields.value.dimensions] : []
  form.value.metrics = form.value.dataSource === 'agents' ? [...sourceFields.value.metrics] : []
}

function emptyForm() {
  return {
    id: 0,
    name: '',
    dataSource: 'clues',
    chartType: 'table',
    chartConfig: null,
    originalColumns: [],
    dimensions: [],
    metrics: [],
    filters: [],
    description: '',
    isPublic: true,
  }
}

const formRules = {
  name: [{ required: true, whitespace: true, message: i18n.global.t('请输入报表名称'), trigger: 'blur' }],
  dataSource: [{ required: true, message: i18n.global.t('请选择数据源'), trigger: 'change' }],
  chartType: [{ required: true, message: i18n.global.t('请选择图表类型'), trigger: 'change' }],
}

const dataSourceLabel = (v) => DS_LABELS[v] || v || '-'
const chartTypeLabel = (v) => CT_LABELS[v] || v || '-'
const parseDimensions = (raw) => safeParseArray(raw).map(item => {
  const field = typeof item === 'string' ? item : item.field
  return { ...(typeof item === 'object' ? item : {}), field, label: item.label || fieldLabel(field) }
}).filter(item => item.field)
const parseMetrics = parseDimensions
function safeParseArray(raw) {
  try {
    const parsed = typeof raw === 'string' ? JSON.parse(raw) : raw
    return Array.isArray(parsed) ? parsed.filter(Boolean) : []
  } catch { return [] }
}

const refreshData = async () => {
  const version = ++listVersion
  loading.value = true
  try {
    const res = await getCustomReports({ page: page.value, page_size: pageSize })
    if (version !== listVersion) return
    const result = res?.data ?? res
    reports.value = toList(result)
    total.value = Number(result?.total ?? reports.value.length)
    const lastPage = Math.max(1, Math.ceil(total.value / pageSize))
    if (page.value > lastPage) {
      page.value = lastPage
      return refreshData()
    }
  } catch (e) {
    if (version !== listVersion) return
    reports.value = []
    total.value = 0
    page.value = 1
    if (!isUserReportedError(e)) ElMessage.error(t('加载失败'))
  } finally {
    if (version === listVersion) loading.value = false
  }
}

const showCreateDialog = () => {
  form.value = emptyForm()
  dialogTitle.value = '新建报表'
  dialogVisible.value = true
}

const addFilter = () => form.value.filters.push({ field: '', operator: 'eq', value: '' })
const removeFilter = (idx) => form.value.filters.splice(idx, 1)

function columnOption(field, source) {
  if (field === 'created_at') return 'date'
  if (source === 'messages' && field === 'content_type') return 'msg_type'
  if (source === 'messages' && field === 'count') return 'message_count'
  if (source === 'clues' && field === 'clue_count') return 'count'
  if (source === 'users' && field === 'user_count') return 'count'
  return field
}

const editReport = (row) => {
  const dimensions = parseDimensions(row.dimensions)
  const metrics = parseMetrics(row.metrics)
  let chartConfig = row.chart_config || null
  try {
    if (typeof chartConfig === 'string') chartConfig = JSON.parse(chartConfig)
    if (chartConfig !== null && (typeof chartConfig !== 'object' || Array.isArray(chartConfig))) throw new Error('invalid_chart_config')
  } catch {
    ElMessage.error(t('加载失败'))
    return
  }
  form.value = {
    id: row.id,
    name: row.name || '',
    dataSource: row.data_source || 'clues',
    chartType: row.chart_type || 'table',
    chartConfig,
    originalColumns: [...dimensions, ...metrics],
    dimensions: dimensions.map(column => columnOption(column.field, row.data_source)),
    metrics: metrics.map(column => columnOption(column.field, row.data_source)),
    filters: safeParseArray(row.filters).map((f) => ({ field: f.field || '', operator: f.operator || 'eq', value: f.value != null ? String(f.value) : '' })),
    description: row.description || '',
    isPublic: !!row.is_public,
  }
  dialogTitle.value = '编辑报表'
  dialogVisible.value = true
}

const buildPayload = () => {
  const originalColumn = field => form.value.originalColumns.find(column => columnOption(column.field, form.value.dataSource) === field)
  const dimensions = form.value.dimensions.map(field => ({
    field, label: fieldLabel(field), data_type: field === 'date' ? 'date' : 'string', group_by: true, ...originalColumn(field)
  }))
  const metrics = form.value.metrics.map(field => ({
    field, label: fieldLabel(field), data_type: 'number',
    agg_func: field === 'avg_response_time' ? 'avg' : field === 'message_count' && form.value.dataSource === 'sessions' ? 'sum' : 'count',
    ...originalColumn(field)
  }))
  const filters = form.value.filters.map(filter => ({ ...filter, value: filter.value.trim() }))
  return {
    name: form.value.name.trim(),
    description: form.value.description,
    data_source: form.value.dataSource,
    chart_type: form.value.chartType,
    chart_config: form.value.chartConfig,
    dimensions,
    metrics,
    filters,
    is_public: form.value.isPublic,
  }
}

function validFilter(filter) {
  if (!sourceFields.value.filters.includes(filter.field) || !filter.value.trim()) return false
  if (!['eq', 'ne', 'gt', 'lt', 'like'].includes(filter.operator)) return false
  if (filter.operator === 'like' && !supportsLike(filter.field)) return false
  if (filter.field === 'is_group') return /^(true|false)$/i.test(filter.value.trim())
  if (['type', 'is_verify'].includes(filter.field)) return /^\d+$/.test(filter.value.trim())
  return true
}

const submitForm = async () => {
  if (!formRef.value || submitting.value) return
  const draft = form.value
  await formRef.value.validate(async (valid) => {
    if (!valid || submitting.value || !dialogVisible.value || draft !== form.value) return
    const { dimensions, metrics, filters, dataSource } = form.value
    const allowed = sourceFields.value
    if (!allowed.dimensions.length || dimensions.length > 1 || dimensions.some(field => !allowed.dimensions.includes(field)) ||
        (!metrics.length && ['sessions', 'rfm'].includes(dataSource)) || metrics.length > allowed.metrics.length || metrics.some(field => !allowed.metrics.includes(field)) ||
        (dataSource === 'rfm' && !dimensions.length) ||
        !filters.every(validFilter)) {
      ElMessage.warning(t('请完善必填项后再提交'))
      return
    }
    submitting.value = true
    try {
      const payload = buildPayload()
      if (form.value.id) {
        await updateCustomReport(form.value.id, payload)
      } else {
        await createCustomReport(payload)
        page.value = 1
      }
      ElMessage.success(i18n.global.t('操作成功'))
      dialogVisible.value = false
      await refreshData()
    } catch (e) {
      if (!isUserReportedError(e)) ElMessage.error(t('操作失败') + '：' + (e?.message || ''))
    } finally {
      submitting.value = false
    }
  })
}

const viewReport = async (row) => {
  const version = ++viewVersion
  currentReportName.value = row.name
  viewDialogVisible.value = true
  viewLoading.value = true
  reportData.value = []
  reportColumns.value = []
  try {
    const res = await queryReportData(row.id)
    if (version !== viewVersion || !viewDialogVisible.value) return
    const payload = Array.isArray(res?.data) ? res : res?.data ?? res
    const rows = Array.isArray(payload) ? payload : (payload?.data || [])
    if (rows.length) {
      const keys = Object.keys(rows[0])
      reportColumns.value = keys.map((k) => ({ key: k, label: fieldLabel(k), minWidth: 120 }))
      reportData.value = rows
    } else if (payload && payload.dimensions) {
      reportColumns.value = (payload.dimensions || []).map((d) => ({ key: d, label: fieldLabel(d), minWidth: 120 }))
    }
  } catch (e) {
    if (version === viewVersion && viewDialogVisible.value && !isUserReportedError(e)) ElMessage.error(i18n.global.t('获取报表数据失败') + '：' + (e?.message || ''))
  } finally {
    if (version === viewVersion) viewLoading.value = false
  }
}

const exportReport = async (row) => {
  try {
    const res = await exportCustomReport(row.id)
    const payload = res?.data ?? res
    const rows = Array.isArray(payload) ? payload : (payload && payload.data) || []
    if (!rows.length) {
      ElMessage.warning('没有可导出的数据')
      return
    }
    downloadCsv(`${row.name || 'report'}.csv`, rows)
    ElMessage.success(`导出成功，共 ${rows.length} 行`)
  } catch (e) {
    ElMessage.error('导出失败：' + (e && e.message ? e.message : ''))
  }
}

const downloadCsv = (filename, rows) => {
  const keys = Object.keys(rows[0] || {})
  if (!keys.length) return
  const esc = (v) => `"${String(v ?? '').replace(/"/g, '""')}"`
  const header = keys.map((k) => esc(fieldLabel(k))).join(',')
  const body = rows.map((r) => keys.map((k) => esc(r[k])).join(',')).join('\n')
  const blob = new Blob([`\ufeff${header}\n${body}`], { type: 'text/csv;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.click()
  URL.revokeObjectURL(url)
}

const deleteReport = async (row) => {
  try {
    await ElMessageBox.confirm(`确定删除报表 "${row.name}"？`, '确认', { type: 'warning' })
    await deleteCustomReport(row.id)
    ElMessage.success(i18n.global.t('删除成功'))
    await refreshData()
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error(i18n.global.t('删除失败'))
  }
}

let needsRefresh = false
onMounted(refreshData)
onDeactivated(() => { needsRefresh = true })
onActivated(() => {
  if (needsRefresh) refreshData()
  needsRefresh = false
})
</script>

<style scoped lang="scss">
.custom-report-page { padding: 20px; }
.header-card {
  margin-bottom: 20px;
  :deep(.el-card__body) { display: flex; justify-content: space-between; align-items: center; }
  h2 { margin: 0 0 8px 0; }
  .subtitle { color: #909399; margin: 0; }
}
.tag-item { margin-right: 6px; }
.muted { color: #c0c4cc; }
.filters { display: flex; flex-direction: column; gap: 8px; }
.filter-row { display: flex; align-items: center; gap: 8px; }
</style>
