import { afterEach, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createI18n } from 'vue-i18n'
import ExternalImport from '@/views/KnowledgeWorkspace/ExternalImport.vue'
import { knowledgeMerchantAPI } from '@/api/knowledgeMerchant'
import { settle } from './settle-helper'

vi.mock('@/api/knowledgeMerchant', () => ({
  knowledgeMerchantAPI: { listExternalJobs: async () => ({ items: [] }), externalImport: vi.fn() }
}))
vi.mock('@/api/ragProductConfig', () => ({ ragProductConfigAPI: { listProducts: async () => [] } }))
vi.mock('@/i18n', () => ({ default: { global: { t: key => key } } }))

let wrapper
afterEach(() => wrapper?.unmount())

it('只在能填写文档数据的通用 JSON 模式提供载入模板', async () => {
  const i18n = createI18n({ legacy: false, missingWarn: false, fallbackWarn: false })
  wrapper = mount(ExternalImport, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
  const templateButton = () => wrapper.findAll('button').find(button => button.text() === '载入模板')
  await templateButton().trigger('click')
  expect(JSON.parse(wrapper.get('textarea').element.value).map(item => item.title)).toEqual(['退款流程', '保修政策'])
  await wrapper.get('input[value="feishu"]').setValue()
  expect(wrapper.text()).toContain('飞书 DocID')
  expect(templateButton()).toBeUndefined()
  await wrapper.get('input[value="notion"]').setValue()
  expect(wrapper.text()).toContain('Notion PageID')
  expect(templateButton()).toBeUndefined()
  await wrapper.get('input[value="custom"]').setValue()
  expect(templateButton()).toBeDefined()
  expect(wrapper.get('textarea').element.value).toBe('')
  expect(knowledgeMerchantAPI.externalImport).not.toHaveBeenCalled()
})
