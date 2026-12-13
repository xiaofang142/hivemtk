import { beforeEach, describe, expect, it, vi } from 'vitest'

const { user, permission } = vi.hoisted(() => ({
  user: { token: 'test-token', isLoggedIn: true, role: 'admin', restoreSession: vi.fn(async () => {}) },
  permission: { menus: [], ensureMenus: vi.fn(async () => {}), canAccessPath: () => true }
}))
vi.mock('@/stores/user', () => ({ useUserStore: () => user }))
vi.mock('@/stores/permission', () => ({ usePermissionStore: () => permission }))
vi.mock('@/utils/bootstrapState', () => ({ ensureBootstrap: async () => ({ initialized: true }) }))
vi.mock('@/utils/runtimeConfig', () => ({ rtEnsureLoaded: async () => {} }))
vi.mock('@/utils/clientDevice', () => ({ reportClientDeviceOnce: () => {} }))
vi.mock('@/layout/Layout.vue', () => ({ default: { template: '<router-view />' } }))

describe('消息旅程冷导航', () => {
  beforeEach(() => {
    vi.resetModules()
    user.token = 'test-token'
    user.isLoggedIn = true
    user.role = 'admin'
    window.history.replaceState(null, '', '/')
  })

  it('首次进入解析真实页面并保留深链参数', async () => {
    const { default: router } = await import('@/router')
    await router.push('/message-journey?message_id=sample#timeline')
    expect(router.currentRoute.value.name).toBe('MessageJourney')
    expect(router.currentRoute.value.query).toEqual({ message_id: 'sample' })
    expect(router.currentRoute.value.hash).toBe('#timeline')
    router.options.history.destroy()
  })

  it.each(['visitor', 'member'])('冷启动也执行访问限制：%s', async (role) => {
    user.role = role
    user.isLoggedIn = role !== 'visitor'
    user.token = user.isLoggedIn ? 'test-token' : ''
    const { default: router } = await import('@/router')
    await router.push('/message-journey')
    expect(router.currentRoute.value.name).toBe(role === 'visitor' ? 'Login' : 'NotFound')
    if (role === 'member') expect(router.currentRoute.value.query.status).toBe('403')
    router.options.history.destroy()
  })
})
