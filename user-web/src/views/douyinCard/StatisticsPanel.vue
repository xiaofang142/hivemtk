<template>
  <div class="douyin-card-stats-container">
    <el-card>
      <template #header>
        <div class="card-header">
          <span>{{ $t('douyinStats.title') }}<template v-if="card?.title"> · {{ card.title }}</template></span>
          <div class="header-actions">
            <el-button
              v-if="single"
              @click="router.go(-1)"
            >
              {{ $t('返回') }}
            </el-button>
            <template v-if="validId">
              <el-date-picker
                v-model="dateRange"
                type="daterange"
                :range-separator="$t('douyinStats.separator')"
                :start-placeholder="$t('douyinStats.from')"
                :end-placeholder="$t('douyinStats.to')"
                @change="loadStats"
              />
              <el-select
                v-model="groupBy"
                :aria-label="$t('分组方式')"
                style="width: 120px"
                @change="loadStats"
              >
                <el-option
                  :label="$t('douyinStats.daily')"
                  value="day"
                />
                <el-option
                  :label="$t('douyinStats.weekly')"
                  value="week"
                />
                <el-option
                  :label="$t('douyinStats.monthly')"
                  value="month"
                />
              </el-select>
              <el-button
                type="primary"
                :loading="loading || cardLoading"
                @click="refresh"
              >
                {{ $t('刷新') }}
              </el-button>
            </template>
          </div>
        </div>
        <div
          v-if="validId"
          class="filter-scope"
        >
          {{ $t('douyinStats.scope') }}
        </div>
      </template>
      <el-alert
        v-if="!validId || cardFailed"
        type="warning"
        :closable="false"
        :title="$t(validId ? 'douyinStats.cardFailed' : 'douyinStats.invalid')"
      />
      <slot
        v-if="card"
        name="details"
        :card="card"
      />
      <el-alert
        v-if="failed"
        type="warning"
        :closable="false"
        :title="$t('douyinStats.failed')"
      />
      <div
        v-if="statistics"
        v-loading="loading"
      >
        <div class="stats-overview">
          <el-card
            v-for="metric in metrics"
            :key="metric.label"
            class="stats-card"
          >
            <div class="stats-value">
              {{ metric.value.toLocaleString() }}
            </div>
            <div class="stats-label">
              {{ metric.label }}
            </div>
          </el-card>
        </div>
        <el-card :header="$t('访问趋势')">
          <div
            v-if="statistics.dailyStats.length"
            ref="trendContainer"
            class="chart-container"
          />
          <el-empty
            v-else
            :description="$t('douyinStats.empty')"
            :image-size="64"
          />
        </el-card>
        <div class="bottom-section">
          <slot :statistics="statistics" />
        </div>
      </div>
    </el-card>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import i18n from '@/i18n'
import { getDouyinCard, getDouyinCardOverallStats, getDouyinCardStats } from '@/api/douyinCard'
import { safeDispose, safeInit } from '@/utils/echarts'

const props = defineProps({ cardId: { type: String, default: null } })
const router = useRouter()
const { t } = i18n.global
const single = computed(() => props.cardId !== null)
const validId = computed(() => !single.value || (/^[1-9]\d{0,9}$/.test(props.cardId) && isCardId(Number(props.cardId))))
const today = new Date()
const firstDay = new Date(today)
firstDay.setDate(today.getDate() - 6)
const dateRange = ref([firstDay, today])
const groupBy = ref('day')
const statistics = shallowRef(null)
const card = shallowRef(null)
const cardFailed = ref(false)
const failed = ref(false)
const loading = ref(false)
const cardLoading = ref(false)
const trendContainer = ref(null)
let chart = null
let cardVersion = 0
let statsVersion = 0

const metrics = computed(() => {
  const stats = statistics.value
  if (!stats) return []
  if (single.value) return [{ label: t('总浏览量'), value: stats.viewCount }]
  return [
    { label: t('总卡片数'), value: stats.totalCards },
    { label: t('激活卡片数'), value: stats.activeCards },
    { label: t('总浏览量'), value: stats.totalViews }
  ]
})

function localDate(date) {
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`
}

function isCount(value) {
  return Number.isSafeInteger(value) && value >= 0
}

function isCardId(value) {
  return Number.isSafeInteger(value) && value > 0 && value <= 0xffffffff
}

function normalizeStats(result, id) {
  const totals = id ? [result.viewCount] : [result.totalCards, result.activeCards, result.totalViews]
  const dailyStats = result.dailyStats ?? []
  const recentActivity = result.recentActivity ?? []
  const popularCards = result.popularCards ?? []
  if ((id && result.cardId !== Number(id)) || !totals.every(isCount) ||
    !Array.isArray(dailyStats) || dailyStats.some(point => !isCount(point?.view) || !/^\d{4}-\d\d(?:-\d\d(?:T.*)?)?$/.test(point.date)) ||
    !Array.isArray(recentActivity) || recentActivity.some(row => !isCardId(row?.cardId) || (id && row.cardId !== Number(id))) ||
    !Array.isArray(popularCards) || popularCards.some(row => !isCount(row?.viewCount) || !isCardId(row.id))) {
    throw new Error('Invalid Douyin statistics')
  }
  const trend = dailyStats.map(({ date, view }) => ({ date: date.slice(0, 10), view }))
  trend.sort((left, right) => left.date.localeCompare(right.date))
  return { ...result, dailyStats: trend, recentActivity, popularCards }
}

async function loadStats() {
  const version = ++statsVersion
  const id = props.cardId
  failed.value = false
  loading.value = validId.value
  if (!validId.value) return
  try {
    const params = { groupBy: groupBy.value }
    if (dateRange.value?.length === 2) {
      params.startDate = localDate(dateRange.value[0])
      params.endDate = localDate(dateRange.value[1])
    }
    const result = id ? await getDouyinCardStats(id, params) : await getDouyinCardOverallStats(params)
    if (version === statsVersion) statistics.value = normalizeStats(result, id)
  } catch {
    if (version !== statsVersion) return
    statistics.value = null
    failed.value = true
  } finally {
    if (version === statsVersion) loading.value = false
  }
}

async function loadCard() {
  const version = ++cardVersion
  const id = props.cardId
  cardFailed.value = false
  cardLoading.value = single.value && validId.value
  if (!cardLoading.value) return
  try {
    const result = await getDouyinCard(id)
    if (version !== cardVersion) return
    if (result?.id !== Number(id)) throw new Error('Invalid Douyin card')
    card.value = result
  } catch {
    if (version !== cardVersion) return
    card.value = null
    cardFailed.value = true
  } finally {
    if (version === cardVersion) cardLoading.value = false
  }
}

function refresh() {
  loadCard()
  loadStats()
}

watch(() => props.cardId, () => {
  card.value = null
  statistics.value = null
  refresh()
}, { immediate: true })

watch([trendContainer, statistics, i18n.global.locale], () => {
  const points = statistics.value?.dailyStats
  if (!trendContainer.value || !points?.length) {
    safeDispose(chart)
    chart = null
    return
  }
  chart ??= safeInit(trendContainer.value)
  chart?.setOption({
    tooltip: { trigger: 'axis' },
    xAxis: { type: 'category', data: points.map(point => point.date) },
    yAxis: { type: 'value', minInterval: 1 },
    series: [{ name: t('浏览量'), type: 'line', data: points.map(point => point.view), smooth: true }]
  }, true)
}, { flush: 'post' })

onBeforeUnmount(() => {
  cardVersion++
  statsVersion++
  safeDispose(chart)
})
</script>

<style scoped>
.douyin-card-stats-container { padding: 20px; }
.card-header, .header-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
}
.card-header { justify-content: space-between; }
.header-actions { max-width: 100%; }
.filter-scope { margin-top: 8px; font-size: 14px; color: var(--el-text-color-regular); }
.stats-overview, .bottom-section {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 180px), 1fr));
  gap: 20px;
}
.stats-overview, .el-alert { margin-bottom: 20px; }
.stats-card { text-align: center; }
.stats-value { font-size: 24px; font-weight: bold; color: var(--el-color-primary); margin-bottom: 5px; }
.stats-label { font-size: 14px; color: var(--el-text-color-regular); }
.chart-container { height: 300px; }
.bottom-section { margin-top: 20px; grid-template-columns: repeat(auto-fit, minmax(min(100%, 410px), 1fr)); }
</style>
