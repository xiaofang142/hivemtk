import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import ScopedList from '@/views/leads/ScopedList.vue'
import { leadsApi } from '@/api/leads'
import { settle } from './settle-helper'

vi.mock('@/api/leads', () => ({ leadsApi: {
  listScopedCustomers: vi.fn().mockResolvedValue({ list: [], total: 0 }),
  listScopedMessages: vi.fn()
} }))
vi.mock('@/api/channelAccount', () => ({ default: { listChannels: async () => [] } }))
vi.mock('@/api/channelCatalog', () => ({ default: { catalog: async () => ({ channels: [], accounts: [] }) } }))

let wrapper

async function openMessageRow(judgement) {
  leadsApi.listScopedMessages.mockResolvedValueOnce({ list: [judgement], total: 1 })
  await wrapper.get('#tab-messages').trigger('click')
  await settle(wrapper)
  expect(leadsApi.listScopedMessages).toHaveBeenCalledOnce()
  return wrapper.get('#pane-messages tbody tr')
}

beforeEach(async () => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  wrapper = mount(ScopedList, { global: { plugins: [createPinia(), ElementPlus, i18n] } })
  await settle(wrapper)
})

afterEach(() => wrapper.unmount())

describe('权限内消息列表', () => {
  it('显示原消息编号和判定摘要，区分判定表主键', async () => {
    const row = await openMessageRow({ id: 8201, message_id: 'msg-42', judgement_id: 'judgement-74', summary: '询问交付时间' })
    expect(row.get('td:first-child').text()).toBe('msg-42')
    expect(wrapper.get('#pane-messages thead').text()).toContain('判定摘要')
    expect(row.get('td:nth-child(4)').text()).toBe('询问交付时间')
    expect(row.text()).not.toContain('8201')
  })

  it('没有消息编号和摘要时标明未记录，保留来源判断', async () => {
    const row = await openMessageRow({ id: 8202, message_id: '', summary: '', degraded: true })
    expect(row.get('td:first-child').text()).toBe('未记录')
    expect(row.get('td:nth-child(4)').text()).toBe('未记录')
    expect(row.text()).toContain('降级判定')
  })
})
