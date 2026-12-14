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
          大屏构建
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
            class="kpi-trend"
            :class="{ up: kpi.trend > 0, down: kpi.trend < 0 }"
          >
            <span v-if="kpi.trend > 0">▲ {{ kpi.trend }}%</span>
            <span v-else-if="kpi.trend < 0">▼ {{ Math.abs(kpi.trend) }}%</span>
            <span v-else>-</span>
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
            <span>营销趋势 (近30天)</span>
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
            <span>渠道分布</span>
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
            <span>用户来源 TOP5</span>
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
            <span>漏斗分析</span>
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
            <span>实时活动</span>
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
            <span>地区分布</span>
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
            <span>转化率对比</span>
          </template>
          <div
            ref="conversionChartRef"
            class="chart-container"
          />
        </el-card>
      </el-col>
    </el-row>
  </div>
</template>

<script setup>
import { ref, markRaw, onMounted, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import { FullScreen, User, ShoppingCart, ChatLineRound, Document, Bell } from '@element-plus/icons-vue'
import { safeInit, safeDispose } from '@/utils/echarts'
import { getDashboardData, getRealtimeActivities } from '@/api/dashboardScreen.js'
import { fmtTime } from '@/utils/time'
import { fullscreenMessages } from './fullscreenMessages'
import { useDashboardFullscreen } from './useDashboardFullscreen'

const { t: translateScreen } = useI18n({ useScope: 'local', messages: fullscreenMessages })
const { isFullscreen, switchingFullscreen, fullscreenError, toggleFullscreen } = useDashboardFullscreen(resizeCharts)
const currentTime = ref(Date.now())
const kpis = ref([])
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
const charts = []

function renderChart(element, options) {
  const chart = safeInit(element)
  if (!chart) return
  charts.push(chart)
  chart.setOption(options)
}

const loadData = async () => {
  let dashboard
  try {
    dashboard = await getDashboardData()
  } catch {
    return
  }
  if (unmounted || !dashboard) return
  kpis.value = dashboard.kpis || []
  initCharts(dashboard)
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

const initCharts = (data) => {
  if (trendChartRef.value) {
    renderChart(trendChartRef.value, {
      tooltip: { trigger: 'axis' },
      legend: { data: ['访问', '线索', '转化'], textStyle: { color: '#fff' } },
      grid: { left: '3%', right: '4%', bottom: '3%', containLabel: true },
      xAxis: { type: 'category', data: data.trend?.dates || [], axisLine: { lineStyle: { color: '#fff' } } },
      yAxis: { type: 'value', axisLine: { lineStyle: { color: '#fff' } } },
      series: [
        { name: '访问', type: 'line', smooth: true, data: data.trend?.visits || [], itemStyle: { color: '#5470c6' } },
        { name: '线索', type: 'line', smooth: true, data: data.trend?.clues || [], itemStyle: { color: '#91cc75' } },
        { name: '转化', type: 'line', smooth: true, data: data.trend?.conversions || [], itemStyle: { color: '#ee6666' } }
      ]
    })
  }

  if (channelChartRef.value) {
    renderChart(channelChartRef.value, {
      tooltip: { trigger: 'item' },
      legend: { orient: 'vertical', left: 'left', textStyle: { color: '#fff' } },
      series: [{
        type: 'pie',
        radius: '70%',
        data: data.channels || [],
        emphasis: { itemStyle: { shadowBlur: 10, shadowOffsetX: 0, shadowColor: 'rgba(0, 0, 0, 0.5)' } }
      }]
    })
  }

  if (sourceChartRef.value) {
    renderChart(sourceChartRef.value, {
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      grid: { left: '3%', right: '4%', bottom: '3%', containLabel: true },
      xAxis: { type: 'value', axisLine: { lineStyle: { color: '#fff' } } },
      yAxis: { type: 'category', data: data.sources?.map((s) => s.name) || [], axisLine: { lineStyle: { color: '#fff' } } },
      series: [{ type: 'bar', data: data.sources?.map((s) => s.value) || [], itemStyle: { color: '#5470c6' } }]
    })
  }

  if (funnelChartRef.value) {
    renderChart(funnelChartRef.value, {
      tooltip: { trigger: 'item', formatter: '{a} <br/>{b}: {c}%' },
      series: [{
        name: '漏斗',
        type: 'funnel',
        left: '10%', top: '10%', bottom: '10%', width: '80%',
        data: data.funnel || []
      }]
    })
  }

  if (mapChartRef.value) {
    const regions = Array.isArray(data.regions) ? data.regions : []
    renderChart(mapChartRef.value, {
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      grid: { left: '3%', right: '4%', bottom: '3%', containLabel: true },
      xAxis: { type: 'value', axisLine: { lineStyle: { color: '#fff' } } },
      yAxis: {
        type: 'category',
        data: regions.map((r) => r.name),
        axisLine: { lineStyle: { color: '#fff' } }
      },
      series: [{
        type: 'bar',
        data: regions.map((r) => r.value),
        itemStyle: { color: '#5470c6' }
      }]
    })
  }

  if (conversionChartRef.value) {
    renderChart(conversionChartRef.value, {
      tooltip: { trigger: 'axis' },
      legend: { data: ['本周', '上周'], textStyle: { color: '#fff' } },
      xAxis: { type: 'category', data: data.conversion?.dates || [], axisLine: { lineStyle: { color: '#fff' } } },
      yAxis: { type: 'value', axisLine: { lineStyle: { color: '#fff' } } },
      series: [
        { name: '本周', type: 'bar', data: data.conversion?.thisWeek || [], itemStyle: { color: '#5470c6' } },
        { name: '上周', type: 'bar', data: data.conversion?.lastWeek || [], itemStyle: { color: '#91cc75' } }
      ]
    })
  }
}

function resizeCharts() {
  charts.forEach(chart => chart.resize())
}

onMounted(() => {
  loadData()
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
  charts.forEach(safeDispose)
  charts.length = 0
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
    padding: 20px;
    border-radius: 8px;
    color: #fff;
    .kpi-label { font-size: 14px; opacity: 0.9; }
    .kpi-value { font-size: 32px; font-weight: bold; margin: 10px 0; }
    .kpi-trend { font-size: 12px; opacity: 0.8; &.up { color: #10B981; } &.down { color: #EF4444; } .trend-label { margin-left: 8px; } }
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
