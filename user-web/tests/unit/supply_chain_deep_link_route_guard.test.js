import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/utils/initHelper', () => ({ isInitialized: () => true }))
vi.mock('@/utils/bootstrapState', () => ({
  ensureBootstrap: () => Promise.resolve({ initialized: true, tenantMode: false }),
  getBootstrap: () => ({ initialized: true, tenantMode: false })
}))
vi.mock('@/stores/user', () => ({
  useUserStore: () => ({
    isLoggedIn: true,
    role: 'user',
    token: 'test-token',
    userInfo: { id: 2, username: 'employee' },
    setToken: () => {},
    restoreSession: async () => {}
  })
}))
const permissionMock = vi.hoisted(() => ({
  menus: [],
  menusLoaded: true,
  ensureMenus: () => Promise.resolve(),
  canAccessPath: () => false,
  getMenuReturnPath: () => '/profile'
}))
vi.mock('@/stores/permission', () => ({ usePermissionStore: () => permissionMock }))

import router, { isSupplyChainEmployeeDeepLink } from '@/router'

describe('供应链深链路由守卫白名单', () => {
  beforeEach(async () => {
    if (router.currentRoute.value.path !== '/profile') {
      await router.push('/profile')
    }
  })

  it('识别供应链员工路径与带相关 query 的客户360/消息中心深链', () => {
    expect(isSupplyChainEmployeeDeepLink({ path: '/supply-chain/notifications/n/recipients/1', query: {} })).toBe(true)
    expect(isSupplyChainEmployeeDeepLink({ path: '/supplyChain/workspace', query: {} })).toBe(true)
    expect(isSupplyChainEmployeeDeepLink({
      path: '/customer360/list',
      query: { id: 'cust-1', tab: 'communications', account_id: 'acc-1', session_id: 'sess-1', message_id: 'msg-1', author_id: 'author-1' }
    })).toBe(true)
    expect(isSupplyChainEmployeeDeepLink({ path: '/customer360/list', query: { id: 'cust-1', tab: 'supplyChain' } })).toBe(false)
    expect(isSupplyChainEmployeeDeepLink({ path: '/customer360/list', query: { tab: 'communications' } })).toBe(false)
    expect(isSupplyChainEmployeeDeepLink({ path: '/messageHub/list', query: { account_id: 'acc-1' } })).toBe(true)
    expect(isSupplyChainEmployeeDeepLink({ path: '/messageHub/list', query: { conversation_id: 'conv-1' } })).toBe(true)
    expect(isSupplyChainEmployeeDeepLink({ path: '/messageHub/list', query: { sender_id: 'sender-1' } })).toBe(true)
    expect(isSupplyChainEmployeeDeepLink({ path: '/messageHub/list', query: { message_id: 'msg-1' } })).toBe(false)
    expect(isSupplyChainEmployeeDeepLink({ path: '/messageHub/list', query: {} })).toBe(false)
  })

  it('非管理员点击客户360沟通记录深链不被菜单权限拦截', async () => {
    await router.push('/customer360/list?id=cust-1&tab=communications&account_id=acc-1&session_id=sess-1&message_id=msg-1&author_id=author-1')
    expect(router.currentRoute.value.path).toBe('/customer360/list')
    expect(router.currentRoute.value.name).toBe('Customer360List')
    expect(router.currentRoute.value.query).toMatchObject({
      id: 'cust-1', tab: 'communications', account_id: 'acc-1', session_id: 'sess-1', message_id: 'msg-1', author_id: 'author-1'
    })
  })

  it('非管理员点击消息中心深链不被菜单权限拦截', async () => {
    await router.push('/messageHub/list?account_id=acc-1&conversation_id=conv-1&sender_id=sender-1')
    expect(router.currentRoute.value.path).toBe('/messageHub/list')
    expect(router.currentRoute.value.name).toBe('MessageHubList')
    expect(router.currentRoute.value.query).toEqual({ account_id: 'acc-1', conversation_id: 'conv-1', sender_id: 'sender-1' })
  })

  it('无相关 query 的客户360与消息中心仍按菜单权限拦截', async () => {
    await router.push('/customer360/list?id=cust-1&tab=supplyChain')
    expect(router.currentRoute.value.name).toBe('NotFound')
    expect(router.currentRoute.value.query.status).toBe('403')
    await router.push('/customer360/list')
    expect(router.currentRoute.value.name).toBe('NotFound')
    expect(router.currentRoute.value.query.status).toBe('403')
    await router.push('/messageHub/list?from=other')
    expect(router.currentRoute.value.path).toBe('/profile')
  })
})
