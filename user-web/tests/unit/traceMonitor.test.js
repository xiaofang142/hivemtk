import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import { settle } from './settle-helper'
import zh from '../../src/i18n/locales/zh.json'

const api = vi.hoisted(() => ({ traceTree: vi.fn() }))
vi.mock('@/api/monitor', () => ({ MonitorApi: api }))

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
