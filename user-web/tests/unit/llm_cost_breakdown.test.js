import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import CostDashboard from '@/views/llmRouting/CostDashboard.vue'
import { http } from '@/utils/request'
import { safeInit } from '@/utils/echarts'
import { settle } from './settle-helper'

vi.mock('@/utils/request', () => ({ http: { get: vi.fn() } }))
vi.mock('@/utils/echarts', () => ({ safeInit: vi.fn(), safeDispose: vi.fn() }))

const usage = { total_failed: 2, by_scenario: [{ scenario: 'summary', call_count: 9, total_cost: 0 }] }
const costs = { by_model: [{ provider: 'model-a', call_count: 7, total_cost: 2.5 }] }
let wrapper
let charts

async function selectGroup(group) {
  await wrapper.get(`input[value="${group}"]`).setValue(true)
  await settle(wrapper)
}

beforeEach(async () => {
  charts = new Map()
  safeInit.mockImplementation(element => {
    if (!charts.has(element)) charts.set(element, {
      setOption(option) { this.series = option.series },
      clear() { this.series = [] }
    })
    return charts.get(element)
  })
  http.get.mockImplementation(async url => url === '/api/llm/usage' ? usage : costs)
  wrapper = mount(CostDashboard, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
  expect(wrapper.get('tbody').text()).toContain('summary')
})

afterEach(() => wrapper.unmount())

describe('成本看板维度切换', () => {
  it('标题与所选分组一致，智能体没有数据时不宣称成本为零', async () => {
    expect(wrapper.text()).toContain('成本均为 0')
    await selectGroup('model')
    expect(wrapper.get('.card-header span').text()).toBe('模型维度')
    expect(wrapper.get('tbody').text()).toContain('model-a')
    expect(wrapper.text()).toContain('按模型的成本占比')
    expect([...charts.values()][1].series[0].data).toEqual([{ name: 'model-a', value: 2.5 }])
    await selectGroup('agent')
    expect(wrapper.get('.card-header span').text()).toBe('智能体维度')
    expect(wrapper.text()).toContain('按智能体统计不可用')
    expect(wrapper.text()).not.toContain('成本均为 0')
  })

  it('切回场景后忽略迟到的模型读数', async () => {
    let finishOlderRequest
    http.get.mockReturnValueOnce(costs).mockReturnValueOnce(new Promise(resolve => { finishOlderRequest = resolve }))
    await selectGroup('model')
    await selectGroup('scenario')
    finishOlderRequest({ total_failed: 33, by_scenario: [{ scenario: 'stale', call_count: 44 }] })
    await settle(wrapper)
    expect(wrapper.get('tbody').text()).toContain('summary')
    expect(wrapper.get('.warning .stat-value').text()).toBe('2')
    expect([...charts.values()][0].series[1].data).toEqual([9])
  })

  it('分组读取失败后移除旧图，标明失败并允许切回', async () => {
    http.get.mockRejectedValueOnce(new Error('offline'))
    await selectGroup('model')
    expect([...charts.values()].map(chart => chart.series)).toEqual([[], []])
    expect(wrapper.get('.breakdown-card .el-empty__description').text()).toBe(i18n.global.t('加载失败'))
    expect(wrapper.get('.warning .stat-value').text()).toBe('—')
    expect(wrapper.text()).not.toContain('当前时间窗口内没有调用记录')
    await selectGroup('scenario')
    expect(wrapper.get('tbody').text()).toContain('summary')
    expect([...charts.values()][1].series[0].data).toEqual([{ name: 'summary', value: 9 }])
  })
})
