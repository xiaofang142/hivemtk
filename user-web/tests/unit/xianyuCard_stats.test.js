import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { reactive } from 'vue'
import ElementPlus, { ElDatePicker, ElPagination, ElSelect, ElTable } from 'element-plus'
import i18n from '@/i18n'
import OverallStats from '@/views/xianyuCard/Stats.vue'
import CardStats from '@/views/xianyuCard/CardStats.vue'
import { settle } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn() }))
const chart = vi.hoisted(() => ({ setOption: vi.fn(), dispose: vi.fn() }))
const route = reactive({ params: { id: '41' } })
vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/utils/echarts', () => ({ safeInit: () => chart, safeDispose: instance => instance?.dispose() }))
vi.mock('vue-router', () => ({ useRoute: () => route, useRouter: () => ({}) }))

const initialRange = { start_date: '2026-11-01', end_date: '2026-12-01', group_by: 'day' }
const cardPage = { page: 1, page_size: 10 }
const cardEndpoint = '/api/xianyu/stats/card/41'
const overallEndpoint = '/api/xianyu/stats/overall'
const daily = { date: '2026-12-01T00:00:00Z', views: 12, clicks: 4, shares: 3 }
const totals = { total_views: 12, total_clicks: 4, total_shares: 3 }
const trend = { dates: [daily.date], views: [12], clicks: [4], shares: [3] }
const overall = { overall: { ...totals, total_cards: 3, active_cards: 2 }, chart: trend, ranking: [{ id: 41, title: 'A' }] }
const card = { stats: { ...totals, click_rate: 1 / 3 }, chart: trend, details: { list: [daily], total: 21, ...cardPage } }
let wrapper
let originalLocale

beforeEach(() => {
  originalLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  route.params.id = '41'
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date('2026-11-30T16:05:00Z'))
  http.get.mockImplementation(async path => {
    if (path === '/api/xianyu/41') return { id: 41, title: '卡片甲', view_count: 91 }
    if (path === overallEndpoint) return overall
    if (path === cardEndpoint) return card
    throw new Error(`意外请求 ${path}`)
  })
})

afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = originalLocale
  vi.useRealTimers()
  vi.resetAllMocks()
})

async function render(component) {
  wrapper = mount(component, { global: { plugins: [i18n, ElementPlus] } })
  await settle(wrapper)
}

async function change(component, value) {
  const control = component === ElDatePicker ? wrapper.getComponent(ElDatePicker).getComponent({ name: 'Picker' }) : wrapper.getComponent(component)
  control.vm.$emit('update:modelValue', value)
  control.vm.$emit('change', value)
  await settle(wrapper)
}

describe.each([
  ['总览', OverallStats, overallEndpoint, {}, overall],
  ['单卡', CardStats, cardEndpoint, cardPage, card]
])('闲鱼%s', (_scope, component, endpoint, pagination, original) => {
  it('上海跨日默认窗口与清空恢复的日期一致', async () => {
    await render(component)
    expect(http.get).toHaveBeenCalledWith(endpoint, { ...initialRange, ...pagination })
    expect(chart.setOption.mock.lastCall[0].xAxis.data).toEqual(['2026-12-01'])
    await change(ElDatePicker, null)
    expect(http.get).toHaveBeenLastCalledWith(endpoint, { ...initialRange, ...pagination })
    expect(wrapper.getComponent(ElDatePicker).props('modelValue')).toEqual(['2026-11-01', '2026-12-01'])
  })

  it('按月选择跨月和单日时只发送本地日历日期', async () => {
    await render(component)
    await change(ElSelect, 'month')
    await change(ElDatePicker, [new Date(2026, 10, 30), new Date(2026, 11, 1)])
    expect(http.get).toHaveBeenLastCalledWith(endpoint, { start_date: '2026-11-30', end_date: '2026-12-01', group_by: 'month', ...pagination })
    expect(wrapper.getComponent(ElDatePicker).props('valueFormat')).toBe('YYYY-MM-DD')
    await change(ElDatePicker, ['2026-12-01', '2026-12-01'])
    expect(http.get).toHaveBeenLastCalledWith(endpoint, { start_date: '2026-12-01', end_date: '2026-12-01', group_by: 'month', ...pagination })
  })

  it('迟到的周统计不能覆盖新月统计或空结果', async () => {
    await render(component)
    let finishWeek
    http.get.mockReturnValueOnce(new Promise(resolve => { finishWeek = resolve }))
    await change(ElSelect, 'week')
    expect(http.get).toHaveBeenLastCalledWith(endpoint, expect.objectContaining({ group_by: 'week' }))
    http.get.mockResolvedValueOnce({ ...original, chart: { dates: ['2026-11', '2026-12'], views: [9, 3], clicks: [3, 1] } })
    await change(ElSelect, 'month')
    finishWeek(original)
    await settle(wrapper)
    expect(chart.setOption).toHaveBeenCalled()
    expect(chart.setOption.mock.lastCall[0].xAxis.data).toEqual(['2026-11', '2026-12'])
    expect(chart.setOption.mock.lastCall[0].series[0].data).toEqual([3, 1])
    http.get.mockResolvedValueOnce({ overall: {}, stats: {}, chart: { dates: [], views: [], clicks: [], shares: [] } })
    await change(ElSelect, 'day')
    expect(wrapper.get('.stats-overview').text()).not.toContain('12')
    expect(wrapper.getComponent(ElTable).props('data')).toEqual([])
    expect(chart.setOption.mock.lastCall[0].xAxis.data).toEqual([])
    expect(chart.setOption.mock.lastCall[0].series[0].data).toEqual([])
    expect(wrapper.find('.el-alert').exists()).toBe(false)
  })

  it('忽略旧请求失败，当前请求失败则提示并清除上一轮数值', async () => {
    await render(component)
    let rejectWeek
    http.get.mockReturnValueOnce(new Promise((_resolve, reject) => { rejectWeek = reject }))
    await change(ElSelect, 'week')
    await change(ElSelect, 'month')
    rejectWeek(new Error('过期'))
    await settle(wrapper)
    expect(wrapper.find('.el-alert').exists()).toBe(false)
    expect(wrapper.get('.stats-overview').text()).toContain('12')
    http.get.mockRejectedValueOnce(new Error('模拟读取失败'))
    await change(ElSelect, 'day')
    expect(wrapper.get('.el-alert').text()).toContain('失败')
    expect(wrapper.get('.stats-overview').text()).not.toContain('12')
    expect(wrapper.getComponent(ElTable).props('data')).toEqual([])
    expect(chart.setOption.mock.lastCall[0].xAxis.data).toEqual([])
  })
})

it('闲鱼单卡翻页保留筛选，修改每页条数和分组重置页码，累计值独立', async () => {
  await render(CardStats)
  const pagination = wrapper.getComponent(ElPagination)
  expect(pagination.props('total')).toBe(21)
  pagination.vm.$emit('current-change', 2)
  await settle(wrapper)
  expect(http.get).toHaveBeenLastCalledWith(cardEndpoint, { ...initialRange, page: 2, page_size: 10 })
  pagination.vm.$emit('size-change', 20)
  await settle(wrapper)
  expect(http.get).toHaveBeenLastCalledWith(cardEndpoint, { ...initialRange, page: 1, page_size: 20 })
  pagination.vm.$emit('current-change', 2)
  await settle(wrapper)
  await change(ElSelect, 'week')
  expect(http.get).toHaveBeenLastCalledWith(cardEndpoint, { ...initialRange, group_by: 'week', page: 1, page_size: 20 })
  expect(wrapper.get('.card-info').text()).toContain('91')
  expect(wrapper.get('.stats-overview').text()).toContain('33.33%')
  expect(wrapper.get('.detail-table').text()).toContain('2026-12-01')
  expect(wrapper.get('.detail-table').text()).not.toContain('T00:00:00')
})
