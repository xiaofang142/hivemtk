import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { reactive } from 'vue'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElDatePicker, ElSelect } from 'element-plus'
import i18n from '@/i18n'
import Stats from '@/views/douyinCard/Stats.vue'
import CardStats from '@/views/douyinCard/CardStats.vue'
import { settle } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn() }))
const chart = vi.hoisted(() => ({ setOption: vi.fn(), dispose: vi.fn(), isDisposed: () => false }))
const router = vi.hoisted(() => ({ push: vi.fn(), go: vi.fn() }))
const route = reactive({ params: { id: '42' } })
vi.mock('@/utils/request', () => ({ http }))
vi.mock('vue-router', () => ({ useRoute: () => route, useRouter: () => router }))
vi.mock('@/utils/echarts', () => ({ safeInit: () => chart, safeDispose: instance => instance?.dispose() }))

const overall = '/api/douyin/stats/overall'
const single = '/api/douyin/stats/card/42'
const summary = {
  totalCards: 2, activeCards: 1, totalViews: 1234,
  popularCards: [{ id: 42, title: '示例', viewCount: 1210 }],
  recentActivity: [{ cardId: 43, cardTitle: '', action: 'view', createdAt: '2026-12-14T09:00:00+08:00' }],
  dailyStats: [{ date: '2026-12-14T00:00:00Z', view: 9 }, { date: '2026-12-13', view: 2 }]
}
const card = { cardId: 42, viewCount: 1210, dailyStats: summary.dailyStats, recentActivity: [] }
const chartOption = () => chart.setOption.mock.calls.at(-1)?.[0]
let wrapper

beforeEach(() => {
  route.params.id = '42'
  http.get.mockImplementation(async endpoint => {
    if (endpoint === overall) return summary
    if (endpoint === single) return card
    if (endpoint === '/api/douyin/42') return { id: 42, title: '示例', is_active: true }
    throw new Error(`Unexpected request ${endpoint}`)
  })
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = null
  vi.restoreAllMocks()
  vi.clearAllMocks()
})

async function openPage(component) {
  wrapper = mount(component, { global: { plugins: [i18n, ElementPlus] } })
  await settle(wrapper)
}

async function changeFilter(component, value) {
  const control = wrapper.getComponent(component)
  control.vm.$emit('update:modelValue', value)
  control.vm.$emit('change', value)
  await settle(wrapper)
}

describe('抖音卡片统计', () => {
  it('按日期配对趋势的 view，保留热门卡片 viewCount 与活动关联的卡片编号', async () => {
    await openPage(Stats)
    expect.soft(chartOption().series[0].data).toEqual([2, 9])
    expect.soft(chartOption().xAxis.data).toEqual(['2026-12-13', '2026-12-14'])
    expect(wrapper.text()).toContain('1,234')
    expect(wrapper.text()).toContain('1,210')
    expect(wrapper.text()).toContain('#43')
    await wrapper.get('.bottom-section button').trigger('click')
    expect(router.push).toHaveBeenCalledWith('/douyin-card-stats/42')
  })

  it('丢弃迟到的旧筛选，清空日期后仅传分组，离页释放图表', async () => {
    let resolveOld
    http.get.mockImplementationOnce(() => new Promise(resolve => { resolveOld = resolve }))
    await openPage(Stats)
    await changeFilter(ElSelect, 'week')
    await changeFilter(ElDatePicker, null)
    expect(http.get).toHaveBeenLastCalledWith(overall, { groupBy: 'week' })
    resolveOld({ ...summary, totalViews: 9999, dailyStats: [{ date: '2025-01-01', view: 99 }] })
    await settle(wrapper)
    expect.soft(wrapper.text()).not.toContain('9,999')
    expect.soft(chartOption().series[0].data).toEqual([2, 9])
    wrapper.unmount()
    wrapper = null
    expect(chart.dispose).toHaveBeenCalledTimes(1)
  })

  it('总览筛选失败隐藏旧图及总数，刷新后能显示零值和空趋势', async () => {
    await openPage(Stats)
    http.get.mockRejectedValueOnce(new Error('unavailable'))
    await changeFilter(ElSelect, 'month')
    expect(wrapper.find('[role="alert"]').exists()).toBe(true)
    expect(wrapper.find('.stats-overview').exists()).toBe(false)
    expect(wrapper.find('.chart-container').exists()).toBe(false)
    http.get.mockResolvedValueOnce({ totalViews: 0, totalCards: 0, activeCards: 0, dailyStats: null, popularCards: null, recentActivity: null })
    await wrapper.get('.header-actions .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.stats-value').text()).toBe('0')
    expect(wrapper.text()).toContain(i18n.global.t('douyinStats.empty'))
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })

  it('单卡保留月粒度、区间边界及显式零值', async () => {
    await openPage(CardStats)
    await changeFilter(ElDatePicker, [new Date(2026, 10, 30), new Date(2026, 11, 1)])
    http.get.mockResolvedValueOnce({ ...card, dailyStats: [{ date: '2026-12', view: 0 }, { date: '2026-11', view: 23 }] })
    await changeFilter(ElSelect, 'month')
    expect(http.get).toHaveBeenLastCalledWith(single, { groupBy: 'month', startDate: '2026-11-30', endDate: '2026-12-01' })
    expect(chartOption().xAxis.data).toEqual(['2026-11', '2026-12'])
    expect(chartOption().series[0].data).toEqual([23, 0])
  })

  it('切换卡片时隔离详情与统计，旧卡片的迟到响应不能覆盖新卡片', async () => {
    let resolveInfo, resolveStats
    http.get.mockImplementation(endpoint => {
      if (endpoint === '/api/douyin/42') return new Promise(resolve => { resolveInfo = resolve })
      if (endpoint === single) return new Promise(resolve => { resolveStats = resolve })
      if (endpoint === '/api/douyin/43') return Promise.resolve({ id: 43, title: '第二张卡' })
      if (endpoint === '/api/douyin/stats/card/43') return Promise.resolve({ ...card, cardId: 43, viewCount: 57 })
      throw new Error(endpoint)
    })
    await openPage(CardStats)
    route.params.id = '43'
    await settle(wrapper)
    resolveInfo({ id: 42, title: '第一张卡' })
    resolveStats(card)
    await settle(wrapper)
    expect(wrapper.text()).toContain('第二张卡')
    expect(wrapper.get('.stats-value').text()).toBe('57')
    expect(wrapper.text()).not.toContain('第一张卡')
  })

  it('拒绝展示关联其他卡片的统计，允许重试', async () => {
    http.get.mockResolvedValueOnce({ id: 42, title: '示例' }).mockResolvedValueOnce({ ...card, cardId: 43 })
    await openPage(CardStats)
    expect(wrapper.find('[role="alert"]').exists()).toBe(true)
    expect(wrapper.find('.stats-value').exists()).toBe(false)
    await wrapper.get('.header-actions .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.stats-value').text()).toBe('1,210')
  })

  it('详情失败时仍可查看统计，刷新后恢复详情并独立处理活动归属错误', async () => {
    http.get.mockRejectedValueOnce(new Error('missing card'))
    await openPage(CardStats)
    expect(wrapper.text()).toContain(i18n.global.t('douyinStats.cardFailed'))
    expect(wrapper.get('.stats-value').text()).toBe('1,210')
    http.get.mockResolvedValueOnce({ id: 42, title: '恢复的卡片', is_active: false })
      .mockResolvedValueOnce({ ...card, recentActivity: [{ cardId: 43, username: '其他卡片活动' }] })
    await wrapper.get('.header-actions .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.card-info-section').text()).toContain('恢复的卡片')
    expect(wrapper.text()).toContain(i18n.global.t('douyinStats.disabled'))
    expect(wrapper.text()).toContain(i18n.global.t('douyinStats.failed'))
    expect(wrapper.text()).not.toContain('其他卡片活动')
    expect(wrapper.find('.stats-value').exists()).toBe(false)
    expect(chart.dispose).toHaveBeenCalledTimes(1)
  })

  it('总览拒绝缺失编号的活动和无法跳转的热门卡片', async () => {
    http.get.mockResolvedValueOnce({ ...summary, recentActivity: [{ action: 'view' }] })
    await openPage(Stats)
    expect(wrapper.text()).toContain(i18n.global.t('douyinStats.failed'))
    expect(wrapper.text()).not.toContain('#undefined')
    http.get.mockResolvedValueOnce({ ...summary, popularCards: [{ id: 4294967296, viewCount: 1 }] })
    await wrapper.get('.header-actions .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain(i18n.global.t('douyinStats.failed'))
    expect(wrapper.find('.bottom-section button').exists()).toBe(false)
  })

  it.each(['0', '4294967296', undefined, ['42']])('无效的卡片编号 %j 不发请求或显示虚假零值', async id => {
    route.params.id = id
    await openPage(CardStats)
    expect(http.get).not.toHaveBeenCalled()
    expect(wrapper.find('.stats-value').exists()).toBe(false)
    expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  })
})
