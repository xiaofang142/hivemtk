import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { h } from 'vue'
import { createPinia } from 'pinia'
import ElementPlus, { ElMessage } from 'element-plus'
import { createI18n } from 'vue-i18n'
import { usePermissionStore } from '@/stores/permission'
import { useUserStore } from '@/stores/user'
import agentJourney from '@/i18n/locales/agentJourney.zh.json'
import zh from '@/i18n/locales/zh.json'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({ createAgent: vi.fn(), updateAgent: vi.fn(), getAgent: vi.fn(), findAgentByCode: vi.fn(), testAgent: vi.fn() }))
const route = vi.hoisted(() => ({ path: '/aiAgent/create', params: {} }))
const push = vi.hoisted(() => vi.fn())
const llmRoutingApi = vi.hoisted(() => ({ getModelList: vi.fn() }))
vi.mock('vue-router', () => ({ useRoute: () => route, useRouter: () => ({ push }) }))
vi.mock('@/api/aiAgent.js', () => api)
vi.mock('@/api/llmRouting', () => ({ LlmRoutingApi: llmRoutingApi }))
vi.mock('@/api/ragProductConfig', () => ({ ragProductConfigAPI: { getRagProducts: async () => ({ list: [] }) } }))
vi.mock('@/api/sopAgent.js', () => ({ sopApi: { list: async () => ({ list: [] }) } }))
vi.mock('@/api/scriptTemplate.js', () => ({ getScriptTemplateList: async () => ({ list: [] }) }))
vi.mock('@/api/faq', () => ({ faqApi: {} }))
vi.mock('@/api/sopTemplate', () => ({ sopTemplateApi: {} }))
vi.mock('@/api/knowledgeBase', () => ({ listByType: async () => ({ list: [] }) }))
vi.mock('@/api/agentKBBinding', () => ({ listByAgent: async () => [], replaceAgentKBs: async () => ({}) }))
vi.mock('@/api/assetBundle', () => ({ listBundles: async () => ({ list: [] }) }))
vi.mock('@/api/assetMarket', () => ({ listLocalAssets: async () => ({ list: [] }) }))
vi.mock('@/i18n', () => ({ default: { global: { t: (key) => key } } }))
import Edit from '@/views/aiAgent/Edit.vue'
import { LlmRoutingApi } from '@/api/llmRouting'

const SelectStub = {
  props: {
    modelValue: [String, Number, Array],
    placeholder: String,
    filterable: Boolean,
    defaultFirstOption: Boolean
  },
  emits: ['update:modelValue'],
  setup(props, { emit, slots }) {
    return () => h('select', {
      'aria-label': props.placeholder,
      value: props.modelValue,
      onChange: event => emit('update:modelValue', event.target.value)
    }, slots.default?.())
  }
}
const OptionStub = {
  props: { value: [String, Number], label: String, disabled: Boolean },
  setup: props => () => h('option', { value: props.value, disabled: props.disabled }, props.label)
}
const TreeSelectStub = {
  props: { modelValue: { type: [Array, String, Number], default: () => [] } },
  emits: ['update:modelValue'],
  setup: () => () => h('div', { 'data-tree-select': true })
}

let wrapper
const record = (mode) => ({ id: 7, agent_code: 'mode-test', name: '模式验收', persona: '受控人设', agent_type: 'sales', agent_mode: mode, llm_model: 'historical-model' })
const form = () => wrapper.findComponent({ name: 'ElForm' }).props('model')
async function open(mode) {
  route.params = mode ? { id: '7' } : {}
  route.path = mode ? '/aiAgent/edit/7' : '/aiAgent/create'
  api.getAgent.mockResolvedValue(record(mode))
  const pinia = createPinia()
  useUserStore(pinia).setUserInfo({ role: 'admin' })
  const permission = usePermissionStore(pinia)
  permission.menusLoaded = true
  permission.menus = [{ key: 'aiAgentList', path: '/aiAgent/list' }, { key: 'aiAgentCreate', path: '/aiAgent/create' }]
  wrapper = mount(Edit, {
    attachTo: document.body,
    global: {
      plugins: [pinia, ElementPlus, createI18n({ legacy: false, locale: 'zh', messages: { zh: { ...zh, agentJourney } }, missingWarn: false, fallbackWarn: false })],
      stubs: { ElSelect: SelectStub, ElOption: OptionStub, ElTreeSelect: TreeSelectStub }
    },
  })
  await settle(wrapper)
  if (!mode) Object.assign(form(), record('passive'), { id: undefined })
}
async function save() {
  const button = wrapper.get('[data-testid="agent-save"]')
  expect(button).toBeTruthy()
  await button.trigger('click')
  await settle(wrapper)
}
beforeEach(() => {
  vi.clearAllMocks()
  api.findAgentByCode.mockResolvedValue(null)
  LlmRoutingApi.getModelList.mockImplementation(async params => params?.purpose === 'agent' ? [
    { model: 'enabled-model', display_name: 'Enabled model', enabled: true },
    { model: 'disabled-model', display_name: 'Disabled model', enabled: false }
  ] : [])
  api.createAgent.mockImplementation(async (data) => { api.getAgent.mockResolvedValue({ ...data, id: 7 }); return { id: 7 } })
  api.updateAgent.mockImplementation(async (id, data) => { api.getAgent.mockResolvedValue({ ...data, id: Number(id) }); return { id: Number(id) } })
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
})
afterEach(() => { wrapper?.unmount(); wrapper = null; vi.restoreAllMocks(); document.body.replaceChildren() })

describe('智能体模式保存契约', () => {
  it('模型选择只展示启用模型，并将当前不可用模型保留为只读历史值', async () => {
    await open('passive')
    const modelItem = wrapper.findAll('.el-form-item').find(item => item.text().includes('LLM模型'))
    const modelSelect = modelItem.get('select[aria-label="选择已启用的模型"]')
    const options = modelSelect.findAll('option')

    expect(LlmRoutingApi.getModelList).toHaveBeenCalled()
    expect(modelSelect.element.value).toBe('historical-model')
    expect(options.map(option => option.element.value)).toEqual(expect.arrayContaining(['enabled-model', 'historical-model']))
    expect(options.find(option => option.element.value === 'enabled-model').text()).toBe('enabled-model（Enabled model）')
    expect(options.find(option => option.element.value === 'historical-model').attributes('disabled')).toBeDefined()
    expect(options.map(option => option.element.value)).not.toContain('disabled-model')
    expect(options.map(option => option.element.value)).not.toContain('gpt-4o')
  })

  it.each(['active', 'passive'])('创建传递 %s，并可重载回显', async (mode) => {
    await open()
    form().agent_mode = mode
    await save()
    expect(api.createAgent).toHaveBeenCalledWith(expect.objectContaining({ agent_mode: mode }))
    expect(ElMessage.success).toHaveBeenCalled()
    wrapper.unmount()
    await open(mode)
    expect(form().agent_mode).toBe(mode)
  })
  it.each([['active', 'passive'], ['passive', 'active']])('修改 %s 为 %s', async (from, to) => {
    await open(from)
    expect(form().agent_mode).toBe(from)
    form().agent_mode = to
    await save()
    expect(api.updateAgent).toHaveBeenCalledWith('7', expect.objectContaining({ agent_mode: to }))
    wrapper.unmount()
    await open(to)
    expect(form().agent_mode).toBe(to)
  })
  it.each(['create', 'update'])('%s 保存拒绝时不提示成功、不跳转且保留模式', async (operation) => {
    await open(operation === 'update' ? 'passive' : undefined)
    form().agent_mode = 'active'
    api[operation === 'update' ? 'updateAgent' : 'createAgent'].mockRejectedValueOnce(new Error('受控写入拒绝'))
    await save()
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(push).not.toHaveBeenCalled()
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('受控写入拒绝'))
    expect(form().agent_mode).toBe('active')
  })
})
