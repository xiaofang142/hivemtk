<template>
  <div class="rag-eval">
    <el-row
      :gutter="16"
      class="stats-row"
    >
      <el-col :span="6">
        <el-card class="stat-card">
          <div class="stat-label">
            Recall@5
          </div>
          <div class="stat-value">
            {{ formatRunMetric(latestRun, 'recall5') }}
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card class="stat-card">
          <div class="stat-label">
            MRR
          </div>
          <div class="stat-value">
            {{ formatRunMetric(latestRun, 'mrr') }}
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card class="stat-card">
          <div class="stat-label">
            NDCG@5
          </div>
          <div class="stat-value">
            {{ formatRunMetric(latestRun, 'ndcg5') }}
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card class="stat-card">
          <div class="stat-label">
            评估集
          </div>
          <div class="stat-value">
            {{ latestRun?.eval_set_size || 0 }}
          </div>
        </el-card>
      </el-col>
    </el-row>

    <el-card>
      <template #header>
        <div class="card-header">
          <div class="header-title">
            <span>评估集管理</span>
            <span class="header-hint">CSV/JSONL 需包含 question,answer 两列；表格仅显示最近 20 次评测</span>
          </div>
          <div>
            <el-upload
              :auto-upload="false"
              :on-change="onUpload"
              accept=".csv,.jsonl"
            >
              <el-button>上传评估集（CSV/JSONL）</el-button>
            </el-upload>
            <el-button
              type="primary"
              @click="runEval"
            >
              运行评估
            </el-button>
          </div>
        </div>
      </template>
      <el-table
        v-loading="loading"
        :data="recentRuns"
      >
        <el-table-column
          prop="id"
          label="Run ID"
          width="100"
        />
        <el-table-column
          label="状态"
          width="100"
        >
          <template #default="{ row }">
            <el-tag
              :type="statusTag(row.status)"
              size="small"
            >
              {{ statusText(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="命中/总数"
          width="110"
        >
          <template #default="{ row }">
            {{ row.total > 0 ? `${row.hit}/${row.total}` : '-' }}
          </template>
        </el-table-column>
        <el-table-column
          label="Recall@5"
          width="100"
        >
          <template #default="{ row }">
            {{ formatRunMetric(row, 'recall5') }}
          </template>
        </el-table-column>
        <el-table-column
          label="MRR"
          width="100"
        >
          <template #default="{ row }">
            {{ formatRunMetric(row, 'mrr') }}
          </template>
        </el-table-column>
        <el-table-column
          label="NDCG@5"
          width="100"
        >
          <template #default="{ row }">
            {{ formatRunMetric(row, 'ndcg5') }}
          </template>
        </el-table-column>
        <el-table-column
          prop="created_at"
          label="时间"
          width="180"
        >
          <template #default="{ row }">
            {{ fmtTime(row.created_at) }}
          </template>
        </el-table-column>
        <el-table-column
          label="操作"
          width="120"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              :disabled="!hasMeasuredRun(row) || !hasMeasuredRun(latestRun)"
              @click="compareWith(row)"
            >
              对比当前
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-card class="chart-card">
      <template #header>
        <span>指标趋势</span>
      </template>
      <div
        ref="chartRef"
        class="chart"
      />
    </el-card>
  </div>
</template>

<script setup>
import { ref, onMounted, onBeforeUnmount } from 'vue';
import { ElMessage, ElMessageBox } from 'element-plus'
import { safeInit } from '@/utils/echarts'
import { http } from '@/utils/request'
import { fmtTime } from '@/utils/time'
import { isUserReportedError } from '@/utils/errorReporting'

const latestRun = ref(null)
const recentRuns = ref([])
const loading = ref(false)
const chartRef = ref()

const STATUS_TEXT = { running: '进行中', completed: '完成', failed: '失败' }
const STATUS_TAG = { running: 'warning', completed: 'success', failed: 'danger' }
const statusText = (s) => STATUS_TEXT[s] || s || '-'
const statusTag = (s) => STATUS_TAG[s] || 'info'

function hasMeasuredRun(run) {
  return run?.status === 'completed' && run.total > 0 &&
    ['recall5', 'mrr', 'ndcg5'].every(field => Number.isFinite(run[field]) && run[field] >= 0 && run[field] <= 1)
}

function formatRunMetric(run, field) {
  return hasMeasuredRun(run) ? run[field].toFixed(3) : '—'
}

async function load() {
  loading.value = true
  try {
    const [s, runs] = await Promise.all([
      http.get('/api/rag/eval/latest'),
      http.get('/api/rag/eval/runs', { limit: 20 })
    ])
    latestRun.value = s || null
    recentRuns.value = Array.isArray(runs) ? runs : []
    renderChart(recentRuns.value)
    syncPolling()
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error('加载评测数据失败: ' + (e?.message || e))
  } finally {
    loading.value = false
  }
}

let pollTimer = null
function syncPolling() {
  const running = recentRuns.value.some((r) => r.status === 'running')
  if (running && !pollTimer) {
    pollTimer = setInterval(() => {
      if (document.visibilityState === 'visible') load()
    }, 15000)
  } else if (!running && pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}
onBeforeUnmount(() => {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
})

function renderChart(runs) {
  if (!chartRef.value) return
  const chart = safeInit(chartRef.value)
  const ordered = [...runs].reverse()
  chart.setOption({
    tooltip: { trigger: 'axis' },
    legend: { data: ['Recall@5', 'MRR', 'NDCG@5'] },
    xAxis: { type: 'category', data: ordered.map((r) => r.id) },
    yAxis: { type: 'value', min: 0, max: 1 },
    series: [
      { name: 'Recall@5', type: 'line', data: ordered.map((r) => hasMeasuredRun(r) ? r.recall5 : null) },
      { name: 'MRR', type: 'line', data: ordered.map((r) => hasMeasuredRun(r) ? r.mrr : null) },
      { name: 'NDCG@5', type: 'line', data: ordered.map((r) => hasMeasuredRun(r) ? r.ndcg5 : null) }
    ]
  })
}

async function onUpload(file) {
  const form = new FormData()
  form.append('file', file.raw)
  try {
    const res = await http.post('/api/rag/eval/upload', form, { headers: { 'Content-Type': 'multipart/form-data' } })
    ElMessage.success(`评估集已上传，导入 ${res?.imported ?? 0} 条`)
    await load()
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error('上传评估集失败: ' + (e?.message || e))
  }
}

async function runEval() {
  if (!latestRun.value?.eval_set_size) {
    ElMessage.warning('请先上传评估集（CSV/JSONL，含 question,answer 两列）后再运行评估')
    return
  }
  loading.value = true
  try {
    await http.post('/api/rag/eval/run', {})
    ElMessage.success('评估已启动，3-5 分钟完成')
    await load()
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error('启动评估失败: ' + (e?.message || e))
  } finally {
    loading.value = false
  }
}

async function compareWith(row) {
  if (!hasMeasuredRun(row) || !hasMeasuredRun(latestRun.value)) return
  try {
    const res = await http.get(`/api/rag/eval/diff?baseline=${row.id}`)
    const fmt = (v) => `${v > 0 ? '+' : ''}${(Number(v || 0) * 100).toFixed(1)}%`
    await ElMessageBox.alert(
      `基线 Run #${res.baseline_id} → 当前 Run #${res.latest_id}\n` +
        `Recall@5 ${fmt(res.recall5Delta)} MRR ${fmt(res.mrrDelta)} NDCG@5 ${fmt(res.ndcg5Delta)}`,
      '与最新评测对比',
      { confirmButtonText: '知道了', customStyle: { whiteSpace: 'pre-line' } }
    )
  } catch (e) {
    if (e === 'cancel' || e === 'close') return
    if (!isUserReportedError(e)) ElMessage.error('对比失败: ' + (e?.message || e))
  }
}

onMounted(load)
</script>

<style scoped>
.rag-eval { padding: 16px; }
.stats-row { margin-bottom: 16px; }
.stat-card { padding: 8px; text-align: center; }
.stat-label { color: #64748B; font-size: 12px; }
.stat-value { font-size: 28px; font-weight: 700; margin: 8px 0; }
.card-header { display: flex; justify-content: space-between; align-items: center; }
.header-title { display: flex; flex-direction: column; gap: 4px; }
.header-hint { font-size: 12px; color: #909399; }
.chart { width: 100%; height: 320px; }
.chart-card { margin-top: 16px; }
</style>
