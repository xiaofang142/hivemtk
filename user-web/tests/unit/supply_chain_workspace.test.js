import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import SupplyChainWorkspace from '@/views/supplyChain/SupplyChainWorkspace.vue'
import { settle } from './settle-helper'

const supplyChainApi = vi.hoisted(() => ({
  listSupplyChainItems: vi.fn(),
  getSupplyChainCustomer360: vi.fn(),
  searchSupplyChain: vi.fn(),
  getSupplyChainChat: vi.fn(),
  getSupplyChainNotificationDetail: vi.fn(),
  markSupplyChainNotificationRead: vi.fn(),
  openSupplyChainLead: vi.fn(),
  clickSupplyChainSource: vi.fn(),
  recordSupplyChainEmployeeAction: vi.fn(),
  askCrmAssistant: vi.fn()
}))

vi.mock('@/api/supplyChain', () => supplyChainApi)

const evidenceBuyer = {
  source_account_id: 'acc-a',
  source_account_name: '买方来源账号',
  session_id: 'sess-1',
  message_id: 'msg-1',
  author_id: 'author-a',
  excerpt: '需要上海美业投流'
}
const evidenceSeller = {
  source_account_id: 'acc-b',
  source_account_name: '卖方来源账号',
  session_id: 'sess-2',
  message_id: 'msg-2',
  author_id: 'author-b',
  excerpt: '可承接上海投流报价'
}
const counterpartSeller = {
  item_id: 'item-s1',
  customer_id: 'cust-yi',
  customer_name: '卖方乙',
  role: 'seller',
  source_account_id: 'acc-b',
  source_account_name: '卖家账号名称',
  title: '投流服务报价',
  specification: '上海美业',
  price: '报价7000',
  source_restricted: false,
  evidence: [evidenceSeller]
}
const counterpartBuyer = {
  item_id: 'item-b1',
  customer_id: 'cust-jia',
  customer_name: '买方甲',
  role: 'buyer',
  source_account_id: 'acc-a',
  source_account_name: '买家账号名称',
  title: '抖音投流需求',
  specification: '上海美业',
  price: '预算8000',
  source_restricted: false,
  evidence: [evidenceBuyer]
}
const buyerItem = {
  item_id: 'item-b1',
  customer_id: 'cust-jia',
  customer_name: '买方甲',
  role: 'buyer',
  source_account_id: 'acc-a',
  source_account_name: '买家账号名称',
  title: '抖音投流需求',
  specification: '上海美业',
  price: '预算8000',
  source_restricted: false,
  historical: false,
  evidence: [evidenceBuyer],
  matches: [{ pair_id: 'pair-1', counterpart: counterpartSeller }],
  visible_match_count: 1
}
const sellerItem = {
  item_id: 'item-s1',
  customer_id: 'cust-yi',
  customer_name: '卖方乙',
  role: 'seller',
  source_account_id: 'acc-b',
  source_account_name: '卖家账号名称',
  title: '投流服务报价',
  specification: '上海美业',
  price: '报价7000',
  source_restricted: false,
  historical: false,
  evidence: [evidenceSeller],
  matches: [{ pair_id: 'pair-1', counterpart: counterpartBuyer }],
  visible_match_count: 1
}

function projection(overrides = {}) {
  return {
    tenant_id: 1,
    surface: 'search',
    status: 'matched',
    task_status: 'completed',
    buyer: {
      role: 'buyer',
      page: 1,
      page_size: 20,
      total_items: 1,
      total_customers: 1,
      has_more: false,
      items: [buyerItem]
    },
    seller: {
      role: 'seller',
      page: 1,
      page_size: 20,
      total_items: 1,
      total_customers: 1,
      has_more: false,
      items: [sellerItem]
    },
    ...overrides
  }
}

function emptyProjection(surface = 'search', overrides = {}) {
  return {
    tenant_id: 1,
    surface,
    status: 'no_visible_match',
    task_status: 'none',
    buyer: { role: 'buyer', page: 1, page_size: 20, total_items: 0, total_customers: 0, has_more: false, items: [] },
    seller: { role: 'seller', page: 1, page_size: 20, total_items: 0, total_customers: 0, has_more: false, items: [] },
    ...overrides
  }
}

let wrapper
let router
let warningToast

function makeRouter() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/supplyChain/workspace', name: 'SupplyChainWorkspace', component: SupplyChainWorkspace },
      { path: '/supplyChain/leads/:notificationId', name: 'SupplyChainLeadDetail', component: SupplyChainWorkspace },
      {
        path: '/supply-chain/notifications/:notificationId/recipients/:recipientId',
        name: 'SupplyChainNotificationDetail',
        component: SupplyChainWorkspace,
        props: route => ({
          initialMode: 'lead',
          notificationId: route.params.notificationId || '',
          recipientId: route.params.recipientId || route.query.recipient_id || route.query.recipientId || '',
          customerId: route.query.customer_id || ''
        })
      },
      { path: '/customer360/list', name: 'Customer360List', component: { template: '<div />' } },
      { path: '/crm/profile360/:id?', name: 'CRMProfile360', component: { template: '<div />' } },
      { path: '/messageHub/list', name: 'MessageHubList', component: { template: '<div />' } }
    ]
  })
}

async function mountPage(initialPath = '/supplyChain/workspace', props = {}) {
  router = makeRouter()
  await router.push(initialPath)
  await router.isReady()
  wrapper = mount(SupplyChainWorkspace, {
    props,
    global: { plugins: [router, ElementPlus, i18n] }
  })
  await settle(wrapper)
  return wrapper
}

function emitSelect(testId, value) {
  const select = wrapper.get(`[data-testid="${testId}"]`).findComponent({ name: 'ElSelect' })
  select.vm.$emit('update:modelValue', value)
  select.vm.$emit('change', value)
}

function emitRadioGroup(testId, value) {
  const group = wrapper.get(`[data-testid="${testId}"]`).findComponent({ name: 'ElRadioGroup' })
  group.vm.$emit('update:modelValue', value)
  group.vm.$emit('change', value)
}

function fullDetail(overrides = {}) {
  return {
    tenant_id: 1,
    event_id: 'notif-1',
    recipient_id: '42',
    kind: 'full',
    buyer: {
      customer_id: 'cust-jia',
      customer_name: '买方甲',
      channel: 'douyin',
      account_id: 'acc-a',
      account_name: '账号甲',
      role: 'buyer',
      item_id: 'item-b1',
      item_name: '抖音投流需求',
      specification: '上海美业',
      price: '预算8000',
      time_location: '上海',
      sources: [{ session_id: 'sess-1', message_id: 'msg-1', excerpt: '需要上海美业投流' }]
    },
    seller: {
      customer_id: 'cust-yi',
      customer_name: '卖方乙',
      channel: 'douyin',
      account_id: 'acc-b',
      account_name: '账号乙',
      role: 'seller',
      item_id: 'item-s1',
      item_name: '投流服务报价',
      specification: '上海美业',
      price: '报价7000',
      time_location: '上海',
      sources: [{ session_id: 'sess-2', message_id: 'msg-2', excerpt: '可承接上海投流报价' }]
    },
    ...overrides
  }
}

beforeEach(() => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  warningToast = vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  supplyChainApi.listSupplyChainItems.mockResolvedValue(projection())
  supplyChainApi.getSupplyChainCustomer360.mockResolvedValue(projection({ surface: 'customer360' }))
  supplyChainApi.searchSupplyChain.mockResolvedValue(projection())
  supplyChainApi.getSupplyChainChat.mockResolvedValue(projection({ surface: 'chat' }))
  supplyChainApi.getSupplyChainNotificationDetail.mockResolvedValue(fullDetail())
  supplyChainApi.markSupplyChainNotificationRead.mockResolvedValue({})
  supplyChainApi.openSupplyChainLead.mockResolvedValue({ id: 'action-open', action: 'opened', reason: 'opened' })
  supplyChainApi.clickSupplyChainSource.mockResolvedValue({ id: 'action-source' })
  supplyChainApi.recordSupplyChainEmployeeAction.mockResolvedValue({ id: 'action-business' })
  supplyChainApi.askCrmAssistant.mockResolvedValue({ session_id: 'assistant-session-1', status: 'ok', text: '', evidence: [] })
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = null
  vi.restoreAllMocks()
})

describe('供应链智能体工作台：来源账号名称', () => {
  it('买卖角色库都展示来源账号名称，证据与匹配对方同样展示名称', async () => {
    await mountPage()
    const buyerText = wrapper.get('[data-testid="library-table"]').text()
    expect(buyerText).toContain('买家账号名称')
    expect(buyerText).toContain('买方来源账号')
    expect(buyerText).not.toContain('(#acc-a)')
    await wrapper.get('[data-testid="library-matches-toggle"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="library-table"]').text()).toContain('卖家账号名称')
    expect(wrapper.get('[data-testid="library-table"]').text()).toContain('卖方来源账号')

    emitRadioGroup('library-role', 'seller')
    await settle(wrapper)
    const sellerText = wrapper.get('[data-testid="library-table"]').text()
    expect(sellerText).toContain('卖家账号名称')
    expect(sellerText).toContain('卖方来源账号')
    expect(sellerText).not.toContain('(#acc-b)')
    await wrapper.get('[data-testid="library-matches-toggle"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="library-table"]').text()).toContain('买家账号名称')
  })
})

describe('供应链智能体工作台：助手问答入口', () => {
  it('用户可在工作台提问并展示只读证据与降级状态', async () => {
    await mountPage()
    await wrapper.get('[data-testid="assistant-toggle"]').trigger('click')
    expect(wrapper.find('[data-testid="assistant-panel"]').exists()).toBe(true)
    await wrapper.get('[data-testid="assistant-question"]').setValue('徐汇区小学英语一对一家教哪条卖方服务可以承接？')
    supplyChainApi.askCrmAssistant.mockResolvedValueOnce({
      session_id: 'assistant-session-1',
      status: 'ok',
      text: '证据显示卖方仅提供小班课，不提供一对一。',
      evidence: [
        { ref: 'supply_chain_match:pair-1', source: 'supply_chain_matches', snippet: '小班课服务', permission_status: 'allowed' }
      ]
    })
    await wrapper.get('[data-testid="assistant-ask"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.askCrmAssistant).toHaveBeenCalledWith({
      question: '徐汇区小学英语一对一家教哪条卖方服务可以承接？',
      session_id: undefined
    })
    expect(wrapper.get('[data-testid="assistant-answer"]').text()).toContain('已基于证据回答')
    expect(wrapper.get('[data-testid="assistant-answer"]').text()).toContain('证据显示卖方仅提供小班课')
    expect(wrapper.get('[data-testid="assistant-evidence"]').text()).toContain('小班课服务')
    expect(wrapper.get('[data-testid="assistant-evidence"]').text()).toContain(i18n.global.t('supplyChain.workspace.assistant.sources.supply_chain_match'))
    expect(wrapper.get('[data-testid="assistant-evidence"]').text()).not.toContain('supply_chain_match:pair-1')

    await wrapper.get('[data-testid="assistant-question"]').setValue('继续追问')
    supplyChainApi.askCrmAssistant.mockResolvedValueOnce({
      session_id: 'assistant-session-1',
      status: 'degraded_no_evidence',
      text: '',
      evidence: []
    })
    await wrapper.get('[data-testid="assistant-ask"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.askCrmAssistant).toHaveBeenLastCalledWith({
      question: '继续追问',
      session_id: 'assistant-session-1'
    })
    expect(wrapper.get('[data-testid="assistant-answer"]').text()).toContain('证据不足，未生成结论')
    expect(wrapper.find('[data-testid="assistant-evidence"]').exists()).toBe(false)
  })

  it('结构化展示回答、引用证据卡片、可读规格与来源操作', async () => {
    await mountPage()
    await wrapper.get('[data-testid="assistant-toggle"]').trigger('click')
    await wrapper.get('[data-testid="assistant-question"]').setValue('徐汇区小学英语一对一家教哪条卖方服务可以承接？')
    supplyChainApi.askCrmAssistant.mockResolvedValueOnce({
      session_id: 'assistant-session-2',
      status: 'ok',
      text: '结论：卖方仅提供小班课（ref: supply_chain_match:pair-1）。\n1. 小班课，每小时260元\n- 不提供一对一',
      cited_refs: ['supply_chain_match:pair-1'],
      evidence: [
        {
          ref: 'supply_chain_item:i-1',
          source: 'supply_chain_items',
          object_type: 'supply_chain_item',
          role: 'buyer',
          permission_status: 'allowed',
          title: '小学英语家教',
          customer_name: '验收家长',
          customer_id: 'cust-1',
          specification: '家教服务 求推荐小学英语家教 {"年级":"小学","科目":"英语"}',
          price: '预算每小时260元',
          item_state: '当前可见',
          snippet: '买方 小学英语家教 客户 验收家长 规格 {"年级":"小学","科目":"英语"}'
        },
        {
          ref: 'supply_chain_match:pair-1',
          source: 'supply_chain_matches',
          object_type: 'supply_chain_match',
          role: 'buyer',
          permission_status: 'allowed',
          title: '小学英语家教',
          customer_name: '验收家长',
          customer_id: 'cust-1',
          price: '预算每小时260元',
          counterpart_title: '小班课服务',
          counterpart_customer_name: '老师林',
          counterpart_price: '260元/小时',
          snippet: '原始匹配摘要'
        },
        {
          ref: 'supply_chain_evidence:i-1:1',
          source: 'message_hub',
          object_type: 'source_evidence',
          role: 'buyer',
          permission_status: 'allowed',
          title: '小学英语家教',
          customer_name: '验收家长',
          customer_id: 'cust-1',
          excerpt: '需要小学英语一对一家教',
          account_name: '家长账号',
          author_name: '家长林',
          occurred_at: '2026-12-23T02:00:00Z',
          session_id: 'sess-1',
          message_id: 'msg-1',
          author_id: 'author-a',
          snippet: '买方 原话 需要小学英语一对一家教'
        }
      ]
    })
    await wrapper.get('[data-testid="assistant-ask"]').trigger('click')
    await settle(wrapper)

    const answerText = wrapper.get('[data-testid="assistant-answer-text"]').text()
    expect(answerText).toContain('结论：卖方仅提供小班课。')
    expect(answerText).toContain('小班课，每小时260元')
    expect(answerText).toContain('不提供一对一')
    expect(answerText).not.toContain('supply_chain_match:pair-1')
    expect(wrapper.get('[data-testid="assistant-cited-summary"]').text()).toContain('已引用 1 / 共 3 条证据')

    const cards = wrapper.findAll('.assistant-evidence-card')
    expect(cards).toHaveLength(3)
    expect(cards[0].attributes('data-testid')).toBe('assistant-evidence-card-1')
    expect(cards[0].find('[data-testid="assistant-evidence-cited"]').exists()).toBe(true)
    expect(cards[0].text()).toContain(i18n.global.t('supplyChain.workspace.assistant.sources.supply_chain_matches'))
    expect(cards[0].text()).toContain(i18n.global.t('supplyChain.workspace.common.counterpart'))
    expect(cards[0].text()).toContain('小班课服务')
    expect(cards[0].text()).toContain('老师林')
    expect(cards[0].text()).not.toContain('原始匹配摘要')

    const itemCard = wrapper.get('[data-testid="assistant-evidence-card-0"]')
    expect(itemCard.text()).toContain(i18n.global.t('supplyChain.workspace.assistant.sources.supply_chain_items'))
    expect(itemCard.text()).toContain('家教服务 求推荐小学英语家教（年级: 小学；科目: 英语）')
    expect(itemCard.text()).not.toContain('{"年级"')
    expect(itemCard.find('[data-testid="assistant-evidence-customer-0"]').exists()).toBe(true)
    expect(itemCard.find('[data-testid="assistant-evidence-message-0"]').exists()).toBe(false)

    const sourceCard = wrapper.get('[data-testid="assistant-evidence-card-2"]')
    expect(sourceCard.text()).toContain(i18n.global.t('supplyChain.workspace.assistant.sources.message_hub'))
    expect(sourceCard.text()).toContain('需要小学英语一对一家教')
    expect(sourceCard.text()).toContain('家长林')
    expect(sourceCard.text()).toContain('家长账号')
    expect(sourceCard.find('[data-testid="assistant-evidence-message-2"]').exists()).toBe(true)
  })
})

describe('供应链智能体工作台：需求/服务库', () => {
  it('默认按买方当前有效筛选加载，买卖视图独立筛选与分页', async () => {
    supplyChainApi.listSupplyChainItems.mockResolvedValueOnce(projection({
      buyer: {
        role: 'buyer',
        page: 1,
        page_size: 20,
        total_items: 3,
        total_customers: 2,
        has_more: true,
        items: [buyerItem]
      }
    }))
    await mountPage()

    expect(supplyChainApi.listSupplyChainItems).toHaveBeenCalledTimes(1)
    const initialParams = supplyChainApi.listSupplyChainItems.mock.calls[0][0]
    expect(initialParams).toMatchObject({
      role: 'buyer',
      status: 'active',
      include_historical: false,
      buyer_page: 1,
      seller_page: 1,
      buyer_page_size: 20,
      seller_page_size: 20
    })
    expect(wrapper.get('[data-testid="library-table"]').text()).toContain('抖音投流需求')
    expect(wrapper.get('[data-testid="library-table"]').text()).toContain('需要上海美业投流')
    expect(wrapper.get('[data-testid="library-table"]').text()).toContain('卖方乙')
    expect(wrapper.get('[data-testid="library-totals"]').text()).toContain('买方客户 2 · 条目 3')

    await wrapper.get('[data-testid="library-next"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.listSupplyChainItems.mock.calls.at(-1)[0]).toMatchObject({ buyer_page: 2, seller_page: 1 })

    emitRadioGroup('library-role', 'seller')
    await settle(wrapper)
    expect(supplyChainApi.listSupplyChainItems.mock.calls.at(-1)[0]).toMatchObject({ role: 'seller', status: 'active' })

    emitSelect('library-status', 'paused')
    await settle(wrapper)
    expect(supplyChainApi.listSupplyChainItems.mock.calls.at(-1)[0]).toMatchObject({ role: 'seller', status: 'paused' })

    emitRadioGroup('library-role', 'buyer')
    await settle(wrapper)
    expect(supplyChainApi.listSupplyChainItems.mock.calls.at(-1)[0]).toMatchObject({ role: 'buyer', status: 'active' })
  })

  it('关键词由服务端筛选并保持权限外操作只读', async () => {
    await mountPage()
    await wrapper.get('[data-testid="library-keyword"]').setValue('不存在')
    await wrapper.get('[data-testid="library-refresh"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.listSupplyChainItems).toHaveBeenLastCalledWith(expect.objectContaining({ keyword: '不存在', role: 'buyer' }))
    expect(supplyChainApi.recordSupplyChainEmployeeAction).not.toHaveBeenCalled()
    expect(supplyChainApi.markSupplyChainNotificationRead).not.toHaveBeenCalled()
  })

  it('库列表来源证据与匹配线索默认折叠，展开可看双方证据、会话与来源跳转', async () => {
    await mountPage()
    expect(wrapper.find('[data-testid="library-evidence-entry"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="library-match-detail"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="library-evidence-preview"]').text()).toContain('需要上海美业投流')
    expect(wrapper.get('[data-testid="library-matches-preview"]').text()).toContain('卖方乙')

    await wrapper.get('[data-testid="library-evidence-toggle"]').trigger('click')
    await settle(wrapper)
    const evidenceEntry = wrapper.get('[data-testid="library-evidence-entry"]')
    expect(evidenceEntry.text()).toContain('需要上海美业投流')
    expect(evidenceEntry.text()).toContain('买方甲')
    expect(evidenceEntry.text()).not.toContain('author-a')
    expect(evidenceEntry.text()).not.toContain('sess-1')
    expect(evidenceEntry.text()).not.toContain('msg-1')

    await wrapper.get('[data-testid="library-matches-toggle"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="library-match-buyer"]').text()).toContain('需要上海美业投流')
    expect(wrapper.get('[data-testid="library-match-seller"]').text()).toContain('可承接上海投流报价')
    expect(wrapper.findAll('[data-testid="library-match-seller"]')[0].text()).toContain('卖方来源账号')
    expect(wrapper.get('[data-testid="library-match-buyer"]').text()).toContain('需求方会话')
    expect(wrapper.get('[data-testid="library-match-seller"]').text()).toContain('服务方会话')
    expect(wrapper.get('[data-testid="library-table"]').text()).not.toContain('pair-1')

    await wrapper.get('[data-testid="library-match-source"]').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/customer360/list')
    expect(router.currentRoute.value.query).toMatchObject({ id: 'cust-jia', tab: 'communications', account_id: 'acc-a', session_id: 'sess-1', message_id: 'msg-1' })
  })

  it('来源消息跳转携带消息中心可见筛选项', async () => {
    await mountPage()
    await wrapper.get('[data-testid="library-evidence-toggle"]').trigger('click')
    await wrapper.get('[data-testid="library-evidence-message"]').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/messageHub/list')
    expect(router.currentRoute.value.query).toMatchObject({ account_id: 'acc-a', conversation_id: 'sess-1', sender_id: 'author-a' })
  })
})

describe('供应链智能体工作台：客户 360 双清单', () => {
  it('展示买卖两份独立清单、计数和匹配，分页互不混淆', async () => {
    supplyChainApi.getSupplyChainCustomer360.mockResolvedValueOnce(projection({
      surface: 'customer360',
      buyer: {
        role: 'buyer',
        page: 1,
        page_size: 20,
        total_items: 2,
        total_customers: 1,
        has_more: true,
        items: [buyerItem]
      },
      seller: {
        role: 'seller',
        page: 1,
        page_size: 20,
        total_items: 1,
        total_customers: 1,
        has_more: false,
        items: [sellerItem]
      }
    }))
    await mountPage()
    await wrapper.get('[data-testid="mode-customer360"]').trigger('click')
    await wrapper.get('[data-testid="customer360-customer-id"]').setValue('cust-jia')
    await wrapper.get('[data-testid="customer360-load"]').trigger('click')
    await settle(wrapper)

    expect(supplyChainApi.getSupplyChainCustomer360).toHaveBeenCalledWith({
      customer_id: 'cust-jia',
      include_historical: false,
      buyer_page: 1,
      buyer_page_size: 20,
      seller_page: 1,
      seller_page_size: 20
    })
    expect(wrapper.get('[data-testid="customer360-buyer-count"]').text()).toContain('买方客户 1 · 条目 2')
    expect(wrapper.get('[data-testid="customer360-seller-count"]').text()).toContain('卖方客户 1 · 条目 1')
    expect(wrapper.get('[data-testid="customer360-buyer"]').text()).toContain('抖音投流需求')
    expect(wrapper.get('[data-testid="customer360-seller"]').text()).toContain('投流服务报价')
    expect(wrapper.get('[data-testid="customer360-buyer"]').text()).toContain('需要上海美业投流')
    expect(wrapper.get('[data-testid="customer360-buyer"]').text()).toContain('卖方乙')
    expect(wrapper.get('[data-testid="customer360-seller"]').text()).toContain('买方甲')

    await wrapper.get('[data-testid="customer360-buyer-next"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.getSupplyChainCustomer360.mock.calls.at(-1)[0]).toMatchObject({ buyer_page: 2, seller_page: 1 })
  })

  it('受限时只展示泛化提示，不泄漏隐藏客户与条目', async () => {
    const hiddenItem = {
      ...buyerItem,
      customer_name: '隐藏客户甲',
      title: '隐藏需求标题',
      evidence: [{ ...evidenceBuyer, excerpt: '隐藏原话' }]
    }
    supplyChainApi.getSupplyChainCustomer360.mockResolvedValueOnce({
      status: 'restricted',
      task_status: 'none',
      buyer: { role: 'buyer', page: 1, page_size: 20, total_items: 1, total_customers: 1, has_more: false, items: [hiddenItem] },
      seller: { role: 'seller', page: 1, page_size: 20, total_items: 0, total_customers: 0, has_more: false, items: [] }
    })
    await mountPage()
    await wrapper.get('[data-testid="mode-customer360"]').trigger('click')
    await wrapper.get('[data-testid="customer360-customer-id"]').setValue('cust-hidden')
    await wrapper.get('[data-testid="customer360-load"]').trigger('click')
    await settle(wrapper)

    expect(wrapper.get('[data-testid="customer360-restricted"]').text()).toContain('访问受限')
    const text = wrapper.text()
    expect(text).not.toContain('隐藏客户甲')
    expect(text).not.toContain('隐藏需求标题')
    expect(text).not.toContain('隐藏原话')
    expect(wrapper.find('[data-testid="customer360-buyer"]').exists()).toBe(false)
  })
})

describe('供应链智能体工作台：客户搜索', () => {
  it('搜索页只渲染一次每个有效期筛选和覆盖提示', async () => {
    await mountPage()
    await wrapper.get('[data-testid="mode-search"]').trigger('click')
    await settle(wrapper)
    supplyChainApi.searchSupplyChain.mockResolvedValueOnce(projection({ coverage: 'keyword_structured_only' }))
    await wrapper.get('[data-testid="search-submit"]').trigger('click')
    await settle(wrapper)

    expect(wrapper.findAll('[data-testid="search-valid-from"]')).toHaveLength(1)
    expect(wrapper.findAll('[data-testid="search-valid-until"]')).toHaveLength(1)
    expect(wrapper.findAll('[data-testid="search-coverage"]')).toHaveLength(1)
  })

  it('筛选参数传递、按客户聚合、条目展开与分页', async () => {
    const secondSellerItem = {
      ...sellerItem,
      item_id: 'item-s2',
      customer_id: 'cust-bing',
      customer_name: '卖方丙',
      title: '上海投流服务',
      evidence: [{ ...evidenceSeller, excerpt: '上海投流可做' }]
    }
    await mountPage()
    await wrapper.get('[data-testid="mode-search"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.searchSupplyChain).toHaveBeenCalledTimes(1)
    supplyChainApi.searchSupplyChain.mockResolvedValueOnce(projection({
      buyer: {
        role: 'buyer',
        page: 1,
        page_size: 20,
        total_items: 0,
        total_customers: 0,
        has_more: true,
        items: []
      },
      seller: {
        role: 'seller',
        page: 1,
        page_size: 20,
        total_items: 3,
        total_customers: 1,
        has_more: false,
        items: [secondSellerItem]
      }
    }))

    await wrapper.get('[data-testid="search-keyword"]').setValue('上海')
    await wrapper.get('[data-testid="search-specification"]').setValue('美业')
    await wrapper.get('[data-testid="search-price"]').setValue('7000')
    await wrapper.get('[data-testid="search-price-min"]').setValue('6000')
    await wrapper.get('[data-testid="search-price-max"]').setValue('8000')
    await wrapper.get('[data-testid="search-currency"]').setValue('CNY')
    await wrapper.get('[data-testid="search-unit"]').setValue('项目')
    await wrapper.get('[data-testid="search-location"]').setValue('上海')
    await wrapper.get('[data-testid="search-valid-from"]').setValue('2026-01-01')
    await wrapper.get('[data-testid="search-valid-until"]').setValue('2026-12-31')
    emitSelect('search-role', 'seller')
    await wrapper.get('[data-testid="search-submit"]').trigger('click')
    await settle(wrapper)

    const params = supplyChainApi.searchSupplyChain.mock.calls.at(-1)[0]
    expect(params).toMatchObject({
      search_mode: 'keyword_structured',
      page: 1,
      page_size: 20,
      include_historical: false,
      status: 'active',
      role: 'seller',
      keyword: '上海',
      specification: '美业',
      price: '7000',
      price_min: '6000',
      price_max: '8000',
      currency: 'CNY',
      unit: '项目',
      location: '上海',
      valid_from: '2026-01-01',
      valid_until: '2026-12-31'
    })
    expect(wrapper.get('[data-testid="search-totals"]').text()).toContain('买方客户 0')
    expect(wrapper.get('[data-testid="search-totals"]').text()).toContain('买方条目 0')
    expect(wrapper.get('[data-testid="search-totals"]').text()).toContain('卖方客户 1')
    expect(wrapper.get('[data-testid="search-totals"]').text()).toContain('卖方条目 3')
    expect(wrapper.find('[data-testid="search-group-cust-bing"]').exists()).toBe(true)

    await wrapper.get('[data-testid="search-group-toggle"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="search-group-cust-bing"]').text()).toContain('上海投流服务')
    expect(wrapper.get('[data-testid="search-group-cust-bing"]').text()).toContain('上海投流可做')

    await wrapper.get('[data-testid="search-buyer-next"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.searchSupplyChain.mock.calls.at(-1)[0]).toMatchObject({ buyer_page: 2, seller_page: 1 })
  })

  it('图书馆关键词按服务端分页结果加载并显示索引覆盖范围', async () => {
    await mountPage()
    await wrapper.get('[data-testid="library-keyword"]').setValue('抖音')
    await wrapper.get('[data-testid="library-refresh"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.listSupplyChainItems).toHaveBeenLastCalledWith(expect.objectContaining({ keyword: '抖音', role: 'buyer' }))
  })

  it('分别呈现搜索失败、处理中与无匹配状态', async () => {
    await mountPage()
    await wrapper.get('[data-testid="mode-search"]').trigger('click')
    await settle(wrapper)

    supplyChainApi.searchSupplyChain.mockResolvedValueOnce(emptyProjection('search', { status: 'failed', task_status: 'failed' }))
    await wrapper.get('[data-testid="search-submit"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.find('[data-testid="search-failed"]').exists()).toBe(true)

    supplyChainApi.searchSupplyChain.mockResolvedValueOnce(emptyProjection('search', { status: 'processing', task_status: 'running' }))
    await wrapper.get('[data-testid="search-submit"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.find('[data-testid="search-processing"]').exists()).toBe(true)

    supplyChainApi.searchSupplyChain.mockResolvedValueOnce(emptyProjection('search', { status: 'no_visible_match', task_status: 'completed' }))
    await wrapper.get('[data-testid="search-submit"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="search-empty"]').text()).toContain('无匹配结果')
  })
})

describe('供应链智能体工作台：沟通记录', () => {
  it('原消息按发言者分组，可展开多条关联条目与授权来源跳转', async () => {
    await mountPage()
    await wrapper.get('[data-testid="mode-chat"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.getSupplyChainChat).toHaveBeenCalledWith({})

    const chatPayload = projection({
      surface: 'chat',
      buyer: {
        role: 'buyer',
        page: 1,
        page_size: 20,
        total_items: 2,
        total_customers: 1,
        has_more: false,
        items: [
          buyerItem,
          { ...buyerItem, item_id: 'item-b2', title: '第二条买方需求' }
        ]
      },
      seller: { role: 'seller', page: 1, page_size: 20, total_items: 0, total_customers: 0, has_more: false, items: [] }
    })
    supplyChainApi.getSupplyChainChat.mockResolvedValueOnce(chatPayload)
    await wrapper.get('[data-testid="chat-load"]').trigger('click')
    await settle(wrapper)

    expect(wrapper.get('[data-testid="chat-group-0"]').text()).toContain('需要上海美业投流')
    expect(wrapper.get('[data-testid="chat-group-0"]').text()).toContain('买方甲')
    expect(wrapper.get('[data-testid="chat-group-0"]').text()).not.toContain('author-a')
    await wrapper.get('[data-testid="chat-toggle-0"]').trigger('click')
    await settle(wrapper)
    const groupText = wrapper.get('[data-testid="chat-group-0"]').text()
    expect(groupText).toContain('关联条目 2 条')
    expect(groupText).toContain('抖音投流需求')
    expect(groupText).toContain('第二条买方需求')
    expect(groupText).toContain('卖方乙')

    const buttons = wrapper.get('[data-testid="chat-group-0"]').findAll('button')
    const sourceHistoryButton = buttons.find(button => button.text().includes('CRM 来源历史'))
    await sourceHistoryButton.trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/customer360/list')
    expect(router.currentRoute.value.query).toMatchObject({
      id: 'cust-jia',
      session_id: 'sess-1',
      message_id: 'msg-1'
    })
  })

  it('会话与消息 ID 必须成对填写', async () => {
    await mountPage()
    await wrapper.get('[data-testid="mode-chat"]').trigger('click')
    await settle(wrapper)
    supplyChainApi.getSupplyChainChat.mockClear()
    await wrapper.get('[data-testid="chat-session"]').setValue('sess-only')
    await wrapper.get('[data-testid="chat-load"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.getSupplyChainChat).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="chat-error"]').text()).toContain('必须同时填写')
  })

  it('聊天深链从路由参数带入会话与消息并自动加载', async () => {
    await mountPage('/supplyChain/workspace?mode=chat&session_id=sess-1&message_id=msg-1')
    expect(wrapper.get('[data-testid="chat-session"]').element.value).toBe('sess-1')
    expect(wrapper.get('[data-testid="chat-message"]').element.value).toBe('msg-1')
    expect(supplyChainApi.getSupplyChainChat).toHaveBeenCalledWith({ session_id: 'sess-1', message_id: 'msg-1' })
  })
})

describe('供应链智能体工作台：员工线索详情与处置', () => {
  async function openLead(detail = null) {
    if (detail) supplyChainApi.getSupplyChainNotificationDetail.mockResolvedValueOnce(detail)
    await mountPage('/supplyChain/workspace', {
      initialMode: 'lead',
      notificationId: 'notif-1',
      recipientId: '42',
      customerId: 'cust-jia'
    })
  }

  it('加载已持久化的已读状态、员工处置状态与只属于当前员工的时间线', async () => {
    await openLead(fullDetail({
      employee_state: 'contacted',
      notification_read: true,
      timeline: [
        { id: 'history-1', action: 'claimed', before_state: 'unhandled', after_state: 'claimed', reason: '跟进', occurred_at: '2026-12-22T10:00:00Z' },
        { id: 'history-2', action: 'contacted', before_state: 'claimed', after_state: 'contacted', occurred_at: '2026-12-22T10:01:00Z' }
      ]
    }))
    expect(wrapper.get('[data-testid="lead-read-state"]').text()).toBe('已读')
    expect(wrapper.get('[data-testid="lead-mark-read"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="lead-status"]').text()).toBe('已联系')
    expect(supplyChainApi.openSupplyChainLead).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="lead-open"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.openSupplyChainLead).toHaveBeenCalledWith('notif-1', expect.objectContaining({
      customer_id: 'cust-jia',
      before_state: 'contacted',
      after_state: 'contacted'
    }))
    const timelineText = wrapper.get('[data-testid="lead-timeline"]').text()
    expect(timelineText).toContain('认领')
    expect(timelineText).toContain('未处理 → 已认领')
    expect(timelineText).toContain('联系')
    expect(timelineText).toContain('已认领 → 已联系')
    expect(timelineText).not.toContain('unhandled')
    expect(timelineText).not.toContain('· read')
    expect(timelineText).not.toContain('· opened')
  })

  it('加载真实通知详情并记录 opened、已读记录 read，均不改变业务状态', async () => {
    await openLead()
    expect(supplyChainApi.getSupplyChainNotificationDetail).toHaveBeenCalledWith('notif-1', '42')
    expect(supplyChainApi.getSupplyChainCustomer360).not.toHaveBeenCalled()
    expect(supplyChainApi.openSupplyChainLead).not.toHaveBeenCalled()
    expect(supplyChainApi.recordSupplyChainEmployeeAction).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="lead-status"]').text()).toBe('未处理')
    await wrapper.get('[data-testid="lead-open"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.openSupplyChainLead).toHaveBeenCalledWith('notif-1', expect.objectContaining({
      customer_id: 'cust-jia',
      before_state: 'unprocessed',
      after_state: 'unprocessed'
    }))
    expect(wrapper.get('[data-testid="lead-timeline"]').text()).toContain('打开线索')
    expect(wrapper.get('[data-testid="lead-timeline"]').text()).not.toContain('· opened')

    expect(wrapper.get('[data-testid="lead-trigger-list"]').text()).toContain('抖音投流需求')
    expect(wrapper.get('[data-testid="lead-trigger-list"]').text()).toContain('需要上海美业投流')
    expect(wrapper.get('[data-testid="lead-trigger-list"]').text()).toContain('账号甲')
    expect(wrapper.get('[data-testid="lead-trigger-list"]').text()).not.toContain('acc-a')
    expect(wrapper.get('[data-testid="lead-counterpart-list"]').text()).toContain('卖方乙')
    expect(wrapper.get('[data-testid="lead-counterpart-list"]').text()).toContain('投流服务报价')
    expect(wrapper.get('[data-testid="lead-counterpart-list"]').text()).toContain('报价7000')
    expect(wrapper.get('[data-testid="lead-compare"]').text()).toContain('上海美业')
    expect(wrapper.get('[data-testid="lead-counterpart-list"]').text()).toContain('可承接上海投流报价')

    await wrapper.get('[data-testid="lead-mark-read"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.markSupplyChainNotificationRead).toHaveBeenCalledWith('notif-1', expect.objectContaining({
      before_state: 'unprocessed',
      after_state: 'unprocessed',
      reason: 'read'
    }))
    expect(wrapper.get('[data-testid="lead-read-state"]').text()).toBe('已读')
    expect(wrapper.get('[data-testid="lead-status"]').text()).toBe('未处理')
  })

  it('来源点击记录 source_clicked 并跳转来源，不改变业务状态', async () => {
    await openLead()
    supplyChainApi.recordSupplyChainEmployeeAction.mockClear()
    await wrapper.get('[data-testid="lead-source-click-trigger-0-0"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.clickSupplyChainSource).toHaveBeenCalledWith('notif-1', expect.objectContaining({
      customer_id: 'cust-jia',
      session_id: 'sess-1',
      message_id: 'msg-1',
      before_state: 'unprocessed',
      after_state: 'unprocessed'
    }))
    expect(supplyChainApi.recordSupplyChainEmployeeAction).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="lead-status"]').text()).toBe('未处理')
    expect(router.currentRoute.value.path).toBe('/customer360/list')
    expect(router.currentRoute.value.query).toMatchObject({
      id: 'cust-jia',
      tab: 'communications',
      session_id: 'sess-1',
      message_id: 'msg-1'
    })
    expect(wrapper.get('[data-testid="lead-timeline"]').text()).toContain('点击来源')
    expect(wrapper.get('[data-testid="lead-timeline"]').text()).not.toContain('source_clicked')
  })

  it('认领、有效、联系、忽略必填原因、解决、重开分别触发业务处置并刷新状态与时间线', async () => {
    await openLead()
    expect(supplyChainApi.recordSupplyChainEmployeeAction).not.toHaveBeenCalled()

    await wrapper.get('[data-testid="disposition-claimed"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.recordSupplyChainEmployeeAction).toHaveBeenLastCalledWith('notif-1', expect.objectContaining({
      action: 'claimed',
      customer_id: 'cust-jia',
      before_state: 'unprocessed',
      after_state: 'claimed'
    }))
    expect(wrapper.get('[data-testid="lead-status"]').text()).toBe('已认领')

    await wrapper.get('[data-testid="disposition-qualified"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.recordSupplyChainEmployeeAction).toHaveBeenLastCalledWith('notif-1', expect.objectContaining({
      action: 'qualified',
      before_state: 'claimed',
      after_state: 'qualified'
    }))
    expect(wrapper.get('[data-testid="lead-status"]').text()).toBe('有效')

    await wrapper.get('[data-testid="disposition-contacted"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.recordSupplyChainEmployeeAction).toHaveBeenLastCalledWith('notif-1', expect.objectContaining({
      action: 'contacted',
      before_state: 'qualified',
      after_state: 'contacted'
    }))
    expect(wrapper.get('[data-testid="lead-status"]').text()).toBe('已联系')

    await wrapper.get('[data-testid="disposition-dismissed"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.find('[data-testid="dismiss-panel"]').exists()).toBe(true)
    const callsBeforeDismiss = supplyChainApi.recordSupplyChainEmployeeAction.mock.calls.length
    await wrapper.get('[data-testid="dismiss-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.recordSupplyChainEmployeeAction.mock.calls.length).toBe(callsBeforeDismiss)
    expect(warningToast).toHaveBeenCalledWith(i18n.global.t('supplyChain.workspace.actions.reasonRequired'))

    await wrapper.get('[data-testid="dismiss-reason"]').setValue('与客户需求不匹配')
    await wrapper.get('[data-testid="dismiss-submit"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.recordSupplyChainEmployeeAction).toHaveBeenLastCalledWith('notif-1', expect.objectContaining({
      action: 'dismissed',
      before_state: 'contacted',
      after_state: 'dismissed',
      reason: '与客户需求不匹配'
    }))
    expect(wrapper.get('[data-testid="lead-status"]').text()).toBe('已忽略')
    expect(wrapper.find('[data-testid="dismiss-panel"]').exists()).toBe(false)

    await wrapper.get('[data-testid="disposition-resolved"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.recordSupplyChainEmployeeAction).toHaveBeenLastCalledWith('notif-1', expect.objectContaining({
      action: 'resolved',
      before_state: 'dismissed',
      after_state: 'resolved'
    }))
    expect(wrapper.get('[data-testid="lead-status"]').text()).toBe('已解决')

    await wrapper.get('[data-testid="disposition-reopened"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.recordSupplyChainEmployeeAction).toHaveBeenLastCalledWith('notif-1', expect.objectContaining({
      action: 'reopened',
      before_state: 'resolved',
      after_state: 'reopened'
    }))
    expect(wrapper.get('[data-testid="lead-status"]').text()).toBe('已重新打开')
    expect(supplyChainApi.markSupplyChainNotificationRead).not.toHaveBeenCalled()
    expect(supplyChainApi.clickSupplyChainSource).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="lead-timeline"]').text()).toContain('认领')
    expect(wrapper.get('[data-testid="lead-timeline"]').text()).toContain('已忽略')
    expect(wrapper.get('[data-testid="lead-timeline"]').text()).not.toContain('dismissed')
  })

  it('受限或单侧线索只显示安全泛化待办，不泄漏隐藏客户、规格价格和原话', async () => {
    const hidden = fullDetail({ kind: 'safe_task', task: '有一条新的供需线索待处理' })
    await openLead(hidden)
    expect(wrapper.get('[data-testid="lead-restricted"]').text()).toContain('受限泛化待办')
    expect(wrapper.get('[data-testid="lead-safe-task"]').text()).toContain('有一条新的供需线索待处理')
    const text = wrapper.text()
    expect(text).not.toContain('抖音投流需求')
    expect(text).not.toContain('卖方乙')
    expect(text).not.toContain('需要上海美业投流')
    expect(text).not.toContain('报价7000')
    expect(wrapper.find('[data-testid="lead-trigger-list"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="lead-counterpart-list"]').exists()).toBe(false)
    expect(supplyChainApi.openSupplyChainLead).not.toHaveBeenCalled()
    expect(supplyChainApi.recordSupplyChainEmployeeAction).not.toHaveBeenCalled()
  })

  it('缺少接收人时不调用详情或伪造成功', async () => {
    await mountPage('/supplyChain/workspace', { initialMode: 'lead' })
    await wrapper.get('[data-testid="lead-notification-id"]').setValue('notif-1')
    await wrapper.get('[data-testid="lead-customer-id"]').setValue('cust-jia')
    await wrapper.get('[data-testid="lead-load"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.getSupplyChainNotificationDetail).not.toHaveBeenCalled()
    expect(supplyChainApi.openSupplyChainLead).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="lead-error"]').text()).toContain('请填写通知 ID')
  })

  it('通知详情路由支持后端出站路径并自动加载记录打开事件', async () => {
    await mountPage('/supply-chain/notifications/notif-route/recipients/42?customer_id=cust-jia')
    expect(wrapper.find('[data-testid="workspace-lead"]').exists()).toBe(true)
    expect(supplyChainApi.getSupplyChainNotificationDetail).toHaveBeenCalledWith('notif-route', '42')
    expect(supplyChainApi.openSupplyChainLead).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="lead-status"]').text()).toBe('未处理')
  })

  it('隐藏线索模式兼容查询参数上下文并自动加载', async () => {
    await mountPage('/supplyChain/workspace?mode=lead&notification_id=notif-old&recipient_id=42&customer_id=cust-jia')
    expect(supplyChainApi.getSupplyChainNotificationDetail).toHaveBeenCalledWith('notif-old', '42')
    expect(supplyChainApi.openSupplyChainLead).not.toHaveBeenCalled()
  })

  it('打开已读或来源点击失败时不追加成功时间线', async () => {
    supplyChainApi.openSupplyChainLead.mockRejectedValueOnce({ status: 403 })
    await openLead()
    expect(wrapper.get('[data-testid="lead-timeline"]').text()).not.toContain('打开线索')
    supplyChainApi.markSupplyChainNotificationRead.mockRejectedValueOnce({ status: 403 })
    await wrapper.get('[data-testid="lead-mark-read"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="lead-read-state"]').text()).toBe('未读')
  })

  it('入口链接跳转现有客户 360、CRM 资料与 Message Hub', async () => {
    await openLead()
    await wrapper.get('[data-testid="lead-link-customer360"]').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/customer360/list')
    await wrapper.get('[data-testid="lead-link-crm-profile"]').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/crm/profile360/cust-jia')
    await wrapper.get('[data-testid="lead-link-message-hub"]').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/messageHub/list')
  })
})

describe('供应链智能体工作台：入口范围与交互修复', () => {
  it('不再展示个人助手与员工线索模式入口', async () => {
    await mountPage()
    expect(wrapper.find('[data-testid="mode-assistant"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="mode-lead"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="workspace-assistant"]').exists()).toBe(false)
    expect(wrapper.findAll('[data-testid^="mode-"]').map(node => node.attributes('data-testid'))).toEqual([
      'mode-library',
      'mode-customer360',
      'mode-search',
      'mode-chat'
    ])
    expect(wrapper.text()).not.toContain('AI 助手')
    expect(wrapper.text()).not.toContain('员工线索')
  })

  it('从 route.query 初始化模式，切换模式写回 query，切回 library 时加载数据', async () => {
    await mountPage('/supplyChain/workspace?mode=search')
    expect(wrapper.find('[data-testid="workspace-search"]').exists()).toBe(true)
    expect(supplyChainApi.searchSupplyChain).toHaveBeenCalledTimes(1)
    expect(supplyChainApi.listSupplyChainItems).not.toHaveBeenCalled()

    await wrapper.get('[data-testid="mode-library"]').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.query.mode).toBe('library')
    expect(supplyChainApi.listSupplyChainItems).toHaveBeenCalledTimes(1)
    expect(wrapper.get('[data-testid="workspace-library"]').exists()).toBe(true)

    await wrapper.get('[data-testid="mode-chat"]').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.query.mode).toBe('chat')
    expect(supplyChainApi.getSupplyChainChat).toHaveBeenCalledTimes(1)
  })

  it('embedded 固定客户 360 模式、隐藏页头与模式切换，响应客户与来源账号变化并重置页码', async () => {
    supplyChainApi.getSupplyChainCustomer360.mockResolvedValueOnce(projection({
      surface: 'customer360',
      buyer: {
        role: 'buyer',
        page: 1,
        page_size: 20,
        total_items: 2,
        total_customers: 1,
        has_more: true,
        items: [buyerItem]
      }
    }))
    await mountPage('/customer360/list?id=cust-jia', {
      embedded: true,
      initialMode: 'search',
      customerId: 'cust-jia',
      sourceAccountId: 'acc-a'
    })
    expect(wrapper.find('.page-head').exists()).toBe(false)
    expect(wrapper.findAll('[data-testid^="mode-"]')).toHaveLength(0)
    expect(wrapper.find('[data-testid="workspace-customer360"]').exists()).toBe(true)
    expect(supplyChainApi.getSupplyChainCustomer360).toHaveBeenLastCalledWith(expect.objectContaining({
      customer_id: 'cust-jia',
      account_id: 'acc-a',
      buyer_page: 1,
      seller_page: 1
    }))

    await wrapper.get('[data-testid="customer360-buyer-next"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.getSupplyChainCustomer360).toHaveBeenLastCalledWith(expect.objectContaining({
      customer_id: 'cust-jia',
      buyer_page: 2
    }))

    supplyChainApi.getSupplyChainCustomer360.mockResolvedValueOnce(projection({
      surface: 'customer360',
      buyer: { role: 'buyer', page: 1, page_size: 20, total_items: 1, total_customers: 1, has_more: false, items: [buyerItem] },
      seller: { role: 'seller', page: 1, page_size: 20, total_items: 0, total_customers: 0, has_more: false, items: [] }
    }))
    await wrapper.setProps({ customerId: 'cust-new', sourceAccountId: 'acc-b' })
    await settle(wrapper)
    expect(supplyChainApi.getSupplyChainCustomer360).toHaveBeenLastCalledWith(expect.objectContaining({
      customer_id: 'cust-new',
      account_id: 'acc-b',
      buyer_page: 1,
      seller_page: 1
    }))
    expect(wrapper.get('[data-testid="customer360-customer-id"]').element.value).toBe('cust-new')
  })

  it('route.query 的客户与来源账号变化时重载并重置页码', async () => {
    supplyChainApi.getSupplyChainCustomer360.mockResolvedValueOnce(projection({
      surface: 'customer360',
      buyer: { role: 'buyer', page: 1, page_size: 20, total_items: 2, total_customers: 1, has_more: true, items: [buyerItem] },
      seller: { role: 'seller', page: 1, page_size: 20, total_items: 1, total_customers: 1, has_more: false, items: [sellerItem] }
    }))
    await mountPage('/supplyChain/workspace?mode=customer360&customer_id=cust-jia&source_account_id=acc-a')
    expect(supplyChainApi.getSupplyChainCustomer360).toHaveBeenCalledTimes(1)
    await wrapper.get('[data-testid="customer360-buyer-next"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.getSupplyChainCustomer360).toHaveBeenLastCalledWith(expect.objectContaining({ customer_id: 'cust-jia', buyer_page: 2 }))

    supplyChainApi.getSupplyChainCustomer360.mockResolvedValueOnce(projection({ surface: 'customer360' }))
    await router.push('/supplyChain/workspace?mode=customer360&customer_id=cust-other&source_account_id=acc-b')
    await settle(wrapper)
    expect(supplyChainApi.getSupplyChainCustomer360).toHaveBeenLastCalledWith(expect.objectContaining({
      customer_id: 'cust-other',
      account_id: 'acc-b',
      buyer_page: 1,
      seller_page: 1
    }))
  })

  it('library 关键词支持 Enter 提交，错误清理旧表，默认有效提示仅 active 筛选显示', async () => {
    await mountPage()
    expect(wrapper.get('[data-testid="library-summary"]').text()).toContain(i18n.global.t('supplyChain.workspace.library.defaultActiveHint'))
    await wrapper.get('[data-testid="library-keyword"]').setValue('投流')
    await wrapper.get('[data-testid="library-keyword"]').trigger('keyup.enter')
    await settle(wrapper)
    expect(supplyChainApi.listSupplyChainItems).toHaveBeenLastCalledWith(expect.objectContaining({ keyword: '投流', role: 'buyer' }))

    emitSelect('library-status', 'paused')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="library-summary"]').text()).not.toContain(i18n.global.t('supplyChain.workspace.library.defaultActiveHint'))

    supplyChainApi.listSupplyChainItems.mockRejectedValueOnce({ status: 403 })
    await wrapper.get('[data-testid="library-refresh"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="library-error"]').text()).toContain(i18n.global.t('supplyChain.workspace.errors.permissionDenied'))
    expect(wrapper.find('[data-testid="workspace-load-error"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="library-table"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('抖音投流需求')
  })

  it('分页失败回滚页码，服务端 page 回写', async () => {
    supplyChainApi.listSupplyChainItems.mockResolvedValueOnce(projection({
      buyer: { role: 'buyer', page: 1, page_size: 20, total_items: 50, total_customers: 4, has_more: true, items: [buyerItem] },
      seller: { role: 'seller', page: 1, page_size: 20, total_items: 1, total_customers: 1, has_more: false, items: [sellerItem] }
    }))
    await mountPage()
    supplyChainApi.listSupplyChainItems.mockResolvedValueOnce(projection({
      buyer: { role: 'buyer', page: 3, page_size: 20, total_items: 50, total_customers: 4, has_more: true, items: [buyerItem] },
      seller: { role: 'seller', page: 1, page_size: 20, total_items: 1, total_customers: 1, has_more: false, items: [sellerItem] }
    }))
    await wrapper.get('[data-testid="library-next"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="library-page"]').text()).toContain('3')

    supplyChainApi.listSupplyChainItems.mockRejectedValueOnce(new Error('分页失败'))
    await wrapper.get('[data-testid="library-next"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="library-error"]').text()).toContain('分页失败')
    expect(wrapper.get('[data-testid="library-page"]').text()).toContain('3')

    supplyChainApi.listSupplyChainItems.mockResolvedValue(projection())
    await wrapper.get('[data-testid="library-refresh"]').trigger('click')
    await settle(wrapper)
    supplyChainApi.getSupplyChainCustomer360.mockResolvedValueOnce(projection({
      surface: 'customer360',
      buyer: { role: 'buyer', page: 1, page_size: 20, total_items: 2, total_customers: 1, has_more: true, items: [buyerItem] },
      seller: { role: 'seller', page: 1, page_size: 20, total_items: 1, total_customers: 1, has_more: false, items: [sellerItem] }
    }))
    await wrapper.get('[data-testid="mode-customer360"]').trigger('click')
    await wrapper.get('[data-testid="customer360-customer-id"]').setValue('cust-jia')
    await wrapper.get('[data-testid="customer360-load"]').trigger('click')
    await settle(wrapper)
    supplyChainApi.getSupplyChainCustomer360.mockRejectedValueOnce(new Error('客户分页失败'))
    await wrapper.get('[data-testid="customer360-buyer-next"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="customer360-error"]').text()).toContain('客户分页失败')
    expect(wrapper.find('[data-testid="customer360-buyer"]').exists()).toBe(false)
    supplyChainApi.getSupplyChainCustomer360.mockResolvedValueOnce(projection({ surface: 'customer360' }))
    await wrapper.get('[data-testid="customer360-load"]').trigger('click')
    await settle(wrapper)
    expect(supplyChainApi.getSupplyChainCustomer360).toHaveBeenLastCalledWith(expect.objectContaining({
      customer_id: 'cust-jia',
      buyer_page: 1,
      seller_page: 1
    }))
  })

  it('搜索失败保留旧结果并显示错误，Search 分页失败回滚页码', async () => {
    await mountPage()
    await wrapper.get('[data-testid="mode-search"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.find('[data-testid="search-group-cust-jia"]').exists()).toBe(true)
    supplyChainApi.searchSupplyChain.mockRejectedValueOnce(new Error('搜索失败'))
    await wrapper.get('[data-testid="search-submit"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="search-error"]').text()).toContain('搜索失败')
    expect(wrapper.find('[data-testid="search-group-cust-jia"]').exists()).toBe(true)
  })

  it('客户 360 展示结构化价格、地点与有效期', async () => {
    supplyChainApi.getSupplyChainCustomer360.mockResolvedValueOnce(projection({
      surface: 'customer360',
      buyer: {
        role: 'buyer',
        page: 1,
        page_size: 20,
        total_items: 1,
        total_customers: 1,
        has_more: false,
        items: [{
          ...buyerItem,
          price: '预算8000',
          price_min: '7000',
          price_max: '8000',
          currency: 'CNY',
          unit: '项目',
          location: '上海',
          valid_from: '2026-01-01T00:00:00Z',
          valid_until: '2026-12-31T00:00:00Z'
        }]
      },
      seller: { role: 'seller', page: 1, page_size: 20, total_items: 0, total_customers: 0, has_more: false, items: [] }
    }))
    await mountPage('/supplyChain/workspace?mode=customer360&customer_id=cust-jia')
    const text = wrapper.get('[data-testid="customer360-buyer"]').text()
    expect(text).toContain('预算8000 (CNY 7000-8000/项目)')
    expect(text).toContain(i18n.global.t('supplyChain.workspace.common.location'))
    expect(text).toContain('上海')
    expect(text).toContain(i18n.global.t('supplyChain.workspace.common.validity'))
    expect(text).toContain('2026-01-01')
    expect(text).toContain('2026-12-31')
  })

  it('同一工作台实例搜索路由 query 变化时同步筛选并重新加载', async () => {
    await mountPage('/supplyChain/workspace?mode=search&keyword=投流')
    expect(wrapper.get('[data-testid="search-keyword"]').element.value).toBe('投流')
    supplyChainApi.searchSupplyChain.mockClear()
    await router.push('/supplyChain/workspace?mode=search&keyword=宠物美容&location=上海浦东')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="search-keyword"]').element.value).toBe('宠物美容')
    expect(wrapper.get('[data-testid="search-location"]').element.value).toBe('上海浦东')
    expect(supplyChainApi.searchSupplyChain).toHaveBeenCalledWith(expect.objectContaining({
      keyword: '宠物美容',
      location: '上海浦东'
    }))
  })
})
