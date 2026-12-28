import { beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import i18n from '@/i18n'
import { useUserStore } from '@/stores/user'
import { usePermissionStore } from '@/stores/permission'
import AccountManage from '@/views/channels/account-manage.vue'
import channelAccountApi from '@/api/channelAccount'
import channelCatalogApi from '@/api/channelCatalog'
import { listAgents } from '@/api/aiAgent'
import { listSystemUsers } from '@/api/systemUser'
import { settle } from './settle-helper'

vi.mock('@/api/channelAccount', () => ({ default: {
  getAccount: vi.fn(), listLeadMiningAgents: vi.fn(),
  updateAccount: vi.fn(), createAccount: vi.fn()
} }))
vi.mock('@/api/channelCatalog', () => ({ default: {
  catalog: vi.fn(), managedAccounts: vi.fn()
} }))
vi.mock('@/api/channelGroup', () => ({ listChannelGroupOptions: vi.fn().mockResolvedValue({ list: [{ group_code: 'sagex', name: 'SageX' }, { group_code: 'relay_inbound', name: '入站中继' }, { group_code: 'relay_direct', name: '直连发送' }, { group_code: 'relay_api', name: '接口中继' }, { group_code: 'custom', name: '通用回调' }] }) }))
vi.mock('@/api/aiAgent', () => ({ listAgents: vi.fn().mockResolvedValue([{ id: 41, name: '客服回复', agent_type: 'customer_service' }]) }))
vi.mock('@/api/customerProfileAgent', () => ({ customerProfileAgentApi: { listAgents: vi.fn().mockResolvedValue([]) } }))
vi.mock('@/api/systemUser', () => ({ listSystemUsers: vi.fn().mockResolvedValue({ list: [] }) }))

vi.mock('@/api/supplyChain', () => ({
  listSupplyChainAgents: vi.fn().mockResolvedValue([]),
  listSupplyChainBindings: vi.fn().mockResolvedValue([]),
  saveSupplyChainAccountBinding: vi.fn().mockResolvedValue({})
}))


const account = { id: 1, group_code: 'sagex', name: '客服账号', status: 1, self_identify_name: '客服', auto_reply_agent_id: 41 }
const defaults = {
  group_reply_enabled: false,
  group_reply_message_threshold: 1,
  group_lead_enabled: false,
  group_lead_message_threshold: 20,
  private_reply_enabled: false,
  private_reply_message_threshold: 1,
  private_lead_enabled: false,
  private_lead_message_threshold: 2
}
const mountPage = (props = {}) => mount(AccountManage, { props, global: { plugins: [createPinia(), ElementPlus, i18n] } })
const clickButton = async (wrapper, text) => {
  await wrapper.findAll('button').find(button => button.text() === text).trigger('click')
  await settle(wrapper)
}

beforeEach(() => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  channelCatalogApi.catalog.mockResolvedValue({ channels: [{ id: 2, code: 'legacy', name: '历史接入', label: '历史接入', enabled: true }], accounts: [] })
  channelCatalogApi.managedAccounts.mockResolvedValue({ list: [{ ...account, ...defaults }] })
  channelAccountApi.getAccount.mockResolvedValue({ ...account, ...defaults, owner_user_ids: [], data_scope: '{}' })
  channelAccountApi.listLeadMiningAgents.mockResolvedValue([])
  channelAccountApi.updateAccount.mockResolvedValue({})
})

describe('渠道账号消息策略', () => {
  it('只在编辑已保存账号时显示按需运行检查', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      expect(wrapper.find('[data-testid="account-runtime-check"]').exists()).toBe(false)
      await clickButton(wrapper, '新增账号')
      expect(wrapper.find('[data-testid="account-runtime-check"]').exists()).toBe(false)
      await clickButton(wrapper, '取消')
      await clickButton(wrapper, '编辑')
      expect(wrapper.find('[data-testid="account-runtime-check"]').exists()).toBe(true)
    } finally { wrapper.unmount() }
  })

  it('接续人员和智能体时显式选择再加入草稿，不能自动开启回复', async () => {
    listSystemUsers.mockResolvedValueOnce({ list: [{ id: 7, real_name: '测试员工', status: 1 }] })
    listAgents.mockResolvedValueOnce([{ id: 41, name: '客服回复', agent_type: 'customer_service', status: 1 }])
    const wrapper = mountPage({ suggestedOwnerId: '7', suggestedReplyAgentId: '41' })
    try {
      await settle(wrapper)
      await clickButton(wrapper, '新增账号')
      expect(wrapper.vm.form.ownerUserIDs).toEqual([])
      expect(wrapper.vm.form.auto_reply_agent_id).toBeNull()
      await wrapper.get('[data-testid="apply-owner"]').trigger('click')
      await wrapper.get('[data-testid="apply-reply"]').trigger('click')
      expect(wrapper.vm.form).toMatchObject({ ownerUserIDs: ['7'], auto_reply_agent_id: 41, private_reply_enabled: false, group_reply_enabled: false })
      expect(channelAccountApi.createAccount).not.toHaveBeenCalled()
    } finally { wrapper.unmount() }
  })

  it('负责人预览只在草稿中选中负责人后出现', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '新增账号')
      expect(wrapper.find('[data-testid="owner-notify-preview"]').exists()).toBe(false)
      wrapper.vm.form.ownerUserIDs = ['7']
      await settle(wrapper)
      expect(wrapper.find('[data-testid="owner-notify-preview"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="owner-notify-preview-start"]').exists()).toBe(true)
    } finally { wrapper.unmount() }
  })

  it('停用的智能体不可继续绑定，既有阈值保持原值', async () => {
    listAgents.mockResolvedValueOnce([{ id: 41, name: '客服回复', agent_type: 'customer_service', status: 0 }])
    channelAccountApi.getAccount.mockResolvedValueOnce({ ...account, group_reply_enabled: true, group_profile_message_threshold: 31 })
    const wrapper = mountPage({ suggestedReplyAgentId: '41' })
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      expect(wrapper.find('[data-testid="apply-reply"]').exists()).toBe(false)
      await clickButton(wrapper, '保存')
      expect(channelAccountApi.updateAccount).not.toHaveBeenCalled()
      await wrapper.get('[data-testid="remove-reply"]').trigger('click')
      await clickButton(wrapper, '保存')
      expect(channelAccountApi.updateAccount).toHaveBeenCalledWith(1, expect.objectContaining({ group_profile_message_threshold: 31 }))
    } finally { wrapper.unmount() }
  })
  it('接入页分组用于首次查询和新增，重置后不再套用', async () => {
    const wrapper = mountPage({ initialGroupCode: 'sagex', entrySource: 'access' })
    try {
      await settle(wrapper)
      expect(channelCatalogApi.managedAccounts).toHaveBeenCalledExactlyOnceWith({ group_code: 'sagex', keyword: '' })
      await clickButton(wrapper, '新增账号')
      expect(wrapper.vm.form.group_code).toBe('sagex')
      expect(wrapper.find('[data-testid="policy-reply"]').exists()).toBe(false)
      await clickButton(wrapper, '取消')
      await clickButton(wrapper, '重置')
      await clickButton(wrapper, '新增账号')
      expect(wrapper.vm.form.group_code).toBe('')
    } finally { wrapper.unmount() }
  })

  it('未知分组不带入新增，也不发起未知组查询', async () => {
    const wrapper = mountPage({ initialGroupCode: 'unknown' })
    try {
      await settle(wrapper)
      expect(channelCatalogApi.managedAccounts).toHaveBeenCalledExactlyOnceWith({ group_code: undefined, keyword: '' })
      await clickButton(wrapper, '新增账号')
      expect(wrapper.vm.form.group_code).toBe('')
    } finally { wrapper.unmount() }
  })

  it('暂停保留绑定和阈值；解除绑定同时清两个范围', async () => {
    channelAccountApi.getAccount.mockResolvedValueOnce({ ...account, group_reply_enabled: true, private_reply_enabled: true, private_reply_message_threshold: 5 })
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      await wrapper.get('[data-testid="reply-pause"]').trigger('click')
      expect(wrapper.get('[data-testid="policy-reply"]').text()).toContain('保留绑定')
      expect(wrapper.vm.form).toMatchObject({ auto_reply_agent_id: 41, group_reply_enabled: false, private_reply_enabled: false, private_reply_message_threshold: 5 })
      await wrapper.get('[data-testid="private-reply-enabled"]').trigger('click')
      await wrapper.get('[data-testid="remove-reply"]').trigger('click')
      await clickButton(wrapper, '保存')
      expect(channelAccountApi.updateAccount).toHaveBeenCalledWith(1, expect.objectContaining({ auto_reply_agent_id: null, group_reply_enabled: false, private_reply_enabled: false, private_reply_message_threshold: 5 }))
    } finally { wrapper.unmount() }
  })

  it('账号缺少对应智能体时标明哪一项需要补齐', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      await wrapper.get('[data-testid="add-lead"]').trigger('click')
      await clickButton(wrapper, '保存')
      expect(wrapper.get('[data-testid="issue-lead"]').text()).toContain('线索发现')
      expect(channelAccountApi.updateAccount).not.toHaveBeenCalled()
    } finally { wrapper.unmount() }
  })

  it('客户画像群聊默认100条、单聊默认1条，添加能力时两个范围都暂停', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '新增账号')
      const guide = wrapper.get('[data-testid="account-message-policy-guide"]').text()
      expect(guide).toContain('回复默认群聊20条、单聊2条')
      expect(guide).toContain('线索发现默认群聊20条、单聊2条')
      expect(guide).toContain('画像默认群聊100条、单聊1条')
      await wrapper.get('[data-testid="add-profile"]').trigger('click')
      expect(wrapper.vm.form).toMatchObject({ group_profile_enabled: false, private_profile_enabled: false })
      await wrapper.get('[data-testid="group-profile-enabled"]').trigger('click')
      await wrapper.get('[data-testid="private-profile-enabled"]').trigger('click')
      await settle(wrapper)
      expect(wrapper.get('[data-testid="group-profile-threshold"] input').element.value).toBe('100')
      expect(wrapper.get('[data-testid="private-profile-threshold"] input').element.value).toBe('1')
    } finally { wrapper.unmount() }
  })

  it('四个开关关闭时阈值隐藏，显式回复阈值1保持不变', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      expect(wrapper.get('[data-testid="group-reply-enabled"] [role="switch"]').attributes('aria-checked')).toBe('false')
      expect(wrapper.get('[data-testid="private-reply-enabled"] [role="switch"]').attributes('aria-checked')).toBe('false')
      expect(wrapper.find('[data-testid="group-reply-threshold"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="private-reply-threshold"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="group-lead-threshold"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="private-lead-threshold"]').exists()).toBe(false)
      await clickButton(wrapper, '保存')
      expect(channelAccountApi.updateAccount).toHaveBeenCalledWith(1, expect.objectContaining(defaults))
      const saved = channelAccountApi.updateAccount.mock.calls[0][1]
      expect(saved).not.toHaveProperty('group_profile_message_threshold')
      expect(saved).not.toHaveProperty('private_profile_message_threshold')
    } finally { wrapper.unmount() }
  })

  it('编辑旧账号时只调整回复阈值不会提交缺失的画像默认值', async () => {
    channelAccountApi.getAccount.mockResolvedValueOnce({ ...account, ...defaults, owner_user_ids: [], data_scope: '{}' })
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      await wrapper.get('[data-testid="group-reply-enabled"]').trigger('click')
      await settle(wrapper)
      await wrapper.get('[data-testid="group-reply-threshold"] input').setValue('3')
      await wrapper.get('[data-testid="group-reply-threshold"] input').trigger('change')
      await clickButton(wrapper, '保存')
      const payload = channelAccountApi.updateAccount.mock.calls[0][1]
      expect(payload).toHaveProperty('group_reply_message_threshold', 3)
      expect(payload).not.toHaveProperty('group_profile_message_threshold')
      expect(payload).not.toHaveProperty('private_profile_message_threshold')
    } finally { wrapper.unmount() }
  })

  it('群聊与单聊回复阈值独立，关闭回复后保留已编辑值', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      await wrapper.get('[data-testid="group-reply-enabled"]').trigger('click')
      await settle(wrapper)
      expect(wrapper.get('[data-testid="group-reply-threshold"] input').attributes('min')).toBe('1')
      expect(wrapper.get('[data-testid="group-reply-threshold"] input').attributes('max')).toBe('10000')
      await wrapper.get('[data-testid="group-reply-threshold"] input').setValue('4')
      await wrapper.get('[data-testid="group-reply-threshold"] input').trigger('change')
      await wrapper.get('[data-testid="group-reply-enabled"]').trigger('click')
      await wrapper.get('[data-testid="private-reply-enabled"]').trigger('click')
      await settle(wrapper)
      expect(wrapper.find('[data-testid="group-reply-threshold"]').exists()).toBe(false)
      await wrapper.get('[data-testid="private-reply-threshold"] input').setValue('7')
      await wrapper.get('[data-testid="private-reply-threshold"] input').trigger('change')
      await clickButton(wrapper, '保存')
      expect(channelAccountApi.updateAccount).toHaveBeenCalledWith(1, expect.objectContaining({
        ...defaults,
        group_reply_message_threshold: 4,
        private_reply_enabled: true,
        private_reply_message_threshold: 7
      }))
    } finally { wrapper.unmount() }
  })

  it('旧列表和详情接口省略回复阈值时使用群聊20条和单聊2条', async () => {
    channelCatalogApi.managedAccounts.mockResolvedValueOnce({ list: [account] })
    channelAccountApi.getAccount.mockResolvedValueOnce({ ...account, owner_user_ids: [], data_scope: '{}' })
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      await wrapper.get('[data-testid="group-reply-enabled"]').trigger('click')
      await wrapper.get('[data-testid="private-reply-enabled"]').trigger('click')
      await settle(wrapper)
      expect(wrapper.get('[data-testid="group-reply-threshold"] input').element.value).toBe('20')
      expect(wrapper.get('[data-testid="private-reply-threshold"] input').element.value).toBe('2')
      expect(wrapper.get('[data-testid="group-reply-threshold"] input').attributes('min')).toBe('1')
      expect(wrapper.get('[data-testid="group-reply-threshold"] input').attributes('max')).toBe('10000')
      expect(wrapper.get('[data-testid="private-reply-threshold"] input').attributes('min')).toBe('1')
      expect(wrapper.get('[data-testid="private-reply-threshold"] input').attributes('max')).toBe('10000')
      await clickButton(wrapper, '保存')
      const payload = channelAccountApi.updateAccount.mock.calls[0][1]
      expect(payload).toMatchObject({ group_reply_enabled: true, private_reply_enabled: true })
      expect(Object.keys(payload).filter(key => key.endsWith('_message_threshold'))).toEqual([])
    } finally { wrapper.unmount() }
  })

  it('群聊和单聊独立，关闭线索后保留已编辑阈值', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      await wrapper.get('[data-testid="add-lead"]').trigger('click')
      await wrapper.get('[data-testid="group-lead-enabled"]').trigger('click')
      await settle(wrapper)
      await wrapper.get('[data-testid="group-lead-threshold"] input').setValue('37')
      await wrapper.get('[data-testid="group-lead-threshold"] input').trigger('change')
      await wrapper.get('[data-testid="private-reply-enabled"]').trigger('click')
      await wrapper.get('[data-testid="group-lead-enabled"]').trigger('click')
      await settle(wrapper)
      expect(wrapper.find('[data-testid="group-lead-threshold"]').exists()).toBe(false)
      await wrapper.get('[data-testid="remove-lead"]').trigger('click')
      await clickButton(wrapper, '保存')
      expect(channelAccountApi.updateAccount).toHaveBeenCalledWith(1, expect.objectContaining({
        ...defaults, private_reply_enabled: true, group_lead_message_threshold: 37
      }))
    } finally { wrapper.unmount() }
  })

  it('详情覆盖列表中的旧策略，加载失败不能覆盖账号信息', async () => {
    channelAccountApi.getAccount.mockResolvedValueOnce({ ...account, ...defaults, group_reply_enabled: true, private_lead_enabled: true, private_lead_message_threshold: 7 })
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      expect(wrapper.get('[data-testid="group-reply-enabled"] [role="switch"]').attributes('aria-checked')).toBe('true')
      expect(wrapper.get('[data-testid="private-lead-threshold"] input').element.value).toBe('7')
      await clickButton(wrapper, '取消')
      channelAccountApi.getAccount.mockRejectedValueOnce(new Error('offline'))
      await clickButton(wrapper, '编辑')
      const save = wrapper.findAll('button').find(button => button.text() === '保存')
      expect(save.attributes('disabled')).toBeDefined()
      await save.trigger('click')
      expect(channelAccountApi.updateAccount).not.toHaveBeenCalled()
    } finally { wrapper.unmount() }
  })

  it('清空关键词后重新请求并恢复完整账号列表', async () => {
    const anotherAccount = { ...account, id: 2, name: '售后账号' }
    channelCatalogApi.managedAccounts.mockImplementation(async ({ keyword }) => ({
      list: keyword ? [account] : [account, anotherAccount]
    }))
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      expect(wrapper.get('.el-table').text()).toContain('售后账号')
      const keywordInput = wrapper.get('input[placeholder="账号名称/识别码"]')
      await keywordInput.setValue('客服')
      await keywordInput.trigger('keyup.enter')
      await settle(wrapper)
      expect(wrapper.get('.el-table').text()).not.toContain('售后账号')
      await wrapper.get('.el-input:has(input[placeholder="账号名称/识别码"])').trigger('mouseenter')
      await wrapper.get('.el-input:has(input[placeholder="账号名称/识别码"]) .el-input__clear').trigger('click')
      await settle(wrapper)
      expect(keywordInput.element.value).toBe('')
      expect(channelCatalogApi.managedAccounts).toHaveBeenLastCalledWith({ group_code: undefined, keyword: '' })
      expect(wrapper.get('.el-table').text()).toContain('售后账号')
    } finally { wrapper.unmount() }
  })

  it('空账号列表提供配置起点和消息策略说明', async () => {
    channelCatalogApi.managedAccounts.mockResolvedValueOnce({ list: [] })
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      expect(wrapper.get('[data-testid="account-message-policy-guide"]').text()).toContain('群聊')
      expect(wrapper.get('[data-testid="accounts-empty"]').text()).toContain('新增账号')
    } finally { wrapper.unmount() }
  })

  it('停用账号但仍有启用的模块或消息策略时显示告警', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      expect(wrapper.find('[data-testid="account-disabled-policy-warning"]').exists()).toBe(false)
      await wrapper.get('[data-testid="account-status-enabled"]').trigger('click')
      await settle(wrapper)
      const warning = wrapper.get('[data-testid="account-disabled-policy-warning"]')
      expect(warning.text()).toContain(i18n.global.t('channels.disabledWithPolicyWarning'))
      await clickButton(wrapper, '保存')
      expect(channelAccountApi.updateAccount).toHaveBeenCalledWith(1, expect.objectContaining({ status: 0 }))
    } finally { wrapper.unmount() }
  })

  it('新增停用账号未开启任何模块或策略时不显示告警，开启策略后才显示', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '新增账号')
      await wrapper.get('[data-testid="account-status-enabled"]').trigger('click')
      await settle(wrapper)
      expect(wrapper.find('[data-testid="account-disabled-policy-warning"]').exists()).toBe(false)
      await wrapper.get('[data-testid="add-reply"]').trigger('click')
      await wrapper.get('[data-testid="group-reply-enabled"]').trigger('click')
      await settle(wrapper)
      expect(wrapper.get('[data-testid="account-disabled-policy-warning"]').text())
        .toContain(i18n.global.t('channels.disabledWithPolicyWarning'))
    } finally { wrapper.unmount() }
  })

  it.each(['zh', 'en', 'ja', 'de', 'ru', 'pt', 'fr', 'es', 'ar'])('%s 包含全部策略文案', language => {
    const channels = i18n.global.getLocaleMessage(language).channels
    for (const key of ['messagePolicyTitle', 'messagePolicyHint', 'groupReplyEnabled', 'groupReplyThreshold', 'groupLeadEnabled',
      'groupLeadThreshold', 'privateReplyEnabled', 'privateLeadEnabled', 'privateLeadThreshold',
      'privateReplyThreshold', 'replyThresholdHint', 'messageThresholdHint', 'accountsEmptyHint', 'disabledWithPolicyWarning']) {
      expect(channels, `${language}.${key}`).toHaveProperty(key)
      expect(i18n.global.t(`channels.${key}`, {}, { locale: language })).not.toBe(`channels.${key}`)
    }
  })
})

describe('渠道账号分组隔离', () => {
  it('渠道账号筛选和新增表单改用表驱动分组下拉，不再使用内置品牌下拉', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      expect(wrapper.find('[data-testid="account-filter-group"]').exists()).toBe(true)
      expect(wrapper.findComponent({ name: 'ChannelSelect' }).exists()).toBe(false)
      await clickButton(wrapper, '新增账号')
      expect(wrapper.find('[data-testid="account-form-group"]').exists()).toBe(true)
    } finally { wrapper.unmount() }
  })

  it('渠道账号管理不再展示平台关联列', async () => {
    channelCatalogApi.catalog.mockResolvedValue({
      channels: [{ id: 2, code: 'legacy_a', name: '历史接入 A', label: '历史接入 A', enabled: true }],
      accounts: [{ id: 1, group_code: 'relay_api', name: '接入账号', platform_account_id: 9, identify_code: 'cid_legacy' }]
    })
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      expect(wrapper.get('.el-table').text()).not.toContain('平台关联')
      expect(wrapper.get('.el-table').text()).toContain('客服账号')
    } finally { wrapper.unmount() }
  })
})

it('A5 重置同时清除首次新增分组', async () => {
  const wrapper = mountPage({ initialGroupCode: 'sagex', entrySource: 'access' })
  try {
    await settle(wrapper)
    await clickButton(wrapper, '重置')
    expect(channelCatalogApi.managedAccounts).toHaveBeenLastCalledWith({ group_code: undefined, keyword: '' })
    await clickButton(wrapper, '新增账号')
    expect(wrapper.vm.form.group_code).toBe('')
  } finally { wrapper.unmount() }
})

it('A6 区分各能力的操作与智能体', async () => {
  channelAccountApi.listLeadMiningAgents.mockResolvedValueOnce([{ id: 51, agent_type: 'lead_mining', name: '找线索', status: 1 }])
  channelAccountApi.getAccount.mockResolvedValueOnce({ ...account, lead_mining_agent_id: 51, group_reply_enabled: true, group_lead_enabled: true })
  const wrapper = mountPage()
  try {
    await settle(wrapper)
    await clickButton(wrapper, '编辑')
    expect(wrapper.get('[data-testid="policy-reply"]').text()).toContain('客服回复')
    expect(wrapper.get('[data-testid="policy-lead"]').text()).toContain('找线索')
    expect(wrapper.get('[data-testid="reply-pause"]').text()).toContain('自动回复')
    expect(wrapper.get('[data-testid="remove-lead"]').text()).toContain('线索发现')
  } finally { wrapper.unmount() }
})

it('A7 允许暂停已有停用助手并保留阈值', async () => {
  listAgents.mockResolvedValueOnce([{ id: 41, name: '客服回复', agent_type: 'customer_service', status: 0 }])
  channelAccountApi.getAccount.mockResolvedValueOnce({ ...account, group_reply_enabled: true, group_reply_message_threshold: 8 })
  const wrapper = mountPage()
  try {
    await settle(wrapper)
    await clickButton(wrapper, '编辑')
    await wrapper.get('[data-testid="reply-pause"]').trigger('click')
    await clickButton(wrapper, '保存')
    expect(channelAccountApi.updateAccount).toHaveBeenCalledExactlyOnceWith(1, expect.objectContaining({ auto_reply_agent_id: 41, group_reply_enabled: false, private_reply_enabled: false, group_reply_message_threshold: 8 }))
  } finally { wrapper.unmount() }
})

it('账号弹窗创建助手后保留草稿并等待人工采纳', async () => {
  const pinia = createPinia()
  useUserStore(pinia).setUserInfo({ role: 'admin' })
  const permission = usePermissionStore(pinia)
  permission.menusLoaded = true
  permission.menus = [{ key: 'aiAgentCreate', path: '/aiAgent/create' }, { key: 'channelAccount', path: '/channels/accounts' }]
  const wrapper = mount(AccountManage, { global: { plugins: [pinia, ElementPlus, i18n], stubs: { ReplyAgentEditor: { name: 'ReplyAgentEditor', props: ['embedded'], emits: ['created', 'cancel'], template: '<div />' } } } })
  try {
    await settle(wrapper)
    await clickButton(wrapper, '新增账号')
    Object.assign(wrapper.vm.form, { group_code: 'sagex', remark: '保留草稿' })
    await wrapper.get('[data-testid="create-reply-agent"]').trigger('click')
    await settle(wrapper)
    const editor = wrapper.getComponent({ name: 'ReplyAgentEditor' })
    expect(editor.props('embedded')).toBe(true)
    editor.vm.$emit('created', { id: 88, name: '新助手', agent_type: 'customer_service', status: 1 })
    await settle(wrapper)
    expect(wrapper.vm.form.auto_reply_agent_id).toBeNull()
    await wrapper.get('[data-testid="apply-reply"]').trigger('click')
    expect(wrapper.vm.form).toMatchObject({ group_code: 'sagex', remark: '保留草稿', auto_reply_agent_id: 88, group_reply_enabled: false, private_reply_enabled: false })
    expect(channelAccountApi.createAccount).not.toHaveBeenCalled()
  } finally { wrapper.unmount() }
})
