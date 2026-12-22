import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { reactive } from 'vue'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElDialog } from 'element-plus'
import { createPinia } from 'pinia'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({
  list: vi.fn(),
  detail: vi.fn(),
  events: vi.fn(),
  orders: vi.fn(),
  followups: vi.fn(),
  supplyChainCustomer360: vi.fn(),
  supplyChainCustomerTags: vi.fn(),
  push: vi.fn(),
  query: {}
}))

vi.mock('@/api/customer360.js', () => ({
  getCustomerList: api.list,
  getCustomerDetail: api.detail,
  getCustomerEvents: api.events,
  getCustomerMessages: vi.fn().mockResolvedValue({ message_history: [] }),
  addCustomerTag: vi.fn(),
  removeCustomerTag: vi.fn()
}))
vi.mock('@/api/supplyChain', () => ({
  getSupplyChainCustomer360: api.supplyChainCustomer360,
  getSupplyChainCustomerTags: api.supplyChainCustomerTags,
  getSupplyChainChat: vi.fn().mockResolvedValue({}),
  getSupplyChainNotificationDetail: vi.fn(),
  listSupplyChainItems: vi.fn(),
  searchSupplyChain: vi.fn(),
  markSupplyChainNotificationRead: vi.fn(),
  openSupplyChainLead: vi.fn(),
  clickSupplyChainSource: vi.fn(),
  recordSupplyChainEmployeeAction: vi.fn()
}))
vi.mock('@/api/integration.js', () => ({ getExternalOrdersByCustomer: api.orders }))
vi.mock('@/api/customerSession.js', () => ({ createSession: vi.fn(), sendMessage: vi.fn() }))
vi.mock('@/api/followupRecord.js', () => ({
  followupRecordApi: {
    list: api.followups,
    create: vi.fn(),
    options: vi.fn().mockResolvedValue({ accounts: [], owners: [] })
  }
}))
vi.mock('@/api/crm', () => ({ crmApi: { businessDictionary: vi.fn().mockResolvedValue({ list: [] }) } }))
vi.mock('@/api/channelCatalog.js', () => ({ default: { catalog: async () => ({ channels: [], accounts: [] }) } }))
vi.mock('@/api/channelAccount.js', () => ({ default: { listChannels: async () => [] } }))
vi.mock('@/stores/channelCatalog', () => ({
  useChannelCatalogStore: () => ({
    ensure: vi.fn(),
    channelLabel: value => value,
    channels: [],
    allChannels: [],
    accountOptions: () => []
  })
}))
vi.mock('vue-router', () => ({ useRoute: () => api, useRouter: () => ({ push: api.push }) }))
vi.mock('@/router', () => ({ ensureRouteLoaded: vi.fn(async () => {}) }))

import CustomerList from '@/views/customer360/List.vue'
import i18n from '@/i18n'

let wrapper

const projection = () => ({
  tenant_id: 1,
  surface: 'customer360',
  status: 'matched',
  task_status: 'completed',
  buyer: {
    role: 'buyer',
    page: 1,
    page_size: 20,
    total_items: 1,
    total_customers: 1,
    has_more: false,
    items: [{
      item_id: 'item-b1',
      customer_id: 'cust-jia',
      customer_name: '买方甲',
      role: 'buyer',
      source_account_id: 'acc-a',
      title: '抖音投流需求',
      specification: '上海美业',
      price: '预算8000',
      historical: false,
      source_restricted: false,
      evidence: [],
      matches: []
    }]
  },
  seller: { role: 'seller', page: 1, page_size: 20, total_items: 0, total_customers: 0, has_more: false, items: [] }
})

beforeEach(() => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  api.query = reactive({ id: 'cust-jia' })
  api.list.mockResolvedValue({
    list: { 'cust-jia': { basic_info: { user_id: 'cust-jia', user_name: '客户甲', source_account_id: 'acc-a' } } },
    total: 1
  })
  api.detail.mockResolvedValue({
    basic_info: { user_id: 'cust-jia', user_name: '客户甲', source_account_id: 'acc-a' },
    tags: []
  })
  api.events.mockResolvedValue({ events: [] })
  api.orders.mockResolvedValue({ list: [] })
  api.followups.mockResolvedValue({ list: [] })
  api.supplyChainCustomer360.mockResolvedValue(projection())
  api.supplyChainCustomerTags.mockResolvedValue({ customer_id: 'cust-jia', items: [], total: 0 })
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = null
})

async function mountPage() {
  wrapper = mount(CustomerList, {
    global: {
      plugins: [createPinia(), ElementPlus, i18n],
      stubs: { ChannelSelect: true, ChannelAccountSelect: true }
    }
  })
  await settle(wrapper)
  return wrapper
}

async function openSupplyChainTab() {
  await wrapper.get('[data-testid="customer360-supply-chain"]').trigger('click')
  await settle(wrapper)
}

function workspaceDialog() {
  return wrapper.findAllComponents(ElDialog).find(dialog => dialog.props('modelValue') === true)
}

describe('客户 360 供应链入口来源账号上下文', () => {
  it('从供应链链接带 account_id 进入时保留来源账号查询并展示面板', async () => {
    api.query = reactive({ id: 'cust-jia', tab: 'supplyChain', account_id: 'acc-a' })
    await mountPage()
    await settle(wrapper)
    expect(api.supplyChainCustomer360).toHaveBeenCalledWith(expect.objectContaining({
      customer_id: 'cust-jia',
      account_id: 'acc-a'
    }))
  })
})

describe('客户 360 内嵌当前客户工作台弹框', () => {
  it('打开工作台以弹框内嵌当前客户工作台，不跳转路由并隐藏页头与模式切换', async () => {
    await mountPage()
    await openSupplyChainTab()
    api.supplyChainCustomer360.mockClear()
    await wrapper.get('[data-testid="customer360-supply-chain-workspace"]').trigger('click')
    await settle(wrapper)

    expect(api.push).not.toHaveBeenCalled()
    const dialog = workspaceDialog()
    expect(dialog).toBeDefined()
    expect(api.supplyChainCustomer360).toHaveBeenCalledWith(expect.objectContaining({
      customer_id: 'cust-jia',
      account_id: 'acc-a',
      buyer_page: 1,
      seller_page: 1
    }))
    const embedded = wrapper.get('[data-testid="workspace-customer360"]')
    expect(embedded.exists()).toBe(true)
    expect(wrapper.find('.el-dialog .page-head').exists()).toBe(false)
    expect(wrapper.findAll('.el-dialog [data-testid^="mode-"]')).toHaveLength(0)
    expect(wrapper.get('.el-dialog').text()).toContain('抖音投流需求')
  })

  it('面板内打开工作台入口同样走弹框，关闭后可重新打开并重新加载', async () => {
    await mountPage()
    await openSupplyChainTab()
    api.supplyChainCustomer360.mockClear()
    await wrapper.get('[data-testid="supply-chain-workspace-link"]').trigger('click')
    await settle(wrapper)
    expect(api.push).not.toHaveBeenCalled()
    expect(workspaceDialog()).toBeDefined()
    expect(api.supplyChainCustomer360).toHaveBeenCalledTimes(1)

    const dialog = workspaceDialog()
    dialog.vm.$emit('update:modelValue', false)
    await settle(wrapper)
    expect(wrapper.find('[data-testid="workspace-customer360"]').exists()).toBe(false)

    await wrapper.get('[data-testid="customer360-supply-chain-workspace"]').trigger('click')
    await settle(wrapper)
    expect(workspaceDialog()).toBeDefined()
    expect(api.supplyChainCustomer360).toHaveBeenCalledTimes(2)
    expect(wrapper.get('[data-testid="workspace-customer360"]').exists()).toBe(true)
  })

  it('沟通记录标签内的打开工作台入口也以弹框展示当前客户', async () => {
    api.query.tab = 'communications'
    await mountPage()
    await settle(wrapper)
    api.supplyChainCustomer360.mockClear()
    await wrapper.get('[data-testid="supply-chain-chat-workspace-link"]').trigger('click')
    await settle(wrapper)
    expect(api.push).not.toHaveBeenCalled()
    expect(workspaceDialog()).toBeDefined()
    expect(api.supplyChainCustomer360).toHaveBeenCalledWith(expect.objectContaining({ customer_id: 'cust-jia' }))
  })
})
