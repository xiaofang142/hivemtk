import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus, { ElMessage } from 'element-plus'
import CustomerList from '@/views/crm/List.vue'
import i18n from '@/i18n'
import { settle, settleBody } from './settle-helper'

const api = vi.hoisted(() => ({
  listCustomers: vi.fn(), createCustomer: vi.fn(), updateCustomer: vi.fn(), businessDictionary: vi.fn()
}))
vi.mock('@/api/crm', () => ({ crmApi: api }))
vi.mock('@/api/customer360', () => ({ getCustomerTags: async () => ({ manual_tags: [] }) }))
vi.mock('@/stores/channelCatalog', () => ({
  useChannelCatalogStore: () => ({ ensure: vi.fn(), accountLabel: () => '', channelLabel: () => '' })
}))

let wrapper
let previousLocale

beforeEach(() => {
  vi.clearAllMocks()
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  api.listCustomers.mockResolvedValue({ list: [], total: 0 })
  api.businessDictionary.mockResolvedValue({ list: [] })
  api.createCustomer.mockResolvedValue({ id: 'new-customer' })
  api.updateCustomer.mockResolvedValue({})
})

afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
  document.body.replaceChildren()
  i18n.global.locale.value = previousLocale
})

async function mountPage() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/', component: { render: () => null } }]
  })
  await router.push('/')
  wrapper = mount(CustomerList, {
    attachTo: document.body,
    global: {
      plugins: [router, ElementPlus, i18n],
      stubs: { WorkflowNavigation: true, ChannelSelect: true, ChannelAccountSelect: true, EntitySelect: true, EntityLabel: true }
    }
  })
  await settle(wrapper)
}

async function openCreate() {
  await wrapper.get('[data-testid="crm-customer-create"]').trigger('click')
  await settleBody()
}

describe('客户主数据创建入口', () => {
  it.each([['zh', '新增客户'], ['en', 'Add customer']])('%s 显示创建入口并打开空表单', async (locale, label) => {
    i18n.global.locale.value = locale
    await mountPage()
    expect(wrapper.get('[data-testid="crm-customer-create"]').text()).toBe(label)
    await openCreate()
    expect(wrapper.get('.el-dialog__title').text()).toBe('新增客户')
    expect(wrapper.get('.el-dialog input').element.value).toBe('')
    expect(api.createCustomer).not.toHaveBeenCalled()
  })

  it('从实际按钮填写并保存时创建客户并重新加载列表', async () => {
    await mountPage()
    await openCreate()
    await wrapper.get('.el-dialog input').setValue('新客户')
    api.listCustomers.mockClear()
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settleBody()
    expect(api.createCustomer).toHaveBeenCalledExactlyOnceWith({
      name: '新客户', phone: '', email: '', industry: '', source_account_id: '',
      source_channel: '', owner_user_id: 0, tags: '[]'
    })
    expect(api.updateCustomer).not.toHaveBeenCalled()
    expect(api.listCustomers).toHaveBeenCalledTimes(1)
  })

  it('关闭编辑表单后创建客户不沿用上一个客户的字段或更新身份', async () => {
    api.listCustomers.mockResolvedValue({ list: [{ id: 'existing-customer', name: '已有客户', phone: '13800000000' }], total: 1 })
    await mountPage()
    await wrapper.findAll('.el-table__body button').find(button => button.text() === '编辑').trigger('click')
    await settleBody()
    expect(wrapper.get('.el-dialog input').element.value).toBe('已有客户')
    await wrapper.get('.el-dialog__footer .el-button').trigger('click')
    await settleBody()
    await openCreate()
    expect(wrapper.get('.el-dialog__title').text()).toBe('新增客户')
    expect(wrapper.findAll('.el-dialog input').slice(0, 4).map(input => input.element.value)).toEqual(['', '', '', ''])
    await wrapper.get('.el-dialog input').setValue('第二位客户')
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settleBody()
    expect(api.createCustomer).toHaveBeenCalledWith(expect.objectContaining({ name: '第二位客户', phone: '' }))
    expect(api.updateCustomer).not.toHaveBeenCalled()
  })
})
