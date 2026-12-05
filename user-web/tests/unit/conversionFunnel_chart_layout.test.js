// @vitest-environment node
import { afterEach, describe, expect, it, vi } from 'vitest'
import * as echarts from 'echarts'

vi.mock('@/api/conversionFunnel', () => ({ default: {} }))
vi.mock('@/stores/channelCatalog', () => ({ useChannelCatalogStore: vi.fn() }))
vi.mock('@/utils/echarts', () => ({ safeInit: vi.fn() }))

import List from '@/views/conversionFunnel/List.vue'

const stageNames = ['访问', '线索', '意向', '会话', '商机']
let chart

afterEach(() => {
  chart?.dispose()
  chart = undefined
})

function renderStages(counts) {
  chart = echarts.init(null, undefined, { renderer: 'svg', ssr: true, width: 640, height: 320 })
  List.methods.renderFunnel.call({
    chartInst: chart,
    stageTable: counts.map((count, index) => ({ name: stageNames[index], count }))
  })
  return chart.getModel().getSeriesByIndex(0).getData()
}

describe('转化漏斗图实际布局', () => {
  it.each([
    ['递减数量', [100, 70, 40, 20, 10]],
    ['阶段数量增长', [10, 21, 584, 225, 21]],
    ['部分阶段为零', [10, 0, 584, 0, 21]]
  ])('%s 仍按业务阶段从上到下排列', (_, counts) => {
    const stages = renderStages(counts)
    const verticalPositions = counts.map((_, index) => stages.getItemLayout(index).label.y)
    expect(verticalPositions).toEqual([...verticalPositions].sort((first, second) => first - second))
    expect(new Set(verticalPositions).size).toBe(stageNames.length)
  })

  it('零值和小值阶段标签位于图形右侧并完整留在画布内', () => {
    const stages = renderStages([10, 0, 584, 0, 21])
    stageNames.forEach((name, index) => {
      const layout = stages.getItemLayout(index)
      const rightEdgeMidpoint = (layout.points[1][0] + layout.points[2][0]) / 2
      expect(layout.label.x, name).toBeGreaterThan(rightEdgeMidpoint)
      const label = stages.getItemGraphicEl(index).getTextContent()
      const bounds = label.getBoundingRect().clone()
      bounds.applyTransform(label.getComputedTransform())
      expect(bounds.x, name).toBeGreaterThanOrEqual(0)
      expect(bounds.x + bounds.width, name).toBeLessThanOrEqual(chart.getWidth())
      expect(bounds.y, name).toBeGreaterThanOrEqual(0)
      expect(bounds.y + bounds.height, name).toBeLessThanOrEqual(chart.getHeight())
    })
  })
})
