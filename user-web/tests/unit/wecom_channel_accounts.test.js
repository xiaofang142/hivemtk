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
import { settle } from './settle-helper'

const routerPush = vi.hoisted(() => vi.fn())
vi.mock('vue-router', () => ({ useRouter: () => ({ push: routerPush }) }))
vi.mock('@/api/channelAccount', () => ({ default: {
  listChannels: vi.fn(), getAccount: vi.fn(), listLeadMiningAgents: vi.fn(),
  updateAccount: vi.fn(), createAccount: vi.fn(), deleteAccount: vi.fn(), conversationContext: vi.fn()
} }))
vi.mock('@/api/channelCatalog', () => ({ default: { catalog: vi.fn(), managedAccounts: vi.fn(), setAccountStatus: vi.fn() } }))
vi.mock('@/api/channelGroup', () => ({ listChannelGroupOptions: vi.fn().mockResolvedValue({ list: [{ group_code: 'sagex', name: 'SageX' }, { group_code: 'telegram', name: 'Telegram' }, { group_code: 'wecom', name: 'WeCom' }, { group_code: 'wecomcs', name: 'WeComCS' }, { group_code: 'custom', name: 'Custom' }] }) }))
vi.mock('@/api/channelIdentifyCode', () => ({ default: { rotateForAccount: vi.fn() } }))
vi.mock('@/api/aiAgent', () => ({ listAgents: vi.fn().mockResolvedValue([{ id: 41, name: '客服', agent_type: 'customer_service' }]) }))
vi.mock('@/api/customerProfileAgent', () => ({ customerProfileAgentApi: { listAgents: vi.fn().mockResolvedValue([]) } }))
vi.mock('@/api/systemUser', () => ({ listSystemUsers: vi.fn().mockResolvedValue({ list: [] }) }))

vi.mock('@/api/supplyChain', () => ({
  listSupplyChainAgents: vi.fn().mockResolvedValue([]),
  listSupplyChainBindings: vi.fn().mockResolvedValue([]),
  saveSupplyChainAccountBinding: vi.fn().mockResolvedValue({})
}))


const endpoint = '/api/wecom/cs-accounts'
const applications = '/api/wecom/accounts'
const channel = { id: 2, code: 'wecomcs', name: '企业微信客服', enabled: true }
const applicationChannel = { id: 4, code: 'wecom', name: '企业微信', enabled: true }
const linked = { id: 67, channel_id: 2, group_code: 'wecomcs', name: '售后', status: 1, private_reply_enabled: true, private_reply_message_threshold: 1, auto_reply_agent_id: 41 }
const policy = { ...linked, id: 81, channel_id: 4, group_code: 'wecom', name: '团队助手' }
const account = {
  id: 9, channel_account_id: 67, account_name: '售后', corp_id: 'corp', open_kfid: 'kf',
  callback_path: '/api/webhook/wecomcs/9?identify_code=old', cursor_updated_at: null, status: 1, ai_agent_enabled: false
}
const application = {
  id: 23, channel_account_id: 81, corp_id: 'ww-test', agent_id: 1000031,
  identify_code: 'sim+a/b', status: 1, webhook_enabled: true, ai_agent_enabled: false
}
let wrapper

async function mountPage(component, role = 'admin', props = {}) {
  const pinia = createPinia()
  useUserStore(pinia).userInfo.role = role
  wrapper = mount(component, { props, global: { plugins: [pinia, ElementPlus, i18n] } })
  await settle(wrapper)
}

async function click(selector) {
  await wrapper.get(selector).trigger('click')
  await settle(wrapper)
}

beforeEach(() => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  vi.spyOn(http, 'get').mockImplementation(async path => {
    if (path === applications) return [application]
    if (path === endpoint) return [account]
    return []
  })
  vi.spyOn(http, 'post').mockResolvedValue(application)
  vi.spyOn(http, 'put').mockResolvedValue(account)
  vi.spyOn(http, 'delete').mockResolvedValue({})
  channelAccountApi.listChannels.mockResolvedValue({ list: [channel, applicationChannel] })
  channelCatalogApi.catalog.mockResolvedValue({ channels: [channel, applicationChannel], accounts: [] })
  channelCatalogApi.managedAccounts.mockResolvedValue({ list: [linked, policy] })
  channelAccountApi.getAccount.mockResolvedValue(policy)
  channelAccountApi.listLeadMiningAgents.mockResolvedValue([])
  channelAccountApi.updateAccount.mockResolvedValue({})
  channelAccountApi.deleteAccount.mockResolvedValue({})
})

afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
})

describe('企业微信自建应用页面', () => {
  beforeEach(() => {
    channelAccountApi.getAccount.mockResolvedValue(policy)
  })

  it('加载应用列表并校验应用 ID 和凭据，保存后展示回调路径', async () => {
    http.get.mockResolvedValue([])
    http.post.mockResolvedValue(application)
    await mountPage(WeComApplications)
    expect(http.get).toHaveBeenCalledWith(applications)
    await click('[data-testid="wecom-add"]')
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

  it('只允许刷新启用的应用令牌，并保留原有回调地址', async () => {
    const success = vi.spyOn(ElMessage, 'success')
    http.get.mockResolvedValue([application, { id: 24, status: 0 }])
    http.post.mockResolvedValue({ id: 23, access_token: '****test' })
    await mountPage(WeComApplications)
    expect(wrapper.get('[data-testid="wecom-token-24"]').attributes('disabled')).toBeDefined()
    await click('[data-testid="wecom-token-23"]')
    expect(http.post).toHaveBeenCalledWith(`${applications}/23/refresh`)
    expect(success).toHaveBeenCalledWith('应用令牌已刷新')
    expect(wrapper.text()).not.toContain('****test')
    expect(wrapper.text()).toContain('/api/webhook/wecom/23?identify_code=sim%2Ba%2Fb')
  })

  it('按应用账号更新，保留留空凭据，关闭回调时同步关闭 AI', async () => {
    http.put.mockResolvedValue({ ...application, ai_agent_enabled: true })
    await mountPage(WeComApplications)
    await click('[data-testid="wecom-edit-23"]')
    expect(wrapper.get('input[name="agent_secret"]').element.value).toBe('')
    await wrapper.get('input[name="agent_secret"]').setValue('rotated')
    await click('[data-testid="wecom-ai"]')
    await click('[data-testid="wecom-save"]')
    expect(http.put).toHaveBeenCalledWith(`${applications}/23`, {
      corp_id: 'ww-test', agent_id: 1000031, agent_secret: 'rotated', status: 1,
      webhook_enabled: true, ai_agent_enabled: true
    })
    http.put.mockResolvedValue({ ...application, status: 0, webhook_enabled: false })
    await click('[data-testid="wecom-edit-23"]')
    await click('[data-testid="wecom-webhook"]')
    await click('[data-testid="wecom-status"]')
    await click('[data-testid="wecom-save"]')
    expect(http.put).toHaveBeenLastCalledWith(`${applications}/23`, {
      corp_id: 'ww-test', agent_id: 1000031, status: 0, webhook_enabled: false, ai_agent_enabled: false
    })
  })

  it('前往渠道账号完整配置页面并携带关联账号 ID', async () => {
    await mountPage(WeComApplications)
    await click('[data-testid="wecom-policy-23"]')
    expect(routerPush).toHaveBeenCalledWith({ path: '/channels/accounts', query: { channel_account_id: '81' } })
    expect(channelAccountApi.getAccount).not.toHaveBeenCalled()
  })

  it('确认后删除应用并从列表移除', async () => {
    vi.spyOn(ElMessageBox, 'confirm').mockResolvedValue('confirm')
    await mountPage(WeComApplications)
    await click('[data-testid="wecom-delete-23"]')
    expect(ElMessageBox.confirm).toHaveBeenCalledWith(expect.stringContaining('ww-test'), '删除', expect.any(Object))
    expect(http.delete).toHaveBeenCalledWith(`${applications}/23`)
    expect(wrapper.find('[data-testid="wecom-delete-23"]').exists()).toBe(false)
  })

  it('取消删除时不调用接口', async () => {
    vi.spyOn(ElMessageBox, 'confirm').mockRejectedValue('cancel')
    await mountPage(WeComApplications)
    await click('[data-testid="wecom-delete-23"]')
    expect(http.delete).not.toHaveBeenCalled()
    expect(wrapper.find('[data-testid="wecom-delete-23"]').exists()).toBe(true)
  })
})

describe('企业微信客服账号页面', () => {
  beforeEach(() => {
    channelAccountApi.getAccount.mockResolvedValue({ ...linked, owner_user_ids: ['11'], data_scope: '{}' })
    http.put.mockResolvedValue({ ...account, ai_agent_enabled: true })
  })

  it('配置加载失败时提示，刷新成功后恢复列表', async () => {
    http.get.mockRejectedValueOnce(new Error('offline')).mockResolvedValue([{ ...account, ai_agent_enabled: true }])
    await mountPage(WeComCSAccounts)
    expect(wrapper.text()).toContain('企业微信客服配置加载失败')
    await click('[data-testid="wecomcs-refresh"]')
    expect(wrapper.text()).not.toContain('企业微信客服配置加载失败')
    expect(wrapper.text()).toContain('售后')
  })

  it('校验密钥后默认关闭 AI 并展示返回的回调路径', async () => {
    http.get.mockResolvedValue([])
    http.post.mockResolvedValue(account)
    await mountPage(WeComCSAccounts)
    await click('[data-testid="wecomcs-add"]')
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

  it('只提交修改过的凭据和开关，按平台 ID 更新', async () => {
    await mountPage(WeComCSAccounts)
    await click('[data-testid="wecomcs-edit-9"]')
    expect(wrapper.get('input[name="secret"]').element.value).toBe('')
    await wrapper.get('input[name="callback_token"]').setValue('rotated')
    await click('[data-testid="wecomcs-ai"]')
    await click('[data-testid="wecomcs-save"]')
    expect(http.put).toHaveBeenCalledWith(`${endpoint}/9`, { callback_token: 'rotated', ai_agent_enabled: true })
    http.put.mockResolvedValueOnce({ ...account, status: 0, ai_agent_enabled: true })
    await click('[data-testid="wecomcs-edit-9"]')
    expect(wrapper.get('input[name="callback_token"]').element.value).toBe('')
    await click('[data-testid="wecomcs-status"]')
    await click('[data-testid="wecomcs-save"]')
    expect(http.put).toHaveBeenLastCalledWith(`${endpoint}/9`, { status: 0 })
  })

  it('确认后调用删除接口并移除账号', async () => {
    vi.spyOn(ElMessageBox, 'confirm').mockResolvedValue('confirm')
    await mountPage(WeComCSAccounts)
    await click('[data-testid="wecomcs-delete-9"]')
    expect(ElMessageBox.confirm).toHaveBeenCalledWith(expect.stringContaining('售后'), '删除', expect.any(Object))
    expect(http.delete).toHaveBeenCalledWith(`${endpoint}/9`)
    expect(wrapper.find('[data-testid="wecomcs-delete-9"]').exists()).toBe(false)
  })

  it('前往渠道账号完整配置页面并携带关联私聊账号 ID', async () => {
    await mountPage(WeComCSAccounts)
    await click('[data-testid="wecomcs-policy-9"]')
    expect(routerPush).toHaveBeenCalledWith({ path: '/channels/accounts', query: { channel_account_id: '67' } })
    expect(channelAccountApi.getAccount).not.toHaveBeenCalled()
  })
})

describe('渠道账号管理只显示渠道账号', () => {
  it('按关联账号 ID 打开完整渠道账号配置并保存', async () => {
    const detail = {
      ...linked,
      self_identify_name: '售后',
      owner_user_ids: ['11'],
      data_scope: '{}',
      group_reply_enabled: false,
      group_reply_message_threshold: 20
    }
    channelAccountApi.getAccount.mockResolvedValue(detail)
    await mountPage(AccountManage, 'admin', { focusAccountId: '67' })
    expect(wrapper.emitted('focusConsumed')).toHaveLength(1)
    expect(channelAccountApi.getAccount).toHaveBeenCalledWith(67)
    expect(wrapper.get('.el-dialog__title').text()).toBe('编辑渠道账号')
    expect(wrapper.find('[data-testid="group-reply-enabled"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="private-reply-threshold"] input').element.value).toBe('1')
    expect(wrapper.get('.el-dialog .el-form').text()).toContain('账号状态')
    expect(wrapper.get('.el-dialog .el-form').text()).toContain('负责人')
    await click('[data-testid="account-save"]')
    expect(channelAccountApi.updateAccount).toHaveBeenCalledWith(67, expect.objectContaining({
      name: '售后',
      channel_id: 2,
      status: 1,
      auto_reply_agent_id: 41,
      private_reply_enabled: true,
      private_reply_message_threshold: 1,
      owner_user_ids: ['11'],
      data_scope: '{}'
    }))
  })

  it('深链参数清空后再次传入同一账号 ID 仍会重新打开完整编辑', async () => {
    channelAccountApi.getAccount.mockResolvedValue({ ...linked, owner_user_ids: ['11'], data_scope: '{}' })
    await mountPage(AccountManage, 'admin', { focusAccountId: '67' })
    expect(channelAccountApi.getAccount).toHaveBeenCalledTimes(1)
    await click('.el-dialog__footer button:first-child')
    await wrapper.setProps({ focusAccountId: '' })
    await settle(wrapper)
    await wrapper.setProps({ focusAccountId: '67' })
    await settle(wrapper)
    expect(channelAccountApi.getAccount).toHaveBeenCalledTimes(2)
    expect(wrapper.get('.el-dialog__title').text()).toBe('编辑渠道账号')
  })

  it('直接编辑时加载完整详情失败会提示并关闭弹窗', async () => {
    const warning = vi.spyOn(ElMessage, 'warning')
    channelAccountApi.getAccount.mockRejectedValueOnce(new Error('网络中断'))
    await mountPage(AccountManage)
    const editButton = wrapper.findAll('button').find(button => button.text().trim() === '编辑')
    await editButton.trigger('click')
    await settle(wrapper)
    expect(warning).toHaveBeenCalledWith(expect.stringContaining('加载账号完整信息失败'))
    expect(wrapper.find('.el-dialog').isVisible()).toBe(false)
  })

  it('重复传入同一关联账号 ID 不重复加载详情', async () => {
    channelAccountApi.getAccount.mockResolvedValue({ ...linked, owner_user_ids: ['11'], data_scope: '{}' })
    await mountPage(AccountManage, 'admin', { focusAccountId: '67' })
    expect(channelAccountApi.getAccount).toHaveBeenCalledTimes(1)
    await wrapper.setProps({ focusAccountId: '67' })
    await settle(wrapper)
    await wrapper.setProps({ focusAccountId: 67 })
    await settle(wrapper)
    expect(channelAccountApi.getAccount).toHaveBeenCalledTimes(1)
    expect(wrapper.emitted('focusConsumed')).toHaveLength(1)
  })

  it.each(['0', '001', '-67', 'not-an-id'])('无效关联账号参数 %s 不加载详情并通知调用方清理地址参数', async (invalid) => {
    await mountPage(AccountManage, 'admin', { focusAccountId: invalid })
    expect(wrapper.emitted('focusConsumed')).toHaveLength(1)
    expect(channelAccountApi.getAccount).not.toHaveBeenCalled()
    expect(wrapper.find('.el-dialog').exists()).toBe(false)
  })

  it('深链请求的迟到详情不能覆盖已关闭并重新打开的弹窗', async () => {
    let finishFirst
    const firstDetail = { ...linked, owner_user_ids: ['11'], data_scope: '{}' }
    const secondDetail = { ...linked, id: 68, name: '售前', owner_user_ids: ['12'], data_scope: '{}', private_reply_message_threshold: 3 }
    channelAccountApi.getAccount.mockReturnValueOnce(new Promise(resolve => { finishFirst = resolve }))
      .mockResolvedValueOnce(secondDetail)
    await mountPage(AccountManage, 'admin', { focusAccountId: '67' })
    expect(wrapper.get('[data-testid="account-save"]').attributes('disabled')).toBeDefined()
    await click('.el-dialog__footer button:first-child')
    await click('[data-testid="account-create"]')
    finishFirst(firstDetail)
    await settle(wrapper)
    expect(wrapper.get('.el-dialog__title').text()).toBe('新增渠道账号')
    expect(channelAccountApi.updateAccount).not.toHaveBeenCalled()
  })

  it('不加载平台配置，不显示平台关联列和平台操作', async () => {
    await mountPage(AccountManage)
    expect(http.get).not.toHaveBeenCalledWith(applications)
    expect(http.get).not.toHaveBeenCalledWith(endpoint)
    expect(wrapper.text()).not.toContain('平台关联')
    expect(wrapper.find('[data-testid="wecom-open"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="wecomcs-open"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="rotate-67"]').exists()).toBe(true)
  })

  it('渠道账号表单改用分组下拉，不再依赖品牌渠道下拉', async () => {
    await mountPage(AccountManage)
    expect(wrapper.find('[data-testid="account-filter-group"]').exists()).toBe(true)
    expect(wrapper.findComponent(ChannelSelect).exists()).toBe(false)
    await click('[data-testid="account-create"]')
    expect(wrapper.find('[data-testid="account-form-group"]').exists()).toBe(true)
  })
})
