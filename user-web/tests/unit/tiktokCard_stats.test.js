import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElDatePicker, ElSelect } from 'element-plus'
import i18n from '@/i18n'
import OverallStats from '@/views/tiktokCard/Stats.vue'
import CardStats from '@/views/tiktokCard/CardStats.vue'
import { settle } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn() }))
const chart = vi.hoisted(() => ({ setOption: vi.fn(), dispose: vi.fn(), isDisposed: () => false }))
vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/utils/echarts', () => ({ safeInit: () => chart, safeDispose: instance => instance?.dispose() }))
vi.mock('vue-router', () => ({ useRoute: () => ({ params: { id: '41' } }), useRouter: () => ({}) }))

let wrapper
let originalLocale
const initialStats = {
  card_id: 41, total_views: 9876, view_count: 9876, range_views: 12,
  daily_stats: [{ date: '2026-12-08', view_count: 12 }], recent_activity: []
}

beforeEach(() => {
  originalLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date('2026-12-14T16:05:00Z'))
  http.get.mockImplementation(async path => path === '/api/tiktok-card/41' ? { id: 41, title: 'A' } : initialStats)
})

afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = originalLocale
  vi.useRealTimers()
  vi.resetAllMocks()
})

describe.each([
  ['总体', OverallStats, '/api/tiktok-card/stats/overall'],
  ['单卡', CardStats, '/api/tiktok-card/41/stats']
])('TikTok %s统计', (_scope, page, endpoint) => {
  const render = async () => {
    wrapper = mount(page, { global: { plugins: [i18n, ElementPlus] } })
    await settle(wrapper)
  }

  it('上海跨日后按当地日期发请求，并区分累计和筛选范围浏览量', async () => {
    await render()
    expect(http.get).toHaveBeenCalledWith(endpoint, { startDate: '2026-12-08', endDate: '2026-12-15', groupBy: 'day' })
    expect(wrapper.get('.stats-overview').text()).toContain('9,876')
    expect(wrapper.get('.charts-section').text()).toMatch(/浏览量\D*12/)
    const picker = wrapper.getComponent(ElDatePicker)
    const dates = ['2026-12-31', '2027-01-04']
    picker.vm.$emit('update:modelValue', dates)
    picker.vm.$emit('change', dates)
    await settle(wrapper)
    expect(http.get).toHaveBeenLastCalledWith(endpoint, { startDate: dates[0], endDate: dates[1], groupBy: 'day' })
  })

  it('按月结果返回后迟到的按周请求不能覆盖趋势', async () => {
    await render()
    let finishWeek
    http.get.mockReturnValueOnce(new Promise(resolve => { finishWeek = resolve }))
    const selector = wrapper.getComponent(ElSelect)
    selector.vm.$emit('update:modelValue', 'week')
    selector.vm.$emit('change', 'week')
    await settle(wrapper)
    expect(http.get).toHaveBeenLastCalledWith(endpoint, expect.objectContaining({ groupBy: 'week' }))
    http.get.mockResolvedValueOnce({ ...initialStats, range_views: 23, daily_stats: [{ date: '2026-12', view_count: 23 }] })
    selector.vm.$emit('update:modelValue', 'month')
    selector.vm.$emit('change', 'month')
    await settle(wrapper)
    expect(http.get).toHaveBeenLastCalledWith(endpoint, expect.objectContaining({ groupBy: 'month' }))
    finishWeek({ ...initialStats, daily_stats: [{ date: '2026-12-07', view_count: 12 }] })
    await settle(wrapper)
    expect(chart.setOption.mock.lastCall[0].xAxis.data).toEqual(['2026-12'])
    expect(chart.setOption.mock.lastCall[0].series[0].data).toEqual([23])
    expect(wrapper.get('.charts-section').text()).toMatch(/浏览量\D*23/)
  })

  it('新查询失败时提示读取失败并清除旧趋势', async () => {
    await render()
    http.get.mockRejectedValueOnce(new Error('synthetic failure'))
    const selector = wrapper.getComponent(ElSelect)
    selector.vm.$emit('update:modelValue', 'month')
    selector.vm.$emit('change', 'month')
    await settle(wrapper)
    expect(wrapper.get('.el-alert').text()).toContain('失败')
    expect(wrapper.get('.charts-section').text()).not.toMatch(/浏览量\D*12/)
    expect(chart.dispose).toHaveBeenCalled()
  })
})
