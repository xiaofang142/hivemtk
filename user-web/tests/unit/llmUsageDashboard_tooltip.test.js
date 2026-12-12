import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { settle } from './settle-helper'

const reportApi = vi.hoisted(() => ({
  getOverview: vi.fn(),
  getTimeseries: vi.fn(),
  getBreakdown: vi.fn(),
  getErrors: vi.fn()
}))
const chartOptions = vi.hoisted(() => [])
vi.mock('@/api/llmReport', () => ({ default: reportApi }))
vi.mock('@/utils/echarts', () => ({
  safeInit: () => ({
    setOption: option => chartOptions.push(option),
    resize: vi.fn()
  }),
  safeDispose: vi.fn(),
  echarts: {}
}))

import LlmUsageDashboard from '@/views/reports/LlmUsageDashboard.vue'

let wrapper
const timeseries = [
  { date: '2026-12-10', call_count: 1200, error_rate: 0.0842 },
  { date: '2026-12-11', call_count: 500, error_rate: 0 }
]

beforeEach(() => {
  vi.clearAllMocks()
  chartOptions.length = 0
  reportApi.getOverview.mockResolvedValue({ call_count: 1700, error_rate: 0.0842 })
  reportApi.getTimeseries.mockResolvedValue(timeseries)
  reportApi.getBreakdown.mockResolvedValue([])
  reportApi.getErrors.mockResolvedValue({ rows: [], total: 0, by_class: [] })
})

afterEach(() => {
  wrapper?.unmount()
})

async function mountReport() {
  wrapper = mount(LlmUsageDashboard, { global: { plugins: [ElementPlus] } })
  await settle(wrapper)
  return chartOptions.find(option => option.series?.some(series => series.name === '错误率'))
}

describe('LLM usage trend tooltip', () => {
  it('formats the error-rate series as a percentage with two decimals', async () => {
    const trend = await mountReport()
    const errorRate = trend.series.find(series => series.name === '错误率')
    expect(errorRate.tooltip?.valueFormatter).toBeTypeOf('function')
    expect(errorRate.tooltip.valueFormatter(errorRate.data[0])).toBe('8.42%')
    expect(errorRate.tooltip.valueFormatter(0.084)).toBe('8.40%')
    expect(errorRate.tooltip.valueFormatter(errorRate.data[1])).toBe('0.00%')
    expect(wrapper.findAll('.kpi-value')[1].text()).toBe('8.42%')
  })

  it('preserves call counts, ratio series values, axis formatting and request parameters', async () => {
    const trend = await mountReport()
    const calls = trend.series.find(series => series.name === '调用数')
    const errorRate = trend.series.find(series => series.name === '错误率')
    expect(calls.data).toEqual([1200, 500])
    expect(calls.tooltip?.valueFormatter).toBeUndefined()
    expect(errorRate.data).toEqual([0.0842, 0])
    expect(errorRate.yAxisIndex).toBe(1)
    expect(trend.yAxis[1].axisLabel.formatter(0.08)).toBe('8%')
    expect(reportApi.getTimeseries).toHaveBeenCalledOnce()
    expect(reportApi.getTimeseries.mock.calls[0][0]).toEqual(reportApi.getOverview.mock.calls[0][0])
    expect(reportApi.getTimeseries.mock.calls[0][0]).toMatchObject({
      from: expect.stringMatching(/^\d{4}-\d{2}-\d{2}$/),
      to: expect.stringMatching(/^\d{4}-\d{2}-\d{2}$/)
    })
  })
})
