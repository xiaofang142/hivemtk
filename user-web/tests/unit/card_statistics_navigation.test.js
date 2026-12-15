import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { reactive } from 'vue'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElDatePicker, ElPagination, ElSelect, ElTable } from 'element-plus'
import i18n from '@/i18n'
import Kuaishou from '@/views/kuaishouCard/CardStats.vue'
import Xiaohongshu from '@/views/xiaohongshuCard/CardStats.vue'
import Douyin from '@/views/douyinCard/CardStats.vue'
import TikTok from '@/views/tiktokCard/CardStats.vue'
import Xianyu from '@/views/xianyuCard/CardStats.vue'
import { settle } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn() }))
const router = vi.hoisted(() => ({ push: vi.fn(), go: vi.fn(), back: vi.fn() }))
const chart = vi.hoisted(() => ({ setOption: vi.fn(), dispose: vi.fn() }))
const initChart = vi.hoisted(() => vi.fn())
const route = reactive({ params: { id: '41' } })
vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/utils/echarts', () => ({ safeInit: initChart, safeDispose: instance => instance?.dispose() }))
vi.mock('vue-router', () => ({ useRoute: () => route, useRouter: () => router }))

const channels = [
  ['kuaishou', Kuaishou, '/kuaishouCard', '2026-11-15'],
  ['xiaohongshu', Xiaohongshu, '/xiaohongshuCard', '2026-12-08'],
  ['tiktok-card', TikTok, '/tiktok/list', '2026-12-08'],
  ['xianyu', Xianyu, '/xianyuCard', '2026-11-15'],
  ['douyin', Douyin, '/douyinCard', '2026-12-09']
]
const dailyStats = [{ date: '2026-12-12T00:00:00Z', view: 12 }, { date: '2026-12-11', view: 0 }]
const activity = { cardId: 41, action: 'view', createdAt: '2026-12-11T10:23:00+08:00' }
const statsPath = (channel, id) => channel === 'tiktok-card' ? `/api/tiktok-card/${id}/stats` : `/api/${channel}/stats/card/${id}`
function responseFor(channel, id, views) {
  if (channel === 'xianyu') return { stats: { total_views: views }, chart: { dates: ['2026-12-12'], views: [views], clicks: [0] }, details: { list: [], total: 0 } }
  if (channel === 'tiktok-card') return { card_id: id, view_count: views, range_views: 12, daily_stats: [{ date: '2026-12-12', view_count: 12 }], recent_activity: [] }
  const total = channel === 'kuaishou' ? { totalViews: views } : { viewCount: views }
  return { cardId: id, ...total, dailyStats, recentActivity: [{ ...activity, cardId: id }] }
}

let page
let locale
beforeEach(() => {
  locale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date('2026-12-14T16:05:00Z'))
  route.params.id = '41'
  initChart.mockReturnValue(chart)
})
afterEach(() => {
  page?.unmount()
  page = null
  i18n.global.locale.value = locale
  vi.useRealTimers()
  vi.resetAllMocks()
})

async function render(component) {
  page = mount(component, { global: { plugins: [i18n, ElementPlus] } })
  await settle(page)
}

async function change(component, value) {
  const filter = page.getComponent(component)
  filter.vm.$emit('update:modelValue', value)
  filter.vm.$emit('change', value)
  await settle(page)
}

describe.each(channels)('%s 单卡', (channel, component, list, start) => {
  const endpoint = statsPath(channel, 41)
  const stats = responseFor(channel, 41, 71)
  beforeEach(() => {
    http.get.mockImplementation(async path => {
      if (path === `/api/${channel}/41`) return { id: 41, title: '卡片甲' }
      if (path === endpoint) return stats
      if (path === `/api/${channel}/42`) return { id: 42, title: '卡片乙' }
      if (path === statsPath(channel, 42)) return responseFor(channel, 42, 89)
      throw new Error(`Unexpected path ${path}`)
    })
  })

  it('上海跨日后选择业务日，直达详情也能返回列表', async () => {
    await render(component)
    const range = channel === 'douyin' || channel === 'tiktok-card'
      ? { startDate: start, endDate: '2026-12-15', groupBy: 'day' }
      : { start_date: start, end_date: '2026-12-15', group_by: 'day' }
    expect.soft(http.get).toHaveBeenCalledWith(endpoint, channel === 'xianyu' ? { ...range, page: 1, page_size: 10 } : range)
    await page.get('.el-button:not(.el-button--primary)').trigger('click')
    expect(router.push).toHaveBeenCalledWith(list)
  })

  it('路由复用时隔离上张卡片的资料和统计，刷新同时恢复资料', async () => {
    let returnCard, returnStats
    http.get.mockReturnValueOnce(new Promise(resolve => { returnCard = resolve }))
      .mockReturnValueOnce(new Promise(resolve => { returnStats = resolve }))
    await render(component)
    route.params.id = '42'
    await settle(page)
    returnCard({ id: 41, title: '过期资料' })
    returnStats(stats)
    await settle(page)
    expect(page.text()).toContain('卡片乙')
    expect(page.text()).not.toContain('过期资料')
    expect(page.get('.stats-value').text()).toBe('89')
    http.get.mockResolvedValueOnce({ id: 42, title: '最新资料' })
    await page.get('.el-button--primary').trigger('click')
    await settle(page)
    expect(page.text()).toContain('最新资料')
    expect(page.get('.stats-value').text()).toBe('89')
  })

  it('无效编号不读卡片，切回可用编号时允许恢复', async () => {
    route.params.id = '0'
    await render(component)
    expect(http.get).not.toHaveBeenCalled()
    expect(page.text()).toContain(i18n.global.t('douyinStats.invalid'))
    route.params.id = '41'
    await settle(page)
    expect(page.get('.stats-value').text()).toBe('71')
  })

  it('图表初始化不可用时保留有效指标与资料', async () => {
    initChart.mockReturnValue(null)
    await render(component)
    expect(page.get('.stats-value').text()).toBe('71')
    expect(page.find('.el-alert').exists()).toBe(false)
  })
})

describe.each(channels.slice(0, 2))('%s 单卡趋势', (channel, component, _list, start) => {
  const endpoint = statsPath(channel, 41)
  const stats = responseFor(channel, 41, 71)
  beforeEach(() => {
    http.get.mockImplementation(async path => path === endpoint ? stats : { id: 41, title: '卡片甲' })
  })

  it('日期清空恢复原窗口，周统计迟到不覆盖新月统计，失败后清空图表和读数', async () => {
    await render(component)
    await change(ElDatePicker, null)
    expect(http.get).toHaveBeenLastCalledWith(endpoint, { start_date: start, end_date: '2026-12-15', group_by: 'day' })
    expect(page.getComponent(ElDatePicker).props('modelValue')).toEqual([start, '2026-12-15'])
    let finishWeek
    http.get.mockReturnValueOnce(new Promise(resolve => { finishWeek = resolve }))
    await change(ElSelect, 'week')
    http.get.mockResolvedValueOnce({ ...stats, dailyStats: [{ date: '2026-12', view: 31 }] })
    await change(ElSelect, 'month')
    finishWeek(stats)
    await settle(page)
    expect(chart.setOption.mock.lastCall[0].series[0].data).toEqual([31])
    chart.dispose.mockClear()
    http.get.mockRejectedValueOnce(new Error('读取失败'))
    await change(ElSelect, 'day')
    expect(page.text()).toContain(i18n.global.t('douyinStats.failed'))
    expect(page.text()).not.toContain('71')
    expect(chart.dispose).toHaveBeenCalled()
    expect(page.getComponent(ElTable).props('data')).toEqual([])
  })

  it('跨卡片响应不展示，重试可以显示零和空趋势', async () => {
    await render(component)
    http.get.mockResolvedValueOnce(responseFor(channel, 42, 92))
    await change(ElSelect, 'week')
    expect(page.text()).toContain(i18n.global.t('douyinStats.failed'))
    expect(page.text()).not.toContain('92')
    http.get.mockResolvedValueOnce({ ...responseFor(channel, 41, 0), dailyStats: null, recentActivity: null })
    await change(ElSelect, 'day')
    expect(page.get('.stats-value').text()).toBe('0')
    expect(page.text()).toContain(i18n.global.t('douyinStats.empty'))
  })
})

it('小红书分组明细按日期配对和本地分页，翻页不重复请求或伪造其他指标', async () => {
  const trend = Array.from({ length: 12 }, (_, index) => ({ date: `2026-12-${String(index + 1).padStart(2, '0')}T00:00:00Z`, view: index }))
  http.get.mockResolvedValueOnce({ id: 41, title: '样例' }).mockResolvedValueOnce({ cardId: 41, viewCount: 86, dailyStats: trend.slice().reverse() })
  await render(Xiaohongshu)
  const table = page.getComponent(ElTable)
  const pager = page.getComponent(ElPagination)
  expect(table.props('data')).toHaveLength(10)
  expect(page.findAll('.stats-value')).toHaveLength(1)
  expect(chart.setOption.mock.lastCall[0].series[0].data).toEqual(trend.map(point => point.view))
  expect(chart.setOption.mock.lastCall[0].xAxis.data[0]).toBe('2026-12-01')
  pager.vm.$emit('current-change', 2)
  await settle(page)
  expect(table.props('data').map(point => point.view)).toEqual([10, 11])
  pager.vm.$emit('size-change', 20)
  await settle(page)
  expect(pager.props('currentPage')).toBe(1)
  expect(table.props('data')).toHaveLength(12)
  expect(http.get).toHaveBeenCalledTimes(2)
})

it('快手保留活动时分并拒绝其他卡片的活动', async () => {
  const stats = responseFor('kuaishou', 41, 71)
  http.get.mockResolvedValueOnce({ id: 41, title: '样例' }).mockResolvedValueOnce(stats)
  await render(Kuaishou)
  expect(page.get('.bottom-section').text()).toMatch(/\d\d:23/)
  http.get.mockResolvedValueOnce({ ...stats, recentActivity: [{ ...activity, cardId: 42 }] })
  await change(ElSelect, 'week')
  expect(page.text()).toContain(i18n.global.t('douyinStats.failed'))
  expect(page.getComponent(ElTable).props('data')).toEqual([])
})
