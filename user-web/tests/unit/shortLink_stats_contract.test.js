import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import { settle, settleBody } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn() }))
const chartOptions = vi.hoisted(() => [])
const chartInstances = vi.hoisted(() => [])

vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/utils/echarts', () => ({
  safeInit: element => {
    if (!element) return null
    const chart = {
      setOption: option => chartOptions.push(option),
      resize: vi.fn(),
      dispose: vi.fn()
    }
    chartInstances.push(chart)
    return chart
  },
  safeDispose: chart => chart?.dispose()
}))

import ShortLinkStats from '@/views/shortLink/Stats.vue'
import ShortLinkList from '@/views/shortLink/List.vue'

const statistics = {
  total_access: 14,
  today_access: 4,
  device_type_stats: [
    { device_type: 'mobile', count: 10, percentage: 71.43 },
    { device_type: 'desktop', count: 4, percentage: 28.57 }
  ],
  daily_stats: [
    { date: '2026-12-07', count: 3 },
    { date: '2026-12-10', count: 7 },
    { date: '2026-12-13', count: 4 }
  ],
  short_link_stats: [{ id: 41, short_code: 'audit', title: 'Audit', access_count: 14 }]
}

const windowDates = [
  '2026-12-07', '2026-12-08', '2026-12-09', '2026-12-10',
  '2026-12-11', '2026-12-12', '2026-12-13'
]

let wrapper
let response
let originalLocale

beforeEach(() => {
  vi.clearAllMocks()
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date('2026-12-12T16:30:00Z'))
  chartOptions.length = 0
  chartInstances.length = 0
  response = structuredClone(statistics)
  originalLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  http.get.mockImplementation(url => {
    if (url === '/api/shortlink/list') {
      return Promise.resolve({
        list: [{ id: 41, short_code: 'audit', original_url: 'https://example.test/audit', title: 'Audit', status: 1, status_str: '正常', click_count: 90 }],
        total: 1
      })
    }
    return Promise.resolve(response)
  })
})

afterEach(() => {
  wrapper?.unmount()
  document.body.innerHTML = ''
  i18n.global.locale.value = originalLocale
  vi.useRealTimers()
  vi.restoreAllMocks()
})

async function mountPage(component) {
  wrapper = mount(component, {
    attachTo: document.body,
    global: { plugins: [ElementPlus, i18n] }
  })
  await settle(wrapper)
}

async function openStatistics(kind) {
  const button = kind === 'all'
    ? wrapper.get('.action-buttons button')
    : wrapper.get(`.el-table__body-wrapper button.el-button--${kind === 'management' ? 'info' : 'primary'}`)
  await button.trigger('click')
  await settleBody()
  return document.body.querySelector('.el-dialog')
}

function summaryValues(dialog) {
  return Object.fromEntries(Array.from(dialog.querySelectorAll('.stats-item'), item => [
    item.querySelector('.stats-label').textContent.trim(),
    item.querySelector('.stats-value').textContent.trim()
  ]))
}

describe.each(['single', 'all', 'management'])('short-link %s statistics contract', kind => {
  const mountStatistics = () => mountPage(kind === 'management' ? ShortLinkList : ShortLinkStats)

  it('renders supplied access counts and seven-calendar-day metrics without inventory claims', async () => {
    await mountStatistics()
    const dialog = await openStatistics(kind)
    expect(summaryValues(dialog)).toEqual({
      近七日访问次数: '14',
      今日访问次数: '4',
      昨日访问次数: '0',
      七日日均访问次数: '2'
    })
    expect(dialog.textContent).not.toMatch(/短链总数|活跃短链数|累计访问人数/)
    expect(dialog.textContent).toContain('2026-12-07')
    expect(dialog.textContent).toContain('2026-12-13')
    expect(dialog.textContent).toContain('Asia/Shanghai')
  })

  it('sends the Shanghai business-day window across the UTC date boundary', async () => {
    await mountStatistics()
    await openStatistics(kind)
    const endpoint = kind === 'all' ? '/api/shortlink/stats/all' : '/api/shortlink/41/stats'
    expect(http.get).toHaveBeenCalledWith(endpoint, {
      params: { start_date: '2026-12-07', end_date: '2026-12-13' }
    })
  })

  it('passes seven daily buckets to the trend chart', async () => {
    await mountStatistics()
    await openStatistics(kind)
    const trend = chartOptions.find(option => option.series[0].type === 'line')
    expect(trend.xAxis.data).toEqual(windowDates)
    expect(trend.series[0].data).toEqual([3, 0, 0, 7, 0, 0, 4])
  })

  it('maps DTO device counts into named pie slices', async () => {
    await mountStatistics()
    await openStatistics(kind)
    const devices = chartOptions.find(option => option.series[0].type === 'pie')
    expect(devices.series[0].data).toEqual([
      { name: 'mobile', value: 10 },
      { name: 'desktop', value: 4 }
    ])
  })

  it('computes yesterday and rounded average from sparse daily counts with all seven days', async () => {
    response = {
      ...statistics,
      total_access: 11,
      today_access: 1,
      daily_stats: [{ date: '2026-12-12', count: 10 }, { date: '2026-12-13', count: 1 }]
    }
    await mountStatistics()
    const dialog = await openStatistics(kind)
    expect(summaryValues(dialog)['昨日访问次数']).toBe('10')
    expect(summaryValues(dialog)['七日日均访问次数']).toBe('1.6')
  })

  it('renders a valid backend nil-slice response as zero access days and empty devices', async () => {
    response = { total_access: 0, today_access: 0, daily_stats: null, device_type_stats: null, short_link_stats: null }
    await mountStatistics()
    const dialog = await openStatistics(kind)
    expect(Object.values(summaryValues(dialog))).toEqual(['0', '0', '0', '0'])
    const trend = chartOptions.find(option => option.series[0].type === 'line')
    const devices = chartOptions.find(option => option.series[0].type === 'pie')
    expect(trend.xAxis.data).toEqual(windowDates)
    expect(trend.series[0].data).toEqual([0, 0, 0, 0, 0, 0, 0])
    expect(devices.series[0].data).toEqual([])
  })

  it.each([undefined, null, {}])('keeps unknown response %j unavailable instead of inventing zero access', async unknownResponse => {
    response = unknownResponse
    await mountStatistics()
    const dialog = await openStatistics(kind)
    expect(Object.values(summaryValues(dialog))).toEqual(['--', '--', '--', '--'])
  })

  it('does not manufacture derived metrics when daily statistics are missing', async () => {
    response = { total_access: 14, today_access: 4, device_type_stats: statistics.device_type_stats }
    await mountStatistics()
    const dialog = await openStatistics(kind)
    expect(Object.values(summaryValues(dialog))).toEqual(['14', '4', '--', '--'])
    const trend = chartOptions.find(option => option.series[0].type === 'line')
    expect(trend.series[0].data).toEqual([])
  })

  it('does not infer zero yesterday or average from daily rows inconsistent with the supplied total', async () => {
    response = { ...statistics, daily_stats: [] }
    await mountStatistics()
    const dialog = await openStatistics(kind)
    expect(Object.values(summaryValues(dialog))).toEqual(['14', '4', '--', '--'])
    const trend = chartOptions.find(option => option.series[0].type === 'line')
    expect(trend.series[0].data).toEqual([])
  })

  it('clears previous counts when a reopened statistics request fails', async () => {
    await mountStatistics()
    const dialog = await openStatistics(kind)
    dialog.querySelector('.el-dialog__headerbtn').click()
    await settleBody()
    const endpoint = kind === 'all' ? '/api/shortlink/stats/all' : '/api/shortlink/41/stats'
    http.get.mockImplementation(url => url === endpoint
      ? Promise.reject(new Error('Statistics unavailable'))
      : Promise.resolve({ list: [], total: 0 }))
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const reopenedDialog = await openStatistics(kind)
    expect(Object.values(summaryValues(reopenedDialog))).toEqual(['--', '--', '--', '--'])
    expect(document.body.textContent).toContain('获取统计数据失败')
    expect(chartInstances[0].dispose).toHaveBeenCalledOnce()
    expect(chartInstances[1].dispose).toHaveBeenCalledOnce()
    window.dispatchEvent(new Event('resize'))
    expect(chartInstances[0].resize).not.toHaveBeenCalled()
    expect(chartInstances[1].resize).not.toHaveBeenCalled()
  })

  it('keeps the requested calendar window when the response arrives after midnight', async () => {
    let resolveStatistics
    response = new Promise(resolve => { resolveStatistics = resolve })
    await mountStatistics()
    await openStatistics(kind)
    vi.setSystemTime(new Date('2026-12-13T16:30:00Z'))
    resolveStatistics(statistics)
    await settleBody()
    const dialog = document.body.querySelector('.el-dialog')
    expect(summaryValues(dialog)['昨日访问次数']).toBe('0')
    const trend = chartOptions.find(option => option.series[0].type === 'line')
    expect(trend.xAxis.data).toEqual(windowDates)
  })

  it('ignores a late response from a previously closed dialog', async () => {
    let resolvePrevious
    response = new Promise(resolve => { resolvePrevious = resolve })
    await mountStatistics()
    const dialog = await openStatistics(kind)
    dialog.querySelector('.el-dialog__headerbtn').click()
    await settleBody()
    response = { total_access: 1, today_access: 0, daily_stats: [{ date: '2026-12-12', count: 1 }] }
    const reopened = await openStatistics(kind)
    resolvePrevious(statistics)
    await settleBody()
    expect(Object.values(summaryValues(reopened))).toEqual(['1', '0', '1', '0.1'])
    expect(chartInstances).toHaveLength(2)
  })

  it('translates the corrected access metrics when the locale changes', async () => {
    await mountStatistics()
    await openStatistics(kind)
    i18n.global.locale.value = 'en'
    await settleBody()
    expect(summaryValues(document.body.querySelector('.el-dialog'))).toEqual({
      'Visits in the last 7 days': '14',
      'Visits today': '4',
      'Visits yesterday': '0',
      'Daily average over 7 days': '2'
    })
  })
})
