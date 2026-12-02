import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import AccountMatrix from '@/views/leadMining/AccountMatrix.vue'
import Rules from '@/views/leads/Rules.vue'
import { channelAccountApi } from '@/api/channelAccount'
import { leadsApi } from '@/api/leads'
import { settle } from './settle-helper'

vi.mock('@/api/channelAccount', () => ({
  channelAccountApi: {
    listAccounts: vi.fn(), listLeadMiningAgents: vi.fn(), getAccount: vi.fn(), updateAccount: vi.fn()
  }
}))
vi.mock('@/api/leads', () => ({ leadsApi: { listRules: vi.fn(), saveRule: vi.fn() } }))
vi.mock('@/api/aiAgent', () => ({ listAgents: vi.fn().mockResolvedValue([]) }))
vi.mock('@/stores/channelCatalog', () => ({
  useChannelCatalogStore: () => ({ ensure: vi.fn(), channelLabel: () => '测试渠道', accountLabel: () => '配置账号' })
}))

let wrapper
beforeEach(() => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  channelAccountApi.listAccounts.mockResolvedValue([{ id: 91, channel_id: 3, status: 1, name: '配置账号', lead_mining_agent_id: 9 }])
  channelAccountApi.listLeadMiningAgents.mockResolvedValue([{ id: 9, name: '明确绑定智能体', status: 1 }])
})
afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
})

async function renderRules(rules) {
  leadsApi.listRules.mockResolvedValue(rules)
  wrapper = mount(AccountMatrix, { global: { plugins: [i18n, ElementPlus] } })
  await settle(wrapper)
  return wrapper.find('.el-table__body-wrapper').text()
}

it('停用账号规则后显示启用渠道规则的关键词和来源', async () => {
  const text = await renderRules([
    { scope: 'account', scope_id: 91, enabled: false, keywords: ['停用账号词'] },
    { scope: 'channel', scope_id: 3, enabled: true, keywords: ['明确渠道词'] },
    { scope: 'global', enabled: true, keywords: ['历史全局词'] }
  ])
  expect(text).toContain('明确渠道词')
  expect(text).toContain('渠道级')
  expect(text).not.toContain('停用账号词')
  expect(text).not.toContain('历史全局词')
  expect(text).toContain('明确绑定智能体')
})

it('没有启用账号或渠道规则时提示下一步且不显示历史全局关键词', async () => {
  const text = await renderRules([
    { scope: 'account', scope_id: 91, enabled: false, keywords: ['停用账号词'] },
    { scope: 'channel', scope_id: 3, enabled: false, keywords: ['停用渠道词'] },
    { scope: 'global', enabled: true, keywords: ['历史全局词'] }
  ])
  expect(text).toContain('无规则（不发掘）')
  expect(text).toContain('点击编辑配置账号规则，或前往线索规则配置渠道规则')
  expect(text).not.toContain('停用账号词')
  expect(text).not.toContain('历史全局词')
})

it('账号规则优先并保留明确的智能体绑定', async () => {
  const text = await renderRules([
    { scope: 'account', scope_id: 91, enabled: true, keywords: ['明确账号词'] },
    { scope: 'channel', scope_id: 3, enabled: true, keywords: ['明确渠道词'] }
  ])
  expect(text).toContain('明确账号词')
  expect(text).toContain('账号级')
  expect(text).toContain('明确绑定智能体')
  expect(text).not.toContain('明确渠道词')
})

it('缺少绑定时明确提示停止发掘及编辑入口', async () => {
  channelAccountApi.listAccounts.mockResolvedValue([{ id: 91, channel_id: 3, status: 1, name: '未配置账号' }])
  const text = await renderRules([{ scope: 'account', scope_id: 91, enabled: true, keywords: ['采购'] }])
  expect(text).toContain('未绑定（不发掘），点击编辑选择线索发现智能体')
})

it('停用绑定显示停止发掘并阻止保存', async () => {
  channelAccountApi.listLeadMiningAgents.mockResolvedValue([{ id: 9, name: '停用智能体', status: 0 }])
  const warning = vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
  const text = await renderRules([])
  expect(text).toContain('停用智能体（不可用，不发掘）')
  await wrapper.get('.el-table__row .el-button').trigger('click')
  await settle(wrapper)
  await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
  expect(warning).toHaveBeenCalledWith('请选择已启用的线索发现智能体')
  expect(channelAccountApi.getAccount).not.toHaveBeenCalled()
  expect(channelAccountApi.updateAccount).not.toHaveBeenCalled()
  expect(leadsApi.saveRule).not.toHaveBeenCalled()
})

it('编辑账号时保留账号自身配置并不复制生效渠道规则', async () => {
  await renderRules([
    { id: 11, scope: 'account', scope_id: 91, enabled: false, keywords: ['账号原词'], semantic_keywords: ['账号语义'], system_description: '账号描述' },
    { scope: 'channel', scope_id: 3, enabled: true, keywords: ['渠道生效词'] }
  ])
  await wrapper.get('.el-table__row .el-button').trigger('click')
  await settle(wrapper)
  expect(wrapper.get('.el-dialog textarea[placeholder="逗号分隔，如：约,成都,报价"]').element.value).toBe('账号原词')
  expect(wrapper.get('.el-dialog textarea[placeholder="逗号分隔，如：成都本地客户,想了解价格"]').element.value).toBe('账号语义')
  expect(wrapper.get('.el-dialog textarea[placeholder="自然语言描述该账号什么算线索"]').element.value).toBe('账号描述')
})

it('仅有渠道规则的账号打开编辑时关键词保持空白', async () => {
  await renderRules([{ scope: 'channel', scope_id: 3, enabled: true, keywords: ['渠道生效词'] }])
  await wrapper.get('.el-table__row .el-button').trigger('click')
  await settle(wrapper)
  expect(wrapper.get('.el-dialog textarea[placeholder="逗号分隔，如：约,成都,报价"]').element.value).toBe('')
  expect(channelAccountApi.updateAccount).not.toHaveBeenCalled()
  expect(leadsApi.saveRule).not.toHaveBeenCalled()
})

it('清空已有规则保存后读回空值并保留智能体与账号归属配置', async () => {
  const storedAccount = {
    id: 91, channel_id: 3, name: '配置账号', status: 1,
    auto_reply_agent_id: 17, lead_mining_agent_id: 9,
    owner_user_ids: [42, 43], data_scope: '{"team_ids":[6]}', remark: '保留备注'
  }
  const storedRule = {
    id: 11, scope: 'account', scope_id: 91, enabled: true,
    keywords: ['旧账号词'], semantic_keywords: ['旧账号语义'], system_description: '旧账号描述'
  }
  channelAccountApi.listAccounts.mockImplementation(async () => [{
    id: storedAccount.id, channel_id: storedAccount.channel_id, name: storedAccount.name,
    status: storedAccount.status, auto_reply_agent_id: storedAccount.auto_reply_agent_id,
    lead_mining_agent_id: storedAccount.lead_mining_agent_id
  }])
  channelAccountApi.getAccount.mockImplementation(async () => ({ ...storedAccount }))
  channelAccountApi.updateAccount.mockImplementation(async (_id, changes) => Object.assign(storedAccount, changes))
  leadsApi.saveRule.mockImplementation(async (changes) => Object.assign(storedRule, changes))
  leadsApi.listRules.mockImplementation(async () => [{ ...storedRule }])
  wrapper = mount(AccountMatrix, { global: { plugins: [i18n, ElementPlus] } })
  await settle(wrapper)
  expect(wrapper.get('.el-table__body-wrapper').text()).toContain('旧账号词')
  await wrapper.get('.el-table__row .el-button').trigger('click')
  await settle(wrapper)
  await wrapper.get('.el-dialog textarea[placeholder="逗号分隔，如：约,成都,报价"]').setValue('')
  await wrapper.get('.el-dialog textarea[placeholder="逗号分隔，如：成都本地客户,想了解价格"]').setValue('')
  await wrapper.get('.el-dialog textarea[placeholder="自然语言描述该账号什么算线索"]').setValue('')
  await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
  await settle(wrapper)
  expect(leadsApi.saveRule).toHaveBeenCalledWith(expect.objectContaining({
    id: 11, scope: 'account', scope_id: 91, keywords: [], semantic_keywords: [], system_description: ''
  }))
  expect(channelAccountApi.updateAccount).toHaveBeenCalledWith(91, expect.objectContaining({
    auto_reply_agent_id: 17, lead_mining_agent_id: 9,
    owner_user_ids: [42, 43], data_scope: '{"team_ids":[6]}', remark: '保留备注'
  }))
  expect(channelAccountApi.getAccount).toHaveBeenCalledWith(91)
  expect(channelAccountApi.listAccounts).toHaveBeenCalledTimes(2)
  expect(leadsApi.listRules).toHaveBeenCalledTimes(2)
  const refreshed = wrapper.get('.el-table__body-wrapper').text()
  expect(refreshed).not.toContain('旧账号词')
  expect(refreshed).not.toContain('旧账号语义')
  expect(refreshed).toContain('明确绑定智能体')
  expect(refreshed).toContain('账号级')
  await wrapper.get('.el-table__row .el-button').trigger('click')
  await settle(wrapper)
  expect(wrapper.get('.el-dialog textarea[placeholder="逗号分隔，如：约,成都,报价"]').element.value).toBe('')
  expect(wrapper.get('.el-dialog textarea[placeholder="逗号分隔，如：成都本地客户,想了解价格"]').element.value).toBe('')
  expect(wrapper.get('.el-dialog textarea[placeholder="自然语言描述该账号什么算线索"]').element.value).toBe('')
})

it('规则列表将启用的历史全局行标为不参与发掘且禁用编辑', async () => {
  leadsApi.listRules.mockResolvedValue([{ id: 12, scope: 'global', enabled: true, keywords: ['历史全局词'] }])
  wrapper = mount(Rules, {
    global: {
      plugins: [i18n, ElementPlus],
      stubs: { WorkflowNavigation: true, ChannelSelect: true, ChannelAccountSelect: true }
    }
  })
  await settle(wrapper)
  const row = wrapper.get('.el-table__row')
  expect(row.text()).toContain('历史配置，不参与发掘')
  expect(row.text()).toContain('历史全局词')
  const edit = row.get('.el-button--primary')
  expect(edit.attributes('disabled')).toBeDefined()
  await edit.trigger('click')
  await settle(wrapper)
  expect(wrapper.find('.el-dialog').exists()).toBe(false)
  expect(leadsApi.saveRule).not.toHaveBeenCalled()
})
