import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElForm, ElMessage } from 'element-plus'
import { createI18n } from 'vue-i18n'
import { settle } from './settle-helper'
import OpenAPIIntegration from '@/views/KnowledgeWorkspace/OpenAPIIntegration.vue'
import { knowledgeAPI } from '@/api/knowledge'

vi.mock('@/api/knowledge', () => ({
  knowledgeAPI: {
    listOpenAPISources: async () => ({ items: [{
      id: 8, name: '原数据源', product_id: 'kb1', endpoint: 'https://example.com/original',
      method: 'PUT', request_template: '{"before":1}', auth_type: 'none', enabled: 1
    }] }),
    createOpenAPISource: vi.fn(), updateOpenAPISource: vi.fn()
  }
}))
vi.mock('@/api/ragProductConfig', () => ({ ragProductConfigAPI: { listProducts: async () => [{ id: 'kb1', name: '文章' }] } }))
vi.mock('@/i18n', () => ({ default: { global: { t: key => key } } }))

let wrapper
beforeEach(async () => {
  const i18n = createI18n({ legacy: false, missingWarn: false, fallbackWarn: false })
  wrapper = mount(OpenAPIIntegration, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
})
afterEach(() => {
  wrapper.unmount()
  ElMessage.closeAll()
  vi.clearAllMocks()
})

const clickButton = async selector => {
  await wrapper.get(selector).trigger('click')
  await settle(wrapper)
}
const createButton = '.filter-bar .el-button--primary'
const cancelButton = '.el-dialog__footer button:first-child'
const requestTemplate = 'textarea[placeholder^="支持模板变量"]'

it('取消新建后再打开恢复 GET，切回 PUT 时没有上次的请求模板', async () => {
  await clickButton(createButton)
  await wrapper.get('input[value="POST"]').setValue()
  await wrapper.get(requestTemplate).setValue('{"draft":1}')
  await clickButton(cancelButton)
  await clickButton(createButton)
  expect(wrapper.get('input[value="GET"]').element.checked).toBe(true)
  await wrapper.get('input[value="PUT"]').setValue()
  expect(wrapper.get(requestTemplate).element.value).toBe('')
})

it('取消编辑后新建走创建接口，原数据源不被更新', async () => {
  await clickButton('.el-table__body .el-button--primary')
  expect(wrapper.get(requestTemplate).element.value).toBe('{"before":1}')
  await clickButton(cancelButton)
  await clickButton(createButton)
  Object.assign(wrapper.getComponent(ElForm).props('model'), {
    name: '新数据源', product_id: 'kb1', endpoint: 'https://example.com/new'
  })
  await clickButton('.el-dialog__footer .el-button--primary')
  expect(knowledgeAPI.updateOpenAPISource).not.toHaveBeenCalled()
  expect(knowledgeAPI.createOpenAPISource).toHaveBeenCalledWith(expect.objectContaining({
    name: '新数据源', method: 'GET', request_template: ''
  }))
})
