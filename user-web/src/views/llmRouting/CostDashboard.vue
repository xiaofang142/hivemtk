<template>
  <div class="llm-cost">
    <el-row
      :gutter="16"
      class="stats-row"
    >
      <el-col :span="6">
        <el-card class="stat-card">
          <div class="stat-label">
            总成本（30 天）
          </div>
          <div class="stat-value">
            {{ stats ? `¥${Number(stats.total_cost || 0).toFixed(2)}` : '—' }}
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card class="stat-card">
          <div class="stat-label">
            总 Token
          </div>
          <div class="stat-value">
            {{ stats ? formatNumber(stats.total_tokens ?? 0) : '—' }}
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card class="stat-card warning">
          <div class="stat-label">
            失败调用
          </div>
          <div class="stat-value">
            {{ stats ? stats.total_failed ?? 0 : '—' }}
          </div>
        </el-card>
      </el-col>
      <el-col :span="6">
        <el-card class="stat-card success">
          <div class="stat-label">
            调用成功率
          </div>
          <div class="stat-value">
            {{ successRate }}
          </div>
        </el-card>
      </el-col>
    </el-row>

    <el-row :gutter="16">
      <el-col :span="16">
        <el-card>
          <template #header>
            <span>{{ chartTitle }}</span>
          </template>
          <div
            ref="trendRef"
            class="chart"
          />
        </el-card>
      </el-col>
      <el-col :span="8">
        <el-card>
          <template #header>
            <span>{{ distTitle }}</span>
          </template>
          <div
            ref="distRef"
            class="chart"
          />
        </el-card>
      </el-col>
    </el-row>

    <el-card class="breakdown-card">
      <template #header>
        <div class="card-header">
          <span>{{ breakdownName }}维度</span>
          <el-radio-group
            v-model="breakdown"
            size="small"
          >
            <el-radio-button value="scenario">
              按场景
            </el-radio-button>
            <el-radio-button value="model">
              按模型
            </el-radio-button>
            <el-radio-button value="agent">
              按智能体
            </el-radio-button>
          </el-radio-group>
        </div>
      </template>
      <el-table
        v-loading="loading"
        :data="breakdownData"
      >
        <template #empty>
          <el-empty
            v-if="!loading"
            :description="loadFailed ? $t('加载失败') : emptyHint"
          />
        </template>
        <el-table-column
          prop="name"
          :label="breakdownName"
        />
        <el-table-column
          prop="call_count"
          label="调用次数"
          width="120"
        />
        <el-table-column
          prop="total_tokens"
          label="Token"
          width="120"
        >
          <template #default="{ row }">
            {{ formatNumber(row.total_tokens ?? 0) }}
          </template>
        </el-table-column>
        <el-table-column
          prop="total_cost"
          label="成本(¥)"
          width="120"
        >
          <template #default="{ row }">
            {{ Number(row.total_cost || 0).toFixed(4) }}
          </template>
        </el-table-column>
      </el-table>
    </el-card>
  </div>
</template>

<script setup>
import { ref, computed, watch, onMounted, onBeforeUnmount } from 'vue'
import { ElMessage } from 'element-plus'
import { safeInit, safeDispose } from '@/utils/echarts'
import { http } from '@/utils/request'
import { formatCompactNumber } from '@/utils/format'
import { isUserReportedError } from '@/utils/errorReporting'

const stats = ref(null)
const breakdown = ref('scenario')
const breakdownData = ref([])
const loading = ref(false)
const loadFailed = ref(false)
const trendRef = ref()
const distRef = ref()
let trendChart
let distributionChart
let requestVersion = 0

const successRate = computed(() => {
  if (!stats.value) return '—'
  const { total_calls, total_success } = stats.value
  return total_calls ? `${Math.round(total_success / total_calls * 100)}%` : '0%'
})

const emptyHint = computed(() => (breakdown.value === 'agent'
  ? 'LLM 调用日志暂未记录智能体维度，按智能体统计不可用'
  : '当前时间窗口内没有调用记录'))

const breakdownName = computed(() => ({
  scenario: '场景',
  model: '模型',
  agent: '智能体'
}[breakdown.value]))

const formatNumber = formatCompactNumber

const chartTitle = computed(() => `按${breakdownName.value}的成本与调用次数（30 天）`)
const chartRows = computed(() => breakdownData.value.slice(0, 8))
const distUsesCalls = computed(() => chartRows.value.length > 0 && chartRows.value.every(row => Number(row.total_cost ?? 0) === 0))
const distTitle = computed(() => `按${breakdownName.value}的${distUsesCalls.value ? '调用占比（成本均为 0，按调用次数）' : '成本占比'}`)

function clearResults() {
  stats.value = null
  breakdownData.value = []
  trendChart?.clear()
  distributionChart?.clear()
}

async function load() {
  const version = ++requestVersion
  const group = breakdown.value
  loading.value = true
  loadFailed.value = false
  clearResults()
  try {
    const [costs, usage] = await Promise.all([
      http.get('/api/llm/cost-stats', { window: 'month' }),
      http.get('/api/llm/usage', { window: 'month', group_by: group })
    ])
    if (version !== requestVersion) return
    stats.value = usage
    const rows = group === 'model' ? costs?.by_model ?? usage?.by_provider : usage?.[`by_${group}`]
    breakdownData.value = (rows ?? [])
      .map(row => ({ ...row, name: row.provider || row.scenario || row.agent || '-' }))
      .sort((a, b) => Number(b.call_count || 0) - Number(a.call_count || 0))
    if (chartRows.value.length) {
      renderTrend(chartRows.value)
      renderDist(chartRows.value)
    }
  } catch (e) {
    if (version !== requestVersion) return
    loadFailed.value = true
    clearResults()
    if (!isUserReportedError(e)) ElMessage.error('加载成本数据失败')
  } finally {
    if (version === requestVersion) loading.value = false
  }
}

function renderTrend(top) {
  trendChart ??= safeInit(trendRef.value)
  trendChart.setOption({
    tooltip: { trigger: 'axis' },
    xAxis: { type: 'category', data: top.map((d) => d.name) },
    yAxis: [
      { type: 'value', name: '¥' },
      { type: 'value', name: '调用次数', position: 'right' }
    ],
    series: [
      { name: '成本', type: 'bar', data: top.map((d) => Number(d.total_cost || 0)) },
      { name: '调用次数', type: 'bar', yAxisIndex: 1, data: top.map((d) => Number(d.call_count || 0)) }
    ]
  }, true)
}

function renderDist(rows) {
  distributionChart ??= safeInit(distRef.value)
  distributionChart.setOption({
    tooltip: { trigger: 'item' },
    series: [{
      type: 'pie',
      radius: '70%',
      data: rows.map((d) => ({
        name: d.name || '-',
        value: distUsesCalls.value ? Number(d.call_count || 0) : Number(d.total_cost || 0)
      }))
    }]
  }, true)
}

watch(breakdown, load)
onMounted(load)
onBeforeUnmount(() => {
  requestVersion++
  safeDispose(trendChart)
  safeDispose(distributionChart)
})
</script>

<style scoped>
.llm-cost { padding: 16px; }
.stats-row { margin-bottom: 16px; }
.stat-card { text-align: center; padding: 8px; }
.stat-label { color: #64748B; font-size: 12px; }
.stat-value { font-size: 28px; font-weight: 700; margin: 8px 0; }
.chart { width: 100%; height: 320px; }
.breakdown-card { margin-top: 16px; }
.card-header { display: flex; justify-content: space-between; align-items: center; }
</style>
