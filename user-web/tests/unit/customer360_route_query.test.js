import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { reactive } from 'vue'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import { createPinia } from 'pinia'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({
  list: vi.fn(),
  detail: vi.fn(),
  events: vi.fn(),
  messages: vi.fn(),
  orders: vi.fn(),
  push: vi.fn(),
  query: {}
}))
vi.mock('@/api/customer360.js', () => ({
  getCustomerList: api.list,
  getCustomerDetail: api.detail,
  getCustomerEvents: api.events,
  getCustomerMessages: api.messages,
  addCustomerTag: vi.fn(),
  removeCustomerTag: vi.fn()
}))
vi.mock('@/api/integration.js', () => ({ getExternalOrdersByCustomer: api.orders }))
vi.mock('@/api/supplyChain', () => ({
  getSupplyChainCustomerTags: vi.fn().mockResolvedValue({ items: [], total: 0 }),
  getSupplyChainCustomer360: vi.fn().mockResolvedValue({}),
  getSupplyChainChat: vi.fn().mockResolvedValue({}),
  listSupplyChainItems: vi.fn().mockResolvedValue({ items: [] }),
  searchSupplyChain: vi.fn().mockResolvedValue({})
}))
vi.mock('@/api/customerSession.js', () => ({ createSession: vi.fn(), sendMessage: vi.fn() }))
vi.mock('@/api/followupRecord.js', () => ({
  followupRecordApi: {
    list: vi.fn().mockResolvedValue({ list: [] }),
    create: vi.fn(),
    options: vi.fn().mockResolvedValue({ accounts: [], owners: [] })
  }
}))
vi.mock('@/api/crm', () => ({ crmApi: { businessDictionary: vi.fn().mockResolvedValue({ list: [] }) } }))
vi.mock('@/api/channelCatalog.js', () => ({ default: { catalog: async () => ({ channels: [], accounts: [] }) } }))
vi.mock('@/api/channelAccount.js', () => ({ default: { listChannels: async () => [] } }))
vi.mock('vue-router', () => ({ useRoute: () => api, useRouter: () => ({ push: api.push }) }))
vi.mock('@/router', () => ({ ensureRouteLoaded: vi.fn(async () => {}) }))

import Customer from '@/views/customer360/List.vue'
import i18n from '@/i18n'

let wrapper
const customer = (id) => [String(id), { basic_info: { user_id: String(id), user_name: `客户${id}` } }]

const response = (entries, total = entries.length) => ({ list: Object.fromEntries(entries), total })

beforeEach(() => {
  vi.clearAllMocks()
  api.query = reactive({ id: 'A' })
  api.list.mockResolvedValue(response([customer('A'), customer('B'), customer('C')], 3))
  api.detail.mockImplementation(id => Promise.resolve({ basic_info: { user_id: id, user_name: `详情${id}` }, tags: [] }))
  api.events.mockResolvedValue({ events: [] })
  api.orders.mockResolvedValue({ list: [] })
  api.messages.mockResolvedValue({ sources: [], source_key: '', message_history: [], located_message_id: '', total: 0 })
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = undefined
  ElMessage.closeAll()
  vi.restoreAllMocks()
})

async function mountPage() {
  wrapper = mount(Customer, { global: { plugins: [createPinia(), ElementPlus, i18n] } })
  await settle(wrapper)
  return wrapper
}

describe('客户 360 路由 query.id 同步', () => {
  it('首屏加载一次，query.id 变化切换客户，同 ID 不重复请求，清空后重置', async () => {
    await mountPage()
    expect(api.detail).toHaveBeenCalledTimes(1)
    expect(api.detail).toHaveBeenCalledWith('A')
    expect(wrapper.get('.customer-header').text()).toContain('详情A')
    api.detail.mockClear()
    api.events.mockClear()

    api.query.id = 'B'
    await settle(wrapper)
    expect(api.detail).toHaveBeenCalledTimes(1)
    expect(api.detail).toHaveBeenCalledWith('B')
    expect(wrapper.get('.customer-header').text()).toContain('详情B')

    api.query.id = ' B '
    await settle(wrapper)
    expect(api.detail).toHaveBeenCalledTimes(1)

    api.query.id = ''
    await settle(wrapper)
    expect(wrapper.find('.customer-header').exists()).toBe(false)
    expect(wrapper.text()).toContain('请从左侧选择客户')

    api.query.id = 'A'
    await settle(wrapper)
    expect(api.detail).toHaveBeenCalledTimes(2)
    expect(wrapper.get('.customer-header').text()).toContain('详情A')
  })

  it('迟到的旧客户详情不覆盖新 query.id 客户，清空后旧响应也不回填', async () => {
    await mountPage()
    api.detail.mockClear()
    const oldDetail = Promise.withResolvers()
    const newDetail = Promise.withResolvers()
    api.detail.mockImplementationOnce(() => oldDetail.promise).mockImplementationOnce(() => newDetail.promise)

    api.query.id = 'B'
    await settle(wrapper)
    api.query.id = 'C'
    await settle(wrapper)
    newDetail.resolve({ basic_info: { user_id: 'C', user_name: '详情C' }, tags: [] })
    await settle(wrapper)
    oldDetail.resolve({ basic_info: { user_id: 'B', user_name: '旧详情B' }, tags: [] })
    await settle(wrapper)
    expect(wrapper.get('.customer-header').text()).toContain('详情C')
    expect(wrapper.text()).not.toContain('旧详情B')

    const pendingDetail = Promise.withResolvers()
    api.detail.mockImplementationOnce(() => pendingDetail.promise)
    api.query.id = 'B'
    await settle(wrapper)
    api.query.id = ''
    await settle(wrapper)
    pendingDetail.resolve({ basic_info: { user_id: 'B', user_name: '迟到B' }, tags: [] })
    await settle(wrapper)
    expect(wrapper.find('.customer-header').exists()).toBe(false)
    expect(wrapper.text()).toContain('请从左侧选择客户')
  })

  it('沟通记录标签透传路由定位参数并自动高亮目标消息', async () => {
    api.query = reactive({
      id: 'A',
      tab: 'communications',
      account_id: 'acc-1',
      session_id: 'sess-1',
      message_id: 'hub:77',
      author_id: 'author-1'
    })
    api.messages.mockResolvedValueOnce({
      sources: [{ source_key: 'a', source_account_id: 'acc-1', source_channel: 'qq', verified: true }],
      source_key: 'a',
      located_message_id: 'hub:77',
      message_history: [{ id: 'hub:77', is_target: true, platform: 'qq', sender_type: 'customer', content: '供应链证据目标消息' }],
      next_cursor: '',
      total: 1
    })
    await mountPage()
    expect(api.messages).toHaveBeenCalledWith('A', expect.objectContaining({
      account_id: 'acc-1',
      session_id: 'sess-1',
      message_id: 'hub:77',
      author_id: 'author-1'
    }), expect.any(AbortSignal))
    expect(api.messages.mock.lastCall[1]).not.toHaveProperty('locate_origin')
    expect(wrapper.get('[data-target-message="true"]').text()).toContain('供应链证据目标消息')
    expect(wrapper.text()).toContain('目标消息')
  })
})
