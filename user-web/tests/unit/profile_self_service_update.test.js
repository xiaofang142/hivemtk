import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import { settle } from './settle-helper'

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

  it('重置无效草稿后恢复已保存的值并清除校验提示', async () => {
    const wrapper = await mountProfile()
    const clearValidate = vi.fn()
    wrapper.vm.formRef = { clearValidate }
    wrapper.vm.form.email = 'invalid'
    expect(httpMock.put).not.toHaveBeenCalled()
    await wrapper.vm.loadProfile()
    await settle(wrapper)
    expect(wrapper.vm.form.email).toBe('old@example.com')
    expect(clearValidate).toHaveBeenCalledOnce()
    wrapper.unmount()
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
