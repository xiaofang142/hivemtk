import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElSelect } from 'element-plus'
import { createPinia } from 'pinia'
import { settle } from './settle-helper'
import i18n from '@/i18n'
import CRMSourceHistory from '@/views/crm/CRMSourceHistory.vue'

const messages = vi.hoisted(() => vi.fn())
const route = vi.hoisted(() => ({ query: {}, params: {} }))
vi.mock('vue-router', () => ({ useRoute: () => route }))
vi.mock('@/api/customer360.js', () => ({ getCustomerMessages: messages }))

const sources = [
  { source_key: 'a', source_account_id: 'A', source_channel: 'qq', source_conversation_id: 'group-1', source_message_id: 'origin', unified_id: 'qq:person-a', verified: true, first_touch_at: '2026-01-02 03:04:05' },
  { source_key: 'b', source_account_id: 'B', source_channel: 'qq', source_conversation_id: 'thread-2', source_message_id: 'origin', unified_id: 'qq:person-b', verified: true }
]
const response = (key, message, cursor = '', locatedMessageId = '') => ({
  sources, source_key: key, message_history: [message], located_message_id: locatedMessageId, next_cursor: cursor, total: 118
})
const recent = { id: 'hub:118', group_code: 'qq', sender_type: 'customer', content: '最近发言' }
const origin = { id: 'hub:2', is_origin: true, message_id: 'origin', group_code: 'qq', sender_type: 'customer', is_group: true, sender_id: 'person-a', sender_name: '同名', quote_author_name: '同名', quote_author_id: 'person-c', content: '最初询价' }
const target = { id: 'hub:77', is_target: true, message_id: 'target-msg', group_code: 'qq', sender_type: 'customer', sender_id: 'person-a', content: '供应链证据目标消息' }
const initialLocale = i18n.global.locale.value
let wrapper

async function openHistory(props = {}) {
  wrapper = mount(CRMSourceHistory, { props: { customerId: 'customer-1', ...props }, global: { plugins: [createPinia(), ElementPlus, i18n] } })
  await settle(wrapper)
}

beforeEach(() => {
  route.params = {}
  route.query = {}
  i18n.global.locale.value = 'zh'
  messages.mockReset().mockResolvedValueOnce(response('a', recent, 'next'))
})
afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = initialLocale
})

describe('XCRM-01/17 来源与历史', () => {
  it('从 CRM 360 的指定来源进入时直接显示所选账号，撤权后提示失败并保留已有证据', async () => {
    route.params.id = 'customer-1'
    route.query.profile_account = 'B'
    messages.mockReset().mockResolvedValueOnce(response('b', { ...recent, content: '指定账号的消息', reply_to_seq: 3 }, 'more'))
    await openHistory()
    expect(messages.mock.lastCall[1]).toMatchObject({ source_account_id: 'B' })
    expect(wrapper.text()).not.toContain('qq:person-b')
    expect(wrapper.text()).toContain('来源已核实')
    expect(wrapper.find('.crm-history-quote').exists()).toBe(true)
    expect(wrapper.get('.crm-history-quote').text()).toContain('未知')
    messages.mockRejectedValueOnce(new Error('Forbidden'))
    await wrapper.get('.crm-history-older').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('指定账号的消息')
    expect(wrapper.text()).not.toContain('qq:person-b')
    expect(wrapper.get('[role="alert"]').text()).toContain('加载沟通记录失败')
    expect(wrapper.find('.crm-history-older').exists()).toBe(true)
  })

  it('按账号、会话、消息和作者四参自动定位目标消息并高亮标记', async () => {
    route.params.id = 'customer-1'
    route.query = {
      account_id: 'A-route',
      source_account_id: 'A',
      profile_account: 'B',
      session_id: 'sess-77',
      message_id: 'hub:77',
      author_id: 'author-7'
    }
    messages.mockReset().mockResolvedValueOnce(response('a', target, 'before-target', 'hub:77'))
    await openHistory()
    const params = messages.mock.lastCall[1]
    expect(params).toMatchObject({
      source_account_id: 'A',
      session_id: 'sess-77',
      message_id: 'hub:77',
      author_id: 'author-7'
    })
    expect(params).not.toHaveProperty('locate_origin')
    expect(wrapper.text()).toContain('供应链证据目标消息')
    expect(wrapper.text()).toContain('目标消息')
    expect(wrapper.get('[data-target-message="true"]').text()).toContain('供应链证据目标消息')
    expect(wrapper.get('.crm-history-target').text()).toContain('供应链证据目标消息')
  })

  it('切换来源失败时清空旧来源消息并提供重试', async () => {
    await openHistory()
    expect(wrapper.text()).toContain('最近发言')
    messages.mockRejectedValueOnce(new Error('Forbidden'))
    wrapper.getComponent(ElSelect).vm.$emit('change', 'b')
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('最近发言')
    expect(wrapper.get('[role="alert"]').text()).toContain('加载沟通记录失败')
    messages.mockResolvedValueOnce(response('b', { ...recent, id: 'hub:2', content: '来源B的消息' }))
    await wrapper.get('.crm-history-status button').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('来源B的消息')
  })

  it('仅提供 account_id 时映射到账号过滤，并支持手动定位原文', async () => {
    route.params.id = 'customer-1'
    route.query = {
      account_id: 'A',
      session_id: 'sess-77',
      message_id: '77',
      author_id: 'author-7'
    }
    messages.mockReset().mockResolvedValueOnce(response('a', target, '', 'hub:77'))
    await openHistory()
    expect(messages.mock.lastCall[1]).toMatchObject({ account_id: 'A', message_id: '77' })
    messages.mockResolvedValueOnce(response('a', origin, 'before-origin'))
    await wrapper.get('.crm-history-origin').trigger('click')
    await settle(wrapper)
    const params = messages.mock.lastCall[1]
    expect(params).toMatchObject({ source_key: 'a', locate_origin: true })
    expect(params).not.toHaveProperty('message_id')
    expect(wrapper.get('.crm-history-original').text()).toContain('最初询价')
  })

  it('消息定位空结果提示未找到目标，不展示目标高亮', async () => {
    route.params.id = 'customer-1'
    route.query = {
      account_id: 'A',
      session_id: 'sess-77',
      message_id: '9999',
      author_id: 'author-7'
    }
    messages.mockReset().mockResolvedValueOnce({
      sources: [sources[0]], source_key: 'a', message_history: [], located_message_id: '', next_cursor: '', total: 0
    })
    await openHistory()
    expect(wrapper.text()).toContain('未找到目标消息')
    expect(wrapper.find('[data-target-message="true"]').exists()).toBe(false)
    expect(wrapper.find('.crm-history-target').exists()).toBe(false)
  })

  it('定位后继续查看更早消息保留来源与游标锚点，并保持目标高亮', async () => {
    route.params.id = 'customer-1'
    route.query = {
      account_id: 'A',
      session_id: 'sess-77',
      message_id: 'hub:77',
      author_id: 'author-7'
    }
    messages.mockReset().mockResolvedValueOnce(response('a', target, 'before-target', 'hub:77'))
    await openHistory()
    messages.mockResolvedValueOnce(response('a', { ...recent, id: 'hub:1', content: '更早发言' }))
    await wrapper.get('.crm-history-older').trigger('click')
    await settle(wrapper)
    const olderParams = messages.mock.lastCall[1]
    expect(olderParams).toMatchObject({ source_key: 'a', cursor: 'before-target' })
    expect(olderParams).not.toHaveProperty('message_id')
    expect(olderParams).not.toHaveProperty('locate_origin')
    expect(wrapper.text()).toContain('更早发言')
    expect(wrapper.get('.crm-history-target').text()).toContain('供应链证据目标消息')
  })

  it('直接定位旧消息，分开发言人和引用作者，从原文继续翻页', async () => {
    await openHistory()
    expect(wrapper.text()).toContain('最近发言')
    expect(wrapper.text()).not.toContain('qq:person-a')
    expect(wrapper.text()).toContain('2026-01-02')
    messages.mockResolvedValueOnce(response('a', origin, 'before-origin'))
    await wrapper.get('.crm-history-origin').trigger('click')
    await settle(wrapper)
    expect(messages.mock.lastCall[1]).toMatchObject({ source_key: 'a', locate_origin: true })
    expect(wrapper.text()).not.toContain('最近发言')
    expect(wrapper.get('.crm-history-speaker').text()).toContain('群聊发言人')
    expect(wrapper.get('.crm-history-speaker').text()).toContain('同名')
    expect(wrapper.get('.crm-history-speaker').text()).not.toContain('person-a')
    expect(wrapper.get('.crm-history-quote').text()).toContain('同名')
    expect(wrapper.get('.crm-history-quote').text()).not.toContain('person-c')
    expect(wrapper.get('.crm-history-original').text()).toContain('最初询价')
    messages.mockResolvedValueOnce(response('a', { ...recent, id: 'hub:1', content: '更早发言' }))
    await wrapper.get('.crm-history-older').trigger('click')
    await settle(wrapper)
    expect(messages.mock.lastCall[1]).toMatchObject({ source_key: 'a', cursor: 'before-origin' })
    expect(wrapper.text()).toContain('最初询价')
    expect(wrapper.text()).toContain('更早发言')
    expect(wrapper.find('.crm-history-older').exists()).toBe(false)
  })

  it('切换账号立即丢弃前一个账号的迟到分页结果', async () => {
    await openHistory()
    let finishOlder
    messages.mockReturnValueOnce(new Promise(resolve => { finishOlder = resolve }))
    await wrapper.get('.crm-history-older').trigger('click')
    messages.mockResolvedValueOnce(response('b', { ...recent, sender_type: 'agent', content: '账号 B 的回复' }))
    wrapper.getComponent(ElSelect).vm.$emit('change', 'b')
    await settle(wrapper)
    expect(messages.mock.lastCall[1]).toMatchObject({ source_key: 'b' })
    finishOlder(response('a', origin))
    await settle(wrapper)
    expect(wrapper.text()).toContain('账号 B 的回复')
    expect(wrapper.text()).not.toContain('最初询价')
    expect(wrapper.text()).not.toContain('最近发言')
    expect(wrapper.text()).toContain('我方')
    i18n.global.locale.value = 'en'
    await settle(wrapper)
    expect(wrapper.text()).toContain('Our team')
  })

  it('切换客户清空来源，证据不足时提示复核且禁用定位', async () => {
    await openHistory()
    messages.mockResolvedValueOnce({ sources: [{ ...sources[1], verified: false }], source_key: 'b', message_history: [], located_message_id: '', total: 0 })
    await wrapper.setProps({ customerId: 'customer-2' })
    await settle(wrapper)
    expect(messages.mock.lastCall[0]).toBe('customer-2')
    expect(wrapper.text()).not.toContain('最近发言')
    expect(wrapper.text()).not.toContain('qq:person-a')
    expect(wrapper.text()).toContain('待复核')
    expect(wrapper.get('.crm-history-origin').attributes('disabled')).toBeDefined()
  })
})
