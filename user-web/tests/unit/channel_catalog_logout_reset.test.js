import { describe, it, expect, vi, beforeEach } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

// T-P1-0271 / F-S127-03：渠道/账号目录是租户维度数据，且 ready=true 会挡住重复拉取。
// stores/user.logout() 原先只清用户档案和实体选项缓存，没清 channelCatalog store ⇒
// 第二个账号（可能不同租户）登出后仍看到前一租户的渠道账号目录，且因 ready=true
// 不会再重新 load()。本用例钉死：logout() 必须调用 channelCatalog.reset()，且可重复。

vi.mock('@/api/channelCatalog', () => ({
  channelCatalogApi: { catalog: vi.fn(), setTenantEnabled: vi.fn() },
  default: { catalog: vi.fn(), setTenantEnabled: vi.fn() }
}))
vi.mock('@/api/channelAccount', () => ({
  channelAccountApi: { listChannels: vi.fn() },
  default: { listChannels: vi.fn() }
}))

import { useUserStore } from '@/stores/user'
import { useChannelCatalogStore } from '@/stores/channelCatalog'

describe('stores/user 登出清空渠道目录', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    localStorage.clear()
  })

  const fillCatalog = (catalog, tag) => {
    catalog.channels = [{ id: 1, code: `ch_${tag}`, label: `渠道${tag}` }]
    catalog.accounts = [{ id: 11, channel_id: 1, channel_code: `ch_${tag}`, label: `账号${tag}` }]
    catalog.allChannels = [{ id: 1, code: `ch_${tag}`, label: `渠道${tag}` }]
    catalog.ready = true
    catalog.failed = false
  }

  it('logout() 清空渠道/账号目录并复位 ready，下一位用户可重新加载', () => {
    const catalog = useChannelCatalogStore()
    fillCatalog(catalog, 'old')
    expect(catalog.channels).toHaveLength(1)
    expect(catalog.accounts).toHaveLength(1)
    expect(catalog.ready).toBe(true)

    const user = useUserStore()
    user.login({ id: 1, username: 'old', role: 'admin' }, 'tok')
    user.logout()

    expect(catalog.channels).toEqual([])
    expect(catalog.accounts).toEqual([])
    expect(catalog.allChannels).toEqual([])
    expect(catalog.ready).toBe(false)
    expect(catalog.failed).toBe(false)
    expect(catalog.channelOptions).toEqual([])
    expect(catalog.accountOptions()).toEqual([])
  })

  it('再次登录-塞数据-登出仍可清空（重复登出不残留）', () => {
    const catalog = useChannelCatalogStore()
    const user = useUserStore()

    fillCatalog(catalog, 'tenantA')
    user.login({ id: 1, username: 'a', role: 'admin' }, 'tokA')
    user.logout()
    expect(catalog.channels).toEqual([])
    expect(catalog.accounts).toEqual([])
    expect(catalog.ready).toBe(false)

    fillCatalog(catalog, 'tenantB')
    user.login({ id: 2, username: 'b', role: 'admin' }, 'tokB')
    user.logout()
    expect(catalog.channels).toEqual([])
    expect(catalog.accounts).toEqual([])
    expect(catalog.ready).toBe(false)
  })
})
