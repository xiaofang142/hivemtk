import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { createRequire } from 'node:module'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage, ElNotification } from 'element-plus'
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

let registerWrapper

afterEach(() => {
  registerWrapper?.unmount()
  ElMessage.closeAll()
  ElNotification.closeAll()
})

const mountRegister = async () => {
  const wrapper = mount(Register, {
    global: {
      plugins: [ElementPlus, createPinia(), i18n],
      stubs: { ElForm, ElFormItem }
    }
  })
  registerWrapper = wrapper
  await settle(wrapper)
  return wrapper
}

const fillAccount = async (wrapper, { username, email, password }) => {
  await wrapper.find('input[placeholder*="3-"]').setValue(username)
  await wrapper.find('input[placeholder*="8"]').setValue(password)
  await wrapper.find('[data-testid="register-confirm-password"]').setValue(password)
  await wrapper.find('input[placeholder*="用于登录"]').setValue(email)
}

const fillRegistration = async (wrapper) => {
  await wrapper.find('input[placeholder*="营业执照"]').setValue('示例科技有限公司')
  await wrapper.find('input[placeholder*="负责人/法人姓名"]').setValue('张负责人')
  await wrapper.get('input[placeholder*="中国大陆手机号"]').setValue('13800138000')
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

  it('密码与确认密码默认掩码', async () => {
    tenantApi.isMultiTenant.mockResolvedValue(false)
    const wrapper = await mountRegister()
    expect(wrapper.find('input[placeholder*="8"]').attributes('type')).toBe('password')
    expect(wrapper.find('[data-testid="register-confirm-password"]').attributes('type')).toBe('password')
  })

  it.each([
    ['私域用户名特殊字符', false, '', '!!!', 'Hive@Test123'],
    ['私域用户名超过二十位', false, '', 'a'.repeat(21), 'Hive@Test123'],
    ['私域密码缺大写', false, '', 'staff', 'lowercase123'],
    ['私域密码缺小写', false, '', 'staff', 'UPPERCASE123'],
    ['私域密码缺数字', false, '', 'staff', 'PasswordOnly'],
    ['私域密码不足八位', false, '', 'staff', 'Hive123'],
    ['加入租户用户名含点', true, 'tenant-a', 'staff.name', 'Hive@Test123'],
    ['加入租户密码缺大写', true, 'tenant-a', 'staff', 'lowercase123'],
    ['开户用户名特殊字符', true, '', '!!!', 'lowercase123'],
    ['开户用户名超过三十二位', true, '', 'a'.repeat(33), 'lowercase123'],
    ['开户密码超过六十四位', true, '', 'staff', 'a'.repeat(65)],
    ['开户密码超过六十四字节', true, '', 'staff', 'é'.repeat(33)]
  ])('%s停留账户信息且不发请求', async (_label, multiTenant, tenantCode, username, password) => {
    tenantApi.isMultiTenant.mockResolvedValue(multiTenant)
    const wrapper = await mountRegister()
    if (multiTenant) await wrapper.find('input[placeholder*="加入已有商户"]').setValue(tenantCode)
    await fillAccount(wrapper, { username, email: 'staff@x.com', password })
    await clickNext(wrapper)

    expect(wrapper.find('input[placeholder*="3-"]').isVisible()).toBe(true)
    expect(wrapper.find('input[placeholder*="营业执照"]').isVisible()).toBe(false)
    await vi.waitFor(() => expect(wrapper.find('.el-form-item__error').text()).not.toBe(''))
    expect(httpMock.post).not.toHaveBeenCalled()
  })

  it.each([
    ['私域二十位用户名', false, '', 'a'.repeat(20), 'Aa123456'],
    ['私域密码无新增六十四位上限', false, '', 'staff', `Aa1${'x'.repeat(62)}`],
    ['加入租户合法账号', true, 'tenant-a', 'staff_1', 'Aa123456'],
    ['开户三十二位用户名含点和短横线', true, '', `a_.-${'x'.repeat(28)}`, 'lowercase'],
    ['开户用户名按服务端规则忽略首尾空白', true, '', '  staff.name  ', 'lowercase'],
    ['空白租户代码仍走开户规则', true, '   ', 'staff.name', 'lowercase'],
    ['开户六十四位密码', true, '', 'staff', 'a'.repeat(64)],
    ['开户六十四字节密码', true, '', 'staff', 'é'.repeat(32)]
  ])('%s允许继续且不发请求', async (_label, multiTenant, tenantCode, username, password) => {
    tenantApi.isMultiTenant.mockResolvedValue(multiTenant)
    const wrapper = await mountRegister()
    if (multiTenant) await wrapper.find('input[placeholder*="加入已有商户"]').setValue(tenantCode)
    await fillAccount(wrapper, { username, email: 'staff@x.com', password })
    await clickNext(wrapper)

    expect(wrapper.find('input[placeholder*="营业执照"]').isVisible()).toBe(true)
    expect(httpMock.post).not.toHaveBeenCalled()
  })

  it.each([
    ['用户名特殊字符', '!!!', 'Hive@Test123'],
    ['密码缺大写', 'staff', 'lowercase123']
  ])('确认页重新校验%s并返回账户信息', async (_label, username, password) => {
    tenantApi.isMultiTenant.mockResolvedValue(false)
    const wrapper = await mountRegister()
    await fillAccount(wrapper, { username: 'staff', email: 'staff@x.com', password: 'Hive@Test123' })
    await goToLastStep(wrapper)
    await fillAccount(wrapper, { username, email: 'staff@x.com', password })
    await clickSubmit(wrapper)

    expect(wrapper.find('input[placeholder*="3-"]').isVisible()).toBe(true)
    await vi.waitFor(() => expect(wrapper.find('.el-form-item__error').text()).not.toBe(''))
    expect(httpMock.post).not.toHaveBeenCalled()
  })

  it('确认页改为加入租户时重新应用实际提交分支的账户规则', async () => {
    tenantApi.isMultiTenant.mockResolvedValue(true)
    const wrapper = await mountRegister()
    await fillAccount(wrapper, { username: 'staff.name', email: 'staff@x.com', password: 'lowercase' })
    await goToLastStep(wrapper)
    await wrapper.find('input[placeholder*="加入已有商户"]').setValue('tenant-a')
    await clickSubmit(wrapper)

    expect(wrapper.find('input[placeholder*="3-"]').isVisible()).toBe(true)
    expect(httpMock.post).not.toHaveBeenCalled()
  })

  it('确认页开户密码超出上限时返回账户信息且不发请求', async () => {
    tenantApi.isMultiTenant.mockResolvedValue(true)
    const wrapper = await mountRegister()
    await fillAccount(wrapper, { username: 'staff.name', email: 'staff@x.com', password: 'lowercase' })
    await goToLastStep(wrapper)
    await fillAccount(wrapper, { username: 'staff.name', email: 'staff@x.com', password: 'a'.repeat(65) })
    await clickSubmit(wrapper)

    expect(wrapper.find('input[placeholder*="3-"]').isVisible()).toBe(true)
    expect(httpMock.post).not.toHaveBeenCalled()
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
    await wrapper.get('input[placeholder*="中国大陆手机号"]').setValue('010-00000000')
    await wrapper.find('input[placeholder*="选填，填写后须为"]').setValue('123')
    await clickNext(wrapper)

    expect(wrapper.find('input[placeholder*="营业执照"]').isVisible()).toBe(true)
    await vi.waitFor(() => {
      const errors = wrapper.findAll('.el-form-item__error').map((error) => error.text())
      expect(errors).toEqual(expect.arrayContaining([
        '名称长度需为 2-100 个字符', '姓名长度需为 2-32 个字符',
        '手机号格式不正确（中国大陆手机号，兼容 +86）',
        '统一社会信用代码应为 18 位数字或大写字母（不含 I、O、S、V、Z）'
      ]))
    })
    expect(httpMock.post).not.toHaveBeenCalled()

    await fillRegistration(wrapper)
    await wrapper.get('input[placeholder*="中国大陆手机号"]').setValue('+8613800138000')
    await wrapper.find('input[placeholder*="选填，填写后须为"]').setValue('91330100MA2XXXXX1A')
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
      tenant_id: 30, tenant_code: 'tnew123', user_id: 31, token: 'jwt-open'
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
    expect(userStoreMock.login).toHaveBeenCalled()
    expect(userStoreMock.login.mock.calls[0][0].id).toBe(31)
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
