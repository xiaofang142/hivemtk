import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h, ref } from 'vue'
import { mount } from '@vue/test-utils'
import { settle } from './settle-helper'
import { useSessionList } from '@/views/customerSession/composables/useSessionList'
import { useSessionActions } from '@/views/customerSession/composables/useSessionActions'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
const feedback = vi.hoisted(() => ({ error: vi.fn(), warning: vi.fn(), info: vi.fn(), success: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/utils/agentSocket', () => ({ default: class {} }))
vi.mock('@/i18n', () => ({ default: { global: { t: key => key } } }))
vi.mock('element-plus', () => ({ ElMessage: feedback, ElMessageBox: {} }))

const replyText = '仅给客户甲的合成回复'
const session = (id, handlerType = 'human', channel = 'douyin') => ({
  id,
  sessionId: `sess_${channel}_41_buyer-${id}`,
  customerId: `buyer-${id}`,
  channel,
  handlerType,
  status: handlerType === 'human' ? 'human_handling' : 'ai_handling'
})

function replyResponse(status) {
  return {
    session_id: 11,
    message: { id: 81, content: replyText, sender_type: 'agent', correlation_id: 'synthetic-reply-81' },
    delivery: { delivery_status: status }
  }
}

let wrapper, list, actions, draft

beforeEach(() => {
  vi.resetAllMocks()
  http.get.mockResolvedValue([])
  draft = ref('')
  wrapper = mount(defineComponent({
    setup() {
      list = useSessionList({ sessions: ref([]), inputMsg: draft, findSession: () => null, upsertSession: () => {} })
      actions = useSessionActions({ ...list, inputMsg: draft })
      return () => h('section', [
        h('span', { class: 'draft' }, draft.value),
        ...list.messages.value.map(message => h('p', { key: message.id }, message.content))
      ])
    }
  }))
})

afterEach(() => wrapper.unmount())

describe('客服会话人工回复的投递事实与收件人隔离', () => {
  it.each(['failed', 'no_route'])('%s 即使请求正常返回也要提示未送达且保留当前草稿', async status => {
    await list.selectSession(session(11))
    draft.value = replyText
    http.post.mockResolvedValueOnce(replyResponse(status))
    await list.sendMessage()
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(feedback.error).toHaveBeenCalledWith(expect.any(String))
    expect(feedback.success).not.toHaveBeenCalled()
    expect(wrapper.get('.draft').text()).toBe(replyText)
  })

  it.each([
    ['web', 'accepted'],
    ['web_embed', 'local'],
    ['douyin', 'queued'],
    ['douyin', 'delayed'],
    ['wechat', 'platform_confirmed'],
    ['douyin', 'unknown'],
    ['douyin', 'legacy']
  ])('%s 返回 %s 时提示待确认，不能当作已送达或自动重发', async (channel, status) => {
    await list.selectSession(session(11, 'human', channel))
    draft.value = replyText
    const response = replyResponse(status)
    http.post.mockResolvedValueOnce(status === 'legacy' ? response.message : response)
    await list.sendMessage()
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(feedback.success).not.toHaveBeenCalled()
    const notices = [...feedback.warning.mock.calls, ...feedback.info.mock.calls].map(([text]) => text)
    expect(notices).toContainEqual(expect.stringMatching(/\S/))
    expect(notices.join(' ')).not.toMatch(/发送成功|回复成功|已送达/)
  })

  it('同一会话同一回复在途时再次提交，只有一次请求和一个气泡', async () => {
    await list.selectSession(session(11))
    let confirmReply
    const receipt = new Promise(resolve => { confirmReply = resolve })
    http.post.mockReturnValue(receipt)
    draft.value = replyText
    const first = list.sendMessage()
    draft.value = replyText
    const duplicate = list.sendMessage()
    confirmReply(replyResponse('delivered'))
    await Promise.all([first, duplicate])
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(wrapper.findAll('p').map(message => message.text())).toEqual([replyText])
  })

  it('切换会话后不能将客户甲的未提交草稿发送给客户乙', async () => {
    await list.selectSession(session(11))
    draft.value = replyText
    await list.selectSession(session(12))
    await list.sendMessage()
    await settle(wrapper)
    expect(http.post).not.toHaveBeenCalled()
    expect(wrapper.text()).not.toContain(replyText)
  })

  it('客户甲的接管回执晚到，不能授权向仍由 AI 托管的客户乙发送', async () => {
    await list.selectSession(session(11, 'ai'))
    let confirmTakeover
    http.post.mockReturnValueOnce(new Promise(resolve => { confirmTakeover = resolve }))
    const takeover = actions.handleTakeover()
    await list.selectSession(session(12, 'ai'))
    confirmTakeover({ session_id: 11, handler_type: 'human' })
    await takeover
    draft.value = '客户乙尚未接管'
    await list.sendMessage()
    await settle(wrapper)
    expect(http.post.mock.calls.map(([url]) => url)).toEqual(['/api/customer-sessions/11/switch-handler'])
    expect(wrapper.findAll('p')).toHaveLength(0)
  })

  it('客户甲的回执晚到，不能覆盖客户乙的新草稿或追加到客户乙的线程', async () => {
    await list.selectSession(session(11))
    let confirmReply
    http.post.mockReturnValueOnce(new Promise(resolve => { confirmReply = resolve }))
    draft.value = replyText
    const sending = list.sendMessage()
    await list.selectSession(session(12))
    draft.value = '给客户乙的新草稿'
    confirmReply(replyResponse('delivered'))
    await sending
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(wrapper.text()).not.toContain(replyText)
    expect(wrapper.get('.draft').text()).toBe('给客户乙的新草稿')
  })
})
