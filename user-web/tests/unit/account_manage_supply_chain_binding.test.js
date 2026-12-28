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
  it('线索发现开启但未指定负责人时明确告知不会通知，指定后撤销提示', async () => {
    channelAccountApi.getAccount.mockResolvedValue({ ...account, lead_mining_agent_id: 52, private_lead_enabled: true, owner_user_ids: [] })
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      expect(wrapper.get('[data-testid="lead-owner-warning"]').text()).toContain('不会通知')
      wrapper.vm.form.ownerUserIDs = ['87']
      await settle(wrapper)
      expect(wrapper.find('[data-testid="lead-owner-warning"]').exists()).toBe(false)
    } finally { wrapper.unmount() }
  })
  it.each([[77, 5], [75, 6]])('首次保存发现绑定变更 %s v%s 时保留草稿', async (agent, version) => {
    listSupplyChainAgents.mockResolvedValue([supplyAgent, { ...supplyAgent, id: 76 }])
    listSupplyChainBindings.mockResolvedValueOnce([{ channel_account_id: '1', agent_id: 75, enabled: true, version: 4 }])
      .mockResolvedValue([{ channel_account_id: '1', agent_id: agent, enabled: true, version }])
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      await wrapper.get('select[aria-label="选择供应链智能体"]').setValue('76')
      await clickButton(wrapper, '保存')
      expect(channelAccountApi.updateAccount).not.toHaveBeenCalled()
      expect(saveSupplyChainAccountBinding).not.toHaveBeenCalled()
      expect(wrapper.vm.form.supply_chain_agent_id).toBe(76)
      expect(wrapper.vm.dialogVisible).toBe(true)
    } finally { wrapper.unmount() }
  })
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
      if (alreadyApplied) listSupplyChainBindings.mockResolvedValue([{ channel_account_id: '86', agent_id: 75, enabled: true, version: 1 }])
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
        expected_version: 1,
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
        expected_version: 0,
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
      expect(saveSupplyChainAccountBinding).not.toHaveBeenCalled()
    } finally { wrapper.unmount() }
  })
})

it('A1 跨账号不显示重试', async () => {
  channelAccountApi.createAccount.mockResolvedValueOnce({ id: 86 })
  saveSupplyChainAccountBinding.mockRejectedValueOnce(new Error('timeout'))
  const wrapper = mountPage()
  try {
    await settle(wrapper)
    await clickButton(wrapper, '新增账号')
    Object.assign(wrapper.vm.form, { group_code: 'sagex', name: '账号甲', self_identify_name: '甲', supplyChainOn: true, supply_chain_agent_id: 75 })
    await clickButton(wrapper, '保存')
    expect(saveSupplyChainAccountBinding).toHaveBeenCalledTimes(1)
    await clickButton(wrapper, '取消')
    await clickButton(wrapper, '编辑')
    expect(wrapper.vm.editingId).toBe(1)
    expect(wrapper.vm.form.name).toBe(account.name)
    expect(wrapper.find('[data-testid="retry-supply-chain-binding"]').exists()).toBe(false)
    expect(saveSupplyChainAccountBinding).toHaveBeenCalledTimes(1)
    expect(wrapper.vm.dialogVisible).toBe(true)
  } finally { wrapper.unmount() }
})

it('A2 回读原绑定允许仅重试目标绑定', async () => {
  listSupplyChainAgents.mockResolvedValue([supplyAgent, { ...supplyAgent, id: 76, name: '新助手' }])
  listSupplyChainBindings.mockResolvedValue([{ channel_account_id: '1', agent_id: 75, enabled: true, version: 1 }])
  saveSupplyChainAccountBinding.mockRejectedValueOnce(new Error('offline'))
  const wrapper = mountPage()
  try {
    await settle(wrapper)
    await clickButton(wrapper, '编辑')
    await wrapper.get('select[aria-label="选择供应链智能体"]').setValue('76')
    await clickButton(wrapper, '保存')
    await clickButton(wrapper, '只重试绑定')
    expect(saveSupplyChainAccountBinding).toHaveBeenLastCalledWith(expect.objectContaining({ channel_account_id: '1', agent_id: 76, enabled: true }))
    expect(saveSupplyChainAccountBinding).toHaveBeenCalledTimes(2)
    expect(channelAccountApi.updateAccount).toHaveBeenCalledTimes(1)
    expect(wrapper.vm.dialogVisible).toBe(false)
  } finally { wrapper.unmount() }
})

it('回读第三个绑定时不覆盖，放弃重试后重新载入', async () => {
  listSupplyChainAgents.mockResolvedValue([supplyAgent, { ...supplyAgent, id: 76 }, { ...supplyAgent, id: 77 }])
  listSupplyChainBindings.mockResolvedValue([{ channel_account_id: '1', agent_id: 75, enabled: true, version: 1 }])
  saveSupplyChainAccountBinding.mockRejectedValueOnce(new Error('offline'))
  const wrapper = mountPage()
  try {
    await settle(wrapper)
    await clickButton(wrapper, '编辑')
    await wrapper.get('select[aria-label="选择供应链智能体"]').setValue('76')
    await clickButton(wrapper, '保存')
    listSupplyChainBindings.mockResolvedValue([{ channel_account_id: '1', agent_id: 77, enabled: true, version: 2 }])
    await clickButton(wrapper, '只重试绑定')
    expect(wrapper.find('[data-testid="binding-conflict"]').exists()).toBe(true)
    expect(saveSupplyChainAccountBinding).toHaveBeenCalledTimes(1)
    await wrapper.get('[data-testid="discard-binding"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.vm.form.supply_chain_agent_id).toBe(77)
    expect(wrapper.find('[data-testid="binding-incomplete"]').exists()).toBe(false)
    await clickButton(wrapper, '保存')
    expect(channelAccountApi.updateAccount).toHaveBeenCalledTimes(2)
    expect(saveSupplyChainAccountBinding).toHaveBeenCalledTimes(1)
  } finally { wrapper.unmount() }
})

it('A3 旧账号迟到响应不改变新增弹窗或停用绑定', async () => {
  const saved = Promise.withResolvers()
  listSupplyChainBindings.mockResolvedValue([{ channel_account_id: '1', agent_id: 75, enabled: true, version: 1 }])
  channelAccountApi.updateAccount.mockReturnValueOnce(saved.promise)
  const wrapper = mountPage()
  try {
    await settle(wrapper)
    await clickButton(wrapper, '编辑')
    expect(wrapper.vm.form.supplyChainOn).toBe(true)
    wrapper.vm.form.remark = '仅改备注'
    await clickButton(wrapper, '保存')
    expect(channelAccountApi.updateAccount).toHaveBeenCalledTimes(1)
    await clickButton(wrapper, '取消')
    await clickButton(wrapper, '新增账号')
    expect(wrapper.vm.editingId).toBe(null)
    expect(wrapper.vm.form.supplyChainOn).toBe(false)
    saved.resolve({})
    await settle(wrapper)
    expect(saveSupplyChainAccountBinding).not.toHaveBeenCalled()
    expect(wrapper.vm.dialogVisible).toBe(true)
  } finally { wrapper.unmount() }
})

it('A4 已开启画像的旧详情不得补写缺失阈值', async () => {
  customerProfileAgentApi.listAgents.mockResolvedValue([{ id: 50, agent_type: 'customer_profile', status: 1, name: '画像' }])
  channelAccountApi.getAccount.mockResolvedValueOnce({ ...account, customer_profile_agent_id: 50, group_profile_enabled: true })
  const wrapper = mountPage()
  try {
    await settle(wrapper)
    await clickButton(wrapper, '编辑')
    wrapper.vm.form.remark = '只改备注'
    await clickButton(wrapper, '保存')
    const [id, payload] = channelAccountApi.updateAccount.mock.calls[0]
    expect(id).toBe(1)
    expect(payload).not.toHaveProperty('group_profile_message_threshold')
    expect(payload).not.toHaveProperty('private_profile_message_threshold')
  } finally { wrapper.unmount() }
})

it.each([true, false])('停绑定超时后按回读结果决定是否继续停账号，仍启用=%s', async enabled => {
  listSupplyChainBindings.mockResolvedValue([{ channel_account_id: '1', agent_id: 75, enabled: true, version: 1 }])
  saveSupplyChainAccountBinding.mockImplementationOnce(async () => {
    listSupplyChainBindings.mockResolvedValue([{ channel_account_id: '1', agent_id: 75, enabled, version: enabled ? 1 : 2 }])
    throw new Error('timeout')
  })
  const wrapper = mountPage()
  try {
    await settle(wrapper)
    await clickButton(wrapper, '编辑')
    await wrapper.get('[data-testid="supply-chain-enabled"]').trigger('click')
    await wrapper.get('[data-testid="account-status-enabled"]').trigger('click')
    await clickButton(wrapper, '保存')
    expect(channelAccountApi.updateAccount).toHaveBeenCalledTimes(enabled ? 0 : 1)
    expect(saveSupplyChainAccountBinding).toHaveBeenCalledTimes(1)
    expect(wrapper.vm.dialogVisible).toBe(enabled)
  } finally { wrapper.unmount() }
})

it('A8 先停供应链绑定再停账号', async () => {
  let status = 1
  listSupplyChainBindings.mockResolvedValue([{ channel_account_id: '1', agent_id: 75, enabled: true, version: 1 }])
  channelAccountApi.updateAccount.mockImplementationOnce(async (id, payload) => { status = payload.status; return { id } })
  const saveIfActive = async () => {
    if (status !== 1) throw new Error('account inactive')
    return {}
  }
  saveSupplyChainAccountBinding.mockImplementationOnce(saveIfActive).mockImplementationOnce(saveIfActive)
  const wrapper = mountPage()
  try {
    await settle(wrapper)
    await clickButton(wrapper, '编辑')
    await wrapper.get('[data-testid="supply-chain-enabled"]').trigger('click')
    await wrapper.get('[data-testid="account-status-enabled"]').trigger('click')
    await clickButton(wrapper, '保存')
    expect(status).toBe(0)
    expect(saveSupplyChainAccountBinding).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ channel_account_id: '1', enabled: false, agent_id: 75 }))
    expect(saveSupplyChainAccountBinding.mock.invocationCallOrder[0]).toBeLessThan(channelAccountApi.updateAccount.mock.invocationCallOrder[0])
    expect(wrapper.vm.dialogVisible).toBe(false)
  } finally { wrapper.unmount() }
})
