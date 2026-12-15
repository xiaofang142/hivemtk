import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import { settle } from './settle-helper'
import i18n from '@/i18n'
import Today from '@/views/followups/Today.vue'
import CustomerFollowups from '@/views/customer360/CustomerFollowups.vue'

const api = vi.hoisted(() => ({ list: vi.fn(), options: vi.fn(), create: vi.fn(), schedule: vi.fn(), complete: vi.fn(), today: vi.fn(), pending: vi.fn(), overdue: vi.fn(), push: vi.fn() }))
vi.mock('@/api/followupRecord.js', () => ({ followupRecordApi: api }))
vi.mock('@/api/followup.js', () => ({ followupApi: api }))
vi.mock('@/stores/user', () => ({ useUserStore: () => ({ userInfo: { id: 7 } }) }))
vi.mock('vue-router', () => ({ useRoute: () => ({ params: {}, query: {} }), useRouter: () => ({ push: api.push }) }))

let wrapper
const global = {
  plugins: [createPinia(), ElementPlus, i18n],
  stubs: { ChannelSelect: true, ElDialog: { props: ['modelValue'], template: '<div v-if="modelValue"><slot /><slot name="footer" /></div>' } }
}
beforeEach(() => {
  vi.resetAllMocks()
  i18n.global.locale.value = 'zh'
  api.options.mockResolvedValue({ accounts: ['21'], owners: [{ id: 7, name: '李明' }], opportunities: [{ id: 'opp_123', name: 'OP01' }], companies: [], contacts: [], reminders: [] })
})
afterEach(() => wrapper?.unmount())

describe('XCRM 跟进记录和计划', () => {
  it('提交字符串商机和选定的负责人、公司、联系人、结果、计划与所属账号', async () => {
    api.list.mockResolvedValue({ list: [], total: 0 })
    api.options.mockResolvedValue({ accounts: ['21'], owners: [{ id: 7, name: '王明' }, { id: 8, name: '李华' }], opportunities: [{ id: 'opp_123', name: 'OP01' }], companies: [{ id: 88, name: '客户公司' }], contacts: [{ id: 91, name: '张三' }] })
    api.create.mockResolvedValue({ record_id: 'r1' })
    wrapper = mount(CustomerFollowups, { props: { customerId: 'a', sourceAccountId: '21' }, global })
    await settle(wrapper)
    await wrapper.get('.followup-add').trigger('click')
    await settle(wrapper)
    wrapper.getComponent('.followup-owner').vm.$emit('update:modelValue', 8)
    wrapper.getComponent('.followup-opportunity').vm.$emit('update:modelValue', 'opp_123')
    wrapper.getComponent('.followup-company').vm.$emit('update:modelValue', 88)
    wrapper.getComponent('.followup-contact').vm.$emit('update:modelValue', 91)
    wrapper.getComponent({ name: 'ElDatePicker' }).vm.$emit('update:modelValue', new Date('2030-01-01T10:00:00Z'))
    await wrapper.get('.followup-content textarea').setValue('沟通报价')
    await wrapper.get('.followup-result textarea').setValue('确认签约')
    await wrapper.get('.followup-next input').setValue('合同回传')
    await wrapper.get('.followup-save').trigger('click')
    await settle(wrapper)
    expect(api.create).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
      customer_id: 'a', owner_id: 8, source_account_id: '21', source: 'manual', opportunity_ref: 'opp_123',
      company_id: 88, contact_id: 91, content: '沟通报价', result: '确认签约', next_action: '合同回传', next_followup_at: '2030-01-01T10:00:00.000Z'
    }))
  })

  it('第 51 条失败时可重试原页，历史数字商机仍可回查', async () => {
    api.list.mockResolvedValueOnce({ list: [{ record_id: 'r1', content: '近期' }], total: 51 })
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({ list: [{ record_id: 'r51', content: '旧记录', opportunity_id: 321 }], total: 51 })
    wrapper = mount(CustomerFollowups, { props: { customerId: 'a', sourceAccountId: '21' }, global })
    await settle(wrapper)
    await wrapper.get('.btn-next').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('重试')
    await wrapper.get('.followup-retry').trigger('click')
    await settle(wrapper)
    expect(api.list).toHaveBeenLastCalledWith({ customer_id: 'a', page: 2, page_size: 50 })
    expect(wrapper.text()).toContain('旧记录')
    expect(wrapper.text()).toContain('321')
  })

  it('今日跟进兼容已解包响应，展示到期时间和来源并返回原客户', async () => {
    api.today.mockResolvedValue({ list: [{ id: 'rem_a', title: '回访', customer_id: 'c/a', source_account_id: '21', due_at: '2030-05-04T11:25:00', description: '确认报价' }] })
    api.pending.mockResolvedValue({ list: [] })
    api.overdue.mockResolvedValue({ list: [] })
    wrapper = mount(Today, { global })
    await settle(wrapper)
    expect(wrapper.text()).toContain('确认报价')
    expect(wrapper.text()).toContain('11:25')
    expect(wrapper.text()).toContain('21')
    await wrapper.get('.followup-customer').trigger('click')
    expect(api.push).toHaveBeenCalledWith({ path: '/customer360/list', query: { id: 'c/a', tab: 'followup-records', reminder_id: 'rem_a', source_account_id: '21' } })
  })

  it('回跳后在合并客户的目标账号完成提醒，只提交一次跟进', async () => {
    api.list.mockResolvedValue({ list: [], total: 0 })
    const choices = { accounts: ['11', '21'], owners: [{ id: 7, name: '李明' }], reminders: [] }
    api.options.mockResolvedValueOnce(choices).mockResolvedValueOnce({ ...choices, reminders: [{ id: 'rem_a', owner_id: '7', title: '确认样品', due_at: '2030-01-01T10:00:00Z' }] }).mockResolvedValue(choices)
    wrapper = mount(CustomerFollowups, { props: { customerId: 'a', sourceAccountId: '21', reminderId: 'rem_a' }, global })
    await settle(wrapper)
    expect(api.options).toHaveBeenLastCalledWith({ customer_id: 'a', source_account_id: '21' })
    await wrapper.get('.plan.highlighted button').trigger('click')
    await wrapper.get('.followup-content textarea').setValue('确认样品')
    await wrapper.get('.followup-result textarea').setValue('已签收')
    await wrapper.get('.followup-save').trigger('click')
    await settle(wrapper)
    expect(api.create).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ customer_id: 'a', owner_id: 7, source_account_id: '21', reminder_id: 'rem_a', result: '已签收' }))
    expect(api.complete).not.toHaveBeenCalled()
    expect(wrapper.find('.plan').exists()).toBe(false)
  })

  it('单独计划不提交实绩，也不改变历史计数', async () => {
    api.list.mockResolvedValue({ list: [], total: 0 })
    wrapper = mount(CustomerFollowups, { props: { customerId: 'a' }, global })
    await settle(wrapper)
    await wrapper.get('.followup-record-head button').trigger('click')
    await wrapper.get('.followup-next input').setValue('回访')
    wrapper.getComponent({ name: 'ElDatePicker' }).vm.$emit('update:modelValue', new Date('2030-02-01T10:00:00Z'))
    await wrapper.get('.followup-save').trigger('click')
    await settle(wrapper)
    expect(api.schedule).toHaveBeenCalledExactlyOnceWith({ customer_id: 'a', owner_id: 7, source_account_id: '21', title: '回访', due_at: '2030-02-01T10:00:00.000Z' })
    expect(api.create).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('实际跟进 · 0')
  })
})
