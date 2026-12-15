import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import routes from '@/router/modules/crm'
import { crmApi } from '@/api/crm'
import CRMVisibleSelect from '@/views/crm/CRMVisibleSelect.vue'
import Entities from '@/views/crm/Entities.vue'
import Companies from '@/views/crm/Companies.vue'
import { settle, settleBody } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/stores/channelCatalog', () => ({
  useChannelCatalogStore: () => ({ ensure: vi.fn(), accountLabel: String, accountOptions: () => [] })
}))

let wrapper
let previousLocale

beforeEach(() => {
  vi.resetAllMocks()
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  vi.spyOn(crmApi, 'businessDictionary').mockResolvedValue({ list: [] })
  http.get.mockImplementation(async path => {
    if (path.startsWith('/api/manage/crm/customers/')) return { id: path.split('/').pop(), source_account_id: '17' }
    return { list: [], total: 0 }
  })
})

afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
  ElMessage.closeAll()
  document.body.replaceChildren()
  i18n.global.locale.value = previousLocale
})

async function mountForm(path) {
  const router = createRouter({ history: createMemoryHistory(), routes })
  await router.push(path)
  wrapper = mount(router.currentRoute.value.name === 'CrmCompanies' ? Companies : Entities, {
    attachTo: document.body,
    global: { plugins: [router, ElementPlus, i18n] }
  })
  await settle(wrapper)
}

async function openCreate() {
  await wrapper.get('.page-head .el-button--primary').trigger('click')
  await settleBody()
}

async function selectCustomer(id) {
  wrapper.getComponent(CRMVisibleSelect).vm.$emit('update:modelValue', id)
  await settle(wrapper)
}

async function saveForm() {
  await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
  await settleBody()
}

describe('CRM 关联实体归属与表单', () => {
  it('改客户 ID 后立即清除上一客户的行，迟到的响应不能恢复旧行', async () => {
    const formerCustomer = { list: [{ id: 1, name: '甲方联系人', customer_id: 'A' }], total: 1 }
    http.get.mockResolvedValueOnce(formerCustomer)
    await mountForm('/crm/contacts?customer_id=A')
    expect(wrapper.text()).toContain('甲方联系人')
    let finish
    http.get.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await wrapper.get('.resource-filters .el-button--primary').trigger('click')
    await selectCustomer('B')
    expect(wrapper.text()).not.toContain('甲方联系人')
    expect(http.get).toHaveBeenCalledWith('/api/manage/crm/contacts', expect.objectContaining({ customer_id: 'B', page: 1 }))
    finish(formerCustomer)
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('甲方联系人')
    http.get.mockClear()
    await selectCustomer('   ')
    expect(wrapper.get('.resource-create').element.disabled).toBe(true)
    expect(http.get).not.toHaveBeenCalled()
  })

  it('供应商空白名称失焦报错，取消后清除错误并保留查询', async () => {
    await mountForm('/crm/suppliers?customer_id=C')
    await openCreate()
    const name = wrapper.get('.el-dialog input[maxlength="200"]')
    await name.setValue('  ')
    name.element.focus()
    name.element.blur()
    await settleBody()
    await vi.waitFor(() => expect(wrapper.get('.el-dialog').text()).toContain('请输入名称'))
    await saveForm()
    expect(http.post).not.toHaveBeenCalled()
    await wrapper.get('.el-dialog__footer button').trigger('click')
    await settleBody()
    await openCreate()
    expect(wrapper.get('.el-dialog input[maxlength="200"]').element.value).toBe('')
    expect(wrapper.get('.el-dialog').text()).not.toContain('请输入名称')
    expect(wrapper.getComponent(CRMVisibleSelect).props('modelValue')).toBe('C')
  })

  it('服务商只提交对象形式的联系方式和去除首尾空白的客户 ID', async () => {
    await mountForm('/crm/service-providers')
    await selectCustomer(' C ')
    expect(http.get).toHaveBeenCalledWith('/api/manage/crm/customers/C')
    await openCreate()
    await wrapper.get('.el-dialog input[maxlength="200"]').setValue(' 售后中心 ')
    await wrapper.get('.el-dialog input[maxlength="64"]').setValue('物流')
    await wrapper.get('.el-dialog textarea').setValue('海外仓')
    const contact = wrapper.get('.el-dialog input[placeholder^="JSON"]')
    await contact.setValue('[1]')
    await saveForm()
    expect(http.post).not.toHaveBeenCalled()
    await vi.waitFor(() => expect(wrapper.get('.el-form-item__error').text()).toContain('JSON'))
    await contact.setValue('{"phone":"88"}')
    await saveForm()
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/manage/crm/service-providers', expect.objectContaining({
      customer_id: 'C', channel_account_id: 17, name: '售后中心', role: '物流', remark: '海外仓', contact_info: '{"phone":"88"}', tags: '[]'
    }))
  })
})

describe('CRM 公司', () => {
  it('空白公司名称不提交', async () => {
    await mountForm('/crm/companies')
    await openCreate()
    await wrapper.get('.el-dialog input').setValue('  ')
    await saveForm()
    expect(http.post).not.toHaveBeenCalled()
    await vi.waitFor(() => expect(wrapper.get('.el-dialog').text()).toContain('请输入名称'))
  })

  it('公司官网与备注按模型回显，编辑保留其他元数据', async () => {
    http.get.mockResolvedValueOnce({ list: [{ id: 12, name: '甲公司', domain: 'example.test', metadata: '{"remark":"旧备注","other":42}' }], total: 1 })
    await mountForm('/crm/companies')
    await wrapper.get('.el-table__body .el-button:nth-of-type(2)').trigger('click')
    await settleBody()
    expect(wrapper.get('.company-domain input').element.value).toBe('example.test')
    const remark = wrapper.get('.el-dialog textarea')
    expect(remark.element.value).toBe('旧备注')
    await remark.setValue('新备注')
    await saveForm()
    expect(http.put).toHaveBeenCalledExactlyOnceWith('/api/companies/12', expect.objectContaining({ domain: 'example.test' }))
    expect(JSON.parse(http.put.mock.calls[0][1].metadata)).toEqual({ remark: '新备注', other: 42 })
  })

  it('元数据损坏时禁止改备注，更新公司官网不覆盖旧元数据', async () => {
    http.get.mockResolvedValueOnce({ list: [{ id: 12, name: '甲公司', metadata: '{"remark":' }], total: 1 })
    await mountForm('/crm/companies')
    await wrapper.get('.company-edit').trigger('click')
    await settleBody()
    expect(wrapper.get('.company-editor textarea').element.disabled).toBe(true)
    await wrapper.get('.company-domain input').setValue('new.test')
    await saveForm()
    expect(http.put).toHaveBeenCalledExactlyOnceWith('/api/companies/12', { name: '甲公司', domain: 'new.test' })
    expect(http.put.mock.calls[0][1]).not.toHaveProperty('metadata')
  })

  it('用户清空官网、行业、公司标签和备注时明确提交空值并保留其他元数据', async () => {
    http.get.mockResolvedValueOnce({ list: [{
      id: 12, name: '甲公司', domain: 'old.test', industry: 'legacy', tags: '["甲"]', metadata: '{"remark":"旧备注","other":42}'
    }], total: 1 })
    await mountForm('/crm/companies')
    await wrapper.get('.company-edit').trigger('click')
    await settleBody()
    await wrapper.get('.company-domain input').setValue('')
    await wrapper.get('.company-editor textarea').setValue('')
    const [industry, tags] = wrapper.get('.company-editor').findAllComponents({ name: 'ElSelect' })
    industry.vm.$emit('update:modelValue', undefined)
    tags.vm.$emit('update:modelValue', [])
    await saveForm()
    expect(http.put).toHaveBeenCalledExactlyOnceWith('/api/companies/12', {
      name: '甲公司', domain: '', industry: '', tags: '[]', metadata: '{"remark":"","other":42}'
    })
  })

  it('先点甲后点乙，甲的慢响应不可写入乙的关系弹窗', async () => {
    let finishFirst
    http.get.mockResolvedValueOnce({ list: [{ id: 1, name: '甲公司' }, { id: 2, name: '乙公司' }], total: 2 })
      .mockReturnValueOnce(new Promise(resolve => { finishFirst = resolve }))
      .mockResolvedValueOnce({ list: [{ customer_id: 'B', relation_type: '乙方关系' }] })
    await mountForm('/crm/companies')
    await wrapper.get('.el-table__body tr:first-child button').trigger('click')
    await wrapper.get('.el-table__body tr:nth-child(2) button').trigger('click')
    await settleBody()
    finishFirst({ list: [{ customer_id: 'A', relation_type: '甲方关系' }] })
    await settleBody()
    expect(wrapper.get('.el-dialog').text()).toContain('乙方关系')
    expect(wrapper.get('.el-dialog').text()).not.toContain('甲方关系')
  })

  it('链接中的公司详情晚到时，不重新打开用户已切换的公司关系', async () => {
    const companyDetail = Promise.withResolvers()
    http.get.mockResolvedValueOnce({ list: [{ id: 2, name: '乙公司' }], total: 1 })
      .mockReturnValueOnce(companyDetail.promise)
      .mockResolvedValueOnce({ list: [{ id: 8, customer_id: 'B', relation_type: '乙方关系' }] })
    await mountForm('/crm/companies?company_id=1')
    expect(http.get).toHaveBeenCalledWith('/api/companies/1')
    await wrapper.get('.company-relations').trigger('click')
    await settleBody()
    companyDetail.resolve({ id: 1, name: '甲公司' })
    await settleBody()
    expect(http.get).toHaveBeenLastCalledWith('/api/companies/2/relations')
    expect(wrapper.get('.company-links').text()).toContain('乙方关系')
    expect(wrapper.get('.company-links').text()).not.toContain('甲公司')
  })
})
