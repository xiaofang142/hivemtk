import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount } from '@vue/test-utils'

const CHANNEL = 'cid_delivery_pending'
const VISITOR_ID = 'v_delivery_pending'

const api = vi.hoisted(() => ({
  getAvailableAgents: vi.fn(),
  openSession: vi.fn(),
  getRecentClosedSessions: vi.fn(),
  getMessages: vi.fn(),
  getOfflineMessages: vi.fn(),
  exchangeSessionToken: vi.fn(),
  sendMessage: vi.fn(),
  requestHumanTransfer: vi.fn(),
  closeSession: vi.fn(),
  rateSession: vi.fn()
}))

vi.mock('@/api/chatPublic', () => ({ default: api }))

import i18n from '@/i18n'
import ChatWindow from '@/views/chat/embed/ChatWindow.vue'
import ChatInput from '@/views/chat/embed/components/ChatInput.vue'
import { settle } from './settle-helper'

let wrapper = null

const mountWindow = async () => {
  wrapper = mount(ChatWindow, {
    props: { channelId: CHANNEL, channelTitle: '在线客服' },
    global: { plugins: [i18n] }
  })
  await settle(wrapper)
}

const sendVisitorMessage = async (text) => {
  await wrapper.findComponent(ChatInput).vm.$emit('send', text)
  await settle(wrapper)
}

const syncNoticeBubbles = () =>
  wrapper.findAll('.bubble.system').filter((node) => node.text().includes('正在同步至客服系统'))

describe('embed 访客消息待同步状态', () => {
  beforeEach(() => {
    localStorage.clear()
    localStorage.setItem('chat_visitor_id', VISITOR_ID)
    i18n.global.locale.value = 'zh'
    api.getAvailableAgents.mockResolvedValue({ code: 0, data: { available: 1 } })
    api.openSession.mockResolvedValue({
      code: 0,
      data: { session: { session_id: 'sess_pending', is_new_session: true }, visitor_token: 'tk', welcome_message: '' }
    })
    api.getRecentClosedSessions.mockResolvedValue({ code: 0, data: { list: [] } })
    api.getMessages.mockResolvedValue({ code: 0, data: { list: [] } })
    api.getOfflineMessages.mockResolvedValue({ code: 0, data: { list: [] } })
    api.sendMessage.mockResolvedValue({ code: 0, data: { delivery_pending: true } })
  })

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount()
      wrapper = null
    }
    vi.clearAllMocks()
    document.body.replaceChildren()
  })

  it('delivery_pending 时访客看到同步提示，不再静默成功', async () => {
    await mountWindow()
    await sendVisitorMessage('你好')
    expect(api.sendMessage).toHaveBeenCalledTimes(1)
    expect(syncNoticeBubbles().length).toBe(1)
  })

  it('正常响应不显示同步提示', async () => {
    api.sendMessage.mockResolvedValue({ code: 0, data: { user_message: { id: 1, sender_type: 'user' } } })
    await mountWindow()
    await sendVisitorMessage('你好')
    expect(api.sendMessage).toHaveBeenCalledTimes(1)
    expect(syncNoticeBubbles().length).toBe(0)
  })
})
