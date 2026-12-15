import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { settle } from './settle-helper'
import Productivity from '@/views/aiProductivity/List.vue'
import CohortPath from '@/views/analytics/CohortPath.vue'

const http = vi.hoisted(() => ({ get: vi.fn() }))
const chart = vi.hoisted(() => ({ setOption: vi.fn(), resize: vi.fn(), dispose: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/utils/echarts', () => ({ safeInit: () => chart, safeDispose: instance => instance?.dispose() }))
let wrapper

async function openChart(component, overview, series) {
  http.get.mockResolvedValueOnce(overview).mockResolvedValueOnce(series)
  wrapper = mount(component, { global: { plugins: [ElementPlus] } })
  await settle(wrapper)
}

beforeEach(() => vi.clearAllMocks())
afterEach(() => wrapper.unmount())

it('产能指标保留小数且仅将失败字段和依赖该字段的比例置为不可用', async () => {
  await openChart(Productivity, {
    total_conversations: 1000, ai_replies: 0, human_replies: 0, ai_ratio: 0, avg_response_time: 1.56,
    conversion_rate: 0.3, total_conversions: 3, llm_tokens: 0, data_status: 'partial', errors: ['ai_replies: test-error']
  }, { trend: [{ date: '2026-12-01', data_status: 'partial', errors: ['conversions: test-error'], conversations: 2, ai_replies: 0, conversions: 0 }] })
  expect(wrapper.findAll('.el-statistic__number').map(metric => metric.text())).toEqual(['1,000', '—', '1.6', '0.30', '—', '0', '3', '0'])
  expect(wrapper.text()).not.toContain('test-error')
  expect(chart.setOption.mock.lastCall[0].series.map(series => series.data)).toEqual([[2], [0], [null]])
})

it('没有趋势时显示空态并在卸载时清理实例', async () => {
  await openChart(Productivity, { data_status: 'unavailable' }, { trend: [] })
  expect(wrapper.text()).toContain('暂无趋势数据')
  expect(wrapper.text()).toContain('暂不可用')
  wrapper.unmount()
  expect(chart.dispose).toHaveBeenCalledOnce()
})

it('双向事件对可展示，未进入前五条边的孤立节点不渲染', async () => {
  const links = [{ source: 'A', target: 'B', value: 4 }, { source: 'B', target: 'A', value: 2 }]
  await openChart(CohortPath, { cohorts: [] }, { nodes: [{ name: 'A' }, { name: 'B' }, { name: 'C' }], links })
  wrapper.vm.activeTab = 'path'
  await settle(wrapper)
  const graph = chart.setOption.mock.lastCall[0].series[0]
  expect(graph.type).toBe('graph')
  expect(graph.data.map(node => node.name)).toEqual(['A', 'B'])
  expect(graph.links).toEqual(links)
})

it('统计故障时不误报没有访问样本', async () => {
  await openChart(CohortPath, { status: 'unavailable', cohorts: [{ size: 0 }] }, { nodes: [], links: [] })
  expect(wrapper.text()).toContain('留存统计暂不可用')
  expect(wrapper.text()).not.toContain('暂无留存数据')
})
