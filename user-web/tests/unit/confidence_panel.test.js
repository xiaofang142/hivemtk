import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElInput, ElPagination } from 'element-plus'
import i18n from '@/i18n'
import { http } from '@/utils/request'
import ConfidencePanel from '@/views/confidence/Panel.vue'
import { settle } from './settle-helper'

vi.mock('@/utils/request', () => ({ http: { get: vi.fn(), put: vi.fn() } }))

const signalsUrl = '/api/admin/tuning/confidence/signals'
const statsUrl = `${signalsUrl}/stats`
const calibrationsUrl = '/api/admin/tuning/confidence/calibrations'
const policiesUrl = '/api/admin/tuning/confidence/policies'
const activePolicy = {
  policy_id: 'policy-synthetic', intent_type: 'purchase', base_threshold: 0.7321,
  customer_level_weight: 0, timeslot_weight: 0.0423, agent_availability_weight: 0.1234,
  band_handoff_upper: 0.31, band_fallback_upper: 0.49, band_review_upper: 0.82,
  review_sla_seconds: 77, version: 4
}

let wrapper
let listSignals
let signalStats

beforeEach(() => {
  i18n.global.locale.value = 'zh'
  listSignals = vi.fn(({ session_id: sessionId }) => sessionId
    ? { list: [], total: 0 }
    : {
        total: 53643,
        list: [{
          id: 14, session_id: 'synthetic-session', intent_conf: 0.73, entity_comp: 0,
          ctx_relev: 0.52, rag_qual: 0.41, llm_entropy: 0.33, aggregated_conf: 0.814,
          dynamic_threshold: 0.752, decision_band: 'auto', created_at: '2026-11-30T10:20:30Z'
        }]
      })
  signalStats = { days: 1, bands: { auto: 17, handoff: 5, review: 3, llm_fallback: 2, other: 1 } }
  http.get.mockReset().mockImplementation(async (url, params) => {
    if (url === signalsUrl) return listSignals(params)
    if (url === statsUrl) return signalStats
    if (url === calibrationsUrl) return { total: 1, list: [{
      id: 71, signal_type: 'intent_conf', method: 'temperature_scaling', temperature: 1.23,
      ece_before: 0.1572, ece_after: 0.0421, sample_size: 815,
      fit_finished_at: '2025-01-02T03:04:05Z', created_at: '2026-02-03T04:05:06Z'
    }] }
    if (url === policiesUrl) return { list: [{ ...activePolicy, id: 99, tenant_id: 42, is_active: true }] }
    throw new Error(`未预期的请求 ${url}`)
  })
  http.put.mockReset().mockImplementation(async (_url, policy) => ({ ...policy, is_active: true }))
})

afterEach(() => wrapper?.unmount())

async function mountPanel() {
  wrapper = mount(ConfidencePanel, {
    attachTo: document.body,
    global: { plugins: [ElementPlus, i18n], stubs: { ElSelect: true } }
  })
  await settle(wrapper)
}

async function openLastPage() {
  await wrapper.get('#pane-signals .el-pager .number:last-child').trigger('click')
  await settle(wrapper)
  expect(listSignals).toHaveBeenLastCalledWith({ page: 2683, page_size: 20 })
  listSignals.mockClear()
}

async function openPolicies() {
  await wrapper.get('#tab-policies').trigger('click')
  await settle(wrapper)
}

describe('置信度运营面板', () => {
  it('展示完整分页总数、真实综合分、阈值、决策带和记录时间', async () => {
    await mountPanel()
    const signals = wrapper.get('#pane-signals')
    expect(signals.get('.card-header').text()).not.toContain('最近 100 条')
    expect(signals.get('.el-pagination__total').text()).toContain('53643')
    const row = signals.get('.el-table__row').text()
    expect(row).toContain('0.814')
    expect(row).toContain('0.752')
    expect(row).toContain('自动回复')
    expect(row).toContain('2026')
  })

  it('末页搜索只发一次首页请求，清空后恢复未筛选的首页', async () => {
    await mountPanel()
    await openLastPage()
    const search = wrapper.getComponent(ElInput)
    await search.get('input').setValue('audit255')
    await search.get('input').trigger('keyup.enter')
    await settle(wrapper)
    expect(listSignals.mock.calls).toEqual([[{ page: 1, page_size: 20, session_id: 'audit255' }]])
    expect(wrapper.find('#pane-signals .el-table__row').exists()).toBe(false)
    search.vm.$emit('update:modelValue', '')
    search.vm.$emit('change', '')
    search.vm.$emit('clear')
    await settle(wrapper)
    expect(listSignals).toHaveBeenCalledTimes(2)
    expect(listSignals).toHaveBeenLastCalledWith({ page: 1, page_size: 20 })
    expect(wrapper.get('#pane-signals .el-table__row').text()).toContain('synthetic-session')
  })

  it('末页调整每页条数时直接请求新规格的第一页', async () => {
    await mountPanel()
    await openLastPage()
    const pager = wrapper.getComponent(ElPagination)
    pager.vm.$emit('update:page-size', 100)
    pager.vm.$emit('size-change', 100)
    await settle(wrapper)
    expect(listSignals.mock.calls).toEqual([[{ page: 1, page_size: 100 }]])
    expect(pager.get('.el-pager .is-active').text()).toBe('1')
  })

  it('过期翻页结果不能覆盖后发的空搜索结果', async () => {
    await mountPanel()
    const previousPage = Promise.withResolvers()
    listSignals.mockReturnValueOnce(previousPage.promise)
    await wrapper.get('#pane-signals .btn-next').trigger('click')
    await settle(wrapper)
    await wrapper.get('#pane-signals input').setValue('audit255')
    await settle(wrapper)
    previousPage.resolve({ list: [{ id: 9, session_id: 'old-page' }], total: 53643 })
    await settle(wrapper)
    expect(wrapper.get('#pane-signals').text()).not.toContain('old-page')
    expect(wrapper.get('#pane-signals .el-pagination__total').text()).toContain('0')
  })

  it('按一天请求并合计全部决策带，展示四种分组计数，不虚构平均分', async () => {
    await mountPanel()
    expect(http.get).toHaveBeenCalledWith(statsUrl, { days: 1 })
    const stats = wrapper.get('.stats-row')
    expect(stats.text()).not.toContain('平均置信度')
    const counts = Object.fromEntries(stats.findAll('.stat-item').map(item => [
      item.get('.stat-label').text(), item.get('.stat-value').text()
    ]))
    expect(counts).toMatchObject({ '信号总数（24h）': '28', 转人工触发: '5', 高置信自动回复: '17', 审核队列: '3', 'LLM 兜底': '2' })
  })

  it('空的决策带映射表示零条', async () => {
    signalStats = { days: 1, bands: {} }
    await mountPanel()
    expect(wrapper.findAll('.stat-value').map(item => item.text())).toEqual(['0', '0', '0', '0', '0'])
  })

  it('统计请求失败时不把缺失数据当零条', async () => {
    signalStats = Promise.resolve().then(() => { throw new Error('统计失败') })
    await mountPanel()
    expect(wrapper.findAll('.stat-value').map(item => item.text())).toEqual(['-', '-', '-', '-', '-'])
  })

  it('校准列表展示信号类型、方法、前后误差、样本数与拟合完成时间', async () => {
    await mountPanel()
    await wrapper.get('#tab-calibrations').trigger('click')
    await settle(wrapper)
    expect(http.get).toHaveBeenCalledWith(calibrationsUrl, { page: 1, page_size: 50 })
    const calibration = wrapper.get('#pane-calibrations .el-table__row').text()
    expect(calibration).toContain('intent_conf')
    expect(calibration).toContain('temperature_scaling')
    expect(calibration).toContain('0.1572')
    expect(calibration).toContain('0.0421')
    expect(calibration).toContain('815')
    expect(calibration).toContain('2025')
  })

  it('按真实决策带区分转人工、审核和兜底，未知决策保留原值，缺值不显示为零', async () => {
    listSignals.mockResolvedValueOnce({ total: 4, list: [
      { id: 1, decision_band: 'handoff', aggregated_conf: 0 },
      { id: 2, decision_band: 'review' },
      { id: 3, decision_band: 'llm_fallback' },
      { id: 4, decision_band: 'other_band' }
    ] })
    await mountPanel()
    const rows = wrapper.findAll('#pane-signals .el-table__row')
    expect(rows[0].text()).toContain('转人工')
    expect(rows[0].text()).toContain('0.000')
    expect(rows[1].text()).toContain('审核队列')
    expect(rows[1].text()).not.toContain('0.000')
    expect(rows[2].text()).toContain('LLM 兜底')
    expect(rows[3].text()).toContain('other_band')
  })

  it('启用策略列表按策略 ID 和意图展示真实权重、分带和版本，不提供禁用操作', async () => {
    await mountPanel()
    await openPolicies()
    expect(http.get).toHaveBeenCalledWith(policiesUrl, undefined)
    const policies = wrapper.get('#pane-policies')
    expect(policies.text()).not.toMatch(/禁用|VIP 阈值|适用场景/)
    const row = policies.get('.el-table__row').text()
    expect(row).toContain('policy-synthetic')
    expect(row).toContain('purchase')
    expect(row).toContain('0.7321')
    expect(row).toContain('0.0423')
    expect(row).toContain('0.3100')
    expect(row).toContain('0.8200')
    expect(row).toContain('77')
  })

  it('编辑时仅提交请求 DTO，保留零权重和已有版本', async () => {
    await mountPanel()
    await openPolicies()
    await wrapper.get('#pane-policies .el-table__row button').trigger('click')
    await settle(wrapper)
    const dialog = wrapper.get('.el-dialog')
    expect(dialog.text()).toContain('同意图')
    expect(dialog.get('input[name="policy_id"]').element.disabled).toBe(true)
    await dialog.get('input[name="base_threshold"]').setValue('0.8123')
    await dialog.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(http.put.mock.calls).toEqual([[policiesUrl, { ...activePolicy, base_threshold: 0.8123 }]])
    expect(http.get.mock.calls.filter(([url]) => url === policiesUrl)).toHaveLength(2)
  })

  it('新建时必须明确策略标识和意图，按服务默认参数提交，不发送旧表单字段', async () => {
    await mountPanel()
    await openPolicies()
    await wrapper.get('#pane-policies .card-header .el-button--primary').trigger('click')
    await settle(wrapper)
    const dialog = wrapper.get('.el-dialog')
    expect(dialog.text()).not.toMatch(/VIP 阈值|适用场景|备注|远低转人工/)
    const submit = dialog.get('.el-dialog__footer .el-button--primary')
    expect(submit.element.disabled).toBe(true)
    await dialog.get('input[name="policy_id"]').setValue('audit255')
    await dialog.get('input[name="intent_type"]').setValue('price_inquiry')
    await dialog.get('input[name="base_threshold"]').setValue('0.68')
    await submit.trigger('click')
    await settle(wrapper)
    expect(http.put.mock.calls).toEqual([[policiesUrl, {
      policy_id: 'audit255', intent_type: 'price_inquiry', base_threshold: 0.68,
      customer_level_weight: 0.05, timeslot_weight: 0.05, agent_availability_weight: 0.1,
      band_handoff_upper: 0.4, band_fallback_upper: 0.6, band_review_upper: 0.75,
      review_sla_seconds: 30, version: 1
    }]])
  })

  it('新建时阻止会被替换为默认值的零权重，取消不写入', async () => {
    await mountPanel()
    await openPolicies()
    await wrapper.get('#pane-policies .card-header .el-button--primary').trigger('click')
    await settle(wrapper)
    const dialog = wrapper.get('.el-dialog')
    await dialog.get('input[name="policy_id"]').setValue('synthetic-zero')
    await dialog.get('input[name="intent_type"]').setValue('complaint')
    await dialog.get('input[name="base_threshold"]').setValue('0.85')
    await dialog.get('input[name="timeslot_weight"]').setValue('0')
    await settle(wrapper)
    expect(dialog.get('.el-dialog__footer .el-button--primary').element.disabled).toBe(true)
    expect(dialog.text()).toContain('默认值')
    await dialog.get('.el-dialog__footer button:first-child').trigger('click')
    await settle(wrapper)
    expect(http.put).not.toHaveBeenCalled()
  })

  it('保存失败保留修改并显示失败，不刷新或重复提交', async () => {
    http.put.mockRejectedValueOnce(new Error('synthetic network failure'))
    await mountPanel()
    await openPolicies()
    await wrapper.get('#pane-policies .el-table__row button').trigger('click')
    await settle(wrapper)
    const dialog = wrapper.get('.el-dialog')
    await dialog.get('input[name="base_threshold"]').setValue('0.9132')
    await dialog.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(dialog.text()).toContain('保存失败')
    expect(dialog.get('input[name="base_threshold"]').element.value).toBe('0.9132')
    expect(http.put).toHaveBeenCalledTimes(1)
    expect(http.get.mock.calls.filter(([url]) => url === policiesUrl)).toHaveLength(1)
  })
})
