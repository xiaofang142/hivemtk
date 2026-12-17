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

const sanitizedConfig = () => ({
  enabled: true,
  source: '',
  model: '',
  protocol: '',
  base_url: 'https://embed.example/v1',
  accounts: [
    {
      base_url: 'https://embed.example/v1',
      api_key_set: true,
      model: 'bge-large',
      protocol: 'openai',
      dimensions: 1024,
      qps: 0
    },
    {
      base_url: 'https://embed.example/v2',
      api_key_set: true,
      model: 'bge-large-2',
      protocol: 'openai',
      dimensions: 1024,
      qps: 0
    }
  ]
})

const revealedConfig = () => {
  const data = sanitizedConfig()
  data.accounts[0].api_key = 'sk-saved-1'
  data.accounts[1].api_key = 'sk-saved-2'
  return data
}

let wrapper

beforeEach(() => {
  api.getTenantEmbeddingConfig.mockImplementation(async (params) => ({
    data: params?.include_api_key === 1 ? revealedConfig() : sanitizedConfig()
  }))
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

const clickRowEdit = async (rowIndex) => {
  await wrapper.findAll('.el-table__row')[rowIndex].find('button').trigger('click')
  await settleBody()
}

describe('InferenceConfigPanel 列表与编辑弹窗', () => {
  it('按行编辑只展示选中账号并回显已保存 API Key，取消后恢复原值', async () => {
    wrapper = mount(InferenceConfigPanel, {
      props: { kind: 'embedding' },
      attachTo: document.body,
      global: { plugins: [ElementPlus] }
    })
    await settle(wrapper)
    await settleBody()

    expect(wrapper.find('.config-form').exists()).toBe(false)
    expect(wrapper.findAll('.el-table__row')).toHaveLength(2)
    expect(wrapper.findAll('.el-table__row')[1].text()).toContain('bge-large-2')

    await clickRowEdit(1)
    expect(api.getTenantEmbeddingConfig).toHaveBeenLastCalledWith({ include_api_key: 1 })
    expect(document.body.querySelectorAll('.el-dialog .account-card')).toHaveLength(1)
    expect(document.body.textContent).toContain('账号 2')
    expect(findInput('请输入 API Key').value).toBe('sk-saved-2')
    const modelInput = findInput('如 text-embedding')
    expect(modelInput.value).toBe('bge-large-2')

    modelInput.value = 'unsaved-model'
    modelInput.dispatchEvent(new Event('input', { bubbles: true }))
    findInput('请输入 API Key').value = 'sk-unsaved'
    findInput('请输入 API Key').dispatchEvent(new Event('input', { bubbles: true }))
    await settleBody()

    expect(wrapper.findAll('.el-table__row')[1].text()).toContain('bge-large-2')
    expect(wrapper.findAll('.el-table__row')[1].text()).not.toContain('unsaved-model')

    findButton('取消').click()
    await settleBody()

    await clickRowEdit(1)
    expect(findInput('如 text-embedding').value).toBe('bge-large-2')
    expect(findInput('请输入 API Key').value).toBe('sk-saved-2')
  })

  it('弹窗等待 API Key 读取完成后再打开，避免先展示空白密钥', async () => {
    let resolveReveal
    const revealPromise = new Promise(resolve => { resolveReveal = resolve })
    api.getTenantEmbeddingConfig.mockImplementation((params) => {
      if (params?.include_api_key === 1) return revealPromise
      return Promise.resolve({ data: sanitizedConfig() })
    })
    wrapper = mount(InferenceConfigPanel, {
      props: { kind: 'embedding' },
      attachTo: document.body,
      global: { plugins: [ElementPlus] }
    })
    await settle(wrapper)
    await settleBody()

    const editButton = wrapper.findAll('.el-table__row')[1].find('button')
    await editButton.trigger('click')
    await settleBody()
    expect(document.body.querySelector('.el-dialog')).toBeNull()
    expect(editButton.classes()).toContain('is-loading')

    resolveReveal({ data: revealedConfig() })
    await settleBody()
    expect(findInput('请输入 API Key').value).toBe('sk-saved-2')
    expect(wrapper.findAll('.el-table__row')[1].find('button').classes()).not.toContain('is-loading')
  })

  it('行编辑移除当前账号后保持弹窗展示剩余账号，并可保存移除结果', async () => {
    wrapper = mount(InferenceConfigPanel, {
      props: { kind: 'embedding' },
      attachTo: document.body,
      global: { plugins: [ElementPlus] }
    })
    await settle(wrapper)
    await settleBody()

    await clickRowEdit(0)
    expect(document.body.textContent).toContain('账号 1')
    expect(findInput('请输入 API Key').value).toBe('sk-saved-1')

    findButton('移除账号').click()
    await settleBody()
    const dialog = document.body.querySelector('.el-dialog')
    expect(dialog).not.toBeNull()
    expect(findInput('如 text-embedding').value).toBe('bge-large-2')
    expect(findInput('请输入 API Key').value).toBe('sk-saved-2')

    findButton('保存配置').click()
    await settleBody()
    expect(api.updateTenantEmbeddingConfig).toHaveBeenCalledTimes(1)
    const payload = api.updateTenantEmbeddingConfig.mock.calls[0][0]
    expect(payload.accounts).toHaveLength(1)
    expect(payload.accounts[0].base_url).toBe('https://embed.example/v2')
    expect(payload.accounts[0].model).toBe('bge-large-2')
    expect(payload.accounts[0].api_key).toBe('sk-saved-2')
  })

  it('API Key 读取失败时提示重试且不打开空白弹窗', async () => {
    api.getTenantEmbeddingConfig.mockImplementation((params) => {
      if (params?.include_api_key === 1) return Promise.reject(new Error('boom'))
      return Promise.resolve({ data: sanitizedConfig() })
    })
    wrapper = mount(InferenceConfigPanel, {
      props: { kind: 'embedding' },
      attachTo: document.body,
      global: { plugins: [ElementPlus] }
    })
    await settle(wrapper)
    await settleBody()

    const editButton = wrapper.findAll('.el-table__row')[1].find('button')
    await editButton.trigger('click')
    await settleBody()
    expect(document.body.querySelector('.el-dialog')).toBeNull()
    expect(editButton.classes()).not.toContain('is-loading')
    expect(document.body.textContent).toContain('API Key 读取失败，请稍后重试')
  })
})
