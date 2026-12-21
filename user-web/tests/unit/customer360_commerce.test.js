import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import ElementPlus from 'element-plus'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { settle } from './settle-helper'
import CustomerList from '@/views/customer360/List.vue'
import i18n from '@/i18n'

const api = vi.hoisted(() => ({ orders: vi.fn(), opportunities: vi.fn() }))
vi.mock('@/api/integration.js', () => ({ getExternalOrdersByCustomer: api.orders }))
vi.mock('@/api/customer360.js', () => ({
  getCustomerList: async () => ({ list: {}, total: 0 }),
  getCustomerDetail: async id => ({ basic_info: { user_id: id, user_name: 'Alex' } }),
  getCustomerEvents: async () => ({ events: [] }),
  getCustomerMessages: async () => ({ message_history: [] }),
  getCustomerOpportunities: api.opportunities,
  addCustomerTag: vi.fn(), removeCustomerTag: vi.fn()
}))
vi.mock('@/api/supplyChain', () => ({
  getSupplyChainCustomerTags: vi.fn().mockResolvedValue({ items: [], total: 0 }),
  getSupplyChainCustomer360: vi.fn().mockResolvedValue({}),
  getSupplyChainChat: vi.fn().mockResolvedValue({}),
  listSupplyChainItems: vi.fn().mockResolvedValue({ items: [] }),
  searchSupplyChain: vi.fn().mockResolvedValue({})
}))
vi.mock('@/api/followupRecord.js', () => ({ followupRecordApi: { list: async () => ({ list: [] }) } }))
vi.mock('@/stores/channelCatalog', () => ({ useChannelCatalogStore: () => ({
  ensure: vi.fn(), channelLabel: value => value, channels: [], allChannels: [], accountOptions: () => []
}) }))
vi.mock('vue-router', () => ({ useRoute: () => ({ query: { id: 'buyer' } }), useRouter: () => ({ push: vi.fn() }) }))
vi.mock('@/router', () => ({ ensureRouteLoaded: vi.fn(async () => {}) }))

const originalLocale = i18n.global.locale.value
let wrapper
async function showTab(name) {
  wrapper = mount(CustomerList, { global: { plugins: [createPinia(), ElementPlus, i18n] } })
  await settle(wrapper)
  wrapper.vm.activeTab = name
  await settle(wrapper)
}

beforeEach(() => {
  i18n.global.locale.value = 'zh'
  api.orders.mockReset().mockResolvedValue({ list: [], total: 0, pending_count: 0 })
  api.opportunities.mockReset().mockResolvedValue({ list: [], total: 0, pending: [] })
})
afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = originalLocale
})

describe('客户 360 交易归属', () => {
  it('按主档查询，待核订单与真正空结果分开显示', async () => {
    api.orders.mockResolvedValueOnce({ list: [], total: 0, pending_count: 1 })
    await showTab('orders')
    expect(api.orders).toHaveBeenCalledWith('buyer', 1, 50)
    expect(wrapper.text()).toContain('待核实')
    expect(wrapper.text()).not.toContain('暂无订单记录')
    await wrapper.vm.selectCustomer({ id: 'next' })
    await settle(wrapper)
    expect(wrapper.text()).toContain('暂无订单记录')
  })

  it('失败时可以重试，显示来源账号和匹配依据，并能查看第 51 条', async () => {
    const order = { order_id: 'first', total_amount: 1250, source_account_id: 'shop-a', match_basis: 'channel_user' }
    api.orders.mockRejectedValueOnce(new Error('unavailable'))
      .mockResolvedValueOnce({ list: Array.from({ length: 50 }, (_, i) => ({ ...order, order_id: `order-${i}` })), total: 51 })
      .mockResolvedValueOnce({ list: [{ ...order, order_id: 'final-order' }], total: 51 })
    await showTab('orders')
    expect(wrapper.text()).toContain('订单查询失败')
    expect(wrapper.text()).not.toContain('暂无订单记录')
    await wrapper.get('.commerce-retry').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('shop-a')
    expect(wrapper.text()).toContain('平台用户绑定')
    expect(wrapper.text()).toContain('1–50 / 51')
    await wrapper.get('.commerce-orders .btn-next').trigger('click')
    await settle(wrapper)
    expect(api.orders).toHaveBeenLastCalledWith('buyer', 2, 50)
    expect(wrapper.text()).toContain('final-order')
    expect(wrapper.text()).not.toContain('order-0')
  })

  it('商机可追至客户和线索，冲突记录另列待核原因', async () => {
    api.opportunities.mockResolvedValueOnce({
      list: [{ id: 'opp-1', customer_id: 'buyer', clue_id: 'lead-1', source_account_id: 'shop-a', match_basis: 'clue_id' }],
      total: 1, pending: [{ id: 'opp-2', reason: 'identity_conflict' }], pending_count: 1
    })
    await showTab('opportunities')
    expect(wrapper.text()).toContain('opp-1')
    expect(wrapper.text()).toContain('buyer')
    expect(wrapper.text()).toContain('lead-1')
    expect(wrapper.get('a[href="#/crm/profile360/buyer"]').text()).toBe('buyer')
    expect(wrapper.get('a[href="#/clue/list?clue_id=lead-1"]').text()).toBe('lead-1')
    expect(wrapper.text()).toContain('opp-2')
    expect(wrapper.text()).toContain('客户标识冲突')
  })

  it('管理员独立查看未关联商机，返回后恢复当前客户', async () => {
    api.opportunities.mockResolvedValueOnce({ list: [], total: 0, can_review: true })
      .mockResolvedValueOnce({ list: [], total: 0, pending: [{ id: 'unknown', reason: 'unmatched_identity' }], can_review: true })
    await showTab('opportunities')
    await wrapper.get('.commerce-opportunities .commerce-heading button').trigger('click')
    await settle(wrapper)
    expect(api.opportunities).toHaveBeenLastCalledWith(undefined, 1, 50, true)
    expect(wrapper.text()).toContain('全租户未关联商机')
    expect(wrapper.text()).toContain('客户标识无法唯一匹配')
    await wrapper.get('.commerce-opportunities .commerce-heading button').trigger('click')
    await settle(wrapper)
    expect(api.opportunities).toHaveBeenLastCalledWith('buyer', 1, 50, false)
    expect(wrapper.text()).not.toContain('unknown')
    expect(wrapper.find('.commerce-opportunities .commerce-heading button').exists()).toBe(false)
  })
})
