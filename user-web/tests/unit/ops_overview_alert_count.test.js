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
  api.getSystemStatus.mockResolvedValue({ system_uptime: '2h' })
  api.getOpsStats.mockResolvedValue({})
  api.getModuleStatus.mockResolvedValue({ nodes: [], window: '24h0m0s' })
  api.getRecentOperations.mockResolvedValue({})
})

afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = previousLocale
  vi.restoreAllMocks()
  vi.clearAllMocks()
})

async function alertCard() {
  wrapper = mount(OpsOverview, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
  return wrapper.findAll('.status-card')[3]
}

describe('运维总览告警计数', () => {
  it.each([
    [{ count: 0, unread_count: 9 }, '0', false],
    [{ count: 5, unread_count: 5 }, '5', true],
    [{ unread_count: 3 }, '3', true]
  ])('真实计数 %j 保留零值及告警颜色', async (response, count, warning) => {
    api.get.mockResolvedValue(response)
    const card = await alertCard()
    expect(card.get('.status-value').text()).toBe(count)
    expect(card.classes('status-warn')).toBe(warning)
    expect(card.text()).not.toContain('查看告警中心')
  })

  it.each([{}, null, { count: -1 }, { count: 0.5 }, { count: '3' }, { count: Infinity }])('非法或缺失计数 %j 保留未知状态', async response => {
    api.get.mockResolvedValue(response)
    const card = await alertCard()
    expect(card.get('.status-value').text()).toBe('-')
    expect(card.get('.status-meta').text()).toBe('告警加载失败')
    expect(card.classes('status-warn')).toBe(false)
  })

  it.each([403, 500])('告警请求失败 %s 不显示零告警', async status => {
    api.get.mockRejectedValue(Object.assign(new Error('alerts unavailable'), { status }))
    const card = await alertCard()
    expect(card.get('.status-value').text()).toBe('-')
    expect(card.get('.status-meta').text()).toBe('告警加载失败')
  })

  it('请求尚未返回时不预先显示零告警', async () => {
    let resolveAlerts
    api.get.mockReturnValue(new Promise(resolve => { resolveAlerts = resolve }))
    const card = await alertCard()
    expect(card.get('.status-value').text()).toBe('-')
    expect(card.text()).not.toContain('告警加载失败')
    expect(card.get('.status-meta').text()).toBe('加载中…')
    resolveAlerts({ count: 0 })
    await settle(wrapper)
    expect(card.get('.status-value').text()).toBe('0')
  })

  it('英文错误提示区分加载失败和零告警', async () => {
    i18n.global.locale.value = 'en'
    api.get.mockRejectedValue(new Error('alerts unavailable'))
    const card = await alertCard()
    expect(card.get('.status-value').text()).toBe('-')
    expect(card.get('.status-meta').text()).toBe('Alerts could not be loaded')
  })
})
