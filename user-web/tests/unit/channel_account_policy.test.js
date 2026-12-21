import { beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import i18n from '@/i18n'
import AccountManage from '@/views/channels/account-manage.vue'
import channelAccountApi from '@/api/channelAccount'
import channelCatalogApi from '@/api/channelCatalog'
import { settle } from './settle-helper'

vi.mock('@/api/channelAccount', () => ({ default: {
  listChannels: vi.fn(), getAccount: vi.fn(), listLeadMiningAgents: vi.fn(),
  updateAccount: vi.fn(), createAccount: vi.fn()
} }))
vi.mock('@/api/channelCatalog', () => ({ default: {
  catalog: vi.fn(), managedAccounts: vi.fn()
} }))
vi.mock('@/api/aiAgent', () => ({ listAgents: vi.fn().mockResolvedValue([{ id: 41, name: '客服回复', agent_type: 'customer_service' }]) }))
vi.mock('@/api/customerProfileAgent', () => ({ customerProfileAgentApi: { listAgents: vi.fn().mockResolvedValue([]) } }))
vi.mock('@/api/systemUser', () => ({ listSystemUsers: vi.fn().mockResolvedValue({ list: [] }) }))

vi.mock('@/api/supplyChain', () => ({
  listSupplyChainAgents: vi.fn().mockResolvedValue([]),
  listSupplyChainBindings: vi.fn().mockResolvedValue([]),
  saveSupplyChainAccountBinding: vi.fn().mockResolvedValue({})
}))


const account = { id: 1, channel_id: 2, name: '客服账号', status: 1, self_identify_name: '客服', auto_reply_agent_id: 41 }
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
const mountPage = () => mount(AccountManage, { global: { plugins: [createPinia(), ElementPlus, i18n] } })
const clickButton = async (wrapper, text) => {
  await wrapper.findAll('button').find(button => button.text() === text).trigger('click')
  await settle(wrapper)
}

beforeEach(() => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  channelAccountApi.listChannels.mockResolvedValue({ list: [{ id: 2, code: 'qq', name: 'QQ', enabled: true }] })
  channelCatalogApi.catalog.mockResolvedValue({ channels: [{ id: 2, code: 'qq', name: 'QQ', label: 'QQ', enabled: true }], accounts: [] })
  channelCatalogApi.managedAccounts.mockResolvedValue({ list: [{ ...account, ...defaults }] })
  channelAccountApi.getAccount.mockResolvedValue({ ...account, ...defaults, owner_user_ids: [], data_scope: '{}' })
  channelAccountApi.listLeadMiningAgents.mockResolvedValue([])
  channelAccountApi.updateAccount.mockResolvedValue({})
})

describe('渠道账号消息策略', () => {
  it('列表与表单展示四个有效阈值，群聊与单聊画像按新消息触发', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '新增账号')
      const guide = wrapper.get('[data-testid="account-message-policy-guide"]').text()
      expect(guide).toContain('回复默认群聊20条、单聊2条')
      expect(guide).toContain('线索发现默认群聊20条、单聊2条')
      expect(guide).toContain('客户画像有新消息时自动整理')
      expect(wrapper.get('.el-dialog').text()).toContain(guide)
      await wrapper.get('[data-testid="group-profile-enabled"]').trigger('click')
      await wrapper.get('[data-testid="private-profile-enabled"]').trigger('click')
      await settle(wrapper)
      expect(wrapper.find('[data-testid="group-profile-threshold"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="private-profile-threshold"]').exists()).toBe(false)
      expect(wrapper.get('.el-dialog').text()).not.toContain('达到阈值后，异步分析客户画像')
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
      expect(channelAccountApi.updateAccount).toHaveBeenCalledWith(1, expect.objectContaining({
        ...defaults,
        group_reply_enabled: true,
        group_reply_message_threshold: 20,
        private_reply_enabled: true,
        private_reply_message_threshold: 2
      }))
    } finally { wrapper.unmount() }
  })

  it('群聊和单聊独立，关闭线索后保留已编辑阈值', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      await clickButton(wrapper, '编辑')
      await wrapper.get('[data-testid="group-lead-enabled"]').trigger('click')
      await settle(wrapper)
      await wrapper.get('[data-testid="group-lead-threshold"] input').setValue('37')
      await wrapper.get('[data-testid="group-lead-threshold"] input').trigger('change')
      await wrapper.get('[data-testid="private-reply-enabled"]').trigger('click')
      await wrapper.get('[data-testid="group-lead-enabled"]').trigger('click')
      await settle(wrapper)
      expect(wrapper.find('[data-testid="group-lead-threshold"]').exists()).toBe(false)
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
      expect(channelCatalogApi.managedAccounts).toHaveBeenLastCalledWith({ channel_id: undefined, keyword: '' })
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

describe('渠道账号平台隔离', () => {
  it('渠道账号筛选和新增表单都排除旧平台渠道但保留企业微信监听渠道', async () => {
    const ChannelSelect = (await import('@/components/ChannelSelect.vue')).default
    const channels = [
      { id: 2, code: 'qq', name: 'QQ', label: 'QQ', enabled: true },
      { id: 3, code: 'telegram', name: 'Telegram', label: 'Telegram', enabled: true },
      { id: 4, code: 'wecom', name: '企业微信自建应用', label: '企业微信自建应用', enabled: true },
      { id: 5, code: 'wecomcs', name: '企业微信客服', label: '企业微信客服', enabled: true },
      { id: 6, code: 'wecom_listener', name: '企业微信', label: '企业微信', enabled: true }
    ]
    channelCatalogApi.catalog.mockResolvedValue({ channels, accounts: [] })
    channelAccountApi.listChannels.mockResolvedValue({ list: channels })
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      const selects = wrapper.findAllComponents(ChannelSelect)
      expect(selects.length).toBeGreaterThanOrEqual(1)
      expect(selects[0].props('excludePlatform')).toBe(true)
      expect(selects[0].vm.options.map((option) => option.code)).toEqual(['qq', 'wecom_listener'])
      await clickButton(wrapper, '新增账号')
      expect(wrapper.findAllComponents(ChannelSelect)[1].props('excludePlatform')).toBe(true)
      expect(wrapper.findAllComponents(ChannelSelect)[1].vm.options.map((option) => option.code)).toEqual(['qq', 'wecom_listener'])
    } finally { wrapper.unmount() }
  })

  it('渠道账号管理不再展示平台关联列', async () => {
    channelCatalogApi.catalog.mockResolvedValue({
      channels: [{ id: 2, code: 'telegram', name: 'Telegram', label: 'Telegram', enabled: true }],
      accounts: [{ id: 1, channel_id: 2, name: 'TG 账号', platform: 'telegram', platform_account_id: 9, identify_code: 'cid_tg' }]
    })
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      expect(wrapper.get('.el-table').text()).not.toContain('平台关联')
      expect(wrapper.get('.el-table').text()).toContain('客服账号')
    } finally { wrapper.unmount() }
  })
})
