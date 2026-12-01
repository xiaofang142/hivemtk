import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/utils/configManager', () => ({ getApiConfig: () => ({ baseUrl: window.location.origin }) }))
vi.mock('@/utils/runtimeConfig', () => ({
  rtNum: (_group, _key, fallback) => fallback,
  rtDur: (_group, _key, fallback) => fallback,
}))

// 令牌取自内存 store（JWT 不落 localStorage）；测试不需要换票。
vi.mock('@/stores/user', () => ({ useUserStore: () => ({ token: '' }) }))

import AgentSocket from '@/utils/agentSocket'

let sockets, connections

class SocketBoundary {
  static OPEN = 1
  static CONNECTING = 0
  constructor() {
    this.readyState = SocketBoundary.CONNECTING
    this.send = vi.fn()
    this.close = vi.fn(() => { this.readyState = 3 })
    connections.push(this)
  }
}

function agent() {
  const socket = new AgentSocket('synthetic-agent', 'synthetic-agent')
  sockets.push(socket)
  return socket
}

beforeEach(() => {
  // jsdom 的存储清理可能安排 storage 事件；它不属于 Socket 的计时器。
  localStorage.clear()
  sessionStorage.clear()
  vi.useFakeTimers()
  sockets = []
  connections = []
  vi.stubGlobal('WebSocket', SocketBoundary)
  vi.spyOn(console, 'warn').mockImplementation(() => {})
})

afterEach(() => {
  sockets.forEach(socket => socket.close())
  vi.clearAllTimers()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('主动关闭后不再建立 Socket 连接', () => {
  it('坐席重复安排只保留一个计时器和一次尝试，未关闭时仍正常重连', async () => {
    const socket = agent()
    socket.scheduleReconnect()
    socket.scheduleReconnect()
    expect(socket.getReconnectAttempts()).toBe(1)
    expect(vi.getTimerCount()).toBe(1)
    await vi.advanceTimersByTimeAsync(2000)
    expect(connections).toHaveLength(1)
    expect(vi.getTimerCount()).toBe(0)
  })

  it('坐席关闭会实际清除待重连计时器，之后不能再安排', async () => {
    const socket = agent()
    socket.scheduleReconnect()
    socket.close()
    expect(vi.getTimerCount()).toBe(0)
    socket.scheduleReconnect()
    expect(vi.getTimerCount()).toBe(0)
    await vi.advanceTimersByTimeAsync(30000)
    expect(connections).toHaveLength(0)
  })

  it('坐席实例关闭后显式 connect 也不会复活', () => {
    const socket = agent()
    socket.close()
    socket.connect()
    expect(connections).toHaveLength(0)
  })

  it('坐席关闭后晚到的 open 事件不能重新启动心跳或回调', async () => {
    const onConnected = vi.fn()
    const socket = new AgentSocket('synthetic-agent', 'synthetic-agent', { onConnected })
    sockets.push(socket)
    await socket.connect()
    const boundary = connections.at(-1)
    // buildWsUrl 写入 sticky sessionStorage 会安排 jsdom 的存储事件；
    // 只验证晚到 open 不增加计时器，并直接核对心跳启动入口。
    const baselineTimers = vi.getTimerCount()
    const startPing = vi.spyOn(socket, 'startPing')
    socket.close()
    boundary.readyState = WebSocket.OPEN
    boundary.onopen()
    expect(socket.connected).toBe(false)
    expect(onConnected).not.toHaveBeenCalled()
    expect(startPing).not.toHaveBeenCalled()
    expect(vi.getTimerCount()).toBe(baselineTimers)
    expect(boundary.send).not.toHaveBeenCalled()
  })

})
