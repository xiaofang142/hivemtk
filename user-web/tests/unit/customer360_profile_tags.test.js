import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { reactive } from 'vue'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElDialog, ElMessage, ElMessageBox } from 'element-plus'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({
  list: vi.fn(),
  detail: vi.fn(),
  addTag: vi.fn(),
  removeTag: vi.fn(),
  supplyChainTags: vi.fn(),
  supplyChainCustomer360: vi.fn(),
  push: vi.fn(),
  query: {}
}))

vi.mock('@/api/customer360.js', () => ({
  getCustomerList: api.list,
  getCustomerDetail: api.detail,
  getCustomerEvents: vi.fn().mockResolvedValue({ events: [] }),
  getCustomerMessages: vi.fn().mockResolvedValue({ message_history: [] }),
  addCustomerTag: api.addTag,
  removeCustomerTag: api.removeTag
}))
vi.mock('@/api/supplyChain', () => ({
  getSupplyChainCustomerTags: api.supplyChainTags,
  getSupplyChainCustomer360: api.supplyChainCustomer360,
  getSupplyChainChat: vi.fn().mockResolvedValue({}),
  listSupplyChainItems: vi.fn().mockResolvedValue({ items: [] }),
  searchSupplyChain: vi.fn().mockResolvedValue({}),
  getSupplyChainNotificationDetail: vi.fn(),
  markSupplyChainNotificationRead: vi.fn(),
  openSupplyChainLead: vi.fn(),
  clickSupplyChainSource: vi.fn(),
  recordSupplyChainEmployeeAction: vi.fn()
}))
vi.mock('@/api/integration.js', () => ({ getExternalOrdersByCustomer: vi.fn().mockResolvedValue({ list: [] }) }))
vi.mock('@/api/customerSession.js', () => ({ createSession: vi.fn(), sendMessage: vi.fn() }))
vi.mock('@/api/followupRecord.js', () => ({ followupRecordApi: { list: vi.fn().mockResolvedValue({ list: [] }), create: vi.fn() } }))
vi.mock('@/stores/channelCatalog', () => ({ useChannelCatalogStore: () => ({ ensure: vi.fn(), channelLabel: value => value }) }))
vi.mock('vue-router', () => ({
  useRoute: () => api,
  useRouter: () => ({ push: api.push })
}))
vi.mock('@/router', () => ({ ensureRouteLoaded: vi.fn(async () => {}) }))

import CustomerList from '@/views/customer360/List.vue'
import i18n from '@/i18n'

let wrapper
const initialLocale = i18n.global.locale.value
const profileCustomerId = '97bf216e-f7a9-4680-8fda-50396e54e843'
const otherCustomerId = 'other-customer'

function mockSelectableCustomers() {
  const customerDetails = {
    [profileCustomerId]: {
      basic_info: { user_id: profileCustomerId, user_name: '客户A' },
      tags: ['待跟进'],
      user_profile: { tags: ['画像A'] }
    },
    [otherCustomerId]: {
      basic_info: { user_id: otherCustomerId, user_name: '客户B' },
      tags: ['待跟进'],
      user_profile: { tags: ['画像B'] }
    }
  }
  api.list.mockResolvedValue({ list: customerDetails, total: 2 })
  api.detail.mockImplementation(async id => customerDetails[id])
}

const displayedTags = () => wrapper.findAll('.customer-header .el-tag').map(tag => tag.text())

async function openTagTab() {
  await wrapper.get('#tab-tags').trigger('click')
  await settle(wrapper)
}

async function clickAddTag() {
  await wrapper.get('.header-actions .el-button:last-child').trigger('click')
  await settle(wrapper)
}

beforeEach(() => {
  i18n.global.locale.value = 'zh'
  api.query = reactive({ id: profileCustomerId })
  api.push.mockReset()
  api.list.mockReset()
  api.list.mockResolvedValue({ list: {}, total: 0 })
  api.detail.mockReset()
  api.addTag.mockReset()
  api.addTag.mockResolvedValue({ tags: [] })
  api.removeTag.mockReset()
  api.removeTag.mockResolvedValue({ tags: [] })
  api.supplyChainTags.mockReset()
  api.supplyChainTags.mockResolvedValue({ customer_id: profileCustomerId, items: [], total: 0 })
  api.supplyChainCustomer360.mockReset()
  api.supplyChainCustomer360.mockResolvedValue({
    status: 'no_visible_match',
    task_status: 'completed',
    buyer: { page: 1, page_size: 20, total_items: 0, total_customers: 0, has_more: false, items: [] },
    seller: { page: 1, page_size: 20, total_items: 0, total_customers: 0, has_more: false, items: [] }
  })
  vi.spyOn(ElMessageBox, 'prompt').mockResolvedValue({ value: '新标签' })
  api.detail.mockResolvedValue({
    basic_info: { user_id: '97bf216e-f7a9-4680-8fda-50396e54e843', user_name: 'wuli金宝' },
    tags: [],
    user_profile: { tags: ['关注全女健身房', '分享日常行程'] }
  })
})

afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = initialLocale
  ElMessage.closeAll()
  vi.restoreAllMocks()
})

async function mountCustomerList() {
  wrapper = mount(CustomerList, {
    global: {
      plugins: [ElementPlus, i18n],
      stubs: { ChannelSelect: true, ChannelAccountSelect: true }
    }
  })
  await settle(wrapper)
}

describe('客户360画像标签', () => {
  it('局部可见主档仅展示授权标签，不提供来源修改按钮', async () => {
    api.detail.mockResolvedValueOnce({
      basic_info: { user_id: profileCustomerId },
      tags: ['当前账号可见'], manual_tags: [], profile_tags: [], import_tags: []
    })
    await mountCustomerList()
    await openTagTab()
    expect(displayedTags()).toEqual(['当前账号可见'])
    expect(wrapper.find('#pane-tags [data-source]').exists()).toBe(false)
    expect(wrapper.find('#pane-tags .el-tag__close').exists()).toBe(false)
  })

  it('三种来源只展示一次，撤销画像后保留人工和独立导入标签', async () => {
    api.detail.mockResolvedValueOnce({
      basic_info: { user_id: profileCustomerId },
      tags: ['VIP', '仓,配'],
      manual_tags: ['VIP'],
      profile_tags: ['VIP'],
      import_tags: ['VIP', '仓,配']
    })
    api.removeTag.mockResolvedValueOnce({ tags: ['VIP'], manual_tags: ['VIP'], profile_tags: [], import_tags: ['VIP', '仓,配'] })
    await mountCustomerList()
    await openTagTab()
    expect(displayedTags()).toEqual(['VIP', '仓,配'])
    await wrapper.get('#pane-tags [data-source="profile"]').trigger('click')
    await settle(wrapper)
    expect(api.removeTag).toHaveBeenCalledWith(profileCustomerId, 'VIP', 'profile')
    expect(displayedTags()).toEqual(['VIP', '仓,配'])
    expect(wrapper.find('#pane-tags [data-source="profile"]').exists()).toBe(false)
    expect(wrapper.findAll('#pane-tags [data-source="import"]')).toHaveLength(2)
    expect(wrapper.findAll('#pane-tags .el-tag__close')).toHaveLength(1)
  })

  it('客户主键深链展示画像标签，即使用户标签接口返回空集合', async () => {
    await mountCustomerList()

    expect(wrapper.get('.customer-header').text()).toContain('wuli金宝')
    expect(wrapper.findAll('.customer-header .el-tag').map(tag => tag.text())).toEqual(['关注全女健身房', '分享日常行程'])
  })

  it('同时展示画像标签和人工标签，相同标签只显示一次', async () => {
    api.detail.mockResolvedValue({
      basic_info: { user_id: '97bf216e-f7a9-4680-8fda-50396e54e843', user_name: 'wuli金宝' },
      tags: ['分享日常行程', '待跟进'],
      user_profile: { tags: ['关注全女健身房', '分享日常行程'] }
    })
    await mountCustomerList()

    expect(wrapper.findAll('.customer-header .el-tag').map(tag => tag.text())).toEqual(['关注全女健身房', '分享日常行程', '待跟进'])
  })

  it('画像标签只读展示，人工标签保留删除入口', async () => {
    api.detail.mockResolvedValue({
      basic_info: { user_id: '97bf216e-f7a9-4680-8fda-50396e54e843', user_name: 'wuli金宝' },
      tags: ['待跟进'],
      user_profile: { tags: ['关注全女健身房'] }
    })
    await mountCustomerList()

    const tags = wrapper.findAll('#pane-tags .el-tag')
    expect(tags.map(tag => tag.text())).toEqual(['关注全女健身房', '待跟进'])
    expect(tags[0].find('.el-tag__close').exists()).toBe(false)
    expect(tags[1].find('.el-tag__close').exists()).toBe(true)
  })

  it('画像标签明细展示本人证据、处理时间、策略版本和历史缺证状态', async () => {
    api.detail.mockResolvedValue({
      basic_info: { user_id: profileCustomerId, user_name: '证据客户' },
      tags: ['人工标签'],
      profile_tags: ['游泳意向', '历史画像'],
      manual_tags: ['人工标签'],
      profile_tag_evidence: [
        { tag: '游泳意向', source: 'ai_profile', evidence_hub_ids: [103], evidence_at: '2026-12-15T10:00:00Z', policy_version: 3, evidence_status: 'verified' },
        { tag: '历史画像', source: 'ai_profile', evidence_hub_ids: [], evidence_status: 'legacy_evidence_missing' },
        { tag: '人工标签', source: 'user', evidence_hub_ids: [], evidence_status: 'manual' }
      ]
    })
    await mountCustomerList()
    await openTagTab()

    const evidence = wrapper.get('.tag-evidence-list').text()
    expect(evidence).toContain('游泳意向')
    expect(evidence).not.toContain('#103')
    expect(evidence).toContain('3')
    expect(evidence).toContain('历史画像')
    expect(evidence).toContain(i18n.global.t('profileTagSuggestions.legacyEvidenceMissing'))
    expect(evidence).toContain('人工标签')
  })

  it('移除与画像重名的人工标签后仍展示画像标签', async () => {
    api.detail.mockResolvedValue({
      basic_info: { user_id: '97bf216e-f7a9-4680-8fda-50396e54e843', user_name: 'wuli金宝' },
      tags: ['分享日常行程'],
      user_profile: { tags: ['分享日常行程'] }
    })
    await mountCustomerList()

    await wrapper.get('#tab-tags').trigger('click')
    await settle(wrapper)
    await wrapper.get('#pane-tags .el-tag__close').trigger('click')
    await settle(wrapper)

    expect(api.removeTag).toHaveBeenCalledWith('97bf216e-f7a9-4680-8fda-50396e54e843', '分享日常行程')
    expect(wrapper.findAll('.customer-header .el-tag').map(tag => tag.text())).toEqual(['分享日常行程'])
    expect(wrapper.find('#pane-tags .el-tag__close').exists()).toBe(false)
  })

  it('删除A标签期间切换B，迟到响应不改变B的同名标签', async () => {
    mockSelectableCustomers()
    let resolveDeletion
    api.removeTag.mockReturnValueOnce(new Promise(resolve => { resolveDeletion = resolve }))
    await mountCustomerList()
    await openTagTab()

    await wrapper.get('#pane-tags .el-tag__close').trigger('click')
    expect(api.removeTag).toHaveBeenCalledWith(profileCustomerId, '待跟进')
    await wrapper.findAll('.el-table__row')[1].trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.customer-header h2').text()).toBe('客户B')

    resolveDeletion({ user_id: profileCustomerId, tags: [] })
    await settle(wrapper)

    expect(displayedTags()).toEqual(['画像B', '待跟进'])
    expect(wrapper.get('#pane-tags .el-tag__close').exists()).toBe(true)
  })

  it('删除A后切换B再重选A，旧删除响应不覆盖重新加载的标签', async () => {
    mockSelectableCustomers()
    let resolveDeletion
    api.removeTag.mockReturnValueOnce(new Promise(resolve => { resolveDeletion = resolve }))
    await mountCustomerList()
    await openTagTab()

    await wrapper.get('#pane-tags .el-tag__close').trigger('click')
    await wrapper.findAll('.el-table__row')[1].trigger('click')
    await settle(wrapper)
    api.detail.mockResolvedValueOnce({
      basic_info: { user_id: profileCustomerId, user_name: '重新加载A' },
      tags: ['待跟进', '新人工标签'],
      user_profile: { tags: ['新画像A'] }
    })
    await wrapper.findAll('.el-table__row')[0].trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.customer-header h2').text()).toBe('重新加载A')

    resolveDeletion({ user_id: profileCustomerId, tags: [] })
    await settle(wrapper)

    expect(displayedTags()).toEqual(['新画像A', '待跟进', '新人工标签'])
  })

  it('带空格标签采用API最终标签集合并展示，画像标签保持只读', async () => {
    ElMessageBox.prompt.mockResolvedValueOnce({ value: '  关注全女健身房  ' })
    api.addTag.mockResolvedValueOnce({ user_id: profileCustomerId, tags: ['关注全女健身房', '服务端保留标签'] })
    await mountCustomerList()

    await clickAddTag()

    expect(api.addTag).toHaveBeenCalledWith(profileCustomerId, '关注全女健身房')
    expect(displayedTags()).toEqual(['关注全女健身房', '分享日常行程', '服务端保留标签'])
    const tags = wrapper.findAll('#pane-tags .el-tag')
    expect(tags[0].find('.el-tag__close').exists()).toBe(true)
    expect(tags[1].find('.el-tag__close').exists()).toBe(false)
    expect(tags[2].find('.el-tag__close').exists()).toBe(true)
  })

  it('删除后采用API最终人工标签集并保留只读画像标签', async () => {
    api.detail.mockResolvedValueOnce({
      basic_info: { user_id: profileCustomerId, user_name: '客户A' },
      tags: ['待跟进'],
      user_profile: { tags: ['画像A'] }
    })
    api.removeTag.mockResolvedValueOnce({ user_id: profileCustomerId, tags: ['服务端新增标签'] })
    await mountCustomerList()
    await openTagTab()

    await wrapper.get('#pane-tags .el-tag__close').trigger('click')
    await settle(wrapper)

    expect(displayedTags()).toEqual(['画像A', '服务端新增标签'])
    expect(wrapper.findAll('#pane-tags .el-tag')[0].find('.el-tag__close').exists()).toBe(false)
  })

  it('A添加标签响应迟到，不改变已经选中的B', async () => {
    mockSelectableCustomers()
    let resolveAddition
    api.addTag.mockReturnValueOnce(new Promise(resolve => { resolveAddition = resolve }))
    await mountCustomerList()
    await clickAddTag()
    expect(api.addTag).toHaveBeenCalledWith(profileCustomerId, '新标签')

    await wrapper.findAll('.el-table__row')[1].trigger('click')
    await settle(wrapper)
    resolveAddition({ user_id: profileCustomerId, tags: ['待跟进', '新标签'] })
    await settle(wrapper)

    expect(wrapper.get('.customer-header h2').text()).toBe('客户B')
    expect(displayedTags()).toEqual(['画像B', '待跟进'])
  })

  it('A标签输入框尚未确认时切换B，确认旧输入不会提交给B', async () => {
    mockSelectableCustomers()
    let resolvePrompt
    ElMessageBox.prompt.mockReturnValueOnce(new Promise(resolve => { resolvePrompt = resolve }))
    await mountCustomerList()
    await clickAddTag()

    await wrapper.findAll('.el-table__row')[1].trigger('click')
    await settle(wrapper)
    resolvePrompt({ value: '旧客户输入' })
    await settle(wrapper)

    expect(api.addTag).not.toHaveBeenCalled()
    expect(displayedTags()).toEqual(['画像B', '待跟进'])
  })

  it('同客户添加完成后才发送删除，并采用最后一次服务端标签', async () => {
    mockSelectableCustomers()
    let resolveAddition
    let resolveDeletion
    api.addTag.mockReturnValueOnce(new Promise(resolve => { resolveAddition = resolve }))
    api.removeTag.mockReturnValueOnce(new Promise(resolve => { resolveDeletion = resolve }))
    await mountCustomerList()
    await openTagTab()
    await clickAddTag()
    expect(api.addTag).toHaveBeenCalledWith(profileCustomerId, '新标签')

    await wrapper.get('#pane-tags .el-tag__close').trigger('click')
    await settle(wrapper)
    expect(api.removeTag).not.toHaveBeenCalled()
    resolveAddition({ user_id: profileCustomerId, tags: ['待跟进', '新标签'] })
    await settle(wrapper)
    expect(api.removeTag).toHaveBeenCalledWith(profileCustomerId, '待跟进')
    resolveDeletion({ user_id: profileCustomerId, tags: ['新标签'] })
    await settle(wrapper)

    expect(displayedTags()).toEqual(['画像A', '新标签'])
  })

  it('同客户删除完成后才发送添加，不复活已删除的标签', async () => {
    mockSelectableCustomers()
    let resolveDeletion
    let resolveAddition
    api.removeTag.mockReturnValueOnce(new Promise(resolve => { resolveDeletion = resolve }))
    api.addTag.mockReturnValueOnce(new Promise(resolve => { resolveAddition = resolve }))
    await mountCustomerList()
    await openTagTab()
    await wrapper.get('#pane-tags .el-tag__close').trigger('click')
    await clickAddTag()

    expect(api.addTag).not.toHaveBeenCalled()
    resolveDeletion({ user_id: profileCustomerId, tags: [] })
    await settle(wrapper)
    expect(api.addTag).toHaveBeenCalledWith(profileCustomerId, '新标签')
    resolveAddition({ user_id: profileCustomerId, tags: ['新标签'] })
    await settle(wrapper)

    expect(displayedTags()).toEqual(['画像A', '新标签'])
  })

  it('连续删除两个标签按顺序持久化，不回写已经删除的标签', async () => {
    mockSelectableCustomers()
    api.detail.mockResolvedValueOnce({
      basic_info: { user_id: profileCustomerId, user_name: '客户A' },
      tags: ['待跟进', '已联系'],
      user_profile: { tags: ['画像A'] }
    })
    let resolveFirstDeletion
    api.removeTag.mockReturnValueOnce(new Promise(resolve => { resolveFirstDeletion = resolve }))
    api.removeTag.mockResolvedValueOnce({ tags: [] })
    await mountCustomerList()
    await openTagTab()

    const closeButtons = wrapper.findAll('#pane-tags .el-tag__close')
    await closeButtons[0].trigger('click')
    await closeButtons[1].trigger('click')
    await settle(wrapper)
    expect(api.removeTag).toHaveBeenCalledTimes(1)
    resolveFirstDeletion({ tags: ['已联系'] })
    await settle(wrapper)

    expect(api.removeTag.mock.calls).toEqual([[profileCustomerId, '待跟进'], [profileCustomerId, '已联系']])
    expect(displayedTags()).toEqual(['画像A'])
  })

  it('一次增删失败不会卡住同客户后续标签操作', async () => {
    mockSelectableCustomers()
    let rejectDeletion
    api.removeTag.mockReturnValueOnce(new Promise((_resolve, reject) => { rejectDeletion = reject }))
    api.addTag.mockResolvedValueOnce({ tags: ['待跟进', '新标签'] })
    vi.spyOn(console, 'warn').mockImplementation(() => {})
    await mountCustomerList()
    await openTagTab()
    await wrapper.get('#pane-tags .el-tag__close').trigger('click')
    await clickAddTag()

    expect(api.addTag).not.toHaveBeenCalled()
    rejectDeletion(new Error('暂时失败'))
    await settle(wrapper)

    expect(api.addTag).toHaveBeenCalledWith(profileCustomerId, '新标签')
    expect(displayedTags()).toEqual(['画像A', '待跟进', '新标签'])
  })

  it('A的未完成标签操作不阻塞B，A的迟到结果不改变B', async () => {
    mockSelectableCustomers()
    let resolveDeletion
    api.removeTag.mockReturnValueOnce(new Promise(resolve => { resolveDeletion = resolve }))
    api.addTag.mockResolvedValueOnce({ tags: ['待跟进', '新标签'] })
    await mountCustomerList()
    await openTagTab()
    await wrapper.get('#pane-tags .el-tag__close').trigger('click')
    await wrapper.findAll('.el-table__row')[1].trigger('click')
    await settle(wrapper)
    await clickAddTag()

    expect(api.addTag).toHaveBeenCalledWith(otherCustomerId, '新标签')
    expect(displayedTags()).toEqual(['画像B', '待跟进', '新标签'])
    resolveDeletion({ tags: [] })
    await settle(wrapper)
    expect(displayedTags()).toEqual(['画像B', '待跟进', '新标签'])
  })

  it('A的排队操作开始时，不会丢弃正在等待的B标签结果', async () => {
    mockSelectableCustomers()
    let resolveFirstDeletion
    let resolveOtherDeletion
    let resolveQueuedAddition
    api.removeTag.mockReturnValueOnce(new Promise(resolve => { resolveFirstDeletion = resolve }))
    api.removeTag.mockReturnValueOnce(new Promise(resolve => { resolveOtherDeletion = resolve }))
    api.addTag.mockReturnValueOnce(new Promise(resolve => { resolveQueuedAddition = resolve }))
    await mountCustomerList()
    await openTagTab()
    await wrapper.get('#pane-tags .el-tag__close').trigger('click')
    await clickAddTag()
    expect(api.addTag).not.toHaveBeenCalled()

    await wrapper.findAll('.el-table__row')[1].trigger('click')
    await settle(wrapper)
    await wrapper.get('#pane-tags .el-tag__close').trigger('click')
    await settle(wrapper)
    expect(api.removeTag).toHaveBeenLastCalledWith(otherCustomerId, '待跟进')

    resolveFirstDeletion({ tags: [] })
    await settle(wrapper)
    expect(api.addTag).toHaveBeenCalledWith(profileCustomerId, '新标签')
    resolveOtherDeletion({ tags: ['B服务端标签'] })
    await settle(wrapper)
    resolveQueuedAddition({ tags: ['新标签'] })
    await settle(wrapper)

    expect(displayedTags()).toEqual(['画像B', 'B服务端标签'])
  })

  it('切换B再重选A后，同客户的旧详情不能覆盖新加载的标签', async () => {
    mockSelectableCustomers()
    let resolveOldDetail
    api.detail.mockReturnValueOnce(new Promise(resolve => { resolveOldDetail = resolve }))
    await mountCustomerList()
    await wrapper.findAll('.el-table__row')[1].trigger('click')
    await settle(wrapper)
    api.detail.mockResolvedValueOnce({
      basic_info: { user_id: profileCustomerId, user_name: '新详情A' },
      tags: ['新人工标签'],
      user_profile: { tags: ['新画像A'] }
    })
    await wrapper.findAll('.el-table__row')[0].trigger('click')
    await settle(wrapper)
    expect(displayedTags()).toEqual(['新画像A', '新人工标签'])

    resolveOldDetail({
      basic_info: { user_id: profileCustomerId, user_name: '旧详情A' },
      tags: ['旧人工标签'],
      user_profile: { tags: ['旧画像A'] }
    })
    await settle(wrapper)

    expect(wrapper.get('.customer-header h2').text()).toBe('新详情A')
    expect(displayedTags()).toEqual(['新画像A', '新人工标签'])
  })

  it('标签页展示只读供应链提取标签与溯源，不并入可编辑标签', async () => {
    api.supplyChainTags.mockResolvedValueOnce({
      customer_id: profileCustomerId,
      total: 2,
      items: [
        { tag: '需求方', category: 'role', item_id: 'item-1', item_revision: 2, role: 'buyer', evidence_id: 'ev-1', source_type: 'system_message', excerpt: '需要上海投流' },
        { tag: '上海', category: 'location', item_id: 'item-1', item_revision: 2, role: 'buyer', evidence_id: 'ev-2', excerpt: '上海美业' }
      ]
    })
    await mountCustomerList()
    await openTagTab()
    const section = wrapper.get('[data-testid="supply-chain-customer-tags"]')
    expect(section.text()).toContain('供应链提取标签')
    expect(section.text()).toContain('需求方')
    expect(section.text()).toContain('需要上海投流')
    expect(section.text()).toContain('上海')
    expect(section.text()).not.toContain('item-1')
    expect(section.text()).not.toContain('ev-1')
    expect(section.text()).toContain('角色')
    expect(section.text()).toContain('买方需求')
    expect(section.findAll('.el-tag__close')).toHaveLength(0)
    expect(wrapper.findAll('.customer-header .el-tag').map(tag => tag.text())).not.toContain('需求方')
    expect(wrapper.vm.current.tags).not.toContain('需求方')
    await wrapper.get('[data-testid="supply-chain-tag-source"]').trigger('click')
    expect(api.push).toHaveBeenCalledWith({
      path: '/customer360/list',
      query: { id: profileCustomerId, tab: 'communications' }
    })
    await wrapper.get('[data-testid="supply-chain-tag-trace"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.findAllComponents(ElDialog).some(dialog => dialog.props('modelValue') === true)).toBe(true)
  })

  it('主数据标签隐藏内部 inbound 标记，只读供应链标签保持独立分区', async () => {
    api.detail.mockResolvedValueOnce({
      basic_info: { user_id: profileCustomerId, user_name: '客户A' },
      tags: ['inbound', 'VIP'],
      user_profile: { tags: ['inbound', '画像A'] }
    })
    api.supplyChainTags.mockResolvedValueOnce({
      customer_id: profileCustomerId,
      total: 1,
      items: [{ tag: '上海', category: 'location', item_id: 'item-1', item_revision: 1, role: 'buyer', evidence_id: 'ev-1', excerpt: '上海美业' }]
    })
    await mountCustomerList()
    await openTagTab()
    expect(displayedTags()).toEqual(['画像A', 'VIP'])
    expect(wrapper.find('[data-testid="customer-master-tags-empty"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="supply-chain-customer-tags"]').text()).toContain('上海')
    expect(wrapper.get('[data-testid="supply-chain-customer-tags"]').text()).not.toContain('inbound')
  })

  it('客户无供应链标签权限时静默隐藏只读分区，原标签页保持可用', async () => {
    api.supplyChainTags.mockRejectedValueOnce(Object.assign(new Error('forbidden'), { status: 403 }))
    await mountCustomerList()
    await openTagTab()
    expect(wrapper.find('[data-testid="supply-chain-customer-tags"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('供应链标签加载失败')
    expect(wrapper.get('.customer-header').text()).toContain('wuli金宝')
    expect(wrapper.get('#pane-tags').text()).toContain('添加标签')
  })

  it('供应链标签加载失败给出提示但不阻塞客户详情', async () => {
    api.supplyChainTags.mockRejectedValueOnce(new Error('供应链标签服务不可用'))
    await mountCustomerList()
    await openTagTab()
    expect(wrapper.get('[data-testid="supply-chain-customer-tags"]').text()).toContain('供应链标签服务不可用')
    expect(wrapper.get('.customer-header').text()).toContain('wuli金宝')
    expect(wrapper.get('#pane-tags').text()).toContain('添加标签')
  })

  it('同路由切换客户重新加载供应链标签，旧客户迟到结果不覆盖新客户', async () => {
    const first = Promise.withResolvers()
    api.supplyChainTags
      .mockImplementationOnce(() => first.promise)
      .mockResolvedValueOnce({
        customer_id: otherCustomerId,
        total: 1,
        items: [{ tag: 'B标签', category: 'title', item_id: 'item-b', item_revision: 1, role: 'seller', evidence_id: 'ev-b', excerpt: 'B证据' }]
      })
    api.detail.mockImplementation(async id => ({
      basic_info: { user_id: id, user_name: id === otherCustomerId ? '客户B' : '客户A' },
      tags: []
    }))
    await mountCustomerList()
    expect(wrapper.get('.customer-header h2').text()).toBe('客户A')
    api.query.id = otherCustomerId
    await settle(wrapper)
    expect(api.supplyChainTags).toHaveBeenNthCalledWith(1, profileCustomerId, { include_historical: true })
    expect(api.supplyChainTags).toHaveBeenNthCalledWith(2, otherCustomerId, { include_historical: true })
    await openTagTab()
    expect(wrapper.get('[data-testid="supply-chain-customer-tags"]').text()).toContain('B标签')
    first.resolve({
      customer_id: profileCustomerId,
      total: 1,
      items: [{ tag: 'A旧标签', category: 'title', item_id: 'item-a', item_revision: 1, role: 'buyer', evidence_id: 'ev-a', excerpt: 'A证据' }]
    })
    await settle(wrapper)
    const section = wrapper.get('[data-testid="supply-chain-customer-tags"]').text()
    expect(section).toContain('B标签')
    expect(section).not.toContain('A旧标签')
  })
})
