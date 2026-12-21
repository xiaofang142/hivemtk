import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import { createPinia } from 'pinia'
import i18n from '@/i18n'
import SupplyChainConfig from '@/views/supplyChain/SupplyChainConfig.vue'
import { createPageTours } from '@/config/onboarding/pageTours'
import { settle } from './settle-helper'

const supplyChainApi = vi.hoisted(() => ({
  listSupplyChainAgents: vi.fn(),
  createSupplyChainAgent: vi.fn(),
  updateSupplyChainAgent: vi.fn(),
  deleteSupplyChainAgent: vi.fn(),
  listSupplyChainBindings: vi.fn(),
  grantSupplyChainMatchScope: vi.fn()
}))
const channelAccountMock = vi.hoisted(() => ({ listAccounts: vi.fn() }))
const systemUserMock = vi.hoisted(() => ({ listSystemUsers: vi.fn() }))

vi.mock('@/api/supplyChain', () => supplyChainApi)
vi.mock('@/api/channelAccount', () => ({ channelAccountApi: channelAccountMock, default: channelAccountMock }))
vi.mock('@/api/systemUser', () => systemUserMock)

const agents = [{ id: 1, name: '合成智能体', status: 'disabled', version: 1, system_prompt: '历史提示词' }]
const bindings = [
  { id: 2, channel_account_id: '31', agent_id: 1, enabled: true, version: 2, account_group_id: 'auto-tenant-1', account_group_version: 1 },
  { id: 3, channel_account_id: '33', agent_id: 1, enabled: true, version: 1, account_group_id: 'auto-tenant-1', account_group_version: 1 }
]
const accounts = [
  { id: 31, name: '账号甲', owner_user_ids: ['41'], owner_names: ['员工甲'] },
  { id: 32, name: '账号乙', owner_user_ids: [], owner_names: [] },
  { id: 33, name: '账号丙', owner_user_ids: ['42'], owner_names: ['员工乙'] }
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
  supplyChainApi.createSupplyChainAgent.mockResolvedValue({ id: 9, name: '新智能体', status: 'disabled', version: 1, system_prompt: '' })
  supplyChainApi.updateSupplyChainAgent.mockResolvedValue({})
  supplyChainApi.deleteSupplyChainAgent.mockResolvedValue({})
  supplyChainApi.listSupplyChainBindings.mockResolvedValue(bindings)
  supplyChainApi.grantSupplyChainMatchScope.mockResolvedValue({})
  channelAccountMock.listAccounts.mockResolvedValue({ list: accounts, total: accounts.length })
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
  it('默认关闭并展示智能体与撮合范围授权，不展示账号绑定与通知组', async () => {
    await mountPage()
    expect(wrapper.get('[data-testid="supply-chain-default-state"]').text()).toBe('默认关闭')
    expect(wrapper.get('[data-testid="agents-table"]').text()).toContain('合成智能体')
    expect(wrapper.get('[data-testid="agents-table"]').text()).toContain('历史提示词')
    expect(wrapper.find('[data-testid="bindings-table"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="notification-group-form"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="scope-account"]').exists()).toBe(true)
    expect(supplyChainApi.listSupplyChainAgents).toHaveBeenCalledTimes(1)
    expect(supplyChainApi.listSupplyChainBindings).toHaveBeenCalledTimes(1)
  })

  it('创建智能体携带用户提示词，编辑时提交提示词与版本', async () => {
    await mountPage()
    await wrapper.get('[data-testid="agent-create-open"]').trigger('click')
    await settle(wrapper)
    await wrapper.get('[data-testid="agent-name"]').setValue('新智能体')
    await wrapper.get('[data-testid="agent-system-prompt"]').setValue('重点关注上海客户')
    await wrapper.get('[data-testid="agent-reason"]').setValue('初始配置')
    await wrapper.get('[data-testid="agent-create-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.createSupplyChainAgent).toHaveBeenCalledWith({
      name: '新智能体', system_prompt: '重点关注上海客户', reason: '初始配置'
    })
    expect(successToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.agents.createSuccess'))

    await wrapper.get('[data-testid="agent-edit"]').trigger('click')
    await settle(wrapper)
    await wrapper.get('[data-testid="agent-system-prompt"]').setValue('优先识别高预算需求')
    await wrapper.get('[data-testid="agent-reason"]').setValue('更新提示词')
    await wrapper.get('[data-testid="agent-edit-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.updateSupplyChainAgent).toHaveBeenCalledWith({
      agent_id: 1, name: '合成智能体', status: 'disabled', expected_version: 1,
      system_prompt: '优先识别高预算需求', reason: '更新提示词'
    })
  })

  it('启停智能体携带原因与版本', async () => {
    await mountPage()
    await wrapper.get('[data-testid="agent-toggle"]').trigger('click')
    await settle(wrapper)
    await wrapper.get('[data-testid="agent-toggle-submit"]').trigger('click')
    await settle(wrapper)
    expect(warningToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.agents.validationReason'))
    await wrapper.get('[data-testid="agent-toggle-reason"]').setValue('管理员启用')
    await wrapper.get('[data-testid="agent-toggle-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.updateSupplyChainAgent).toHaveBeenCalledWith({
      agent_id: 1, name: '合成智能体', status: 'active', expected_version: 1, reason: '管理员启用'
    })
  })

  it('授予撮合范围只填写授权账号与授权原因，并自动带出账号组与版本', async () => {
    await mountPage()
    await wrapper.get('[data-testid="scope-submit"]').trigger('click')
    await settle(wrapper)
    expect(warningToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.scopes.validationAccounts'))
    emitSelect('scope-account', ['31', '33'])
    await settle(wrapper)
    await wrapper.get('[data-testid="scope-reason"]').setValue('扩大撮合范围')
    await wrapper.get('[data-testid="scope-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.grantSupplyChainMatchScope).toHaveBeenCalledWith({
      group_id: 'auto-tenant-1', group_version: 1, version: 1,
      account_ids: ['31', '33'], reason: '扩大撮合范围'
    })
    expect(successToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.scopes.grantSuccess'))
  })

  it('撮合范围可选择当前租户全部渠道账号，未绑定账号自动使用租户自动分组', async () => {
    await mountPage()
    emitSelect('scope-account', ['32'])
    await settle(wrapper)
    await wrapper.get('[data-testid="scope-reason"]').setValue('授权未绑定账号')
    await wrapper.get('[data-testid="scope-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.grantSupplyChainMatchScope).toHaveBeenCalledWith({
      group_id: 'auto-tenant-1', group_version: 1, version: 1,
      account_ids: ['32'], reason: '授权未绑定账号'
    })
  })

  it('权限不足与普通操作失败使用 i18n 文案', async () => {
    supplyChainApi.listSupplyChainAgents.mockRejectedValueOnce({ status: 403 })
    await mountPage()
    expect(wrapper.get('[data-testid="supply-chain-load-error"]').text()).toBe(i18n.global.t('supplyChain.errors.permissionDenied'))
    wrapper.unmount()
    supplyChainApi.listSupplyChainAgents.mockResolvedValue(agents)
    supplyChainApi.createSupplyChainAgent.mockRejectedValueOnce({})
    wrapper = await mountPage()
    await wrapper.get('[data-testid="agent-create-open"]').trigger('click')
    await settle(wrapper)
    await wrapper.get('[data-testid="agent-name"]').setValue('失败智能体')
    await wrapper.get('[data-testid="agent-reason"]').setValue('验证失败提示')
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
    expect(wrapper.text()).not.toContain('supplyChain.')
    const tour = createPageTours(i18n.global.t)['/supplyChain/config']
    expect(tour).toBeDefined()
    expect(tour.steps).toHaveLength(2)
    for (const step of tour.steps) {
      expect(wrapper.find(step.element).exists(), step.element).toBe(true)
    }
  })
})
