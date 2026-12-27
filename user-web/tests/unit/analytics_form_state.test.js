import { createRequire } from 'node:module'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import { settle, settleBody } from './settle-helper'
import i18n from '@/i18n'
import Churn from '@/views/churnPrediction/List.vue'
import Reports from '@/views/customReport/List.vue'

const { ElForm, ElFormItem } = createRequire(import.meta.url)('element-plus')
const api = vi.hoisted(() => ({
  getChurnPredictions: vi.fn(), getChurnWarnings: vi.fn(), getChurnModelConfig: vi.fn(),
  getChurnPrediction: vi.fn(), saveChurnModelConfig: vi.fn(), getCustomReports: vi.fn(),
  createCustomReport: vi.fn(), updateCustomReport: vi.fn(), queryReportData: vi.fn()
}))
vi.mock('@/api/churnPrediction.js', () => api)
vi.mock('@/api/customReport.js', () => api)
let wrapper
let previousLocale

beforeEach(() => {
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
})
afterEach(() => {
  wrapper?.unmount()
  wrapper = undefined
  i18n.global.locale.value = previousLocale
  ElMessage.closeAll()
  document.body.replaceChildren()
  vi.resetAllMocks()
})

async function mountPage(component) {
  const stubs = component === Reports ? { ElForm, ElFormItem } : {}
  wrapper = mount(component, { attachTo: document.body, global: { plugins: [i18n, ElementPlus], stubs } })
  await settle(wrapper)
}

describe('流失预警配置与详情', () => {
  const prediction = { user_id: 'u1', churn_score: 90, churn_risk: 'high', risk_factors: '["低频","超期"]' }
  beforeEach(() => {
    api.getChurnPredictions.mockResolvedValue({ list: [prediction], total: 1 })
    api.getChurnWarnings.mockResolvedValue({ list: [] })
    api.getChurnModelConfig.mockResolvedValue({
      id: 3, inactive_days_weight: 0.3, purchase_freq_weight: 0.3, order_value_weight: 0.2, engagement_weight: 0.2,
      inactive_threshold: 30, purchase_threshold: 60, high_risk_score: 70, critical_risk_score: 85
    })
    api.getChurnPrediction.mockResolvedValue({ ...prediction })
  })

  it('列表和详情把真实 JSON 数组格式的风险项展示为文本', async () => {
    await mountPage(Churn)
    expect(wrapper.get('#pane-predictions tbody').text()).toContain('低频、超期')
    await wrapper.get('#pane-predictions tbody button').trigger('click')
    await settleBody()
    expect(wrapper.get('.el-dialog .el-alert__title').text()).toBe('低频、超期')
  })

  it('天数必须是整数，分数必须大于零，极高风险阈值低于高风险时禁止保存', async () => {
    await mountPage(Churn)
    await wrapper.get('#tab-config').trigger('click')
    await settle(wrapper)
    const fields = wrapper.get('#pane-config').findAllComponents({ name: 'ElInputNumber' })
    expect(fields).toHaveLength(8)
    expect(fields[4].props('precision')).toBe(0)
    expect(fields[5].props('precision')).toBe(0)
    expect(fields[6].props('min')).toBeGreaterThan(0)
    expect(fields[7].props('min')).toBeGreaterThan(0)
    fields[7].vm.$emit('update:modelValue', 60)
    await settle(wrapper)
    expect(wrapper.get('#pane-config button.el-button').attributes('disabled')).toBeDefined()
    fields[7].vm.$emit('update:modelValue', 80)
    await settle(wrapper)
    expect(wrapper.get('#pane-config button.el-button').attributes('disabled')).toBeUndefined()
    await wrapper.get('#tab-warnings').trigger('click')
    await wrapper.get('#tab-config').trigger('click')
    await settle(wrapper)
    expect(fields[7].props('modelValue')).toBe(85)
    expect(api.saveChurnModelConfig).not.toHaveBeenCalled()
  })

  it('配置加载失败不能把默认值作为有效配置提交', async () => {
    api.getChurnModelConfig.mockRejectedValueOnce(new Error('不可用'))
    await mountPage(Churn)
    expect(wrapper.get('#pane-config button.el-button').attributes('disabled')).toBeDefined()
  })

  it('仅返回部分配置时不能把缺失值当作已加载', async () => {
    api.getChurnModelConfig.mockResolvedValueOnce({ id: 3, high_risk_score: 65 })
    await mountPage(Churn)
    expect(wrapper.get('#pane-config button.el-button').attributes('disabled')).toBeDefined()
  })

  it('四个权重不能同时归零，天数和阈值可取界内端点且能恢复', async () => {
    await mountPage(Churn)
    await wrapper.get('#tab-config').trigger('click')
    const fields = wrapper.get('#pane-config').findAllComponents({ name: 'ElInputNumber' })
    const save = wrapper.get('#pane-config button.el-button')
    fields[0].vm.$emit('update:modelValue', 0)
    fields[1].vm.$emit('update:modelValue', 0)
    fields[2].vm.$emit('update:modelValue', 0)
    fields[3].vm.$emit('update:modelValue', 0)
    await settle(wrapper)
    expect(save.attributes('disabled')).toBeDefined()
    fields[3].vm.$emit('update:modelValue', 1)
    fields[4].vm.$emit('update:modelValue', 1)
    fields[5].vm.$emit('update:modelValue', 365)
    fields[6].vm.$emit('update:modelValue', 0.01)
    fields[7].vm.$emit('update:modelValue', 100)
    await settle(wrapper)
    expect(save.attributes('disabled')).toBeUndefined()
    fields[5].vm.$emit('update:modelValue', null)
    await settle(wrapper)
    expect(save.attributes('disabled')).toBeDefined()
    await wrapper.get('#tab-predictions').trigger('click')
    await wrapper.get('#tab-config').trigger('click')
    await settle(wrapper)
    expect(fields.map(field => field.props('modelValue'))).toEqual([0.3, 0.3, 0.2, 0.2, 30, 60, 70, 85])
  })

  it('能加载预测接口第二批并从完整结果查找用户，已加载的数量可见', async () => {
    api.getChurnPredictions.mockResolvedValueOnce({ list: [prediction], total: 2 })
      .mockResolvedValueOnce({ list: [{ ...prediction, user_id: 'u2' }], total: 2 })
    await mountPage(Churn)
    expect(wrapper.get('#pane-predictions .load-more').text()).toContain('1 / 2')
    await wrapper.get('#pane-predictions .load-more').trigger('click')
    await settle(wrapper)
    expect(api.getChurnPredictions).toHaveBeenLastCalledWith({ page: 2, page_size: 100 })
    await wrapper.get('input[placeholder="搜索用户ID"]').setValue(' u2 ')
    await settle(wrapper)
    expect(wrapper.get('#pane-predictions tbody').text()).toContain('u2')
    expect(wrapper.get('#pane-predictions tbody').text()).not.toContain('u1')
  })
})

describe('自定义报表编辑', () => {
  beforeEach(() => { api.getCustomReports.mockResolvedValue({ list: [], total: 0 }) })

  it('可打开后端把未配置数组序列化为 null 的报表', async () => {
    api.getCustomReports.mockResolvedValue({ list: [{ id: 7, name: '未选列', dimensions: 'null', metrics: 'null', filters: 'null' }], total: 1 })
    await mountPage(Reports)
    await wrapper.get('tbody button:nth-of-type(3)').trigger('click')
    await settleBody()
    expect(wrapper.get('.el-dialog input[placeholder="请输入报表名称"]').element.value).toBe('未选列')
    expect(wrapper.find('.filter-row').exists()).toBe(false)
  })

  it('纯空白名称触发必填提示，取消后重开没有残留提示', async () => {
    await mountPage(Reports)
    await wrapper.get('.header-card button').trigger('click')
    await settleBody()
    await wrapper.get('.el-dialog input[placeholder="请输入报表名称"]').setValue('   ')
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settleBody()
    expect(api.createCustomReport).not.toHaveBeenCalled()
    await vi.waitFor(() => expect(wrapper.get('.el-form-item__error').text()).toContain('请输入报表名称'))
    await wrapper.get('.el-dialog__footer button').trigger('click')
    await settleBody()
    await wrapper.get('.header-card button').trigger('click')
    await settleBody()
    await vi.waitFor(() => expect(wrapper.find('.el-form-item__error').exists()).toBe(false))
  })

  it('服务端明确还有报表时，能从下一页打开记录', async () => {
    api.getCustomReports.mockResolvedValueOnce({ list: [{ id: 1, name: '首条' }], total: 21 })
      .mockResolvedValueOnce({ list: [{ id: 21, name: '尾条' }], total: 21 })
    await mountPage(Reports)
    await wrapper.get('.btn-next').trigger('click')
    await settle(wrapper)
    expect(api.getCustomReports).toHaveBeenLastCalledWith({ page: 2, page_size: 20 })
    expect(wrapper.get('tbody').text()).toContain('尾条')
    expect(wrapper.get('tbody').text()).not.toContain('首条')
  })

  it('修改报表名保留已保存的图表设置、别名列和原字段标签', async () => {
    const dimension = { field: 'msg_type', label: '消息类别', group_by: true, data_type: 'string' }
    const metric = { field: 'message_count', label: '消息总量', agg_func: 'count', data_type: 'number' }
    api.getCustomReports.mockResolvedValue({ list: [{
      id: 9, name: '消息报表', data_source: 'messages', chart_type: 'bar', chart_config: '{"stack":true}',
      dimensions: JSON.stringify([dimension]), metrics: JSON.stringify([metric]), filters: '[]'
    }], total: 1 })
    await mountPage(Reports)
    await wrapper.get('tbody button:nth-of-type(3)').trigger('click')
    await settleBody()
    await wrapper.get('.el-dialog input[placeholder="请输入报表名称"]').setValue('更新名称')
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settleBody()
    expect(api.updateCustomReport).toHaveBeenCalledWith(9, expect.objectContaining({
      name: '更新名称', chart_config: { stack: true }, dimensions: [dimension], metrics: [metric]
    }))
  })

  it('不能选择尚无查询实现的订单报表，未填完整的筛选条件不能被静默丢弃', async () => {
    await mountPage(Reports)
    await wrapper.get('.header-card button').trigger('click')
    await settleBody()
    const orders = wrapper.findAllComponents({ name: 'ElOption' }).find(option => option.props('value') === 'orders')
    expect(orders.props('disabled')).toBe(true)
    await wrapper.get('.el-dialog input[placeholder="请输入报表名称"]').setValue('月度')
    wrapper.get('.el-dialog').findAllComponents({ name: 'ElSelect' })[3].vm.$emit('update:modelValue', ['count'])
    await wrapper.get('.filters button').trigger('click')
    await settleBody()
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settleBody()
    await vi.waitFor(() => expect(document.body.textContent).toContain('请完善必填项后再提交'))
    expect(api.createCustomReport).not.toHaveBeenCalled()
    expect(wrapper.find('.filter-row').exists()).toBe(true)
    await wrapper.get('.filter-row button').trigger('click')
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settleBody()
    expect(api.createCustomReport).toHaveBeenCalledWith(expect.objectContaining({
      name: '月度', filters: [], metrics: [expect.objectContaining({ field: 'count' })]
    }))
  })

  it('线索维度与会话指标遵守各自的查询契约，切换数据源时清空上一来源的筛选', async () => {
    await mountPage(Reports)
    await wrapper.get('.header-card button').trigger('click')
    await settleBody()
    const selects = wrapper.get('.el-dialog').findAllComponents({ name: 'ElSelect' })
    const options = select => select.findAllComponents({ name: 'ElOption' }).map(option => option.props('value'))
    expect(options(selects[2])).toContain('type')
    expect(options(selects[2])).not.toContain('date')
    await wrapper.get('.filters button').trigger('click')
    await settleBody()
    selects[0].vm.$emit('update:modelValue', 'sessions')
    selects[0].vm.$emit('change', 'sessions')
    await settleBody()
    expect(options(selects[2])).toContain('date')
    expect(options(selects[3])).toEqual(['session_count', 'message_count'])
    expect(wrapper.find('.filter-row').exists()).toBe(false)
    selects[0].vm.$emit('update:modelValue', 'messages')
    selects[0].vm.$emit('change', 'messages')
    await wrapper.get('.filters button').trigger('click')
    await settleBody()
    expect(options(wrapper.get('.filter-row').getComponent({ name: 'ElSelect' }))).toEqual(['group_code', 'status'])
  })
})
