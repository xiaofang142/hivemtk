import { describe, expect, it, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createPinia, setActivePinia } from 'pinia'
import i18n from '@/i18n'
import ChannelManage from '@/views/channels/channel-manage.vue'
import AccountManage from '@/views/channels/account-manage.vue'
import channelAccountApi from '@/api/channelAccount'
import channelCatalogApi from '@/api/channelCatalog'
import * as channelConstants from '@/constants/channel'
import { useChannelGroupStore } from '@/stores/channelGroup'
import { useUserStore } from '@/stores/user'
import { settle, settleBody } from './settle-helper'

const groupApi = vi.hoisted(() => ({
  listChannelGroups: vi.fn(),
  listChannelGroupOptions: vi.fn()
}))

vi.mock('@/api/channelAccount', () => ({ default: {
  listChannels: vi.fn(), listAccounts: vi.fn(), getAccount: vi.fn(),
  listLeadMiningAgents: vi.fn(), updateAccount: vi.fn(), updateChannel: vi.fn(),
  deleteAccount: vi.fn(), createAccount: vi.fn(), conversationContext: vi.fn()
} }))
vi.mock('@/api/channelCatalog', () => ({ default: {
  catalog: vi.fn(), setTenantEnabled: vi.fn(), managedAccounts: vi.fn(),
  updateManagedAccount: vi.fn(), setAccountStatus: vi.fn()
} }))
vi.mock('@/api/channelGroup', () => ({
  listChannelGroups: groupApi.listChannelGroups,
  listChannelGroupOptions: groupApi.listChannelGroupOptions
}))
vi.mock('@/api/aiAgent', () => ({ listAgents: vi.fn().mockResolvedValue([]) }))
vi.mock('@/api/customerProfileAgent', () => ({ customerProfileAgentApi: { listAgents: vi.fn().mockResolvedValue([]) } }))
vi.mock('@/api/systemUser', () => ({ listSystemUsers: vi.fn().mockResolvedValue({ list: [] }) }))
vi.mock('@/api/supplyChain', () => ({
  listSupplyChainAgents: vi.fn().mockResolvedValue([]),
  listSupplyChainBindings: vi.fn().mockResolvedValue([]),
  saveSupplyChainAccountBinding: vi.fn().mockResolvedValue({})
}))

const GROUPS = [
  { group_code: 'sagex', name: 'SageX 采集与桥接', direction: 'both', outbound_path: 'bridge_outbox', capabilities: { bridge_outbox: true }, enabled: true, sort_order: 10 },
  { group_code: 'relay_inbound', name: '入站中继', direction: 'inbound', outbound_path: 'none', capabilities: { webhook: true }, enabled: true, sort_order: 20 },
  { group_code: 'relay_direct', name: '直连发送', direction: 'outbound', outbound_path: 'direct_api', capabilities: { webhook: true }, enabled: true, sort_order: 40 },
  { group_code: 'relay_api', name: '接口中继', direction: 'both', outbound_path: 'direct_api', capabilities: { webhook: true }, enabled: true, sort_order: 50 },
  { group_code: 'custom', name: '通用回调', direction: 'both', outbound_path: 'direct_api', capabilities: { webhook: true }, enabled: true, sort_order: 120 }
]

beforeEach(() => {
  i18n.global.locale.value = 'zh'
  setActivePinia(createPinia())
  vi.clearAllMocks()
  groupApi.listChannelGroups.mockResolvedValue({ list: GROUPS })
  groupApi.listChannelGroupOptions.mockResolvedValue({ list: GROUPS })
  channelAccountApi.listChannels.mockResolvedValue({ list: [{ id: 2, name: '历史渠道', code: 'legacy', type: 'dm', remark: '渠道备注', enabled: true }] })
  channelAccountApi.listAccounts.mockResolvedValue({ list: [{ id: 1, channel_id: 2, group_code: 'sagex', name: '示例公司客服账号', type: 'group', status: 1, self_identify_name: '示例公司客服' }] })
  channelAccountApi.getAccount.mockResolvedValue({ remark: '账号备注', owner_user_ids: [], data_scope: '{}' })
  channelAccountApi.listLeadMiningAgents.mockResolvedValue([])
  channelCatalogApi.catalog.mockResolvedValue({
    channels: [{ id: 2, code: 'legacy', name: '历史渠道', label: '历史渠道', enabled: true }],
    accounts: []
  })
  channelCatalogApi.managedAccounts.mockResolvedValue({ list: [{ id: 1, channel_id: 2, group_code: 'sagex', name: '示例公司客服账号', type: 'group', status: 1, self_identify_name: '示例公司客服' }] })
})

const mountPage = (Component) => mount(Component, { global: { plugins: [createPinia(), ElementPlus, i18n] } })

const clickButton = async (wrapper, text) => {
  await wrapper.findAll('button').find(button => button.text() === text).trigger('click')
  await settle(wrapper)
}

describe('渠道分组与会话类型分离', () => {
  it('渠道下拉来自表驱动分组接口，不再内置品牌选项表', async () => {
    expect(channelConstants).not.toHaveProperty('CHANNEL_OPTIONS')
    expect(channelConstants).not.toHaveProperty('CHANNEL_LABEL_ALIAS')
    expect(channelConstants.channelGroupTagType({ direction: 'both' })).toBe('primary')
    expect(channelConstants.channelGroupTagType({ direction: 'outbound', experimental: true })).toBe('warning')
    expect(channelConstants.channelGroupCapabilityKeys({ capabilities: { bridge_outbox: true, ignored: false } })).toEqual(['bridge_outbox'])
    const store = useChannelGroupStore()
    await store.ensure()
    expect(store.groups.map(group => group.group_code)).toEqual(['sagex', 'relay_inbound', 'relay_direct', 'relay_api', 'custom'])
    expect(groupApi.listChannelGroupOptions).toHaveBeenCalledTimes(1)
    expect(store.label('sagex')).toBe('SageX 采集与桥接')
    expect(store.hasCapability('sagex', 'bridge_outbox')).toBe(true)
  })

  it('渠道分组列表展示配置表能力，不提供品牌专属编辑', async () => {
    const wrapper = mountPage(ChannelManage)
    try {
      await settle(wrapper)
      expect(wrapper.text()).toContain('SageX 采集与桥接')
      expect(wrapper.text()).toContain('入站中继')
      expect(wrapper.text()).toContain('bridge_outbox')
      expect(wrapper.findAll('th').map(cell => cell.text())).not.toContain('类型')
      expect(wrapper.findAll('button').some(button => button.text() === '编辑')).toBe(false)
      expect(wrapper.find('.el-table').findAll('button').some(button => button.text() === '保存')).toBe(false)
      expect(channelCatalogApi.setTenantEnabled).not.toHaveBeenCalled()
    } finally { wrapper.unmount() }
  })

  it('分组列表只展示分组编码与能力，不混入历史品牌接入记录', async () => {
    groupApi.listChannelGroups.mockResolvedValueOnce({ list: [{ group_code: 'sagex', name: 'SageX 采集与桥接', enabled: true, remark: '统一接入' }] })
    const wrapper = mountPage(ChannelManage)
    try {
      await settle(wrapper)
      expect(wrapper.find('[data-testid="legacy-service-bindings"]').exists()).toBe(false)
      expect(wrapper.get('.el-table').text()).toContain('sagex')
      expect(wrapper.get('.el-table').text()).toContain('统一接入')
      expect(wrapper.text()).not.toContain('sagex-t18')
    } finally { wrapper.unmount() }
  })

  it('清空分组关键词后重新请求并恢复全部分组', async () => {
    const groups = [
      { group_code: 'sagex', name: 'SageX 采集与桥接', enabled: true, remark: '额外分组记录' },
      { group_code: 'custom', name: '通用回调', enabled: true }
    ]
    groupApi.listChannelGroups.mockImplementation(async ({ keyword }) => ({
      list: keyword ? [groups[1]] : groups
    }))
    const wrapper = mountPage(ChannelManage)
    try {
      await settle(wrapper)
      expect(wrapper.get('.el-table').text()).toContain('额外分组记录')
      const keywordInput = wrapper.get('input[placeholder="分组编码/名称"]')
      await keywordInput.setValue('custom')
      await clickButton(wrapper, '查询')
      expect(wrapper.get('.el-table').text()).not.toContain('额外分组记录')
      await wrapper.get('.el-input:has(input[placeholder="分组编码/名称"])').trigger('mouseenter')
      await wrapper.get('.el-input:has(input[placeholder="分组编码/名称"]) .el-input__clear').trigger('click')
      await settle(wrapper)
      expect(keywordInput.element.value).toBe('')
      expect(groupApi.listChannelGroups).toHaveBeenLastCalledWith({ keyword: '' })
      expect(wrapper.get('.el-table').text()).toContain('额外分组记录')
    } finally { wrapper.unmount() }
  })

  it('账号编辑无需品牌渠道或会话类型选择，保存详情备注', async () => {
    const wrapper = mountPage(AccountManage)
    try {
      await settle(wrapper)
      expect(wrapper.text()).toContain('示例公司客服账号')
      expect(wrapper.findAll('th').map(cell => cell.text())).not.toContain('类型')
      await clickButton(wrapper, '编辑')
      expect(wrapper.find('.el-dialog').text()).not.toContain('会话类型')
      await clickButton(wrapper, '保存')
      expect(channelAccountApi.updateAccount).toHaveBeenCalledWith(1, expect.objectContaining({ remark: '账号备注', group_code: 'sagex' }))
      expect(channelAccountApi.updateAccount.mock.calls[0][1]).not.toHaveProperty('type')
    } finally { wrapper.unmount() }
  })

  it('管理员在业务账号页看到平台应用凭据入口与分层提示', async () => {
    const pinia = createPinia()
    useUserStore(pinia).setUserInfo({ role: 'admin' })
    const wrapper = mount(AccountManage, { global: { plugins: [pinia, ElementPlus, i18n] } })
    try {
      await settle(wrapper)
      expect(wrapper.get('[data-testid="account-adapter-accounts-entry"]').attributes('href')).toBe('#/channels/adapters')
      expect(wrapper.get('[data-testid="account-adapter-layer-guide"]').text()).toContain('平台应用')
    } finally { wrapper.unmount() }
  })

  it('自他判断名称（发送者标记）列表可见，清空标记拒绝保存', async () => {
    const wrapper = mountPage(AccountManage)
    try {
      await settle(wrapper)
      expect(wrapper.findAll('th').map(cell => cell.text())).toContain('发送者标记')
      expect(wrapper.text()).toContain('示例公司客服')
      await clickButton(wrapper, '编辑')
      expect(wrapper.find('.el-dialog').text()).toContain('自他判断名称（上报发送者标记）')
      const markInput = wrapper.findAll('.el-dialog input').find(
        input => input.attributes('placeholder') === '请输入上报消息里的发送者名称，如「示例公司客服」'
      )
      expect(markInput).toBeTruthy()
      await markInput.setValue('')
      await clickButton(wrapper, '保存')
      expect(channelAccountApi.updateAccount).not.toHaveBeenCalled()
      await settleBody()
      expect(document.body.textContent).toContain('自他判断名称（上报发送者标记）必填')
    } finally { wrapper.unmount() }
  })
})
