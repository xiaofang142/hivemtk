import { describe, it, expect, vi, beforeEach } from 'vitest'

const { http } = vi.hoisted(() => ({
  http: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }
}))
vi.mock('@/utils/request', () => ({ http }))

import { setSystemUserEnabled, resetSystemUserPassword, getNotifyIdentityOptions } from '@/api/systemUser.js'

describe('系统账号管理 API', () => {
  beforeEach(() => {
    http.put.mockReset()
    http.put.mockResolvedValue({ code: 0 })
  })

  it('启停账号走 /api/system/users/:id/enabled', async () => {
    await setSystemUserEnabled(17, false)
    expect(http.put).toHaveBeenCalledWith('/api/system/users/17/enabled', { enabled: false })
  })

  it('重置密码走 /api/system/users/:id/password', async () => {
    await resetSystemUserPassword(17, 'Abcdef12')
    expect(http.put).toHaveBeenCalledWith('/api/system/users/17/password', { password: 'Abcdef12' })
  })

  it('通知身份选项查询使用通用 sender_bindings 参数', async () => {
    http.get.mockResolvedValue({ code: 0 })
    await getNotifyIdentityOptions({ sender_bindings: { wecom: 4, feishu: 0 } })
    expect(http.get).toHaveBeenCalledWith('/api/system/users/notify-settings/identity-options', {
      params: { sender_bindings: '{"wecom":4}' }
    })
    await getNotifyIdentityOptions()
    expect(http.get).toHaveBeenLastCalledWith('/api/system/users/notify-settings/identity-options')
  })
})
