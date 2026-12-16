import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessageBox } from 'element-plus'
import RagEvaluation from '@/views/knowledge/RagEvaluation.vue'
import { settle } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
const chart = vi.hoisted(() => ({ setOption: vi.fn() }))

vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/utils/echarts', () => ({ safeInit: () => chart }))

const zeroRun = { id: 10, status: 'completed', total: 2, hit: 0, eval_set_size: 2, recall5: 0, mrr: 0, ndcg5: 0 }
let wrapper

async function mountRuns(latest, runs = [latest]) {
  http.get.mockImplementation(async (url) => {
    if (url === '/api/rag/eval/latest') return latest
    if (url === '/api/rag/eval/runs') return runs
    if (url === '/api/rag/eval/diff?baseline=10') {
      return { baseline_id: 10, latest_id: 11, recall5Delta: 0.5, mrrDelta: 0.25, ndcg5Delta: 0.75 }
    }
    throw new Error(`Unexpected request: ${url}`)
  })
  wrapper = mount(RagEvaluation, { global: { plugins: [ElementPlus] } })
  await settle(wrapper)
  return wrapper
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.spyOn(ElMessageBox, 'alert').mockResolvedValue('confirm')
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = undefined
  vi.restoreAllMocks()
})

describe('RAG 评测只展示有依据的质量指标', () => {
  it.each([
    ['失败', { ...zeroRun, status: 'failed', total: 0 }],
    ['运行中', { ...zeroRun, status: 'running', total: -1 }],
    ['没有有效题目', { ...zeroRun, total: 0 }],
    ['缺少指标', { ...zeroRun, mrr: undefined }],
    ['指标越界', { ...zeroRun, recall5: 1.5 }]
  ])('%s时不显示零分或允许对比', async (_, run) => {
    await mountRuns(run)
    expect(wrapper.findAll('.stat-value').slice(0, 3).map(value => value.text())).toEqual(['—', '—', '—'])
    const row = wrapper.get('.el-table__body tbody tr')
    expect(row.findAll('td').slice(3, 6).map(cell => cell.text())).toEqual(['—', '—', '—'])
    expect(row.get('button').element.disabled).toBe(true)
    expect(chart.setOption.mock.calls.at(-1)[0].series.map(series => series.data)).toEqual([[null], [null], [null]])
    expect(http.get.mock.calls.some(([url]) => url.includes('/diff'))).toBe(false)
  })

  it('没有历史记录时展示未测量状态', async () => {
    await mountRuns(null, [])
    expect(wrapper.findAll('.stat-value').slice(0, 3).map(value => value.text())).toEqual(['—', '—', '—'])
  })

  it('成功评测的真实零分仍显示为 0.000，但最新记录不能与自身对比', async () => {
    await mountRuns(zeroRun)
    expect(wrapper.findAll('.stat-value').slice(0, 3).map(value => value.text())).toEqual(['0.000', '0.000', '0.000'])
    const row = wrapper.get('.el-table__body tbody tr')
    expect(row.findAll('td').slice(3, 6).map(cell => cell.text())).toEqual(['0.000', '0.000', '0.000'])
    expect(row.get('button').element.disabled).toBe(true)
    expect(chart.setOption.mock.calls.at(-1)[0].series.map(series => series.data)).toEqual([[0], [0], [0]])
  })

  it('趋势保留成功记录和时间顺序，失败记录留空并禁止比较', async () => {
    const latest = { ...zeroRun, id: 11, recall5: 0.5, mrr: 0.25, ndcg5: 0.75 }
    const failed = { ...zeroRun, id: 12, status: 'failed', total: 0 }
    await mountRuns(latest, [latest, failed, zeroRun])
    const option = chart.setOption.mock.calls.at(-1)[0]
    expect(option.xAxis.data).toEqual([10, 12, 11])
    expect(option.series.map(series => series.data)).toEqual([[0, null, 0.5], [0, null, 0.25], [0, null, 0.75]])
    expect(wrapper.findAll('.el-table__body tbody tr').map(row => row.get('button').element.disabled)).toEqual([true, true, false])
  })

  it('有效基线与当前结果仍请求并展示真实差值', async () => {
    const latest = { ...zeroRun, id: 11, recall5: 0.5, mrr: 0.25, ndcg5: 0.75 }
    await mountRuns(latest, [zeroRun])
    await wrapper.get('.el-table__body tbody tr button').trigger('click')
    await settle(wrapper)
    expect(http.get).toHaveBeenCalledWith('/api/rag/eval/diff?baseline=10')
    expect(ElMessageBox.alert).toHaveBeenCalledWith(expect.stringContaining('Recall@5 +50.0% MRR +25.0% NDCG@5 +75.0%'), '与最新评测对比', expect.any(Object))
  })
})
