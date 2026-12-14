<template>
  <div class="tiktok-card-stats-container">
    <el-card class="box-card">
      <template #header>
        <div class="card-header">
          <span>TikTok卡片统计</span>
          <div class="header-actions">
            <el-date-picker
              v-model="dateRange"
              type="daterange"
              value-format="YYYY-MM-DD"
              range-separator="至"
              start-placeholder="开始日期"
              end-placeholder="结束日期"
              @change="handleDateChange"
            />
            <el-select
              v-model="groupBy"
              :placeholder="$t('分组方式')"
              @change="handleGroupByChange"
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
              @click="refreshData"
            >
              {{ $t('刷新') }}
            </el-button>
          </div>
        </div>
      </template>

      <el-alert
        v-if="statsLoadFailed"
        type="error"
        :title="$t('获取统计数据失败')"
        :closable="false"
        show-icon
      />
      <div
        v-show="!statsLoadFailed"
        class="stats-overview"
      >
        <el-row :gutter="20">
          <el-col :span="8">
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
          <el-col :span="8">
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
          <el-col :span="8">
            <el-card class="stats-card">
              <div class="stats-item">
                <div class="stats-value">
                  {{ formatNumber(overallStats.total_views) }}
                </div>
                <div class="stats-label">
                  {{ $t('总浏览量') }} ({{ $t('全部') }})
                </div>
              </div>
            </el-card>
          </el-col>
        </el-row>
      </div>

      
      <div
        v-loading="loading"
        class="charts-section"
      >
        <el-row :gutter="20">
          <el-col :span="24">
            <el-card>
              <template #header>
                <div class="card-header">
                  <span>{{ $t('访问趋势') }} (Asia/Shanghai)</span>
                  <span v-if="!loading && !statsLoadFailed && overallStats.range_views != null && dateRange?.length === 2">
                    {{ dateRange[0] }} – {{ dateRange[1] }} · {{ $t('浏览量') }} {{ formatNumber(overallStats.range_views) }}
                  </span>
                </div>
              </template>
              <div
                ref="visitTrendChart"
                class="chart-container"
              />
            </el-card>
          </el-col>
        </el-row>
      </div>

      
      <div
        v-show="!statsLoadFailed"
        v-loading="loading"
        class="bottom-section"
      >
        <el-row :gutter="20">
          <el-col :span="12">
            <el-card>
              <template #header>
                <div class="card-header">
                  <span>{{ $t('热门卡片') }} · {{ $t('总浏览量') }}</span>
                </div>
              </template>
              <el-table
                :data="overallStats.top_cards"
                style="width: 100%"
              >
                <el-table-column
                  prop="title"
                  label="卡片标题"
                />
                <el-table-column
                  label="浏览量"
                >
                  <template #default="scope">
                    {{ formatNumber(scope.row.view_count ?? scope.row.viewCount) }}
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
                      @click="goToCardStats(scope.row.id)"
                    >
                      统计
                    </el-button>
                  </template>
                </el-table-column>
              </el-table>
            </el-card>
          </el-col>
          <el-col :span="12">
            <el-card>
              <template #header>
                <div class="card-header">
                  <span>{{ $t('最近活动') }} (Asia/Shanghai)</span>
                </div>
              </template>
              <el-table
                :data="overallStats.recent_activity"
                style="width: 100%"
              >
                <el-table-column
                  label="卡片标题"
                >
                  <template #default="scope">
                    {{ scope.row.card_title ?? scope.row.cardTitle }}
                  </template>
                </el-table-column>
                <el-table-column
                  prop="action"
                  label="操作"
                >
                  <template #default="scope">
                    <el-tag :type="getActionType(scope.row.action)">
                      {{ getActionText(scope.row.action) }}
                    </el-tag>
                  </template>
                </el-table-column>
                <el-table-column
                  prop="username"
                  label="用户"
                />
                <el-table-column
                  label="时间"
                >
                  <template #default="scope">
                    {{ scope.row.created_at ?? scope.row.createdAt }}
                  </template>
                </el-table-column>
              </el-table>
            </el-card>
          </el-col>
        </el-row>
      </div>
    </el-card>
  </div>
</template>

<script setup>
import { ref, reactive, onMounted, onBeforeUnmount, nextTick } from 'vue'
import { useRouter } from 'vue-router'
import { safeInit, safeDispose } from '@/utils/echarts'
import { getTikTokCardOverallStats } from '@/api/tiktokCard'

const router = useRouter();

const loading = ref(false);
const statsLoadFailed = ref(false)
const defaultDateRange = () => {
  const today = new Intl.DateTimeFormat('sv-SE', { timeZone: 'Asia/Shanghai' }).format(new Date())
  const start = new Date(`${today}T00:00:00Z`)
  start.setUTCDate(start.getUTCDate() - 7)
  return [start.toISOString().slice(0, 10), today]
}
const dateRange = ref(defaultDateRange())
const groupBy = ref('day')
const overallStats = reactive({
  total_cards: 0,
  active_cards: 0,
  total_views: 0,
  range_views: null,
  top_cards: [],
  stats_by_time: [],
  recent_activity: []
})

const visitTrendChart = ref(null);
let visitChartInstance = null
let latestRequest = 0

const fetchOverallStats = async () => {
  const request = ++latestRequest
  loading.value = true
  try {
    const [startDate, endDate] = dateRange.value
    const stats = await getTikTokCardOverallStats({ startDate, endDate, groupBy: groupBy.value })
    if (request !== latestRequest) return
    const trend = stats?.daily_stats ?? stats?.dailyStats
    if (!Array.isArray(trend)) throw new Error('Invalid TikTok trend')
    Object.assign(overallStats, {
      total_cards: stats.total_cards ?? stats.totalCards ?? 0,
      active_cards: stats.active_cards ?? stats.activeCards ?? 0,
      total_views: stats.total_views ?? stats.totalViews ?? 0,
      range_views: stats.range_views ?? stats.rangeViews,
      top_cards: stats.popular_cards ?? stats.popularCards ?? [],
      stats_by_time: trend,
      recent_activity: stats.recent_activity ?? stats.recentActivity ?? []
    })
    statsLoadFailed.value = false
    await nextTick()
    if (request === latestRequest) updateCharts()
  } catch {
    if (request !== latestRequest) return
    statsLoadFailed.value = true
    overallStats.stats_by_time = []
    overallStats.recent_activity = []
    safeDispose(visitChartInstance)
    visitChartInstance = null
  } finally {
    if (request === latestRequest) loading.value = false
  }
};

const refreshData = () => {
  fetchOverallStats()
};

const handleDateChange = () => {
  if (dateRange.value?.length !== 2) dateRange.value = defaultDateRange()
  fetchOverallStats()
};

const handleGroupByChange = () => {
  fetchOverallStats()
};

const updateCharts = () => {
  if (visitTrendChart.value) {
    visitChartInstance ??= safeInit(visitTrendChart.value)
    if (!visitChartInstance) return
    const dates = overallStats.stats_by_time.map(item => item.date)
    const views = overallStats.stats_by_time.map(item => item.view_count ?? item.viewCount ?? 0)
    
    visitChartInstance.setOption({
      tooltip: {
        trigger: 'axis'
      },
      xAxis: {
        type: 'category',
        data: dates
      },
      yAxis: {
        type: 'value'
      },
      series: [{
        name: '浏览量',
        type: 'line',
        data: views,
        smooth: true,
        areaStyle: {
          opacity: 0.3
        }
      }]
    })
  }
};

const goToCardStats = (cardId) => {
  router.push(`/tiktok-card-stats/${cardId}`)
};

const formatNumber = (num) => {
  if (!num) return '0'
  return num.toString().replace(/\B(?=(\d{3})+(?!\d))/g, ',')
};

const getActionType = (action) => {
  const types = {
    view: 'info'
  }
  return types[action] || 'info'
}

const getActionText = (action) => {
  const texts = {
    view: '浏览'
  }
  return texts[action] || action
}

onMounted(fetchOverallStats)
onBeforeUnmount(() => {
  latestRequest++
  safeDispose(visitChartInstance)
})
</script>

<style scoped>
.tiktok-card-stats-container {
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
  padding: 10px 0;
}

.stats-value {
  font-size: 24px;
  font-weight: bold;
  color: #4F46E5;
  margin-bottom: 5px;
}

.stats-label {
  font-size: 14px;
  color: #606266;
}

.charts-section {
  margin-bottom: 20px;
}

.chart-container {
  height: 300px;
}

.bottom-section {
  margin-top: 20px;
}
</style>
