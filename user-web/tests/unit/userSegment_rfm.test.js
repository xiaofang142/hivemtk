import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import { useUserStore } from '@/stores/user'
import i18n from '@/i18n'
import { getSegmentUsers } from '@/api/userSegment'
import SegmentList from '@/views/userSegment/List.vue'
import RfmMatrix from '@/views/userSegment/RfmMatrix.vue'
import { fmtTime } from '@/utils/time'
import { settle } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
const router = vi.hoisted(() => ({ push: vi.fn() }))
const chart = vi.hoisted(() => ({ setOption: vi.fn(), dispose: vi.fn(), on: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))
vi.mock('vue-router', () => ({ useRouter: () => router }))
vi.mock('@/utils/echarts', () => ({ safeInit: () => chart, safeDispose: instance => instance?.dispose() }))

const statsPath = '/api/user-segment/rfm/stats'
const listPath = '/api/user-segment/rfm/list'
const matrixPath = '/api/user-segments/rfm'
const layers = [
  { layer: 'champion', name: '冠军客户' },
  { layer: 'loyal', name: '忠诚客户' },
  { layer: 'potential', name: '潜在客户' },
  { layer: 'at_risk', name: '流失风险客户' },
  { layer: 'churn', name: '已流失客户' }
]
const customer = {
  id: 8181, customer_id: 'customer-42', segment: 'churn', r_score: 1, f_score: 3, m_score: 2,
  composite_score: 37, last_active_at: '2026-03-08T06:45:00Z'
}
const detailPage = { list: [customer], total: 2626, page: 1, page_size: 20 }
let responses
let wrapper
let originalLocale

beforeEach(() => {
  originalLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  responses = {
    '/api/user-segments': { list: [{ id: 17, name: '手动分群', rules_json: '{"kind":"saved"}', created_at: customer.last_active_at }], total: 1 },
    '/api/user-segment/rfm/rules': { list: [], total: 0 },
    '/api/user-segment/layers': layers,
    [statsPath]: { total_users: 2626, segment_count: { churn: 2626 } },
    [listPath]: detailPage,
    [matrixPath]: [{ recency: 1, frequency: 1, count: 2626 }],
    [`${matrixPath}/stats`]: { total: 2626, highValue: 0, active: 0, churnRisk: 2626 }
  }
  http.get.mockImplementation(async path => {
    const response = responses[path]
    if (response instanceof Error) throw response
    return response
  })
})

afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = originalLocale
  vi.resetAllMocks()
})

async function render(page) {
  const pinia = createPinia()
  useUserStore(pinia).setUserInfo({ id: 'alice', tenant_id: 1, role: 'admin' })
  wrapper = mount(page, { global: { plugins: [pinia, ElementPlus, i18n], mocks: { $router: router } } })
  await settle(wrapper)
}

const stats = () => wrapper.findAll('.stat-value').map(value => value.text())
const refresh = async () => {
  await wrapper.get('.rfm-refresh').trigger('click')
  await settle(wrapper)
}
const openLayer = async segment => {
  await wrapper.get(`[data-segment="${segment}"]`).trigger('click')
  await settle(wrapper)
}

describe('用户分层', () => {
  it('使用 Go 接口识别的 segment 参数传递分层和分页条件', async () => {
    await getSegmentUsers('loyal', { page: 2, page_size: 20 })
    expect(http.get).toHaveBeenCalledWith(listPath, { segment: 'loyal', page: 2, page_size: 20 })
  })

  it.each([undefined, { high_value: 2626 }, { churn: 1 }])('无法核对分布 %j 时保留总人数，各档人数不冒充零值', async segment_count => {
    responses[statsPath] = { total_users: 2626, segment_count }
    await render(SegmentList)
    expect(stats()).toEqual(['2626', '-', '-', '-'])
    expect(wrapper.text()).toContain('获取统计数据失败')
    expect(wrapper.find('[data-segment]').exists()).toBe(false)
  })

  it('稀疏分布只补齐五档内的零值，自建记录只显示已保存的规则', async () => {
    await render(SegmentList)
    expect(stats()).toEqual(['2626', '0', '0', '2626'])
    expect(wrapper.text()).not.toContain('重要价值客户')
    expect(wrapper.findAll('[data-segment]')).toHaveLength(5)
    expect(wrapper.get('[data-segment="churn"]').text()).toBe('已流失客户 (2626)')
    expect(wrapper.get('[data-segment="champion"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('.segments-card').text()).toContain('手动分群')
    expect(wrapper.get('.segments-card').text()).toContain('saved')
    expect(wrapper.get('.segments-card').text()).toContain(fmtTime(customer.last_active_at))
    expect(wrapper.get('.segments-card .el-table__row').text()).not.toMatch(/查看用户|编辑|删除/)
    expect(wrapper.find('.segments-card .el-table__row button').exists()).toBe(false)
    expect(http.get).not.toHaveBeenCalledWith(matrixPath)
  })

  it('兼容 layer_count，汇总遵循矩阵服务的口径，自建列表失败不影响分层', async () => {
    responses[statsPath] = { total_users: 30, layer_count: { champion: 2, loyal: 3, potential: 5, at_risk: 7, churn: 13 } }
    responses['/api/user-segments'] = new Error('unavailable')
    await render(SegmentList)
    expect(stats()).toEqual(['30', '5', '10', '20'])
    expect(wrapper.get('.segments-card').text()).toContain('加载失败')
    await openLayer('at_risk')
    expect(http.get).toHaveBeenCalledWith(listPath, { segment: 'at_risk', page: 1, page_size: 20 })
    expect(wrapper.text()).not.toContain(customer.customer_id)
    expect(wrapper.text()).toContain('加载用户列表失败')
  })

  it('分页继续筛选同一档，展示真实评分和活动时间，客户详情使用 customer_id', async () => {
    await render(SegmentList)
    await openLayer('churn')
    expect(http.get).toHaveBeenCalledWith(listPath, { segment: 'churn', page: 1, page_size: 20 })
    const row = wrapper.get('.rfm-users .el-table__body tbody tr')
    expect(row.findAll('td').map(cell => cell.text())).toEqual(expect.arrayContaining([
      'customer-42', '1', '3', '2', '37', fmtTime(customer.last_active_at)
    ]))
    await row.get('button').trigger('click')
    expect(router.push).toHaveBeenCalledWith({ path: '/customer360/list', query: { id: 'customer-42' } })
    responses[listPath] = new Error('page unavailable')
    await wrapper.get('.el-pagination .btn-next').trigger('click')
    await settle(wrapper)
    expect(http.get).toHaveBeenLastCalledWith(listPath, { segment: 'churn', page: 2, page_size: 20 })
    expect(wrapper.text()).not.toContain('customer-42')
    expect(wrapper.text()).toContain('加载用户列表失败')
  })

  it('较早的响应不能覆盖后来打开的分层', async () => {
    responses[statsPath] = { total_users: 2, segment_count: { champion: 1, churn: 1 } }
    await render(SegmentList)
    const pending = Promise.withResolvers()
    responses[listPath] = pending.promise
    await openLayer('churn')
    await wrapper.get('.el-dialog__headerbtn').trigger('click')
    await settle(wrapper)
    responses[listPath] = { ...detailPage, total: 1, list: [{ ...customer, customer_id: 'winner', segment: 'champion' }] }
    await openLayer('champion')
    pending.resolve(detailPage)
    await settle(wrapper)
    expect(wrapper.text()).toContain('winner')
    expect(wrapper.text()).not.toContain('customer-42')
  })

  it('服务端返回错误页码时不把上一页客户展示在当前页', async () => {
    await render(SegmentList)
    await openLayer('churn')
    await wrapper.get('.el-pagination .btn-next').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('customer-42')
    expect(wrapper.text()).toContain('加载用户列表失败')
    expect(wrapper.find('.el-pagination').exists()).toBe(false)
  })

  it('刷新失败清除旧统计与明细，迟到的成功响应不能恢复过期内容', async () => {
    await render(SegmentList)
    await openLayer('churn')
    const pending = Promise.withResolvers()
    responses[statsPath] = pending.promise
    await refresh()
    responses[statsPath] = new Error('unavailable')
    await refresh()
    pending.resolve({ total_users: 8, segment_count: { loyal: 8 } })
    await settle(wrapper)
    expect(wrapper.text()).toContain('获取统计数据失败')
    expect(wrapper.text()).not.toMatch(/2626|customer-42/)
    expect(wrapper.find('[data-segment]').exists()).toBe(false)
    expect(stats()).not.toContain('0')
    expect(stats()).not.toContain('8')
    expect(wrapper.text()).toContain('手动分群')
  })
})

describe('RFM 矩阵', () => {
  it('按矩阵端点的数据绘制 R1/F1，并以对应分层读取客户', async () => {
    await render(RfmMatrix)
    expect(stats()).toEqual(['2626', '0', '0', '2626'])
    expect(http.get).not.toHaveBeenCalledWith(statsPath)
    const option = chart.setOption.mock.lastCall[0]
    expect(option.series[0].data).toEqual([[4, 0, 2626]])
    expect(option.visualMap.max).toBeGreaterThanOrEqual(2626)
    expect(wrapper.get('.segments-table').text()).toContain('已流失客户')
    expect(wrapper.get('.segments-table').text()).not.toMatch(/GMV|M|触达/)
    expect(wrapper.get('.save-snapshot').attributes('disabled')).toBeDefined()
    await openLayer('churn')
    expect(http.get).toHaveBeenCalledWith(listPath, { segment: 'churn', page: 1, page_size: 20 })
    expect(wrapper.get('.rfm-matrix').text()).toContain('customer-42')
  })

  it('只为服务端五个明确位置提供详情，未知位置保留人数且不拼造分层', async () => {
    responses[matrixPath] = [
      { recency: 5, frequency: 5, count: 1 }, { recency: 4, frequency: 4, count: 2 },
      { recency: 3, frequency: 2, count: 3 }, { recency: 2, frequency: 3, count: 4 },
      { recency: 1, frequency: 1, count: 5 }, { recency: 3, frequency: 3, count: 6 }
    ]
    responses[`${matrixPath}/stats`] = { total: 21, highValue: 3, active: 6, churnRisk: 9 }
    await render(RfmMatrix)
    expect(chart.setOption.mock.lastCall[0].series[0].data[0]).toEqual([0, 4, 1])
    expect(wrapper.findAll('[data-segment]').map(button => button.attributes('data-segment'))).toEqual([
      'champion', 'loyal', 'potential', 'at_risk', 'churn'
    ])
    const unknown = wrapper.get('.segments-table tbody tr:last-child')
    expect(unknown.text()).toContain('6')
    expect(unknown.find('button').exists()).toBe(false)
    await wrapper.get('.save-snapshot').trigger('click')
    expect(http.post).toHaveBeenCalledWith('/api/user-segments', expect.objectContaining({
      rules: expect.objectContaining({ type: 'rfm_snapshot', matrix: responses[matrixPath].slice(0, 2) })
    }))
  })

  it('刷新失败停止展示旧图和明细，统计成功部分仍可用，卸载时释放图表', async () => {
    await render(RfmMatrix)
    responses[matrixPath] = new Error('matrix unavailable')
    responses[`${matrixPath}/stats`] = { total: 61, highValue: 8, active: 17, churnRisk: 44 }
    await refresh()
    expect(stats()).toEqual(['61', '8', '17', '44'])
    expect(wrapper.text()).toContain('加载失败')
    expect(wrapper.text()).not.toContain('2626')
    expect(wrapper.find('[data-segment]').exists()).toBe(false)
    expect(chart.dispose).toHaveBeenCalledTimes(1)
    responses[matrixPath] = [{ recency: 2, frequency: 3, count: 44 }]
    await refresh()
    wrapper.unmount()
    expect(chart.dispose).toHaveBeenCalledTimes(2)
  })

  it('热图点击沿用当前矩阵行的分层，不用坐标充当客户筛选值', async () => {
    await render(RfmMatrix)
    const click = chart.on.mock.calls.find(([event]) => event === 'click')?.[1]
    expect(click).toBeTypeOf('function')
    click({ dataIndex: 0 })
    await settle(wrapper)
    expect(http.get).toHaveBeenLastCalledWith(listPath, { segment: 'churn', page: 1, page_size: 20 })
    expect(wrapper.text()).toContain('customer-42')
  })
})
