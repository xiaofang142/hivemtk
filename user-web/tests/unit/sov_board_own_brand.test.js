import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh.json'
import {
  mapSovRows,
  ownBrandFromRows,
  getSovWindowTrend
} from '@/views/geo/sovBoardUtils'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({
  getSOV: vi.fn(),
  getSOVTrend: vi.fn(),
  listCompetitors: vi.fn()
}))
const chart = vi.hoisted(() => ({ setOption: vi.fn(), resize: vi.fn(), dispose: vi.fn() }))
vi.mock('@/api/geoProbe.js', () => api)
vi.mock('@/utils/echarts', () => ({ safeInit: () => chart }))
vi.mock('@/views/geo/ProbeModeBanner.vue', () => ({ default: { template: '<div />' } }))
import SovBoard from '@/views/geo/SovBoard.vue'

describe('SOV 自有品牌判定（以后端 is_own 为唯一权威）', () => {
  it('白标租户自有品牌 Acme 保持 is_own=true，竞品保持 false，SOV 不被覆盖', () => {
    const rows = mapSovRows([
      { brand: 'Acme', is_own: true, sov_percent: 70, mentions: 7 },
      { brand: 'Other', is_own: false, sov_percent: 30, mentions: 3 }
    ])

    expect(rows.map((r) => [r.brand, r.is_own, r.sov_percent])).toEqual([
      ['Acme', true, 70],
      ['Other', false, 30]
    ])
    expect(ownBrandFromRows(rows)).toBe('Acme')

    const own = rows.find((r) => r.is_own)
    const competitors = rows.filter((r) => !r.is_own)
    expect(own.sov_percent).toBe(70)
    expect(competitors.map((r) => r.brand)).toEqual(['Other'])
    expect(competitors[0].sov_percent).toBe(30)
  })

  it('品牌名含 hivemtk 但后端标记 is_own=false 时仍为竞品，不被品牌提示误判', () => {
    const [row] = mapSovRows([{ brand: 'hivemtk', is_own: false, sov_percent: 100 }])
    expect(row.brand).toBe('hivemtk')
    expect(row.is_own).toBe(false)
    expect(ownBrandFromRows([row])).toBe('')
  })

  it('老响应缺 is_own 时安全降级为 false，不把任何品牌猜成自有', () => {
    const rows = mapSovRows([
      { brand: 'hivemtk', sov_percent: 55 },
      { brand: 'Acme', sov_percent: 45 }
    ])
    expect(rows.every((r) => r.is_own === false)).toBe(true)
    expect(ownBrandFromRows(rows)).toBe('')
  })

  it('未识别自有品牌返回空串，不回退 HiveMTK', () => {
    expect(ownBrandFromRows(mapSovRows([{ brand: 'Acme', is_own: false, sov_percent: 100 }]))).toBe('')
    expect(ownBrandFromRows([])).toBe('')
  })

  it('环比只匹配同品牌与明确归属，不借用另一自有品牌或旧响应猜归属', () => {
    const row = { brand: 'Acme', is_own: true }
    const current = [{ ...row, sov_percent: 40 }]
    expect(getSovWindowTrend({ current, previous: [
      { brand: 'Another', is_own: true, sov_percent: 80 },
      { brand: 'Acme', is_own: false, sov_percent: 60 }
    ] }, row)).toBeNull()
    expect(getSovWindowTrend({ current, previous: [{ brand: 'Acme', sov_percent: 60 }] }, row)).toBeNull()
  })

  it('上一窗口同名品牌明确标记为竞品时不参与自有品牌环比', () => {
    const row = { brand: 'Acme', is_own: true }
    expect(getSovWindowTrend({
      current: [{ ...row, sov_percent: 50 }],
      previous: [{ brand: 'Acme', is_own: false, sov_percent: 90 }]
    }, row)).toBeNull()
  })

  it('同品牌权威归属优先于同名旧行，两个窗口各自选择有归属的行', () => {
    const row = { brand: 'Acme', is_own: true }
    expect(getSovWindowTrend({
      current: [{ brand: 'Acme', sov_percent: 100 }, { ...row, sov_percent: 40 }],
      previous: [{ brand: 'Acme', sov_percent: 20 }, { ...row, sov_percent: 60 }]
    }, row)).toBe(-20)
  })

  it('保留数值字段规整，并兼容后端 list/data 包装体', () => {
    const rows = mapSovRows({
      list: [{ brand: 'Acme', is_own: true, sov_percent: '70.5', mentions: '3' }]
    })
    expect(rows).toHaveLength(1)
    expect(rows[0].sov_percent).toBe(70.5)
    expect(rows[0].mentions).toBe(3)
    expect(rows[0].avg_sentiment).toBe('neutral')
    expect(rows[0].is_own).toBe(true)
  })
})

describe('SovBoard 组件按后端 is_own 渲染自有品牌', () => {
  let wrapper

  beforeEach(() => {
    vi.clearAllMocks()
    api.getSOV.mockResolvedValue([
      { brand: 'Acme', is_own: true, sov_percent: 70, mentions: 7, total_mentions_all_brands: 10 },
      { brand: 'Other', is_own: false, sov_percent: 30, mentions: 3, total_mentions_all_brands: 10 }
    ])
    api.getSOVTrend.mockResolvedValue({ previous: [] })
    api.listCompetitors.mockResolvedValue([])
  })
  afterEach(() => {
    wrapper?.unmount()
    vi.restoreAllMocks()
  })

  async function renderBoard() {
    const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh } })
    wrapper = mount(SovBoard, { global: { plugins: [ElementPlus, i18n] } })
    await settle(wrapper)
  }

  it('白标租户自有品牌 Acme 带 OWN 标记、SOV=70；竞品 Other 带 30 且无 OWN', async () => {
    await renderBoard()

    const rows = wrapper.findAll('.el-table__body tr')
    const ownRow = rows.find((tr) => tr.text().includes('Acme'))
    const competitorRow = rows.find((tr) => tr.text().includes('Other'))
    expect(ownRow.text()).toContain('OWN')
    expect(ownRow.text()).toContain('70.00%')
    expect(competitorRow.text()).not.toContain('OWN')
    expect(competitorRow.text()).toContain('30.00%')

    const option = chart.setOption.mock.calls[0][0]
    expect(option.series[0].data).toEqual([
      { value: 70, itemStyle: { color: '#409eff' } },
      { value: 30, itemStyle: { color: '#909399' } }
    ])
  })

  it('后端标记 hivemtk 为竞品时不显示 OWN，SOV 也不算作自有', async () => {
    api.getSOV.mockResolvedValue([
      { brand: 'hivemtk', is_own: false, sov_percent: 100, mentions: 9, total_mentions_all_brands: 9 }
    ])
    await renderBoard()

    expect(wrapper.text()).not.toContain('OWN')
    const option = chart.setOption.mock.calls[0][0]
    expect(option.series[0].data[0]).toEqual({ value: 100, itemStyle: { color: '#909399' } })
  })

  it('概览标题使用配置确认的白标品牌，不保留厂商标题', async () => {
    await renderBoard()
    const ownCard = wrapper.findAll('.el-statistic')[0]
    expect(ownCard.text()).toContain('Acme SOV')
    expect(ownCard.text()).not.toContain('HiveMTK')
    expect(ownCard.find('.el-statistic__number').text()).toBe('70.00')
  })

  it('无权威自有品牌时概览用占位与品牌填写提示，不把竞品提及算成自有零值', async () => {
    api.getSOV.mockResolvedValue([
      { brand: 'HiveMTK', is_own: false, sov_percent: 100, mentions: 19 }
    ])
    await renderBoard()
    const cards = wrapper.findAll('.el-statistic')
    expect(cards[0].find('.el-statistic__number').text()).toBe('—')
    expect(cards[3].find('.el-statistic__number').text()).toBe('—')
    expect(wrapper.text()).toContain('请先填写品牌名称')
    expect(wrapper.text()).not.toContain('HiveMTK SOV')
    expect(wrapper.text()).not.toContain('OWN')
  })

  it('未识别自有品牌时统计占位遵守数值组件契约，不产生无效属性告警', async () => {
    const warnings = vi.spyOn(console, 'warn')
    api.getSOV.mockResolvedValue([])
    await renderBoard()
    expect(warnings.mock.calls.flat().join('\n')).not.toContain('Invalid prop: type check failed for prop "value"')
  })

  it('当前自有品牌缺失时上一窗口自有记录不得造成概览下跌', async () => {
    api.getSOV.mockResolvedValue([])
    api.getSOVTrend.mockResolvedValue({ previous: [{ brand: 'Acme', is_own: true, sov_percent: 80 }] })
    await renderBoard()
    expect(wrapper.findAll('.el-statistic')[0].text()).not.toContain('↓')
  })

  it('概览与明细环比使用同一趋势响应的两个窗口，当前零值不被最近500条统计覆盖', async () => {
    api.getSOV.mockResolvedValue([
      { brand: 'Acme', is_own: true, sov_percent: 75, mentions: 3 },
      { brand: 'Other', is_own: false, sov_percent: 25, mentions: 1 }
    ])
    api.getSOVTrend.mockResolvedValue({
      current: [
        { brand: 'Acme', is_own: true, sov_percent: 0 },
        { brand: 'Other', is_own: false, sov_percent: 100 }
      ],
      previous: [
        { brand: 'Acme', is_own: true, sov_percent: 50 },
        { brand: 'Other', is_own: false, sov_percent: 50 }
      ]
    })
    await renderBoard()
    const ownCard = wrapper.findAll('.el-statistic')[0]
    expect(ownCard.find('.el-statistic__number').text()).toBe('75.00')
    expect(ownCard.text()).toContain('↓50.00%')
    const rows = wrapper.findAll('.el-table__body tr')
    expect(rows.find(row => row.text().includes('Acme')).text()).toContain('↓ 50.00')
    expect(rows.find(row => row.text().includes('Other')).text()).toContain('↑ 50.00')
  })

  it.each([
    ['缺少当前窗口', undefined, [{ brand: 'Acme', is_own: true, sov_percent: 50 }]],
    ['缺少上一窗口', [{ brand: 'Acme', is_own: true, sov_percent: 25 }], undefined],
    ['当前品牌缺失', [], [{ brand: 'Acme', is_own: true, sov_percent: 50 }]],
    ['上一品牌缺失', [{ brand: 'Acme', is_own: true, sov_percent: 25 }], []],
    ['当前归属未知', [{ brand: 'Acme', sov_percent: 25 }], [{ brand: 'Acme', is_own: true, sov_percent: 50 }]],
    ['上一归属未知', [{ brand: 'Acme', is_own: true, sov_percent: 25 }], [{ brand: 'Acme', sov_percent: 50 }]],
    ['当前明确为竞品', [{ brand: 'Acme', is_own: false, sov_percent: 25 }], [{ brand: 'Acme', is_own: true, sov_percent: 50 }]],
    ['上一明确为竞品', [{ brand: 'Acme', is_own: true, sov_percent: 25 }], [{ brand: 'Acme', is_own: false, sov_percent: 50 }]],
    ['当前另一自有品牌', [{ brand: 'Changed', is_own: true, sov_percent: 25 }], [{ brand: 'Acme', is_own: true, sov_percent: 50 }]],
    ['上一另一自有品牌', [{ brand: 'Acme', is_own: true, sov_percent: 25 }], [{ brand: 'Changed', is_own: true, sov_percent: 50 }]],
    ['当前数值缺失', [{ brand: 'Acme', is_own: true }], [{ brand: 'Acme', is_own: true, sov_percent: 50 }]],
    ['上一数值缺失', [{ brand: 'Acme', is_own: true, sov_percent: 25 }], [{ brand: 'Acme', is_own: true }]],
    ['当前数值为空', [{ brand: 'Acme', is_own: true, sov_percent: null }], [{ brand: 'Acme', is_own: true, sov_percent: 50 }]],
    ['上一数值为空', [{ brand: 'Acme', is_own: true, sov_percent: 25 }], [{ brand: 'Acme', is_own: true, sov_percent: '' }]],
    ['当前数值非法', [{ brand: 'Acme', is_own: true, sov_percent: 'invalid' }], [{ brand: 'Acme', is_own: true, sov_percent: 50 }]]
  ])('%s时概览与明细均不制造涨跌', async (_scenario, current, previous) => {
    api.getSOVTrend.mockResolvedValue({ current, previous })
    await renderBoard()
    const ownCard = wrapper.findAll('.el-statistic')[0]
    const ownRow = wrapper.findAll('.el-table__body tr').find(row => row.text().includes('Acme'))
    expect(ownCard.text()).not.toMatch(/[↑↓]/)
    expect(ownRow.text()).not.toMatch(/[↑↓]/)
  })

  it('趋势窗口品牌大小写按归一名称比较并保留真实零差值', async () => {
    api.getSOVTrend.mockResolvedValue({
      current: [{ brand: ' acme ', is_own: true, sov_percent: '0' }],
      previous: [{ brand: 'ACME', is_own: true, sov_percent: 0 }]
    })
    await renderBoard()
    expect(wrapper.findAll('.el-statistic')[0].text()).toContain('↑0.00%')
    const ownRow = wrapper.findAll('.el-table__body tr').find(row => row.text().includes('Acme'))
    expect(ownRow.text()).toContain('↑ 0.00')
  })
})
