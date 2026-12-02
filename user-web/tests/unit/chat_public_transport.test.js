import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const http = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('@/utils/request', () => ({ getPublicRequestInstance: () => http }))

import { getMessages } from '@/api/chatPublic'

beforeEach(() => {
  http.get.mockReset()
  http.get.mockResolvedValue({ data: { messages: [{ id: 12, content: 'synthetic message' }] } })
})

describe('访客 HTTP 下行契约', () => {
  it('不保留会调用退役换票端点的访客 Socket 客户端', () => {
    expect(existsSync(resolve(process.cwd(), 'src/utils/chatSocket.js'))).toBe(false)
    const windowSource = readFileSync(resolve(process.cwd(), 'src/views/chat/embed/ChatWindow.vue'), 'utf8')
    expect(windowSource).toContain('chatApi.getMessages(')
    expect(windowSource).not.toMatch(/\bnew\s+(ChatSocket|WebSocket)\s*\(/)
  })

  it('通过请求头携带账号和会话凭据，查询参数只包含分页', async () => {
    const result = await getMessages('synthetic-session', 2, 50, 'cid_synthetic_channel', 'synthetic-visitor', 'synthetic-private-token')
    expect(http.get).toHaveBeenCalledExactlyOnceWith('/api/chat/public/sessions/synthetic-session/messages', {
      baseURL: window.location.origin,
      params: { page: 2, page_size: 50 },
      headers: {
        'X-Channel-Identify-Code': 'cid_synthetic_channel',
        'X-Chat-Visitor-Id': 'synthetic-visitor',
        'X-Chat-Visitor-Token': 'synthetic-private-token',
      },
    })
    expect(result.messages).toEqual([{ id: 12, content: 'synthetic message' }])
  })

  it('没有访客令牌时不伪造默认凭据', async () => {
    await getMessages('synthetic-session', 1, 50, '', 'synthetic-visitor', '')
    const options = http.get.mock.calls[0][1]
    expect(options.headers['X-Channel-Identify-Code']).toBe('')
    expect(options.headers).not.toHaveProperty('X-Chat-Visitor-Token')
    expect(options.params).toEqual({ page: 1, page_size: 50 })
  })

  it('有消息游标时只追加 after_id 参数', async () => {
    await getMessages('synthetic-session', 1, 50, 'cid_synthetic_channel', 'synthetic-visitor', 'synthetic-private-token', 91)
    expect(http.get).toHaveBeenCalledExactlyOnceWith('/api/chat/public/sessions/synthetic-session/messages', expect.objectContaining({
      params: { page: 1, page_size: 50, after_id: 91 }
    }))
  })
})
