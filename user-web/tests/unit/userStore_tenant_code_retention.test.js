import { describe, it, expect, beforeEach, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

vi.mock('@/composables/useEntityOptions', () => ({ resetEntityOptions: vi.fn() }))
vi.mock('@/stores/channelCatalog', () => ({ useChannelCatalogStore: () => ({ reset: vi.fn() }) }))
vi.mock('@/stores/channelGroup', () => ({ useChannelGroupStore: () => ({ reset: vi.fn() }) }))

vi.mock('@/utils/request', () => {
  throw new Error('租户字段契约禁止加载真实请求层')
})

describe('stores/user 租户代码留存', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    localStorage.clear()
  })

  it('登录落库时写入租户代码', async () => {
    const { useUserStore } = await import('@/stores/user')
    const store = useUserStore()

    store.login({
      id: 18,
      username: 'admin',
      email: 'a@b.com',
      role: 'admin',
      tenant_id: 18,
      tenant_code: 'tz3rmdj'
    }, 'jwt-token')

    expect(store.userInfo.tenant_code).toBe('tz3rmdj')
    expect(store.userInfo.tenant_id).toBe(18)
    expect(JSON.parse(localStorage.getItem('user_info')).tenant_code).toBe('tz3rmdj')
  })

  it('个人资料页只传部分字段时，租户代码不被抹掉', async () => {
    const { useUserStore } = await import('@/stores/user')
    const store = useUserStore()

    store.login({
      id: 18,
      username: 'admin',
      email: 'a@b.com',
      role: 'admin',
      tenant_id: 18,
      tenant_code: 'tz3rmdj'
    }, 'jwt-token')

    store.setUserInfo({
      id: 18,
      username: 'admin',
      email: 'new-mail@b.com',
      role: 'admin'
    })

    expect(store.userInfo.tenant_code).toBe('tz3rmdj')
    expect(store.userInfo.tenant_id).toBe(18)
    expect(JSON.parse(localStorage.getItem('user_info')).tenant_code).toBe('tz3rmdj')
    expect(store.userInfo.email).toBe('new-mail@b.com')
  })

  it('登出后租户代码被清空，不残留到下一个账号', async () => {
    const { useUserStore } = await import('@/stores/user')
    const store = useUserStore()

    store.login({
      id: 18, username: 'admin', email: 'a@b.com', role: 'admin',
      tenant_id: 18, tenant_code: 'tz3rmdj'
    }, 'jwt-token')

    store.logout()

    expect(store.userInfo.tenant_code).toBe('')
    expect(store.userInfo.tenant_id).toBe('')
    expect(localStorage.getItem('user_info')).toBeNull()
  })

  it('显式传入的新租户代码覆盖旧值（换租户场景不粘旧值）', async () => {
    const { useUserStore } = await import('@/stores/user')
    const store = useUserStore()

    store.login({
      id: 18, username: 'admin', email: 'a@b.com', role: 'admin',
      tenant_id: 18, tenant_code: 'tz3rmdj'
    }, 'jwt-token')

    store.setUserInfo({
      id: 18, username: 'admin', email: 'a@b.com', role: 'admin',
      tenant_id: 19, tenant_code: 'tmk45zs'
    })

    expect(store.userInfo.tenant_code).toBe('tmk45zs')
    expect(store.userInfo.tenant_id).toBe(19)
  })
})
