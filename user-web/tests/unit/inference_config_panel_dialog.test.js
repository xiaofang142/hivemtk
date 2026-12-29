import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createI18n } from 'vue-i18n'
import modelJourney from '@/i18n/locales/modelJourney.zh.json'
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
  version: 'opened-version',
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

let wrapper

beforeEach(() => {
  api.getTenantEmbeddingConfig.mockResolvedValue({ data: sanitizedConfig() })
  api.getTenantRerankConfig.mockResolvedValue(sanitizedConfig())
  api.getRerankPlatformProviders.mockResolvedValue([])
  api.updateTenantRerankConfig.mockResolvedValue({})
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

const mountPanel = async (kind = 'embedding') => {
  const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh: { modelJourney } } })
  wrapper = mount(InferenceConfigPanel, {
    props: { kind }, attachTo: document.body, global: { plugins: [ElementPlus, i18n] }
  })
  await settle(wrapper)
}

const enterValue = async (input, value) => {
  input.value = value
  input.dispatchEvent(new Event('input', { bubbles: true }))
  await settleBody()
}

const password = () => document.body.querySelector('.el-dialog input[type=password]')

describe('InferenceConfigPanel 列表与编辑弹窗', () => {
  it('按行编辑仅取脱敏配置，更换前不显示输入，取消后丢弃草稿', async () => {
    await mountPanel()

    expect(wrapper.find('.config-form').exists()).toBe(false)
    expect(wrapper.findAll('.el-table__row')).toHaveLength(2)
    expect(wrapper.findAll('.el-table__row')[1].text()).toContain('bge-large-2')

    await clickRowEdit(1)
    expect(api.getTenantEmbeddingConfig.mock.calls).toEqual([[], []])
    expect(document.body.querySelectorAll('.el-dialog .account-card')).toHaveLength(1)
    expect(document.body.textContent).toContain('账号 2')
    expect(password()).toBeNull()
    expect(document.querySelector('.el-dialog details').open).toBe(false)
    const modelInput = findInput('如 text-embedding')
    expect(modelInput.value).toBe('bge-large-2')

    await enterValue(modelInput, 'unsaved-model')
    findButton('更换密钥').click()
    await settleBody()
    expect(password().value).toBe('')
    await enterValue(password(), 'unsaved')

    expect(wrapper.findAll('.el-table__row')[1].text()).toContain('bge-large-2')
    expect(wrapper.findAll('.el-table__row')[1].text()).not.toContain('unsaved-model')

    findButton('取消').click()
    await settleBody()

    await clickRowEdit(1)
    expect(findInput('如 text-embedding').value).toBe('bge-large-2')
    expect(password()).toBeNull()
    expect(api.updateTenantEmbeddingConfig).not.toHaveBeenCalled()
  })

  it('等待无密钥详情后打开，读取到行顺序变化时要求重新选择', async () => {
    await mountPanel()
    let resolveDetail
    api.getTenantEmbeddingConfig.mockReturnValueOnce(new Promise(resolve => { resolveDetail = resolve }))

    const editButton = wrapper.findAll('.el-table__row')[1].find('button')
    await editButton.trigger('click')
    await settleBody()
    expect(document.body.querySelector('.el-dialog')).toBeNull()
    expect(editButton.classes()).toContain('is-loading')

    const changed = sanitizedConfig()
    changed.accounts.reverse()
    resolveDetail({ data: changed })
    await settleBody()
    expect(document.body.querySelector('.el-dialog')).toBeNull()
    expect(document.body.textContent).toContain('重新选择')
    expect(wrapper.findAll('.el-table__row')[1].find('button').classes()).not.toContain('is-loading')
  })

  it('行编辑移除当前账号后保持弹窗展示剩余账号，并可保存移除结果', async () => {
    await mountPanel()

    await clickRowEdit(0)
    expect(document.body.textContent).toContain('账号 1')
    expect(password()).toBeNull()

    findButton('移除账号').click()
    await settleBody()
    const dialog = document.body.querySelector('.el-dialog')
    expect(dialog).not.toBeNull()
    expect(findInput('如 text-embedding').value).toBe('bge-large-2')
    expect(password()).toBeNull()

    findButton('保存配置').click()
    await settleBody()
    expect(api.updateTenantEmbeddingConfig).toHaveBeenCalledTimes(1)
    const payload = api.updateTenantEmbeddingConfig.mock.calls[0][0]
    expect(payload.accounts).toHaveLength(1)
    expect(payload.accounts[0].base_url).toBe('https://embed.example/v2')
    expect(payload.accounts[0].model).toBe('bge-large-2')
    expect(payload.accounts[0].api_key).toBe('')
  })

  it('Rerank 换地址不自动沿用密钥，显式更换只影响该行', async () => {
    await mountPanel('rerank')
    await clickRowEdit(1)
    expect(api.getTenantRerankConfig.mock.calls).toEqual([[], []])
    await enterValue(findInput('API BaseURL'), 'https://replacement.example/v1')
    findButton('保存配置').click()
    await settleBody()
    expect(api.updateTenantRerankConfig).not.toHaveBeenCalled()
    findButton('更换密钥').click()
    await settleBody()
    await enterValue(password(), 'replacement')
    findButton('保存配置').click()
    await settleBody()
    expect(api.updateTenantRerankConfig.mock.calls[0][0]).toMatchObject({ api_key: '', accounts: [{ api_key: '' }, { api_key: 'replacement' }] })
  })

  it('同端点多账号移除首行后阻止错配', async () => {
    const config = sanitizedConfig()
    config.accounts[1] = { ...config.accounts[0], qps: 12 }
    api.getTenantEmbeddingConfig.mockResolvedValue(config)
    await mountPanel()
    await clickRowEdit(0)
    findButton('移除账号').click()
    await settleBody()
    findButton('保存配置').click()
    await settleBody()
    expect(api.updateTenantEmbeddingConfig).not.toHaveBeenCalled()
    expect(document.querySelector('.el-dialog').textContent).toContain('无法确认')
  })

  it('旧版单账号保存仍只传顶层，保留向量维度和协议', async () => {
    api.getTenantEmbeddingConfig.mockResolvedValue({ enabled: true, ...sanitizedConfig().accounts[0] })
    await mountPanel()
    await clickRowEdit(0)
    findButton('保存配置').click()
    await settleBody()
    const payload = api.updateTenantEmbeddingConfig.mock.calls[0][0]
    expect(payload).not.toHaveProperty('accounts')
    expect(payload).toMatchObject({ api_key: '', dimensions: 1024, protocol: 'openai', model: 'bge-large' })
  })

  it('详情读取失败时提示重试且不打开空白弹窗', async () => {
    await mountPanel()
    api.getTenantEmbeddingConfig.mockRejectedValueOnce(new Error('boom'))

    const editButton = wrapper.findAll('.el-table__row')[1].find('button')
    await editButton.trigger('click')
    await settleBody()
    expect(document.body.querySelector('.el-dialog')).toBeNull()
    expect(editButton.classes()).not.toContain('is-loading')
    expect(document.body.textContent).toContain('加载模型配置失败')
  })
})

it.each(['embedding', 'rerank'])('M1 %s 切换平台确认整组影响', async kind => {
  const update = kind === 'embedding' ? api.updateTenantEmbeddingConfig : api.updateTenantRerankConfig
  const { ElMessageBox } = await import('element-plus')
  const confirm = vi.spyOn(ElMessageBox, 'confirm').mockRejectedValue('cancel')
  try {
    const providers = kind === 'embedding' ? api.getEmbeddingPlatformProviders : api.getRerankPlatformProviders
    providers.mockResolvedValue([{ provider_name: 'example', model: 'model-c', protocol: 'openai' }])
    await mountPanel(kind)
    await clickRowEdit(1)
    wrapper.getComponent({ name: 'ElRadioGroup' }).vm.$emit('update:modelValue', 'platform')
    await settleBody()
    wrapper.getComponent({ name: 'ElSelect' }).vm.$emit('update:modelValue', 'example||model-c')
    await settleBody()
    findButton('保存配置').click()
    await settleBody()
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining('2'), expect.any(String), expect.any(Object))
    expect(update).not.toHaveBeenCalled()
    confirm.mockResolvedValueOnce('confirm')
    findButton('保存配置').click()
    await settleBody()
    expect(update).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ source: 'platform', provider_name: 'example', accounts: [] }))
  } finally { confirm.mockRestore() }
})

it('编辑期间其他行配置已改变时不覆盖', async () => {
  await mountPanel()
  await clickRowEdit(0)
  const latest = sanitizedConfig()
  latest.accounts[1].qps = 23
  api.getTenantEmbeddingConfig.mockResolvedValueOnce(latest)
  findButton('保存配置').click()
  await settleBody()
  expect(api.updateTenantEmbeddingConfig).not.toHaveBeenCalled()
  expect(findButton('保存配置')).toBeTruthy()
})

it('M2 使用最新未编辑参数', async () => {
  await mountPanel()
  const latest = sanitizedConfig()
  latest.accounts[1].qps = 12
  api.getTenantEmbeddingConfig.mockResolvedValue(latest)
  await clickRowEdit(0)
  findButton('保存配置').click()
  await settleBody()
  expect(api.updateTenantEmbeddingConfig.mock.calls[0][0].accounts[1].qps).toBe(12)
})

it.each(['embedding', 'rerank'])('%s 仅密钥轮换也会阻止过期提交', async kind => {
  const get = kind === 'embedding' ? api.getTenantEmbeddingConfig : api.getTenantRerankConfig
  const update = kind === 'embedding' ? api.updateTenantEmbeddingConfig : api.updateTenantRerankConfig
  await mountPanel(kind)
  await clickRowEdit(0)
  get.mockResolvedValueOnce({ ...sanitizedConfig(), version: 'rotated' })
  findButton('保存配置').click()
  await settleBody()
  expect(update).not.toHaveBeenCalled()
  expect(findButton('保存配置')).toBeTruthy()
  expect(document.body.textContent).toContain('配置已变化，请重新选择账号。')
})

it.each(['embedding', 'rerank'])('%s 以打开时版本保存，冲突保留草稿', async kind => {
  const update = kind === 'embedding' ? api.updateTenantEmbeddingConfig : api.updateTenantRerankConfig
  update.mockRejectedValueOnce({ response: { status: 409 } })
  await mountPanel(kind)
  await clickRowEdit(0)
  findButton('更换密钥').click()
  await settleBody()
  await enterValue(password(), 'draft-replacement')
  findButton('保存配置').click()
  await settleBody()
  expect(update).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ expected_version: 'opened-version' }))
  expect(document.body.textContent).toContain('配置已变化，请重新选择账号。')
  expect(document.body.textContent).not.toContain('保存模型配置失败，请重试。')
  expect(password().value).toBe('draft-replacement')
  await wrapper.vm.load()
  await settleBody()
  expect(password().value).toBe('draft-replacement')
})
