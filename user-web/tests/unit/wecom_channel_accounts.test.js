import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import ElementPlus, { ElMessage, ElMessageBox } from 'element-plus'
import { useUserStore } from '@/stores/user'
import { http } from '@/utils/request'
import i18n from '@/i18n'
import AccountManage from '@/views/channels/account-manage.vue'
import ChannelSelect from '@/components/ChannelSelect.vue'
import WeComApplications from '@/views/channels/WeComApplications.vue'
import WeComCSAccounts from '@/views/channels/WeComCSAccounts.vue'
import channelAccountApi from '@/api/channelAccount'
import channelCatalogApi from '@/api/channelCatalog'
import channelIdentifyCodeApi from '@/api/channelIdentifyCode'
import { settle } from './settle-helper'

vi.mock('@/api/channelAccount', () => ({ default: {
  listChannels: vi.fn(), getAccount: vi.fn(), listLeadMiningAgents: vi.fn(),
  updateAccount: vi.fn(), createAccount: vi.fn()
} }))
vi.mock('@/api/channelCatalog', () => ({ default: { catalog: vi.fn(), managedAccounts: vi.fn() } }))
vi.mock('@/api/channelIdentifyCode', () => ({ default: { rotateForAccount: vi.fn() } }))
vi.mock('@/api/aiAgent', () => ({ listAgents: vi.fn().mockResolvedValue([{ id: 41, name: '客服', agent_type: 'customer_service' }]) }))
vi.mock('@/api/customerProfileAgent', () => ({ customerProfileAgentApi: { listAgents: vi.fn().mockResolvedValue([]) } }))
vi.mock('@/api/systemUser', () => ({ listSystemUsers: vi.fn().mockResolvedValue({ list: [] }) }))

const endpoint = '/api/wecom/cs-accounts'
const channel = { id: 2, code: 'wecomcs', name: '微信客服', enabled: true }
const linked = { id: 67, channel_id: 2, name: '售后', status: 1, private_reply_enabled: true, private_reply_message_threshold: 1, auto_reply_agent_id: 41 }
const account = {
  id: 9, channel_account_id: 67, account_name: '售后', corp_id: 'corp', open_kfid: 'kf',
  callback_path: '/api/webhook/wecomcs/9?identify_code=old', cursor_updated_at: null, status: 1, ai_agent_enabled: false
}
let wrapper

async function openPage(role = 'admin') {
  const pinia = createPinia()
  useUserStore(pinia).userInfo.role = role
  wrapper = mount(AccountManage, { global: { plugins: [pinia, ElementPlus, i18n] } })
  await settle(wrapper)
}

async function click(selector) {
  await wrapper.get(selector).trigger('click')
  await settle(wrapper)
}

async function openChannelConfig(channelId) {
  await click('[data-testid="account-create"]')
  wrapper.get('.el-dialog').getComponent(ChannelSelect).vm.$emit('change', channelId)
  await settle(wrapper)
}

async function openManagedList(component) {
  wrapper.findComponent(component).vm.open()
  await settle(wrapper)
}

beforeEach(() => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  vi.spyOn(http, 'get').mockImplementation(async path => path === endpoint ? [account] : [])
  vi.spyOn(http, 'post').mockResolvedValue(account)
  vi.spyOn(http, 'put').mockResolvedValue({ ...account, ai_agent_enabled: true })
  channelAccountApi.listChannels.mockResolvedValue({ list: [channel] })
  channelCatalogApi.catalog.mockResolvedValue({ channels: [channel], accounts: [] })
  channelCatalogApi.managedAccounts.mockResolvedValue({ list: [linked] })
  channelAccountApi.getAccount.mockResolvedValue({ ...linked, owner_user_ids: ['11'], data_scope: '{}' })
  channelAccountApi.listLeadMiningAgents.mockResolvedValue([])
  channelAccountApi.updateAccount.mockResolvedValue({})
})

afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
})

describe('企业微信自建应用与成员私聊', () => {
  const applications = '/api/wecom/accounts'
  const applicationChannel = { id: 4, code: 'wecom', name: '企业微信', enabled: true }
  const application = {
    id: 23, channel_account_id: 81, corp_id: 'ww-test', agent_id: 1000031,
    identify_code: 'sim+a/b', status: 1, webhook_enabled: true, ai_agent_enabled: false
  }
  const policy = { ...linked, id: 81, channel_id: 4, name: '团队助手' }

  beforeEach(() => {
    http.get.mockImplementation(async path => path === applications ? [application] : [account])
    channelCatalogApi.catalog.mockResolvedValue({ channels: [channel, applicationChannel], accounts: [] })
    channelAccountApi.listChannels.mockResolvedValue({ list: [channel, applicationChannel] })
    channelCatalogApi.managedAccounts.mockResolvedValue({ list: [linked, policy] })
    channelAccountApi.getAccount.mockResolvedValue(policy)
  })

  it('普通成员不加载应用配置和回调地址', async () => {
    await openPage('member')
    expect(http.get).not.toHaveBeenCalledWith(applications)
    expect(wrapper.find('[data-testid="wecom-open"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="rotate-81"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="reply-state-81"]').text()).toBe('待确认')
  })

  it('选择企业微信后校验应用 ID 和凭据，保存后展示平台账号的回调路径', async () => {
    http.get.mockResolvedValue([])
    http.post.mockResolvedValue(application)
    await openPage()
    await openChannelConfig(applicationChannel.id)
    await wrapper.get('input[name="corp_id"]').setValue('ww-test')
    await wrapper.get('input[name="agent_id"]').setValue('0')
    await wrapper.get('input[name="agent_secret"]').setValue('simulated')
    await wrapper.get('input[name="callback_token"]').setValue('callback')
    await wrapper.get('input[name="encoding_aes_key"]').setValue('A'.repeat(43))
    await click('[data-testid="wecom-save"]')
    expect(http.post).not.toHaveBeenCalled()
    await wrapper.get('input[name="agent_id"]').setValue('1000031')
    await click('[data-testid="wecom-save"]')
    expect(http.post).toHaveBeenCalledWith(applications, {
      corp_id: 'ww-test', agent_id: 1000031, agent_secret: 'simulated', callback_token: 'callback',
      encoding_aes_key: 'A'.repeat(43), webhook_enabled: true, ai_agent_enabled: false
    })
    expect(wrapper.text()).toContain('/api/webhook/wecom/23?identify_code=sim%2Ba%2Fb')
    expect(wrapper.find('input[name="agent_secret"]').exists()).toBe(false)
    expect(channelAccountApi.createAccount).not.toHaveBeenCalled()
  })

  it('只允许刷新启用的应用令牌，保留原有回调地址和策略关联', async () => {
    const success = vi.spyOn(ElMessage, 'success')
    http.get.mockImplementation(async path => path === applications ? [application, { id: 24, status: 0 }] : [])
    http.post.mockResolvedValue({ id: 23, access_token: '****test' })
    await openPage()
    await openManagedList(WeComApplications)
    expect(wrapper.get('[data-testid="wecom-token-24"]').attributes('disabled')).toBeDefined()
    await click('[data-testid="wecom-token-23"]')
    expect(http.post).toHaveBeenCalledWith(`${applications}/23/refresh`)
    expect(success).toHaveBeenCalledWith('应用令牌已刷新')
    expect(wrapper.text()).not.toContain('****test')
    expect(wrapper.text()).toContain('/api/webhook/wecom/23?identify_code=sim%2Ba%2Fb')
    await click('[data-testid="wecom-policy-23"]')
    expect(channelAccountApi.getAccount).toHaveBeenCalledWith(81)
  })

  it('按应用账号更新，保留留空凭据，关闭回调时同步关闭 AI', async () => {
    http.put.mockResolvedValue({ ...application, ai_agent_enabled: true })
    await openPage()
    expect(http.get).toHaveBeenCalledWith(applications)
    expect(wrapper.get('[data-testid="reply-state-81"]').text()).toBe('关闭')
    await openManagedList(WeComApplications)
    await click('[data-testid="wecom-edit-23"]')
    expect(wrapper.get('input[name="agent_secret"]').element.value).toBe('')
    await wrapper.get('input[name="agent_secret"]').setValue('rotated')
    await click('[data-testid="wecom-ai"]')
    await click('[data-testid="wecom-save"]')
    expect(http.put).toHaveBeenCalledWith(`${applications}/23`, {
      corp_id: 'ww-test', agent_id: 1000031, agent_secret: 'rotated', status: 1,
      webhook_enabled: true, ai_agent_enabled: true
    })
    expect(wrapper.get('[data-testid="reply-state-81"]').text()).toBe('启用')
    expect(wrapper.get('[data-testid="reply-state-67"]').text()).toBe('关闭')
    http.put.mockResolvedValue({ ...application, status: 0, webhook_enabled: false })
    await click('[data-testid="wecom-edit-23"]')
    await click('[data-testid="wecom-webhook"]')
    await click('[data-testid="wecom-status"]')
    await click('[data-testid="wecom-save"]')
    expect(http.put).toHaveBeenLastCalledWith(`${applications}/23`, {
      corp_id: 'ww-test', agent_id: 1000031, status: 0, webhook_enabled: false, ai_agent_enabled: false
    })
    expect(wrapper.get('[data-testid="reply-state-81"]').text()).toBe('关闭')
  })

  it('按关联渠道账号轮换识别码和编辑成员私聊策略', async () => {
    vi.spyOn(ElMessageBox, 'confirm').mockResolvedValue('confirm')
    channelIdentifyCodeApi.rotateForAccount.mockResolvedValue({ code: 'updated' })
    await openPage()
    http.get.mockResolvedValue([{ ...application, identify_code: 'updated' }])
    await click('[data-testid="rotate-81"]')
    expect(channelIdentifyCodeApi.rotateForAccount).toHaveBeenCalledWith(4, 81)
    await openManagedList(WeComApplications)
    expect(wrapper.text()).toContain('/api/webhook/wecom/23?identify_code=updated')
    await click('[data-testid="wecom-policy-23"]')
    expect(channelAccountApi.getAccount).toHaveBeenCalledWith(81)
    expect(wrapper.find('[data-testid="group-reply-enabled"]').exists()).toBe(true)
    expect(wrapper.get('.el-dialog .el-form').text()).toContain('成员/群聊回复策略')
    await click('[data-testid="account-save"]')
    expect(channelAccountApi.updateAccount).toHaveBeenCalledWith(81, expect.objectContaining({ private_reply_enabled: true, auto_reply_agent_id: 41 }))
  })
})

describe('微信客服账号与关联私聊策略', () => {
  it('普通成员不读取管理员配置，也不把未知的客服状态显示为已启用', async () => {
    await openPage('member')
    expect(wrapper.find('[data-testid="wecomcs-open"]').exists()).toBe(false)
    expect(http.get).not.toHaveBeenCalledWith(endpoint)
    expect(wrapper.get('[data-testid="reply-state-67"]').text()).toBe('待确认')
    expect(wrapper.find('[data-testid="rotate-67"]').exists()).toBe(false)
    expect(wrapper.get('.el-table').text()).not.toContain('删除')
  })

  it('管理员配置加载失败时显示待确认，刷新成功后恢复真实状态', async () => {
    http.get.mockRejectedValueOnce(new Error('offline')).mockResolvedValue([{ ...account, ai_agent_enabled: true }])
    await openPage()
    expect(wrapper.get('[data-testid="reply-state-67"]').text()).toBe('待确认')
    await openManagedList(WeComCSAccounts)
    expect(wrapper.text()).toContain('微信客服配置加载失败')
    await click('[data-testid="wecomcs-refresh"]')
    expect(wrapper.text()).not.toContain('微信客服配置加载失败')
    expect(wrapper.get('[data-testid="reply-state-67"]').text()).toBe('启用')
  })

  it('渠道下暂无账号也能建号，校验密钥后默认关闭 AI 并展示返回的回调路径', async () => {
    channelAccountApi.listChannels.mockResolvedValue({ list: [] })
    channelCatalogApi.catalog.mockResolvedValue({ channels: [channel], accounts: [] })
    channelCatalogApi.managedAccounts.mockResolvedValue({ list: [] })
    http.get.mockResolvedValue([])
    await openPage()
    expect(wrapper.find('[data-testid="wecom-open"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="wecomcs-open"]').exists()).toBe(false)
    await openChannelConfig(channel.id)
    await wrapper.get('input[name="account_name"]').setValue('售后')
    await wrapper.get('input[name="corp_id"]').setValue('corp')
    await wrapper.get('input[name="open_kfid"]').setValue('kf')
    await wrapper.get('input[name="secret"]').setValue('sim-secret')
    await wrapper.get('input[name="callback_token"]').setValue('sim-token')
    await wrapper.get('input[name="encoding_aes_key"]').setValue('invalid')
    await click('[data-testid="wecomcs-save"]')
    expect(http.post).not.toHaveBeenCalled()
    await wrapper.get('input[name="encoding_aes_key"]').setValue('A'.repeat(43))
    await click('[data-testid="wecomcs-save"]')
    expect(http.post).toHaveBeenCalledWith(endpoint, {
      account_name: '售后', corp_id: 'corp', open_kfid: 'kf', secret: 'sim-secret',
      callback_token: 'sim-token', encoding_aes_key: 'A'.repeat(43), ai_agent_enabled: false
    })
    expect(wrapper.text()).toContain(account.callback_path)
    expect(wrapper.find('input[name="secret"]').exists()).toBe(false)
  })

  it('通用新增选到微信客服会转到专用配置', async () => {
    await openPage()
    await click('[data-testid="account-create"]')
    wrapper.get('.el-dialog').getComponent(ChannelSelect).vm.$emit('change', channel.id)
    await settle(wrapper)
    expect(wrapper.get('input[name="corp_id"]').element.value).toBe('')
    expect(channelAccountApi.createAccount).not.toHaveBeenCalled()
  })

  it('只提交修改过的凭据和开关，按平台 ID 更新并刷新回复状态', async () => {
    await openPage()
    expect(http.get).toHaveBeenCalledWith(endpoint)
    expect(wrapper.get('[data-testid="reply-state-67"]').text()).toBe('关闭')
    await openManagedList(WeComCSAccounts)
    await click('[data-testid="wecomcs-edit-9"]')
    expect(wrapper.get('input[name="secret"]').element.value).toBe('')
    await wrapper.get('input[name="callback_token"]').setValue('rotated')
    await click('[data-testid="wecomcs-ai"]')
    await click('[data-testid="wecomcs-save"]')
    expect(http.put).toHaveBeenCalledWith(`${endpoint}/9`, { callback_token: 'rotated', ai_agent_enabled: true })
    expect(wrapper.get('[data-testid="reply-state-67"]').text()).toBe('启用')
    http.put.mockResolvedValueOnce({ ...account, status: 0, ai_agent_enabled: true })
    await click('[data-testid="wecomcs-edit-9"]')
    expect(wrapper.get('input[name="callback_token"]').element.value).toBe('')
    await click('[data-testid="wecomcs-status"]')
    await click('[data-testid="wecomcs-save"]')
    expect(http.put).toHaveBeenLastCalledWith(`${endpoint}/9`, { status: 0 })
    expect(wrapper.get('[data-testid="reply-state-67"]').text()).toBe('关闭')
  })

  it('即使列表被筛空也按关联账号加载和保存私聊策略', async () => {
    channelCatalogApi.managedAccounts.mockResolvedValue({ list: [] })
    await openPage()
    await openManagedList(WeComCSAccounts)
    await click('[data-testid="wecomcs-policy-9"]')
    expect(channelAccountApi.getAccount).toHaveBeenCalledWith(67)
    expect(wrapper.find('[data-testid="group-reply-enabled"]').exists()).toBe(false)
    expect(wrapper.get('.el-dialog .el-form').text()).not.toContain('群聊')
    expect(wrapper.get('[data-testid="private-reply-threshold"] input').element.value).toBe('1')
    await click('[data-testid="account-save"]')
    expect(channelAccountApi.updateAccount).toHaveBeenCalledWith(67, expect.objectContaining({
      name: '售后', channel_id: 2, status: 1, auto_reply_agent_id: 41, private_reply_enabled: true,
      private_reply_message_threshold: 1, owner_user_ids: ['11'], data_scope: '{}'
    }))
  })

  it('关闭首个策略后，迟到的详情不能覆盖另一个账号的策略和授权', async () => {
    let finishFirst
    channelAccountApi.getAccount.mockReturnValueOnce(new Promise(resolve => { finishFirst = resolve }))
      .mockResolvedValueOnce({ ...linked, id: 68, name: '售前', owner_user_ids: ['12'], private_reply_message_threshold: 3 })
    http.get.mockResolvedValue([account, { ...account, id: 10, channel_account_id: 68, account_name: '售前' }])
    await openPage()
    await openManagedList(WeComCSAccounts)
    await click('[data-testid="wecomcs-policy-9"]')
    expect(wrapper.get('[data-testid="account-save"]').attributes('disabled')).toBeDefined()
    await click('.el-dialog__footer button:first-child')
    await openManagedList(WeComCSAccounts)
    await click('[data-testid="wecomcs-policy-10"]')
    finishFirst({ ...linked, owner_user_ids: ['11'] })
    await settle(wrapper)
    await click('[data-testid="account-save"]')
    expect(channelAccountApi.updateAccount).toHaveBeenCalledWith(68, expect.objectContaining({
      name: '售前', owner_user_ids: ['12'], private_reply_message_threshold: 3
    }))
  })

  it('仅有群聊策略时不显示启用，重置识别码后用服务端新路径', async () => {
    channelCatalogApi.managedAccounts.mockResolvedValue({ list: [{ ...linked, group_reply_enabled: true, private_reply_enabled: false }] })
    http.get.mockResolvedValue([{ ...account, ai_agent_enabled: true }])
    vi.spyOn(ElMessageBox, 'confirm').mockResolvedValue('confirm')
    channelIdentifyCodeApi.rotateForAccount.mockResolvedValue({ code: 'new' })
    await openPage()
    expect(wrapper.get('[data-testid="reply-state-67"]').text()).toBe('关闭')
    const callback = '/api/webhook/wecomcs/9?identify_code=new'
    http.get.mockResolvedValue([{ ...account, callback_path: callback }])
    await click('[data-testid="rotate-67"]')
    expect(ElMessageBox.confirm).toHaveBeenCalledWith(expect.stringContaining('回调地址'), expect.any(String), expect.any(Object))
    expect(channelIdentifyCodeApi.rotateForAccount).toHaveBeenCalledWith(2, 67)
    await openManagedList(WeComCSAccounts)
    expect(wrapper.text()).toContain(callback)
    expect(wrapper.text()).not.toContain(account.callback_path)
  })
})
