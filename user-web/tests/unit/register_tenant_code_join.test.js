import { describe, it, expect, vi, beforeEach } from 'vitest'
import { createRequire } from 'node:module'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { settle } from './settle-helper'
import { createPinia } from 'pinia'

const { ElForm, ElFormItem } = createRequire(import.meta.url)('element-plus')

const httpMock = vi.hoisted(() => ({ post: vi.fn(), get: vi.fn() }))
vi.mock('@/utils/request', () => ({
  http: { post: httpMock.post, get: httpMock.get, put: vi.fn() }
}))

const tenantApi = vi.hoisted(() => ({ isMultiTenant: vi.fn(), getInfo: vi.fn() }))
vi.mock('@/api/tenant', () => ({
  TenantApi: { isMultiTenant: tenantApi.isMultiTenant, getInfo: tenantApi.getInfo }
}))

vi.mock('@/api/moduleMarket', () => ({
  regulatoryNotice: vi.fn().mockResolvedValue({
    notice: '告知内容',
    agreement_version: '2026-10-17.v1',
    required_fields: []
  })
}))

const userStoreMock = vi.hoisted(() => ({ login: vi.fn() }))
vi.mock('@/stores/user', () => ({
  useUserStore: () => ({ login: userStoreMock.login })
}))

vi.mock('@/stores/permission', () => ({
  usePermissionStore: () => ({ resetMenus: vi.fn() })
}))

import Register from '@/views/register/Register.vue'
import i18n from '@/i18n'

const routerMock = vi.hoisted(() => ({ push: vi.fn() }))
vi.mock('vue-router', () => ({
  useRouter: () => routerMock
}))

const mountRegister = async () => {
  const wrapper = mount(Register, {
    global: {
      plugins: [ElementPlus, createPinia(), i18n],
      stubs: { ElForm, ElFormItem }
    }
  })
  await settle(wrapper)
  return wrapper
}

const fillAccount = async (wrapper, { username, email, password }) => {
  await wrapper.find('input[placeholder*="3-32"]').setValue(username)
  await wrapper.find('input[placeholder*="至少 8 位"]').setValue(password)
  await wrapper.find('[data-testid="register-confirm-password"]').setValue(password)
  await wrapper.find('input[placeholder*="用于登录"]').setValue(email)
}

const fillRegistration = async (wrapper) => {
  await wrapper.find('input[placeholder*="营业执照"]').setValue('示例科技有限公司')
  await wrapper.find('input[placeholder*="负责人/法人姓名"]').setValue('张负责人')
  await wrapper.find('input[placeholder*="手机号或固定电话"]').setValue('13800138000')
  await wrapper.find('input[placeholder*="监管问询联系"]').setValue('四川省成都市高新区天府大道 1 号')
  await settle(wrapper)
}

const clickNext = async (wrapper) => {
  const nextBtn = wrapper.findAll('button').find((b) => b.text().includes('下一步'))
  await nextBtn.trigger('click')
  await settle(wrapper)
}

const goToLastStep = async (wrapper) => {
  await clickNext(wrapper)
  await fillRegistration(wrapper)
  await clickNext(wrapper)
  await wrapper.find('input[type="checkbox"]').setValue(true)
  await settle(wrapper)
}

const clickSubmit = async (wrapper) => {
  const submitBtn = wrapper.findAll('button').find((b) => b.text().includes('完成注册'))
  await submitBtn.trigger('click')
  await settle(wrapper)
}

describe('register/Register.vue 租户代码', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    httpMock.get.mockResolvedValue({})
    userStoreMock.login.mockImplementation(() => {})
  })

  it('SaaS 形态：渲染租户代码输入框', async () => {
    tenantApi.isMultiTenant.mockResolvedValue(true)
    const wrapper = await mountRegister()
    const text = wrapper.text()
    expect(text).toContain('租户代码')
    expect(wrapper.find('input[placeholder*="加入已有商户"]').exists()).toBe(true)
  })

  it('私域形态：不渲染租户代码输入框', async () => {
    tenantApi.isMultiTenant.mockResolvedValue(false)
    const wrapper = await mountRegister()
    expect(wrapper.text()).not.toContain('租户代码')
    expect(wrapper.find('input[placeholder*="加入已有商户"]').exists()).toBe(false)
  })

  it('开户登记留空时停留在第二步并显示必填错误', async () => {
    tenantApi.isMultiTenant.mockResolvedValue(false)
    const wrapper = await mountRegister()
    await fillAccount(wrapper, { username: 'staff', email: 'staff@x.com', password: 'Hive@Test123' })
    await clickNext(wrapper)
    await clickNext(wrapper)

    expect(wrapper.find('input[placeholder*="营业执照"]').isVisible()).toBe(true)
    expect(wrapper.find('input[type="checkbox"]').isVisible()).toBe(false)
    await vi.waitFor(() => {
      const errors = wrapper.findAll('.el-form-item__error').map((error) => error.text())
      expect(errors).toEqual(expect.arrayContaining([
        '请输入公司名称', '请输入负责人/法人姓名', '请输入手机号', '请输入通信地址'
      ]))
    })
    expect(httpMock.post).not.toHaveBeenCalled()
  })

  it('开户登记格式不合法时阻止前进，纠正后可继续', async () => {
    tenantApi.isMultiTenant.mockResolvedValue(false)
    const wrapper = await mountRegister()
    await fillAccount(wrapper, { username: 'staff', email: 'staff@x.com', password: 'Hive@Test123' })
    await clickNext(wrapper)
    await fillRegistration(wrapper)
    await wrapper.find('input[placeholder*="营业执照"]').setValue('甲')
    await wrapper.find('input[placeholder*="负责人/法人姓名"]').setValue('张')
    await wrapper.find('input[placeholder*="手机号或固定电话"]').setValue('123')
    await clickNext(wrapper)

    expect(wrapper.find('input[placeholder*="营业执照"]').isVisible()).toBe(true)
    await vi.waitFor(() => {
      const errors = wrapper.findAll('.el-form-item__error').map((error) => error.text())
      expect(errors).toEqual(expect.arrayContaining([
        '名称长度需为 2-100 个字符', '姓名长度需为 2-32 个字符',
        '手机号格式不正确（中国大陆手机号，兼容 +86）'
      ]))
    })
    expect(httpMock.post).not.toHaveBeenCalled()

    await fillRegistration(wrapper)
    await clickNext(wrapper)
    expect(wrapper.find('input[type="checkbox"]').isVisible()).toBe(true)
    expect(httpMock.post).not.toHaveBeenCalled()
  })

  it('确认页提交时开户登记失效会返回第二步且不发请求', async () => {
    tenantApi.isMultiTenant.mockResolvedValue(false)
    const wrapper = await mountRegister()
    await fillAccount(wrapper, { username: 'staff', email: 'staff@x.com', password: 'Hive@Test123' })
    await goToLastStep(wrapper)
    await wrapper.find('input[placeholder*="营业执照"]').setValue('')
    await clickSubmit(wrapper)

    expect(wrapper.find('input[placeholder*="营业执照"]').isVisible()).toBe(true)
    await vi.waitFor(() => expect(wrapper.find('.el-form-item__error').text()).toBe('请输入公司名称'))
    expect(httpMock.post).not.toHaveBeenCalled()
  })

  it('确认页提交时账户信息失效会返回第一步且不发请求', async () => {
    tenantApi.isMultiTenant.mockResolvedValue(false)
    const wrapper = await mountRegister()
    await fillAccount(wrapper, { username: 'staff', email: 'staff@x.com', password: 'Hive@Test123' })
    await goToLastStep(wrapper)
    await wrapper.find('input[placeholder*="用于登录"]').setValue('invalid-email')
    await clickSubmit(wrapper)

    expect(wrapper.find('input[placeholder*="用于登录"]').isVisible()).toBe(true)
    await vi.waitFor(() => expect(wrapper.find('.el-form-item__error').text()).toBe('邮箱格式不正确'))
    expect(httpMock.post).not.toHaveBeenCalled()
  })

  it('填了租户代码 → 走 /api/auth/register 且带上 tenant_code', async () => {
    tenantApi.isMultiTenant.mockResolvedValue(true)
    httpMock.post.mockResolvedValue({
      token: 'jwt-join',
      user: { id: 99, username: 'staff', email: 'staff@x.com', role: 'user' },
      tenant_id: 18,
      tenant_code: 'tz3rmdj'
    })

    const wrapper = await mountRegister()
    await fillAccount(wrapper, { username: 'staff', email: 'staff@x.com', password: 'Hive@Test123' })
    await wrapper.find('input[placeholder*="加入已有商户"]').setValue('tz3rmdj')
    await settle(wrapper)
    await goToLastStep(wrapper)
    await clickSubmit(wrapper)

    const calls = httpMock.post.mock.calls
    const joinCall = calls.find((c) => c[0] === '/api/auth/register')
    const openCall = calls.find((c) => c[0] === '/api/tenant/register')
    expect(joinCall, '应调用 /api/auth/register').toBeTruthy()
    expect(openCall, '不应调用 /api/tenant/register').toBeFalsy()
    expect(joinCall[1].tenant_code).toBe('tz3rmdj')
    expect(joinCall[1].username).toBe('staff')
    expect(joinCall[1].real_name).toBe('张负责人')
    expect(userStoreMock.login).toHaveBeenCalled()
    expect(userStoreMock.login.mock.calls[0][0].tenant_code).toBe('tz3rmdj')
  })

  it('留空租户代码 → 仍走 /api/tenant/register 开户路径', async () => {
    tenantApi.isMultiTenant.mockResolvedValue(true)
    httpMock.post.mockResolvedValue({
      tenant_id: 30, tenant_code: 'tnew123', token: 'jwt-open'
    })

    const wrapper = await mountRegister()
    await fillAccount(wrapper, { username: 'boss', email: 'boss@x.com', password: 'Hive@Test123' })
    await settle(wrapper)
    await goToLastStep(wrapper)
    await clickSubmit(wrapper)

    const calls = httpMock.post.mock.calls
    const openCall = calls.find((c) => c[0] === '/api/tenant/register')
    const joinCall = calls.find((c) => c[0] === '/api/auth/register')
    expect(openCall, '应调用 /api/tenant/register').toBeTruthy()
    expect(joinCall, '不应调用 /api/auth/register').toBeFalsy()
    expect(openCall[1].tenant_code).toBeUndefined()
    expect(openCall[1].legal_person).toBe('张负责人')
  })

  it('私域形态提交 → 走 /api/auth/register 且不带 tenant_code', async () => {
    tenantApi.isMultiTenant.mockResolvedValue(false)
    httpMock.post.mockResolvedValue({
      token: 'jwt-site',
      user: { id: 7, username: 'siteuser', email: 'site@x.com', role: 'user' },
      tenant_id: 1
    })

    const wrapper = await mountRegister()
    await fillAccount(wrapper, { username: 'siteuser', email: 'site@x.com', password: 'Hive@Test123' })
    await goToLastStep(wrapper)
    await clickSubmit(wrapper)

    const calls = httpMock.post.mock.calls
    const siteCall = calls.find((c) => c[0] === '/api/auth/register')
    const openCall = calls.find((c) => c[0] === '/api/tenant/register')
    expect(siteCall, '应调用 /api/auth/register').toBeTruthy()
    expect(openCall, '不应调用 /api/tenant/register').toBeFalsy()
    expect(siteCall[1].tenant_code).toBeUndefined()
    expect(siteCall[1].real_name).toBe('张负责人')
    expect(userStoreMock.login).toHaveBeenCalled()
  })
})
