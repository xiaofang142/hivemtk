import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import { settle } from './settle-helper'

// T-P1-0258 / F-S122-01：个人资料页「保存修改」必须走自助写口 PUT /api/auth/profile。
//
// 背景：旧代码调 PUT /api/users/${form.id}，该路由挂在 AdminAuthMiddleware 之后，
// staff/customer_service/viewer/manager 改自己的资料必得 403；/profile 对所有角色可见。
// 这里同时断言两件事：URL 是自助写口，body 不含 id/role 等字段。

const httpMock = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn() }))
vi.mock('@/utils/request', () => ({
  http: { get: httpMock.get, put: httpMock.put, post: httpMock.post }
}))

vi.mock('@/api/tenant', () => ({
  TenantApi: {
    getInfo: vi.fn().mockResolvedValue({ tenant_id: 1, tenant_code: 't1', status: 1 }),
    isMultiTenant: vi.fn().mockResolvedValue(false)
  }
}))

vi.mock('@/stores/permission', () => ({
  usePermissionStore: () => ({ menus: [], resetMenus: vi.fn(), ensureMenus: vi.fn(), menuPaths: [] })
}))

import Profile from '@/views/Profile.vue'
import i18n from '@/i18n'

const mountProfile = async () => {
  const wrapper = mount(Profile, {
    global: { plugins: [ElementPlus, createPinia(), i18n] }
  })
  await settle(wrapper)
  return wrapper
}

describe('Profile.vue 自助资料更新', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    httpMock.get.mockResolvedValue({
      id: 26,
      username: 'staff_user',
      real_name: '旧姓名',
      email: 'old@example.com',
      phone: '13800138000',
      role: 'staff',
      status: 1
    })
    httpMock.put.mockResolvedValue({ code: 0 })
  })

  it('保存修改调用 /api/auth/profile 且只带三个白名单字段', async () => {
    const wrapper = await mountProfile()

    // 绕过 el-form 的 validate（jsdom 下校验器不稳定），直接把 formRef 替身塞进去，
    // 让我们真正关注的是 onSave 发出的请求，而不是 ElementPlus 的表单渲染细节。
    wrapper.vm.formRef = { validate: vi.fn().mockResolvedValue(true) }
    wrapper.vm.form.real_name = '新姓名'
    wrapper.vm.form.email = 'new@example.com'
    wrapper.vm.form.phone = '13900139000'

    await wrapper.vm.onSave()
    await settle(wrapper)

    expect(httpMock.put).toHaveBeenCalledTimes(1)
    const [url, body] = httpMock.put.mock.calls[0]
    expect(url).toBe('/api/auth/profile')
    expect(body).toEqual({
      real_name: '新姓名',
      email: 'new@example.com',
      phone: '13900139000'
    })
    expect(Object.keys(body).sort()).toEqual(['email', 'phone', 'real_name'])
  })

  it('静态判据：保存处理函数不再出现管理员写口 /api/users/', async () => {
    const fs = await import('node:fs')
    const path = await import('node:path')
    const src = fs.readFileSync(path.resolve(process.cwd(), 'src/views/Profile.vue'), 'utf8')
    const marker = 'const onSave = async () =>'
    const start = src.indexOf(marker)
    expect(start).toBeGreaterThan(-1)
    const end = src.indexOf('const onChangePassword', start)
    const onSaveBody = src.slice(start, end > start ? end : undefined)

    expect(onSaveBody).toContain("http.put('/api/auth/profile'")
    expect(onSaveBody).not.toContain('/api/users/')
    expect(onSaveBody).not.toMatch(/http\.put\([^\n]*\$\{form\.id\}/)
  })
})
