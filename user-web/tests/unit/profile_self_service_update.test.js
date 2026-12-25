import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import { createPinia } from 'pinia'
import EmployeeNotifyIdentitySelect from '@/components/EmployeeNotifyIdentitySelect.vue'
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

const currentUser = {
  id: 26,
  username: 'staff_user',
  real_name: '旧姓名',
  email: 'old@example.com',
  phone: '13800138000',
  role: 'staff',
  status: 1
}

const channelGroupsResponse = {
  list: [
    { id: 1, group_code: 'wecom', name: '企业微信', capabilities: { notify_external: true, notify_identity: true, notify_sender: true } },
    { id: 2, group_code: 'feishu', name: '飞书', capabilities: { notify_external: true, notify_identity: true, notify_sender: true } },
    { id: 3, group_code: 'telegram', name: 'Telegram', capabilities: { notify_external: true, notify_identity: true, notify_sender: true, notify_identity_format: 'signed_int64' } }
  ]
}

const emptyIdentityOptions = {
  data: {
    channels: {
      wecom: { options: [], available: false, reason: '' },
      feishu: { options: [], available: false, reason: '' },
      telegram: { options: [], available: false, reason: '' }
    }
  }
}

const mockNotifyHttp = ({ notifySettings, identityOptions = emptyIdentityOptions, currentUserOverride = currentUser }) => {
  httpMock.get.mockImplementation(async (url) => {
    if (url === '/api/auth/current-user') return currentUserOverride
    if (url === '/api/channel-groups/options') return channelGroupsResponse
    if (url === '/api/auth/notify-settings') return notifySettings
    if (url === '/api/auth/notify-settings/identity-options') return identityOptions
    return {}
  })
}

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
    httpMock.get.mockImplementation(async (url) => {
      if (url === '/api/channel-groups/options') return channelGroupsResponse
      return {
        id: 26,
        username: 'staff_user',
        real_name: '旧姓名',
        email: 'old@example.com',
        phone: '13800138000',
        role: 'staff',
        status: 1
      }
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

  it('密码输入框默认掩码，姓名规则允许 2-50 个字符', async () => {
    const wrapper = await mountProfile()
    try {
      expect(wrapper.find('input[placeholder="请输入当前密码"]').attributes('type')).toBe('password')
      expect(wrapper.find('input[placeholder="至少 8 位，含大小写字母+数字"]').attributes('type')).toBe('password')
      expect(wrapper.find('input[placeholder="再次输入新密码"]').attributes('type')).toBe('password')
      const realNameRule = wrapper.vm.rules.real_name[0]
      const run = (value) => new Promise((resolve) => realNameRule.validator({}, value, (err) => resolve(err)))
      expect(await run('ab')).toBeUndefined()
      expect(await run('a'.repeat(50))).toBeUndefined()
      expect((await run('a'))?.message).toBe('姓名长度需为 2-50 个字符')
      expect((await run('a'.repeat(51)))?.message).toBe('姓名长度需为 2-50 个字符')
      expect((await run('   '))?.message).toBe('请输入姓名')
    } finally {
      wrapper.unmount()
    }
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

  it('通知就绪标签区分未启用与未就绪，保存成功使用本地化文案', async () => {
    i18n.global.locale.value = 'zh'
    const success = vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
    const settings = {
      channels: ['wecom'],
      event_types: ['lead_discovery'],
      notify_identities: { wecom: 'zhangsan' },
      readiness_gaps: [],
      configured: true,
      channel_ready: { in_app: false, wecom: false, feishu: true, telegram: false },
    }
    mockNotifyHttp({ notifySettings: settings })
    httpMock.put.mockResolvedValue(settings)
    const wrapper = await mountProfile()
    try {
      const text = wrapper.text()
      expect(text).toContain('站内：未启用')
      expect(text).toContain('企业微信：未就绪')
      expect(text).toContain('飞书：未启用')
      expect(text).toContain('Telegram：未启用')
      expect(text).not.toContain(i18n.global.t('employeeNotify.senderNotConfigured'))
      await wrapper.get('[data-testid="self-notify-save"]').trigger('click')
      await settle(wrapper)
      expect(httpMock.put).toHaveBeenCalledWith('/api/auth/notify-settings', expect.objectContaining({
        channels: ['wecom'],
        notify_identities: expect.objectContaining({ wecom: 'zhangsan' })
      }))
      expect(success).toHaveBeenCalledWith(i18n.global.t('employeeNotify.selfSaveSuccess'))
      expect(success).not.toHaveBeenCalledWith('保存配置成功')
    } finally {
      success.mockRestore()
      wrapper.unmount()
    }
  })

  it('通知身份选项加载失败时展示失败原因并允许手动输入', async () => {
    i18n.global.locale.value = 'zh'
    httpMock.get.mockImplementation(async (url) => {
      if (url === '/api/auth/current-user') return currentUser
      if (url === '/api/channel-groups/options') return channelGroupsResponse
      if (url === '/api/auth/notify-settings') {
        return {
          channels: ['wecom'],
          event_types: ['lead_discovery'],
          notify_identities: {},
          readiness_gaps: [],
          configured: true,
          channel_ready: { in_app: true, wecom: false, feishu: false, telegram: false },
        }
      }
      if (url === '/api/auth/notify-settings/identity-options') throw new Error('offline')
      return {}
    })
    const wrapper = await mountProfile()
    try {
      const selects = wrapper.findAllComponents(EmployeeNotifyIdentitySelect)
      expect(selects).toHaveLength(3)
      const expectedReason = i18n.global.t('employeeNotify.identityLoadFailed')
      expect(selects[0].props('reason')).toBe(expectedReason)
      expect(wrapper.text()).toContain(expectedReason)
    } finally {
      wrapper.unmount()
    }
  })

  it('编辑通知偏好后隐藏过时的配置检查', async () => {
    i18n.global.locale.value = 'zh'
    mockNotifyHttp({
      notifySettings: {
        channels: ['wecom'],
        event_types: ['lead_discovery'],
        notify_identities: {},
        readiness_gaps: ['未配置企业微信发送应用'],
        configured: true,
        channel_ready: { in_app: true, wecom: false, feishu: false, telegram: false },
      }
    })
    const wrapper = await mountProfile()
    try {
      expect(wrapper.text()).toContain('未配置企业微信发送应用')
      wrapper.vm.notifyForm.notify_identities.wecom = 'zhangsan'
      await settle(wrapper)
      expect(wrapper.text()).not.toContain('未配置企业微信发送应用')
    } finally {
      wrapper.unmount()
    }
  })

  it('通知设置加载完成前禁止保存，避免默认值覆盖', async () => {
    let resolveSettings
    httpMock.get.mockImplementation((url) => {
      if (url === '/api/auth/current-user') return Promise.resolve(currentUser)
      if (url === '/api/channel-groups/options') return Promise.resolve(channelGroupsResponse)
      if (url === '/api/auth/notify-settings') return new Promise((resolve) => { resolveSettings = resolve })
      if (url === '/api/auth/notify-settings/identity-options') return Promise.resolve(emptyIdentityOptions)
      return Promise.resolve({})
    })
    const wrapper = await mountProfile()
    try {
      const save = wrapper.get('[data-testid="self-notify-save"]')
      expect(save.attributes('disabled')).toBeDefined()
      await wrapper.vm.onSaveNotifySettings()
      expect(httpMock.put).not.toHaveBeenCalled()
      resolveSettings({
        channels: ['in_app'],
        event_types: ['lead_discovery'],
        notify_identities: {},
        readiness_gaps: [],
        configured: true,
        channel_ready: { in_app: true, wecom: false, feishu: false, telegram: false },
      })
      await settle(wrapper)
      expect(save.attributes('disabled')).toBeUndefined()
    } finally {
      wrapper.unmount()
    }
  })

  it('通知设置加载失败时显示内联告警并禁止保存，重试成功后恢复', async () => {
    i18n.global.locale.value = 'zh'
    const error = vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
    let calls = 0
    httpMock.get.mockImplementation((url) => {
      if (url === '/api/auth/current-user') return Promise.resolve(currentUser)
      if (url === '/api/channel-groups/options') return Promise.resolve(channelGroupsResponse)
      if (url === '/api/auth/notify-settings') {
        calls += 1
        if (calls === 1) return Promise.reject(new Error('offline'))
        return Promise.resolve({
          channels: ['wecom'],
          event_types: ['lead_discovery'],
          notify_identities: { wecom: 'zhangsan' },
          readiness_gaps: [],
          configured: true,
          channel_ready: { in_app: true, wecom: true, feishu: false, telegram: false },
        })
      }
      if (url === '/api/auth/notify-settings/identity-options') return Promise.resolve(emptyIdentityOptions)
      return Promise.resolve({})
    })
    const wrapper = await mountProfile()
    try {
      expect(wrapper.get('[data-testid="self-notify-load-failed"]').text())
        .toContain(i18n.global.t('employeeNotify.detailLoadFailed'))
      expect(wrapper.get('[data-testid="self-notify-save"]').attributes('disabled')).toBeDefined()
      await wrapper.get('[data-testid="self-notify-retry"]').trigger('click')
      await settle(wrapper)
      expect(wrapper.find('[data-testid="self-notify-load-failed"]').exists()).toBe(false)
      expect(wrapper.get('[data-testid="self-notify-save"]').attributes('disabled')).toBeUndefined()
      expect(wrapper.text()).toContain('企业微信：就绪')
    } finally {
      error.mockRestore()
      wrapper.unmount()
    }
  })

  it('通知设置保存中重复点击只提交一次', async () => {
    let resolveSave
    mockNotifyHttp({
      notifySettings: {
        channels: ['in_app'],
        event_types: ['lead_discovery'],
        notify_identities: {},
        readiness_gaps: [],
        configured: true,
        channel_ready: { in_app: true, wecom: false, feishu: false, telegram: false },
      }
    })
    httpMock.put.mockImplementation(() => new Promise((resolve) => { resolveSave = resolve }))
    const wrapper = await mountProfile()
    try {
      const first = wrapper.vm.onSaveNotifySettings()
      const second = wrapper.vm.onSaveNotifySettings()
      expect(httpMock.put).toHaveBeenCalledTimes(1)
      resolveSave({
        channels: ['in_app'],
        event_types: ['lead_discovery'],
        notify_identities: {},
        readiness_gaps: [],
        configured: true,
        channel_ready: { in_app: true, wecom: false, feishu: false, telegram: false },
      })
      await Promise.all([first, second])
      await settle(wrapper)
      expect(httpMock.put).toHaveBeenCalledTimes(1)
    } finally {
      wrapper.unmount()
    }
  })

  it('通知设置与身份选项的迟到响应不覆盖最新结果', async () => {
    let resolveSettingsFirst
    let resolveSettingsSecond
    let resolveIdentityFirst
    let resolveIdentitySecond
    let settingsCalls = 0
    let identityCalls = 0
    httpMock.get.mockImplementation((url) => {
      if (url === '/api/auth/current-user') return Promise.resolve(currentUser)
      if (url === '/api/channel-groups/options') return Promise.resolve(channelGroupsResponse)
      if (url === '/api/auth/notify-settings') {
        settingsCalls += 1
        if (settingsCalls === 1) return new Promise((resolve) => { resolveSettingsFirst = resolve })
        return new Promise((resolve) => { resolveSettingsSecond = resolve })
      }
      if (url === '/api/auth/notify-settings/identity-options') {
        identityCalls += 1
        if (identityCalls === 1) return new Promise((resolve) => { resolveIdentityFirst = resolve })
        return new Promise((resolve) => { resolveIdentitySecond = resolve })
      }
      return Promise.resolve({})
    })
    const wrapper = await mountProfile()
    try {
      wrapper.vm.loadNotifySettings()
      await settle(wrapper)
      resolveSettingsSecond({
        channels: ['feishu'],
        event_types: ['lead_discovery'],
        notify_identities: {},
        readiness_gaps: [],
        configured: true,
        channel_ready: { in_app: false, wecom: false, feishu: true, telegram: false },
      })
      resolveIdentitySecond({
        data: {
          channels: {
            wecom: { options: [{ value: 'second', label: '新成员' }], available: true, reason: '' },
            feishu: { options: [], available: false, reason: '' },
            telegram: { options: [], available: false, reason: '' }
          }
        }
      })
      await settle(wrapper)
      expect(wrapper.vm.notifyForm.channels).toEqual(['feishu'])
      expect(wrapper.findAllComponents(EmployeeNotifyIdentitySelect)[0].props('options'))
        .toEqual([{ value: 'second', label: '新成员' }])

      resolveSettingsFirst({
        channels: ['in_app'],
        event_types: ['lead_discovery'],
        notify_identities: {},
        readiness_gaps: [],
        configured: true,
        channel_ready: { in_app: true, wecom: false, feishu: false, telegram: false },
      })
      resolveIdentityFirst({
        data: {
          channels: {
            wecom: { options: [{ value: 'stale', label: '旧成员' }], available: true, reason: '' },
            feishu: { options: [], available: false, reason: '' },
            telegram: { options: [], available: false, reason: '' }
          }
        }
      })
      await settle(wrapper)
      expect(wrapper.vm.notifyForm.channels).toEqual(['feishu'])
      expect(wrapper.findAllComponents(EmployeeNotifyIdentitySelect)[0].props('options'))
        .toEqual([{ value: 'second', label: '新成员' }])
    } finally {
      wrapper.unmount()
    }
  })
})
