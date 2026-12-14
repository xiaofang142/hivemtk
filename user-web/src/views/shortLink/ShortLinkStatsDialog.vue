<template>
  <el-dialog
    v-model="statsDialogVisible"
    :title="showingAll ? $t('总体统计') : $t('短链统计')"
    width="80%"
    top="5vh"
    @close="clearStatistics"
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
</template>

<script setup>
import { nextTick, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import { shortLinkApi } from '@/api/shortLink'
import { safeInit, safeDispose } from '@/utils/echarts'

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

const statsLoading = ref(false)
const statsDialogVisible = ref(false)
const currentStats = ref({})
const currentStatsWindow = ref({ params: {}, dates: [] })
const trendChartRef = ref(null)
const deviceChartRef = ref(null)

const showingAll = ref(false)
let activeWindow = null
let trendChart = null
let deviceChart = null

function clearStatistics() {
  activeWindow = null
  safeDispose(trendChart)
  safeDispose(deviceChart)
  trendChart = null
  deviceChart = null
}

onBeforeUnmount(clearStatistics)

async function loadStatistics(allLinks, request) {
  clearStatistics()
  const dateWindow = createStatsWindow()
  activeWindow = dateWindow
  currentStatsWindow.value = dateWindow
  currentStats.value = {}
  showingAll.value = allLinks
  statsDialogVisible.value = true
  statsLoading.value = true
  try {
    const response = await request(dateWindow.params)
    if (activeWindow !== dateWindow) return
    currentStats.value = normalizeStats(response, dateWindow.dates)
    await nextTick()
    if (activeWindow === dateWindow) initCharts(currentStats.value)
  } catch {
    if (activeWindow === dateWindow) ElMessage.error(i18n.global.t('获取统计数据失败'))
  } finally {
    if (activeWindow === dateWindow) statsLoading.value = false
  }
}

defineExpose({
  open: id => loadStatistics(false, params => shortLinkApi.getStats(id, params)),
  openAll: () => loadStatistics(true, params => shortLinkApi.getAllStats(params))
})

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
</script>

<style lang="scss" scoped>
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
</style>
