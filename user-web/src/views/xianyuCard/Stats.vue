<template>
  <div class="xianyu-card-stats-container">
    <el-card class="box-card">
      <template #header>
        <div class="card-header">
          <span>{{ $t('闲鱼卡片统计') }}</span>
          <div class="header-actions">
            <el-date-picker
              v-model="dateRange"
              type="daterange"
              range-separator="至"
              start-placeholder="开始日期"
              end-placeholder="结束日期"
              value-format="YYYY-MM-DD"
              @change="fetchStats"
            />
            <el-select
              v-model="groupBy"
              :placeholder="$t('分组方式')"
              @change="fetchStats"
            >
              <el-option
                :label="$t('按天')"
                value="day"
              />
              <el-option
                :label="$t('按周')"
                value="week"
              />
              <el-option
                :label="$t('按月')"
                value="month"
              />
            </el-select>
            <el-button
              type="primary"
              @click="fetchStats"
            >
              {{ $t('刷新') }}
            </el-button>
          </div>
        </div>
      </template>

      <el-alert
        v-if="statsLoadFailed"
        type="error"
        show-icon
        :closable="false"
        :title="$t('获取统计数据失败')"
      />
      <div class="stats-overview">
        <el-row :gutter="20">
          <el-col :span="6">
            <el-card class="stats-card">
              <div class="stats-item">
                <div class="stats-value">
                  {{ overallStats.total_cards || 0 }}
                </div>
                <div class="stats-label">
                  总卡片数
                </div>
              </div>
            </el-card>
          </el-col>
          <el-col :span="6">
            <el-card class="stats-card">
              <div class="stats-item">
                <div class="stats-value">
                  {{ overallStats.active_cards || 0 }}
                </div>
                <div class="stats-label">
                  激活卡片数
                </div>
              </div>
            </el-card>
          </el-col>
          <el-col :span="6">
            <el-card class="stats-card">
              <div class="stats-item">
                <div class="stats-value">
                  {{ formatNumber(overallStats.total_views) }}
                </div>
                <div class="stats-label">
                  总浏览量
                </div>
              </div>
            </el-card>
          </el-col>
          <el-col :span="6">
            <el-card class="stats-card">
              <div class="stats-item">
                <div class="stats-value">
                  {{ formatNumber(overallStats.total_clicks) }}
                </div>
                <div class="stats-label">
                  总点击量
                </div>
              </div>
            </el-card>
          </el-col>
        </el-row>
      </div>

      
      <div class="charts-container">
        <el-row :gutter="20">
          <el-col :span="12">
            <el-card>
              <div class="chart-title">
                浏览量趋势
              </div>
              <div
                ref="viewsChart"
                class="chart"
              />
            </el-card>
          </el-col>
          <el-col :span="12">
            <el-card>
              <div class="chart-title">
                点击量趋势
              </div>
              <div
                ref="clicksChart"
                class="chart"
              />
            </el-card>
          </el-col>
        </el-row>
      </div>

      
      <div class="ranking-container">
        <el-card>
          <div class="card-title">
            热门卡片排行
          </div>
          <el-table
            v-loading="loading"
            :data="cardRanking"
            style="width: 100%"
          >
            <el-table-column
              prop="title"
              label="卡片标题"
              show-overflow-tooltip
            />
            <el-table-column
              prop="view_count"
              label="浏览量"
              width="100"
            />
            <el-table-column
              prop="click_count"
              label="点击量"
              width="100"
            />
            <el-table-column
              prop="click_rate"
              label="点击率"
              width="100"
            >
              <template #default="scope">
                {{ formatPercent(scope.row.click_rate) }}
              </template>
            </el-table-column>
            <el-table-column
              label="操作"
              width="100"
            >
              <template #default="scope">
                <el-button
                  size="small"
                  type="primary"
                  @click="viewCardDetails(scope.row)"
                >
                  详情
                </el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </div>
    </el-card>
  </div>
</template>

<script setup>
import { ref, reactive, onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import { safeInit, safeDispose } from '@/utils/echarts'
import { getXianyuCardOverallStats } from '@/api/xianyuCard'

const router = useRouter()
const loading = ref(false)
const statsLoadFailed = ref(false)
let latestRequest = 0

const shanghaiDate = new Intl.DateTimeFormat('sv-SE', { timeZone: 'Asia/Shanghai' })
const localDate = new Intl.DateTimeFormat('sv-SE')
const defaultRange = () => {
  const today = shanghaiDate.format(new Date())
  const start = new Date(`${today}T00:00:00Z`)
  start.setUTCDate(start.getUTCDate() - 30)
  return [start.toISOString().slice(0, 10), today]
}
const dateRange = ref(defaultRange())
const groupBy = ref('day')

const overallStats = ref({})

const chartData = reactive({
  views: [],
  clicks: [],
  dates: []
})

const cardRanking = ref([])

let viewsChartInstance = null;
let clicksChartInstance = null

const viewsChart = ref(null)
const clicksChart = ref(null)

const formatNumber = (num) => {
  if (!num) return '0'
  if (num >= 10000) {
    return (num / 10000).toFixed(1) + '万'
  }
  return num.toString()
};

const formatPercent = (rate) => {
  if (!rate) return '0%'
  return (rate * 100).toFixed(2) + '%'
};

const initCharts = () => {
  if (!viewsChart.value || !clicksChart.value)
    return;
  viewsChartInstance = safeInit(viewsChart.value);
  const viewsOption = {
    tooltip: {
      trigger: 'axis'
    },
    xAxis: {
      type: 'category',
      data: chartData.dates
    },
    yAxis: {
      type: 'value',
      name: '浏览量'
    },
    series: [{
      data: chartData.views,
      type: 'line',
      smooth: true,
      areaStyle: {
        opacity: 0.3
      },
      itemStyle: {
        color: '#FF6B35'
      }
    }]
  }
  viewsChartInstance.setOption(viewsOption)

  clicksChartInstance = safeInit(clicksChart.value);
  const clicksOption = {
    tooltip: {
      trigger: 'axis'
    },
    xAxis: {
      type: 'category',
      data: chartData.dates
    },
    yAxis: {
      type: 'value',
      name: '点击量'
    },
    series: [{
      data: chartData.clicks,
      type: 'line',
      smooth: true,
      areaStyle: {
        opacity: 0.3
      },
      itemStyle: {
        color: '#1890ff'
      }
    }]
  }
  clicksChartInstance.setOption(clicksOption)
};

const showStats = (result) => {
  overallStats.value = result?.overall || {}
  chartData.dates = (result?.chart?.dates || []).map(date => date.slice(0, 10))
  chartData.views = result?.chart?.views || []
  chartData.clicks = result?.chart?.clicks || []
  cardRanking.value = result?.ranking || []
  initCharts()
}

const fetchStats = async () => {
  const request = ++latestRequest
  loading.value = true
  if (dateRange.value?.length !== 2) dateRange.value = defaultRange()
  const [start, end] = dateRange.value.map(date => date instanceof Date ? localDate.format(date) : date)
  try {
    const result = await getXianyuCardOverallStats({
      start_date: start,
      end_date: end,
      group_by: groupBy.value
    })
    if (request !== latestRequest) return
    statsLoadFailed.value = !result
    showStats(result)
  } catch {
    if (request !== latestRequest) return
    statsLoadFailed.value = true
    showStats(null)
  } finally {
    if (request === latestRequest) loading.value = false
  }
};

const viewCardDetails = (card) => {
  router.push(`/xianyu-card-stats/${card.id}`)
};

const handleResize = () => {
  if (viewsChartInstance) {
    viewsChartInstance.resize()
  }
  if (clicksChartInstance) {
    clicksChartInstance.resize()
  }
};

onMounted(() => {
  fetchStats()
  window.addEventListener('resize', handleResize);
})

onUnmounted(() => {
  latestRequest++
  safeDispose(viewsChartInstance)
  safeDispose(clicksChartInstance)
  window.removeEventListener('resize', handleResize);
})
</script>

<style scoped>
.xianyu-card-stats-container {
  padding: 20px;
}

.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.header-actions {
  display: flex;
  gap: 10px;
  align-items: center;
}

.stats-overview {
  margin-bottom: 20px;
}

.stats-card {
  text-align: center;
}

.stats-item {
  padding: 20px;
}

.stats-value {
  font-size: 32px;
  font-weight: bold;
  color: #FF6B35;
  margin-bottom: 10px;
}

.stats-label {
  font-size: 14px;
  color: #666;
}

.charts-container {
  margin-bottom: 20px;
}

.chart-title {
  font-size: 16px;
  font-weight: 500;
  margin-bottom: 15px;
}

.chart {
  width: 100%;
  height: 300px;
}

.card-title {
  font-size: 16px;
  font-weight: 500;
  margin-bottom: 15px;
}

.ranking-container {
  margin-top: 20px;
}
</style>
