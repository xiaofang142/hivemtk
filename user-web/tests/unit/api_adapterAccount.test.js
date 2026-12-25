import { beforeEach, describe, expect, it, vi } from 'vitest'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

const http = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn(),
  delete: vi.fn()
}))

vi.mock('@/utils/request', () => ({ http }))

import adapterAccountApi from '@/api/adapterAccount.js'

beforeEach(() => {
  vi.clearAllMocks()
})

describe('adapter accounts unified API client', () => {
  it('routes every operation through /api/adapter-accounts', () => {
    adapterAccountApi.list({ group_code: 'feishu', keyword: 'app' })
    expect(http.get).toHaveBeenLastCalledWith('/api/adapter-accounts', { group_code: 'feishu', keyword: 'app' })

    adapterAccountApi.get('wecom', 2)
    expect(http.get).toHaveBeenLastCalledWith('/api/adapter-accounts/wecom/2')

    adapterAccountApi.create({ group_code: 'telegram', account_name: 'bot' })
    expect(http.post).toHaveBeenLastCalledWith('/api/adapter-accounts', { group_code: 'telegram', account_name: 'bot' })

    adapterAccountApi.update('wecomcs', 3, { account_name: 'cs' })
    expect(http.put).toHaveBeenLastCalledWith('/api/adapter-accounts/wecomcs/3', { account_name: 'cs' })

    adapterAccountApi.remove('feishu', 1)
    expect(http.delete).toHaveBeenLastCalledWith('/api/adapter-accounts/feishu/1')

    adapterAccountApi.setStatus('wecom', 2, 0)
    expect(http.put).toHaveBeenLastCalledWith('/api/adapter-accounts/wecom/2/status', { status: 0 })

    adapterAccountApi.testSend('telegram', 4, { chat_id: 10, text: 'hi' })
    expect(http.post).toHaveBeenLastCalledWith('/api/adapter-accounts/telegram/4/test-send', { chat_id: 10, text: 'hi' })

    adapterAccountApi.refreshToken('feishu', 1)
    expect(http.post).toHaveBeenLastCalledWith('/api/adapter-accounts/feishu/1/refresh-token', {})

    adapterAccountApi.registerWebhook('telegram', 4, {})
    expect(http.post).toHaveBeenLastCalledWith('/api/adapter-accounts/telegram/4/register-webhook', {})
  })

  it('platform credentials UI and client never call legacy brand account APIs', () => {
    const clientSource = readFileSync(resolve(process.cwd(), 'src/api/adapterAccount.js'), 'utf8')
    const viewSource = readFileSync(resolve(process.cwd(), 'src/views/channels/adapter-account-manage.vue'), 'utf8')
    for (const source of [clientSource, viewSource]) {
      expect(source).not.toMatch(/['"`]\/api\/(feishu|wecom|wecomcs|telegram)\//)
    }
  })
})
