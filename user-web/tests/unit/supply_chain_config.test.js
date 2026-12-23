import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage, ElOption } from 'element-plus'
import { createPinia } from 'pinia'
import i18n from '@/i18n'
import SupplyChainConfig from '@/views/supplyChain/SupplyChainConfig.vue'
import { createPageTours } from '@/config/onboarding/pageTours'
import { settle } from './settle-helper'

const supplyChainApi = vi.hoisted(() => ({
  listSupplyChainAgents: vi.fn(),
  listSupplyChainAgentModels: vi.fn(),
  createSupplyChainAgent: vi.fn(),
  updateSupplyChainAgent: vi.fn(),
  deleteSupplyChainAgent: vi.fn(),
  listSupplyChainBindings: vi.fn(),
  listSupplyChainMatchScopes: vi.fn(),
  grantSupplyChainMatchScope: vi.fn(),
  revokeSupplyChainMatchScope: vi.fn(),
  getSupplyChainQualitySummary: vi.fn()
}))
const channelAccountMock = vi.hoisted(() => ({ listAccounts: vi.fn(), managedAccounts: vi.fn() }))
const systemUserMock = vi.hoisted(() => ({ listSystemUsers: vi.fn() }))

vi.mock('@/api/supplyChain', () => supplyChainApi)
vi.mock('@/api/channelAccount', () => ({ channelAccountApi: channelAccountMock, default: channelAccountMock }))
vi.mock('@/api/systemUser', () => systemUserMock)

const agents = [{ id: 1, name: '合成智能体', status: 'disabled', version: 1, system_prompt: '历史提示词', matching_prompt: '优先上海供应商', description: '负责合成客户撮合', extraction_model: 'deepseek-chat', matching_model: 'deepseek-chat' }]
const agentModels = [
  { model: 'deepseek-chat', enabled: true },
  { model: 'gpt-4o-mini', enabled: true },
  { model: 'disabled-model', enabled: false }
]
const bindings = [
  { id: 2, channel_account_id: '31', agent_id: 1, enabled: true, version: 2, account_group_id: 'auto-tenant-1-agent-1', account_group_version: 1, account_name: '账号甲', account_status: 1, channel_code: 'wecom' },
  { id: 3, channel_account_id: '33', agent_id: 1, enabled: true, version: 1, account_group_id: 'auto-tenant-1-agent-1', account_group_version: 1, account_name: '账号丙', account_status: 1, channel_code: 'wecom' }
]
const accounts = [
  { id: 31, name: '账号甲', status: 1, owner_user_ids: ['41'], owner_names: ['员工甲'] },
  { id: 32, name: '账号乙', status: 1, owner_user_ids: [], owner_names: [] },
  { id: 33, name: '账号丙', status: 1, owner_user_ids: ['42'], owner_names: ['员工乙'] }
]
const scopes = [
  {
    id: 'scope-active', tenant_id: 1, agent_id: 1, agent_name: '合成智能体',
    account_ids: '["31","32","33"]', explicit_account_ids: '["32"]',
    version: 1, status: 'active', effective_at: '2026-12-20T00:00:00Z', expires_at: null
  },
  {
    id: 'scope-revoked', tenant_id: 1, agent_id: 1, agent_name: '合成智能体',
    account_ids: '["31"]', explicit_account_ids: '[]',
    version: 2, status: 'revoked', effective_at: '2026-12-19T00:00:00Z', expires_at: null
  }
]

let wrapper
let successToast
let warningToast
let errorToast

beforeEach(() => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  successToast = vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  warningToast = vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
  errorToast = vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  supplyChainApi.listSupplyChainAgents.mockResolvedValue(agents)
  supplyChainApi.listSupplyChainAgentModels.mockResolvedValue(agentModels)
  supplyChainApi.createSupplyChainAgent.mockResolvedValue({ id: 9, name: '新智能体', status: 'disabled', version: 1, system_prompt: '' })
  supplyChainApi.updateSupplyChainAgent.mockResolvedValue({})
  supplyChainApi.deleteSupplyChainAgent.mockResolvedValue({})
  supplyChainApi.listSupplyChainBindings.mockResolvedValue(bindings)
  supplyChainApi.listSupplyChainMatchScopes.mockResolvedValue(scopes)
  supplyChainApi.grantSupplyChainMatchScope.mockResolvedValue({})
  supplyChainApi.revokeSupplyChainMatchScope.mockResolvedValue({})
  supplyChainApi.getSupplyChainQualitySummary.mockResolvedValue({ tenant_id: 1, task_status: [{ key: 'completed', count: 3 }], task_failures: [], match_trigger_status: [{ key: 'exhausted', count: 1 }], delivery_status: [{ key: 'sent', count: 4 }], employee_actions: [{ key: 'claimed', count: 2 }] })
  channelAccountMock.managedAccounts.mockResolvedValue({ list: accounts, total: accounts.length })
  systemUserMock.listSystemUsers.mockResolvedValue({ list: [{ id: 41, real_name: '员工甲', username: 'emp41' }, { id: 42, real_name: '员工乙', username: 'emp42' }], total: 2 })
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = null
  vi.restoreAllMocks()
})

async function mountPage() {
  wrapper = mount(SupplyChainConfig, { global: { plugins: [createPinia(), ElementPlus, i18n] } })
  await settle(wrapper)
  return wrapper
}

function emitSelect(testId, value) {
  wrapper.get(`[data-testid="${testId}"]`).findComponent({ name: 'ElSelect' }).vm.$emit('update:modelValue', value)
}

describe('供应链智能体管理端配置页', () => {
  it('展示只读运行质量监督概览并可刷新', async () => {
    await mountPage()
    const quality = wrapper.get('[data-testid="supply-chain-quality"]')
    expect(quality.text()).toContain('运行质量监督')
    expect(wrapper.get('[data-testid="quality-tasks"]').text()).toContain('已完成')
    expect(wrapper.get('[data-testid="quality-tasks"]').text()).not.toContain('completed')
    expect(wrapper.get('[data-testid="quality-tasks"]').text()).toContain('3')
    expect(wrapper.get('[data-testid="quality-match"]').text()).toContain('重试耗尽')
    expect(wrapper.get('[data-testid="quality-match"]').text()).not.toContain('exhausted')
    supplyChainApi.getSupplyChainQualitySummary.mockResolvedValueOnce({ tenant_id: 1, task_status: [{ key: 'failed', count: 1 }, { key: 'unmapped_code', count: 1 }] })
    await wrapper.get('[data-testid="quality-refresh"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="quality-tasks"]').text()).toContain('失败')
    expect(wrapper.get('[data-testid="quality-tasks"]').text()).not.toContain('failed')
    expect(wrapper.get('[data-testid="quality-tasks"]').text()).toContain('unmapped_code')
  })

  it('默认关闭并展示智能体与按智能体撮合授权记录，不展示账号绑定与通知组', async () => {
    await mountPage()
    expect(wrapper.get('[data-testid="supply-chain-default-state"]').text()).toBe('默认关闭')
    expect(wrapper.get('[data-testid="agents-table"]').text()).toContain('合成智能体')
    expect(wrapper.get('[data-testid="agents-table"]').text()).toContain('负责合成客户撮合')
    expect(wrapper.get('[data-testid="agents-table"]').text()).toContain('deepseek-chat')
    expect(wrapper.get('[data-testid="agent-matching-model-cell"]').text()).toBe('deepseek-chat')
    expect(wrapper.get('[data-testid="agents-table"]').text()).toContain('历史提示词')
    expect(wrapper.get('[data-testid="agent-matching-prompt-cell"]').text()).toBe('优先上海供应商')
    expect(wrapper.find('[data-testid="bindings-table"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="notification-group-form"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="scope-agent"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="scope-account"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="scope-records-table"]').text()).toContain('合成智能体')
    expect(wrapper.get('[data-testid="scope-records-table"]').text()).toContain('已撤销')
    expect(supplyChainApi.listSupplyChainAgents).toHaveBeenCalledTimes(1)
    expect(supplyChainApi.listSupplyChainAgentModels).toHaveBeenCalledTimes(1)
    expect(supplyChainApi.listSupplyChainBindings).toHaveBeenCalledTimes(1)
    expect(supplyChainApi.listSupplyChainMatchScopes).toHaveBeenCalledTimes(1)
    expect(channelAccountMock.managedAccounts).toHaveBeenCalledWith({ limit: 200, offset: 0 })
    expect(channelAccountMock.listAccounts).not.toHaveBeenCalled()
  })

  it('智能体表格空说明与空模型展示回退文案', async () => {
    supplyChainApi.listSupplyChainAgents.mockResolvedValue([
      { id: 3, name: '默认配置智能体', status: 'disabled', version: 1, system_prompt: '', description: '', extraction_model: '' }
    ])
    await mountPage()
    const table = wrapper.get('[data-testid="agents-table"]').text()
    expect(table).toContain('未设置')
    expect(table).toContain('默认（环境配置）')
    expect(table).toContain('未配置（不重排）')
    expect(wrapper.get('[data-testid="agent-matching-model-cell"]').text()).toBe('未配置（不重排）')
    expect(wrapper.get('[data-testid="agent-matching-prompt-cell"]').text()).toBe('未配置')
  })

  it('未选择智能体不可提交授权', async () => {
    await mountPage()
    await wrapper.get('[data-testid="scope-submit"]').trigger('click')
    await settle(wrapper)
    expect(warningToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.scopes.validationAgent'))
    expect(supplyChainApi.grantSupplyChainMatchScope).not.toHaveBeenCalled()
  })

  it('创建智能体携带说明、模型与提示词，编辑时提交状态、说明、模型与版本', async () => {
    await mountPage()
    await wrapper.get('[data-testid="agent-create-open"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.find('[data-testid="agent-reason"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="agent-status"]').findComponent({ name: 'ElSelect' }).props('disabled')).toBe(true)
    await wrapper.get('[data-testid="agent-name"]').setValue('新智能体')
    await wrapper.get('[data-testid="agent-description"]').setValue('重点关注上海客户')
    emitSelect('agent-model', 'deepseek-chat')
    emitSelect('agent-matching-model', 'gpt-4o-mini')
    await settle(wrapper)
    await wrapper.get('[data-testid="agent-system-prompt"]').setValue('重点关注上海客户')
    await wrapper.get('[data-testid="agent-matching-prompt"]').setValue('排序时优先本地服务')
    await wrapper.get('[data-testid="agent-create-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.createSupplyChainAgent).toHaveBeenCalledWith({
      name: '新智能体',
      description: '重点关注上海客户',
      extraction_model: 'deepseek-chat',
      matching_model: 'gpt-4o-mini',
      status: 'disabled',
      system_prompt: '重点关注上海客户',
      matching_prompt: '排序时优先本地服务'
    })
    expect(supplyChainApi.createSupplyChainAgent.mock.calls[0][0]).not.toHaveProperty('reason')
    expect(successToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.agents.createSuccess'))

    await wrapper.get('[data-testid="agent-edit"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.find('[data-testid="agent-reason"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="agent-description"]').element.value).toBe('负责合成客户撮合')
    expect(wrapper.get('[data-testid="agent-matching-model"]').findComponent({ name: 'ElSelect' }).props('modelValue')).toBe('deepseek-chat')
    expect(wrapper.get('[data-testid="agent-matching-prompt"]').element.value).toBe('优先上海供应商')
    emitSelect('agent-status', 'active')
    emitSelect('agent-model', 'deepseek-chat')
    emitSelect('agent-matching-model', 'gpt-4o-mini')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="agent-matching-model"]').findComponent({ name: 'ElSelect' }).props('modelValue')).toBe('gpt-4o-mini')
    await wrapper.get('[data-testid="agent-description"]').setValue('更新后的说明')
    await wrapper.get('[data-testid="agent-system-prompt"]').setValue('优先识别高预算需求')
    await wrapper.get('[data-testid="agent-matching-prompt"]').setValue('优先高预算与本地供应商')
    await wrapper.get('[data-testid="agent-edit-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.updateSupplyChainAgent).toHaveBeenCalledWith({
      agent_id: 1,
      name: '合成智能体',
      description: '更新后的说明',
      extraction_model: 'deepseek-chat',
      matching_model: 'gpt-4o-mini',
      status: 'active',
      expected_version: 1,
      system_prompt: '优先识别高预算需求',
      matching_prompt: '优先高预算与本地供应商'
    })
    expect(supplyChainApi.updateSupplyChainAgent.mock.calls[0][0]).not.toHaveProperty('reason')
  })

  it('编辑时可将抽取模型清空回退默认模型', async () => {
    await mountPage()
    await wrapper.get('[data-testid="agent-edit"]').trigger('click')
    await settle(wrapper)
    emitSelect('agent-model', '')
    await settle(wrapper)
    await wrapper.get('[data-testid="agent-edit-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.updateSupplyChainAgent).toHaveBeenCalledWith(expect.objectContaining({
      agent_id: 1, extraction_model: ''
    }))
  })

  it('编辑时可清空匹配模型回退为不重排，旧数据空值回显为空选项', async () => {
    await mountPage()
    await wrapper.get('[data-testid="agent-edit"]').trigger('click')
    await settle(wrapper)
    emitSelect('agent-matching-model', '')
    await settle(wrapper)
    await wrapper.get('[data-testid="agent-edit-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.updateSupplyChainAgent).toHaveBeenCalledWith(expect.objectContaining({
      agent_id: 1, matching_model: ''
    }))
    supplyChainApi.listSupplyChainAgents.mockResolvedValue([
      { id: 3, name: '旧配置智能体', status: 'disabled', version: 1, system_prompt: '', description: '', extraction_model: '' }
    ])
    wrapper.unmount()
    wrapper = await mountPage()
    await wrapper.get('[data-testid="agent-edit"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="agent-matching-model"]').findComponent({ name: 'ElSelect' }).props('modelValue')).toBe('')
  })

  it('编辑时可清空匹配提示词回退为未配置，旧数据空值回显为空', async () => {
    await mountPage()
    await wrapper.get('[data-testid="agent-edit"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="agent-matching-prompt"]').element.value).toBe('优先上海供应商')
    await wrapper.get('[data-testid="agent-matching-prompt"]').setValue('')
    await settle(wrapper)
    await wrapper.get('[data-testid="agent-edit-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.updateSupplyChainAgent).toHaveBeenCalledWith(expect.objectContaining({
      agent_id: 1, matching_prompt: ''
    }))
    supplyChainApi.listSupplyChainAgents.mockResolvedValue([
      { id: 3, name: '旧配置智能体', status: 'disabled', version: 1, system_prompt: '', description: '', extraction_model: '', matching_model: '' }
    ])
    wrapper.unmount()
    wrapper = await mountPage()
    await wrapper.get('[data-testid="agent-edit"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="agent-matching-prompt"]').element.value).toBe('')
  })

  it('匹配提示词超长或含空字符时阻止提交', async () => {
    await mountPage()
    await wrapper.get('[data-testid="agent-create-open"]').trigger('click')
    await settle(wrapper)
    await wrapper.get('[data-testid="agent-name"]').setValue('非法匹配提示词智能体')
    await wrapper.get('[data-testid="agent-matching-prompt"]').setValue('长'.repeat(4001))
    await settle(wrapper)
    await wrapper.get('[data-testid="agent-create-submit"]').trigger('click')
    await settle(wrapper)
    expect(warningToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.agents.validationMatchingPrompt'))
    expect(supplyChainApi.createSupplyChainAgent).not.toHaveBeenCalled()
  })

  it('匹配模型超长或含空字符时阻止提交', async () => {
    await mountPage()
    await wrapper.get('[data-testid="agent-create-open"]').trigger('click')
    await settle(wrapper)
    await wrapper.get('[data-testid="agent-name"]').setValue('非法匹配模型智能体')
    emitSelect('agent-matching-model', 'x'.repeat(129))
    await settle(wrapper)
    await wrapper.get('[data-testid="agent-create-submit"]').trigger('click')
    await settle(wrapper)
    expect(warningToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.agents.validationMatchingModel'))
    expect(supplyChainApi.createSupplyChainAgent).not.toHaveBeenCalled()
  })

  it('启停智能体直接确认并提交状态与版本，不传原因', async () => {
    await mountPage()
    await wrapper.get('[data-testid="agent-toggle"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.find('[data-testid="agent-toggle-reason"]').exists()).toBe(false)
    await wrapper.get('[data-testid="agent-toggle-submit"]').trigger('click')
    await settle(wrapper)
    expect(warningToast).not.toHaveBeenCalledWith(i18n.global.t('supplyChain.agents.validationReason'))
    expect(supplyChainApi.updateSupplyChainAgent).toHaveBeenCalledWith({
      agent_id: 1, name: '合成智能体', status: 'active', expected_version: 1
    })
    expect(supplyChainApi.updateSupplyChainAgent.mock.calls[0][0]).not.toHaveProperty('reason')
    expect(successToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.agents.toggleSuccess'))
  })

  it('撤销智能体直接确认并提交版本，不传原因', async () => {
    await mountPage()
    await wrapper.get('[data-testid="agent-delete"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.find('[data-testid="agent-delete-reason"]').exists()).toBe(false)
    await wrapper.get('[data-testid="agent-delete-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.deleteSupplyChainAgent).toHaveBeenCalledWith({
      agent_id: 1, expected_version: 1
    })
    expect(supplyChainApi.deleteSupplyChainAgent.mock.calls[0][0]).not.toHaveProperty('reason')
    expect(successToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.agents.deleteSuccess'))
  })

  it('模型列表加载失败不阻塞智能体列表并显示默认模型告警', async () => {
    supplyChainApi.listSupplyChainAgentModels.mockRejectedValueOnce({ status: 500 })
    await mountPage()
    expect(wrapper.get('[data-testid="agents-table"]').text()).toContain('合成智能体')
    expect(wrapper.find('[data-testid="supply-chain-load-error"]').exists()).toBe(false)
    await wrapper.get('[data-testid="agent-create-open"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="agent-model-load-failed"]').text()).toBe(i18n.global.t('supplyChain.agents.modelLoadFailed'))
    await wrapper.get('[data-testid="agent-name"]').setValue('默认模型智能体')
    await wrapper.get('[data-testid="agent-create-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.createSupplyChainAgent).toHaveBeenCalledWith(expect.objectContaining({
      name: '默认模型智能体', extraction_model: ''
    }))
  })

  it('选择智能体后展示只读绑定账号，并按 agent_id 提交额外授权账号与原因', async () => {
    await mountPage()
    emitSelect('scope-agent', '1')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="scope-bound-accounts"]').text()).toContain('账号甲')
    expect(wrapper.get('[data-testid="scope-bound-accounts"]').text()).toContain('账号丙')
    expect(wrapper.get('[data-testid="scope-bound-accounts"]').text()).not.toContain('账号乙')
    emitSelect('scope-account', ['32'])
    await settle(wrapper)
    await wrapper.get('[data-testid="scope-reason"]').setValue('扩大撮合范围')
    await wrapper.get('[data-testid="scope-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.grantSupplyChainMatchScope).toHaveBeenCalledWith({
      agent_id: 1, account_ids: ['32'], reason: '扩大撮合范围', expires_at: null
    })
    expect(successToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.scopes.grantSuccess'))
    expect(supplyChainApi.listSupplyChainMatchScopes).toHaveBeenCalledTimes(2)
  })

  it('绑定账号自动纳入，仅选智能体有绑定账号时也可授权', async () => {
    await mountPage()
    emitSelect('scope-agent', '1')
    await settle(wrapper)
    await wrapper.get('[data-testid="scope-reason"]').setValue('仅绑定账号授权')
    await wrapper.get('[data-testid="scope-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.grantSupplyChainMatchScope).toHaveBeenCalledWith({
      agent_id: 1, account_ids: [], reason: '仅绑定账号授权', expires_at: null
    })
  })

  it('额外授权可选所有生效账号，全选包含绑定其他启用智能体的账号并跳过停用账号', async () => {
    supplyChainApi.listSupplyChainAgents.mockResolvedValue([
      ...agents,
      { id: 2, name: '第二智能体', status: 'active', version: 1, system_prompt: '' }
    ])
    supplyChainApi.listSupplyChainBindings.mockResolvedValue([
      ...bindings,
      { id: 4, channel_account_id: '34', agent_id: 2, enabled: true, version: 1, account_group_id: 'auto-tenant-1-agent-2', account_group_version: 1, account_name: '其他智能体账号', account_status: 1, channel_code: 'wecom' }
    ])
    channelAccountMock.managedAccounts.mockResolvedValue({
      list: [
        ...accounts,
        { id: 34, name: '其他智能体账号', status: 1, owner_user_ids: [], owner_names: [] },
        { id: 35, name: '停用账号', status: 0, owner_user_ids: [], owner_names: [] },
        { id: 36, name: '停用已绑定账号', status: 0, owner_user_ids: [], owner_names: [] }
      ],
      total: 6
    })
    await mountPage()
    emitSelect('scope-agent', '1')
    await settle(wrapper)
    await wrapper.get('[data-testid="scope-select-all"]').trigger('click')
    await settle(wrapper)
    await wrapper.get('[data-testid="scope-reason"]').setValue('管理员全选可用账号')
    await wrapper.get('[data-testid="scope-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.grantSupplyChainMatchScope).toHaveBeenCalledWith({
      agent_id: 1, account_ids: ['32', '34'], reason: '管理员全选可用账号', expires_at: null
    })
  })

  it('managed 账号按 total 分页拉取完整列表', async () => {
    channelAccountMock.managedAccounts
      .mockResolvedValueOnce({ list: [accounts[0]], total: 2 })
      .mockResolvedValueOnce({ list: [accounts[1]], total: 2 })
    await mountPage()
    expect(channelAccountMock.managedAccounts).toHaveBeenNthCalledWith(1, { limit: 200, offset: 0 })
    expect(channelAccountMock.managedAccounts).toHaveBeenNthCalledWith(2, { limit: 200, offset: 1 })
    expect(channelAccountMock.listAccounts).not.toHaveBeenCalled()
    emitSelect('scope-agent', '1')
    await settle(wrapper)
    const optionValues = wrapper.findAllComponents(ElOption).map(option => String(option.props('value')))
    expect(optionValues).toEqual(expect.arrayContaining(['31', '32']))
  })

  it('额外授权按账号状态与绑定关系禁用并标注，保留其他智能体启用绑定可选', async () => {
    supplyChainApi.listSupplyChainAgents.mockResolvedValue([
      ...agents,
      { id: 2, name: '第二智能体', status: 'active', version: 1, system_prompt: '' }
    ])
    supplyChainApi.listSupplyChainBindings.mockResolvedValue([
      ...bindings,
      { id: 4, channel_account_id: '34', agent_id: 2, enabled: true, version: 1, account_group_id: 'auto-tenant-1-agent-2', account_group_version: 1, account_name: '其他启用绑定', account_status: 1, channel_code: 'wecom' },
      { id: 5, channel_account_id: '35', agent_id: 2, enabled: false, version: 1, account_group_id: 'auto-tenant-1-agent-2', account_group_version: 1, account_name: '其他停用绑定', account_status: 1, channel_code: 'wecom' },
      { id: 6, channel_account_id: '37', agent_id: 1, enabled: false, version: 1, account_group_id: 'auto-tenant-1-agent-1', account_group_version: 1, account_name: '本智能体停用绑定', account_status: 1, channel_code: 'wecom' }
    ])
    channelAccountMock.managedAccounts.mockResolvedValue({
      list: [
        ...accounts,
        { id: 34, name: '其他启用绑定', status: 1, owner_user_ids: [], owner_names: [] },
        { id: 35, name: '其他停用绑定', status: 1, owner_user_ids: [], owner_names: [] },
        { id: 36, name: '停用账号', status: 0, owner_user_ids: [], owner_names: [] },
        { id: 37, name: '本智能体停用绑定', status: 1, owner_user_ids: [], owner_names: [] }
      ],
      total: 7
    })
    await mountPage()
    emitSelect('scope-agent', '1')
    await settle(wrapper)
    const findOption = (value) => wrapper.findAllComponents(ElOption).find(option => String(option.props('value')) === value)
    expect(findOption('31').props('disabled')).toBe(true)
    expect(findOption('31').props('label')).toContain(i18n.global.t('supplyChain.scopes.optionHints.autoIncluded'))
    expect(findOption('33').props('disabled')).toBe(true)
    expect(findOption('32').props('disabled')).toBe(false)
    expect(findOption('34').props('disabled')).toBe(false)
    expect(findOption('34').props('label')).toContain(i18n.global.t('supplyChain.scopes.optionHints.otherAgentEnabled'))
    expect(findOption('35').props('disabled')).toBe(false)
    expect(findOption('35').props('label')).toContain(i18n.global.t('supplyChain.scopes.optionHints.otherBindingDisabled'))
    expect(findOption('36').props('disabled')).toBe(true)
    expect(findOption('36').props('label')).toContain(i18n.global.t('supplyChain.scopes.optionHints.disabledAccount'))
    expect(findOption('37').props('disabled')).toBe(false)
    expect(findOption('37').props('label')).toContain(i18n.global.t('supplyChain.scopes.optionHints.ownBindingDisabled'))
  })

  it('绑定账号与授权记录优先显示 ListBindings 账号名称并保留停用绑定标记', async () => {
    supplyChainApi.listSupplyChainBindings.mockResolvedValue([
      { id: 20, channel_account_id: '99', agent_id: 1, enabled: true, version: 2, account_group_id: 'auto-tenant-1-agent-1', account_group_version: 1, account_name: '隐藏渠道绑定账号', account_status: 1, channel_code: 'wecom' },
      { id: 21, channel_account_id: '98', agent_id: 1, enabled: true, version: 1, account_group_id: 'auto-tenant-1-agent-1', account_group_version: 1, account_name: '停用绑定账号', account_status: 0, channel_code: 'wecom' }
    ])
    supplyChainApi.listSupplyChainMatchScopes.mockResolvedValue([
      {
        id: 'scope-enriched', tenant_id: 1, agent_id: 1, agent_name: '合成智能体',
        account_ids: '["99","98","32"]', explicit_account_ids: '["32"]',
        version: 3, status: 'active', effective_at: '2026-12-20T00:00:00Z', expires_at: null
      }
    ])
    await mountPage()
    emitSelect('scope-agent', '1')
    await settle(wrapper)
    const boundText = wrapper.get('[data-testid="scope-bound-accounts"]').text()
    expect(boundText).toContain('隐藏渠道绑定账号')
    expect(boundText).toContain('停用绑定账号')
    expect(boundText).toContain(i18n.global.t('supplyChain.scopes.accountDisabled'))
    expect(wrapper.get('[data-testid="scope-bound-account-98"]').text()).toContain(i18n.global.t('supplyChain.scopes.accountDisabled'))
    const effectiveText = wrapper.get('[data-testid="scope-effective-accounts"]').text()
    expect(effectiveText).toContain('隐藏渠道绑定账号')
    expect(effectiveText).toContain('停用绑定账号')
    expect(effectiveText).toContain(i18n.global.t('supplyChain.scopes.accountDisabled'))
    expect(effectiveText).toContain(i18n.global.t('supplyChain.scopes.accountSources.bound'))
    expect(effectiveText).toContain('账号乙')
    expect(effectiveText).toContain(i18n.global.t('supplyChain.scopes.accountSources.explicit'))
    const explicitText = wrapper.get('[data-testid="scope-explicit-accounts"]').text()
    expect(explicitText).toContain('账号乙')
    expect(explicitText).not.toContain('隐藏渠道绑定账号')
  })

  it('授权记录仅对 active 记录展示撤销入口，二次确认填写原因后调用撤销并刷新列表', async () => {
    await mountPage()
    expect(wrapper.findAll('[data-testid="scope-revoke"]')).toHaveLength(1)
    await wrapper.get('[data-testid="scope-revoke"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.find('[data-testid="scope-revoke-dialog"]').exists()).toBe(true)
    await wrapper.get('[data-testid="scope-revoke-submit"]').trigger('click')
    await settle(wrapper)
    expect(warningToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.scopes.validationRevokeReason'))
    expect(supplyChainApi.revokeSupplyChainMatchScope).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="scope-revoke-reason"]').setValue('重复授权清理')
    await wrapper.get('[data-testid="scope-revoke-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.revokeSupplyChainMatchScope).toHaveBeenCalledWith('scope-active', {
      reason: '重复授权清理', version: 1
    })
    expect(successToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.scopes.revokeSuccess'))
    expect(supplyChainApi.listSupplyChainMatchScopes).toHaveBeenCalledTimes(2)
  })

  it('权限不足与普通操作失败使用 i18n 文案', async () => {
    supplyChainApi.listSupplyChainAgents.mockRejectedValueOnce({ status: 403 })
    await mountPage()
    expect(wrapper.get('[data-testid="supply-chain-load-error"]').text()).toContain(i18n.global.t('supplyChain.errors.permissionDenied'))
    wrapper.unmount()
    supplyChainApi.listSupplyChainAgents.mockResolvedValue(agents)
    supplyChainApi.createSupplyChainAgent.mockRejectedValueOnce({})
    wrapper = await mountPage()
    await wrapper.get('[data-testid="agent-create-open"]').trigger('click')
    await settle(wrapper)
    await wrapper.get('[data-testid="agent-name"]').setValue('失败智能体')
    await wrapper.get('[data-testid="agent-create-submit"]').trigger('click')
    await settle(wrapper)
    expect(errorToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.errors.operationFailed'))
  })

  it('已撤销智能体的操作按钮禁用并按撤销语义展示文案', async () => {
    supplyChainApi.listSupplyChainAgents.mockResolvedValue([
      { id: 2, name: '已撤销智能体', status: 'revoked', version: 3, system_prompt: '' }
    ])
    await mountPage()
    expect(wrapper.get('[data-testid="agents-table"]').text()).toContain('已撤销')
    for (const testId of ['agent-edit', 'agent-toggle', 'agent-delete']) {
      expect(wrapper.get(`[data-testid="${testId}"]`).element.disabled).toBe(true)
    }
    expect(wrapper.get('[data-testid="agent-delete"]').text()).toBe('撤销')
    expect(i18n.global.t('supplyChain.agents.deleteTitle')).toBe('撤销智能体')
    expect(i18n.global.t('supplyChain.agents.deleteHint')).toContain('保留原智能体引用')
    expect(i18n.global.t('supplyChain.agents.deleteSuccess')).toBe('智能体已撤销')
  })

  it('英文语言包使用本地化文案，页面导览锚点全部存在', async () => {
    i18n.global.locale.value = 'en'
    await mountPage()
    expect(wrapper.get('[data-testid="supply-chain-default-state"]').text()).toBe('Off by default')
    expect(i18n.global.t('supplyChain.agents.delete')).toBe('Revoke')
    expect(i18n.global.t('supplyChain.agents.deleteTitle')).toBe('Revoke agent')
    expect(i18n.global.t('supplyChain.agents.deleteSuccess')).toBe('Agent revoked')
    expect(i18n.global.t('supplyChain.agents.description')).toBe('Description')
    expect(i18n.global.t('supplyChain.agents.model')).toBe('Extraction model')
    expect(i18n.global.t('supplyChain.agents.modelDefault')).toBe('Default (environment config)')
    expect(i18n.global.t('supplyChain.agents.matchingModel')).toBe('Matching model')
    expect(i18n.global.t('supplyChain.agents.matchingModelDefault')).toBe('Not configured (no rerank)')
    expect(i18n.global.t('supplyChain.agents.matchingPrompt')).toBe('Matching prompt')
    expect(i18n.global.t('supplyChain.agents.matchingPromptEmpty')).toBe('Not configured')
    expect(i18n.global.t('supplyChain.agents.matchingPromptHint')).toContain('JSON output contract')
    expect(i18n.global.t('supplyChain.agents.modelLoadFailed')).toContain('Failed to load models')
    expect(i18n.global.t('supplyChain.scopes.optionHints.disabledAccount')).toContain('Account disabled')
    expect(i18n.global.t('supplyChain.scopes.optionHints.otherAgentEnabled')).toContain('another enabled agent')
    expect(i18n.global.t('supplyChain.scopes.accountSources.bound')).toBe('Bound')
    expect(wrapper.text()).not.toContain('supplyChain.')
    const tour = createPageTours(i18n.global.t)['/supplyChain/config']
    expect(tour).toBeDefined()
    expect(tour.steps).toHaveLength(2)
    for (const step of tour.steps) {
      expect(wrapper.find(step.element).exists(), step.element).toBe(true)
    }
  })
})
