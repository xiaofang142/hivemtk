import { describe, it, expect, vi, beforeEach } from 'vitest'

const { http } = vi.hoisted(() => ({
  http: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }
}))
vi.mock('@/utils/request', () => ({ http }))

import { setSystemUserEnabled, resetSystemUserPassword } from '@/api/systemUser.js'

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
})
