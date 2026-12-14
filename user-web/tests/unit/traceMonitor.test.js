import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import { settle } from './settle-helper'
import zh from '../../src/i18n/locales/zh.json'

const api = vi.hoisted(() => ({ traceTree: vi.fn(), traces: vi.fn(), health: vi.fn(), anomalies: vi.fn() }))
vi.mock('@/api/monitor', () => ({ MonitorApi: api }))
vi.mock('@/api/channelCatalog.js', () => ({
  default: { catalog: vi.fn().mockResolvedValue({ channels: [], accounts: [] }) }
}))
vi.mock('@/api/channelAccount.js', () => ({
  default: { listChannels: vi.fn().mockResolvedValue([]) }
}))

import TraceMonitor from '@/views/system/TraceMonitor.vue'

describe('链路明细真实渲染', () => {
  let wrapper
  afterEach(() => { wrapper?.unmount(); vi.clearAllMocks() })

  it('查询后未测展示横线、实测零展示0ms、跳过不标为正常', async () => {
    api.traceTree.mockResolvedValue({ trace_id: 'same-session', turn_id: 'turn-one', account_id: 'account', channel: 'douyin', spans: [
      { id: 1, node: 'ingest', status: 'ok', duration_ms: 0, created_at: '2026-11-16T07:00:00Z' },
      { id: 2, node: 'ai_result', status: 'skipped', duration_ms: 0, duration_measured: true, timing_version: 1, started_at: '2026-11-16T07:00:01Z' }
    ] })
    const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh } })
    wrapper = mount(TraceMonitor, { global: { plugins: [createPinia(), ElementPlus, i18n] } })
    await wrapper.find('input[placeholder="turn_id"]').setValue('turn-one')
    await wrapper.find('input[placeholder="account_id"]').setValue('account')
    const query = wrapper.findAll('button').find(button => button.text() === '查询')
    expect(query).toBeTruthy()
    await query.trigger('click')
    await settle(wrapper)
    expect(api.traceTree).toHaveBeenCalledExactlyOnceWith({ turn_id: 'turn-one', account_id: 'account' })
    expect(wrapper.findAll('.span-dur').map(node => node.text())).toEqual(['—', '0 ms'])
    const cards = wrapper.findAll('.span-card')
    expect(cards[1].find('.el-tag').text()).toBe('跳过')
    expect(cards[1].find('.el-tag').classes()).toContain('el-tag--info')
    expect(cards[0].find('.span-time').text()).not.toContain('07:00')
    expect(wrapper.text()).toContain('turn-one')
  })

  it.each([
    { outcome: 'skipped', reason: 'sagex_notification' },
    JSON.stringify({ outcome: 'skipped', reason: 'sagex_notification' })
  ])('匹配跳过原因的旧异常字段显示跳过并保留原因 %j', async (output) => {
    api.traceTree.mockResolvedValue({ trace_id: 'policy-skip', spans: [
      { id: 7, node: 'ai_trigger_decision', status: 'skipped', abnormal: 'sagex_notification', error: '', output }
    ] })
    const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh } })
    wrapper = mount(TraceMonitor, { global: { plugins: [createPinia(), ElementPlus, i18n] } })
    await wrapper.find('input[placeholder="trace_id"]').setValue('policy-skip')
    await wrapper.find('.trace-query button').trigger('click')
    await settle(wrapper)
    const card = wrapper.find('.span-card')
    expect(card.find('.el-tag').text()).toBe('跳过')
    expect(card.find('.el-tag').classes()).toContain('el-tag--info')
    expect(card.classes()).not.toContain('abnormal')
    expect(card.find('.span-head').attributes('aria-expanded')).toBe('false')
    await card.find('.span-head').trigger('click')
    expect(card.find('.span-body').isVisible()).toBe(true)
    expect(card.find('.span-body').text()).toContain('sagex_notification')
    expect(card.findAll('.el-descriptions__label').map(label => label.text())).not.toContain('异常')
  })

  it.each([
    { status: 'skipped', abnormal: 'sagex_notification', error: 'storage failed', output: { outcome: 'skipped', reason: 'sagex_notification' } },
    { status: 'abnormal', abnormal: 'sagex_notification', output: { outcome: 'skipped', reason: 'sagex_notification' } },
    { status: 'ok', abnormal: 'legacy anomaly' },
    { status: 'skipped', abnormal: true, output: { outcome: 'skipped', reason: 'sagex_notification' } },
    { status: 'skipped', abnormal: 'unexpected state', output: { outcome: 'skipped', reason: 'sagex_notification' } },
    { status: 'skipped', abnormal: 'sagex_notification', output: '{}' }
  ])('跳过状态不掩盖独立错误或未证实的异常 %j', async (span) => {
    api.traceTree.mockResolvedValue({ trace_id: 'true-anomaly', spans: [
      { id: 9, node: 'ai_trigger_decision', ...span }
    ] })
    const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh } })
    wrapper = mount(TraceMonitor, { global: { plugins: [createPinia(), ElementPlus, i18n] } })
    await wrapper.find('input[placeholder="trace_id"]').setValue('true-anomaly')
    await wrapper.find('.trace-query button').trigger('click')
    await settle(wrapper)
    const card = wrapper.find('.span-card')
    expect(card.find('.el-tag').text()).toBe('异常')
    expect(card.find('.el-tag').classes()).toContain('el-tag--danger')
    expect(card.classes()).toContain('abnormal')
    expect(card.find('.span-head').attributes('aria-expanded')).toBe('true')
    expect(card.findAll('.el-descriptions__label').map(label => label.text())).toContain('异常')
  })

  it('没有独立异常标记的失败仍显示失败', async () => {
    api.traceTree.mockResolvedValue({ trace_id: 'failed-trace', spans: [
      { id: 11, node: 'delivered_ack', status: 'failed', abnormal: '', error: '' }
    ] })
    const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh } })
    wrapper = mount(TraceMonitor, { global: { plugins: [createPinia(), ElementPlus, i18n] } })
    await wrapper.find('input[placeholder="trace_id"]').setValue('failed-trace')
    await wrapper.find('.trace-query button').trigger('click')
    await settle(wrapper)
    const card = wrapper.find('.span-card')
    expect(card.find('.el-tag').text()).toBe('失败')
    expect(card.find('.el-tag').classes()).toContain('el-tag--warning')
  })
})

describe('异常页签与链路明细的异步查询', () => {
  let wrapper
  const emptyGroups = { sync_gap: null, stuck_reachable: [], stuck_unreachable: null, unreachable: [], node_abnormal: null }
  const oldTree = { trace_id: 'old', spans: [{ id: 1, node: 'ingest', error: '旧链路异常' }] }
  const newTree = { trace_id: 'new', spans: [{ id: 1, node: 'delivered_ack' }] }

  beforeEach(() => {
    const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh } })
    wrapper = mount(TraceMonitor, { global: { plugins: [createPinia(), ElementPlus, i18n] } })
  })
  afterEach(() => { wrapper.unmount(); vi.clearAllMocks() })

  async function openAnomalies() {
    await wrapper.get('#tab-anomalies').trigger('click')
    await settle(wrapper)
    return wrapper.get('#pane-anomalies')
  }

  async function queryTrace(traceId) {
    await wrapper.get('.trace-query input[placeholder="trace_id"]').setValue(traceId)
    await wrapper.get('.trace-query button').trigger('click')
    await settle(wrapper)
  }

  it('异常慢请求期间切回仍显示加载且只查一次，返回后保留分组和记录', async () => {
    const pending = Promise.withResolvers()
    api.anomalies.mockReturnValueOnce(pending.promise)
    expect(api.anomalies).not.toHaveBeenCalled()
    const pane = await openAnomalies()
    expect.soft(pane.text()).not.toContain('暂无异常')
    await wrapper.get('#tab-trace').trigger('click')
    await openAnomalies()
    expect(api.anomalies).toHaveBeenCalledExactlyOnceWith()
    expect(pane.get('[role="status"]').text()).toContain('加载')
    pending.resolve({ ...emptyGroups, sync_gap: [{ conversation_id: 'gap-session', message_count: 3 }] })
    await settle(wrapper)
    expect(pane.find('[role="status"]').exists()).toBe(false)
    expect(pane.findAll('.el-collapse-item')).toHaveLength(5)
    expect(pane.text()).toContain('gap-session')
    expect(pane.text()).not.toContain('暂无异常')
  })

  it('异常查询失败后可重试，只有成功返回全空分组才显示并缓存空态', async () => {
    const retry = Promise.withResolvers()
    api.anomalies.mockRejectedValueOnce(new Error('timeout')).mockReturnValueOnce(retry.promise)
    const pane = await openAnomalies()
    expect(pane.text()).not.toContain('暂无异常')
    expect(pane.get('.el-alert').text()).toContain('加载失败')
    await wrapper.get('#tab-trace').trigger('click')
    await openAnomalies()
    expect(api.anomalies).toHaveBeenCalledTimes(1)
    expect(pane.get('.el-alert button').text()).toBe('重试')
    await pane.get('.el-alert button').trigger('click')
    await settle(wrapper)
    expect(pane.find('.el-alert').exists()).toBe(false)
    expect(pane.text()).toContain('加载')
    expect(pane.text()).not.toContain('暂无异常')
    retry.resolve(emptyGroups)
    await settle(wrapper)
    expect(pane.text()).toContain('暂无异常')
    await wrapper.get('#tab-trace').trigger('click')
    await openAnomalies()
    expect(api.anomalies).toHaveBeenCalledTimes(2)
  })

  it('缺失异常分组响应时保留重试入口', async () => {
    api.anomalies.mockResolvedValueOnce(null)
    const pane = await openAnomalies()
    expect(pane.text()).not.toContain('暂无异常')
    expect(pane.text()).toContain('重试')
  })

  it('重新查询和失败时清除旧摘要与卡片，重试后同 ID 节点不沿用旧展开状态', async () => {
    const pending = Promise.withResolvers()
    api.traceTree.mockResolvedValueOnce(oldTree).mockReturnValueOnce(pending.promise).mockResolvedValueOnce(newTree)
    await queryTrace('old')
    expect(wrapper.get('.span-head').attributes('aria-expanded')).toBe('true')
    await queryTrace('new')
    expect.soft(wrapper.find('.trace-summary').exists()).toBe(false)
    pending.reject(new Error('查询超时'))
    await settle(wrapper)
    expect(wrapper.get('#pane-trace .el-alert').text()).toContain('查询超时')
    expect.soft(wrapper.find('.span-card').exists()).toBe(false)
    await queryTrace('new')
    expect(wrapper.get('.trace-summary').text()).toContain('Trace: new')
    expect(wrapper.get('.span-head').attributes('aria-expanded')).toBe('false')
  })

  it('重置立即恢复查询提示，迟到的链路结果不能回填', async () => {
    const pending = Promise.withResolvers()
    api.traceTree.mockReturnValueOnce(pending.promise)
    await queryTrace('old')
    await wrapper.get('.trace-query button + button').trigger('click')
    await settle(wrapper)
    expect.soft(wrapper.get('#pane-trace').text()).toContain('输入 Trace ID')
    pending.resolve(oldTree)
    await settle(wrapper)
    expect(wrapper.find('.span-card').exists()).toBe(false)
    expect(wrapper.get('#pane-trace').text()).toContain('输入 Trace ID')
  })

  it('从列表打开另一条链路后，旧查询失败不能关闭新查询加载态或覆盖新结果', async () => {
    const previous = Promise.withResolvers()
    const current = Promise.withResolvers()
    api.traceTree.mockReturnValueOnce(previous.promise).mockReturnValueOnce(current.promise)
    api.traces.mockResolvedValueOnce([{ trace_id: 'new' }])
    await queryTrace('old')
    await wrapper.get('#tab-traces').trigger('click')
    await settle(wrapper)
    await wrapper.get('#pane-traces .el-table__body button').trigger('click')
    expect(api.traceTree).toHaveBeenLastCalledWith({ trace_id: 'new' })
    previous.reject(new Error('旧查询超时'))
    await settle(wrapper)
    expect.soft(wrapper.find('#pane-trace .el-skeleton').exists()).toBe(true)
    current.resolve(newTree)
    await settle(wrapper)
    expect(wrapper.find('#pane-trace .el-alert').exists()).toBe(false)
    expect(wrapper.get('.trace-summary').text()).toContain('Trace: new')
  })
})

describe('业务健康概览消息速率', () => {
  let wrapper
  afterEach(() => { wrapper?.unmount(); vi.clearAllMocks() })

  async function openHealth(healthSnapshot, language = 'zh') {
    api.health.mockResolvedValue(healthSnapshot)
    const i18n = createI18n({ legacy: false, locale: language, messages: { zh, en: zh, de: zh } })
    wrapper = mount(TraceMonitor, { global: { plugins: [createPinia(), ElementPlus, i18n] } })
    expect(api.health).not.toHaveBeenCalled()
    await wrapper.get('#tab-health').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('#pane-health').isVisible()).toBe(true)
    expect(api.health).toHaveBeenCalledExactlyOnceWith()
    return i18n
  }

  it('两种每分钟速率最多显示两位小数，保留其他指标、单位、原始数据和页签缓存', async () => {
    const healthSnapshot = Object.freeze({
      inbound_rate_per_min: 385 / 60,
      outbound_rate_per_min: 13 / 60,
      pending_count: 7,
      oldest_pending_min: 13.125,
      delivered_count: 12345,
      failed_count: 2,
      sync_gap_count: 3,
      stuck_reachable: 1,
      stuck_unreachable: 4,
      abnormal_count: 6
    })
    await openHealth(healthSnapshot)

    expect(wrapper.get('#pane-health').findAll('.stat-card').map(card => ({
      label: card.get('.stat-label').text(),
      value: card.get('.stat-value').text(),
      unit: card.get('.stat-unit').text()
    }))).toEqual([
      { label: '入站速率', value: '6.42', unit: '条/分' },
      { label: '出站速率', value: '0.22', unit: '条/分' },
      { label: '待发送', value: '7', unit: '条' },
      { label: '最早待发滞留', value: '13.125', unit: '分' },
      { label: '已送达', value: '12345', unit: '条' },
      { label: '失败', value: '2', unit: '条' },
      { label: '数据缺口', value: '3', unit: '个' },
      { label: '卡住(可达)', value: '1', unit: '个' },
      { label: '卡住(不可达)', value: '4', unit: '个' },
      { label: '异常节点', value: '6', unit: '个' }
    ])
    expect(healthSnapshot.inbound_rate_per_min).toBe(385 / 60)
    expect(healthSnapshot.outbound_rate_per_min).toBe(13 / 60)

    await wrapper.get('#tab-trace').trigger('click')
    await settle(wrapper)
    await wrapper.get('#tab-health').trigger('click')
    await settle(wrapper)
    expect(api.health).toHaveBeenCalledExactlyOnceWith()
  })

  it.each([
    { inbound: 0, outbound: 120, expected: ['0', '120'] },
    { inbound: 1.5, outbound: 0.5, expected: ['1.5', '0.5'] }
  ])('有效零、整数和短小数不补多余小数位：%j', async ({ inbound, outbound, expected }) => {
    await openHealth({ inbound_rate_per_min: inbound, outbound_rate_per_min: outbound })
    expect(wrapper.get('#pane-health').findAll('.stat-value').slice(0, 2).map(card => card.text())).toEqual(expected)
    expect(wrapper.get('#pane-health').findAll('.stat-unit').slice(0, 2).map(card => card.text())).toEqual(['条/分', '条/分'])
  })

  it('当前语言决定小数和分组符号，切换语言后更新两种速率且不重新请求', async () => {
    const i18n = await openHealth({ inbound_rate_per_min: 1234567 / 60, outbound_rate_per_min: 24691 / 60 }, 'en')
    expect(wrapper.get('#pane-health').findAll('.stat-value').slice(0, 2).map(card => card.text())).toEqual(['20,576.12', '411.52'])

    i18n.global.locale.value = 'de'
    await settle(wrapper)
    expect(wrapper.get('#pane-health').findAll('.stat-value').slice(0, 2).map(card => card.text())).toEqual(['20.576,12', '411,52'])
    expect(api.health).toHaveBeenCalledExactlyOnceWith()
  })

  it.each([
    { name: '缺失', value: undefined },
    { name: '空值', value: null },
    { name: 'NaN', value: NaN },
    { name: '正无穷', value: Infinity },
    { name: '负无穷', value: -Infinity },
    { name: '负速率', value: -1 },
    { name: '数字字符串', value: '6.4' },
    { name: '空字符串', value: '' },
    { name: '布尔值', value: false }
  ])('$name 对两种速率都显示占位符', async ({ value }) => {
    await openHealth({ inbound_rate_per_min: value, outbound_rate_per_min: value })
    expect(wrapper.get('#pane-health').findAll('.stat-value').slice(0, 2).map(card => card.text())).toEqual(['—', '—'])
  })
})
