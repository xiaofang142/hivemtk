import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useRoute } from 'vue-router'
import { safeDispose, safeInit } from '@/utils/echarts'
import i18n from '@/i18n'

const shanghaiCalendar = new Intl.DateTimeFormat('sv-SE', { timeZone: 'Asia/Shanghai' })
const localCalendar = new Intl.DateTimeFormat('sv-SE')

export function cardDateRange(daysBack) {
  const today = shanghaiCalendar.format(new Date())
  const start = new Date(`${today}T00:00:00Z`)
  start.setUTCDate(start.getUTCDate() - daysBack)
  return [start.toISOString().slice(0, 10), today]
}

export function calendarDay(value) {
  return value instanceof Date ? localCalendar.format(value) : value
}

export function useCardStatistics({ daysBack, readCard, readStatistics, resetPage }) {
  const route = useRoute()
  const cardId = computed(() => {
    const id = route.params.id
    return typeof id === 'string' && /^[1-9]\d{0,9}$/.test(id) && Number(id) <= 0xffffffff ? id : null
  })
  const dateRange = ref(cardDateRange(daysBack))
  const groupBy = ref('day')
  const cardInfo = shallowRef({})
  const statistics = shallowRef(null)
  const cardLoadFailed = ref(false)
  const statsLoadFailed = ref(false)
  const loading = ref(false)
  let cardVersion = 0
  let statsVersion = 0

  async function fetchCardInfo() {
    const id = cardId.value
    const version = ++cardVersion
    cardLoadFailed.value = false
    if (!id) return
    try {
      const card = await readCard(id)
      if (version !== cardVersion) return
      if (card?.id !== Number(id)) throw new Error('Invalid card')
      cardInfo.value = card
    } catch {
      if (version !== cardVersion) return
      cardInfo.value = {}
      cardLoadFailed.value = true
    }
  }

  async function fetchStats() {
    const id = cardId.value
    const version = ++statsVersion
    statsLoadFailed.value = false
    loading.value = Boolean(id)
    if (!id) return
    if (dateRange.value?.length !== 2) dateRange.value = cardDateRange(daysBack)
    const [start_date, end_date] = dateRange.value.map(calendarDay)
    try {
      const result = await readStatistics(id, { start_date, end_date, group_by: groupBy.value })
      if (version !== statsVersion) return
      if (!result) throw new Error('Missing card statistics')
      statistics.value = result
    } catch {
      if (version !== statsVersion) return
      statistics.value = null
      statsLoadFailed.value = true
    } finally {
      if (version === statsVersion) loading.value = false
    }
  }

  function refreshData() {
    fetchCardInfo()
    fetchStats()
  }

  watch(cardId, () => {
    cardInfo.value = {}
    statistics.value = null
    resetPage?.()
    refreshData()
  }, { immediate: true })
  onBeforeUnmount(() => {
    cardVersion++
    statsVersion++
  })
  const errorKey = computed(() => {
    if (!cardId.value) return 'douyinStats.invalid'
    if (cardLoadFailed.value) return 'douyinStats.cardFailed'
    return statsLoadFailed.value ? 'douyinStats.failed' : ''
  })
  return { cardInfo, statistics, loading, dateRange, groupBy, errorKey, fetchStats, refreshData }
}

const isViewCount = count => Number.isSafeInteger(count) && count >= 0

export function normalizeCardViews(id, { cardId, views, dailyStats, recentActivity, rangeViews }) {
  const points = dailyStats ?? []
  const activities = recentActivity ?? []
  if (cardId !== Number(id) || !isViewCount(views) || (rangeViews != null && !isViewCount(rangeViews)) ||
    !Array.isArray(points) || points.some(point => !isViewCount(point?.view) || !/^\d{4}-\d\d(?:-\d\d(?:T.*)?)?$/.test(point.date)) ||
    !Array.isArray(activities) || activities.some(row => !row || (row.cardId != null && row.cardId !== cardId))) {
    throw new Error('Invalid card statistics')
  }
  const trend = points.map(({ date, view }) => ({ date: date.slice(0, 10), view }))
  trend.sort((left, right) => left.date.localeCompare(right.date))
  return { views, rangeViews, dailyStats: trend, recentActivity: activities.filter(row => row.action === 'view') }
}

export function useCardViewTrend(statistics) {
  const trendContainer = ref(null)
  let chart = null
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
      series: [{ name: i18n.global.t('浏览量'), type: 'line', data: points.map(point => point.view), smooth: true }]
    }, true)
  }, { flush: 'post' })
  onBeforeUnmount(() => safeDispose(chart))
  return trendContainer
}
