import { beforeEach, describe, expect, it, vi } from 'vitest'

const { user, permission, http } = vi.hoisted(() => ({
  user: { token: 'test-token', isLoggedIn: true, role: 'admin', restoreSession: vi.fn(async () => {}) },
  permission: { menus: [], ensureMenus: vi.fn(async () => {}), canAccessPath: () => true },
  http: { get: vi.fn(async () => ({ data: {} })), post: vi.fn(async () => ({ data: {} })) }
}))
vi.mock('@/stores/user', () => ({ useUserStore: () => user }))
vi.mock('@/stores/permission', () => ({ usePermissionStore: () => permission }))
vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/utils/bootstrapState', () => ({ ensureBootstrap: async () => ({ initialized: true }) }))
vi.mock('@/utils/runtimeConfig', () => ({ rtEnsureLoaded: async () => {} }))
vi.mock('@/utils/clientDevice', () => ({ reportClientDeviceOnce: () => {} }))
vi.mock('@/layout/Layout.vue', () => ({ default: { template: '<router-view />' } }))

describe('质量复核路由与接口', () => {
  beforeEach(() => {
    vi.resetModules()
    vi.clearAllMocks()
    user.token = 'test-token'
    user.isLoggedIn = true
    user.role = 'admin'
    window.history.replaceState(null, '', '/')
  })

  it('解析复核页面路由并保留账号筛选参数', async () => {
    const { default: router } = await import('@/router')
    await router.push('/message-journey/reviews?kind=failure&account_id=42')
    expect(router.currentRoute.value.name).toBe('MessageJourneyReviews')
    expect(router.currentRoute.value.query).toEqual({ kind: 'failure', account_id: '42' })
    expect(router.currentRoute.value.meta.requiresAdmin).toBe(true)
    router.options.history.destroy()
  })

  it('复核列表与结论提交调用管理端接口', async () => {
    const api = await import('@/api/agentQuality')
    await api.getAgentQualityReviews({ kind: 'failure', module: 'lead', limit: 20 })
    expect(http.get).toHaveBeenCalledWith('/api/agent-quality/reviews', { params: { kind: 'failure', module: 'lead', limit: 20 } })
    await api.submitAgentQualityVerdict(9, { round: 1, expected_version: 2, verdict: 'pass', request_id: 'req-1' })
    expect(http.post).toHaveBeenCalledWith('/api/agent-quality/reviews/9/verdicts', { round: 1, expected_version: 2, verdict: 'pass', request_id: 'req-1' })
  })
})
