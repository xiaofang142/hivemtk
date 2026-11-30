import { describe, it, expect, vi, beforeEach } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

// T-P1-0256 / F-S118-01：useEntityOptions 的模块级 state 带 60s TTL，
// 登出不清空 ⇒ TTL 内下一位登录用户拿到上一租户/用户的员工与客户姓名+ID
// （labelOf / optionLabel 直接把缓存里的 label 回显出来）。
// 本用例钉死：resetEntityOptions() 能清四类缓存与在途 Promise；
// stores/user.logout() 会在登出时调用它，换租户后重新加载只拿到新数据。

vi.mock('@/api/inbox', () => ({ inboxApi: { listAgents: vi.fn() } }))
vi.mock('@/api/systemUser', () => ({ listSystemUsers: vi.fn() }))
vi.mock('@/api/aiAgent', () => ({ listEnabledAgents: vi.fn() }))
vi.mock('@/api/leads', () => ({ leadsApi: { listScopedCustomers: vi.fn() } }))

import { inboxApi } from '@/api/inbox'
import { listSystemUsers } from '@/api/systemUser'
import { listEnabledAgents } from '@/api/aiAgent'
import { leadsApi } from '@/api/leads'
import { useEntityOptions, optionLabel, resetEntityOptions } from '@/composables/useEntityOptions'
import { useUserStore } from '@/stores/user'

describe('useEntityOptions 登出清缓存', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    localStorage.clear()
    inboxApi.listAgents.mockReset()
    listSystemUsers.mockReset()
    listEnabledAgents.mockReset()
    leadsApi.listScopedCustomers.mockReset()
    // 模块级缓存跨用例存活，每个用例先归零
    resetEntityOptions()
  })

  it('resetEntityOptions 清空 user 选项，optionLabel 不再回显旧姓名', async () => {
    inboxApi.listAgents.mockResolvedValue([
      { id: 11, real_name: '张三' },
      { id: 12, username: 'lisi' }
    ])

    const { options, refresh, labelOf } = useEntityOptions('user', { immediate: false })
    await refresh()

    expect(options.value).toHaveLength(2)
    expect(labelOf(11)).toBe('张三（#11）')
    expect(optionLabel('user', 11)).toBe('张三（#11）')

    resetEntityOptions()

    expect(options.value).toEqual([])
    expect(labelOf(11)).toBe('#11') // 裸 id 兜底，不再是上一会话的姓名
    expect(optionLabel('user', 11)).toBe('')
  })

  it('reset 后重新加载拿到新租户数据，旧 id 不再可回显', async () => {
    inboxApi.listAgents.mockResolvedValueOnce([{ id: 11, real_name: '旧租户张三' }])
    const first = useEntityOptions('user', { immediate: false })
    await first.refresh()
    expect(optionLabel('user', 11)).toBe('旧租户张三（#11）')

    resetEntityOptions()

    inboxApi.listAgents.mockResolvedValueOnce([{ id: 21, real_name: '新租户李四' }])
    const second = useEntityOptions('user', { immediate: false })
    await second.refresh()

    expect(optionLabel('user', 11)).toBe('')
    expect(optionLabel('user', 21)).toBe('新租户李四（#21）')
    // 看得到新列表的是同一份共享响应式数组
    expect(second.options.value).toEqual(first.options.value)
  })

  it('resetEntityOptions 清空全部四类实体', async () => {
    inboxApi.listAgents.mockResolvedValue([{ id: 1, real_name: '员工' }])
    listSystemUsers.mockResolvedValue([{ id: 2, real_name: '管理员' }])
    listEnabledAgents.mockResolvedValue([{ id: 3, name: '智能体' }])
    leadsApi.listScopedCustomers.mockResolvedValue([{ id: 'c1', name: '客户' }])

    const u = useEntityOptions('user', { immediate: false })
    const a = useEntityOptions('user', { admin: true, immediate: false })
    const g = useEntityOptions('agent', { immediate: false })
    const c = useEntityOptions('customer', { immediate: false })
    await Promise.all([u.refresh(), a.refresh(), g.refresh(), c.refresh()])

    expect(u.options.value).toHaveLength(1)
    expect(a.options.value).toHaveLength(1)
    expect(g.options.value).toHaveLength(1)
    expect(c.options.value).toHaveLength(1)

    resetEntityOptions()

    expect(u.options.value).toEqual([])
    expect(a.options.value).toEqual([])
    expect(g.options.value).toEqual([])
    expect(c.options.value).toEqual([])
    expect(optionLabel('user', 2, { admin: true })).toBe('')
    expect(optionLabel('agent', 3)).toBe('')
    expect(optionLabel('customer', 'c1')).toBe('')
  })

  it('userStore.logout() 会清掉实体选项缓存', async () => {
    inboxApi.listAgents.mockResolvedValue([{ id: 11, real_name: '上一会话员工' }])
    const { options, refresh } = useEntityOptions('user', { immediate: false })
    await refresh()
    expect(options.value).toHaveLength(1)
    expect(optionLabel('user', 11)).toBe('上一会话员工（#11）')

    const store = useUserStore()
    store.login({ id: 1, username: 'a', role: 'admin' }, 'tok')
    store.logout()

    expect(options.value).toEqual([])
    expect(optionLabel('user', 11)).toBe('')
  })
})
