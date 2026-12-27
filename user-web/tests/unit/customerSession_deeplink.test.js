import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage, ElPagination, ElSelect } from 'element-plus'
import { reactive } from 'vue'
import { createPinia } from 'pinia'
import { settle, settleBody } from './settle-helper'

const http = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn(),
  delete: vi.fn()
}))

vi.mock('@/utils/request', () => ({ http: http, getRequestInstance: () => http, default: http }))

const sockets = vi.hoisted(() => [])
vi.mock('@/utils/agentSocket', () => ({
  default: class AgentSocketStub {
    constructor(agentId, agentName, options) {
      this.agentId = agentId
      this.options = options
      sockets.push(this)
    }
    connect() { this.connected = true }
    close() { this.closed = true }
  }
}))

const ctx = vi.hoisted(() => ({ query: {} }))
vi.mock('vue-router', () => ({
  useRoute: () => ({ query: ctx.query, path: '/customerSession/list' }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() })
}))

import i18n from '@/i18n'
import List from '@/views/customerSession/List.vue'

const NOW = new Date('2026-10-08T09:00:00+08:00').toISOString()

const row = (id, sessionId, userName, extra = {}) => ({
  id,
  session_id: sessionId,
  group_code: 'web',
  user_id: `u_${id}`,
  user_name: userName,
  status: 'human_handling',
  handler_type: 'human',
  last_message: '已经处理好了',
  last_message_at: NOW,
  created_at: NOW,
  message_count: 4,
  unread_count: 0,
  tags: [],
  ...extra
})

const DAILY_PAGE = Array.from({ length: 20 }, (_, i) => row(40 + i, `sess_recent_${i}`, `近期客户${i}`))
const OLD_HIT = row(310, 'sess_old_9', '差评客户癸')
const HISTORY = [
  ...DAILY_PAGE,
  ...Array.from({ length: 154 }, (_, index) => row(100 + index, `history_${index}`, `历史客户${index}`)),
  OLD_HIT
]

const MESSAGES = [
  { id: 1, sender_type: 'user', sender_name: '差评客户癸', content: '响应太慢', created_at: NOW },
  { id: 2, sender_type: 'agent', sender_name: '坐席乙', content: '已加急处理', created_at: NOW }
]

function sessionPage(rows, { page = 1, page_size = 20, status } = {}) {
  const matching = status ? rows.filter(session => session.status === status) : rows
  const size = Math.min(page_size, 100)
  return { list: matching.slice((page - 1) * size, page * size), total: matching.length, page, page_size: size }
}

function stubEndpoints(rows = HISTORY, { readPage, readAgent } = {}) {
  http.get.mockImplementation(async (url, params) => {
    if (url === '/api/customer-sessions') {
      return readPage ? readPage(params ?? {}) : sessionPage(rows, params)
    }
    if (url.startsWith('/api/customer-sessions/') && url.endsWith('/messages')) {
      return Promise.resolve({ list: MESSAGES, total: MESSAGES.length })
    }
    if (url === '/api/session-tags') return Promise.resolve([])
    if (url === '/api/quick-replies' || url === '/api/quick-replies/categories') return Promise.resolve([])
    if (url === '/api/ai-suggestions') return Promise.resolve([])
    if (url.startsWith('/api/customer-360/stats')) return Promise.resolve({ messageCount: 4, sessionCount: 2, aiReplyCount: 1 })
    if (url.startsWith('/api/customer-360/tags')) return Promise.resolve([])
    if (url === '/api/agents/me') return readAgent ? readAgent() : { agent_id: 17, status: 'online' }
    if (url === '/api/agents/online') return [{ agent_id: 88, status: 'busy' }]
    if (url === '/api/customer-sessions/blacklist') return Promise.resolve([])
    return Promise.reject(new Error(`不该再请求 ${url}`))
  })
}

const mounted = []

async function mountPage() {
  const wrapper = mount(List, {
    attachTo: document.body,
    global: {
      plugins: [createPinia(), ElementPlus, i18n],
      stubs: { CustomerProfilePanel: true, BlacklistDialog: true }
    }
  })
  mounted.push(wrapper)
  await settle(wrapper)
  return wrapper
}

const activeItems = (wrapper) => wrapper.findAll('.session-item.active')
const sessionRows = (wrapper) => wrapper.findAll('.session-item')
const warningToasts = () =>
  Array.from(document.querySelectorAll('.el-message--warning')).map((n) => n.textContent.trim())
const sessionRequests = () => http.get.mock.calls.filter(([url]) => url === '/api/customer-sessions')
const pagination = wrapper => wrapper.get('.session-list').getComponent(ElPagination)
const statusFilter = wrapper => wrapper.get('.session-list').getComponent(ElSelect)

async function filterBy(wrapper, status) {
  statusFilter(wrapper).vm.$emit('update:modelValue', status)
  await settle(wrapper)
}

async function goToPage(wrapper, page) {
  pagination(wrapper).vm.$emit('current-change', page)
  await settle(wrapper)
}

const pinWarningToast = () => {
  const real = ElMessage.warning
  const spy = vi.spyOn(ElMessage, 'warning').mockImplementation((arg) =>
    real(typeof arg === 'string' ? { message: arg, duration: 0 } : { ...arg, duration: 0 })
  )
  return () => spy.mockRestore()
}

beforeEach(() => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  ctx.query = reactive({})
  sockets.length = 0
})

afterEach(() => {
  while (mounted.length) {
    try {
      mounted.pop().unmount()
    } catch {
      continue
    }
  }
  ElMessage.closeAll()
  document.body.replaceChildren()
})

describe('深链命中日常那一页：直接选中，不额外捞宽列表', () => {
  it('选中的是那一条会话，且聊天栏打开的也是它', async () => {
    ctx.query = { session_id: 'sess_recent_3' }
    stubEndpoints()
    const wrapper = await mountPage()

    const active = activeItems(wrapper)
    expect(active.length).toBe(1)
    expect(active[0].find('.name').text()).toBe('近期客户3')
    expect(wrapper.find('.chat-header h3').text()).toBe('近期客户3')
    expect(http.get).toHaveBeenCalledWith('/api/customer-sessions/43/messages', { page: 1, page_size: 50 })
  })

  it('命中首页时不该多发一次宽列表请求（日常路径不许被这个入口带跑）', async () => {
    ctx.query = { session_id: 'sess_recent_3' }
    stubEndpoints()
    await mountPage()
    expect(sessionRequests().length).toBe(1)
    expect(sessionRequests()[0][1]).toBeUndefined()
    expect(warningToasts()).toEqual([])
  })

  it('深链写成数字主键也要命中（两种口径同源）', async () => {
    ctx.query = { session_id: '42' }
    stubEndpoints()
    const wrapper = await mountPage()
    const active = activeItems(wrapper)
    expect(active.length).toBe(1)
    expect(active[0].find('.name').text()).toBe('近期客户2')
  })
})

describe('跨页会话深链', () => {
  it('遵守每页 100 条上限，命中第 175 条时显示日常第 9 页并选中对应客户', async () => {
    ctx.query = { session_id: 'sess_old_9' }
    stubEndpoints()
    const wrapper = await mountPage()

    expect(sessionRequests().map(([, params]) => params)).toEqual([
      undefined, { page: 1, page_size: 100 }, { page: 2, page_size: 100 }
    ])
    expect(pagination(wrapper).props()).toMatchObject({ currentPage: 9, pageSize: 20, total: 175 })
    expect(sessionRows(wrapper)).toHaveLength(15)

    const active = activeItems(wrapper)
    expect(active.length).toBe(1)
    expect(active[0].find('.name').text()).toBe('差评客户癸')
    expect(wrapper.find('.chat-header h3').text()).toBe('差评客户癸')
    expect(http.get).toHaveBeenCalledWith('/api/customer-sessions/310/messages', { page: 1, page_size: 50 })
    expect(sessionRows(wrapper).map((n) => n.find('.name').text())).toContain('差评客户癸')
    expect(warningToasts()).toEqual([])
  })

  it('遍历成功仍未命中才提示找不到，并保留原来的首页', async () => {
    ctx.query = { session_id: 'sess_nowhere' }
    stubEndpoints()
    const unpinWarning = pinWarningToast()
    try {
      const wrapper = await mountPage()
      await settleBody()
      expect(sessionRequests().length).toBe(3)
      expect(sessionRows(wrapper)).toHaveLength(20)
      expect(pagination(wrapper).props('currentPage')).toBe(1)
      expect(activeItems(wrapper).length).toBe(0)
      expect(wrapper.find('.chat-header').exists()).toBe(false)
      const toasts = warningToasts()
      expect(toasts.length).toBe(1)
      expect(toasts[0]).toContain('sess_nowhere')
    } finally {
      unpinWarning()
    }
  })

  it('扫描失败保留日常页，展示可重试的错误，不谎报未找到', async () => {
    ctx.query.session_id = OLD_HIT.session_id
    let failed = true
    stubEndpoints(HISTORY, { readPage(params) {
      if (params.page === 2 && failed) throw new Error('offline')
      return sessionPage(HISTORY, params)
    } })
    const wrapper = await mountPage()
    await settleBody()
    expect(warningToasts()).toEqual([])
    expect(sessionRows(wrapper)).toHaveLength(20)
    expect(wrapper.get('.session-list').text()).toContain('加载会话失败')
    failed = false
    await wrapper.get('.session-list .session-retry').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.chat-header h3').text()).toBe(OLD_HIT.user_name)
  })

  it('手选会话优先于尚在扫描的深链', async () => {
    ctx.query.session_id = OLD_HIT.session_id
    const slowPage = Promise.withResolvers()
    stubEndpoints(HISTORY, { readPage: params => params.page_size > 20 ? slowPage.promise : sessionPage(HISTORY, params) })
    const wrapper = await mountPage()
    await wrapper.get('.session-item').trigger('click')
    await settle(wrapper)
    slowPage.resolve(sessionPage(HISTORY, { page: 1, page_size: 100 }))
    await settle(wrapper)
    await settleBody()
    expect(sessionRequests()).toHaveLength(2)
    expect(warningToasts()).toEqual([])
    expect(wrapper.get('.chat-header h3').text()).toBe('近期客户0')
    expect(activeItems(wrapper)).toHaveLength(1)
  })

  it('同页切换深链后旧请求的失败不能移除新目标或报错', async () => {
    const slowPage = Promise.withResolvers()
    ctx.query.session_id = OLD_HIT.session_id
    stubEndpoints(HISTORY, { readPage: params => params.page_size > 20 ? slowPage.promise : sessionPage(HISTORY, params) })
    const wrapper = await mountPage()
    ctx.query.session_id = 'sess_recent_3'
    await settle(wrapper)
    slowPage.reject(new Error('late'))
    await settle(wrapper)
    await settleBody()
    expect(wrapper.get('.chat-header h3').text()).toBe('近期客户3')
    expect(wrapper.find('.session-retry').exists()).toBe(false)
    expect(warningToasts()).toEqual([])
  })

  it('业务会话号和另一行主键冲突时，定位业务号对应的客户', async () => {
    ctx.query.session_id = '42'
    stubEndpoints([...HISTORY, row(311, '42', '业务号客户')])
    const wrapper = await mountPage()
    expect(wrapper.get('.chat-header h3').text()).toBe('业务号客户')
    expect(http.get.mock.calls.some(([url]) => url === '/api/customer-sessions/42/messages')).toBe(false)
  })

  it('从已筛选的列表切换到新深链，只重读一次全部会话首页', async () => {
    stubEndpoints(QUEUE)
    const wrapper = await mountPage()
    await filterBy(wrapper, 'closed')
    ctx.query.session_id = 'sess_175'
    await settle(wrapper)
    expect(wrapper.get('.chat-header h3').text()).toBe('waiting-175')
    expect(statusFilter(wrapper).text()).toContain('全部')
    expect(sessionRequests()).toHaveLength(3)
  })
})

describe('没有深链参数时保持原样', () => {
  it('只取日常一页、无选中项、无提示', async () => {
    stubEndpoints()
    const wrapper = await mountPage()
    expect(sessionRequests().length).toBe(1)
    expect(sessionRequests()[0][1]).toBeUndefined()
    expect(activeItems(wrapper).length).toBe(0)
    expect(warningToasts()).toEqual([])
    expect(wrapper.text()).toContain('请从左侧选择会话')
  })
})

const byStatus = (count, status, firstId) => Array.from({ length: count }, (_, index) => {
  const id = firstId - index
  return row(id, `sess_${id}`, `${status}-${id}`, { status })
})
const QUEUE = [
  ...byStatus(16, 'waiting', 175), ...byStatus(26, 'ai_handling', 159),
  ...byStatus(87, 'waiting', 133), ...byStatus(46, 'closed', 46)
]

describe('会话状态筛选与分页', () => {
  it('全部回显明确，等待、AI 处理、已关闭按服务端总数翻页，筛选重置页码', async () => {
    stubEndpoints(QUEUE)
    const wrapper = await mountPage()
    expect(statusFilter(wrapper).text()).toContain('全部')
    expect(pagination(wrapper).props('total')).toBe(175)
    await filterBy(wrapper, 'waiting')
    expect(sessionRequests().at(-1)[1]).toEqual({ status: 'waiting', page: 1, page_size: 20 })
    expect(pagination(wrapper).props('total')).toBe(103)
    expect(sessionRows(wrapper)).toHaveLength(20)
    await goToPage(wrapper, 6)
    expect(sessionRows(wrapper).map(item => item.get('.name').text())).toEqual(['waiting-49', 'waiting-48', 'waiting-47'])
    await filterBy(wrapper, 'ai_handling')
    expect(pagination(wrapper).props()).toMatchObject({ currentPage: 1, total: 26 })
    expect(sessionRows(wrapper)).toHaveLength(20)
    await filterBy(wrapper, 'closed')
    expect(pagination(wrapper).props('total')).toBe(46)
    expect(wrapper.get('.session-item .name').text()).toBe('closed-46')
    await filterBy(wrapper, '__all__')
    expect(statusFilter(wrapper).text()).toContain('全部')
    expect(pagination(wrapper).props('total')).toBe(175)
    expect(sessionRequests().at(-1)[1]?.status).toBeUndefined()
  })

  it('进行中按优先级、末次消息和主键合并四种状态，跨 100 条仍可到尾页', async () => {
    const rows = [
      ...QUEUE,
      row(176, 'pending', '无消息待处理', { status: 'pending', last_message_at: null }),
      row(177, 'manual', '加急人工', { priority: 2 }),
      row(178, 'resolved', '已解决客户', { status: 'resolved', priority: 3 })
    ]
    stubEndpoints(rows)
    const wrapper = await mountPage()
    await filterBy(wrapper, '__active__')
    expect(pagination(wrapper).props('total')).toBe(131)
    expect(wrapper.get('.session-item .name').text()).toBe('加急人工')
    expect(sessionRows(wrapper)[17].get('.name').text()).toBe('ai_handling-159')
    await goToPage(wrapper, 7)
    expect(sessionRows(wrapper)).toHaveLength(11)
    expect(sessionRows(wrapper).at(-1).get('.name').text()).toBe('无消息待处理')
    expect(sessionRequests().some(([, params]) => params?.page_size > 100 || params?.status === '__active__')).toBe(false)
  })

  it('切页后清除原会话，旧页迟到不能覆盖新筛选或恢复原客户', async () => {
    const slowPage = Promise.withResolvers()
    stubEndpoints(QUEUE, { readPage: params => params.page === 2 ? slowPage.promise : sessionPage(QUEUE, params) })
    const wrapper = await mountPage()
    await wrapper.get('.session-item').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.chat-header h3').text()).toBe('waiting-175')
    await goToPage(wrapper, 2)
    expect(wrapper.find('.chat-header').exists()).toBe(false)
    expect(wrapper.get('.session-list').text()).not.toContain('暂无会话')
    await filterBy(wrapper, 'closed')
    slowPage.resolve(sessionPage(QUEUE, { page: 2 }))
    await settle(wrapper)
    expect(wrapper.get('.session-item .name').text()).toBe('closed-46')
    expect(pagination(wrapper).props()).toMatchObject({ currentPage: 1, total: 46 })
    expect(wrapper.find('.chat-header').exists()).toBe(false)
  })

  it('切页后再选客户，不能把前一位客户的输入带入新会话，返回原会话仍可继续', async () => {
    stubEndpoints(QUEUE)
    const wrapper = await mountPage()
    await wrapper.get('.session-item').trigger('click')
    await settle(wrapper)
    await wrapper.get('.input-area textarea').setValue('仅限客户 175')
    await goToPage(wrapper, 2)
    await wrapper.get('.session-item').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.input-area textarea').element.value).toBe('')
    await goToPage(wrapper, 1)
    await wrapper.get('.session-item').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.input-area textarea').element.value).toBe('仅限客户 175')
  })

  it('等待队列末页最后一条被关闭后回到有效页，清除旧选中并刷新总数', async () => {
    const rows = byStatus(21, 'waiting', 21)
    stubEndpoints(rows)
    const wrapper = await mountPage()
    await filterBy(wrapper, 'waiting')
    await goToPage(wrapper, 2)
    await wrapper.get('.session-item').trigger('click')
    await settle(wrapper)
    rows[20].status = 'closed'
    sockets[0].options.onSessionUpdate({ session_id: 'sess_1', status: 'closed' })
    await settle(wrapper)
    expect(pagination(wrapper).props()).toMatchObject({ currentPage: 1, total: 20 })
    expect(sessionRows(wrapper)).toHaveLength(20)
    expect(wrapper.find('.chat-header').exists()).toBe(false)
  })

  it('进行中任一状态失败时拒绝展示部分结果，重试恢复完整队列', async () => {
    let failed = true
    stubEndpoints(QUEUE, { readPage(params) {
      if (failed && params.status === 'waiting') throw new Error('offline')
      return sessionPage(QUEUE, params)
    } })
    const wrapper = await mountPage()
    await filterBy(wrapper, '__active__')
    expect(sessionRows(wrapper)).toHaveLength(0)
    expect(wrapper.get('.session-list').text()).toContain('加载会话失败')
    expect(wrapper.get('.session-list').text()).not.toContain('暂无会话')
    failed = false
    await wrapper.get('.session-list .session-retry').trigger('click')
    await settle(wrapper)
    expect(pagination(wrapper).props('total')).toBe(129)
    expect(sessionRows(wrapper)).toHaveLength(20)
  })

  it.each([
    { list: null, total: 10 },
    { list: [null], total: 1 },
    { list: [OLD_HIT], page: 2, total: 1 },
    { list: [OLD_HIT], total: -1 },
    { list: [{ ...OLD_HIT, ID: 9, UserID: 'other' }], total: 1 },
    { code: 400, list: [OLD_HIT], total: 1 }
  ])('无效响应不会成为空态、错误会话或未命中的深链 %#', async response => {
    ctx.query.session_id = OLD_HIT.session_id
    stubEndpoints(HISTORY, { readPage: () => response })
    const wrapper = await mountPage()
    expect(sessionRequests()).toHaveLength(1)
    expect(wrapper.get('.session-list').text()).toContain('加载会话失败')
    expect(wrapper.text()).not.toContain('暂无会话')
    expect(wrapper.find('.chat-header').exists()).toBe(false)
    expect(warningToasts()).toEqual([])
  })
})

describe('会话身份边界', () => {
  it.each([
    () => { throw new Error('offline') },
    () => ({}),
    () => ({ agent_id: '0' })
  ])('本人身份不可用时不会借用其他在线坐席 #%#', async readAgent => {
    stubEndpoints(HISTORY, { readAgent })
    const wrapper = await mountPage()
    expect(http.get.mock.calls.map(([url]) => url)).not.toContain('/api/agents/online')
    expect(sockets).toHaveLength(0)
    expect(wrapper.get('.header-card').getComponent(ElSelect).props('disabled')).toBe(true)
    expect(sessionRows(wrapper)).toHaveLength(20)
  })

  it('卸载后迟到的本人响应不能再打开连接', async () => {
    const identity = Promise.withResolvers()
    stubEndpoints(HISTORY, { readAgent: () => identity.promise })
    await mountPage()
    expect(http.get.mock.calls.map(([url]) => url)).toContain('/api/agents/me')
    mounted.pop().unmount()
    identity.resolve({ agent_id: 17, status: 'online' })
    await settleBody()
    expect(sockets).toHaveLength(0)
  })

  it('推送使用业务会话号，不会修改主键恰好同值的另一个客户', async () => {
    stubEndpoints([row(42, 's42', '甲'), row(77, '42', '乙')])
    const wrapper = await mountPage()
    await wrapper.get('.session-item').trigger('click')
    await settle(wrapper)
    sockets[0].options.onNewMessage({ session_id: '42', message: { id: 8, content: '乙的消息' } })
    await settle(wrapper)
    expect(sessionRows(wrapper)[1].text()).toContain('乙的消息')
    expect(wrapper.get('.messages').text()).not.toContain('乙的消息')
  })

  it('缺少客户标识仍能查看会话，但不把会话号当作客户号查询', async () => {
    ctx.query.session_id = 'unbound'
    stubEndpoints([row(1, 'unbound', '未绑定访客', { user_id: '' })])
    const wrapper = await mountPage()
    expect(wrapper.get('.chat-header h3').text()).toBe('未绑定访客')
    expect(http.get.mock.calls.some(([url]) => url.startsWith('/api/customer-360/'))).toBe(false)
  })

  it('新会话推送按当前查询重新取页，避免把缺少主键的推送拼进列表', async () => {
    const rows = [...QUEUE]
    stubEndpoints(rows)
    const wrapper = await mountPage()
    await filterBy(wrapper, 'waiting')
    rows.unshift(row(200, 'new', '新访客', { status: 'waiting', user_id: 'new-customer' }))
    sockets[0].options.onNewSession({ session_id: 'new', user_name: '新访客' })
    await settle(wrapper)
    expect(wrapper.get('.session-item .name').text()).toBe('新访客')
    expect(sessionRows(wrapper)).toHaveLength(20)
    expect(pagination(wrapper).props('total')).toBe(104)
    await wrapper.get('.session-item').trigger('click')
    await settle(wrapper)
    expect(http.get).toHaveBeenCalledWith('/api/customer-sessions/200/messages', { page: 1, page_size: 50 })
    expect(http.get).toHaveBeenCalledWith('/api/customer-360/stats?user_id=new-customer')
  })
})

describe('夹具自证', () => {
  it('左栏真的渲染了 20 条日常会话（桩接上了才有"不在首页"这一档）', async () => {
    stubEndpoints()
    const wrapper = await mountPage()
    expect(sessionRows(wrapper).length).toBe(20)
    expect(HISTORY.length).toBeGreaterThan(DAILY_PAGE.length)
    expect(DAILY_PAGE.map((r) => r.session_id)).not.toContain('sess_old_9')
    expect(HISTORY.map((r) => r.session_id)).toContain('sess_old_9')
  })

  it('坐席身份到位后 socket 真的装上（深链那条腿不能顺手把 socket 腿证伪）', async () => {
    stubEndpoints()
    await mountPage()
    expect(sockets.length).toBe(1)
    expect(sockets[0].agentId).toBe(17)
    expect(sockets[0].connected).toBe(true)
  })
})
