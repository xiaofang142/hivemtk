import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ElementPlus, { ElMessage, ElMessageBox, ElSelect } from 'element-plus'
import Companies from '@/views/crm/Companies.vue'
import i18n from '@/i18n'
import { settleBody, settle } from './settle-helper'

const companyApi = vi.hoisted(() => ({
  listCompanies: vi.fn(), listCompanyRelations: vi.fn(), listCustomerRelations: vi.fn(), updateCompany: vi.fn(),
  upsertCustomerRelation: vi.fn(), deleteCustomerRelation: vi.fn()
}))
const crmApi = vi.hoisted(() => ({ businessDictionary: vi.fn(), listCustomers: vi.fn() }))
vi.mock('@/api/company', () => ({ companyApi }))
vi.mock('@/api/crm', () => ({ crmApi }))
vi.mock('vue-router', async importOriginal => ({ ...await importOriginal(), useRoute: () => ({ query: {} }) }))

let wrapper
let previousLocale
const company = { id: 21, name: '南岸贸易', industry: 'ecommerce', tags: '["VIP","长期"]', domain: '南岸', metadata: '{"currency":"CNY"}' }
const link = { id: 35, customer_id: 'buyer-11', customer_name: '李明', company_id: 21, source_account_id: 'A', relation_type: 'agent', is_primary: true }

beforeEach(() => {
  vi.resetAllMocks()
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  companyApi.listCompanies.mockResolvedValue({ list: [company], total: 21 })
  companyApi.listCompanyRelations.mockResolvedValue({ list: [link], total: 1 })
  crmApi.listCustomers.mockResolvedValue({ list: [{ id: 'buyer-12', name: '陈晨', source_account_id: 'B' }], total: 1 })
  crmApi.businessDictionary.mockResolvedValue({ list: [
    { code: 'ecommerce', name: '电商', enabled: true },
    { code: 'legacy_retail', name: '旧零售', enabled: false }
  ] })
})

afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
  vi.restoreAllMocks()
  document.body.replaceChildren()
  i18n.global.locale.value = previousLocale
})

async function mountCompanies() {
  wrapper = mount(Companies, {
    attachTo: document.body,
    global: { plugins: [ElementPlus, i18n] }
  })
  await settle(wrapper)
}

describe('公司与客户的双向关联', () => {
  it('行业显示字典名称，按精确标签查询，翻页后重新检索从首页开始', async () => {
    await mountCompanies()
    expect(wrapper.get('.el-table__body').text()).toContain('电商')
    expect(wrapper.get('.el-table__body').text()).toContain('VIP')
    await wrapper.get('.btn-next').trigger('click')
    await settle(wrapper)
    expect(companyApi.listCompanies).toHaveBeenLastCalledWith(expect.objectContaining({ page: 2 }))
    await wrapper.get('.company-tag-filter input').setValue('VIP')
    await wrapper.get('.company-search').trigger('click')
    await settle(wrapper)
    expect(companyApi.listCompanies).toHaveBeenLastCalledWith(expect.objectContaining({ page: 1, tag: 'VIP' }))
  })

  it('末页数据变化时只回退到有效页，空列表与总数不一致时不重复请求同一页', async () => {
    await mountCompanies()
    companyApi.listCompanies.mockResolvedValueOnce({ list: [], total: 21 })
    await wrapper.get('.btn-next').trigger('click')
    await settle(wrapper)
    expect(companyApi.listCompanies).toHaveBeenCalledTimes(2)
    expect(wrapper.get('.company-rows').text()).toContain('暂无匹配的公司')
    await wrapper.get('.btn-prev').trigger('click')
    await settle(wrapper)
    companyApi.listCompanies.mockResolvedValueOnce({ list: [], total: 20 }).mockResolvedValue({ list: [company], total: 20 })
    await wrapper.get('.btn-next').trigger('click')
    await settle(wrapper)
    expect(companyApi.listCompanies).toHaveBeenLastCalledWith(expect.objectContaining({ page: 1 }))
    expect(wrapper.get('.company-rows').text()).toContain(company.name)
  })

  it('编辑时保留历史行业及原有标签，停用项不能新选', async () => {
    companyApi.listCompanies.mockResolvedValue({ list: [{ ...company, industry: 'legacy_retail' }], total: 1 })
    await mountCompanies()
    await wrapper.get('.company-edit').trigger('click')
    await settleBody()
    expect(wrapper.get('.company-editor').text()).toContain('旧零售')
    expect(wrapper.get('.company-editor').text()).toContain('长期')
    await wrapper.get('.company-industry-editor .el-select__wrapper').trigger('click')
    await settleBody()
    expect(document.body.querySelector('.company-industry-options .is-disabled')?.textContent).toContain('旧零售')
    await wrapper.get('.company-save').trigger('click')
    await settleBody()
    expect(companyApi.updateCompany).toHaveBeenCalledWith(21, expect.objectContaining({ industry: 'legacy_retail', tags: company.tags, domain: '南岸' }))
  })

  it('降级沿用原关系类型与来源，解绑仅删除指定关系并刷新', async () => {
    vi.spyOn(ElMessageBox, 'confirm').mockResolvedValue('confirm')
    await mountCompanies()
    await wrapper.get('.company-relations').trigger('click')
    await settleBody()
    expect(wrapper.get('.company-links').text()).toContain('李明')
    wrapper.getComponent('.company-link-target').getComponent(ElSelect).vm.$emit('visible-change', true)
    await settleBody()
    expect(crmApi.listCustomers).toHaveBeenCalledWith(expect.objectContaining({ page: 1 }))
    companyApi.listCompanyRelations.mockResolvedValueOnce({ list: [{ ...link, is_primary: false }] })
    await wrapper.get('.company-toggle-primary').trigger('click')
    await settleBody()
    expect(companyApi.upsertCustomerRelation).toHaveBeenCalledWith('buyer-11', expect.objectContaining({ company_id: 21, relation_type: 'agent', is_primary: false, source_account_id: 'A' }))
    expect(wrapper.get('.company-toggle-primary').text()).toBe('设为主公司')
    companyApi.listCompanyRelations.mockResolvedValue({ list: [] })
    await wrapper.get('.company-unlink').trigger('click')
    await settleBody()
    expect(companyApi.deleteCustomerRelation).toHaveBeenCalledWith('buyer-11', 35)
    expect(wrapper.get('.company-links').text()).not.toContain('李明')
  })

  it('从客户反向选择可见公司设为主公司，保存后从客户侧回查', async () => {
    i18n.global.locale.value = 'en'
    companyApi.listCustomerRelations.mockResolvedValueOnce({ list: [] }).mockResolvedValue({ list: [{ ...link, company_name: company.name }] })
    await mountCompanies()
    expect(wrapper.get('.page-title').text()).toBe('Companies')
    wrapper.getComponent('.company-reverse .el-select').getComponent(ElSelect).vm.$emit('update:modelValue', 'buyer-11')
    await settle(wrapper)
    await wrapper.get('.company-reverse button').trigger('click')
    await settleBody()
    expect(companyApi.listCustomerRelations).toHaveBeenCalledWith('buyer-11')
    const selector = wrapper.getComponent('.company-link-target').getComponent(ElSelect)
    selector.vm.$emit('visible-change', true)
    await settleBody()
    expect(companyApi.listCompanies).toHaveBeenLastCalledWith(expect.objectContaining({ page: 1, page_size: 50 }))
    selector.vm.$emit('update:modelValue', '21')
    await wrapper.get('.company-links .el-checkbox input').setValue(true)
    await wrapper.get('.company-link-submit').trigger('click')
    await settleBody()
    expect(companyApi.upsertCustomerRelation).toHaveBeenCalledWith('buyer-11', expect.objectContaining({ company_id: 21, is_primary: true }))
    expect(companyApi.listCustomerRelations).toHaveBeenCalledTimes(2)
    expect(wrapper.get('.company-links').text()).toContain('南岸贸易')
  })
})
