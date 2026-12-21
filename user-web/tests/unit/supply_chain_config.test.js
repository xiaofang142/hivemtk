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
  listSupplyChainBindings: vi.fn(),
  saveSupplyChainAccountBinding: vi.fn(),
  previewSupplyChainBinding: vi.fn()
}))
const channelAccountMock = vi.hoisted(() => ({ listAccounts: vi.fn() }))
const systemUserMock = vi.hoisted(() => ({ listSystemUsers: vi.fn() }))

vi.mock('@/api/supplyChain', () => supplyChainApi)
vi.mock('@/api/channelAccount', () => ({ channelAccountApi: channelAccountMock, default: channelAccountMock }))
vi.mock('@/api/systemUser', () => systemUserMock)

const agents = [{ id: 1, name: '合成智能体', status: 'disabled', version: 1 }]
const bindings = [{ id: 2, channel_account_id: '31', agent_id: 1, enabled: true, version: 2 }]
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
  supplyChainApi.createSupplyChainAgent.mockResolvedValue({ id: 9, name: '新智能体', status: 'disabled', version: 1 })
  supplyChainApi.updateSupplyChainAgent.mockResolvedValue({})
  supplyChainApi.deleteSupplyChainAgent.mockResolvedValue({})
  supplyChainApi.listSupplyChainBindings.mockResolvedValue(bindings)
  supplyChainApi.saveSupplyChainAccountBinding.mockResolvedValue({})
  supplyChainApi.previewSupplyChainBinding.mockResolvedValue({
    tenant_id: 1, channel_account_id: '31', agent_id: 1, agent_status: 'active',
    binding_version: 2, enabled: true, account_group_id: 'auto-tenant-1', group_version: 1,
    effective_enabled: true, missing: []
  })
  channelAccountMock.listAccounts.mockResolvedValue({ list: accounts, total: accounts.length })
  systemUserMock.listSystemUsers.mockResolvedValue({ list: [{ id: 41, real_name: '员工甲', username: 'emp41' }, { id: 42, real_name: '员工乙', username: 'emp42' }], total: 2 })
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = null
  vi.restoreAllMocks()
})

async function mountPage() {
  wrapper = mount(SupplyChainConfig, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
  return wrapper
}

function emitSelect(testId, value) {
  wrapper.get(`[data-testid="${testId}"]`).findComponent({ name: 'ElSelect' }).vm.$emit('update:modelValue', value)
}

describe('供应链智能体管理端配置页', () => {
  it('默认关闭且只展示智能体与账号绑定，不加载旧通知组和范围授权', async () => {
    await mountPage()
    expect(wrapper.get('[data-testid="supply-chain-default-state"]').text()).toBe('默认关闭')
    expect(wrapper.get('[data-testid="agents-table"]').text()).toContain('合成智能体')
    expect(wrapper.get('[data-testid="bindings-table"]').text()).toContain('账号甲')
    expect(wrapper.get('[data-testid="bindings-table"]').text()).toContain('员工甲')
    expect(wrapper.find('[data-testid="scopes-table"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="notification-group-form"]').exists()).toBe(false)
    expect(supplyChainApi.listSupplyChainAgents).toHaveBeenCalledTimes(1)
    expect(supplyChainApi.listSupplyChainBindings).toHaveBeenCalledTimes(1)
    expect(supplyChainApi.saveSupplyChainAccountBinding).not.toHaveBeenCalled()
  })

  it('创建智能体与启停携带原因和版本', async () => {
    await mountPage()
    await wrapper.get('[data-testid="agent-create-open"]').trigger('click')
    await settle(wrapper)
    await wrapper.get('[data-testid="agent-name"]').setValue('新智能体')
    await wrapper.get('[data-testid="agent-reason"]').setValue('初始配置')
    await wrapper.get('[data-testid="agent-create-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.createSupplyChainAgent).toHaveBeenCalledWith({ name: '新智能体', reason: '初始配置' })
    expect(successToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.agents.createSuccess'))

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

  it('账号绑定只用下拉选择账号和智能体并展示负责人，不提交组或版本字段', async () => {
    await mountPage()
    await wrapper.get('[data-testid="binding-create-open"]').trigger('click')
    await settle(wrapper)
    emitSelect('binding-account', '33')
    emitSelect('binding-agent', 1)
    await settle(wrapper)
    expect(wrapper.get('[data-testid="binding-dialog"]').text()).toContain('员工乙')
    await wrapper.get('[data-testid="binding-reason"]').setValue('授权账号')
    await wrapper.get('[data-testid="binding-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.saveSupplyChainAccountBinding).toHaveBeenCalledWith({
      channel_account_id: '33', agent_id: 1, enabled: true, reason: '授权账号'
    })
    const payload = supplyChainApi.saveSupplyChainAccountBinding.mock.calls[0][0]
    expect(payload).not.toHaveProperty('tenant_id')
    expect(payload).not.toHaveProperty('expected_version')
    expect(payload).not.toHaveProperty('account_group_id')
    expect(successToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.bindings.saveSuccess'))
  })

  it('编辑绑定回填并预览负责人', async () => {
    await mountPage()
    await wrapper.get('[data-testid="binding-edit"]').trigger('click')
    await settle(wrapper)
    await wrapper.get('[data-testid="binding-enabled"]').trigger('click')
    await wrapper.get('[data-testid="binding-reason"]').setValue('停用绑定')
    await wrapper.get('[data-testid="binding-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.saveSupplyChainAccountBinding).toHaveBeenCalledWith({
      channel_account_id: '31', agent_id: 1, enabled: false, reason: '停用绑定'
    })
    await wrapper.get('[data-testid="binding-preview"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.previewSupplyChainBinding).toHaveBeenCalledWith('31')
    expect(wrapper.get('[data-testid="preview-effective"]').text()).toBe('启用')
    expect(wrapper.get('[data-testid="binding-preview-dialog"]').text()).toContain('员工甲')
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

  it('英文语言包使用本地化文案，页面导览锚点全部存在', async () => {
    i18n.global.locale.value = 'en'
    await mountPage()
    expect(wrapper.get('[data-testid="supply-chain-default-state"]').text()).toBe('Off by default')
    expect(wrapper.text()).not.toContain('supplyChain.')
    const tour = createPageTours(i18n.global.t)['/supplyChain/config']
    expect(tour).toBeDefined()
    expect(tour.steps).toHaveLength(2)
    for (const step of tour.steps) {
      expect(wrapper.find(step.element).exists(), step.element).toBe(true)
    }
  })
})
