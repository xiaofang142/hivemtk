import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({ list: vi.fn(), detail: vi.fn(), events: vi.fn(), messages: vi.fn(), orders: vi.fn(), followups: vi.fn() }))
const push = vi.hoisted(() => vi.fn())

vi.mock('@/api/customer360.js', () => ({
  getCustomerList: api.list,
  getCustomerDetail: api.detail,
  getCustomerEvents: api.events,
  getCustomerMessages: api.messages,
  addCustomerTag: vi.fn(),
  removeCustomerTag: vi.fn()
}))
vi.mock('@/api/integration.js', () => ({ getExternalOrdersByCustomer: api.orders }))
vi.mock('@/api/customerSession.js', () => ({ createSession: vi.fn(), sendMessage: vi.fn() }))
vi.mock('@/api/followupRecord.js', () => ({ followupRecordApi: { list: api.followups, create: vi.fn() } }))
vi.mock('@/stores/channelCatalog', () => ({
  useChannelCatalogStore: () => ({
    ensure: vi.fn(),
    channelLabel: (value) => value,
    channels: [],
    allChannels: [],
    accountOptions: () => []
  })
}))
vi.mock('vue-router', () => ({ useRoute: () => ({ query: {} }), useRouter: () => ({ push }) }))
vi.mock('@/router', () => ({ ensureRouteLoaded: vi.fn(async () => {}) }))

import CustomerList from '@/views/customer360/List.vue'
import i18n from '@/i18n'

let wrapper

beforeEach(() => {
  vi.clearAllMocks()
  api.list.mockResolvedValue({ list: { c1: { basic_info: { user_id: 'c1', user_name: '客户甲', user_phone: '13000000000' } } }, total: 1 })
  api.detail.mockResolvedValue({ basic_info: { user_id: 'c1', user_name: '客户甲' }, tags: [] })
  api.events.mockResolvedValue({ events: [] })
  api.messages.mockResolvedValue({ message_history: [] })
  api.orders.mockResolvedValue({ list: [] })
  api.followups.mockResolvedValue({ list: [] })
})

afterEach(() => {
  wrapper?.unmount()
})

const mountPage = async () => {
  wrapper = mount(CustomerList, { global: { plugins: [createPinia(), ElementPlus, i18n] } })
  await settle(wrapper)
  return wrapper
}

describe('客户 360 客户管理页的入口范围', () => {
  it('左栏不提供「客户智能体管理」按钮，也不跳转画像智能体管理页', async () => {
    const page = await mountPage()

    expect(page.find('.customer-360-page').exists()).toBe(true)
    expect(page.text()).not.toContain('客户智能体管理')
    expect(page.findAll('button').some((btn) => btn.text().includes('客户智能体'))).toBe(false)
    expect(push).not.toHaveBeenCalledWith('/customer360/profile-agents')
  })

  it('搜索与筛选仍是左栏唯一的检索入口', async () => {
    const page = await mountPage()

    expect(page.find('input[placeholder="搜索客户(姓名/手机/邮箱)"]').exists()).toBe(true)
    expect(page.find('.left-panel .filter-row').exists()).toBe(true)
  })
})
