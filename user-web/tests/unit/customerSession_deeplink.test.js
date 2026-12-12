import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import { createPinia } from 'pinia'
import { settle } from './settle-helper'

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
  platform: 'web',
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

const DAILY_TOTAL = 227
const DAILY_PAGE = Array.from({ length: 20 }, (_, i) => row(40 + i, `sess_recent_${i}`, `近期客户${i}`))
const OLD_HIT = row(310, 'sess_old_9', '差评客户癸')
const WIDE_PAGE = [...DAILY_PAGE, row(300, 'sess_recent_x', '凑数客户'), OLD_HIT]

const MESSAGES = [
  { id: 1, sender_type: 'user', sender_name: '差评客户癸', content: '响应太慢', created_at: NOW },
  { id: 2, sender_type: 'agent', sender_name: '坐席乙', content: '已加急处理', created_at: NOW }
]

function stubEndpoints(wideRows) {
  http.get.mockImplementation((url, params) => {
    if (url === '/api/customer-sessions') {
      const list = params && params.page_size ? wideRows : DAILY_PAGE
      return Promise.resolve({ list, total: DAILY_TOTAL, page: 1, page_size: list.length })
    }
    if (url.startsWith('/api/customer-sessions/') && url.endsWith('/messages')) {
      return Promise.resolve({ list: MESSAGES, total: MESSAGES.length })
    }
    if (url === '/api/session-tags') return Promise.resolve([])
    if (url === '/api/quick-replies' || url === '/api/quick-replies/categories') return Promise.resolve([])
    if (url === '/api/ai-suggestions') return Promise.resolve([])
    if (url.startsWith('/api/customer-360/stats')) return Promise.resolve({ messageCount: 4, sessionCount: 2, aiReplyCount: 1 })
    if (url.startsWith('/api/customer-360/tags')) return Promise.resolve([])
    if (url === '/api/agents/me') return Promise.resolve({ agent_id: 'ag-1', status: 'online' })
    if (url === '/api/agents/online') return Promise.resolve([])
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

const pinWarningToast = () => {
  const real = ElMessage.warning
  const spy = vi.spyOn(ElMessage, 'warning').mockImplementation((arg) =>
    real(typeof arg === 'string' ? { message: arg, duration: 0 } : { ...arg, duration: 0 })
  )
  return () => spy.mockRestore()
}

beforeEach(() => {
  vi.clearAllMocks()
  ctx.query = {}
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
    stubEndpoints(WIDE_PAGE)
    const wrapper = await mountPage()

    const active = activeItems(wrapper)
    expect(active.length).toBe(1)
    expect(active[0].find('.name').text()).toBe('近期客户3')
    expect(wrapper.find('.chat-header h3').text()).toBe('近期客户3')
    expect(http.get).toHaveBeenCalledWith('/api/customer-sessions/43/messages', undefined)
  })

  it('命中首页时不该多发一次宽列表请求（日常路径不许被这个入口带跑）', async () => {
    ctx.query = { session_id: 'sess_recent_3' }
    stubEndpoints(WIDE_PAGE)
    await mountPage()
    expect(sessionRequests().length).toBe(1)
    expect(sessionRequests()[0][1]).toBeUndefined()
    expect(warningToasts()).toEqual([])
  })

  it('深链写成数字主键也要命中（两种口径同源）', async () => {
    ctx.query = { session_id: '42' }
    stubEndpoints(WIDE_PAGE)
    const wrapper = await mountPage()
    const active = activeItems(wrapper)
    expect(active.length).toBe(1)
    expect(active[0].find('.name').text()).toBe('近期客户2')
  })
})

describe('深链不在首页：按深链专用的一页宽列表再找一次', () => {
  it('宽列表命中后该项被并进左栏并选中', async () => {
    ctx.query = { session_id: 'sess_old_9' }
    stubEndpoints(WIDE_PAGE)
    const wrapper = await mountPage()

    const wide = sessionRequests()[1]
    expect(sessionRequests().length).toBe(2)
    expect(wide[1]).toEqual({ page: 1, page_size: 500 })

    const active = activeItems(wrapper)
    expect(active.length).toBe(1)
    expect(active[0].find('.name').text()).toBe('差评客户癸')
    expect(wrapper.find('.chat-header h3').text()).toBe('差评客户癸')
    expect(http.get).toHaveBeenCalledWith('/api/customer-sessions/310/messages', undefined)
    expect(sessionRows(wrapper).map((n) => n.find('.name').text())).toContain('差评客户癸')
    expect(warningToasts()).toEqual([])
  })

  it('宽列表里也没有时：不许假装选中，要给一条看得见的提示', async () => {
    ctx.query = { session_id: 'sess_nowhere' }
    stubEndpoints(WIDE_PAGE)
    const unpinWarning = pinWarningToast()
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
    try {
      const wrapper = await mountPage()

      expect(sessionRequests().length).toBe(2)
      expect(activeItems(wrapper).length).toBe(0)
      expect(wrapper.find('.chat-header').exists()).toBe(false)
      const toasts = warningToasts()
      expect(toasts.length).toBe(1)
      expect(toasts[0]).toContain('sess_nowhere')
      const warnCalls = warn.mock.calls.filter((c) => String(c[0]).includes('深链指定的会话不在当前列表内'))
      expect(warnCalls.length).toBe(1)
      expect(warnCalls[0][1]).toBe('sess_nowhere')
    } finally {
      unpinWarning()
      warn.mockRestore()
    }
  })
})

describe('没有深链参数时保持原样', () => {
  it('只取日常一页、无选中项、无提示', async () => {
    stubEndpoints(WIDE_PAGE)
    const wrapper = await mountPage()
    expect(sessionRequests().length).toBe(1)
    expect(sessionRequests()[0][1]).toBeUndefined()
    expect(activeItems(wrapper).length).toBe(0)
    expect(warningToasts()).toEqual([])
    expect(wrapper.text()).toContain('请从左侧选择会话')
  })
})

describe('夹具自证', () => {
  it('左栏真的渲染了 20 条日常会话（桩接上了才有"不在首页"这一档）', async () => {
    stubEndpoints(WIDE_PAGE)
    const wrapper = await mountPage()
    expect(sessionRows(wrapper).length).toBe(20)
    expect(DAILY_TOTAL).toBeGreaterThan(DAILY_PAGE.length)
    expect(DAILY_PAGE.map((r) => r.session_id)).not.toContain('sess_old_9')
    expect(WIDE_PAGE.map((r) => r.session_id)).toContain('sess_old_9')
  })

  it('坐席身份到位后 socket 真的装上（深链那条腿不能顺手把 socket 腿证伪）', async () => {
    stubEndpoints(WIDE_PAGE)
    await mountPage()
    expect(sockets.length).toBe(1)
    expect(sockets[0].agentId).toBe('ag-1')
    expect(sockets[0].connected).toBe(true)
  })
})
