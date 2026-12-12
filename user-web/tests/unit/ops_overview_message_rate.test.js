import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import OpsOverview from '@/views/OpsOverview/Index.vue'
import i18n from '@/i18n'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({
  getSystemStatus: vi.fn(), getOpsStats: vi.fn(), getModuleStatus: vi.fn(),
  getRecentOperations: vi.fn(), get: vi.fn()
}))
vi.mock('@/api/cockpit', () => api)
vi.mock('@/utils/request', () => ({ http: { get: api.get } }))

let wrapper
let previousLocale

beforeEach(() => {
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  api.getSystemStatus.mockResolvedValue({ system_uptime: '2h 30m' })
  api.getModuleStatus.mockResolvedValue({ nodes: [], window: '24h0m0s' })
  api.getRecentOperations.mockResolvedValue({})
  api.get.mockResolvedValue({ count: 0 })
})

afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = previousLocale
  vi.restoreAllMocks()
  vi.clearAllMocks()
})

async function messageCard(metrics) {
  api.getOpsStats.mockResolvedValue(metrics)
  wrapper = mount(OpsOverview, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
  return wrapper.findAll('.status-card')[2]
}

describe('运维总览消息速率', () => {
  it.each([
    [2, 3, '5'],
    [0, 0, '0'],
    [0.25, 0.5, '0.75']
  ])('入站 %s 和出站 %s 按条每分钟展示合计', async (inbound, outbound, total) => {
    const card = await messageCard({ inbound_rate_per_min: inbound, outbound_rate_per_min: outbound })
    expect(card.get('.status-label').text()).toBe('消息速率（条/分钟）')
    expect(card.get('.status-value').text()).toBe(total)
    expect(card.get('.status-meta').text()).toBe(`最近一小时平均 · 入站 ${inbound} · 出站 ${outbound}`)
    expect(card.text()).not.toContain('今日消息')
    expect(card.text()).not.toContain('环比')
  })

  it('原始值先求和再展示最多两位小数', async () => {
    const card = await messageCard({ inbound_rate_per_min: 19.266666666666666, outbound_rate_per_min: 0.13333333333333333 })
    expect(card.get('.status-value').text()).toBe('19.4')
    expect(card.get('.status-meta').text()).toBe('最近一小时平均 · 入站 19.27 · 出站 0.13')
  })

  it('合计不累加已舍入的分项', async () => {
    const card = await messageCard({ inbound_rate_per_min: 0.004, outbound_rate_per_min: 0.004 })
    expect(card.get('.status-value').text()).toBe('0.01')
    expect(card.get('.status-meta').text()).toBe('最近一小时平均 · 入站 0 · 出站 0')
  })

  it.each([
    [{}, '-', '-'],
    [{ inbound_rate_per_min: 2 }, '2', '-'],
    [{ inbound_rate_per_min: null, outbound_rate_per_min: 0 }, '-', '0'],
    [{ inbound_rate_per_min: 'invalid', outbound_rate_per_min: 1 }, '-', '1'],
    [{ inbound_rate_per_min: -1, outbound_rate_per_min: 1 }, '-', '1'],
    [{ inbound_rate_per_min: Infinity, outbound_rate_per_min: 1 }, '-', '1']
  ])('缺失或非法指标 %j 不冒充完整零速率', async (metrics, inbound, outbound) => {
    const card = await messageCard(metrics)
    expect(card.get('.status-value').text()).toBe('-')
    expect(card.get('.status-meta').text()).toBe(`最近一小时平均 · 入站 ${inbound} · 出站 ${outbound}`)
  })

  it('接口失败后显示未取得速率', async () => {
    const failure = new Error('rate unavailable')
    const errorLog = vi.spyOn(console, 'error').mockImplementation(() => {})
    api.getOpsStats.mockRejectedValue(failure)
    wrapper = mount(OpsOverview, { global: { plugins: [ElementPlus, i18n] } })
    await settle(wrapper)
    const card = wrapper.findAll('.status-card')[2]
    expect(card.get('.status-value').text()).toBe('-')
    expect(card.get('.status-meta').text()).toBe('最近一小时平均 · 入站 - · 出站 -')
    expect(errorLog).toHaveBeenCalledWith('load overview partial failure:', failure)
  })

  it('英文文案明确单位与平均窗口', async () => {
    i18n.global.locale.value = 'en'
    const card = await messageCard({ inbound_rate_per_min: 2, outbound_rate_per_min: 3 })
    expect(card.get('.status-label').text()).toBe('Message rate (messages/min)')
    expect(card.get('.status-value').text()).toBe('5')
    expect(card.get('.status-meta').text()).toBe('Last-hour average · Inbound 2 · Outbound 3')
  })
})
