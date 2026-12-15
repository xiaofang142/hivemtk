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
const response = (key, message, cursor = '') => ({ sources, source_key: key, message_history: [message], next_cursor: cursor, total: 118 })
const recent = { id: 'hub:118', platform: 'qq', sender_type: 'customer', content: '最近发言' }
const origin = { id: 'hub:2', is_origin: true, message_id: 'origin', platform: 'qq', sender_type: 'customer', is_group: true, sender_id: 'person-a', sender_name: '同名', quote_author_name: '同名', quote_author_id: 'person-c', content: '最初询价' }
const initialLocale = i18n.global.locale.value
let wrapper

async function openHistory() {
  wrapper = mount(CRMSourceHistory, { props: { customerId: 'customer-1' }, global: { plugins: [createPinia(), ElementPlus, i18n] } })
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
  it('从 CRM 360 的指定来源进入时直接显示所选账号，撤权后清空上下文', async () => {
    route.params.id = 'customer-1'
    route.query.profile_account = 'B'
    messages.mockReset().mockResolvedValueOnce(response('b', { ...recent, content: '指定账号的消息', reply_to_seq: 3 }, 'more'))
    await openHistory()
    expect(messages.mock.lastCall[1]).toMatchObject({ source_account_id: 'B' })
    expect(wrapper.text()).toContain('qq:person-b')
    expect(wrapper.get('.crm-history-quote').text()).toContain('未知')
    messages.mockRejectedValueOnce(new Error('Forbidden'))
    await wrapper.get('.crm-history-older').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('指定账号的消息')
    expect(wrapper.text()).not.toContain('qq:person-b')
    expect(wrapper.get('[role="alert"]').text()).toContain('加载沟通记录失败')
  })

  it('直接定位旧消息，分开发言人和引用作者，从原文继续翻页', async () => {
    await openHistory()
    expect(wrapper.text()).toContain('最近发言')
    expect(wrapper.text()).toContain('qq:person-a')
    expect(wrapper.text()).toContain('2026-01-02')
    messages.mockResolvedValueOnce(response('a', origin, 'before-origin'))
    await wrapper.get('.crm-history-origin').trigger('click')
    await settle(wrapper)
    expect(messages.mock.lastCall[1]).toMatchObject({ source_key: 'a', locate_origin: true })
    expect(wrapper.text()).not.toContain('最近发言')
    expect(wrapper.get('.crm-history-speaker').text()).toContain('person-a')
    expect(wrapper.get('.crm-history-quote').text()).toContain('person-c')
    expect(wrapper.get('.crm-history-original').text()).toContain('最初询价')
    messages.mockResolvedValueOnce(response('a', { ...recent, id: 'hub:1', content: '更早发言' }))
    await wrapper.get('.crm-history-older').trigger('click')
    await settle(wrapper)
    expect(messages.mock.lastCall[1]).toMatchObject({ source_key: 'a', cursor: 'before-origin' })
    expect(wrapper.text()).toContain('最初询价')
    expect(wrapper.text()).toContain('更早发言')
    expect(wrapper.find('.crm-history-older').exists()).toBe(false)
  })

  it('切换账号立即清掉历史并丢弃前一个账号的迟到分页结果', async () => {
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
    messages.mockResolvedValueOnce({ sources: [{ ...sources[1], verified: false }], source_key: 'b', message_history: [], total: 0 })
    await wrapper.setProps({ customerId: 'customer-2' })
    await settle(wrapper)
    expect(messages.mock.lastCall[0]).toBe('customer-2')
    expect(wrapper.text()).not.toContain('最近发言')
    expect(wrapper.text()).not.toContain('qq:person-a')
    expect(wrapper.text()).toContain('待复核')
    expect(wrapper.get('.crm-history-origin').attributes('disabled')).toBeDefined()
  })
})
