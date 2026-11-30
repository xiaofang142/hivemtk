import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import {
  mapSovRows,
  ownBrandFromRows,
  findPrevOwnEntry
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
    // 自有 SOV 必须等于后端返回值，不能因品牌名不是 hivemtk 而变成 0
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

  it('上一窗口基准优先 is_own，兼容老响应按当前自有品牌名匹配', () => {
    // is_own 优先：即使 Another 品牌名不匹配当前自有品牌，也以它为准
    const prev = [
      { brand: 'Another', is_own: true, sov_percent: 80 },
      { brand: 'Acme', is_own: false, sov_percent: 60 }
    ]
    expect(findPrevOwnEntry(prev, 'Acme')).toEqual(prev[0])

    // 老响应无 is_own：按当前自有品牌名精确匹配
    const legacy = [
      { brand: 'Acme', sov_percent: 60 },
      { brand: 'Other', sov_percent: 80 }
    ]
    expect(findPrevOwnEntry(legacy, 'Acme')).toEqual(legacy[0])
    // 自有品牌未识别时不做任何回退匹配
    expect(findPrevOwnEntry(legacy, '')).toBeUndefined()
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
  afterEach(() => wrapper?.unmount())

  async function renderBoard() {
    wrapper = mount(SovBoard, { global: { plugins: [ElementPlus] } })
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

    // 图表自有品牌色（#409eff）只给后端 is_own=true 的行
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
})
