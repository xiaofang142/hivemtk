import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import InferenceConfigPanel from '@/views/llmRouting/InferenceConfigPanel.vue'
import { settle, settleBody } from './settle-helper'

const api = vi.hoisted(() => ({
  getTenantEmbeddingConfig: vi.fn(),
  updateTenantEmbeddingConfig: vi.fn(),
  getEmbeddingPlatformProviders: vi.fn(),
  getTenantRerankConfig: vi.fn(),
  updateTenantRerankConfig: vi.fn(),
  getRerankPlatformProviders: vi.fn()
}))
vi.mock('@/api/llmRouting.js', () => ({ LlmRoutingApi: api }))

let wrapper

beforeEach(() => {
  api.getTenantEmbeddingConfig.mockResolvedValue({
    data: {
      enabled: true,
      source: '',
      model: '',
      protocol: '',
      base_url: 'https://embed.example/v1',
      accounts: [{
        base_url: 'https://embed.example/v1',
        api_key_set: true,
        model: 'bge-large',
        protocol: 'openai',
        dimensions: 1024,
        qps: 0
      }]
    }
  })
  api.getEmbeddingPlatformProviders.mockResolvedValue([])
  api.updateTenantEmbeddingConfig.mockResolvedValue({ message: '保存成功' })
})

afterEach(() => {
  wrapper?.unmount()
  document.body.innerHTML = ''
  vi.clearAllMocks()
})

const findButton = (label) =>
  Array.from(document.body.querySelectorAll('.el-dialog button')).find(button => (button.textContent || '').trim() === label)

const findInput = (placeholder) =>
  Array.from(document.body.querySelectorAll('.el-dialog input')).find(input => (input.getAttribute('placeholder') || '').includes(placeholder))

const openDialog = async () => {
  await wrapper.find('.el-table__row button').trigger('click')
  await settleBody()
}

describe('InferenceConfigPanel 列表与编辑弹窗', () => {
  it('未保存编辑不影响列表，取消后再次编辑恢复已保存配置并清空未保存密钥', async () => {
    wrapper = mount(InferenceConfigPanel, {
      props: { kind: 'embedding' },
      attachTo: document.body,
      global: { plugins: [ElementPlus] }
    })
    await settle(wrapper)

    expect(wrapper.find('.config-form').exists()).toBe(false)
    expect(wrapper.findAll('.el-table__row')).toHaveLength(1)
    expect(wrapper.find('.el-table__row').text()).toContain('bge-large')
    expect(wrapper.find('.el-table__row').text()).toContain('已设置')

    await openDialog()
    const modelInput = findInput('如 text-embedding')
    const apiKeyInput = findInput('留空保持不变')
    expect(modelInput).toBeTruthy()
    expect(apiKeyInput).toBeTruthy()

    modelInput.value = 'unsaved-model'
    modelInput.dispatchEvent(new Event('input', { bubbles: true }))
    apiKeyInput.value = 'sk-unsaved'
    apiKeyInput.dispatchEvent(new Event('input', { bubbles: true }))
    await settleBody()

    expect(wrapper.find('.el-table__row').text()).toContain('bge-large')
    expect(wrapper.find('.el-table__row').text()).not.toContain('unsaved-model')

    findButton('取消').click()
    await settleBody()

    await openDialog()
    expect(findInput('如 text-embedding').value).toBe('bge-large')
    expect(findInput('留空保持不变').value).toBe('')
  })
})
