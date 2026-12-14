import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { settle } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }))

vi.mock('@/utils/request', () => ({ http }))

const chart = vi.hoisted(() => ({ setOption: vi.fn() }))
const echarts = vi.hoisted(() => ({ init: vi.fn(), getInstanceByDom: vi.fn() }))
vi.mock('echarts', () => echarts)

import ObservabilityDashboard from '@/views/observabilityDashboard/Index.vue'

let mountedWrapper

const SNAPSHOT = {
  generated_at: '2026-11-10T12:00:00Z',
  window: '7d',
  ai_cost: { calls: 0, success_calls: 0, prompt_tokens: 0, completion_tokens: 0, total_tokens: 0, cost: 0, avg_latency_ms: 0, by_provider: [], by_scenario: [] },
  delivery: { delivered: 0, failed: 0, inflight: 0, rate: 0, by_channel: [] },
  funnel: { stages: [] },
  channel_health: { channels: [], domain_banned: 0, domain_total: 0 },
  route: {
    north_star: {
      intent_accuracy: 87.5,
      resolve_rate: 70,
      handoff_rate: 20,
      corrections: 1,
      intent_recognized: 8,
      sessions: 10,
      resolved: 7,
      handoff: 2
    },
    intent_distribution: [
      { intent_type: 'order_status', count: 7 },
      { intent_type: 'complaint', count: 3 }
    ],
    chain_hit_rate: [
      { chain_name: 'order_status', hits: 6, misses: 2, hit_rate: 75 }
    ],
    tool_success_rate: [
      { tool_name: 'order.lookup', calls: 5, success: 4, success_rate: 80 }
    ]
  }
}

function stubHappy() {
  http.get.mockImplementation((url) => {
    if (url === '/api/observability/dashboard') return Promise.resolve(SNAPSHOT)
    return Promise.reject(new Error(`不该再请求 ${url}`))
  })
}

async function mountPage() {
  mountedWrapper = mount(ObservabilityDashboard, { attachTo: document.body, global: { plugins: [ElementPlus] } })
  await settle(mountedWrapper)
  return mountedWrapper
}

beforeEach(() => {
  vi.clearAllMocks()
  echarts.getInstanceByDom.mockReturnValue(undefined)
  echarts.init.mockImplementation(element => {
    if (!(element instanceof HTMLElement) || !element.isConnected) {
      throw new Error('Chart initialization requires a mounted container')
    }
    return {
      setOption: chart.setOption,
      dispose: vi.fn(),
      isDisposed: () => false,
      getDom: () => element
    }
  })
  stubHappy()
})

afterEach(() => {
  mountedWrapper?.unmount()
  mountedWrapper = undefined
  document.body.replaceChildren()
})

describe('TB-11 刀5：北极星三指标卡读 route.north_star 字段', () => {
  it('意图准确率/解决率/转人工率渲染为百分比，分子分母读数同卡展示', async () => {
    const wrapper = await mountPage()
    const values = wrapper.findAll('.stat-value').map((n) => n.text().trim())
    expect(values).toContain('87.5%')
    expect(values).toContain('70%')
    expect(values).toContain('20%')
    const text = wrapper.text()
    expect(text).toContain('识别 8 · 纠错 1')
    expect(text).toContain('已了结 7/10 会话')
    expect(text).toContain('转人工 2/10 会话')
  })

  it('请求带 window=7d（默认窗口口径与后端一致）', async () => {
    await mountPage()
    const call = http.get.mock.calls.find(([url]) => url === '/api/observability/dashboard')
    expect(call[1]).toEqual({ window: '7d' })
  })
})

describe('TB-11 刀5：三图喂给画布的是接口数值序列', () => {
  it('等待数据挂载三块画布后才初始化，并在卸载时释放三张图', async () => {
    let resolveSnapshot
    http.get.mockReturnValue(new Promise(resolve => { resolveSnapshot = resolve }))
    const wrapper = await mountPage()
    expect(wrapper.findAll('.chart')).toHaveLength(0)
    expect(echarts.init).not.toHaveBeenCalled()

    resolveSnapshot(SNAPSHOT)
    await settle(wrapper)
    expect(echarts.init).toHaveBeenCalledTimes(3)
    expect(echarts.init.mock.calls.map(([element]) => element)).toEqual(wrapper.findAll('.chart').map(container => container.element))
    expect(chart.setOption).toHaveBeenCalledTimes(3)
    expect(chart.setOption.mock.calls.map(([option]) => option.series.map(series => series.data))).toEqual([
      [[7, 3]],
      [[6], [2]],
      [[80]]
    ])

    const instances = echarts.init.mock.results.map(result => result.value)
    wrapper.unmount()
    mountedWrapper = undefined
    expect(instances).toHaveLength(3)
    for (const instance of instances) expect(instance.dispose).toHaveBeenCalledOnce()
  })

  it('三张柱图悬停同一类别时展示该类全部系列，包括命中和跳过', async () => {
    await mountPage()
    expect(chart.setOption.mock.calls.map(([option]) => option.tooltip?.trigger)).toEqual(['axis', 'axis', 'axis'])
  })

  it('意图分布图 x=intent_type y=count', async () => {
    await mountPage()
    expect(chart.setOption).toHaveBeenCalledTimes(3)
    const opt = chart.setOption.mock.calls[0][0]
    expect(opt.xAxis.data).toEqual(['order_status', 'complaint'])
    expect(opt.series[0].data).toEqual([7, 3])
  })

  it('链命中率图命中/跳过堆叠且按 chain_name 分组', async () => {
    await mountPage()
    expect(chart.setOption).toHaveBeenCalledTimes(3)
    const opt = chart.setOption.mock.calls[1][0]
    expect(opt.xAxis.data).toEqual(['order_status'])
    expect(opt.series[0].name).toBe('命中')
    expect(opt.series[0].stack).toBe('chain')
    expect(opt.series[0].data).toEqual([6])
    expect(opt.series[1].name).toBe('跳过')
    expect(opt.series[1].data).toEqual([2])
  })

  it('工具成功率图 y 轴固定 0–100（百分比口径）', async () => {
    await mountPage()
    expect(chart.setOption).toHaveBeenCalledTimes(3)
    const opt = chart.setOption.mock.calls[2][0]
    expect(opt.xAxis.data).toEqual(['order.lookup'])
    expect(opt.series[0].data).toEqual([80])
    expect(opt.yAxis.min).toBe(0)
    expect(opt.yAxis.max).toBe(100)
  })

  it('空态渲染「暂无」文案，三块画布都不画图', async () => {
    http.get.mockImplementation(() => Promise.resolve({
      ...SNAPSHOT,
      route: {
        north_star: SNAPSHOT.route.north_star,
        intent_distribution: [],
        chain_hit_rate: [],
        tool_success_rate: []
      }
    }))
    const wrapper = await mountPage()
    const text = wrapper.text()
    expect(text).toContain('窗口内无意图识别记录')
    expect(text).toContain('窗口内无绑定链调用')
    expect(text).toContain('窗口内无工具调用')
    expect(chart.setOption).not.toHaveBeenCalled()
    expect(echarts.init).not.toHaveBeenCalled()
  })
})
