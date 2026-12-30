import { describe, it, expect, vi, beforeEach } from 'vitest'
import { nextTick } from 'vue'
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
import { closePreviousPageMessages } from '@/utils/routeMessageCleanup'

describe('路由切换清理上一页临时提示', () => {
  beforeEach(() => {
    ElMessage.closeAll.mockClear()
  })

  it('进入普通页面时只清理上一页的 error 与 warning 消息', async () => {
    await router.push('/setup')
    expect(ElMessage.closeAll.mock.calls).toEqual([['error'], ['warning']])
    expect(ElMessage.closeAll).not.toHaveBeenCalledWith('success')
    expect(ElMessage.closeAll).not.toHaveBeenCalledWith('info')
    expect(ElMessage.closeAll).not.toHaveBeenCalledWith()
    ElMessage.closeAll.mockClear()
    await router.push('/login')
    expect(ElMessage.closeAll.mock.calls).toEqual([['error'], ['warning']])
  })

  it('进入 404 页面不关闭守卫刚发出的提示', async () => {
    await router.push('/login')
    ElMessage.closeAll.mockClear()
    await router.push('/path-not-registered')
    expect(router.currentRoute.value.name).toBe('NotFound')
    expect(ElMessage.closeAll).not.toHaveBeenCalled()
  })

  it('真实 Element Plus 实例只关闭 error 与 warning 并保留 success 与 info', async () => {
    const { ElMessage: realElMessage } = await vi.importActual('element-plus')
    document.body.innerHTML = ''
    realElMessage.error('route-cleanup-error')
    realElMessage.warning('route-cleanup-warning')
    realElMessage.success('route-cleanup-success')
    realElMessage.info('route-cleanup-info')
    await nextTick()
    closePreviousPageMessages(realElMessage)
    await vi.waitFor(() => {
      expect(
        Array.from(document.querySelectorAll('.el-message'))
          .map(node => node.textContent.trim())
          .sort()
      ).toEqual(['route-cleanup-info', 'route-cleanup-success'])
    })
    expect(document.querySelector('.el-message--success')).not.toBeNull()
    expect(document.querySelector('.el-message--info')).not.toBeNull()
    realElMessage.closeAll()
    await vi.waitFor(() => {
      expect(document.querySelectorAll('.el-message')).toHaveLength(0)
    })
  })
})
