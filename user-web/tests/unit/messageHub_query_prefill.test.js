import { beforeEach, afterEach, describe, it, expect, vi } from 'vitest'
import { reactive } from 'vue'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import { settle } from './settle-helper'
import i18n from '@/i18n'

const routeMock = vi.hoisted(() => ({ query: {} }))
const api = vi.hoisted(() => ({
  getGroupCodes: vi.fn(),
  getStats: vi.fn(),
  getMessages: vi.fn(),
  getMessageById: vi.fn(),
  markRead: vi.fn(),
  recallMessage: vi.fn(),
  pushMessage: vi.fn()
}))

vi.mock('@/api/messageHub', () => ({ messageHubApi: api }))
vi.mock('@/api/customerService', () => ({ getMyAgent: async () => ({}) }))
vi.mock('@/utils/agentSocket', () => ({ default: class { connect() {} close() {} } }))
vi.mock('vue-router', () => ({ useRoute: () => routeMock }))

import List from '@/views/messageHub/List.vue'

let wrapper

beforeEach(() => {
  for (const fn of Object.values(api)) fn.mockReset()
  routeMock.query = reactive({})
  api.getGroupCodes.mockResolvedValue({ group_codes: ['relay_a'], msg_types: ['text'] })
  api.getStats.mockResolvedValue({ total: 0 })
  api.getMessages.mockResolvedValue({ list: [], total: 0 })
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = undefined
  document.body.replaceChildren()
})

async function mountPage() {
  wrapper = mount(List, { attachTo: document.body, global: { plugins: [createPinia(), ElementPlus, i18n] } })
  await settle(wrapper)
  return wrapper
}

describe('消息中台深链 query 预填筛选', () => {
  it('初始化时预填 account_id、conversation_id、sender_id 并忽略 message_id', async () => {
    routeMock.query = reactive({
      account_id: 'acc-1',
      conversation_id: 'conv-1',
      sender_id: 'sender-1',
      message_id: 'msg-1'
    })
    await mountPage()
    expect(api.getMessages).toHaveBeenCalledTimes(1)
    const params = api.getMessages.mock.calls[0][0]
    expect(params).toMatchObject({ account_id: 'acc-1', conversation_id: 'conv-1', sender_id: 'sender-1' })
    expect(params).not.toHaveProperty('message_id')
    expect(wrapper.vm.searchForm).toMatchObject({ account_id: 'acc-1', conversation_id: 'conv-1', sender_id: 'sender-1' })
  })

  it('路由 query 切换时更新筛选并重新加载', async () => {
    routeMock.query = reactive({ account_id: 'acc-1', conversation_id: 'conv-1', sender_id: 'sender-1' })
    await mountPage()
    api.getMessages.mockClear()
    routeMock.query.account_id = 'acc-2'
    routeMock.query.conversation_id = 'conv-2'
    routeMock.query.sender_id = ''
    await settle(wrapper)
    expect(api.getMessages).toHaveBeenCalledTimes(1)
    const params = api.getMessages.mock.calls[0][0]
    expect(params).toMatchObject({ account_id: 'acc-2', conversation_id: 'conv-2', page: 1 })
    expect(params).not.toHaveProperty('sender_id')
    expect(wrapper.vm.searchForm.sender_id).toBe('')
  })

  it('手动修改筛选后搜索不被旧 query 覆盖', async () => {
    routeMock.query = reactive({ account_id: 'acc-1', conversation_id: 'conv-1', sender_id: 'sender-1' })
    await mountPage()
    wrapper.vm.searchForm.account_id = 'manual-account'
    wrapper.vm.searchForm.conversation_id = 'manual-conv'
    wrapper.vm.searchForm.sender_id = 'manual-sender'
    api.getMessages.mockClear()
    await wrapper.vm.handleSearch()
    await settle(wrapper)
    expect(api.getMessages).toHaveBeenCalledTimes(1)
    expect(api.getMessages.mock.calls[0][0]).toMatchObject({
      account_id: 'manual-account',
      conversation_id: 'manual-conv',
      sender_id: 'manual-sender',
      page: 1
    })
  })
})
