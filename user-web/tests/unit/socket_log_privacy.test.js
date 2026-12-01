import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/utils/configManager', () => ({ getApiConfig: () => ({ baseUrl: window.location.origin }) }))
vi.mock('@/utils/runtimeConfig', () => ({
  rtStr: (_group, _key, fallback) => fallback,
  rtNum: (_group, _key, fallback) => fallback,
  rtDur: (_group, _key, fallback) => fallback,
  rtBool: (_group, _key, fallback) => fallback,
}))
vi.mock('@/stores/user', () => ({ useUserStore: () => ({ token: '' }) }))

import AgentSocket from '@/utils/agentSocket'

const privateText = 'synthetic-private-customer-message'
const token = 'synthetic-private-visitor-token'
let instances, sockets, warn, error

class SocketBoundary {
  static OPEN = 1
  static CONNECTING = 0
  constructor(url) {
    this.url = url
    this.readyState = SocketBoundary.CONNECTING
    this.send = vi.fn()
    this.close = vi.fn(() => { this.readyState = 3 })
    instances.push(this)
  }
}

function expectClassifiedLogs() {
  const calls = [...warn.mock.calls, ...error.mock.calls]
  expect(calls.length).toBeGreaterThan(0)
  for (const call of calls) {
    expect(call).toHaveLength(1)
    expect(typeof call[0]).toBe('string')
    expect(call[0]).not.toContain(privateText)
    expect(call[0]).not.toContain(token)
  }
}

beforeEach(() => {
  vi.useFakeTimers()
  instances = []
  sockets = []
  localStorage.clear()
  sessionStorage.clear()
  vi.stubGlobal('WebSocket', SocketBoundary)
  warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
  error = vi.spyOn(console, 'error').mockImplementation(() => {})
})

afterEach(() => {
  sockets.forEach(socket => socket.close())
  vi.clearAllTimers()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('Socket控制台只记录操作分类，不记录帧、凭证或错误对象', () => {
  it('坐席解析失败不输出原帧，后续正常帧仍交付', async () => {
    const onNewMessage = vi.fn()
    const socket = new AgentSocket('test-agent', 'test-agent', { onNewMessage })
    sockets.push(socket)
    await socket.connect()
    const boundary = instances[0]
    boundary.onmessage({ data: `${privateText} visitor_token=${token}` })
    expectClassifiedLogs()
    const payload = { content: privateText }
    boundary.onmessage({ data: JSON.stringify({ event: 'new_message', payload }) })
    expect(onNewMessage).toHaveBeenCalledWith(payload)
  })

})
