import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import SupplyChainConfig from '@/views/supplyChain/SupplyChainConfig.vue'
import { createPageTours } from '@/config/onboarding/pageTours'
import { settle } from './settle-helper'

const supplyChainApi = vi.hoisted(() => ({
  listSupplyChainAgents: vi.fn(),
  createSupplyChainAgent: vi.fn(),
  updateSupplyChainAgent: vi.fn(),
  deleteSupplyChainAgent: vi.fn(),
  listSupplyChainNotificationGroups: vi.fn(),
  listSupplyChainBindings: vi.fn(),
  updateSupplyChainBinding: vi.fn(),
  previewSupplyChainBinding: vi.fn(),
  replaceSupplyChainAccountNotificationGroupMembers: vi.fn(),
  listSupplyChainMatchScopes: vi.fn(),
  grantSupplyChainMatchScope: vi.fn(),
  revokeSupplyChainMatchScope: vi.fn()
}))
const channelAccountMock = vi.hoisted(() => ({ listAccounts: vi.fn() }))
const systemUserMock = vi.hoisted(() => ({ listSystemUsers: vi.fn() }))

vi.mock('@/api/supplyChain', () => supplyChainApi)
vi.mock('@/api/channelAccount', () => ({ channelAccountApi: channelAccountMock, default: channelAccountMock }))
vi.mock('@/api/systemUser', () => systemUserMock)

const agents = [
  { id: 1, name: '合成智能体', status: 'disabled', version: 1 }
]
const bindings = [
  { id: 2, channel_account_id: '31', agent_id: 1, account_group_id: '', account_group_version: 0, enabled: false, version: 1 }
]
const scopes = [
  { id: 'scope-1', granted_to_group_id: 'group-1', group_version: 2, account_ids: '["31","32"]', version: 1, status: 'active', expires_at: null }
]
const accounts = [
  { id: 31, name: '账号甲' },
  { id: 32, name: '账号乙' },
  { id: 33, name: '账号丙' }
]
const employees = [
  { id: 41, real_name: '员工甲', username: 'emp41' },
  { id: 42, username: 'emp42' }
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
  supplyChainApi.createSupplyChainAgent.mockResolvedValue({ id: 9, name: '新智能体', status: 'disabled', version: 1 })
  supplyChainApi.updateSupplyChainAgent.mockResolvedValue({})
  supplyChainApi.deleteSupplyChainAgent.mockResolvedValue({})
  supplyChainApi.listSupplyChainNotificationGroups.mockResolvedValue([])
  supplyChainApi.listSupplyChainBindings.mockResolvedValue(bindings)
  supplyChainApi.updateSupplyChainBinding.mockResolvedValue({})
  supplyChainApi.previewSupplyChainBinding.mockResolvedValue({
    tenant_id: 1,
    channel_account_id: '31',
    agent_id: 1,
    agent_status: 'disabled',
    binding_version: 1,
    enabled: false,
    account_group_id: '',
    group_version: 0,
    effective_enabled: false,
    missing: ['agent_active', 'binding_enabled', 'account_notification_group']
  })
  supplyChainApi.replaceSupplyChainAccountNotificationGroupMembers.mockResolvedValue({ group_id: 'group-1', version: 3 })
  supplyChainApi.listSupplyChainMatchScopes.mockResolvedValue(scopes)
  supplyChainApi.grantSupplyChainMatchScope.mockResolvedValue({ id: 'scope-2', version: 1 })
  supplyChainApi.revokeSupplyChainMatchScope.mockResolvedValue({ id: 'scope-1', version: 2, status: 'revoked' })
  channelAccountMock.listAccounts.mockResolvedValue({ list: accounts, total: accounts.length })
  systemUserMock.listSystemUsers.mockResolvedValue({ list: employees, total: employees.length })
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = null
  vi.restoreAllMocks()
})

async function mountPage() {
  wrapper = mount(SupplyChainConfig, {
    global: { plugins: [ElementPlus, i18n] }
  })
  await settle(wrapper)
  return wrapper
}

function emitSelect(testId, value) {
  wrapper.get(`[data-testid="${testId}"]`).findComponent({ name: 'ElSelect' }).vm.$emit('update:modelValue', value)
}

describe('供应链智能体管理端配置页', () => {
  it('默认关闭且只加载配置，不自动开启或发送变更', async () => {
    await mountPage()
    expect(wrapper.get('[data-testid="supply-chain-default-state"]').text()).toBe('默认关闭')
    expect(wrapper.get('[data-testid="supply-chain-default-off-notice"]').text()).toContain('默认关闭')
    expect(wrapper.get('[data-testid="agents-table"]').text()).toContain('合成智能体')
    expect(wrapper.get('[data-testid="bindings-table"]').text()).toContain('账号甲')
    expect(wrapper.get('[data-testid="scopes-table"]').text()).toContain('scope-1')
    expect(wrapper.get('[data-testid="scopes-table"]').text()).toContain('账号甲 (#31), 账号乙 (#32)')
    expect(supplyChainApi.listSupplyChainAgents).toHaveBeenCalledTimes(1)
    expect(supplyChainApi.listSupplyChainBindings).toHaveBeenCalledTimes(1)
    expect(supplyChainApi.listSupplyChainMatchScopes).toHaveBeenCalledTimes(1)
    expect(channelAccountMock.listAccounts).toHaveBeenCalledTimes(1)
    expect(systemUserMock.listSystemUsers).toHaveBeenCalledWith({ page: 1, size: 200 })
    expect(supplyChainApi.createSupplyChainAgent).not.toHaveBeenCalled()
    expect(supplyChainApi.updateSupplyChainAgent).not.toHaveBeenCalled()
    expect(supplyChainApi.updateSupplyChainBinding).not.toHaveBeenCalled()
    expect(supplyChainApi.replaceSupplyChainAccountNotificationGroupMembers).not.toHaveBeenCalled()
    expect(supplyChainApi.grantSupplyChainMatchScope).not.toHaveBeenCalled()
    expect(supplyChainApi.revokeSupplyChainMatchScope).not.toHaveBeenCalled()
  })

  it('创建智能体只提交名称与审计原因，创建后仍为默认停用', async () => {
    await mountPage()
    await wrapper.get('[data-testid="agent-create-open"]').trigger('click')
    await settle(wrapper)
    await wrapper.get('[data-testid="agent-name"]').setValue('新智能体')
    await wrapper.get('[data-testid="agent-reason"]').setValue('初始配置')
    await wrapper.get('[data-testid="agent-create-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.createSupplyChainAgent).toHaveBeenCalledWith({ name: '新智能体', reason: '初始配置' })
    const payload = supplyChainApi.createSupplyChainAgent.mock.calls[0][0]
    expect(payload).not.toHaveProperty('tenant_id')
    expect(payload).not.toHaveProperty('status')
    expect(successToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.agents.createSuccess'))
  })

  it('启用智能体必须填写原因并携带当前版本', async () => {
    await mountPage()
    await wrapper.get('[data-testid="agent-toggle"]').trigger('click')
    await settle(wrapper)
    await wrapper.get('[data-testid="agent-toggle-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.updateSupplyChainAgent).not.toHaveBeenCalled()
    expect(warningToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.agents.validationReason'))
    await wrapper.get('[data-testid="agent-toggle-reason"]').setValue('管理员启用')
    await wrapper.get('[data-testid="agent-toggle-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.updateSupplyChainAgent).toHaveBeenCalledWith({
      agent_id: 1,
      name: '合成智能体',
      status: 'active',
      expected_version: 1,
      reason: '管理员启用'
    })
    expect(supplyChainApi.updateSupplyChainAgent.mock.calls[0][0]).not.toHaveProperty('tenant_id')
  })

  it('预览绑定展示缺失条件，默认关闭时不伪装成已生效', async () => {
    await mountPage()
    await wrapper.get('[data-testid="binding-preview"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.previewSupplyChainBinding).toHaveBeenCalledWith('31')
    expect(wrapper.get('[data-testid="preview-effective"]').text()).toBe('默认关闭')
    const missing = wrapper.get('[data-testid="preview-missing"]').text()
    expect(missing).toContain('智能体未启用')
    expect(missing).toContain('账号绑定未启用')
    expect(missing).toContain('缺少账号授权通知组')
  })

  it('编辑绑定携带绑定版本，新增绑定默认停用且版本从 0 开始', async () => {
    await mountPage()
    await wrapper.get('[data-testid="binding-edit"]').trigger('click')
    await settle(wrapper)
    await wrapper.get('[data-testid="binding-enabled"]').trigger('click')
    await wrapper.get('[data-testid="binding-reason"]').setValue('启用绑定')
    await wrapper.get('[data-testid="binding-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.updateSupplyChainBinding).toHaveBeenCalledWith({
      channel_account_id: '31',
      agent_id: 1,
      enabled: true,
      expected_version: 1,
      reason: '启用绑定'
    })
    expect(supplyChainApi.updateSupplyChainBinding.mock.calls[0][0]).not.toHaveProperty('tenant_id')

    supplyChainApi.updateSupplyChainBinding.mockClear()
    await wrapper.get('[data-testid="binding-create-open"]').trigger('click')
    await settle(wrapper)
    emitSelect('binding-account', '33')
    emitSelect('binding-agent', 1)
    await settle(wrapper)
    await wrapper.get('[data-testid="binding-reason"]').setValue('新绑定')
    await wrapper.get('[data-testid="binding-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.updateSupplyChainBinding).toHaveBeenCalledWith({
      channel_account_id: '33',
      agent_id: 1,
      enabled: false,
      expected_version: 0,
      reason: '新绑定'
    })
  })

  it('通知组成员替换携带版本与原因，提交后保留员工列表与账号列表', async () => {
    await mountPage()
    await wrapper.get('[data-testid="group-id"]').setValue('group-1')
    await wrapper.get('[data-testid="group-expected-version"]').setValue('2')
    emitSelect('group-accounts', ['31', '32'])
    emitSelect('group-employees', [41, 42])
    await wrapper.get('[data-testid="group-reason"]').setValue('六账号组配置')
    await settle(wrapper)
    await wrapper.get('[data-testid="group-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.replaceSupplyChainAccountNotificationGroupMembers).toHaveBeenCalledWith({
      group_id: 'group-1',
      channel_account_ids: ['31', '32'],
      expected_version: 2,
      employee_user_ids: [41, 42],
      reason: '六账号组配置'
    })
    expect(supplyChainApi.replaceSupplyChainAccountNotificationGroupMembers.mock.calls[0][0]).not.toHaveProperty('tenant_id')
    expect(wrapper.get('[data-testid="group-options-summary"]').text()).toContain('可选账号 3 个')
    expect(wrapper.get('[data-testid="group-options-summary"]').text()).toContain('可选员工 2 个')
    expect(wrapper.get('[data-testid="group-saved-result"]').text()).toContain('group-1')
    expect(wrapper.getComponent('.supply-chain-notification-group').findAllComponents({ name: 'ElOption' }).length).toBe(5)
    expect(successToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.group.saveSuccess'))
  })

  it('授予撮合范围明确提交 reason、version 与 group_version，撤销携带当前版本', async () => {
    await mountPage()
    await wrapper.get('[data-testid="scope-group-id"]').setValue('group-1')
    await wrapper.get('[data-testid="scope-group-version"]').setValue('2')
    emitSelect('scope-accounts', ['31', '32'])
    await wrapper.get('[data-testid="scope-version"]').setValue('1')
    await wrapper.get('[data-testid="scope-reason"]').setValue('管理员授权')
    await settle(wrapper)
    await wrapper.get('[data-testid="scope-grant-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.grantSupplyChainMatchScope).toHaveBeenCalledWith({
      group_id: 'group-1',
      group_version: 2,
      account_ids: ['31', '32'],
      version: 1,
      reason: '管理员授权'
    })
    expect(supplyChainApi.grantSupplyChainMatchScope.mock.calls[0][0]).not.toHaveProperty('tenant_id')

    await wrapper.get('[data-testid="scope-revoke"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="scope-revoke-version"]').text()).toContain('1')
    await wrapper.get('[data-testid="scope-revoke-reason"]').setValue('撤销原因')
    await wrapper.get('[data-testid="scope-revoke-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.revokeSupplyChainMatchScope).toHaveBeenCalledWith('scope-1', { reason: '撤销原因', version: 1 })
    expect(successToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.scopes.revokeSuccess'))
  })

  it('权限不足与普通操作失败使用 i18n 文案', async () => {
    supplyChainApi.listSupplyChainAgents.mockRejectedValueOnce({ status: 403 })
    await mountPage()
    expect(wrapper.get('[data-testid="supply-chain-load-error"]').text()).toBe(i18n.global.t('supplyChain.errors.permissionDenied'))

    supplyChainApi.listSupplyChainAgents.mockResolvedValue(agents)
    wrapper.unmount()
    wrapper = await mountPage()
    supplyChainApi.createSupplyChainAgent.mockRejectedValueOnce({})
    await wrapper.get('[data-testid="agent-create-open"]').trigger('click')
    await settle(wrapper)
    await wrapper.get('[data-testid="agent-name"]').setValue('失败智能体')
    await wrapper.get('[data-testid="agent-reason"]').setValue('验证失败提示')
    await wrapper.get('[data-testid="agent-create-submit"]').trigger('click')
    await settle(wrapper)
    expect(errorToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.errors.operationFailed'))
  })

  it('通知组列表请求失败时展示后端错误，不伪造成功', async () => {
    supplyChainApi.listSupplyChainNotificationGroups.mockRejectedValueOnce({ status: 403 })
    await mountPage()
    await wrapper.get('[data-testid="group-list-refresh"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.listSupplyChainNotificationGroups).toHaveBeenCalledTimes(1)
    expect(wrapper.get('[data-testid="group-list-error"]').text()).toBe(i18n.global.t('supplyChain.errors.permissionDenied'))
  })

  it('通知组列表成功时展示服务端分组，删除智能体携带版本与原因并处理失败', async () => {
    supplyChainApi.listSupplyChainNotificationGroups.mockResolvedValueOnce([{ group_id: 'group-9', version: 3, channel_account_ids: ['31'], employee_user_ids: [41] }])
    supplyChainApi.deleteSupplyChainAgent.mockRejectedValueOnce({ status: 404, message: '供应链配置对象不存在' })
    await mountPage()
    await wrapper.get('[data-testid="group-list-refresh"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="group-list-table"]').text()).toContain('group-9')
    expect(wrapper.get('[data-testid="group-list-table"]').text()).toContain('员工甲 (#41)')

    await wrapper.get('[data-testid="agent-delete"]').trigger('click')
    await settle(wrapper)
    await wrapper.get('[data-testid="agent-delete-reason"]').setValue('清理测试定义')
    await wrapper.get('[data-testid="agent-delete-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.deleteSupplyChainAgent).toHaveBeenCalledWith({
      agent_id: 1,
      expected_version: 1,
      reason: '清理测试定义'
    })
    expect(errorToast).toHaveBeenCalledWith('供应链配置对象不存在')
  })

  it('英文语言包使用本地化文案，页面导览锚点全部存在', async () => {
    i18n.global.locale.value = 'en'
    await mountPage()
    expect(wrapper.get('[data-testid="supply-chain-default-state"]').text()).toBe('Off by default')
    expect(wrapper.text()).not.toContain('supplyChain.')
    const tour = createPageTours(i18n.global.t)['/supplyChain/config']
    expect(tour).toBeDefined()
    expect(tour.steps).toHaveLength(4)
    for (const step of tour.steps) {
      expect(wrapper.find(step.element).exists(), step.element).toBe(true)
    }
  })
})
