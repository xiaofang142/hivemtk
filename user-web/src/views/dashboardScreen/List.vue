<template>
  <div class="dashboard-screen-page">
    <div class="dashboard-header">
      <h1>{{ $t('营销数据大屏') }}</h1>
      <div class="header-info">
        <span class="time">{{ fmtTime(currentTime) }}</span>
        <el-button
          type="primary"
          @click="$router.push('/dashboardScreen/builder')"
        >
          {{ translateScreen('builder') }}
        </el-button>
        <el-button
          type="primary"
          :aria-busy="switchingFullscreen"
          :aria-pressed="isFullscreen"
          @click="toggleFullscreen"
          @keydown.enter.prevent="toggleFullscreen"
        >
          <el-icon><FullScreen /></el-icon>
          {{ translateScreen(isFullscreen ? 'exit' : 'enter') }}
        </el-button>
      </div>
    </div>
    <p
      v-if="fullscreenError"
      class="fullscreen-error"
      role="alert"
    >
      {{ translateScreen(fullscreenError) }}
    </p>

    <el-row
      :gutter="15"
      class="kpi-row"
    >
      <el-col
        v-for="kpi in kpis"
        :key="kpi.label"
        :span="4"
      >
        <div
          class="kpi-card"
          :style="{ background: kpi.color }"
        >
          <div class="kpi-label">
            {{ kpi.label }}
          </div>
          <div class="kpi-value">
            {{ kpi.value }}
          </div>
          <div
            v-if="kpi.trend !== null"
            class="kpi-trend"
          >
            <span v-if="kpi.trend > 0">▲ {{ kpi.trend }}%</span>
            <span v-else-if="kpi.trend < 0">▼ {{ Math.abs(kpi.trend) }}%</span>
            <span v-else>0%</span>
            <span class="trend-label">{{ $t('较昨日') }}</span>
          </div>
        </div>
      </el-col>
    </el-row>

    <el-row
      :gutter="15"
      class="charts-row"
    >
      <el-col :span="12">
        <el-card class="chart-card">
          <template #header>
            <span>{{ translateScreen('trend') }}</span>
          </template>
          <div
            ref="trendChartRef"
            class="chart-container"
          />
        </el-card>
      </el-col>
      <el-col :span="12">
        <el-card class="chart-card">
          <template #header>
            <span>{{ translateScreen('sources') }}</span>
          </template>
          <div
            ref="channelChartRef"
            class="chart-container"
          />
        </el-card>
      </el-col>
    </el-row>

    <el-row
      :gutter="15"
      class="charts-row"
    >
      <el-col :span="8">
        <el-card class="chart-card">
          <template #header>
            <span>{{ translateScreen('topSources') }}</span>
          </template>
          <div
            ref="sourceChartRef"
            class="chart-container"
          />
        </el-card>
      </el-col>
      <el-col :span="8">
        <el-card class="chart-card">
          <template #header>
            <span>{{ translateScreen('totals') }}</span>
          </template>
          <div
            ref="funnelChartRef"
            class="chart-container"
          />
        </el-card>
      </el-col>
      <el-col :span="8">
        <el-card class="chart-card">
          <template #header>
            <span>{{ translateScreen('activities') }}</span>
          </template>
          <div class="realtime-list">
            <div
              v-for="(item, idx) in realtimeActivities"
              :key="idx"
              class="activity-item"
            >
              <el-icon :color="item.color">
                <component :is="item.icon" />
              </el-icon>
              <span class="text">{{ item.text }}</span>
              <span class="time">{{ item.time }}</span>
            </div>
          </div>
        </el-card>
      </el-col>
    </el-row>

    <el-row
      :gutter="15"
      class="charts-row"
    >
      <el-col :span="12">
        <el-card class="chart-card">
          <template #header>
            <span>{{ translateScreen('regions') }}</span>
          </template>
          <div
            ref="mapChartRef"
            class="chart-container"
          />
        </el-card>
      </el-col>
      <el-col :span="12">
        <el-card class="chart-card">
          <template #header>
            <span>{{ translateScreen('weeklyRatio') }}</span>
          </template>
          <div
            ref="conversionChartRef"
            class="chart-container"
          />
          <p
            v-if="dashboard && weeklyRatios.includes(null)"
            class="ratio-note"
          >
            {{ translateScreen('missingRatio') }}
          </p>
        </el-card>
      </el-col>
    </el-row>
  </div>
</template>

<script setup>
import { computed, ref, shallowRef, markRaw, onMounted, onBeforeUnmount, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { FullScreen, User, ShoppingCart, ChatLineRound, Document, Bell } from '@element-plus/icons-vue'
import { safeInit, safeDispose } from '@/utils/echarts'
import { getDashboardData, getRealtimeActivities } from '@/api/dashboardScreen.js'
import { fmtTime } from '@/utils/time'
import { dashboardMessages } from './dashboardMessages'
import { dailyCounts, dashboardCards, funnelCounts, namedCounts, weeklyOrderRatios } from './dashboardMetrics'
import { useDashboardFullscreen } from './useDashboardFullscreen'

const { t: translateScreen, locale } = useI18n({ useScope: 'local', messages: dashboardMessages })
const { isFullscreen, switchingFullscreen, fullscreenError, toggleFullscreen } = useDashboardFullscreen(resizeCharts)
const currentTime = ref(Date.now())
const dashboard = shallowRef(null)
const kpis = computed(() => dashboardCards(dashboard.value, translateScreen))
const weeklyRatios = computed(() => weeklyOrderRatios(dashboard.value?.conversion))
const realtimeActivities = ref([])
const trendChartRef = ref()
const channelChartRef = ref()
const sourceChartRef = ref()
const funnelChartRef = ref()
const mapChartRef = ref()
const conversionChartRef = ref()

let activityTimer
let loadingActivities = false
let unmounted = false
const charts = new Map()

function renderChart(element, options) {
  const chart = charts.get(element) ?? safeInit(element)
  if (!chart) return
  charts.set(element, chart)
  chart.setOption(options, { notMerge: true })
}

const loadDashboard = async () => {
  try {
    const aggregate = await getDashboardData()
    if (!unmounted) dashboard.value = aggregate
  } catch {
    return
  }
}

const activityMeta = {
  clue: { icon: Document, color: '#5470c6' },
  order: { icon: ShoppingCart, color: '#91cc75' },
  customer: { icon: User, color: '#ee6666' },
  message: { icon: ChatLineRound, color: '#fac858' }
}
const pickIcon = (t) => markRaw(activityMeta[t]?.icon || Bell)
const pickColor = (t) => (activityMeta[t]?.color) || '#909399'

const loadRealtime = async () => {
  if (loadingActivities) return
  loadingActivities = true
  try {
    const activities = await getRealtimeActivities()
    if (unmounted || !Array.isArray(activities)) return
    realtimeActivities.value = activities.map(activity => ({
      text: activity.title || activity.user_name || '',
      time: fmtTime(activity.created_at, { timeStyle: 'medium' }, ''),
      color: pickColor(activity.type),
      icon: pickIcon(activity.type)
    }))
  } catch {
    return
  } finally {
    loadingActivities = false
  }
}

const axisLine = { lineStyle: { color: '#fff' } }
const countAxis = { type: 'value', minInterval: 1, axisLine }
const grid = { left: '3%', right: '4%', bottom: '3%', outerBoundsMode: 'same' }

function leadCountBars(rows) {
  return {
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    grid: { ...grid, right: 56 },
    xAxis: countAxis,
    yAxis: {
      type: 'category', inverse: true, axisLine,
      axisLabel: { width: 100, overflow: 'truncate' },
      data: rows.map(row => row.name)
    },
    series: [{
      name: translateScreen('leads'), type: 'bar', data: rows.map(row => row.value),
      itemStyle: { color: '#5470c6' },
      label: { show: true, position: 'right', color: '#fff', formatter: '{c}' }
    }]
  }
}

watch([dashboard, locale], ([aggregate]) => {
  if (!aggregate) return
  const leads = translateScreen('leads')
  const orders = translateScreen('orders')
  const trend = aggregate.trend
  const dates = Array.isArray(trend?.dates) ? trend.dates : []
  renderChart(trendChartRef.value, {
    tooltip: { trigger: 'axis' },
    legend: { data: [leads, orders], textStyle: { color: '#fff' } },
    grid,
    xAxis: { type: 'category', data: dates, axisLine },
    yAxis: countAxis,
    series: [
      { name: leads, type: 'line', data: dailyCounts(dates, trend?.clues), itemStyle: { color: '#91cc75' } },
      { name: orders, type: 'line', data: dailyCounts(dates, trend?.conversions), itemStyle: { color: '#ee6666' } }
    ]
  })
  renderChart(channelChartRef.value, {
    tooltip: { trigger: 'item', formatter: '{b}: {c}' },
    legend: { type: 'scroll', orient: 'vertical', left: 'left', textStyle: { color: '#fff' } },
    series: [{
      type: 'pie', radius: '70%', stillShowZeroSum: false,
      label: { color: '#fff', formatter: '{b}: {c}' },
      data: namedCounts(aggregate.channels)
    }]
  })
  renderChart(sourceChartRef.value, leadCountBars(namedCounts(aggregate.sources).slice(0, 5)))
  renderChart(funnelChartRef.value, {
    tooltip: { trigger: 'item', formatter: '{b}: {c}' },
    series: [{
      type: 'funnel', sort: 'none',
      left: '10%', top: '10%', bottom: '10%', width: '80%',
      label: { show: true, position: 'inside', color: '#fff', formatter: '{b}: {c}' },
      data: funnelCounts(aggregate.funnel, translateScreen)
    }]
  })
  renderChart(mapChartRef.value, leadCountBars(namedCounts(aggregate.regions)))
  renderChart(conversionChartRef.value, {
    tooltip: { trigger: 'axis', valueFormatter: value => Number.isFinite(value) ? `${value}%` : '—' },
    grid,
    xAxis: {
      type: 'category', data: [translateScreen('thisWeek'), translateScreen('lastWeek')], axisLine,
      axisLabel: { formatter: (week, index) => weeklyRatios.value[index] === null ? `${week} —` : week }
    },
    yAxis: { type: 'value', axisLine, axisLabel: { formatter: '{value}%' } },
    series: [{
      name: translateScreen('weeklyRatio'), type: 'bar', data: weeklyRatios.value,
      label: { show: true, position: 'top', color: '#fff', formatter: '{c}%' }
    }]
  })
}, { flush: 'post' })

function resizeCharts() {
  charts.forEach(chart => chart.resize())
}

onMounted(() => {
  loadDashboard()
  loadRealtime()
  activityTimer = setInterval(() => {
    currentTime.value = Date.now()
    loadRealtime()
  }, 5000)
  window.addEventListener('resize', resizeCharts)
})

onBeforeUnmount(() => {
  unmounted = true
  clearInterval(activityTimer)
  window.removeEventListener('resize', resizeCharts)
  charts.forEach(chart => safeDispose(chart))
  charts.clear()
})
</script>

<style scoped lang="scss">
.dashboard-screen-page {
  padding: 15px;
  background: linear-gradient(180deg, #0a1a2a 0%, #0d2540 100%);
  min-height: 100vh;
  color: #fff;
}
.dashboard-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 20px;
  h1 {
    margin: 0;
    background: linear-gradient(90deg, #00f2fe 0%, #4facfe 100%);
    -webkit-background-clip: text;
    -webkit-text-fill-color: transparent;
    font-size: 28px;
  }
  .header-info {
    display: flex;
    align-items: center;
    gap: 15px;
    .time {
      font-size: 18px;
      color: #00f2fe;
    }
  }
}
.fullscreen-error {
  color: #ffd18a;
  text-align: end;
}
.kpi-row {
  margin-bottom: 15px;
  .kpi-card {
    height: 100%;
    box-sizing: border-box;
    padding: 20px;
    border-radius: 8px;
    color: #fff;
    .kpi-label { font-size: 14px; opacity: 0.9; }
    .kpi-value { font-size: 32px; font-weight: bold; margin: 10px 0; }
    .kpi-trend { font-size: 13px; font-weight: 600; }
    .trend-label { margin-inline-start: 8px; }
  }
}
.charts-row {
  margin-bottom: 15px;
  .chart-card {
    background: rgba(255, 255, 255, 0.05);
    border: 1px solid rgba(255, 255, 255, 0.1);
    :deep(.el-card__header) { color: #fff; border-bottom: 1px solid rgba(255, 255, 255, 0.1); }
    :deep(.el-card__body) { padding: 15px; }
  }
  .chart-container {
    height: 300px;
  }
  .ratio-note { color: #cbd5e1; font-size: 13px; margin: 8px 0 0; }
}
.realtime-list {
  height: 300px;
  overflow-y: auto;
  .activity-item {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 10px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.1);
    .text { flex: 1; }
    .time { color: #909399; font-size: 12px; }
  }
}
</style>
