import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h, ref, watch } from 'vue'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { useUserStore } from '@/stores/user'
import { settle } from './settle-helper'
import { useSessionList } from '@/views/customerSession/composables/useSessionList'
import { useSessionActions } from '@/views/customerSession/composables/useSessionActions'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
const feedback = vi.hoisted(() => ({ error: vi.fn(), warning: vi.fn(), info: vi.fn(), success: vi.fn() }))
const sockets = vi.hoisted(() => [])
vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/utils/agentSocket', () => ({ default: class {
  constructor(_id, _url, options) { this.options = options; sockets.push(this) }
  connect() {}
  close() { this.closed = true }
} }))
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

let wrapper, list, actions, draft, userStore

beforeEach(() => {
  vi.resetAllMocks()
  sockets.length = 0
  http.get.mockResolvedValue([])
  draft = ref('')
  const pinia = createPinia()
  userStore = useUserStore(pinia)
  userStore.setUserInfo({ id: 'agent-a', tenant_id: 1 })
  wrapper = mount(defineComponent({
    setup() {
      list = useSessionList({ sessions: ref([]), inputMsg: draft, findSession: () => null, upsertSession: () => {} })
      actions = useSessionActions({ ...list, inputMsg: draft })
      return () => h('section', [
        h('span', { class: 'draft' }, draft.value),
        ...list.messages.value.map(message => h('p', { key: message.id }, message.content))
      ])
    }
  }), { global: { plugins: [pinia] } })
})

const messagesPath = '/api/customer-sessions/11/messages'
function messagePage(total, page) {
  const start = (page - 1) * 50
  return {
    list: Array.from({ length: Math.max(0, Math.min(50, total - start)) }, (_, index) => ({
      id: start + index + 1, session_id: session(11).sessionId, sender_type: 'user', content: `消息${start + index + 1}`
    })), total, page, page_size: 50
  }
}
function connectSocket() {
  list.myAgentId.value = 7
  list.setupAgentSocket()
  return sockets.at(-1).options
}
const liveMessage = (id, content = `实时消息${id}`) => ({ session_id: session(11).sessionId, message: { id, session_id: session(11).sessionId, sender_type: 'user', content } })

describe('客服消息分页与实时总数', () => {
  it('历史阅读不混入实时消息，重复事件只增加一次总数，翻页后仍去重', async () => {
    let total = 101
    http.get.mockImplementation(async (url, params) => url === messagesPath ? messagePage(total, params.page) : [])
    await list.selectSession(session(11))
    const socket = connectSocket()
    await list.changeMessagePage(1)
    total = 102
    socket.onNewMessage(liveMessage(102))
    socket.onNewMessage(liveMessage(102))
    await settle(wrapper)
    expect(list.messagePagination.total).toBe(102)
    expect(list.messagePagination.page).toBe(1)
    expect(list.messages.value.map(message => message.id)).toEqual(Array.from({ length: 50 }, (_, index) => index + 1))
    await list.changeMessagePage(3)
    socket.onNewMessage(liveMessage(102))
    await settle(wrapper)
    expect(list.messagePagination.total).toBe(102)
    expect(list.messages.value.map(message => message.id)).toEqual([101, 102])
  })

  it('第50条后发送第51条时增加总数并读取最新第二页，只显示新页回执', async () => {
    let total = 50
    http.get.mockImplementation(async (url, params) => url === messagesPath ? messagePage(total, params.page) : [])
    await list.selectSession(session(11))
    http.post.mockImplementationOnce(async () => {
      total = 51
      return { session_id: 11, message: { id: 51, session_id: session(11).sessionId, sender_type: 'agent', content: replyText }, delivery: { delivery_status: 'local' } }
    })
    draft.value = replyText
    await list.sendMessage()
    await settle(wrapper)
    expect(list.messagePagination.total).toBe(51)
    expect(list.messagePagination.page).toBe(2)
    expect(http.get).toHaveBeenCalledWith(messagesPath, { page: 2, page_size: 50 })
    expect(list.messages.value.map(message => message.id)).toEqual([51])
  })

  it.each(['无推送', '回执前推送', '回执后推送', '旧GET迟到'])('GET已计入第100条后发送回执不能制造第3页：%s', async timing => {
    let total = 99
    const sent = { id: 'reply-with-opaque-id', session_id: session(11).sessionId, sender_type: 'agent', content: replyText }
    const readPage = page => {
      const response = messagePage(total, page)
      response.list = response.list.map((row, index) => (page - 1) * 50 + index === 99 ? sent : row)
      return response
    }
    http.get.mockImplementation(async (url, params) => url === messagesPath ? readPage(params.page) : [])
    await list.selectSession(session(11))
    expect(list.messagePagination).toMatchObject({ total: 99, page: 2 })
    const socket = connectSocket()
    const visitedPages = []
    const stopWatching = watch(() => list.messagePagination.page, page => visitedPages.push(page), { flush: 'sync' })
    const pendingReply = Promise.withResolvers()
    const pendingHistory = Promise.withResolvers()
    http.post.mockReturnValueOnce(pendingReply.promise)
    draft.value = replyText
    const sending = list.sendMessage()
    total = 100
    await list.changeMessagePage(1)
    expect(list.messages.value.some(message => message.id === sent.id)).toBe(false)
    expect(list.messagePagination.total).toBe(100)
    let loadingHistory
    if (timing === '旧GET迟到') {
      http.get.mockImplementationOnce(() => pendingHistory.promise)
      loadingHistory = list.changeMessagePage(1)
    }
    if (timing === '回执前推送') socket.onNewMessage({ session_id: session(11).sessionId, message: sent })
    pendingReply.resolve({ session_id: 11, message: sent, delivery: { delivery_status: 'delivered' } })
    await sending
    if (timing === '回执后推送') socket.onNewMessage({ session_id: session(11).sessionId, message: sent })
    if (loadingHistory) {
      pendingHistory.resolve(readPage(1))
      await loadingHistory
    }
    await settle(wrapper)
    stopWatching()
    expect(list.messagePagination).toMatchObject({ total: 100, page: 2 })
    expect(visitedPages).not.toContain(3)
    expect(http.get.mock.calls.filter(([url]) => url === messagesPath).map(([, params]) => params.page)).not.toContain(3)
    expect(list.messages.value.map(message => message.id)).toEqual(readPage(2).list.map(message => message.id))
    expect(wrapper.findAll('p').filter(message => message.text() === replyText)).toHaveLength(1)
  })

  it.each(['GET先返回', 'GET晚于新推送'])('第100条已进入GET计数时仍保留独立第101条，不用计数增长吞掉并发消息：%s', async timing => {
    let total = 99
    const sent = { id: 'reply-z', session_id: session(11).sessionId, sender_type: 'agent', content: replyText }
    const incoming = { id: 'incoming-a', session_id: session(11).sessionId, sender_type: 'user', content: '独立新消息' }
    const readPage = (count, page) => {
      const response = messagePage(count, page)
      response.list = response.list.map((row, index) => {
        const position = (page - 1) * 50 + index + 1
        return position === 100 ? sent : position === 101 ? incoming : row
      })
      return response
    }
    http.get.mockImplementation(async (url, params) => url === messagesPath ? readPage(total, params.page) : [])
    await list.selectSession(session(11))
    const socket = connectSocket()
    const pendingReply = Promise.withResolvers()
    const pendingHistory = Promise.withResolvers()
    http.post.mockReturnValueOnce(pendingReply.promise)
    draft.value = replyText
    const sending = list.sendMessage()
    total = 100
    if (timing === 'GET晚于新推送') http.get.mockImplementationOnce(() => pendingHistory.promise)
    const loadingHistory = list.changeMessagePage(1)
    if (timing === 'GET先返回') await loadingHistory
    total = 101
    socket.onNewMessage({ session_id: session(11).sessionId, message: incoming })
    if (timing === 'GET晚于新推送') {
      pendingHistory.resolve(readPage(100, 1))
      await loadingHistory
    }
    pendingReply.resolve({ session_id: 11, message: sent, delivery: { delivery_status: 'delivered' } })
    await sending
    socket.onNewMessage({ session_id: session(11).sessionId, message: sent })
    socket.onNewMessage({ session_id: session(11).sessionId, message: incoming })
    await settle(wrapper)
    expect(list.messagePagination).toMatchObject({ total: 101, page: 3 })
    expect(list.messages.value.map(message => message.id)).toEqual([incoming.id])
    await list.changeMessagePage(2)
    expect(list.messages.value.map(message => message.id)).toEqual(readPage(101, 2).list.map(message => message.id))
    expect(wrapper.findAll('p').filter(message => message.text() === replyText)).toHaveLength(1)
    await list.changeMessagePage(3)
    expect(list.messages.value.map(message => message.id)).toEqual([incoming.id])
    expect(list.messagePagination.total).toBe(101)
  })

  it('核对尾页请求开始后新推送到达，旧计数响应不能吃掉新消息', async () => {
    let total = 99
    const sent = { id: 'opaque-reply', session_id: session(11).sessionId, sender_type: 'agent', content: replyText }
    const incoming = { id: 'opaque-visitor', session_id: session(11).sessionId, sender_type: 'user', content: '核对期间新消息' }
    const readPage = (count, page) => {
      const response = messagePage(count, page)
      response.list = response.list.map((row, index) => {
        const position = (page - 1) * 50 + index + 1
        return position === 100 ? sent : position === 101 ? incoming : row
      })
      return response
    }
    http.get.mockImplementation(async (url, params) => url === messagesPath ? readPage(total, params.page) : [])
    await list.selectSession(session(11))
    const socket = connectSocket()
    const pendingReply = Promise.withResolvers()
    const pendingRead = Promise.withResolvers()
    http.post.mockReturnValueOnce(pendingReply.promise)
    draft.value = replyText
    const sending = list.sendMessage()
    total = 100
    await list.changeMessagePage(1)
    http.get.mockReturnValueOnce(pendingRead.promise)
    pendingReply.resolve({ session_id: 11, message: sent, delivery: { delivery_status: 'delivered' } })
    await settle(wrapper)
    total = 101
    const receiving = socket.onNewMessage({ session_id: session(11).sessionId, message: incoming })
    pendingRead.resolve(readPage(100, 2))
    await Promise.all([sending, receiving])
    await settle(wrapper)
    expect(list.messagePagination).toMatchObject({ total: 101, page: 3 })
    expect(list.messages.value.map(message => message.id)).toEqual([incoming.id])
    await list.changeMessagePage(2)
    expect(list.messages.value.filter(message => message.id === sent.id)).toHaveLength(1)
    expect(list.messagePagination.total).toBe(101)
  })

  it.each(['重新核对成功', '重新核对失败'])('普通GET先读到第101条时，迟到的第100条核对不能回退总数或移除第三页：%s', async outcome => {
    let total = 99
    const sent = { id: 'read-race-reply', session_id: session(11).sessionId, sender_type: 'agent', content: replyText }
    const incoming = { id: 'read-race-incoming', session_id: session(11).sessionId, sender_type: 'user', content: '尚未推送的新消息' }
    const readPage = (count, page) => {
      const response = messagePage(count, page)
      response.list = response.list.map((row, index) => {
        const position = (page - 1) * 50 + index + 1
        return position === 100 ? sent : position === 101 ? incoming : row
      })
      return response
    }
    http.get.mockImplementation(async (url, params) => url === messagesPath ? readPage(total, params.page) : [])
    await list.selectSession(session(11))
    const pendingReply = Promise.withResolvers()
    const pendingReconciliation = Promise.withResolvers()
    http.post.mockReturnValueOnce(pendingReply.promise)
    draft.value = replyText
    const sending = list.sendMessage()
    total = 100
    await list.changeMessagePage(1)
    http.get.mockReturnValueOnce(pendingReconciliation.promise)
    pendingReply.resolve({ session_id: 11, message: sent, delivery: { delivery_status: 'delivered' } })
    await settle(wrapper)
    expect(http.get).toHaveBeenLastCalledWith(messagesPath, { page: 2, page_size: 50 })
    total = 101
    await list.changeMessagePage(2)
    expect(list.messagePagination).toMatchObject({ total: 101, page: 2 })
    expect(list.messages.value.filter(message => message.id === sent.id)).toHaveLength(1)
    const observedTotals = []
    const stopWatching = watch(() => list.messagePagination.total, count => observedTotals.push(count), { flush: 'sync' })
    if (outcome === '重新核对失败') http.get.mockRejectedValueOnce(new Error('后续读取失败'))
    pendingReconciliation.resolve(readPage(100, 2))
    await sending
    await settle(wrapper)
    stopWatching()
    expect(list.messagePagination).toMatchObject({ total: 101, page: 3 })
    expect(observedTotals).not.toContain(100)
    expect(list.messages.value.map(message => message.id)).toEqual([incoming.id])
    expect(feedback.warning).not.toHaveBeenCalledWith('sessionReply.unknown')
    if (outcome === '重新核对失败') expect(feedback.error).toHaveBeenCalledWith('加载会话消息失败')
    await list.changeMessagePage(2)
    expect(list.messages.value.map(message => message.id)).toEqual(readPage(101, 2).list.map(message => message.id))
    expect(list.messagePagination.total).toBe(101)
    expect(http.post).toHaveBeenCalledTimes(1)
  })

  it('发送已送达后核对读取失败只报加载错误，不把已送达回执改成未知', async () => {
    let total = 99
    const sent = { id: 'confirmed-reply', session_id: session(11).sessionId, sender_type: 'agent', content: replyText }
    http.get.mockImplementation(async (url, params) => {
      if (url !== messagesPath) return []
      const response = messagePage(total, params.page)
      if (total === 100 && params.page === 2) response.list[49] = sent
      return response
    })
    await list.selectSession(session(11))
    const pendingReply = Promise.withResolvers()
    http.post.mockReturnValueOnce(pendingReply.promise)
    draft.value = replyText
    const sending = list.sendMessage()
    total = 100
    await list.changeMessagePage(1)
    http.get.mockRejectedValueOnce(new Error('读取失败'))
    pendingReply.resolve({ session_id: 11, message: sent, delivery: { delivery_status: 'delivered' } })
    await sending
    await settle(wrapper)
    expect(feedback.success).toHaveBeenCalledWith('sessionReply.delivered')
    expect(feedback.warning).not.toHaveBeenCalledWith('sessionReply.unknown')
    expect(feedback.error).toHaveBeenCalledWith('加载会话消息失败')
    expect(list.messagePagination.total).toBe(100)
    await list.changeMessagePage(2)
    expect(list.messages.value.map(message => message.id)).toEqual([...Array.from({ length: 49 }, (_, index) => index + 51), sent.id])
    expect(http.post).toHaveBeenCalledTimes(1)
  })

  it('旧分页响应晚于实时事件返回时不回退总数，也不把新消息塞进旧页', async () => {
    http.get.mockImplementation(async (url, params) => url === messagesPath ? messagePage(50, params.page) : [])
    await list.selectSession(session(11))
    const socket = connectSocket()
    const pending = Promise.withResolvers()
    http.get.mockImplementationOnce(() => pending.promise)
    const loading = list.changeMessagePage(1)
    socket.onNewMessage(liveMessage(51))
    pending.resolve(messagePage(50, 1))
    await loading
    await settle(wrapper)
    expect(list.messagePagination.total).toBe(51)
    expect(list.messages.value.map(message => message.id)).toEqual(Array.from({ length: 50 }, (_, index) => index + 1))
  })

  it('首次历史加载期间新消息跨过第50条边界，仍追到最新第二页且只计一次', async () => {
    const pending = Promise.withResolvers()
    let total = 50
    http.get.mockImplementation(async (url, params) => url === messagesPath ? messagePage(total, params.page) : [])
    http.get.mockImplementationOnce(() => pending.promise)
    const socket = connectSocket()
    const selecting = list.selectSession(session(11))
    total = 51
    socket.onNewMessage(liveMessage(51))
    socket.onNewMessage(liveMessage(51))
    pending.resolve(messagePage(50, 1))
    await selecting
    await settle(wrapper)
    expect(list.messagePagination.total).toBe(51)
    expect(list.messagePagination.page).toBe(2)
    expect(list.messages.value.map(message => message.id)).toEqual([51])
  })

  it('实时事件先于发送回执到达时按相同消息ID只计一次，仍打开最新页', async () => {
    let total = 50
    http.get.mockImplementation(async (url, params) => url === messagesPath ? messagePage(total, params.page) : [])
    await list.selectSession(session(11))
    const socket = connectSocket()
    const pending = Promise.withResolvers()
    http.post.mockReturnValueOnce(pending.promise)
    draft.value = replyText
    const sending = list.sendMessage()
    total = 51
    socket.onNewMessage(liveMessage(51, replyText))
    pending.resolve({ session_id: 11, message: { ...liveMessage(51).message, sender_type: 'agent', content: replyText }, delivery: { delivery_status: 'delivered' } })
    await sending
    await settle(wrapper)
    expect(list.messagePagination.total).toBe(51)
    expect(list.messagePagination.page).toBe(2)
    expect(list.messages.value.map(message => message.id)).toEqual([51])
  })

  it('看过的历史消息重复事件不能追加到最新页或增加总数', async () => {
    http.get.mockImplementation(async (url, params) => url === messagesPath ? messagePage(101, params.page) : [])
    await list.selectSession(session(11))
    const socket = connectSocket()
    await list.changeMessagePage(1)
    await list.changeMessagePage(3)
    socket.onNewMessage(liveMessage(10, '重复的旧消息'))
    await settle(wrapper)
    expect(list.messagePagination.total).toBe(101)
    expect(list.messages.value.map(message => message.id)).toEqual([101])
    await list.changeMessagePage(3)
    expect(list.messages.value.map(message => message.id)).toEqual([101])
  })

  it('历史页内重复事件不会在随后打开最新页时挤掉该页原有消息', async () => {
    http.get.mockImplementation(async (url, params) => url === messagesPath ? messagePage(101, params.page) : [])
    await list.selectSession(session(11))
    const socket = connectSocket()
    await list.changeMessagePage(1)
    socket.onNewMessage(liveMessage(10, '重复历史消息'))
    await list.changeMessagePage(3)
    await settle(wrapper)
    expect(list.messagePagination.total).toBe(101)
    expect(list.messages.value.map(message => message.id)).toEqual([101])
  })

  it('租户切换使在途发送、旧分页及旧socket失效，不恢复旧草稿和总数', async () => {
    http.get.mockImplementation(async (url, params) => url === messagesPath ? messagePage(1, params.page) : [])
    await list.selectSession(session(11))
    const socket = connectSocket()
    const pendingPage = Promise.withResolvers()
    const pendingReply = Promise.withResolvers()
    http.get.mockImplementationOnce(() => pendingPage.promise)
    const loading = list.changeMessagePage(1)
    http.post.mockReturnValueOnce(pendingReply.promise)
    draft.value = replyText
    const sending = list.sendMessage()
    userStore.setUserInfo({ id: 'agent-b', tenant_id: 2 })
    await settle(wrapper)
    expect(list.currentSession.value).toBe(null)
    expect(sockets[0].closed).toBe(true)
    await list.selectSession(session(11))
    socket.onNewMessage(liveMessage(92, '旧租户实时消息'))
    pendingPage.resolve(messagePage(99, 1))
    pendingReply.resolve(replyResponse('delivered'))
    await Promise.all([loading, sending])
    await settle(wrapper)
    expect(list.messagePagination.total).toBe(1)
    expect(list.messages.value.map(message => message.id)).toEqual([1])
    expect(draft.value).toBe('')
    expect(feedback.success).not.toHaveBeenCalled()
  })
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
