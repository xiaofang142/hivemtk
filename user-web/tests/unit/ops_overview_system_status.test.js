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
  api.getOpsStats.mockResolvedValue({ inbound_rate_per_min: 0, outbound_rate_per_min: 0 })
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

async function systemCard() {
  wrapper = mount(OpsOverview, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
  return wrapper.findAll('.status-card')[0]
}

describe('运维总览系统状态', () => {
  it.each([0, 95])('实际统计响应 CPU %s 不推断整体健康状态', async cpu => {
    api.getSystemStatus.mockResolvedValue({ total_users: 12, cpu_usage: cpu, memory_usage: 10, disk_usage: 20, system_uptime: '2h 3m 4s' })
    const card = await systemCard()
    expect(card.get('.status-value').text()).toBe('未提供')
    expect(card.classes()).not.toContain('status-ok')
    expect(card.classes()).not.toContain('status-warn')
    expect(card.get('.status-meta').text()).toBe('运行时长 2h 3m 4s')
  })

  it.each(['', null, 'maintenance', {}])('未知状态 %j 不展示健康颜色', async status => {
    api.getSystemStatus.mockResolvedValue({ status })
    const card = await systemCard()
    expect(card.get('.status-value').text()).toBe('未提供')
    expect(card.classes()).not.toContain('status-ok')
    expect(card.classes()).not.toContain('status-warn')
    expect(card.classes()).not.toContain('status-error')
  })

  it.each([
    ['ok', '正常', 'status-ok'], ['healthy', '正常', 'status-ok'], ['正常', '正常', 'status-ok'],
    ['warn', '告警', 'status-warn'], ['degraded', '告警', 'status-warn'], ['告警', '告警', 'status-warn'],
    ['error', '异常', 'status-error'], ['unhealthy', '异常', 'status-error'], ['异常', '异常', 'status-error']
  ])('明确状态 %s 对应文案和颜色', async (status, text, className) => {
    api.getSystemStatus.mockResolvedValue({ status, system_uptime: 0 })
    const card = await systemCard()
    expect(card.get('.status-value').text()).toBe(text)
    expect(card.classes()).toContain(className)
    if (className !== 'status-ok') expect(card.classes()).not.toContain('status-ok')
  })

  it.each([[403, '仅平台运营可见'], [500, '加载失败']])('请求失败 %s 不保留正常样式', async (status, text) => {
    api.getSystemStatus.mockRejectedValue(Object.assign(new Error('statistics unavailable'), { status }))
    const card = await systemCard()
    expect(card.get('.status-value').text()).toBe(text)
    expect(card.classes()).not.toContain('status-ok')
    expect(card.classes()).not.toContain('status-error')
    expect(card.get('.status-meta').text()).toBe('运行时长 -')
  })

  it('等待状态时使用中性样式和未知运行时长', async () => {
    let resolveStatus
    api.getSystemStatus.mockReturnValue(new Promise(resolve => { resolveStatus = resolve }))
    const card = await systemCard()
    expect(card.get('.status-value').text()).toBe('加载中…')
    expect(card.classes()).not.toContain('status-ok')
    expect(card.get('.status-meta').text()).toBe('运行时长 -')
    resolveStatus({ total_users: 0 })
    await settle(wrapper)
    expect(card.get('.status-value').text()).toBe('未提供')
  })

  it.each([[0, '0h 0m'], [3661, '1h 1m'], ['3661', '1h 1m'], ['2h 3m 4s', '2h 3m 4s']])('保留真实运行时长 %s', async (uptime, text) => {
    api.getSystemStatus.mockResolvedValue({ system_uptime: uptime })
    const card = await systemCard()
    expect(card.get('.status-meta').text()).toBe(`运行时长 ${text}`)
  })

  it.each([undefined, null, '', -1, Infinity, NaN, 'unavailable', true])('缺失或非法运行时长 %s 不冒充零', async uptime => {
    api.getSystemStatus.mockResolvedValue({ system_uptime: uptime })
    const card = await systemCard()
    expect(card.get('.status-meta').text()).toBe('运行时长 -')
  })

  it('英文展示及切换语言不沿用旧状态文案', async () => {
    i18n.global.locale.value = 'en'
    api.getSystemStatus.mockResolvedValue({ total_users: 12, system_uptime: 0 })
    const card = await systemCard()
    expect(card.get('.status-label').text()).toBe('System status')
    expect(card.get('.status-value').text()).toBe('Not provided')
    expect(card.get('.status-meta').text()).toBe('Uptime 0h 0m')
    i18n.global.locale.value = 'zh'
    await settle(wrapper)
    expect(card.get('.status-value').text()).toBe('未提供')
  })
})
