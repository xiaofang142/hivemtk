import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import routes from '@/router/modules/crm'
import Entities from '@/views/crm/Entities.vue'
import Companies from '@/views/crm/Companies.vue'
import { settle, settleBody } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))

let wrapper
let previousLocale

beforeEach(() => {
  vi.resetAllMocks()
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  http.get.mockResolvedValue({ list: [], total: 0 })
})

afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
  document.body.replaceChildren()
  i18n.global.locale.value = previousLocale
})

async function mountForm(path) {
  const router = createRouter({ history: createMemoryHistory(), routes })
  await router.push(path)
  wrapper = mount(path === '/crm/companies' ? Companies : Entities, {
    attachTo: document.body,
    global: { plugins: [router, ElementPlus, i18n], stubs: { EntityLabel: true, teleport: true } }
  })
  await settle(wrapper)
}

async function openCreate() {
  await wrapper.get('.page-head button').trigger('click')
  await settleBody()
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
    await wrapper.get('.el-card button').trigger('click')
    await wrapper.get('.el-card input').setValue('B')
    finish(formerCustomer)
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('甲方联系人')
    await wrapper.get('.el-card input').setValue('   ')
    expect(wrapper.get('.page-head button').element.disabled).toBe(true)
  })

  it('供应商空白名称失焦报错，取消后清除错误并保留查询', async () => {
    await mountForm('/crm/suppliers?customer_id=C')
    await openCreate()
    const name = wrapper.get('.el-dialog input')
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
    expect(wrapper.get('.el-dialog input').element.value).toBe('')
    expect(wrapper.get('.el-dialog').text()).not.toContain('请输入名称')
    expect(wrapper.get('.el-card input').element.value).toBe('C')
  })

  it('服务商只提交对象形式的联系方式和去除首尾空白的客户 ID', async () => {
    await mountForm('/crm/service-providers')
    await wrapper.get('.el-card input').setValue(' C ')
    await openCreate()
    await wrapper.get('.el-dialog input').setValue('售后中心')
    const contact = wrapper.get('.el-dialog input[placeholder^="JSON"]')
    await contact.setValue('[1]')
    await saveForm()
    expect(http.post).not.toHaveBeenCalled()
    await vi.waitFor(() => expect(wrapper.get('.el-form-item__error').text()).toContain('JSON'))
    await contact.setValue('{"phone":"88"}')
    await saveForm()
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/manage/crm/service-providers', expect.objectContaining({ customer_id: 'C', contact_info: '{"phone":"88"}' }))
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
    expect(wrapper.get('.el-dialog .el-form-item:nth-child(4) input').element.value).toBe('example.test')
    const remark = wrapper.get('.el-dialog textarea')
    expect(remark.element.value).toBe('旧备注')
    await remark.setValue('新备注')
    await saveForm()
    expect(http.put).toHaveBeenCalledExactlyOnceWith('/api/companies/12', expect.objectContaining({ domain: 'example.test' }))
    expect(JSON.parse(http.put.mock.calls[0][1].metadata)).toEqual({ remark: '新备注', other: 42 })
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
})
