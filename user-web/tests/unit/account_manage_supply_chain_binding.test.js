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
import { customerProfileAgentApi } from '@/api/customerProfileAgent'
import { listSystemUsers } from '@/api/systemUser'
import { listSupplyChainAgents, listSupplyChainBindings, saveSupplyChainAccountBinding } from '@/api/supplyChain'
import { settle } from './settle-helper'

vi.mock('@/api/channelAccount', () => ({ default: {
  getAccount: vi.fn(), listLeadMiningAgents: vi.fn(), updateAccount: vi.fn(), createAccount: vi.fn()
} }))
vi.mock('@/api/channelCatalog', () => ({ default: {
  catalog: vi.fn(), managedAccounts: vi.fn()
} }))
vi.mock('@/api/channelGroup', () => ({ listChannelGroupOptions: vi.fn().mockResolvedValue({ list: [{ group_code: 'sagex', name: 'SageX' }, { group_code: 'relay_inbound', name: '入站中继' }, { group_code: 'relay_direct', name: '直连发送' }, { group_code: 'relay_api', name: '接口中继' }, { group_code: 'custom', name: '通用回调' }] }) }))
vi.mock('@/api/aiAgent', () => ({ listAgents: vi.fn() }))
vi.mock('@/api/customerProfileAgent', () => ({ customerProfileAgentApi: { listAgents: vi.fn() } }))
vi.mock('@/api/systemUser', () => ({ listSystemUsers: vi.fn() }))
vi.mock('@/api/supplyChain', () => ({
  listSupplyChainAgents: vi.fn(),
  listSupplyChainBindings: vi.fn(),
  saveSupplyChainAccountBinding: vi.fn()
}))

const account = { id: 1, group_code: 'sagex', name: '客服账号', status: 1, self_identify_name: '客服', auto_reply_agent_id: 41 }
const supplyAgent = { id: 75, name: '供应链智能体', status: 'active', version: 1 }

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
  vi.spyOn(ElMessage, 'success').mockImplementation(() => ({ close: vi.fn() }))
  vi.spyOn(ElMessage, 'error').mockImplementation(() => ({ close: vi.fn() }))
  channelCatalogApi.catalog.mockResolvedValue({ channels: [{ id: 2, code: 'legacy', name: '历史接入', enabled: true }], accounts: [] })
  channelCatalogApi.managedAccounts.mockResolvedValue({ list: [account] })
  channelAccountApi.getAccount.mockResolvedValue({ ...account, owner_user_ids: [], data_scope: '{}' })
  channelAccountApi.listLeadMiningAgents.mockResolvedValue([])
  channelAccountApi.updateAccount.mockResolvedValue({})
  listAgents.mockResolvedValue({ list: [{ id: 41, name: '客服回复', agent_type: 'customer_service' }] })
  customerProfileAgentApi.listAgents.mockResolvedValue({ list: [{ id: 41, name: '客服回复', agent_type: 'customer_service' }] })
  listSystemUsers.mockResolvedValue({ list: [] })
  listSupplyChainAgents.mockResolvedValue([supplyAgent])
  listSupplyChainBindings.mockResolvedValue([])
  saveSupplyChainAccountBinding.mockResolvedValue({})
})

afterEach(() => {
  ElMessage.closeAll()
  vi.restoreAllMocks()
})

describe('渠道账号绑定供应链智能体', () => {
  it.each([true, false])('第二段异常重试先核对保存状态，已生效=%s 时不重放绑定', async alreadyApplied => {
    channelAccountApi.createAccount.mockResolvedValueOnce({ id: 86 })
    saveSupplyChainAccountBinding.mockRejectedValueOnce(new Error('timeout'))
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '新增账号')
      Object.assign(wrapper.vm.form, { group_code: 'sagex', name: '售前', self_identify_name: '售前', supplyChainOn: true, supply_chain_agent_id: 75 })
      await clickButton(wrapper, '保存')
      expect(wrapper.get('[data-testid="binding-incomplete"]').text()).toContain('账号已保存')
      if (alreadyApplied) listSupplyChainBindings.mockResolvedValue([{ channel_account_id: '86', agent_id: 75, enabled: true }])
      await clickButton(wrapper, '只重试绑定')
      expect(channelAccountApi.createAccount).toHaveBeenCalledTimes(1)
      expect(channelAccountApi.updateAccount).not.toHaveBeenCalled()
      expect(saveSupplyChainAccountBinding).toHaveBeenCalledTimes(alreadyApplied ? 1 : 2)
      expect(saveSupplyChainAccountBinding).toHaveBeenLastCalledWith(expect.objectContaining({ channel_account_id: '86', agent_id: 75 }))
      expect(wrapper.vm.dialogVisible).toBe(false)
    } finally { wrapper.unmount() }
  })

  it('创建无 ID 不按同名旧账号绑定或重复创建', async () => {
    channelAccountApi.createAccount.mockResolvedValueOnce({})
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '新增账号')
      Object.assign(wrapper.vm.form, { group_code: account.group_code, name: account.name, self_identify_name: account.self_identify_name, supplyChainOn: true, supply_chain_agent_id: 75 })
      await clickButton(wrapper, '保存')
      expect(saveSupplyChainAccountBinding).not.toHaveBeenCalled()
      expect(channelAccountApi.createAccount).toHaveBeenCalledTimes(1)
      expect(wrapper.vm.dialogVisible).toBe(false)
      expect(ElMessage.warning).toHaveBeenCalledWith(expect.stringContaining('核对'))
    } finally { wrapper.unmount() }
  })
  it('供应链绑定未确认时阻止再次保存账号', async () => {
    channelAccountApi.createAccount.mockResolvedValueOnce({ id: 87 })
    saveSupplyChainAccountBinding.mockRejectedValueOnce(new Error('timeout'))
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '新增账号')
      Object.assign(wrapper.vm.form, { group_code: 'sagex', name: '售前', self_identify_name: '售前', supplyChainOn: true, supply_chain_agent_id: 75 })
      await clickButton(wrapper, '保存')
      await clickButton(wrapper, '保存')
      expect(channelAccountApi.createAccount).toHaveBeenCalledTimes(1)
      expect(channelAccountApi.updateAccount).not.toHaveBeenCalled()
      expect(saveSupplyChainAccountBinding).toHaveBeenCalledTimes(1)
      expect(wrapper.get('[data-testid="binding-incomplete"]').exists()).toBe(true)
    } finally { wrapper.unmount() }
  })
  it('编辑账号回填供应链绑定并支持停用保存', async () => {
    listSupplyChainBindings.mockResolvedValue([
      { id: 9, channel_account_id: '1', agent_id: 75, enabled: true, version: 1, account_name: '客服账号', account_status: 1, group_code: 'legacy' }
    ])
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      expect(wrapper.get('[data-testid="supply-chain-enabled"] [role="switch"]').attributes('aria-checked')).toBe('true')
      expect(wrapper.get('select[aria-label="选择供应链智能体"]').text()).toContain('供应链智能体')
      await wrapper.get('[data-testid="supply-chain-enabled"]').trigger('click')
      await settle(wrapper)
      await clickButton(wrapper, '保存')
      expect(channelAccountApi.updateAccount).toHaveBeenCalledWith(1, expect.objectContaining({ auto_reply_agent_id: 41 }))
      expect(saveSupplyChainAccountBinding).toHaveBeenCalledWith({
        channel_account_id: '1',
        agent_id: 75,
        enabled: false,
        reason: '渠道账号页同步绑定'
      })
    } finally { wrapper.unmount() }
  })

  it('编辑无绑定账号开启供应链智能体后保存绑定', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      expect(wrapper.get('[data-testid="supply-chain-enabled"] [role="switch"]').attributes('aria-checked')).toBe('false')
      await wrapper.get('[data-testid="supply-chain-enabled"]').trigger('click')
      await settle(wrapper)
      await wrapper.get('select[aria-label="选择供应链智能体"]').setValue('75')
      await clickButton(wrapper, '保存')
      expect(saveSupplyChainAccountBinding).toHaveBeenCalledWith({
        channel_account_id: '1',
        agent_id: 75,
        enabled: true,
        reason: '渠道账号页同步绑定'
      })
    } finally { wrapper.unmount() }
  })

  it('开启供应链智能体未选择智能体时拦截保存', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      await wrapper.get('[data-testid="supply-chain-enabled"]').trigger('click')
      await settle(wrapper)
      await clickButton(wrapper, '保存')
      expect(channelAccountApi.updateAccount).not.toHaveBeenCalled()
      expect(saveSupplyChainAccountBinding).not.toHaveBeenCalled()
      expect(ElMessage.warning).toHaveBeenCalledWith('请选择已启用的供应链智能体')
    } finally { wrapper.unmount() }
  })

  it('非启用供应链智能体选项禁用且校验拦截保存', async () => {
    listSupplyChainAgents.mockResolvedValue([
      { id: 75, name: '供应链智能体', status: 'active', version: 1 },
      { id: 76, name: '已撤销智能体', status: 'revoked', version: 3 },
      { id: 77, name: '已停用智能体', status: 'disabled', version: 1 }
    ])
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      await wrapper.get('[data-testid="supply-chain-enabled"]').trigger('click')
      await settle(wrapper)
      const options = wrapper.findAll('select[aria-label="选择供应链智能体"] option')
      expect(options.find(option => option.text() === '供应链智能体').attributes('disabled')).toBeUndefined()
      expect(options.find(option => option.text() === '已撤销智能体').attributes('disabled')).not.toBeUndefined()
      expect(options.find(option => option.text() === '已停用智能体').attributes('disabled')).not.toBeUndefined()
      await wrapper.get('select[aria-label="选择供应链智能体"]').setValue('76')
      await settle(wrapper)
      await clickButton(wrapper, '保存')
      expect(channelAccountApi.updateAccount).not.toHaveBeenCalled()
      expect(saveSupplyChainAccountBinding).not.toHaveBeenCalled()
      expect(ElMessage.warning).toHaveBeenCalledWith('请选择已启用的供应链智能体')
    } finally { wrapper.unmount() }
  })

  it('关闭供应链开关保存时保留已有绑定智能体且不提交零值', async () => {
    listSupplyChainAgents.mockResolvedValue([
      { id: 75, name: '供应链智能体', status: 'revoked', version: 3 }
    ])
    listSupplyChainBindings.mockResolvedValue([
      { id: 9, channel_account_id: '1', agent_id: 75, enabled: false, version: 2, account_name: '客服账号', account_status: 0, group_code: 'legacy' }
    ])
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      await settle(wrapper)
      await clickButton(wrapper, '保存')
      expect(saveSupplyChainAccountBinding).toHaveBeenCalledWith({
        channel_account_id: '1',
        agent_id: 75,
        enabled: false,
        reason: '渠道账号页同步绑定'
      })
      expect(saveSupplyChainAccountBinding.mock.calls.some(([payload]) => payload.agent_id === 0)).toBe(false)
    } finally { wrapper.unmount() }
  })
})
