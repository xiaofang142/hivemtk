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
  api.getOpsStats.mockResolvedValue({})
  api.getRecentOperations.mockResolvedValue({})
  api.get.mockResolvedValue({ count: 0 })
})

afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = previousLocale
  vi.restoreAllMocks()
  vi.clearAllMocks()
})

async function moduleTable(node, window) {
  api.getModuleStatus.mockResolvedValue({ nodes: [{ node_label: '验收节点', ...node }], window })
  wrapper = mount(OpsOverview, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
  return wrapper.findAll('.el-table')[0]
}

function observationCell(table, label = '观测次数') {
  const headers = table.findAll('.el-table__header-wrapper th').map(cell => cell.text())
  expect(headers).toContain(label)
  expect(headers).not.toContain('QPS')
  return table.get('.el-table__body tbody tr').findAll('td')[headers.indexOf(label)].text()
}

describe('运维总览节点观测次数', () => {
  it.each([
    [120, '24h0m0s'],
    [0, '2h0m0s'],
    [1, '5m0s']
  ])('观测次数 %s 与真实窗口 %s 分别展示', async (total, window) => {
    const table = await moduleTable({ total }, window)
    expect(observationCell(table)).toBe(String(total))
    expect(wrapper.get('.module-window').text()).toBe(`统计窗口：${window}`)
  })

  it('没有观测次数时不借用速率字段', async () => {
    const table = await moduleTable({ qps: 7, rate_per_min: 120 }, '1h0m0s')
    expect(observationCell(table)).toBe('-')
  })

  it('统计窗口缺失时明确显示占位符', async () => {
    await moduleTable({ total: 120 })
    expect(wrapper.get('.module-window').text()).toBe('统计窗口：-')
  })

  it('英文文案保留次数和窗口语义', async () => {
    i18n.global.locale.value = 'en'
    const table = await moduleTable({ total: 120 }, '24h0m0s')
    expect(observationCell(table, 'Observations')).toBe('120')
    expect(wrapper.get('.module-window').text()).toBe('Statistics window: 24h0m0s')
  })
})
