import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import SupplyChainCustomerPanel from '@/components/SupplyChainCustomerPanel.vue'
import SupplyChainChatPanel from '@/components/SupplyChainChatPanel.vue'
import SupplyChainSearchPanel from '@/components/SupplyChainSearchPanel.vue'
import { settle } from './settle-helper'

const supplyChainApi = vi.hoisted(() => ({
  getSupplyChainCustomer360: vi.fn(),
  getSupplyChainChat: vi.fn(),
  searchSupplyChain: vi.fn()
}))

vi.mock('@/api/supplyChain', () => supplyChainApi)

const buyerItem = {
  item_id: 'item-b1',
  customer_id: 'cust-jia',
  customer_name: '买方甲',
  role: 'buyer',
  source_account_id: 'acc-a',
  title: '抖音投流需求',
  specification: '上海美业',
  price: '预算8000',
  source_restricted: false,
  historical: false,
  visible_match_count: 1,
  evidence: [{ source_account_id: 'acc-a', session_id: 'sess-1', message_id: 'msg-1', author_id: 'author-a', excerpt: '需要上海美业投流' }],
  matches: [{ pair_id: 'pair-1', counterpart: { role: 'seller', customer_id: 'cust-yi', customer_name: '卖方乙', title: '投流服务报价', specification: '上海美业', price: '报价7000' } }]
}
const sellerItem = {
  ...buyerItem,
  item_id: 'item-s1',
  role: 'seller',
  source_account_id: 'acc-b',
  title: '投流服务报价',
  price: '报价7000',
  evidence: [{ source_account_id: 'acc-b', session_id: 'sess-2', message_id: 'msg-2', author_id: 'author-b', excerpt: '可承接上海投流报价' }],
  matches: [{ pair_id: 'pair-1', counterpart: { role: 'buyer', customer_id: 'cust-jia', customer_name: '买方甲', title: '抖音投流需求', specification: '上海美业', price: '预算8000' } }]
}

function projection(roleItems = { buyer: [buyerItem], seller: [sellerItem] }, overrides = {}) {
  return {
    status: 'matched',
    task_status: 'completed',
    buyer: { total_items: roleItems.buyer.length, total_customers: roleItems.buyer.length ? 1 : 0, items: roleItems.buyer },
    seller: { total_items: roleItems.seller.length, total_customers: roleItems.seller.length ? 1 : 0, items: roleItems.seller },
    ...overrides
  }
}

let wrapper
let router

function makeRouter() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', component: { template: '<div />' } },
      { path: '/supplyChain/workspace', name: 'SupplyChainWorkspace', component: { template: '<div />' } },
      { path: '/customer360/list', name: 'Customer360List', component: { template: '<div />' } },
      { path: '/messageHub/list', name: 'MessageHubList', component: { template: '<div />' } }
    ]
  })
}

async function mountWithRouter(component, props = {}) {
  router = makeRouter()
  await router.push('/')
  await router.isReady()
  wrapper = mount(component, { props, global: { plugins: [router, ElementPlus, i18n] } })
  await settle(wrapper)
  return wrapper
}

beforeEach(() => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  window.location.hash = ''
  supplyChainApi.getSupplyChainCustomer360.mockResolvedValue(projection())
  supplyChainApi.getSupplyChainChat.mockResolvedValue(projection())
  supplyChainApi.searchSupplyChain.mockResolvedValue(projection())
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = null
})

describe('供应链能力接入既有入口', () => {
  it('客户 360 面板展示买卖两份独立清单、证据和匹配计数', async () => {
    await mountWithRouter(SupplyChainCustomerPanel, { customerId: 'cust-jia', sourceAccountId: 'acc-a' })
    expect(supplyChainApi.getSupplyChainCustomer360).toHaveBeenCalledWith(expect.objectContaining({
      customer_id: 'cust-jia',
      include_historical: false
    }))
    expect(supplyChainApi.getSupplyChainCustomer360.mock.lastCall[0]).toMatchObject({ account_id: 'acc-a' })
    expect(wrapper.get('[data-testid="supply-chain-buyer-count"]').text()).toContain('买方客户 1 · 条目 1')
    expect(wrapper.get('[data-testid="supply-chain-seller-count"]').text()).toContain('卖方客户 1 · 条目 1')
    expect(wrapper.get('[data-testid="supply-chain-buyer-list"]').text()).toContain('抖音投流需求')
    expect(wrapper.get('[data-testid="supply-chain-buyer-list"]').text()).toContain('需要上海美业投流')
    expect(wrapper.get('[data-testid="supply-chain-buyer-list"]').text()).toContain('可见匹配 1')
    expect(wrapper.get('[data-testid="supply-chain-seller-list"]').text()).toContain('投流服务报价')
    expect(wrapper.get('[data-testid="supply-chain-seller-list"]').text()).toContain('可承接上海投流报价')
    const historyToggle = wrapper.findComponent({ name: 'ElCheckbox' })
    historyToggle.vm.$emit('update:modelValue', false)
    historyToggle.vm.$emit('change', false)
    await settle(wrapper)
    expect(supplyChainApi.getSupplyChainCustomer360).toHaveBeenLastCalledWith(expect.objectContaining({
      customer_id: 'cust-jia',
      include_historical: false
    }))
  })

  it('客户 360 面板支持点击查看匹配对方、来源对话与消息中心', async () => {
    await mountWithRouter(SupplyChainCustomerPanel, { customerId: 'cust-jia' })
    await wrapper.get('[data-testid="supply-chain-match-counterpart"]').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/customer360/list')
    expect(router.currentRoute.value.query).toEqual({ id: 'cust-yi', tab: 'supplyChain' })
    await wrapper.get('[data-testid="supply-chain-evidence-source"]').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/customer360/list')
    expect(router.currentRoute.value.query).toEqual({
      id: 'cust-jia', tab: 'communications', account_id: 'acc-a', session_id: 'sess-1', message_id: 'msg-1', author_id: 'author-a'
    })
    await wrapper.get('[data-testid="supply-chain-evidence-message-hub"]').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/messageHub/list')
    expect(router.currentRoute.value.query).toEqual({ account_id: 'acc-a', conversation_id: 'sess-1', sender_id: 'author-a' })
  })

  it('客户 360 面板受限时只显示泛化提示，不泄漏隐藏清单', async () => {
    supplyChainApi.getSupplyChainCustomer360.mockResolvedValueOnce({
      status: 'restricted',
      task_status: 'none',
      buyer: { total_items: 1, total_customers: 1, items: [{ ...buyerItem, customer_name: '隐藏客户', title: '隐藏需求', evidence: [{ excerpt: '隐藏原话' }] }] },
      seller: { total_items: 0, total_customers: 0, items: [] }
    })
    await mountWithRouter(SupplyChainCustomerPanel, { customerId: 'cust-hidden' })
    expect(wrapper.get('[data-testid="supply-chain-customer-restricted"]').text()).toContain('访问受限')
    expect(wrapper.text()).not.toContain('隐藏客户')
    expect(wrapper.text()).not.toContain('隐藏需求')
    expect(wrapper.text()).not.toContain('隐藏原话')
    expect(wrapper.find('[data-testid="supply-chain-buyer-list"]').exists()).toBe(false)
  })

  it('客户 360 面板展示结构化价格、历史与受限标识，并独立翻页', async () => {
    supplyChainApi.getSupplyChainCustomer360.mockResolvedValueOnce({
      status: 'matched',
      task_status: 'completed',
      buyer: {
        page: 1,
        page_size: 20,
        total_items: 21,
        total_customers: 1,
        has_more: true,
        items: [{ ...buyerItem, price: '预算8000', price_min: '7000', price_max: '8000', currency: 'CNY', unit: '项目', historical: true, source_restricted: true }]
      },
      seller: { page: 1, page_size: 20, total_items: 0, total_customers: 0, has_more: false, items: [] }
    })
    await mountWithRouter(SupplyChainCustomerPanel, { customerId: 'cust-jia' })
    const buyerText = wrapper.get('[data-testid="supply-chain-buyer-list"]').text()
    expect(buyerText).toContain('预算8000 (CNY 7000-8000/项目)')
    expect(buyerText).toContain('历史')
    expect(buyerText).toContain('来源受限')
    expect(wrapper.find('[data-testid="supply-chain-seller-pagination"]').exists()).toBe(false)
    supplyChainApi.getSupplyChainCustomer360.mockResolvedValueOnce(projection(
      { buyer: [{ ...buyerItem, item_id: 'item-b2', title: '第二页需求' }], seller: [] }
    ))
    await wrapper.get('[data-testid="supply-chain-buyer-pagination"] .btn-next').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.getSupplyChainCustomer360).toHaveBeenLastCalledWith(expect.objectContaining({
      customer_id: 'cust-jia',
      include_historical: false,
      buyer_page: 2,
      seller_page: 1
    }))
    expect(wrapper.get('[data-testid="supply-chain-buyer-list"]').text()).toContain('第二页需求')
  })

  it('客户 360 面板加载失败提示可重试，旧客户迟到响应不覆盖新客户', async () => {
    supplyChainApi.getSupplyChainCustomer360.mockRejectedValueOnce(new Error('网络中断'))
    await mountWithRouter(SupplyChainCustomerPanel, { customerId: 'cust-a' })
    expect(wrapper.get('[data-testid="supply-chain-customer-error"]').text()).toContain('网络中断')
    supplyChainApi.getSupplyChainCustomer360.mockResolvedValueOnce(projection())
    await wrapper.get('[data-testid="supply-chain-customer-retry"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="supply-chain-buyer-list"]').text()).toContain('抖音投流需求')

    const stale = Promise.withResolvers()
    supplyChainApi.getSupplyChainCustomer360.mockReturnValueOnce(stale.promise)
    await wrapper.setProps({ customerId: 'cust-old' })
    await settle(wrapper)
    supplyChainApi.getSupplyChainCustomer360.mockResolvedValueOnce(projection({
      buyer: [{ ...buyerItem, title: '新客户需求' }],
      seller: []
    }))
    await wrapper.setProps({ customerId: 'cust-new' })
    await settle(wrapper)
    stale.resolve(projection({ buyer: [{ ...buyerItem, title: '旧客户需求' }], seller: [] }))
    await settle(wrapper)
    const text = wrapper.get('[data-testid="supply-chain-buyer-list"]').text()
    expect(text).toContain('新客户需求')
    expect(text).not.toContain('旧客户需求')
  })

  it('客户 360 面板展示处理中、无匹配与查询失败状态', async () => {
    supplyChainApi.getSupplyChainCustomer360.mockResolvedValueOnce({
      status: 'no_visible_match', task_status: 'completed',
      buyer: { total_items: 0, total_customers: 0, items: [] },
      seller: { total_items: 0, total_customers: 0, items: [] }
    })
    await mountWithRouter(SupplyChainCustomerPanel, { customerId: 'cust-empty' })
    expect(wrapper.get('[data-testid="supply-chain-customer-empty"]').text()).toContain('暂无可见匹配')
    supplyChainApi.getSupplyChainCustomer360.mockResolvedValueOnce({
      status: 'no_visible_match', task_status: 'completed', hint: 'no_visible_items',
      buyer: { total_items: 0, total_customers: 0, items: [] },
      seller: { total_items: 0, total_customers: 0, items: [] }
    })
    await wrapper.get('[data-testid="supply-chain-customer-refresh"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="supply-chain-customer-empty"]').text()).toContain('暂无可展示的供应链需求/资源')
    expect(wrapper.find('[data-testid="supply-chain-customer-restricted"]').exists()).toBe(false)
    supplyChainApi.getSupplyChainCustomer360.mockResolvedValueOnce({
      status: 'processing', task_status: 'running',
      buyer: { total_items: 0, total_customers: 0, items: [] },
      seller: { total_items: 0, total_customers: 0, items: [] }
    })
    await wrapper.get('[data-testid="supply-chain-customer-refresh"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="supply-chain-customer-processing"]').text()).toContain('条目待识别')
    supplyChainApi.getSupplyChainCustomer360.mockResolvedValueOnce({
      status: 'failed', task_status: 'failed',
      buyer: { total_items: 0, total_customers: 0, items: [] },
      seller: { total_items: 0, total_customers: 0, items: [] }
    })
    await wrapper.get('[data-testid="supply-chain-customer-refresh"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="supply-chain-customer-failed"]').text()).toContain('供应链查询失败')
  })

  it('沟通与聊天面板按客户加载原消息关联条目与匹配', async () => {
    await mountWithRouter(SupplyChainChatPanel, { customerId: 'cust-jia', sessionId: 'sess-1' })
    expect(supplyChainApi.getSupplyChainChat).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="supply-chain-chat-load"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.getSupplyChainChat).toHaveBeenCalledWith({ customer_id: 'cust-jia' })
    const text = wrapper.get('[data-testid="supply-chain-chat-panel"]').text()
    expect(text).toContain('需要上海美业投流')
    expect(text).toContain('抖音投流需求')
    expect(text).toContain('投流服务报价')
    expect(text).toContain('关联条目 1 条')
  })

  it('沟通面板匹配对方可点击跳转客户 360 并打开历史对话', async () => {
    await mountWithRouter(SupplyChainChatPanel, { customerId: 'cust-jia' })
    await wrapper.get('[data-testid="supply-chain-chat-load"]').trigger('click')
    await settle(wrapper)
    await wrapper.get('[data-testid="supply-chain-chat-match-counterpart"]').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/customer360/list')
    expect(router.currentRoute.value.query).toEqual({ id: 'cust-yi', tab: 'supplyChain' })
    await wrapper.get('[data-testid="supply-chain-chat-source-history"]').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.query).toEqual({
      id: 'cust-jia', tab: 'communications', account_id: 'acc-a', session_id: 'sess-1', message_id: 'msg-1', author_id: 'author-a'
    })
  })

  it('搜索入口面板提交供应链角色与关键词筛选并按客户聚合展示', async () => {
    await mountWithRouter(SupplyChainSearchPanel)
    expect(supplyChainApi.searchSupplyChain).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="supply-chain-search-keyword"]').setValue('投流')
    await wrapper.get('[data-testid="supply-chain-search-price-min"]').setValue('6000')
    await wrapper.get('[data-testid="supply-chain-search-price-max"]').setValue('8000')
    await wrapper.get('[data-testid="supply-chain-search-currency"]').setValue('CNY')
    await wrapper.get('[data-testid="supply-chain-search-unit"]').setValue('项目')
    await wrapper.get('[data-testid="supply-chain-search-role"]').findComponent({ name: 'ElSelect' }).vm.$emit('update:modelValue', 'buyer')
    await wrapper.get('[data-testid="supply-chain-search-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.searchSupplyChain).toHaveBeenCalledWith(expect.objectContaining({
      search_mode: 'keyword_structured',
      keyword: '投流',
      price_min: '6000',
      price_max: '8000',
      currency: 'CNY',
      unit: '项目',
      role: 'buyer',
      status: 'active',
      include_historical: false
    }))
    expect(wrapper.get('[data-testid="supply-chain-search-summary"]').text()).toContain('买方客户 1')
    expect(wrapper.get('[data-testid="supply-chain-search-group"]').text()).toContain('抖音投流需求')
    expect(wrapper.get('[data-testid="supply-chain-search-group"]').text()).toContain('需要上海美业投流')
  })

  it('搜索入口传递地点和有效期并展示覆盖范围与买卖独立分页', async () => {
    supplyChainApi.searchSupplyChain.mockResolvedValueOnce(projection({ buyer: [buyerItem], seller: [sellerItem] }, {
      buyer: { role: 'buyer', page: 1, page_size: 20, total_items: 21, total_customers: 2, has_more: true, items: [buyerItem] },
      seller: { role: 'seller', page: 1, page_size: 20, total_items: 1, total_customers: 1, has_more: false, items: [sellerItem] },
      coverage: 'keyword_structured_only',
      truncated: false
    }))
    await mountWithRouter(SupplyChainSearchPanel)
    await wrapper.get('[data-testid="supply-chain-search-location"]').setValue('上海')
    await wrapper.get('[data-testid="supply-chain-search-price-min"]').setValue('6000')
    await wrapper.get('[data-testid="supply-chain-search-price-max"]').setValue('8000')
    await wrapper.get('[data-testid="supply-chain-search-currency"]').setValue('CNY')
    await wrapper.get('[data-testid="supply-chain-search-unit"]').setValue('项目')
    await wrapper.get('[data-testid="supply-chain-search-valid-from"]').setValue('2026-01-01')
    await wrapper.get('[data-testid="supply-chain-search-valid-until"]').setValue('2026-12-31')
    await wrapper.get('[data-testid="supply-chain-search-submit"]').trigger('click')
    await settle(wrapper)

    expect(supplyChainApi.searchSupplyChain).toHaveBeenLastCalledWith(expect.objectContaining({
      search_mode: 'keyword_structured',
      location: '上海',
      price_min: '6000',
      price_max: '8000',
      currency: 'CNY',
      unit: '项目',
      valid_from: '2026-01-01',
      valid_until: '2026-12-31',
      buyer_page: 1,
      seller_page: 1
    }))
    expect(wrapper.get('[data-testid="supply-chain-search-coverage"]').text()).toContain(i18n.global.t('supplyChain.workspace.search.coverage.keyword_structured_only'))
    expect(wrapper.get('[data-testid="supply-chain-search-buyer-page"]').text()).toContain('1')
    expect(wrapper.get('[data-testid="supply-chain-search-seller-page"]').text()).toContain('1')
    expect(wrapper.get('[data-testid="supply-chain-search-buyer-next"]').attributes('disabled')).toBeUndefined()

    supplyChainApi.searchSupplyChain.mockResolvedValueOnce(projection({ buyer: [buyerItem], seller: [sellerItem] }, {
      buyer: { role: 'buyer', page: 2, page_size: 20, total_items: 21, total_customers: 2, has_more: false, items: [buyerItem] },
      seller: { role: 'seller', page: 1, page_size: 20, total_items: 1, total_customers: 1, has_more: false, items: [sellerItem] },
      coverage: 'keyword_structured_only',
      truncated: false
    }))
    await wrapper.get('[data-testid="supply-chain-search-buyer-next"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.searchSupplyChain).toHaveBeenLastCalledWith(expect.objectContaining({ buyer_page: 2, seller_page: 1 }))
  })

  it('搜索入口失败时显示后端错误，不残留旧结果', async () => {
    supplyChainApi.searchSupplyChain.mockRejectedValueOnce({ status: 403 })
    await mountWithRouter(SupplyChainSearchPanel)
    await wrapper.get('[data-testid="supply-chain-search-submit"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="supply-chain-search-error"]').text()).toBe(i18n.global.t('supplyChain.workspace.errors.permissionDenied'))
    expect(wrapper.find('[data-testid="supply-chain-search-group"]').exists()).toBe(false)
  })
})

describe('供应链路由语义', () => {
  it('支持后端出站通知详情路径并传递通知与接收人参数，旧路径重定向到规范通知路径', async () => {
    const routes = (await import('@/router/modules/supplyChain.js')).default
    const canonical = routes.find(route => route.path === '/supply-chain/notifications/:notificationId/recipients/:recipientId')
    expect(canonical).toBeDefined()
    expect(canonical.name).toBe('SupplyChainNotificationDetail')
    expect(canonical.props({ params: { notificationId: 'notif-1', recipientId: '42' }, query: {} })).toEqual({
      initialMode: 'lead',
      notificationId: 'notif-1',
      recipientId: '42',
      customerId: ''
    })
    const legacyRecipient = routes.find(route => route.name === 'SupplyChainLeadRecipientDetail')
    expect(legacyRecipient.component).toBeUndefined()
    expect(legacyRecipient.redirect({ params: { notificationId: 'notif-old', recipientId: '42' }, query: { customer_id: 'cust-jia' } })).toEqual({
      path: '/supply-chain/notifications/notif-old/recipients/42',
      query: { customer_id: 'cust-jia' }
    })
    const legacy = routes.find(route => route.name === 'SupplyChainLeadDetail')
    expect(legacy.path).toBe('/supplyChain/leads/:notificationId')
    expect(legacy.component).toBeUndefined()
    expect(legacy.redirect({ params: { notificationId: 'notif-old' }, query: { recipient_id: '42', customer_id: 'cust-jia' } })).toEqual({
      path: '/supply-chain/notifications/notif-old/recipients/42',
      query: { recipient_id: '42', customer_id: 'cust-jia' }
    })
    expect(legacy.redirect({ params: { notificationId: 'notif-old' }, query: { customer_id: 'cust-jia' } })).toEqual({
      path: '/supplyChain/workspace',
      query: { customer_id: 'cust-jia', mode: 'lead', notification_id: 'notif-old' }
    })
    const workspace = routes.find(route => route.name === 'SupplyChainWorkspace')
    expect(workspace.meta.requiresAdmin).not.toBe(true)
    expect(legacy.meta.requiresAdmin).not.toBe(true)
    expect(legacyRecipient.meta.requiresAdmin).not.toBe(true)
    expect(canonical.meta.requiresAdmin).not.toBe(true)
    const config = routes.find(route => route.name === 'SupplyChainConfig')
    expect(config.meta.requiresAdmin).toBe(true)
  })
})

describe('供应链面板打开工作台的页面上下文', () => {
  it('客户 360 面板在行内工作台模式只发出打开事件，不跳转路由', async () => {
    const opened = vi.fn()
    router = makeRouter()
    await router.push('/customer360/list?id=cust-jia')
    await router.isReady()
    wrapper = mount(SupplyChainCustomerPanel, {
      props: { customerId: 'cust-jia', sourceAccountId: 'acc-a', inlineWorkspace: true },
      attrs: { onOpenWorkspace: opened },
      global: { plugins: [router, ElementPlus, i18n] }
    })
    await settle(wrapper)
    await wrapper.get('[data-testid="supply-chain-workspace-link"]').trigger('click')
    await settle(wrapper)
    expect(opened).toHaveBeenCalledWith({
      customerId: 'cust-jia',
      sourceAccountId: 'acc-a',
      mode: 'customer360'
    })
    expect(router.currentRoute.value.path).toBe('/customer360/list')
  })

  it('独立使用的面板仍可跳转工作台路由', async () => {
    await mountWithRouter(SupplyChainCustomerPanel, { customerId: 'cust-jia', sourceAccountId: 'acc-a' })
    await wrapper.get('[data-testid="supply-chain-workspace-link"]').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/supplyChain/workspace')
    expect(router.currentRoute.value.query).toEqual({ mode: 'customer360', customer_id: 'cust-jia', source_account_id: 'acc-a' })
  })

  it('沟通面板行内模式发出事件不跳转，独立使用保持原路由', async () => {
    const opened = vi.fn()
    router = makeRouter()
    await router.push('/customer360/list?id=cust-jia')
    await router.isReady()
    wrapper = mount(SupplyChainChatPanel, {
      props: { customerId: 'cust-jia', sessionId: 'sess-1', messageId: 'msg-1', inlineWorkspace: true },
      attrs: { onOpenWorkspace: opened },
      global: { plugins: [router, ElementPlus, i18n] }
    })
    await settle(wrapper)
    await wrapper.get('[data-testid="supply-chain-chat-workspace-link"]').trigger('click')
    await settle(wrapper)
    expect(opened).toHaveBeenCalledWith({
      customerId: 'cust-jia',
      sessionId: 'sess-1',
      messageId: 'msg-1',
      mode: 'chat'
    })
    expect(router.currentRoute.value.path).toBe('/customer360/list')
  })
})
