import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import { settle } from './settle-helper'
import zh from '../../src/i18n/locales/zh.json'

const api = vi.hoisted(() => ({ traceTree: vi.fn(), health: vi.fn() }))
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
