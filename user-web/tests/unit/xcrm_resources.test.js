import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import Customers from '@/views/crm/List.vue'
import CRMClassificationSelect from '@/views/crm/CRMClassificationSelect.vue'
import Resources from '@/views/crm/Entities.vue'
import Customer360 from '@/views/customer360/List.vue'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({
  businessDictionary: vi.fn(), listCustomers: vi.fn(), createCustomer: vi.fn(), updateCustomer: vi.fn(),
  listServiceProviders: vi.fn(), createServiceProvider: vi.fn(), getCustomer: vi.fn(), customerList360: vi.fn(),
  getCustomerTags: vi.fn(), listCustomerRelations: vi.fn(),
}))
vi.mock('@/api/crm', () => ({ crmApi: api }))
vi.mock('@/api/customer360.js', () => ({ getCustomerList: api.customerList360, getCustomerTags: api.getCustomerTags }))
vi.mock('@/api/company', () => ({ companyApi: { listCustomerRelations: api.listCustomerRelations, listCompanies: async () => ({ list: [] }) } }))
vi.mock('@/stores/channelCatalog', () => ({
  useChannelCatalogStore: () => ({ ensure: vi.fn(), accountLabel: String, channelLabel: String }),
}))
let wrapper
beforeEach(() => {
  vi.clearAllMocks()
  api.businessDictionary.mockResolvedValue({ list: [{ code: 'active', name: '在用', enabled: true }, { code: 'old', name: '停用', enabled: false }] })
  api.listCustomers.mockResolvedValue({ list: [], total: 0 })
  api.customerList360.mockResolvedValue({ list: {}, total: 0 })
  api.listServiceProviders.mockResolvedValue({ list: [], total: 0 })
  api.listCustomerRelations.mockResolvedValue({ list: [] })
  api.getCustomerTags.mockResolvedValue({ manual_tags: ['手工'], tags: ['手工', '画像', '导入'] })
  api.getCustomer.mockResolvedValue({ id: 'customer-a', name: '客户甲', industry: 'active', source_account_id: '17' })
})
afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
})
async function renderPage(component, query = {}) {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component, meta: { entityType: 'serviceProvider' } }] })
  await router.push({ path: '/', query })
  wrapper = mount(component, { global: {
    plugins: [router, ElementPlus, i18n],
    stubs: { WorkflowNavigation: true, ChannelSelect: true, ChannelAccountSelect: true, EntitySelect: true, EntityLabel: true },
  } })
  await settle(wrapper)
}

const conditions = { source_account_id: '17', industry: 'active', company_id: '8', tag: '精选', owner_user_id: '2', business_type: 'direct_sales', requirement_category: 'sample' }
it('同一组筛选条件传入客户列表和客户 360，清空后从第一页恢复可见范围', async () => {
  await renderPage(Customers)
  Object.assign(wrapper.vm.filters, conditions)
  await wrapper.vm.reload()
  expect(api.listCustomers).toHaveBeenLastCalledWith(expect.objectContaining({ ...conditions, page: 1 }))
  wrapper.vm.reset()
  expect(api.listCustomers).toHaveBeenLastCalledWith(expect.objectContaining({ page: 1, page_size: 20 }))
  expect(api.listCustomers.mock.lastCall[0].company_id).toBeUndefined()
  wrapper.unmount()
  await renderPage(Customer360)
  Object.assign(wrapper.vm.filters, conditions)
  await settle(wrapper)
  expect(api.customerList360).toHaveBeenLastCalledWith(expect.objectContaining({ ...conditions, page: 1 }))
  await wrapper.get('[data-testid="customer360-reset-filters"]').trigger('click')
  expect(api.customerList360).toHaveBeenLastCalledWith({ page: 1, page_size: 20, keyword: '' })
})

it('客户保存使用字符串来源和数字负责人，历史分类可回显且不能新选', async () => {
  await renderPage(Customers)
  wrapper.vm.openEdit({ id: 'customer-a', name: '甲', industry: 'old', business_type: 'legacy', requirement_category: 'sample' })
  await settle(wrapper)
  expect(wrapper.vm.form.business_type).toBe('legacy')
  expect(wrapper.get('.el-dialog .crm-industry').text()).toContain('停用')
  const industryEditor = wrapper.findAllComponents(CRMClassificationSelect).find(select => select.props('field') === 'industry' && !select.props('searchableHistory'))
  const industryOptions = industryEditor.findAllComponents({ name: 'ElOption' })
  expect(industryOptions.find(option => option.props('value') === 'old')?.props('disabled')).toBe(true)
  Object.assign(wrapper.vm.form, { business_type: 'active', source_account_id: 17, owner_user_id: '2' })
  await wrapper.vm.save()
  expect(api.updateCustomer).toHaveBeenCalledWith('customer-a', expect.objectContaining({ source_account_id: '17', owner_user_id: 2, business_type: 'active', requirement_category: 'sample', tags: '["手工"]' }))
})

it('标签加载失败时更新分类不覆盖任何已有标签', async () => {
  api.getCustomerTags.mockRejectedValueOnce(new Error('failed'))
  await renderPage(Customers)
  await wrapper.vm.openEdit({ id: 'customer-a', name: '甲', tags: '["原标签"]' })
  wrapper.vm.form.business_type = 'active'
  await wrapper.vm.save()
  expect(api.updateCustomer).toHaveBeenCalledOnce()
  expect(api.updateCustomer.mock.lastCall[1]).not.toHaveProperty('tags')
})

it('晚到的人工标签不能替换新客户的标签，清空已填分类和标签时保留未提供的字段', async () => {
  const previous = Promise.withResolvers()
  api.getCustomerTags.mockReturnValueOnce(previous.promise)
  await renderPage(Customers)
  const oldEdit = wrapper.vm.openEdit({ id: 'customer-a', name: '客户甲' })
  await wrapper.vm.save()
  expect(api.updateCustomer).not.toHaveBeenCalled()
  await wrapper.vm.openEdit({ id: 'customer-b', name: '客户乙', business_type: 'active', phone: '88' })
  previous.resolve({ manual_tags: ['旧客户标签'], tags: ['旧客户标签'] })
  await oldEdit
  await settle(wrapper)
  expect(wrapper.get('.el-dialog').text()).toContain('手工')
  expect(wrapper.get('.el-dialog').text()).toContain('画像')
  expect(wrapper.get('.el-dialog').text()).not.toContain('旧客户标签')
  Object.assign(wrapper.vm.form, { phone: '', business_type: '' })
  await wrapper.get('.el-dialog summary').trigger('click')
  await wrapper.get('.el-dialog input[placeholder^="JSON"]').setValue('')
  await wrapper.vm.save()
  expect(api.updateCustomer).toHaveBeenCalledExactlyOnceWith('customer-b', { name: '客户乙', phone: '', business_type: '', tags: '[]' })
})

it('按客户与原账号保存服务内容和独立标签', async () => {
  await renderPage(Resources, { customer_id: 'customer-a' })
  wrapper.vm.openCreate()
  Object.assign(wrapper.vm.form, { name: '港口服务', channel_account_id: '17', remark: '海外仓', tags: ['优选', '优选'] })
  await wrapper.vm.save()
  expect(api.createServiceProvider).toHaveBeenCalledWith(expect.objectContaining({ customer_id: 'customer-a', channel_account_id: 17, remark: '海外仓', tags: '["优选"]' }))
})

it('无有效来源时阻止保存，切换客户后旧的保存响应不关闭新档案', async () => {
  const previous = Promise.withResolvers()
  api.createServiceProvider.mockReturnValueOnce(previous.promise)
  await renderPage(Resources, { customer_id: 'customer-a', channel_account_id: '23' })
  wrapper.vm.openCreate()
  expect(wrapper.vm.form.channel_account_id).toBe('23')
  Object.assign(wrapper.vm.form, { name: '甲档案', channel_account_id: '0' })
  await wrapper.vm.save()
  expect(api.createServiceProvider).not.toHaveBeenCalled()
  wrapper.vm.form.channel_account_id = '23'
  const oldSave = wrapper.vm.save()
  expect(api.createServiceProvider).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ customer_id: 'customer-a', channel_account_id: 23 }))
  api.getCustomer.mockResolvedValueOnce({ id: 'customer-b', name: '乙客户', source_account_id: '46' })
  wrapper.vm.customerId = 'customer-b'
  await settle(wrapper)
  wrapper.vm.openCreate()
  wrapper.vm.form.name = '乙档案'
  previous.resolve({ id: 11 })
  await oldSave
  await settle(wrapper)
  expect(wrapper.get('.el-dialog input[maxlength="200"]').element.value).toBe('乙档案')
  expect(wrapper.vm.form.customer_id).toBe('customer-b')
  expect(api.listServiceProviders).toHaveBeenCalledTimes(2)
})

it('资源行可按原账号追到联系人，关联公司使用可见关系返回的编号', async () => {
  api.listCustomerRelations.mockResolvedValue({ list: [{ company_id: 81, company_name: '北岸公司' }] })
  api.listServiceProviders.mockResolvedValue({ list: [{ id: 4, name: '服务点', channel_account_id: 18, remark: '海外仓' }], total: 1 })
  await renderPage(Resources, { customer_id: 'customer-a' })
  const push = vi.spyOn(wrapper.vm.router, 'push').mockResolvedValue(undefined)
  await wrapper.get('[data-testid="crm-related-company-81"]').trigger('click')
  expect(push).toHaveBeenCalledWith({ path: '/crm/companies', query: { company_id: '81' } })
  await wrapper.get('[data-testid="crm-row-contacts-4"]').trigger('click')
  expect(push).toHaveBeenLastCalledWith({ path: '/crm/contacts', query: { customer_id: 'customer-a', channel_account_id: '18' } })
})

it('切换客户后旧的公司关系和关联资源响应均不能覆盖当前客户', async () => {
  const oldCompanies = Promise.withResolvers()
  const oldResources = Promise.withResolvers()
  api.listCustomerRelations.mockReturnValueOnce(oldCompanies.promise).mockResolvedValue({ list: [{ company_id: 82, company_name: '南港公司' }] })
  api.listServiceProviders.mockReturnValueOnce(oldResources.promise).mockResolvedValue({ list: [{ id: 6, name: '南港仓' }], total: 1 })
  await renderPage(Resources, { customer_id: 'customer-a' })
  api.getCustomer.mockResolvedValue({ id: 'customer-b', name: '客户乙' })
  wrapper.vm.customerId = 'customer-b'
  await settle(wrapper)
  oldCompanies.resolve({ list: [{ company_id: 81, company_name: '北岸公司' }] })
  oldResources.resolve({ list: [{ id: 4, name: '北岸仓' }], total: 1 })
  await settle(wrapper)
  expect(wrapper.text()).toContain('南港公司')
  expect(wrapper.text()).toContain('南港仓')
  expect(wrapper.text()).not.toContain('北岸')
})
