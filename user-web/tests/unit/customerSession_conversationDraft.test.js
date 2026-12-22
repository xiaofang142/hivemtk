import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage, ElMessageBox, ElPagination, ElSelect } from 'element-plus'
import { createPinia } from 'pinia'
import { settle } from './settle-helper'
import i18n from '@/i18n'
import List from '@/views/customerSession/List.vue'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
const route = vi.hoisted(() => ({ query: {} }))
vi.mock('@/utils/request', () => ({ http }))
vi.mock('vue-router', () => ({ useRoute: () => route, useRouter: () => ({ push: vi.fn() }) }))
vi.mock('@/stores/channelCatalog', () => ({
  useChannelCatalogStore: () => ({ ensure: vi.fn(), channelLabel: channel => channel })
}))

const session = (id, status = 'human_handling') => ({
  id, session_id: `session-${id}`, user_name: `客户${id}`, user_id: `user-${id}`,
  status, handler_type: status === 'ai_handling' ? 'ai' : 'human'
})
const firstPage = { list: [session(1), session(2), session(3, 'resolved'), session(4, 'ai_handling'), ...Array.from({ length: 16 }, (_, index) => session(index + 5))], total: 41, page: 1, page_size: 20 }
const reply = { id: 11, session_id: 'session-1', sender_type: 'agent', content: '甲的答复', sender_name: '客服甲' }
const deliveredReply = { session_id: 1, message: reply, delivery: { delivery_status: 'delivered' } }
const getSessions = '/api/customer-sessions'
const getMessages = '/api/customer-sessions/1/messages'
let wrapper
let previousLocale

beforeEach(() => {
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  route.query = {}
  http.get.mockReset().mockImplementation(async (url, params) => {
    if (url === getSessions) return firstPage
    if (url === '/api/ai-suggestions' && params.session_id === 'session-1') {
      return [{ id: 27, session_id: 'session-1', suggestion: '甲的建议', is_used: false }]
    }
    return []
  })
  http.post.mockReset()
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
})

afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
  i18n.global.locale.value = previousLocale
})

async function openPage() {
  wrapper = mount(List, {
    global: { plugins: [createPinia(), ElementPlus, i18n], stubs: { CustomerProfilePanel: true, BlacklistDialog: true } }
  })
  await settle(wrapper)
}

async function selectCustomer(index) {
  await wrapper.findAll('.session-item')[index].trigger('click')
  await settle(wrapper)
}

const draft = () => wrapper.get('.input-area textarea')
const send = () => draft().trigger('keydown.enter', { ctrlKey: true })
const adopt = () => wrapper.get('.ai-suggestion-item').trigger('click')

describe('客服会话草稿与消息归属', () => {
  it('切换客户后快捷键不能把甲的草稿发给乙，返回甲恢复原文', async () => {
    await openPage()
    await selectCustomer(0)
    await draft().setValue(' 只给甲 ')
    await selectCustomer(1)
    await send()
    expect(http.post).not.toHaveBeenCalled()
    expect(draft().element.value).toBe('')
    await draft().setValue('只给乙')
    await selectCustomer(0)
    expect(draft().element.value).toBe(' 只给甲 ')
  })

  it('甲发送失败时不覆盖乙的草稿，回到甲后可以修改并重试', async () => {
    const pending = Promise.withResolvers()
    http.post.mockReturnValueOnce(pending.promise).mockResolvedValueOnce(deliveredReply)
    await openPage()
    await selectCustomer(0)
    await draft().setValue(' 甲的答复 ')
    await send()
    await selectCustomer(1)
    await draft().setValue('乙的答复')
    pending.reject(Object.assign(new Error('失败'), { status: 400 }))
    await settle(wrapper)
    expect(draft().element.value).toBe('乙的答复')
    await selectCustomer(0)
    expect(draft().element.value).toBe(' 甲的答复 ')
    await send()
    await settle(wrapper)
    expect(http.post).toHaveBeenLastCalledWith(getMessages, expect.objectContaining({ content: '甲的答复' }))
    expect(draft().element.value).toBe('')
    expect(wrapper.get('.message.mine').text()).toContain('客服甲')
  })

  it('发送中再次按快捷键只发一次，成功仅清除本次提交的版本', async () => {
    const pending = Promise.withResolvers()
    http.post.mockReturnValue(pending.promise)
    await openPage()
    await selectCustomer(0)
    await draft().setValue('甲的答复')
    await send()
    await draft().setValue('新的输入')
    await send()
    expect(http.post).toHaveBeenCalledTimes(1)
    pending.resolve(deliveredReply)
    await settle(wrapper)
    expect(draft().element.value).toBe('新的输入')
    expect(wrapper.get('.message.mine').text()).toContain('甲的答复')
  })

  it('采纳只写草稿，重复点击只标记一次，必须另行确认发送', async () => {
    const pending = Promise.withResolvers()
    http.post.mockReturnValue(pending.promise)
    await openPage()
    await selectCustomer(0)
    expect(wrapper.get('.ai-meta button').text()).not.toContain('并发送')
    await adopt()
    await adopt()
    pending.resolve(null)
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/ai-suggestions/27/use')
    expect(draft().element.value).toBe('甲的建议')
    expect(wrapper.get('.ai-meta').text()).toContain('已采纳')
  })

  it('采纳慢响应不能把甲的建议放入乙的输入框', async () => {
    const pending = Promise.withResolvers()
    http.post.mockReturnValueOnce(pending.promise)
    await openPage()
    await selectCustomer(0)
    await adopt()
    await selectCustomer(1)
    await draft().setValue('乙手写')
    pending.resolve(null)
    await settle(wrapper)
    expect(draft().element.value).toBe('乙手写')
    expect(ElMessage.success).not.toHaveBeenCalled()
  })

  it('采纳期间修改过的草稿优先于旧建议，采纳失败也保留草稿', async () => {
    const pending = Promise.withResolvers()
    http.post.mockRejectedValueOnce(new Error('采纳失败')).mockReturnValueOnce(pending.promise)
    await openPage()
    await selectCustomer(0)
    await draft().setValue('原文')
    await adopt()
    await settle(wrapper)
    expect(ElMessage.error).toHaveBeenCalledWith('采纳失败')
    expect(draft().element.value).toBe('原文')
    await adopt()
    await draft().setValue('手写修改')
    pending.resolve(null)
    await settle(wrapper)
    expect(draft().element.value).toBe('手写修改')
  })

  it('已解决和 AI 托管会话都不能人工发送', async () => {
    await openPage()
    await selectCustomer(2)
    expect(draft().element.disabled).toBe(true)
    await selectCustomer(3)
    expect(draft().element.disabled).toBe(true)
    expect(http.post).not.toHaveBeenCalled()
  })

  it('接管甲期间切到另一 AI 会话，不能替后者开启人工发送', async () => {
    const pending = Promise.withResolvers()
    http.get.mockResolvedValueOnce({ list: [session(1, 'ai_handling'), session(2, 'ai_handling')], total: 2, page: 1, page_size: 20 })
    http.post.mockReturnValueOnce(pending.promise)
    await openPage()
    await selectCustomer(0)
    await wrapper.get('.chat-header .header-actions button').trigger('click')
    expect(http.post).toHaveBeenCalledWith('/api/customer-sessions/1/switch-handler', expect.objectContaining({ handler_type: 'human' }))
    await selectCustomer(1)
    pending.resolve({ session_id: 1, handler_type: 'human' })
    await settle(wrapper)
    expect(draft().element.disabled).toBe(true)
    await selectCustomer(0)
    expect(draft().element.disabled).toBe(false)
  })

  it('结束甲的确认期间切换到乙会取消关闭，保留乙的输入', async () => {
    const confirmation = Promise.withResolvers()
    vi.spyOn(ElMessageBox, 'confirm').mockReturnValueOnce(confirmation.promise)
    http.post.mockResolvedValueOnce(null)
    await openPage()
    await selectCustomer(0)
    await wrapper.get('.chat-header .header-actions button:last-child').trigger('click')
    await selectCustomer(1)
    await draft().setValue('只给乙')
    confirmation.resolve('confirm')
    await settle(wrapper)
    expect(http.post).not.toHaveBeenCalled()
    expect(draft().element.value).toBe('只给乙')
  })

  it('进行中合并四个有效状态，过滤掉已结束会话且可以翻到下一页', async () => {
    await openPage()
    const waiting = Array.from({ length: 20 }, (_, index) => session(40 - index, 'waiting'))
    http.get.mockImplementation(async (url, params) => {
      if (url !== getSessions) return []
      const rows = [...waiting, session(20, 'pending'), session(19, 'ai_handling'), session(18), session(17, 'closed')]
      const matching = rows.filter(row => !params.status || row.status === params.status)
      const start = (params.page - 1) * params.page_size
      return { list: matching.slice(start, start + params.page_size), total: matching.length, ...params }
    })
    const list = wrapper.get('.session-list')
    list.getComponent(ElSelect).vm.$emit('update:modelValue', '__active__')
    await settle(wrapper)
    expect(list.findAll('.session-item')).toHaveLength(20)
    expect(list.getComponent(ElPagination).props('total')).toBe(23)
    list.getComponent(ElPagination).vm.$emit('current-change', 2)
    await settle(wrapper)
    expect(list.findAll('.name').map(row => row.text())).toEqual(['客户20', '客户19', '客户18'])
    expect(http.get.mock.calls.some(([, params]) => params?.status === '__active__')).toBe(false)
  })

  it('发送成功后迟到的同会话历史请求不能抹去回执', async () => {
    const pending = Promise.withResolvers()
    await openPage()
    const normalGet = http.get.getMockImplementation()
    http.get.mockImplementation((url, params) => url === getMessages ? pending.promise : normalGet(url, params))
    http.post.mockResolvedValueOnce(deliveredReply)
    await selectCustomer(0)
    await draft().setValue(reply.content)
    await send()
    await settle(wrapper)
    pending.resolve({ list: [{ id: 7, content: '历史内容', sender_type: 'user' }], total: 1 })
    await settle(wrapper)
    expect(wrapper.get('.messages').text()).toContain('历史内容')
    expect(wrapper.get('.messages').text()).toContain('甲的答复')
    expect(wrapper.findAll('.message')).toHaveLength(2)
  })

  it('服务端状态筛选重置页码，迟到的旧页不能替换结果或恢复发送目标', async () => {
    const pending = Promise.withResolvers()
    await openPage()
    await selectCustomer(0)
    await draft().setValue('私密内容')
    http.get.mockReturnValueOnce(pending.promise).mockResolvedValueOnce({ list: [session(8, 'closed')], total: 1, page: 1, page_size: 20 })
    wrapper.get('.session-list').getComponent(ElPagination).vm.$emit('current-change', 2)
    await settle(wrapper)
    expect(http.get).toHaveBeenCalledWith(getSessions, { page: 2, page_size: 20 })
    wrapper.get('.session-list').getComponent(ElSelect).vm.$emit('update:modelValue', 'closed')
    await settle(wrapper)
    expect(http.get).toHaveBeenLastCalledWith(getSessions, { page: 1, page_size: 20, status: 'closed' })
    pending.resolve({ list: Array.from({ length: 20 }, (_, index) => session(index + 21)), total: 41, page: 2, page_size: 20 })
    await settle(wrapper)
    expect(wrapper.get('.session-item').text()).toContain('客户8')
    expect(wrapper.find('.input-area').exists()).toBe(false)
  })

  it('深链宽查询被服务端截为 100 条后，按实际页长继续查找', async () => {
    route.query = { session_id: 'session-121' }
    const capped = Array.from({ length: 100 }, (_, index) => session(index + 1))
    const normalGet = http.get.getMockImplementation()
    http.get.mockImplementation(async (url, params) => {
      if (url !== getSessions) return normalGet(url, params)
      if (!params) return { ...firstPage, total: 121 }
      return { list: params.page === 1 ? capped : Array.from({ length: 21 }, (_, index) => session(index + 101)), total: 121, page: params.page, page_size: 100 }
    })
    await openPage()
    expect(http.get).toHaveBeenCalledWith(getSessions, { page: 2, page_size: 100 })
    expect(wrapper.get('.chat-header h3').text()).toBe('客户121')
  })

  it('历史消息按升序分页时打开最新页，切换客户后忽略前一个客户的旧页', async () => {
    const pending = Promise.withResolvers()
    const normalGet = http.get.getMockImplementation()
    http.get.mockImplementation((url, params) => {
      if (url !== getMessages) return normalGet(url, params)
      if (params?.page === 2) return pending.promise
      const content = params?.page === 3 ? '最新留言' : '初次留言'
      return Promise.resolve({ list: [{ id: 1, content, sender_type: 'user' }], total: 101, page_size: 50 })
    })
    await openPage()
    await selectCustomer(0)
    expect(wrapper.get('.messages').text()).toContain('最新留言')
    wrapper.get('.chat-area').getComponent(ElPagination).vm.$emit('current-change', 2)
    await settle(wrapper)
    expect(http.get).toHaveBeenCalledWith(getMessages, { page: 2, page_size: 50 })
    await selectCustomer(1)
    pending.resolve({ list: [reply], total: 101, page_size: 50 })
    await settle(wrapper)
    expect(wrapper.get('.messages').text()).not.toContain('甲的答复')
  })

  it('同会话快速翻页时迟到的旧页不能覆盖已选消息页', async () => {
    const pending = Promise.withResolvers()
    const normalGet = http.get.getMockImplementation()
    http.get.mockImplementation((url, params) => {
      if (url !== getMessages) return normalGet(url, params)
      if (params.page === 2) return pending.promise
      return Promise.resolve({ list: [{ id: params.page, content: `第${params.page}页留言`, sender_type: 'user' }], total: 101, page_size: 50 })
    })
    await openPage()
    await selectCustomer(0)
    const pagination = wrapper.get('.chat-area').getComponent(ElPagination)
    pagination.vm.$emit('current-change', 2)
    await settle(wrapper)
    pagination.vm.$emit('current-change', 1)
    await settle(wrapper)
    pending.resolve({ list: [{ id: 2, content: '过期第二页', sender_type: 'user' }], total: 101, page_size: 50 })
    await settle(wrapper)
    expect(pagination.props('currentPage')).toBe(1)
    expect(wrapper.get('.messages').text()).toContain('第1页留言')
    expect(wrapper.get('.messages').text()).not.toContain('过期第二页')
  })

  it('从历史页发送后返回最新页并保留回执，不混入旧页留言', async () => {
    const normalGet = http.get.getMockImplementation()
    http.get.mockImplementation((url, params) => {
      if (url !== getMessages) return normalGet(url, params)
      return Promise.resolve({ list: [{ id: params.page, content: `第${params.page}页留言`, sender_type: 'user' }], total: 101, page_size: 50 })
    })
    http.post.mockResolvedValueOnce(deliveredReply)
    await openPage()
    await selectCustomer(0)
    const pagination = wrapper.get('.chat-area').getComponent(ElPagination)
    pagination.vm.$emit('current-change', 1)
    await settle(wrapper)
    expect(wrapper.get('.messages').text()).toContain('第1页留言')
    await draft().setValue(reply.content)
    await send()
    await settle(wrapper)
    expect(pagination.props('currentPage')).toBe(3)
    expect(wrapper.get('.messages').text()).toContain('第3页留言')
    expect(wrapper.get('.messages').text()).toContain('甲的答复')
    expect(wrapper.get('.messages').text()).not.toContain('第1页留言')
    expect(http.post).toHaveBeenCalledTimes(1)
  })
})
