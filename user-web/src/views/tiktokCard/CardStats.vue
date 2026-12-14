<template>
  <div class="tiktok-card-stats-container">
    <el-card class="box-card">
      <template #header>
        <div class="card-header">
          <span>TikTok卡片统计 - {{ cardInfo.title || (cardLoadFailed ? '加载失败' : '加载中...') }}</span>
          <div class="header-actions">
            <el-button @click="goBack">
              {{ $t('返回') }}
            </el-button>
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
        v-if="cardLoadFailed || statsLoadFailed"
        class="stats-alert"
        type="warning"
        show-icon
        :closable="false"
        :title="cardLoadFailed ? '这张卡片读不到了' : '统计数据读取失败'"
        :description="cardLoadFailed ? '卡片已被删除，或链接里的 id 不属于当前账号。下方的 0 与空图是「没读到」，不是「真的没有」。' : '卡片本身还在，但这一轮的统计没读到。下方的 0 与空图是「没读到」，不是「真的没有」——请点「刷新」重试。'"
      />

      
      <div
        v-if="cardInfo.id"
        class="card-info-section"
      >
        <el-row :gutter="20">
          <el-col :span="6">
            <el-image
              v-if="cardInfo.image_url"
              style="width: 100%; height: 200px"
              :src="cardInfo.image_url"
              :preview-src-list="[cardInfo.image_url]"
              fit="cover"
            >
              <template #error>
                <div class="img-error-fallback">
                  {{ $t('图片加载失败') }}
                </div>
              </template>
            </el-image>
          </el-col>
          <el-col :span="18">
            <el-descriptions
              :column="2"
              border
            >
              <el-descriptions-item label="卡片ID">
                {{ cardInfo.id }}
              </el-descriptions-item>
              <el-descriptions-item label="标题">
                {{ cardInfo.title }}
              </el-descriptions-item>
              <el-descriptions-item label="状态">
                <el-tag :type="cardInfo.is_active ? 'success' : 'danger'">
                  {{ cardInfo.is_active ? '激活' : '禁用' }}
                </el-tag>
              </el-descriptions-item>
              <el-descriptions-item label="创建时间">
                {{ fmtTime(cardInfo.created_at) }}
              </el-descriptions-item>
              <el-descriptions-item
                label="描述"
                :span="2"
              >
                {{ cardInfo.description }}
              </el-descriptions-item>
            </el-descriptions>
          </el-col>
        </el-row>
      </div>

      
      <div
        v-loading="loading"
        class="stats-overview"
      >
        <el-row :gutter="20">
          <el-col :span="24">
            <el-card class="stats-card">
              <div class="stats-item">
                <div class="stats-value">
                  {{ formatNumber(cardStats.viewCount) }}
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
                  <span v-if="!loading && !statsLoadFailed && cardStats.rangeViews != null && dateRange?.length === 2">
                    {{ dateRange[0] }} – {{ dateRange[1] }} · {{ $t('浏览量') }} {{ formatNumber(cardStats.rangeViews) }}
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
        v-loading="loading"
        class="bottom-section"
      >
        <el-row :gutter="20">
          <el-col :span="24">
            <el-card>
              <template #header>
                <div class="card-header">
                  <span>{{ $t('最近活动') }} (Asia/Shanghai)</span>
                </div>
              </template>
              <el-table
                :data="cardStats.recentActivity.filter(item => item.action === 'view')"
                style="width: 100%"
              >
                <el-table-column
                  prop="username"
                  label="用户"
                />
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
                  prop="ip_address"
                  label="IP地址"
                />
                <el-table-column
                  prop="created_at"
                  label="时间"
                >
                  <template #default="scope">
                    {{ scope.row.created_at }}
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
import { useRoute, useRouter } from 'vue-router'
import { safeInit, safeDispose } from '@/utils/echarts'
import { getTikTokCard, getTikTokCardStats } from '@/api/tiktokCard'
import { fmtTime } from '@/utils/time'

const route = useRoute();
const router = useRouter()

const loading = ref(false);
const cardId = ref(route.params.id)
const cardInfo = ref({})
const cardLoadFailed = ref(false)
const statsLoadFailed = ref(false)
const defaultDateRange = () => {
  const today = new Intl.DateTimeFormat('sv-SE', { timeZone: 'Asia/Shanghai' }).format(new Date())
  const start = new Date(`${today}T00:00:00Z`)
  start.setUTCDate(start.getUTCDate() - 7)
  return [start.toISOString().slice(0, 10), today]
}
const dateRange = ref(defaultDateRange())
const groupBy = ref('day')

const cardStats = reactive({
  cardId: 0,
  title: '',
  viewCount: 0,
  rangeViews: null,
  dailyStats: [],
  recentActivity: []
});

const visitTrendChart = ref(null);
let visitChartInstance = null
let latestRequest = 0

const fetchCardInfo = async () => {
  try {
    const res = await getTikTokCard(cardId.value)
    cardInfo.value = res || {}
    cardLoadFailed.value = !res?.id
  } catch  {
    cardInfo.value = {}
    cardLoadFailed.value = true
  }
};

const fetchCardStats = async () => {
  const request = ++latestRequest
  loading.value = true
  try {
    const [startDate, endDate] = dateRange.value
    const stats = await getTikTokCardStats(cardId.value, { startDate, endDate, groupBy: groupBy.value })
    if (request !== latestRequest) return
    if (!Array.isArray(stats?.daily_stats)) throw new Error('Invalid TikTok trend')
    cardStats.viewCount = stats.view_count ?? 0
    cardStats.rangeViews = stats.range_views
    cardStats.dailyStats = stats.daily_stats
    cardStats.recentActivity = Array.isArray(stats.recent_activity) ? stats.recent_activity : []
    statsLoadFailed.value = false
    await nextTick()
    if (request === latestRequest) updateCharts()
  } catch {
    if (request !== latestRequest) return
    statsLoadFailed.value = true
    Object.assign(cardStats, { viewCount: 0, rangeViews: null, dailyStats: [], recentActivity: [] })
    safeDispose(visitChartInstance)
    visitChartInstance = null
  } finally {
    if (request === latestRequest) loading.value = false
  }
};

const updateCharts = () => {
  visitChartInstance ??= safeInit(visitTrendChart.value)
  if (!visitChartInstance) return
  const visitOption = {
    title: {
      text: '访问量趋势',
      left: 'center'
    },
    tooltip: {
      trigger: 'axis'
    },
    xAxis: {
      type: 'category',
      data: cardStats.dailyStats.map(item => item.date)
    },
    yAxis: {
      type: 'value'
    },
    series: [
      {
        name: '浏览量',
        type: 'line',
        data: cardStats.dailyStats.map(item => item.view_count),
        smooth: true
      }
    ]
  }
  visitChartInstance.setOption(visitOption)
};

const handleResize = () => {
  if (visitChartInstance && !visitChartInstance.isDisposed()) visitChartInstance.resize()
};

const handleDateChange = () => {
  if (dateRange.value?.length !== 2) dateRange.value = defaultDateRange()
  fetchCardStats()
};

const handleGroupByChange = () => {
  fetchCardStats()
};

const refreshData = () => {
  fetchCardInfo()
  fetchCardStats()
};

const goBack = () => {
  router.go(-1)
};

const formatNumber = (num) => {
  if (!num) return '0'
  return num.toString().replace(/\B(?=(\d{3})+(?!\d))/g, ',')
};

const getActionType = (action) => {
  const actionMap = {
    view: 'info'
  }
  return actionMap[action] || 'info'
};

const getActionText = (action) => {
  const actionMap = {
    view: '浏览'
  }
  return actionMap[action] || action
};

onMounted(() => {
  window.addEventListener('resize', handleResize)

  fetchCardInfo()
  fetchCardStats()
});

onBeforeUnmount(() => {
  latestRequest++
  window.removeEventListener('resize', handleResize)
  safeDispose(visitChartInstance)
  visitChartInstance = null
});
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
}

.card-info-section {
  margin-bottom: 20px;
}

.stats-alert {
  margin-bottom: 16px;
}

.stats-overview {
  margin-bottom: 20px;
}

.charts-section {
  margin-bottom: 20px;
}

.bottom-section {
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
  color: #909399;
}

.chart-container {
  height: 300px;
  width: 100%;
}
</style>
