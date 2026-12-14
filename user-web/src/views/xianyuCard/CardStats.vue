<template>
  <div class="xianyu-card-detail-stats">
    <el-card class="box-card">
      <template #header>
        <div class="card-header">
          <span>{{ $t('闲鱼卡片详情统计') }}</span>
          <div class="header-actions">
            <el-button
              icon="ArrowLeft"
              @click="goBack"
            >
              {{ $t('返回') }}
            </el-button>
            <el-date-picker
              v-model="dateRange"
              type="daterange"
              range-separator="至"
              start-placeholder="开始日期"
              end-placeholder="结束日期"
              value-format="YYYY-MM-DD"
              @change="resetPageAndFetch"
            />
            <el-select
              v-model="groupBy"
              :placeholder="$t('分组方式')"
              @change="resetPageAndFetch"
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
        v-if="cardLoadFailed"
        class="stats-alert"
        type="warning"
        show-icon
        :closable="false"
        title="这张卡片读不到了"
        description="卡片已被删除，或链接里的 id 不属于当前账号。下方信息栏因此整块隐藏，统计里的 0 与空图是「没读到」，不是「真的没有」。"
      />
      <el-alert
        v-else-if="statsLoadFailed"
        class="stats-alert"
        type="error"
        show-icon
        :closable="false"
        title="统计数据读取失败"
        description="卡片本身还在，但这一轮的统计没读到。下方的 0 与空图是「没读到」，不是「真的没有」——请点「刷新」重试。"
      />

      <div
        v-if="cardInfo"
        class="card-info"
      >
        <el-descriptions
          :column="3"
          border
        >
          <el-descriptions-item label="卡片标题">
            {{ cardInfo.title }}
          </el-descriptions-item>
          <el-descriptions-item label="描述">
            {{ cardInfo.description }}
          </el-descriptions-item>
          <el-descriptions-item label="状态">
            <el-tag :type="cardInfo.is_active ? 'success' : 'danger'">
              {{ cardInfo.is_active ? '激活' : '禁用' }}
            </el-tag>
          </el-descriptions-item>
          <el-descriptions-item label="创建时间">
            {{ fmtTime(cardInfo.created_at) }}
          </el-descriptions-item>
          <el-descriptions-item label="总浏览量">
            {{ cardInfo.view_count || 0 }}
          </el-descriptions-item>
          <el-descriptions-item label="总点击量">
            {{ cardInfo.click_count || 0 }}
          </el-descriptions-item>
        </el-descriptions>
      </div>

      
      <div class="stats-overview">
        <el-row :gutter="20">
          <el-col :span="6">
            <el-card class="stats-card">
              <div class="stats-item">
                <div class="stats-value">
                  {{ formatNumber(statsData.total_views) }}
                </div>
                <div class="stats-label">
                  浏览量
                </div>
              </div>
            </el-card>
          </el-col>
          <el-col :span="6">
            <el-card class="stats-card">
              <div class="stats-item">
                <div class="stats-value">
                  {{ formatNumber(statsData.total_clicks) }}
                </div>
                <div class="stats-label">
                  点击量
                </div>
              </div>
            </el-card>
          </el-col>
          <el-col :span="6">
            <el-card class="stats-card">
              <div class="stats-item">
                <div class="stats-value">
                  {{ formatNumber(statsData.total_shares) }}
                </div>
                <div class="stats-label">
                  分享量
                </div>
              </div>
            </el-card>
          </el-col>
          <el-col :span="6">
            <el-card class="stats-card">
              <div class="stats-item">
                <div class="stats-value">
                  {{ formatPercent(statsData.click_rate) }}
                </div>
                <div class="stats-label">
                  点击率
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

      
      <div class="detail-table">
        <el-card>
          <div class="table-title">
            详细访问记录
          </div>
          <el-table
            v-loading="loading"
            :data="detailData"
            style="width: 100%"
          >
            <el-table-column
              prop="date"
              label="日期"
              width="120"
            >
              <template #default="scope">
                {{ toBusinessDate(scope.row.date) }}
              </template>
            </el-table-column>
            <el-table-column
              prop="views"
              label="浏览量"
              width="100"
            />
            <el-table-column
              prop="clicks"
              label="点击量"
              width="100"
            />
            <el-table-column
              prop="shares"
              label="分享量"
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
              prop="unique_visitors"
              label="独立访客"
              width="100"
            />
          </el-table>
          
          
          <div class="pagination-container">
            <el-pagination
              v-model:current-page="pagination.page"
              v-model:page-size="pagination.page_size"
              :page-sizes="[10, 20, 50, 100]"
              :total="pagination.total"
              layout="total, sizes, prev, pager, next, jumper"
              @size-change="handleSizeChange"
              @current-change="handleCurrentChange"
            />
          </div>
        </el-card>
      </div>
    </el-card>
  </div>
</template>

<script setup>
import { ref, reactive, onMounted, onUnmounted } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { safeInit, safeDispose } from '@/utils/echarts'
import { getXianyuCard, getXianyuCardStats } from '@/api/xianyuCard'
import { fmtTime } from '@/utils/time'

const router = useRouter()
const route = useRoute()
const loading = ref(false)

const cardId = ref(route.params.id);

const cardLoadFailed = ref(false)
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

const cardInfo = ref(null);

const statsData = ref({})

const chartData = reactive({
  views: [],
  clicks: [],
  dates: []
})

const detailData = ref([])

const pagination = reactive({
  page: 1,
  page_size: 10,
  total: 0
});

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

const toBusinessDate = value => value?.slice(0, 10) || ''

const goBack = () => {
  router.back()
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

const fetchCardInfo = async () => {
  try {
    const res = await getXianyuCard(cardId.value)
    cardInfo.value = res || null
    cardLoadFailed.value = !res?.id
  } catch {
    cardLoadFailed.value = true
  }
};

const showStats = (result) => {
  statsData.value = result?.stats || {}
  chartData.dates = (result?.chart?.dates || []).map(toBusinessDate)
  chartData.views = result?.chart?.views || []
  chartData.clicks = result?.chart?.clicks || []
  detailData.value = result?.details?.list || []
  pagination.total = result?.details?.total || 0
  initCharts()
}

const fetchStats = async () => {
  const request = ++latestRequest
  loading.value = true
  if (dateRange.value?.length !== 2) dateRange.value = defaultRange()
  const [start, end] = dateRange.value.map(date => date instanceof Date ? localDate.format(date) : date)
  try {
    const result = await getXianyuCardStats(cardId.value, {
      start_date: start,
      end_date: end,
      group_by: groupBy.value,
      page: pagination.page,
      page_size: pagination.page_size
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

const resetPageAndFetch = () => {
  pagination.page = 1
  fetchStats()
};

const handleSizeChange = (size) => {
  pagination.page_size = size
  resetPageAndFetch()
};

const handleCurrentChange = (page) => {
  pagination.page = page
  fetchStats()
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
  fetchCardInfo()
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
.xianyu-card-detail-stats {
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

.card-info {
  margin-bottom: 20px;
}

.stats-alert {
  margin-bottom: 20px;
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

.chart-title,
.table-title {
  font-size: 16px;
  font-weight: 500;
  margin-bottom: 15px;
}

.chart {
  width: 100%;
  height: 300px;
}

.detail-table {
  margin-top: 20px;
}

.pagination-container {
  margin-top: 20px;
  display: flex;
  justify-content: flex-end;
}
</style>
