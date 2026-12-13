<template>
  <div class="short-link-stats-container">
    <div class="page-header">
      <h2>{{ $t('短链统计') }}</h2>
      <div class="action-buttons">
        <el-button
          type="primary"
          @click="handleAllStats"
        >
          <el-icon><DataAnalysis /></el-icon>
          {{ $t('总体统计') }}
        </el-button>
      </div>
    </div>

    
    <div class="search-form">
      <el-form
        :inline="true"
        :model="searchForm"
        class="search-form-content"
      >
        <el-form-item :label="$t('短码')">
          <el-input
            v-model="searchForm.short_code"
            :placeholder="$t('请输入短码')"
            clearable
          />
        </el-form-item>
        <el-form-item :label="$t('原始URL')">
          <el-input
            v-model="searchForm.original_url"
            :placeholder="$t('请输入原始URL')"
            clearable
          />
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            @click="handleSearch"
          >
            <el-icon><Search /></el-icon>
            {{ $t('搜索') }}
          </el-button>
          <el-button @click="resetSearch">
            <el-icon><RefreshRight /></el-icon>
            {{ $t('重置') }}
          </el-button>
        </el-form-item>
      </el-form>
    </div>

    
    <el-table
      v-loading="loading"
      :data="shortLinkList"
      border
      style="width: 100%"
    >
      <el-table-column
        prop="id"
        label="ID"
        width="80"
      />
      <el-table-column
        prop="short_code"
        :label="$t('短码')"
        width="120"
      />
      <el-table-column
        prop="original_url"
        :label="$t('原始URL')"
        min-width="200"
        show-overflow-tooltip
      />
      <el-table-column
        prop="title"
        :label="$t('标题')"
        min-width="150"
        show-overflow-tooltip
      />
      <el-table-column
        prop="click_count"
        :label="$t('累计点击次数')"
        width="120"
      />
      <el-table-column
        prop="status_str"
        :label="$t('状态')"
        width="100"
      >
        <template #default="scope">
          <el-tag :type="getStatusType(scope.row)">
            {{ scope.row.status_str }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column
        label="操作"
        width="200"
        fixed="right"
      >
        <template #default="scope">
          <el-button
            type="primary"
            size="small"
            @click="handleStats(scope.row)"
          >
            <el-icon><DataAnalysis /></el-icon>
            统计
          </el-button>
          <el-button
            type="success"
            size="small"
            @click="handleShare(scope.row)"
          >
            <el-icon><Share /></el-icon>
            分享
          </el-button>
        </template>
      </el-table-column>
    </el-table>

    
    <div class="pagination-container">
      <el-pagination
        :current-page="pagination.page"
        :page-size="pagination.pageSize"
        :page-sizes="[10, 20, 50, 100]"
        layout="total, sizes, prev, pager, next, jumper"
        :total="pagination.total"
        @size-change="handleSizeChange"
        @current-change="handleCurrentChange"
      />
    </div>

    
    <el-dialog
      v-model="statsDialogVisible"
      title="短链统计"
      width="80%"
      top="5vh"
    >
      <div
        v-loading="statsLoading"
        class="stats-content"
      >
        <p class="stats-window">
          {{ tStats('dateWindow') }}: {{ currentStatsWindow.params.start_date }} – {{ currentStatsWindow.params.end_date }} (Asia/Shanghai)
        </p>
        <div class="stats-summary">
          <el-row :gutter="20">
            <el-col :span="6">
              <el-card class="stats-card">
                <div class="stats-item">
                  <div class="stats-value">
                    {{ currentStats.total_access ?? '--' }}
                  </div>
                  <div class="stats-label">
                    {{ tStats('totalAccess') }}
                  </div>
                </div>
              </el-card>
            </el-col>
            <el-col :span="6">
              <el-card class="stats-card">
                <div class="stats-item">
                  <div class="stats-value">
                    {{ currentStats.today_access ?? '--' }}
                  </div>
                  <div class="stats-label">
                    {{ tStats('todayAccess') }}
                  </div>
                </div>
              </el-card>
            </el-col>
            <el-col :span="6">
              <el-card class="stats-card">
                <div class="stats-item">
                  <div class="stats-value">
                    {{ currentStats.yesterday_access ?? '--' }}
                  </div>
                  <div class="stats-label">
                    {{ tStats('yesterdayAccess') }}
                  </div>
                </div>
              </el-card>
            </el-col>
            <el-col :span="6">
              <el-card class="stats-card">
                <div class="stats-item">
                  <div class="stats-value">
                    {{ currentStats.avg_daily_access ?? '--' }}
                  </div>
                  <div class="stats-label">
                    {{ tStats('averageAccess') }}
                  </div>
                </div>
              </el-card>
            </el-col>
          </el-row>
        </div>

        <div class="stats-charts">
          <el-row :gutter="20">
            <el-col :span="16">
              <el-card>
                <div class="chart-title">
                  七日访问趋势
                </div>
                <div
                  ref="trendChartRef"
                  class="chart-container"
                />
              </el-card>
            </el-col>
            <el-col :span="8">
              <el-card>
                <div class="chart-title">
                  设备类型分布
                </div>
                <div
                  ref="deviceChartRef"
                  class="chart-container"
                />
              </el-card>
            </el-col>
          </el-row>
        </div>
      </div>
    </el-dialog>

    
    <el-dialog
      v-model="allStatsDialogVisible"
      title="总体统计"
      width="80%"
      top="5vh"
    >
      <div
        v-loading="allStatsLoading"
        class="stats-content"
      >
        <p class="stats-window">
          {{ tStats('dateWindow') }}: {{ allStatsWindow.params.start_date }} – {{ allStatsWindow.params.end_date }} (Asia/Shanghai)
        </p>
        <div class="stats-summary">
          <el-row :gutter="20">
            <el-col :span="6">
              <el-card class="stats-card">
                <div class="stats-item">
                  <div class="stats-value">
                    {{ allStats.total_access ?? '--' }}
                  </div>
                  <div class="stats-label">
                    {{ tStats('totalAccess') }}
                  </div>
                </div>
              </el-card>
            </el-col>
            <el-col :span="6">
              <el-card class="stats-card">
                <div class="stats-item">
                  <div class="stats-value">
                    {{ allStats.today_access ?? '--' }}
                  </div>
                  <div class="stats-label">
                    {{ tStats('todayAccess') }}
                  </div>
                </div>
              </el-card>
            </el-col>
            <el-col :span="6">
              <el-card class="stats-card">
                <div class="stats-item">
                  <div class="stats-value">
                    {{ allStats.yesterday_access ?? '--' }}
                  </div>
                  <div class="stats-label">
                    {{ tStats('yesterdayAccess') }}
                  </div>
                </div>
              </el-card>
            </el-col>
            <el-col :span="6">
              <el-card class="stats-card">
                <div class="stats-item">
                  <div class="stats-value">
                    {{ allStats.avg_daily_access ?? '--' }}
                  </div>
                  <div class="stats-label">
                    {{ tStats('averageAccess') }}
                  </div>
                </div>
              </el-card>
            </el-col>
          </el-row>
        </div>

        <div class="stats-charts">
          <el-row :gutter="20">
            <el-col :span="16">
              <el-card>
                <div class="chart-title">
                  七日访问趋势
                </div>
                <div
                  ref="allTrendChartRef"
                  class="chart-container"
                />
              </el-card>
            </el-col>
            <el-col :span="8">
              <el-card>
                <div class="chart-title">
                  设备类型分布
                </div>
                <div
                  ref="allDeviceChartRef"
                  class="chart-container"
                />
              </el-card>
            </el-col>
          </el-row>
        </div>
      </div>
    </el-dialog>

    
    <el-dialog
      v-model="shareDialogVisible"
      title="分享短链"
      width="500px"
    >
      <div
        v-loading="shareLoading"
        class="share-content"
      >
        <el-form label-width="80px">
          <el-form-item label="短链地址">
            <el-input
              v-model="shareData.short_url"
              readonly
            >
              <template #append>
                <el-button @click="copyToClipboard(shareData.short_url)">
                  复制
                </el-button>
              </template>
            </el-input>
          </el-form-item>
          <el-form-item label="二维码">
            <div class="qr-code-container">
              <img
                v-if="shareData.qr_code"
                :src="shareData.qr_code"
                alt="二维码"
              >
              <div
                v-else
                class="qr-code-placeholder"
              >
                二维码生成中...
              </div>
            </div>
          </el-form-item>
        </el-form>
      </div>
    </el-dialog>
  </div>
</template>

<script setup>
import i18n from '@/i18n'

import { ref, reactive, onMounted, onBeforeUnmount, nextTick } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import { DataAnalysis, Share, Search, RefreshRight } from '@element-plus/icons-vue'
import { shortLinkApi } from '@/api/shortLink'
import { safeInit, safeDispose } from '@/utils/echarts'
import { copyToClipboard as writeClipboard } from '@/utils/clipboard.js'

const { t: tStats } = useI18n({
  useScope: 'local',
  messages: {
    zh: {
      totalAccess: () => '近七日访问次数',
      todayAccess: () => '今日访问次数',
      yesterdayAccess: () => '昨日访问次数',
      averageAccess: () => '七日日均访问次数',
      dateWindow: () => '统计周期'
    },
    en: {
      totalAccess: () => 'Visits in the last 7 days',
      todayAccess: () => 'Visits today',
      yesterdayAccess: () => 'Visits yesterday',
      averageAccess: () => 'Daily average over 7 days',
      dateWindow: () => 'Date range'
    },
    ja: {
      totalAccess: () => '過去7日間のアクセス数',
      todayAccess: () => '今日のアクセス数',
      yesterdayAccess: () => '昨日のアクセス数',
      averageAccess: () => '7日間の1日平均アクセス数',
      dateWindow: () => '集計期間'
    },
    de: {
      totalAccess: () => 'Aufrufe der letzten 7 Tage',
      todayAccess: () => 'Aufrufe heute',
      yesterdayAccess: () => 'Aufrufe gestern',
      averageAccess: () => 'Tagesdurchschnitt über 7 Tage',
      dateWindow: () => 'Zeitraum'
    },
    ru: {
      totalAccess: () => 'Посещения за 7 дней',
      todayAccess: () => 'Посещения сегодня',
      yesterdayAccess: () => 'Посещения вчера',
      averageAccess: () => 'Среднее за день за 7 дней',
      dateWindow: () => 'Период'
    },
    pt: {
      totalAccess: () => 'Visitas nos últimos 7 dias',
      todayAccess: () => 'Visitas hoje',
      yesterdayAccess: () => 'Visitas ontem',
      averageAccess: () => 'Média diária em 7 dias',
      dateWindow: () => 'Período'
    },
    fr: {
      totalAccess: () => 'Visites des 7 derniers jours',
      todayAccess: () => 'Visites aujourd’hui',
      yesterdayAccess: () => 'Visites hier',
      averageAccess: () => 'Moyenne quotidienne sur 7 jours',
      dateWindow: () => 'Période'
    },
    es: {
      totalAccess: () => 'Visitas de los últimos 7 días',
      todayAccess: () => 'Visitas hoy',
      yesterdayAccess: () => 'Visitas ayer',
      averageAccess: () => 'Promedio diario de 7 días',
      dateWindow: () => 'Período'
    },
    ar: {
      totalAccess: () => 'الزيارات خلال آخر 7 أيام',
      todayAccess: () => 'زيارات اليوم',
      yesterdayAccess: () => 'زيارات الأمس',
      averageAccess: () => 'المتوسط اليومي خلال 7 أيام',
      dateWindow: () => 'الفترة'
    }
  }
})

const loading = ref(false);
const statsLoading = ref(false)
const allStatsLoading = ref(false)
const shareLoading = ref(false)
const shortLinkList = ref([])
const statsDialogVisible = ref(false)
const allStatsDialogVisible = ref(false)
const shareDialogVisible = ref(false)
const currentStats = ref({})
const allStats = ref({})
const currentStatsWindow = ref({ params: {}, dates: [] })
const allStatsWindow = ref({ params: {}, dates: [] })
const shareData = ref({})

const trendChartRef = ref(null);
const deviceChartRef = ref(null)
const allTrendChartRef = ref(null)
const allDeviceChartRef = ref(null)

let trendChart = null;
let deviceChart = null
let allTrendChart = null
let allDeviceChart = null

const searchForm = reactive({
  short_code: '',
  original_url: ''
});

const pagination = reactive({
  page: 1,
  pageSize: 10,
  total: 0
});

onMounted(() => {
  fetchShortLinkList()
  window.addEventListener('resize', resizeCharts)
});

onBeforeUnmount(() => {
  window.removeEventListener('resize', resizeCharts)
  safeDispose(trendChart)
  safeDispose(deviceChart)
  safeDispose(allTrendChart)
  safeDispose(allDeviceChart)
})

const resizeCharts = () => {
  trendChart?.resize()
  deviceChart?.resize()
  allTrendChart?.resize()
  allDeviceChart?.resize()
}

const fetchShortLinkList = async () => {
  loading.value = true
  try {
    const params = {
      page: pagination.page,
      page_size: pagination.pageSize,
      short_code: searchForm.short_code,
      original_url: searchForm.original_url
    }
    const res = await shortLinkApi.getList(params)
    shortLinkList.value = res.list || [];
    pagination.total = res.total || 0
  } catch (error) {
    ElMessage.error(i18n.global.t('获取短链列表失败'))
    console.error(error)
  } finally {
    loading.value = false
  }
};

const getStatusType = (row) => {
  if (row.status === 2)
    return 'danger';
  if (row.expire_time && new Date(row.expire_time) < new Date())
    return 'warning';
  return 'success';
}

const handleSearch = () => {
  pagination.page = 1
  fetchShortLinkList()
}

const resetSearch = () => {
  searchForm.short_code = ''
  searchForm.original_url = ''
  pagination.page = 1
  fetchShortLinkList()
}

const handleSizeChange = (val) => {
  pagination.pageSize = val
  pagination.page = 1
  fetchShortLinkList()
}

const handleCurrentChange = (val) => {
  pagination.page = val
  fetchShortLinkList()
}

const handleStats = async (row) => {
  const dateWindow = createStatsWindow()
  currentStatsWindow.value = dateWindow
  currentStats.value = {}
  safeDispose(trendChart)
  safeDispose(deviceChart)
  trendChart = null
  deviceChart = null
  statsDialogVisible.value = true
  statsLoading.value = true
  
  try {
    const res = await shortLinkApi.getStats(row.id, dateWindow.params)
    currentStats.value = normalizeStats(res, dateWindow.dates)

    await nextTick();
    initCharts(currentStats.value)
  } catch (error) {
    ElMessage.error(i18n.global.t('获取统计数据失败'))
    console.error(error)
  } finally {
    statsLoading.value = false
  }
}

const handleAllStats = async () => {
  const dateWindow = createStatsWindow()
  allStatsWindow.value = dateWindow
  allStats.value = {}
  safeDispose(allTrendChart)
  safeDispose(allDeviceChart)
  allTrendChart = null
  allDeviceChart = null
  allStatsDialogVisible.value = true
  allStatsLoading.value = true
  
  try {
    const res = await shortLinkApi.getAllStats(dateWindow.params)
    allStats.value = normalizeStats(res, dateWindow.dates)

    await nextTick();
    initAllCharts(allStats.value)
  } catch (error) {
    ElMessage.error(i18n.global.t('获取统计数据失败'))
    console.error(error)
  } finally {
    allStatsLoading.value = false
  }
}

const handleShare = async (row) => {
  shareDialogVisible.value = true
  shareLoading.value = true
  
  try {
    const res = await shortLinkApi.share(row.id)
    shareData.value = res;
  } catch (error) {
    ElMessage.error(i18n.global.t('获取分享信息失败'))
    console.error(error)
  } finally {
    shareLoading.value = false
  }
}

const copyToClipboard = async (text) => {
  const copied = await writeClipboard(text)
  if (copied) {
    ElMessage.success(i18n.global.t('复制成功'))
  } else {
    ElMessage.error(i18n.global.t('复制失败'))
  }
}

const createStatsWindow = () => {
  const dateParts = new Intl.DateTimeFormat('en', {
    timeZone: 'Asia/Shanghai',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit'
  }).formatToParts(new Date())
  const calendarDate = Object.fromEntries(dateParts.map(part => [part.type, part.value]))
  const today = Date.UTC(Number(calendarDate.year), Number(calendarDate.month) - 1, Number(calendarDate.day))
  const dates = Array.from({ length: 7 }, (_, index) => {
    const date = new Date(today)
    date.setUTCDate(date.getUTCDate() - 6 + index)
    return date.toISOString().slice(0, 10)
  })
  return { dates, params: { start_date: dates[0], end_date: dates[6] } }
}

const isAccessCount = count => Number.isInteger(count) && count >= 0

const normalizeStats = (response, dates) => {
  const hasAccessCounts = isAccessCount(response?.total_access) && isAccessCount(response?.today_access)
  const dailyRows = response?.daily_stats
  const hasDailyRows = hasAccessCounts && (
    (Array.isArray(dailyRows) &&
      dailyRows.every(row => dates.includes(row?.date) && isAccessCount(row?.count)) &&
      dailyRows.reduce((total, row) => total + row.count, 0) === response.total_access) ||
    (dailyRows === null && response.total_access === 0)
  )
  const accessByDate = new Map(hasDailyRows ? (dailyRows || []).map(row => [row.date, row.count]) : [])
  const dailyStats = hasDailyRows ? dates.map(date => ({ date, count: accessByDate.get(date) ?? 0 })) : []
  const deviceStats = Array.isArray(response?.device_type_stats)
    ? response.device_type_stats.filter(row => typeof row?.device_type === 'string' && isAccessCount(row?.count))
    : []

  return {
    total_access: isAccessCount(response?.total_access) ? response.total_access : undefined,
    today_access: isAccessCount(response?.today_access) ? response.today_access : undefined,
    yesterday_access: hasDailyRows ? dailyStats[5].count : undefined,
    avg_daily_access: hasDailyRows ? Number((dailyStats.reduce((total, day) => total + day.count, 0) / dates.length).toFixed(1)) : undefined,
    daily_stats: dailyStats,
    device_type_stats: deviceStats
  }
}

const initCharts = (statistics) => {
  trendChart = safeInit(trendChartRef.value);
  const trendOption = {
    title: {
      show: false
    },
    tooltip: {
      trigger: 'axis'
    },
    legend: {
      data: ['访问量']
    },
    grid: {
      left: '3%',
      right: '4%',
      bottom: '3%',
      containLabel: true
    },
    xAxis: {
      type: 'category',
      boundaryGap: false,
      data: statistics.daily_stats.map(item => item.date)
    },
    yAxis: {
      type: 'value'
    },
    series: [
      {
        name: '访问量',
        type: 'line',
        stack: 'Total',
        smooth: true,
        data: statistics.daily_stats.map(item => item.count)
      }
    ]
  }
  trendChart.setOption(trendOption)
  
  deviceChart = safeInit(deviceChartRef.value);
  const deviceOption = {
    title: {
      show: false
    },
    tooltip: {
      trigger: 'item',
      formatter: '{a} <br/>{b}: {c} ({d}%)'
    },
    legend: {
      orient: 'vertical',
      left: 10
    },
    series: [
      {
        name: '设备类型',
        type: 'pie',
        radius: ['50%', '70%'],
        avoidLabelOverlap: false,
        label: {
          show: false,
          position: 'center'
        },
        emphasis: {
          label: {
            show: true,
            fontSize: '18',
            fontWeight: 'bold'
          }
        },
        labelLine: {
          show: false
        },
        data: statistics.device_type_stats.map(item => ({ name: item.device_type, value: item.count }))
      }
    ]
  }
  deviceChart.setOption(deviceOption)
}

const initAllCharts = (statistics) => {
  allTrendChart = safeInit(allTrendChartRef.value);
  const trendOption = {
    title: {
      show: false
    },
    tooltip: {
      trigger: 'axis'
    },
    legend: {
      data: ['访问量']
    },
    grid: {
      left: '3%',
      right: '4%',
      bottom: '3%',
      containLabel: true
    },
    xAxis: {
      type: 'category',
      boundaryGap: false,
      data: statistics.daily_stats.map(item => item.date)
    },
    yAxis: {
      type: 'value'
    },
    series: [
      {
        name: '访问量',
        type: 'line',
        stack: 'Total',
        smooth: true,
        data: statistics.daily_stats.map(item => item.count)
      }
    ]
  }
  allTrendChart.setOption(trendOption)
  
  allDeviceChart = safeInit(allDeviceChartRef.value);
  const deviceOption = {
    title: {
      show: false
    },
    tooltip: {
      trigger: 'item',
      formatter: '{a} <br/>{b}: {c} ({d}%)'
    },
    legend: {
      orient: 'vertical',
      left: 10
    },
    series: [
      {
        name: '设备类型',
        type: 'pie',
        radius: ['50%', '70%'],
        avoidLabelOverlap: false,
        label: {
          show: false,
          position: 'center'
        },
        emphasis: {
          label: {
            show: true,
            fontSize: '18',
            fontWeight: 'bold'
          }
        },
        labelLine: {
          show: false
        },
        data: statistics.device_type_stats.map(item => ({ name: item.device_type, value: item.count }))
      }
    ]
  }
  allDeviceChart.setOption(deviceOption)
}
</script>

<style lang="scss" scoped>
.short-link-stats-container {
  padding: 20px;
  
  .page-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 20px;
    
    h2 {
      margin: 0;
      font-size: 24px;
      color: #303133;
    }
    
    .action-buttons {
      display: flex;
      gap: 10px;
    }
  }
  
  .search-form {
    margin-bottom: 20px;
    padding: 15px;
    background-color: #f5f7fa;
    border-radius: 4px;
    
    .search-form-content {
      margin: 0;
    }
  }
  
  .pagination-container {
    margin-top: 20px;
    display: flex;
    justify-content: center;
  }
  
  .stats-content {
    .stats-window {
      margin: 0 0 16px;
      color: #606266;
    }

    .stats-summary {
      margin-bottom: 20px;
      
      .stats-card {
        text-align: center;
        
        .stats-item {
          padding: 10px 0;
          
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
        }
      }
    }
    
    .stats-charts {
      .chart-title {
        font-size: 16px;
        font-weight: bold;
        margin-bottom: 10px;
        text-align: center;
      }
      
      .chart-container {
        height: 300px;
      }
    }
  }
  
  .share-content {
    .qr-code-container {
      display: flex;
      justify-content: center;
      align-items: center;
      padding: 10px;
      
      img {
        width: 200px;
        height: 200px;
      }
      
      .qr-code-placeholder {
        width: 200px;
        height: 200px;
        display: flex;
        justify-content: center;
        align-items: center;
        background-color: #f5f7fa;
        color: #909399;
      }
    }
  }
}
</style>
