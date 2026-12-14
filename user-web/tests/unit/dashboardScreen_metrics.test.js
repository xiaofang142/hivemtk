import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import DashboardScreen from '@/views/dashboardScreen/List.vue'
import { safeInit } from '@/utils/echarts'
import { settle } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn() }))
const chartOptions = vi.hoisted(() => new Map())
vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/utils/echarts', () => ({
  safeInit: vi.fn(element => ({
    setOption: options => chartOptions.set(element, options),
    resize: vi.fn()
  })),
  safeDispose: vi.fn()
}))

let wrapper
let originalLocale
let dashboard

beforeEach(() => {
  originalLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  const dates = Array.from({ length: 30 }, (_, day) => new Date(Date.UTC(2026, 10, 14 + day)).toISOString().slice(5, 10))
  const clues = [...Array(29).fill(0), 17]
  const channels = [{ name: 'direct', value: 80 }, { name: '未知', value: 22 }]
  dashboard = {
    kpis: [
      { label: '总线索', value: 102, trend: -94 },
      { label: '今日线索', value: 1, trend: -94 },
      { label: '总客户', value: 120, trend: 0 },
      { label: '总成单', value: 4, trend: 0 },
      { label: '已验证线索', value: 34, trend: 0 },
      { label: '验证率', value: 33, trend: 0 }
    ],
    trend: { dates, clues, visits: [...clues], conversions: [...Array(29).fill(0), 2] },
    channels,
    sources: channels.slice(0, 5),
    funnel: [{ name: '线索', value: 102 }, { name: '客户', value: 120 }, { name: '成单', value: 4 }],
    regions: [{ name: '北京', value: 102 }],
    conversion: { dates: ['本周', '上周'], thisWeek: [5], lastWeek: [12] }
  }
  http.get.mockImplementation(async endpoint => {
    if (endpoint === '/api/dashboards/data') return dashboard
    if (endpoint === '/api/dashboards/activities') return []
    throw new Error(`Unexpected endpoint ${endpoint}`)
  })
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = undefined
  i18n.global.locale.value = originalLocale
  chartOptions.clear()
  vi.clearAllMocks()
})

async function mountScreen() {
  wrapper = mount(DashboardScreen, { global: { plugins: [i18n, ElementPlus] } })
  await settle(wrapper)
}

function card(label) {
  return wrapper.findAll('.kpi-card').find(item => item.get('.kpi-label').text() === label)
}

function chartByHeading(heading) {
  const panel = wrapper.findAll('.chart-card').find(item => item.get('.el-card__header').text().includes(heading))
  return chartOptions.get(panel.get('.chart-container').element)
}

describe('运营大屏聚合接口', () => {
  it('仅在今日线索展示昨日 17 到今日 1 的跌幅，保留总量 102 和验证率的百分数单位', async () => {
    dashboard.kpis.reverse()
    await mountScreen()
    expect(card('总线索').text()).toBe('总线索102')
    expect(card('今日线索').get('.kpi-value').text()).toBe('1')
    expect(card('今日线索').get('.kpi-trend').text()).toBe('▼ 94%较昨日')
    expect(wrapper.findAll('.kpi-trend')).toHaveLength(1)
    expect(card('验证率').get('.kpi-value').text()).toBe('33%')
    expect(card('订单总数').get('.kpi-value').text()).toBe('4')
  })

  it.each([
    ['昨日零基数', 0, 100],
    ['昨日缺失', null, 100],
    ['与昨日冲突', 17, 100],
    ['服务端未提供涨跌', 17, null]
  ])('%s 时隐藏日比较', async (_condition, yesterday, change) => {
    dashboard.trend.clues[29] = yesterday
    dashboard.kpis[1].trend = change
    await mountScreen()
    expect(wrapper.text()).not.toContain('较昨日')
  })

  it('日期和计数错位时不以末项推定昨日', async () => {
    dashboard.trend.dates.pop()
    await mountScreen()
    expect(wrapper.text()).not.toContain('较昨日')
    expect(chartByHeading('截至昨日').series[0].data).toEqual([])
  })

  it('与上日相比确实翻倍时保留百分比，验证率不足 1% 时不显示零', async () => {
    dashboard.kpis[1] = { label: '今日线索', value: 34, trend: 100 }
    dashboard.kpis[4].value = 1
    dashboard.kpis[5].value = 0
    await mountScreen()
    expect(card('今日线索').get('.kpi-trend').text()).toBe('▲ 100%较昨日')
    expect(card('验证率').get('.kpi-value').text()).toBe('<1%')
  })

  it('日变化被截为零时不误报持平，矛盾的验证率不显示', async () => {
    dashboard.kpis[0].value = 300
    dashboard.kpis[1] = { label: '今日线索', value: 102, trend: 0 }
    dashboard.trend.clues[29] = 103
    await mountScreen()
    expect(wrapper.text()).not.toContain('较昨日')
    expect(card('验证率').get('.kpi-value').text()).toBe('—')
  })

  it('昨日有基数且新增相同时显示持平，实际零验证率保留单位', async () => {
    dashboard.kpis[1] = { label: '今日线索', value: 17, trend: 0 }
    dashboard.kpis[4].value = 0
    dashboard.kpis[5].value = 0
    await mountScreen()
    expect(card('今日线索').get('.kpi-trend').text()).toBe('0%较昨日')
    expect(card('验证率').get('.kpi-value').text()).toBe('0%')
  })

  it('无总线索时不把服务端的零占位当作验证率', async () => {
    dashboard.kpis[0].value = 0
    dashboard.kpis[4].value = 0
    dashboard.kpis[5].value = 0
    await mountScreen()
    expect(card('总线索').get('.kpi-value').text()).toBe('0')
    expect(card('验证率').get('.kpi-value').text()).toBe('—')
  })

  it('趋势截至昨日，使用订单计数并剔除由线索复制的访问曲线', async () => {
    await mountScreen()
    const trend = [...chartOptions.values()].find(option => option.series[0].type === 'line')
    expect(trend.legend.data).toEqual(['线索', '订单'])
    expect(trend.xAxis.data).toEqual(dashboard.trend.dates)
    expect(trend.series.map(series => [series.name, series.data])).toEqual([
      ['线索', dashboard.trend.clues], ['订单', dashboard.trend.conversions]
    ])
    expect(wrapper.text()).toContain('截至昨日')
  })

  it('来源前五显示各来源的线索条数，地区和分布也使用计数', async () => {
    await mountScreen()
    expect(wrapper.text()).not.toContain('用户来源')
    const sources = chartByHeading('线索来源 TOP5')
    expect(sources.yAxis).toMatchObject({ inverse: true, data: ['direct', '未知'] })
    expect(sources.series[0]).toMatchObject({ data: [80, 22], label: { show: true, formatter: '{c}' } })
    expect(chartByHeading('线索来源分布').series[0].data).toEqual(dashboard.channels)
    expect(chartByHeading('地区').series[0].data).toEqual([102])
  })

  it('各阶段即使总量递增也保留线索、客户、订单顺序，标签和悬浮均为绝对数', async () => {
    await mountScreen()
    const funnel = [...chartOptions.values()].find(option => option.series[0].type === 'funnel')
    expect(funnel.tooltip.formatter).toBe('{b}: {c}')
    expect(funnel.series[0].sort).toBe('none')
    expect(funnel.series[0].label).toMatchObject({ show: true, formatter: '{b}: {c}' })
    expect(funnel.series[0].data).toEqual([
      { name: '线索', value: 102 }, { name: '客户', value: 120 }, { name: '订单', value: 4 }
    ])
    expect(wrapper.text()).toContain('独立总数')
  })

  it('本周和上周的单个百分数对应不同横轴位置，订单线索比可超过 100%', async () => {
    dashboard.conversion.thisWeek = [125]
    await mountScreen()
    const weekly = chartByHeading('订单数 / 线索数')
    expect(weekly.xAxis.data).toEqual(['本周', '上周'])
    expect(weekly.series).toHaveLength(1)
    expect(weekly.series[0].data).toEqual([125, 12])
    expect(weekly.yAxis.axisLabel.formatter).toBe('{value}%')
    expect(weekly.tooltip.valueFormatter(125)).toBe('125%')
  })

  it('周比值的零和缺失都不直接认定为 0%，明确标注零值歧义', async () => {
    dashboard.conversion.thisWeek = [0]
    dashboard.conversion.lastWeek = []
    await mountScreen()
    expect(wrapper.text()).toContain('无分母')
    const weekly = chartByHeading('订单数 / 线索数')
    expect(weekly.series[0].data).toEqual([null, null])
    expect(weekly.tooltip.valueFormatter(null)).toBe('—')
    expect(weekly.tooltip.valueFormatter(NaN)).toBe('—')
    expect(weekly.xAxis.axisLabel.formatter('本周', 0)).toBe('本周 —')
    expect(weekly.xAxis.axisLabel.formatter('上周', 1)).toBe('上周 —')
  })

  it('空分布不阻断后续图表，切换语言时复用实例并同步图例与标题', async () => {
    dashboard.channels = null
    dashboard.sources = null
    dashboard.regions = null
    await mountScreen()
    i18n.global.locale.value = 'en'
    await settle(wrapper)
    expect(chartByHeading('Top 5 lead sources').series[0].data).toEqual([])
    expect(chartByHeading('through yesterday').legend.data).toEqual(['Leads', 'Orders'])
    expect(chartByHeading('Orders / leads').series[0].data).toEqual([5, 12])
    expect(card('Leads today').get('.kpi-trend').text()).toContain('94%')
    expect(http.get).toHaveBeenCalledTimes(2)
    expect(safeInit).toHaveBeenCalledTimes(6)
  })
})
