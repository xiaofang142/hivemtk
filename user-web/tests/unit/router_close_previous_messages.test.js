import { describe, it, expect, vi, beforeEach } from 'vitest'
import { ElMessage } from 'element-plus'

vi.mock('element-plus', () => ({
  ElMessage: {
    closeAll: vi.fn(),
    error: vi.fn(),
    warning: vi.fn(),
    info: vi.fn(),
    success: vi.fn()
  }
}))
vi.mock('@/layout/Layout.vue', () => ({
  default: { name: 'LayoutStub', template: '<div />' }
}))
vi.mock('@/utils/bootstrapState', () => ({
  ensureBootstrap: () => Promise.resolve({ initialized: true, tenantMode: false }),
  getBootstrap: () => ({ initialized: true, tenantMode: false })
}))
vi.mock('@/stores/user', () => ({
  useUserStore: () => ({
    isLoggedIn: false,
    role: '',
    token: '',
    userInfo: {},
    setToken: () => {},
    restoreSession: async () => false
  })
}))
vi.mock('@/stores/permission', () => ({
  usePermissionStore: () => ({
    menus: [],
    ensureMenus: () => Promise.resolve(),
    canAccessPath: () => true,
    getMenuReturnPath: () => '/profile'
  })
}))

import router from '@/router'

describe('路由切换清理上一页临时提示', () => {
  beforeEach(() => {
    ElMessage.closeAll.mockClear()
  })

  it('进入普通页面时关闭上一页 ElMessage', async () => {
    await router.push('/setup')
    expect(ElMessage.closeAll).toHaveBeenCalledTimes(1)
    await router.push('/login')
    expect(ElMessage.closeAll).toHaveBeenCalledTimes(2)
  })

  it('进入 404 页面不关闭守卫刚发出的提示', async () => {
    await router.push('/login')
    ElMessage.closeAll.mockClear()
    await router.push('/path-not-registered')
    expect(router.currentRoute.value.name).toBe('NotFound')
    expect(ElMessage.closeAll).not.toHaveBeenCalled()
  })
})
