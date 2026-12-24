import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { h } from 'vue'
import { createPinia } from 'pinia'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import AccountManage from '@/views/channels/account-manage.vue'
import channelAccountApi from '@/api/channelAccount'
import channelCatalogApi from '@/api/channelCatalog'
import { listAgents } from '@/api/aiAgent'
import { listSystemUsers } from '@/api/systemUser'
import { customerProfileAgentApi } from '@/api/customerProfileAgent'
import { settle } from './settle-helper'

vi.mock('@/api/channelAccount', () => ({ default: {
  listChannels: vi.fn(), getAccount: vi.fn(), listLeadMiningAgents: vi.fn(), updateAccount: vi.fn(), createAccount: vi.fn()
} }))
vi.mock('@/api/channelCatalog', () => ({ default: {
  catalog: vi.fn(), managedAccounts: vi.fn()
} }))
vi.mock('@/api/channelGroup', () => ({ listChannelGroupOptions: vi.fn().mockResolvedValue({ list: [{ group_code: 'sagex', name: 'SageX' }, { group_code: 'relay_inbound', name: '入站中继' }, { group_code: 'relay_direct', name: '直连发送' }, { group_code: 'relay_api', name: '接口中继' }, { group_code: 'custom', name: '通用回调' }] }) }))
vi.mock('@/api/aiAgent', () => ({ listAgents: vi.fn() }))
vi.mock('@/api/customerProfileAgent', () => ({ customerProfileAgentApi: { listAgents: vi.fn() } }))
vi.mock('@/api/systemUser', () => ({ listSystemUsers: vi.fn().mockResolvedValue({ list: [] }) }))

vi.mock('@/api/supplyChain', () => ({
  listSupplyChainAgents: vi.fn().mockResolvedValue([]),
  listSupplyChainBindings: vi.fn().mockResolvedValue([]),
  saveSupplyChainAccountBinding: vi.fn().mockResolvedValue({})
}))


const agents = [
  { id: 41, name: '销售回复', agent_type: 'sales' },
  { id: 42, name: '客服回复', agent_type: 'customer_service' },
  { id: 43, name: '混合回复', agent_type: 'hybrid' },
  { id: 63, name: '线索分析', agent_type: 'lead_mining' },
  { id: 67, name: '客户画像', agent_type: 'customer_profile' },
  { id: 68, name: '未知类型', agent_type: 'future_type' },
  { id: 69, name: '空类型', agent_type: '' },
  { id: 70, name: '缺失类型' },
  { id: 71, name: '营销类型', agent_type: 'marketing' },
  { id: 72, name: '支持类型', agent_type: 'support' }
]
const account = {
  id: 10, channel_id: 2, group_code: 'sagex', name: '客服账号', status: 1, self_identify_name: '客服',
  auto_reply_agent_id: 41, lead_mining_agent_id: 63, customer_profile_agent_id: 67
}
const AgentSelect = {
  props: { modelValue: [String, Number, Array], placeholder: String, multiple: Boolean },
  emits: ['update:modelValue'],
  setup(props, { emit, slots }) {
    return () => h('select', {
      'aria-label': props.placeholder,
      value: props.modelValue,
      multiple: props.multiple,
      onChange: event => emit('update:modelValue', event.target.value ? Number(event.target.value) : null)
    }, [h('option', { value: '' }, props.placeholder), slots.default?.()])
  }
}
const AgentOption = {
  props: { value: [String, Number], label: String, disabled: Boolean },
  setup: props => () => h('option', { value: props.value, disabled: props.disabled }, props.label)
}
const mountPage = () => mount(AccountManage, {
  global: {
    plugins: [createPinia(), ElementPlus, i18n],
    stubs: { ElSelect: AgentSelect, ElOption: AgentOption, ChannelSelect: true }
  }
})
const clickButton = async (wrapper, text) => {
  await wrapper.findAll('button').find(button => button.text() === text).trigger('click')
  await settle(wrapper)
}

beforeEach(() => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  vi.spyOn(ElMessage, 'warning').mockImplementation(() => ({ close: vi.fn() }))
  channelCatalogApi.catalog.mockResolvedValue({ channels: [], accounts: [] })
  channelAccountApi.listChannels.mockResolvedValue({ list: [] })
  channelCatalogApi.managedAccounts.mockResolvedValue({ list: [account] })
  channelAccountApi.getAccount.mockResolvedValue({ ...account, owner_user_ids: [] })
  channelAccountApi.updateAccount.mockResolvedValue({})
  listAgents.mockResolvedValue({ list: agents })
  channelAccountApi.listLeadMiningAgents.mockResolvedValue({ list: agents })
  customerProfileAgentApi.listAgents.mockResolvedValue({ list: agents })
})

afterEach(() => {
  ElMessage.closeAll()
  vi.restoreAllMocks()
})

describe('渠道账号智能体类型边界', () => {
  it('回复列表异常时仍显示线索与画像选项并提示异常', async () => {
    listAgents.mockRejectedValueOnce(new Error('offline'))
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      expect(wrapper.get('select[aria-label="选择线索发现智能体"]').text()).toContain('线索分析')
      expect(wrapper.get('select[aria-label="选择客户画像智能体"]').text()).toContain('客户画像')
      expect(ElMessage.warning).toHaveBeenCalledWith(expect.stringContaining('回复'))
      await clickButton(wrapper, '保存')
      expect(channelAccountApi.updateAccount).not.toHaveBeenCalled()
    } finally { wrapper.unmount() }
  })

  it.each(['选择自动回复智能体', '选择线索发现智能体', '选择客户画像智能体'])('开启后清空%s时拦截保存', async placeholder => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      await wrapper.get(`select[aria-label="${placeholder}"]`).setValue('')
      await clickButton(wrapper, '保存')
      expect(channelAccountApi.updateAccount).not.toHaveBeenCalled()
      expect(ElMessage.warning).toHaveBeenCalledWith('请选择智能体')
    } finally { wrapper.unmount() }
  })

  it.each([
    ['auto_reply_agent_id', 'private-reply-enabled'],
    ['lead_mining_agent_id', 'group-lead-enabled'],
    ['customer_profile_agent_id', 'private-profile-enabled']
  ])('未绑定 %s 时不能单独开启消息策略', async (binding, policy) => {
    channelCatalogApi.managedAccounts.mockResolvedValueOnce({ list: [{ ...account, [binding]: null }] })
    channelAccountApi.getAccount.mockResolvedValueOnce({ ...account, [binding]: null })
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      await wrapper.get(`[data-testid="${policy}"]`).trigger('click')
      await clickButton(wrapper, '保存')
      expect(channelAccountApi.updateAccount).not.toHaveBeenCalled()
      expect(ElMessage.warning).toHaveBeenCalledWith('请选择智能体')
    } finally { wrapper.unmount() }
  })

  it.each([
    ['选择自动回复智能体', ['销售回复', '客服回复', '混合回复']],
    ['选择线索发现智能体', ['线索分析']],
    ['选择客户画像智能体', ['客户画像']]
  ])('%s 只提供对应类型', async (placeholder, expectedNames) => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      const options = wrapper.get(`select[aria-label="${placeholder}"]`).findAll('option')
      expect(options.filter(option => option.element.value).map(option => option.text())).toEqual(expectedNames)
    } finally { wrapper.unmount() }
  })

  it('直接数组响应仍按三类回复类型筛选', async () => {
    listAgents.mockResolvedValue(agents)
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      const options = wrapper.get('select[aria-label="选择自动回复智能体"]').findAll('option')
      expect(options.filter(option => option.element.value).map(option => option.text())).toEqual(['销售回复', '客服回复', '混合回复'])
    } finally { wrapper.unmount() }
  })

  it.each([
    ['auto_reply_agent_id', 67],
    ['lead_mining_agent_id', 41],
    ['customer_profile_agent_id', 63]
  ])('历史 %s 跨类型绑定必须更正后才能保存', async (binding, invalidAgentId) => {
    channelCatalogApi.managedAccounts.mockResolvedValue({ list: [{ ...account, [binding]: invalidAgentId }] })
    channelAccountApi.getAccount.mockResolvedValueOnce({ ...account, [binding]: invalidAgentId })
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      await clickButton(wrapper, '保存')
      expect(channelAccountApi.updateAccount).not.toHaveBeenCalled()
      expect(ElMessage.warning).toHaveBeenCalledWith(i18n.global.t('请选择智能体'))
      expect(wrapper.get('.el-dialog').isVisible()).toBe(true)
    } finally { wrapper.unmount() }
  })

  it.each([
    ['autoReplyOn', 'auto_reply_agent_id'],
    ['leadMiningOn', 'lead_mining_agent_id'],
    ['profileAgentOn', 'customer_profile_agent_id']
  ])('启用 %s 但未绑定智能体时阻止保存', async (toggle, binding) => {
    const unboundAccount = { ...account, [binding]: null }
    channelCatalogApi.managedAccounts.mockResolvedValue({ list: [unboundAccount] })
    channelAccountApi.getAccount.mockResolvedValue({ ...unboundAccount, owner_user_ids: [] })
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      wrapper.vm.form[toggle] = true
      await clickButton(wrapper, '保存')

      expect(channelAccountApi.updateAccount).not.toHaveBeenCalled()
      expect(ElMessage.warning).toHaveBeenCalledWith(i18n.global.t('请选择智能体'))
    } finally { wrapper.unmount() }
  })

  it('负责人列表翻到第 101 位员工，编辑保留历史收件人和授权', async () => {
    listSystemUsers.mockResolvedValueOnce({ list: Array.from({ length: 100 }, (_, i) => ({ id: i + 1 })), total: 101 })
      .mockResolvedValueOnce({ list: [{ id: 101, real_name: '末页员工' }], total: 101 })
    channelAccountApi.getAccount.mockResolvedValue({ ...account, owner_user_ids: ['legacy', '101'], data_scope: '{"visible_industries":[7]}' })
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      expect(listSystemUsers).toHaveBeenLastCalledWith({ page: 2, size: 100 })
      expect(wrapper.get('[data-testid="owner-user-select"] option[value="101"]').text()).toContain('末页员工')
      expect(wrapper.get('[data-testid="owner-user-select"] option[value="legacy"]').attributes('disabled')).toBeDefined()
      expect(wrapper.get('.el-dialog').text()).not.toContain('数据授权')
      await clickButton(wrapper, '保存')
      expect(channelAccountApi.updateAccount).toHaveBeenCalledWith(10, expect.objectContaining({
        owner_user_ids: ['legacy', '101'], data_scope: '{"visible_industries":[7]}'
      }))
    } finally { wrapper.unmount() }
  })

  it('更正画像智能体误绑后提交三类正确绑定', async () => {
    channelCatalogApi.managedAccounts.mockResolvedValue({ list: [{ ...account, auto_reply_agent_id: 67 }] })
    channelAccountApi.getAccount.mockResolvedValueOnce({ ...account, auto_reply_agent_id: 67 })
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      await wrapper.get('select[aria-label="选择自动回复智能体"]').setValue('42')
      await clickButton(wrapper, '保存')
      expect(channelAccountApi.updateAccount).toHaveBeenCalledWith(10, expect.objectContaining({
        auto_reply_agent_id: 42, lead_mining_agent_id: 63, customer_profile_agent_id: 67
      }))
    } finally { wrapper.unmount() }
  })
})
