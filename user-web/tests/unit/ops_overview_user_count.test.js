import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import OpsOverview from '@/views/OpsOverview/Index.vue'
import i18n from '@/i18n'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({
  getSystemStatus: vi.fn(), getOpsStats: vi.fn(), getModuleStatus: vi.fn(),
  getRecentOperations: vi.fn(), get: vi.fn(), listSystemUsers: vi.fn(), getBootstrap: vi.fn()
}))
vi.mock('@/api/cockpit', () => api)
vi.mock('@/utils/request', () => ({ http: { get: api.get } }))
vi.mock('@/api/systemUser', () => ({ listSystemUsers: api.listSystemUsers }))
vi.mock('@/utils/bootstrapState', () => ({ getBootstrap: api.getBootstrap }))

let wrapper
let previousLocale

beforeEach(() => {
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  api.getOpsStats.mockResolvedValue({})
  api.getModuleStatus.mockResolvedValue({ nodes: [], window: '24h0m0s' })
  api.getRecentOperations.mockResolvedValue({})
  api.get.mockResolvedValue({ count: 0 })
  api.getBootstrap.mockReturnValue({ tenantMode: true, resolved: true })
  api.getSystemStatus.mockResolvedValue({ total_users: 999 })
})

afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = previousLocale
  vi.restoreAllMocks()
  vi.clearAllMocks()
})

async function userCard() {
  wrapper = mount(OpsOverview, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
  return wrapper.findAll('.status-card')[1]
}

describe('运维总览用户计数', () => {
  it('异常列表仍在加载时独立显示租户人数、消息速率和告警', async () => {
    let finishAnomalies
    api.getRecentOperations.mockReturnValue(new Promise(resolve => { finishAnomalies = resolve }))
    api.listSystemUsers.mockResolvedValue({ total: 12 })
    api.getOpsStats.mockResolvedValue({ inbound_rate_per_min: 2.123, outbound_rate_per_min: 1 })
    api.get.mockResolvedValue({ count: 4 })
    await userCard()
    const values = () => wrapper.findAll('.status-value').map(value => value.text())
    expect(values()).toEqual(['仅平台运营可见', '12', '3.12', '4'])
    finishAnomalies({ node_abnormal: [{ age_min: 3 }] })
    await settle(wrapper)
    expect(wrapper.text()).toContain('节点异常')
    expect(values()).toEqual(['仅平台运营可见', '12', '3.12', '4'])
  })

  it.each([0, 12])('按当前租户列表 total 展示用户总数 %s', async total => {
    api.listSystemUsers.mockResolvedValue({ total, list: [] })
    const card = await userCard()
    expect(card.get('.status-label').text()).toBe('用户总数')
    expect(card.get('.status-value').text()).toBe(String(total))
    expect(card.get('.status-meta').text()).toBe('系统用户统计')
    expect(card.text()).not.toContain('在线用户')
    expect(api.listSystemUsers).toHaveBeenCalledWith({ page: 1, size: 1 })
    expect(api.getSystemStatus).not.toHaveBeenCalled()
    expect(wrapper.findAll('.status-card')[0].text()).toContain('仅平台运营可见')
  })

  it.each([{}, { online_users: 3, active_users: 8 }, { total: null }, { total: -1 }, { total: 0.5 }, { total: '12' }, { total: Infinity }])('缺失或非法总数 %j 不伪造在线人数或零值', async response => {
    api.listSystemUsers.mockResolvedValue(response)
    const card = await userCard()
    expect(card.get('.status-value').text()).toBe('-')
    expect(card.get('.status-meta').text()).toBe('用户统计加载失败')
  })

  it.each([403, 500])('租户用户列表请求失败 %s 保留未知总数', async status => {
    api.listSystemUsers.mockRejectedValue(Object.assign(new Error('statistics unavailable'), { status }))
    const card = await userCard()
    expect(card.get('.status-value').text()).toBe('-')
    expect(card.get('.status-meta').text()).toBe('用户统计加载失败')
  })

  it('等待响应时不预填零，返回真实零后显示零', async () => {
    let resolveStatus
    api.listSystemUsers.mockReturnValue(new Promise(resolve => { resolveStatus = resolve }))
    const card = await userCard()
    expect(card.get('.status-value').text()).toBe('-')
    expect(card.text()).not.toContain('用户统计加载失败')
    resolveStatus({ total: 0 })
    await settle(wrapper)
    expect(card.get('.status-value').text()).toBe('0')
  })

  it('英文标题和来源描述准确表达总数', async () => {
    i18n.global.locale.value = 'en'
    api.listSystemUsers.mockResolvedValue({ total: 12 })
    const card = await userCard()
    expect(card.get('.status-label').text()).toBe('Total users')
    expect(card.get('.status-value').text()).toBe('12')
    expect(card.get('.status-meta').text()).toBe('System user statistics')
  })
})
