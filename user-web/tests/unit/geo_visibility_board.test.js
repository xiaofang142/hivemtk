import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElOption, ElSelect } from 'element-plus'
import { getEngineCompare, listProbeRuns } from '@/api/geoProbe'
import VisibilityBoard from '@/views/geo/VisibilityBoard.vue'
import { settle } from './settle-helper'

vi.mock('@/api/geoProbe', () => ({
  getEngineCompare: vi.fn(),
  listProbeRuns: vi.fn(),
  listProbeEngineMeta: vi.fn().mockResolvedValue([]),
  probeAllEngines: vi.fn()
}))

let wrapper

afterEach(() => {
  wrapper?.unmount()
  vi.clearAllMocks()
})

const mountBoard = async (engines, runs) => {
  getEngineCompare.mockResolvedValue({ engines, summary: { points: [] } })
  listProbeRuns.mockImplementation(async engine => ({ list: engine ? runs.filter(run => run.engine === engine) : runs }))
  wrapper = mount(VisibilityBoard, { global: { plugins: [ElementPlus] } })
  await settle(wrapper)
  return wrapper.getComponent(ElSelect)
}

const engineOptions = selector => selector.findAllComponents(ElOption).map(option => option.props('value'))

describe('可见率看板的探针运行记录', () => {
  it('没有日汇总时仍可按历史引擎筛选，直接切换引擎并清空回到全部记录', async () => {
    const selector = await mountBoard([], [
      { engine: 'alpha', query: '问题一' }, { engine: 'beta', query: '问题二' }, { engine: 'alpha', query: '问题三' }
    ])
    expect(engineOptions(selector)).toEqual(['alpha', 'beta'])
    expect(wrapper.text()).toContain('暂无引擎数据')
    await selector.findAllComponents(ElOption)[0].trigger('click')
    await settle(wrapper)
    expect(listProbeRuns).toHaveBeenLastCalledWith('alpha', 50)
    expect(wrapper.text()).not.toContain('问题二')
    expect(engineOptions(selector)).toEqual(['alpha', 'beta'])
    await selector.findAllComponents(ElOption)[1].trigger('click')
    await settle(wrapper)
    expect(listProbeRuns).toHaveBeenLastCalledWith('beta', 50)
    expect(wrapper.text()).toContain('问题二')
    expect(wrapper.text()).not.toContain('问题一')
    await selector.trigger('mouseenter')
    await selector.get('.el-select__clear').trigger('click')
    await settle(wrapper)
    expect(listProbeRuns).toHaveBeenLastCalledWith(undefined, 50)
    expect(listProbeRuns).toHaveBeenCalledTimes(4)
    expect(wrapper.text()).toContain('问题一')
    expect(wrapper.text()).toContain('问题二')
  })

  it('合并对比与记录中的引擎，去重并在重新加载全部记录后移除过期选项', async () => {
    const selector = await mountBoard([{ engine: 'alpha', visibility: 0.2 }, { engine: 'beta', visibility: 0.5 }], [
      { engine: 'beta' }, { engine: 'gamma' }, { engine: '' }
    ])
    expect(engineOptions(selector)).toEqual(['alpha', 'beta', 'gamma'])
    listProbeRuns.mockResolvedValueOnce([{ engine: 'delta' }])
    await wrapper.get('.el-card:last-child .el-card__header button').trigger('click')
    await settle(wrapper)
    expect(engineOptions(selector)).toEqual(['alpha', 'beta', 'delta'])
  })

  it('快速切换引擎时迟到的结果不会覆盖当前记录', async () => {
    const selector = await mountBoard([], [{ engine: 'alpha' }, { engine: 'beta', query: '当前问题' }])
    const firstQuery = Promise.withResolvers()
    listProbeRuns.mockReturnValueOnce(firstQuery.promise)
    await selector.findAllComponents(ElOption)[0].trigger('click')
    await settle(wrapper)
    await selector.findAllComponents(ElOption)[1].trigger('click')
    await settle(wrapper)
    firstQuery.resolve([{ engine: 'alpha', query: '之前的问题' }])
    await settle(wrapper)
    expect(listProbeRuns).toHaveBeenLastCalledWith('beta', 50)
    expect(wrapper.text()).toContain('当前问题')
    expect(wrapper.text()).not.toContain('之前的问题')
  })
})
