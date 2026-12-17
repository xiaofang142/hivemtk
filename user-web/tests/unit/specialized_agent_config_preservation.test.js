import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { h } from 'vue'
import ElementPlus from 'element-plus'
import LeadMiningAgents from '@/views/leads/MiningAgents.vue'
import ProfileAgents from '@/views/customer360/ProfileAgents.vue'
import { leadMiningAgentApi } from '@/api/leadMiningAgent'
import { customerProfileAgentApi } from '@/api/customerProfileAgent'
import { channelAccountApi } from '@/api/channelAccount'
import { LlmRoutingApi } from '@/api/llmRouting'
import { settle, settleBody } from './settle-helper'

vi.mock('@/api/leadMiningAgent', () => ({ leadMiningAgentApi: {
  listAgents: vi.fn(), updateAgent: vi.fn(), createAgent: vi.fn(), deleteAgent: vi.fn()
} }))
vi.mock('@/api/customerProfileAgent', () => ({ customerProfileAgentApi: {
  listAgents: vi.fn(), updateAgent: vi.fn(), createAgent: vi.fn(), deleteAgent: vi.fn()
} }))
vi.mock('@/api/channelAccount', () => ({ channelAccountApi: { listAccounts: vi.fn() } }))
vi.mock('@/api/llmRouting', () => ({ LlmRoutingApi: { getModelList: vi.fn() } }))

const SelectStub = {
  props: {
    modelValue: [String, Number],
    placeholder: String,
    allowCreate: { type: Boolean, default: false },
    filterable: Boolean
  },
  emits: ['update:modelValue'],
  setup(props, { emit, slots }) {
    return () => h('select', {
      'aria-label': props.placeholder,
      'data-allow-create': String(props.allowCreate),
      value: props.modelValue,
      onChange: event => emit('update:modelValue', event.target.value)
    }, slots.default?.())
  }
}
const OptionStub = {
  props: { value: [String, Number], label: String },
  setup: props => () => h('option', { value: props.value }, props.label)
}

const leadRecord = {
  id: 21, name: '待优化线索', description: '说明', agent_mode: 'active', avatar: 'legacy-avatar',
  greeting: 'legacy greeting', llm_model: 'retired-model', status: 1,
  keywords: [], semantic_keywords: [], rule_enabled: true
}
const profileRecord = {
  id: 31, name: '待优化画像', description: '说明', agent_mode: 'passive', avatar: 'legacy-avatar',
  greeting: 'legacy greeting', llm_model: 'retired-model', status: 1,
  tag_pool: [], keywords: [], semantic_keywords: [], rule_enabled: true
}
const modelCatalog = [
  { model: 'enabled-model', display_name: '当前可用', enabled: true },
  { model: 'disabled-model', display_name: '已停用', enabled: false }
]

const mountPage = component => mount(component, {
  attachTo: document.body,
  global: { plugins: [ElementPlus], stubs: { ElSelect: SelectStub, ElOption: OptionStub, ProfileTagSuggestions: true } }
})

async function openEdit(wrapper) {
  await settle(wrapper)
  const editButton = wrapper.findAll('button').find(button => button.text().trim() === '编辑')
  expect(editButton).toBeTruthy()
  await editButton.trigger('click')
  await settleBody()
}

beforeEach(() => {
  vi.clearAllMocks()
  leadMiningAgentApi.listAgents.mockResolvedValue({ list: [leadRecord] })
  leadMiningAgentApi.updateAgent.mockResolvedValue({})
  customerProfileAgentApi.listAgents.mockResolvedValue({ list: [profileRecord] })
  customerProfileAgentApi.updateAgent.mockResolvedValue({})
  channelAccountApi.listAccounts.mockResolvedValue({ list: [] })
  LlmRoutingApi.getModelList.mockImplementation(async params => params?.purpose === 'agent' ? modelCatalog : [])
})

afterEach(() => {
  document.body.replaceChildren()
})

describe.each([
  ['线索发现', LeadMiningAgents, leadMiningAgentApi, leadRecord],
  ['客户画像', ProfileAgents, customerProfileAgentApi, profileRecord]
])('%s智能体配置保留', (_kind, component, api, record) => {
  it('只提供启用模型与当前历史模型，并隐藏无效模式选项', async () => {
    const wrapper = mountPage(component)
    try {
      await openEdit(wrapper)
      const modelSelect = wrapper.get('select[aria-label="选择模型"]')
      const modelOptions = modelSelect.findAll('option').map(option => option.element.value)

      expect(modelSelect.attributes('data-allow-create')).toBe('false')
      expect(modelOptions).toContain('enabled-model')
      expect(modelOptions).toContain('retired-model')
      expect(modelOptions).not.toContain('disabled-model')
      expect(wrapper.get('.el-dialog').text()).not.toContain('模式')
    } finally {
      wrapper.unmount()
    }
  })

  it('编辑后保留历史模式、模型、头像与问候语', async () => {
    const wrapper = mountPage(component)
    try {
      await openEdit(wrapper)
      const saveButton = wrapper.findAll('button').find(button => button.text().trim() === '保存')
      await saveButton.trigger('click')
      await settleBody()

      expect(api.updateAgent).toHaveBeenCalledWith(record.id, expect.objectContaining({
        agent_mode: record.agent_mode,
        llm_model: record.llm_model,
        avatar: record.avatar,
        greeting: record.greeting
      }))
    } finally {
      wrapper.unmount()
    }
  })
})
