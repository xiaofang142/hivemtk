import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import { fmtTime } from '@/utils/time'
import Dashboard from '@/views/customerJourney/Dashboard.vue'
import { settle } from './settle-helper'

const { getJourneyOverview, listJourneyStages, listByStage } = vi.hoisted(() => ({
  getJourneyOverview: vi.fn(), listJourneyStages: vi.fn(), listByStage: vi.fn()
}))
vi.mock('@/api/customerJourney.js', () => ({ getJourneyOverview, listJourneyStages, listByStage }))

const overview = {
  generated_at: '2026-10-13T09:01:03+08:00', total_customers: 43, total_events: 17,
  stages: [
    { stage: 'stranger', label: '陌生客户', count: 42, rate: 97.67, avg_stay_hours: 0 },
    { stage: 'won', label: '已成交', count: 1, rate: 2.33, avg_stay_hours: 2 }
  ]
}
let wrapper

beforeEach(() => {
  i18n.global.locale.value = 'zh'
  getJourneyOverview.mockReset().mockResolvedValue(overview)
  listJourneyStages.mockReset().mockResolvedValue([{ stage: 'won', label: '已成交', description: '已收到付款' }])
  listByStage.mockReset().mockImplementation(async stage => ({ stage, count: 0, customer_ids: [] }))
})

afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
  vi.useRealTimers()
})

async function openDashboard() {
  wrapper = mount(Dashboard, {
    attachTo: document.body,
    global: {
      plugins: [ElementPlus, i18n],
      stubs: { EntityLabel: { props: ['value'], template: '<span>{{ value }}</span>' } }
    }
  })
  await settle(wrapper)
}

async function refreshDashboard() {
  await wrapper.get('.header-actions button').trigger('click')
  await settle(wrapper)
}

it('按总览显示实际阶段数、生成时间和保留的迁移记录总量', async () => {
  await openDashboard()
  expect(wrapper.get('.subtitle').text()).toContain('2 个阶段')
  expect(wrapper.get('.header-actions').text()).toContain(fmtTime(overview.generated_at))
  expect(wrapper.text()).toContain('阶段迁移记录 17 条')
  expect(wrapper.text()).not.toContain('最近 20 条')
})

it('首次总览失败时仍显示阶段配置，重试成功后才展示零客户', async () => {
  getJourneyOverview.mockRejectedValueOnce(new Error('timeout')).mockResolvedValueOnce({
    ...overview, total_customers: 0, total_events: 0,
    stages: overview.stages.map(stage => ({ ...stage, count: 0, rate: 0, avg_stay_hours: 0 }))
  })
  await openDashboard()
  expect(wrapper.text()).toContain('总览读取失败')
  expect(wrapper.text()).toContain('已收到付款')
  expect(wrapper.find('.stat-value').exists()).toBe(false)
  await refreshDashboard()
  expect(wrapper.get('.stat-value').text()).toBe('0')
  expect(wrapper.text()).toContain('总览中暂无客户')
  expect(wrapper.text()).not.toContain('读取失败')
})

it('配置接口失败不影响总览，重新读取后消除失败提示', async () => {
  listJourneyStages.mockRejectedValueOnce(new Error('timeout'))
  await openDashboard()
  expect(wrapper.get('.stat-value').text()).toBe('43')
  expect(wrapper.text()).toContain('阶段配置读取失败')
  await refreshDashboard()
  expect(wrapper.text()).toContain('已收到付款')
  expect(wrapper.text()).not.toContain('读取失败')
})

it('刷新收到无效总览时提示数据陈旧并保留上次生成时间和读数', async () => {
  await openDashboard()
  getJourneyOverview.mockResolvedValueOnce({ stages: [{}], total_customers: 0 })
  await refreshDashboard()
  expect(wrapper.text()).toContain('显示上次成功读取的总览')
  expect(wrapper.get('.header-actions').text()).toContain(fmtTime(overview.generated_at))
  expect(wrapper.get('.stat-value').text()).toBe('43')
})

it('区分陌生阶段总览、可见明细和请求中的状态', async () => {
  const pending = Promise.withResolvers()
  listByStage.mockReturnValueOnce(pending.promise)
  await openDashboard()
  await wrapper.get('.funnel-stage').trigger('click')
  await settle(wrapper)
  expect(wrapper.get('.el-dialog').text()).not.toContain('暂无')
  pending.resolve({ stage: 'stranger', customer_ids: [], count: 0 })
  await settle(wrapper)
  const dialog = wrapper.get('.el-dialog').text()
  expect(dialog).toContain('尚未建立旅程记录')
  expect(dialog).toContain('暂无可见的客户明细')
})

it('明细返回错误阶段时不展示其他客户，可原地重试', async () => {
  listByStage.mockResolvedValueOnce({ stage: 'won', count: 1, customer_ids: ['wrong-stage'] })
    .mockResolvedValueOnce({ stage: 'stranger', count: 1, customer_ids: ['visible-customer'] })
  await openDashboard()
  await wrapper.get('.funnel-stage').trigger('keydown.enter')
  await settle(wrapper)
  expect(wrapper.get('.el-dialog').text()).toContain('客户明细读取失败')
  expect(wrapper.text()).not.toContain('wrong-stage')
  await wrapper.get('.el-dialog__body button').trigger('click')
  await settle(wrapper)
  expect(listByStage).toHaveBeenLastCalledWith('stranger')
  expect(wrapper.get('.el-dialog').text()).toContain('visible-customer')
})

it('关闭再打开其他阶段后隔离迟到的客户明细', async () => {
  const previous = Promise.withResolvers()
  listByStage.mockReturnValueOnce(previous.promise)
    .mockResolvedValueOnce({ stage: 'won', count: 1, customer_ids: ['new-customer'] })
  await openDashboard()
  await wrapper.get('.funnel-stage').trigger('click')
  await settle(wrapper)
  await wrapper.get('.el-dialog__headerbtn').trigger('click')
  await settle(wrapper)
  await wrapper.get('.funnel-stage:nth-child(2)').trigger('click')
  await settle(wrapper)
  previous.resolve({ stage: 'stranger', count: 1, customer_ids: ['previous-customer'] })
  await settle(wrapper)
  expect(wrapper.get('.el-dialog').text()).toContain('new-customer')
  expect(wrapper.text()).not.toContain('previous-customer')
})

it('自动刷新遇到未完成请求时不重叠，卸载后停止', async () => {
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
  const pending = Promise.withResolvers()
  getJourneyOverview.mockReturnValueOnce(pending.promise)
  await openDashboard()
  await wrapper.get('.el-switch').trigger('click')
  await vi.advanceTimersByTimeAsync(30000)
  expect(getJourneyOverview).toHaveBeenCalledTimes(1)
  pending.resolve(overview)
  await settle(wrapper)
  await vi.advanceTimersByTimeAsync(30000)
  expect(getJourneyOverview).toHaveBeenCalledTimes(2)
  wrapper.unmount()
  wrapper = null
  await vi.advanceTimersByTimeAsync(30000)
  expect(getJourneyOverview).toHaveBeenCalledTimes(2)
})
