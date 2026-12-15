<template>
  <div class="ai-productivity">
    <el-card class="page-card">
      <div class="page-header">
        <div>
          <h2 class="page-title">
            AI 产能分析
          </h2>
          <p class="page-sub">
            AI 回复占比、响应时长、转化率与 Token 成本概览
          </p>
        </div>
        <el-button
          type="primary"
          :loading="loading"
          @click="loadAll"
        >
          刷新
        </el-button>
      </div>

      <el-alert
        v-if="incomplete"
        title="部分统计暂不可用，缺失值显示为横线或趋势断点"
        type="warning"
        :closable="false"
      />
      <el-row
        :gutter="16"
        class="kpi-row"
      >
        <el-col
          v-for="metric in metrics"
          :key="metric.field"
          :span="6"
        >
          <el-statistic
            :title="metric.title"
            :value="metric.value ?? 0"
            :precision="metric.precision || 0"
            :formatter="metric.value === null ? missingValue : undefined"
            :suffix="metric.value === null ? '' : metric.suffix"
          />
        </el-col>
      </el-row>

      <el-card
        shadow="never"
        header="近 30 天趋势"
        class="trend-card"
      >
        <el-empty
          v-if="!loading && !trend.length"
          :description="trendFailed ? '趋势数据暂不可用' : '暂无趋势数据'"
        />
        <div
          v-show="loading || trend.length"
          ref="trendChart"
          class="chart-box"
        />
      </el-card>
    </el-card>
  </div>
</template>

<script>
import { markRaw } from 'vue'
import { safeInit, safeDispose } from '@/utils/echarts'
import AIProductivityApi from '@/api/aiProductivity'

const reportMetrics = [
  { field: 'total_conversations', title: '总会话数' },
  { field: 'ai_ratio', title: 'AI 回复占比', suffix: '%', precision: 2, sources: ['ai_replies', 'human_replies'] },
  { field: 'avg_response_time', title: '平均响应时长(秒)', precision: 1 },
  { field: 'conversion_rate', title: '转化率', suffix: '%', precision: 2, sources: ['total_conversations', 'total_conversions'] },
  { field: 'ai_replies', title: 'AI 回复数' },
  { field: 'human_replies', title: '人工回复数' },
  { field: 'total_conversions', title: '转化数(成单)' },
  { field: 'llm_tokens', title: 'LLM Token', sources: ['llm_usage'] }
]

function metricValue(record, field, sources = [field]) {
  if (record.data_status === 'unavailable' || !Number.isFinite(record[field])) return null
  if (record.data_status === 'partial') {
    const failures = record.errors
    if (!Array.isArray(failures) || !failures.length || failures.some(error => sources.includes(String(error).split(':')[0]))) return null
  }
  return record[field]
}

export default {
  name: 'AIProductivityList',
  data() {
    return {
      rep: {},
      trend: [],
      loading: true,
      trendFailed: false,
      requestVersion: 0,
      chartInst: null
    }
  },
  computed: {
    metrics() {
      return reportMetrics.map(metric => {
        const value = metricValue(this.rep, metric.field, metric.sources)
        return { ...metric, value: value !== null && metric.precision ? Number(value.toFixed(metric.precision)) : value }
      })
    },
    incomplete() {
      return !this.loading && (this.trendFailed || this.metrics.some(metric => metric.value === null) ||
        this.trend.some(day => day.data_status && day.data_status !== 'ok'))
    }
  },
  mounted() {
    this.chartInst = markRaw(safeInit(this.$refs.trendChart))
    this.loadAll()
  },
  beforeUnmount() {
    this.requestVersion += 1
    safeDispose(this.chartInst)
  },
  methods: {
    missingValue() {
      return '—'
    },
    async loadAll() {
      const version = ++this.requestVersion
      this.loading = true
      const [report, trendResult] = await Promise.allSettled([
        AIProductivityApi.getReport({}),
        AIProductivityApi.getTrend({ days: 30 })
      ])
      if (version !== this.requestVersion) return
      this.rep = report.value || {}
      const days = trendResult.value?.trend ?? trendResult.value
      this.trendFailed = trendResult.status === 'rejected' || !Array.isArray(days)
      this.trend = this.trendFailed ? [] : days
      this.loading = false
      this.renderTrend()
    },
    renderTrend() {
      if (!this.chartInst) return
      const dates = this.trend.map((d) => d.date)
      const conv = this.trend.map(day => metricValue(day, 'conversations'))
      const ai = this.trend.map(day => metricValue(day, 'ai_replies'))
      const orders = this.trend.map(day => metricValue(day, 'conversions'))
      this.chartInst.setOption({
        tooltip: { trigger: 'axis' },
        legend: { data: ['会话数', 'AI 回复数', '转化数'] },
        xAxis: { type: 'category', data: dates },
        yAxis: { type: 'value' },
        series: [
          { name: '会话数', type: 'line', data: conv },
          { name: 'AI 回复数', type: 'line', data: ai },
          { name: '转化数', type: 'bar', data: orders }
        ]
      })
    }
  }
}
</script>

<style scoped>
.page-card { padding: 8px; }
.page-header { display: flex; justify-content: space-between; align-items: center; margin-bottom: 16px; }
.page-title { margin: 0; font-size: 20px; }
.page-sub { margin: 4px 0 0; color: #909399; font-size: 13px; }
.kpi-row { margin-bottom: 16px; }
.trend-card { margin-top: 8px; }
.chart-box { height: 340px; }
</style>
