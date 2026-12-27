import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { reactive } from 'vue'
import ElementPlus, { ElMessage } from 'element-plus'
import { settle } from './settle-helper'
import i18n from '@/i18n'
import List from '@/views/inbox/List.vue'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
const push = vi.hoisted(() => vi.fn())
vi.mock('@/utils/request', () => ({ http }))
vi.mock('vue-router', () => ({ useRouter: () => ({ push }) }))
vi.mock('@/stores/user', () => ({ useUserStore: () => userStore }))
vi.mock('@/stores/channelCatalog', () => ({
  useChannelCatalogStore: () => ({
    ensure: vi.fn(), accountOptions: () => [], channelLabel: value => value, accountLabel: value => value
  })
}))

const conversation = { id: 'conv-1', customer_name: '客户甲', status: 'open', group_code: 'web' }
let wrapper
let previousLocale
let userStore

beforeEach(async () => {
  userStore = reactive({ isAdmin: false, userInfo: { id: 'agent-a', tenant_id: 18 } })
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  push.mockReset()
  http.post.mockReset()
  http.get.mockReset().mockImplementation(async (url, params = {}) => {
    if (url === '/api/inbox/conversations') return { list: [conversation], total: 1 }
    if (url === '/api/inbox/conversations/conv-1/messages') {
      return {
        list: [
          { id: 184779, source: 'hub', conversation_id: 'sess-abc', content: '买方线索', sender_name: '客户甲' },
          { id: 177864, source: 'hub', conversation_id: 'sess-abc', content: '卖方线索', sender_name: '客户乙' },
          { id: 55, source: 'hub', conversation_id: 'sess-abc', content: '普通消息', sender_name: '客户甲' },
          { id: 9, source: 'api', content: '非 Hub 消息' }
        ],
        total: 4
      }
    }
    if (url === '/api/supply-chain/lead-marks') {
      const ids = String(params.message_ids || '').split(',')
      return {
        items: [
          { message_hub_id: 184779, is_supply_chain_lead: true, roles: ['buyer'], item_count: 3 },
          { message_hub_id: 177864, is_supply_chain_lead: true, roles: ['seller'], item_count: 2 },
          ...(ids.includes('55') ? [{ message_hub_id: 55, is_supply_chain_lead: false, roles: [], item_count: 0 }] : [])
        ]
      }
    }
    return { list: [], total: 0 }
  })
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  wrapper = mount(List, {
    global: { plugins: [ElementPlus, i18n], stubs: { ChannelSelect: true, EntityLabel: true, ConversationSummaryDialog: true } }
  })
  await settle(wrapper)
})

afterEach(() => {
  wrapper.unmount()
  vi.restoreAllMocks()
  i18n.global.locale.value = previousLocale
})

describe('收件箱供应链线索入口', () => {
  it('按当前线程消息批量查询线索标记，只展示命中线索的买卖角色与条目数', async () => {
    await wrapper.get('.conv-item').trigger('click')
    await settle(wrapper)
    expect(http.get).toHaveBeenCalledWith('/api/supply-chain/lead-marks', { message_ids: '55,177864,184779' })
    const leadRows = wrapper.findAll('[data-testid="inbox-message-lead"]')
    expect(leadRows).toHaveLength(2)
    expect(wrapper.get('[data-testid="inbox-message-lead-buyer"]').text()).toContain('买方需求')
    expect(wrapper.get('[data-testid="inbox-message-lead-seller"]').text()).toContain('卖方服务')
    expect(leadRows[0].text()).toContain('2 条')
    expect(leadRows[1].text()).toContain('3 条')
    expect(leadRows.map(row => row.text()).join(' ')).not.toContain('0 条')
  })

  it('点击线索角色跳转到工作台会话并携带消息与会话标识', async () => {
    await wrapper.get('.conv-item').trigger('click')
    await settle(wrapper)
    await wrapper.get('[data-testid="inbox-message-lead-buyer"]').trigger('click')
    expect(push).toHaveBeenCalledWith({
      path: '/supplyChain/workspace',
      query: { mode: 'chat', message_id: '184779', session_id: 'sess-abc', role: 'buyer' }
    })
  })
})
