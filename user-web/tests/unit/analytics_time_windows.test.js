import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import { settle } from './settle-helper'
import i18n from '@/i18n'
import Statistics from '@/views/clue/Statistics.vue'
import Funnel from '@/views/conversionFunnel/List.vue'

const api = vi.hoisted(() => ({
  list: vi.fn(), statistics: vi.fn(), statisticsRange: vi.fn(), getLeadMiningClueStats: vi.fn(),
  getFunnel: vi.fn(), getStageDetails: vi.fn(), safeInit: vi.fn(), ensureCatalog: vi.fn()
}))
vi.mock('@/api/clue', () => ({ clueApi: api }))
vi.mock('@/api/leadMining', () => ({ getLeadMiningClueStats: api.getLeadMiningClueStats }))
vi.mock('@/api/conversionFunnel', () => ({ default: api }))
vi.mock('@/utils/echarts', () => ({ safeInit: api.safeInit }))
vi.mock('@/stores/channelCatalog', () => ({
  useChannelCatalogStore: () => ({ ensure: api.ensureCatalog, channelLabel: value => value === 'sagex' ? 'SageX 采集与桥接' : value })
}))

let wrapper
let previousLocale
const charts = new Map()
const windowDates = [new Date(2026, 1, 1), new Date(2026, 1, 5)]

beforeEach(() => {
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  api.safeInit.mockImplementation(element => {
    const chart = { setOption: option => charts.set(element, option), dispose: vi.fn() }
    return chart
  })
})

afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = previousLocale
  charts.clear()
  ElMessage.closeAll()
  document.body.replaceChildren()
  vi.resetAllMocks()
})

async function mountPage(component) {
  wrapper = mount(component, { attachTo: document.body, global: { plugins: [i18n, ElementPlus] } })
  await settle(wrapper)
}

async function changeRange(range) {
  const picker = wrapper.getComponent({ name: 'ElDatePicker' })
  picker.vm.$emit('update:modelValue', range)
  await settle(wrapper)
}

describe('线索统计日期口径', () => {
  beforeEach(() => {
    const now = new Date()
    const todayKey = `${String(now.getMonth() + 1).padStart(2, '0')}-${String(now.getDate()).padStart(2, '0')}`
    api.statistics.mockResolvedValue([{ type: 3, total: 12, verify_total: 11 }])
    api.getLeadMiningClueStats.mockResolvedValue({ by_lead_role: [{ lead_role: 'supply', total: 12 }], by_channel: [{ source_channel: '线下渠道', total: 12 }] })
    api.list.mockResolvedValue({ total: 1, list: [{ type: 3, create_time: Math.floor(Date.now() / 1000) }] })
    api.statisticsRange.mockResolvedValue({
      by_type: [{ type: 3, total: 4, verify_total: 3 }],
      by_lead_role: [{ lead_role: 'demand', total: 4 }],
      by_channel: [{ source_channel: '本地渠道', total: 4 }],
      today_by_type: [{ type: 3, total: 1 }],
      today_total: 1,
      month_total: 1,
      daily: [{ day: todayKey, total: 1 }]
    })
  })

  it('区间统计按渠道汇总，不把未查询的本月和趋势填零，清空恢复当前窗口', async () => {
    await mountPage(Statistics)
    await changeRange(['2026-02-01', '2026-02-05'])
    expect(api.statisticsRange).toHaveBeenCalledWith(windowDates[0].getTime() / 1000, new Date(2026, 1, 5, 23, 59, 59).getTime() / 1000)
    expect(wrapper.get('.stats-row').text()).toContain('75%')
    expect(wrapper.get('.stats-row').text()).toContain('本月新增')
    expect(wrapper.get('.el-table').text()).toContain('今日新增')
    expect([...charts.values()].find(option => option.series[0].type === 'pie').series[0].data).toEqual([{ name: '本地渠道', value: 4 }])
    await changeRange(null)
    expect(api.statisticsRange).toHaveBeenLastCalledWith(0, 0)
    expect(wrapper.get('.stats-row').text()).toMatch(/本月新增\s*1/)
    expect(wrapper.get('.el-table tbody td:last-child').text()).toBe('1')
    expect([...charts.values()].find(option => option.series[0].type === 'line').series[0].data.at(-1)).toBe(1)
  })

  it('日期区间失败时不沿用其他日期的角色统计', async () => {
    await mountPage(Statistics)
    api.statisticsRange.mockRejectedValueOnce(new Error('unavailable'))
    await changeRange(['2026-02-01', '2026-02-05'])
    expect(wrapper.get('.role-grid').text()).not.toContain('12')
  })

  it('切换柱状与折线时保留同一日期的实际数量和坐标轴提示', async () => {
    await mountPage(Statistics)
    const [element, line] = [...charts.entries()].find(([, option]) => option.series[0].type === 'line')
    const trend = wrapper.getComponent({ name: 'ElRadioGroup' })
    trend.vm.$emit('update:modelValue', 'bar')
    trend.vm.$emit('change', 'bar')
    await settle(wrapper)
    const bar = charts.get(element)
    expect(bar.series[0].type).toBe('bar')
    expect(bar.xAxis.data.at(-1)).toBe(line.xAxis.data.at(-1))
    expect(bar.series[0].data.at(-1)).toBe(1)
    expect(bar.series[0].data).toEqual(line.series[0].data)
    expect(bar.tooltip.trigger).toBe('axis')
    expect(line.tooltip.trigger).toBe('axis')
  })

  it('先发起的趋势请求最后返回不能覆盖选定区间', async () => {
    let resolveFirst
    api.statisticsRange.mockReturnValueOnce(new Promise(resolve => { resolveFirst = resolve }))
    await mountPage(Statistics)
    await changeRange(['2026-02-01', '2026-02-05'])
    resolveFirst({
      by_type: [{ type: 3, total: 12, verify_total: 11 }],
      by_lead_role: [{ lead_role: 'supply', total: 12 }],
      by_channel: [{ source_channel: '线下渠道', total: 12 }]
    })
    await settle(wrapper)
    expect(wrapper.get('.stats-row').text()).toContain('75%')
    expect(wrapper.get('.role-grid').text()).toContain('需求方4')
  })
})

describe('漏斗报告与明细窗口', () => {
  beforeEach(() => {
    api.getFunnel.mockImplementation(async params => ({
      start_time: '2026-01-01T00:00:00Z', end_time: '2026-01-31T23:59:59Z', ...params,
      stages: [
        { stage: 'visit', name: '访问', count: 0, rate: 100, drop_rate: 0 },
        { stage: 'clue', name: '线索', count: 6, rate: 0, drop_rate: 0 },
        { stage: 'intent', name: '意向', count: 3, rate: 0, drop_rate: 0 }
      ]
    }))
    api.getStageDetails.mockResolvedValue({ stage: 'clue', name: '线索', count: 6, rate: 0 })
  })

  it('用本地整日起止请求报告和明细，清空日期后恢复服务端默认窗口', async () => {
    await mountPage(Funnel)
    await changeRange(windowDates)
    const window = { start_time: windowDates[0].toISOString(), end_time: new Date(2026, 1, 5, 23, 59, 59, 999).toISOString() }
    expect(api.getFunnel).toHaveBeenLastCalledWith(window)
    expect(api.getStageDetails).toHaveBeenLastCalledWith('clue', window)
    await changeRange(null)
    expect(api.getFunnel).toHaveBeenLastCalledWith({})
    const select = wrapper.getComponent({ name: 'ElSelect' })
    expect(select.props('clearable')).toBe(true)
    select.vm.$emit('update:modelValue', '')
    select.vm.$emit('change', '')
    await settle(wrapper)
    expect(wrapper.find('.loss-card .el-descriptions').exists()).toBe(false)
    expect(wrapper.get('.loss-card button').attributes('disabled')).toBeDefined()
  })

  it('后端断链占位值不能被当成有分母的相邻阶段实测零', async () => {
    await mountPage(Funnel)
    const rows = wrapper.findAll('.chart-row tbody tr')
    expect(rows[1].findAll('td')[2].text()).toBe('—')
    expect(rows[2].findAll('td')[2].text()).toBe('50.0%')
    expect(rows[2].findAll('td')[3].text()).toBe('50.0%')
  })

  it('按账号分组的线索来源不解析成同号渠道，也不自动初始化渠道目录', async () => {
    api.getStageDetails.mockResolvedValueOnce({ stage: 'clue', count: 6, top_sources: [{ source: '123', count: 6 }] })
    await mountPage(Funnel)
    expect(wrapper.get('.src-table tbody td').text()).toBe('123')
    expect(api.ensureCatalog).not.toHaveBeenCalled()
  })

  it('详情接口按全量意向统计时，当前报告数量和相邻比值仍保持同一口径', async () => {
    await mountPage(Funnel)
    api.getStageDetails.mockResolvedValueOnce({ stage: 'intent', name: '意向', count: 18, rate: 300 })
    const stage = wrapper.getComponent({ name: 'ElSelect' })
    stage.vm.$emit('update:modelValue', 'intent')
    stage.vm.$emit('change', 'intent')
    await settle(wrapper)
    const values = wrapper.findAll('.loss-card .el-descriptions__content').map(cell => cell.text())
    expect(values.slice(0, 3)).toEqual(['意向', '3', '50.0%'])
  })

  it('空报告不查无效详情，刷新失败时清掉旧窗口', async () => {
    api.getFunnel.mockResolvedValueOnce({ stages: [] })
    await mountPage(Funnel)
    expect(api.getStageDetails).not.toHaveBeenCalled()
    await wrapper.get('.page-header button').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.chart-row').text()).toContain('意向')
    api.getFunnel.mockRejectedValueOnce(new Error('unavailable'))
    await wrapper.get('.page-header button').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.chart-row').text()).not.toContain('意向')
    expect(wrapper.find('.loss-card .el-descriptions').exists()).toBe(false)
  })
})
