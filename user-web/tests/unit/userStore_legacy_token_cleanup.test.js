import { describe, it, expect, beforeEach, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

vi.mock('@/composables/useEntityOptions', () => ({ resetEntityOptions: vi.fn() }))
vi.mock('@/stores/channelCatalog', () => ({ useChannelCatalogStore: () => ({ reset: vi.fn() }) }))
vi.mock('@/stores/channelGroup', () => ({ useChannelGroupStore: () => ({ reset: vi.fn() }) }))
vi.mock('@/utils/request', () => {
  throw new Error('禁止加载真实请求层')
})

describe('stores/user 旧版 hmtk_token 清理', () => {
  beforeEach(() => {
    vi.resetModules()
    setActivePinia(createPinia())
    localStorage.clear()
  })

  it('初始化时移除 localStorage.hmtk_token 且不迁入内存令牌', async () => {
    localStorage.setItem('hmtk_token', 'legacy-expired-token')
    const { useUserStore } = await import('@/stores/user')
    const store = useUserStore()
    expect(localStorage.getItem('hmtk_token')).toBeNull()
    expect(store.token).toBe('')
  })

  it('登出时移除 localStorage.hmtk_token', async () => {
    const { useUserStore } = await import('@/stores/user')
    const store = useUserStore()
    localStorage.setItem('hmtk_token', 'legacy-stale-token')
    store.logout()
    expect(localStorage.getItem('hmtk_token')).toBeNull()
  })
})
