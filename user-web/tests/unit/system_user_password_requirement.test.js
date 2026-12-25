import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createRequire } from 'node:module'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import ElementPlus, { ElMessage, ElMessageBox } from 'element-plus'
import UserList from '@/views/system/UserList.vue'
import EmployeeNotifyIdentitySelect from '@/components/EmployeeNotifyIdentitySelect.vue'
import zh from '@/i18n/locales/zh.json'
import en from '@/i18n/locales/en.json'
import { settle, settleBody } from './settle-helper'

const { ElForm, ElFormItem } = createRequire(import.meta.url)('element-plus')

const accounts = vi.hoisted(() => ({
  listSystemUsers: vi.fn(),
  getSystemUserStats: vi.fn(),
  createSystemUser: vi.fn(),
  updateSystemUser: vi.fn(),
  deleteSystemUser: vi.fn(),
  resetSystemUserPassword: vi.fn(),
  getEmployeeNotifyOverview: vi.fn(),
  getUserNotifySettings: vi.fn(),
  updateUserNotifySettings: vi.fn(),
  getTenantNotifySettings: vi.fn(),
  updateTenantNotifySettings: vi.fn(),
  getNotifyIdentityOptions: vi.fn()
}))
vi.mock('@/api/systemUser.js', () => accounts)

const channelGroupsPayload = vi.hoisted(() => ({
  list: [
    { id: 1, group_code: 'wecom', name: '企业微信', capabilities: { notify_external: true, notify_identity: true, notify_sender: true } },
    { id: 2, group_code: 'feishu', name: '飞书', capabilities: { notify_external: true, notify_identity: true, notify_sender: true } },
    { id: 3, group_code: 'telegram', name: 'Telegram', capabilities: { notify_external: true, notify_identity: true, notify_sender: true, notify_identity_format: 'signed_int64' } }
  ]
}))
vi.mock('@/api/channelGroup', () => ({
  listChannelGroupOptions: vi.fn().mockResolvedValue(channelGroupsPayload),
  listChannelGroups: vi.fn().mockResolvedValue(channelGroupsPayload)
}))

let wrapper
let translations

beforeEach(() => {
  vi.clearAllMocks()
  accounts.listSystemUsers.mockResolvedValue({ list: [], total: 0 })
  accounts.getSystemUserStats.mockResolvedValue({ total: 0, admins: 0, customer_service: 0, staff: 0, disabled: 0 })
  accounts.getEmployeeNotifyOverview.mockResolvedValue({ data: [] })
  accounts.updateUserNotifySettings.mockResolvedValue({})
  accounts.getNotifyIdentityOptions.mockResolvedValue({
    data: {
      channels: {
        wecom: { options: [{ value: 'zhangsan', label: '张三（zhangsan）' }], available: true, reason: '' },
        feishu: { options: [{ value: 'ou_test', label: '测试（ou_test）' }], available: true, reason: '' },
        telegram: { options: [{ value: '-10012345678901234', label: '通知群（-10012345678901234）' }], available: true, reason: '' }
      }
    }
  })
})

afterEach(() => {
  wrapper?.unmount()
  document.body.replaceChildren()
})

async function openCreate(locale = 'zh') {
  translations = createI18n({ legacy: false, locale, messages: { zh, en } })
  wrapper = mount(UserList, {
    attachTo: document.body,
    global: { plugins: [createPinia(), ElementPlus, translations], stubs: { ElForm, ElFormItem } }
  })
  await settle(wrapper)
  await wrapper.get('.header-card button').trigger('click')
  await settleBody()
}

function field(prop) {
  const item = wrapper.findAllComponents({ name: 'ElFormItem' }).find(candidate => candidate.props('prop') === prop)
  expect(item, prop).toBeTruthy()
  return item
}

async function setIdentity(testId, value) {
  const select = wrapper.get(`[data-testid="${testId}"]`).findComponent({ name: 'ElSelect' })
  select.vm.$emit('update:modelValue', value)
  await settleBody()
}

describe('系统账号初始密码要求', () => {
  it.each(['zh', 'en'])('%s 占位说明必填密码要求，与校验提示一致', async locale => {
    await openCreate(locale)

    expect(field('password').get('input').attributes('placeholder')).toBe(translations.global.t('systemUser.passwordPlaceholder'))
    expect(field('password').get('input').attributes('type')).toBe('password')
    expect(accounts.createSystemUser).not.toHaveBeenCalled()
  })

  it.each([
    ['空密码', ''],
    ['不足 8 字符', 'short'],
    ['超过 64 字符', 'x'.repeat(65)]
  ])('%s 时显示密码要求并阻止账号创建', async (_label, password) => {
    await openCreate()
    await field('username').get('input').setValue('audit-member')
    await field('name').get('input').setValue('审计测试')
    await field('email').get('input').setValue('audit@example.test')
    await field('phone').get('input').setValue('13800138000')
    await field('password').get('input').setValue(password)
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await vi.waitFor(() => {
      expect(field('password').get('.el-form-item__error').text()).toBe(translations.global.t('systemUser.passwordPlaceholder'))
    })
    await settleBody()

    expect(field('password').get('.el-form-item__error').text()).toBe(translations.global.t('systemUser.passwordPlaceholder'))
    expect(accounts.createSystemUser).not.toHaveBeenCalled()
    expect(accounts.updateSystemUser).not.toHaveBeenCalled()
    expect(wrapper.get('.el-dialog').isVisible()).toBe(true)
  })

  it.each(['password123', 'PASSWORD123', 'ValidPassword'])('密码 %s 缺少大小写字母或数字时阻止创建', async password => {
    await openCreate()
    await field('username').get('input').setValue('audit-member')
    await field('name').get('input').setValue('审计测试')
    await field('email').get('input').setValue('audit@example.test')
    await field('phone').get('input').setValue('13800138000')
    await field('password').get('input').setValue(password)
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settleBody()

    expect(accounts.createSystemUser).not.toHaveBeenCalled()
  })

  it.each(['not-a-chat', '0', '9223372036854775808', '-9223372036854775809'])('无效 Telegram chat_id %s 阻止账号创建', async telegramChatID => {
    await openCreate()
    await field('username').get('input').setValue('audit-member')
    await field('name').get('input').setValue('审计测试')
    await field('email').get('input').setValue('audit@example.test')
    await field('phone').get('input').setValue('13800138000')
    await field('password').get('input').setValue('ValidPass123')
    await setIdentity('notify-telegram-select', telegramChatID)
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settleBody()

    expect(accounts.createSystemUser).not.toHaveBeenCalled()
    expect(wrapper.get('.el-dialog').isVisible()).toBe(true)
  })

  it('群聊负数 ID 以字符串提交，去除通知地址两端的空格', async () => {
    await openCreate()
    await field('username').get('input').setValue('audit-member')
    await field('name').get('input').setValue('审计测试')
    await field('email').get('input').setValue('audit@example.test')
    await field('phone').get('input').setValue('13800138000')
    await field('password').get('input').setValue('ValidPass123')
    await setIdentity('notify-wecom-select', ' zhangsan ')
    await setIdentity('notify-feishu-select', ' ou_test ')
    await setIdentity('notify-telegram-select', ' -10012345678901234 ')
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settleBody()
    expect(accounts.createSystemUser).toHaveBeenCalledWith(expect.objectContaining({
      notify_identities: { wecom: 'zhangsan', feishu: 'ou_test', telegram: '-10012345678901234' }
    }))
  })

  it('编辑员工时通知身份从下拉选项选择并保留通讯录外的当前值', async () => {
    accounts.listSystemUsers.mockResolvedValue({
      list: [{
        id: 18, username: 'admin', real_name: 'Hivemtk Admin', email: 'admin@example.test',
        phone: '13800138000', role: 'admin', status: 1, notify_identities: { wecom: 'XiaoHuangPei' }
      }],
      total: 1
    })
    accounts.getUserNotifySettings.mockResolvedValue({
      data: {
        configured: true, channels: ['in_app', 'wecom'], event_types: ['lead_discovery'],
        notify_identities: { wecom: 'XiaoHuangPei' }, sender_bindings: { wecom: 0, feishu: 0, telegram: 0 }
      }
    })
    accounts.updateSystemUser.mockResolvedValue({ data: { id: 18 } })
    translations = createI18n({ legacy: false, locale: 'zh', messages: { zh, en } })
    wrapper = mount(UserList, {
      attachTo: document.body,
      global: { plugins: [createPinia(), ElementPlus, translations], stubs: { ElForm, ElFormItem } }
    })
    await settle(wrapper)
    const edit = wrapper.findAll('button').find(button => button.text().trim() === translations.global.t('systemUser.edit'))
    await edit.trigger('click')
    await settleBody()

    expect(accounts.getNotifyIdentityOptions).toHaveBeenCalled()
    const wecomSelect = wrapper.get('[data-testid="notify-wecom-select"]').findComponent(EmployeeNotifyIdentitySelect)
    expect(wecomSelect.props('options')).toEqual([{ value: 'zhangsan', label: '张三（zhangsan）' }])
    expect(wecomSelect.text()).toContain('当前值：XiaoHuangPei')

    await setIdentity('notify-wecom-select', 'zhangsan')
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settleBody()
    expect(accounts.updateUserNotifySettings).toHaveBeenCalledWith(18, expect.objectContaining({ notify_identities: expect.objectContaining({ wecom: 'zhangsan' }) }))
  })

  it('新增账号时通知接收配置默认沿用租户发送账号', async () => {
    accounts.getTenantNotifySettings.mockResolvedValue({
      data: {
        options: [
          { id: 4, channel: 'wecom', name: 'ww-corp / 应用 1000031', ready: true },
          { id: 7, channel: 'feishu', name: '飞书应用', ready: true },
          { id: 2, channel: 'telegram', name: 'TG 机器人', ready: false, reason: '未配置' }
        ],
        selected: { wecom: 4, feishu: 7, telegram: 0 }, wecom: 4, feishu: 7, telegram: 0
      }
    })
    accounts.createSystemUser.mockResolvedValue({ data: { id: 99 } })
    await openCreate()
    expect(accounts.getTenantNotifySettings).toHaveBeenCalled()
    await field('username').get('input').setValue('audit-member')
    await field('name').get('input').setValue('审计测试')
    await field('email').get('input').setValue('audit@example.test')
    await field('phone').get('input').setValue('13800138000')
    await field('password').get('input').setValue('ValidPass123')
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settleBody()
    expect(accounts.createSystemUser).toHaveBeenCalled()
    expect(accounts.updateUserNotifySettings).toHaveBeenCalledWith(expect.any(Number), expect.objectContaining({
      sender_bindings: { wecom: 0, feishu: 0, telegram: 0 }
    }))
  })

  it('编辑员工时加载并保存通知发送应用，切换后重新加载通知身份', async () => {
    accounts.listSystemUsers.mockResolvedValue({
      list: [{
        id: 18, username: 'admin', real_name: 'Hivemtk Admin', email: 'admin@example.test',
        phone: '13800138000', role: 'admin', status: 1, notify_identities: { wecom: 'XiaoHuangPei' }
      }],
      total: 1
    })
    accounts.getUserNotifySettings.mockResolvedValue({
      data: {
        configured: true, channels: ['in_app', 'wecom'], event_types: ['lead_discovery'],
        notify_identities: { wecom: 'XiaoHuangPei' }, sender_bindings: { wecom: 4, feishu: 0, telegram: 2 }
      }
    })
    accounts.getTenantNotifySettings.mockResolvedValue({
      data: {
        options: [
          { id: 4, channel: 'wecom', name: 'ww-corp / 应用 1000031', ready: true },
          { id: 5, channel: 'wecom', name: 'ww-other / 应用 2', ready: true },
          { id: 7, channel: 'feishu', name: '飞书应用', ready: true },
          { id: 2, channel: 'telegram', name: 'TG 机器人', ready: true }
        ],
        selected: { wecom: 4, feishu: 7, telegram: 2 }, wecom: 4, feishu: 7, telegram: 2
      }
    })
    accounts.updateSystemUser.mockResolvedValue({ data: { id: 18 } })
    translations = createI18n({ legacy: false, locale: 'zh', messages: { zh, en } })
    wrapper = mount(UserList, {
      attachTo: document.body,
      global: { plugins: [createPinia(), ElementPlus, translations], stubs: { ElForm, ElFormItem } }
    })
    await settle(wrapper)
    const edit = wrapper.findAll('button').find(button => button.text().trim() === translations.global.t('systemUser.edit'))
    await edit.trigger('click')
    await settleBody()
    expect(accounts.getNotifyIdentityOptions).toHaveBeenCalledWith({ sender_bindings: { wecom: 4, telegram: 2 } })
    const senderSelect = wrapper.get('[data-testid="notify-sender-wecom"]').findComponent({ name: 'ElSelect' })
    senderSelect.vm.$emit('update:modelValue', 5)
    senderSelect.vm.$emit('change', 5)
    await settleBody()
    expect(accounts.getNotifyIdentityOptions).toHaveBeenLastCalledWith({ sender_bindings: { wecom: 5, telegram: 2 } })
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settleBody()
    expect(accounts.updateUserNotifySettings).toHaveBeenCalledWith(18, expect.objectContaining({
      sender_bindings: { wecom: 5, feishu: 0, telegram: 2 }
    }))
  })

  it('编辑员工时等待通知配置详情再允许保存，避免默认值覆盖', async () => {
    accounts.listSystemUsers.mockResolvedValue({
      list: [{
        id: 18, username: 'admin', real_name: 'Hivemtk Admin', email: 'admin@example.test',
        phone: '13800138000', role: 'admin', status: 1, notify_identities: { wecom: 'XiaoHuangPei' }
      }],
      total: 1
    })
    accounts.getEmployeeNotifyOverview.mockResolvedValue({ data: [] })
    let resolveSettings
    accounts.getUserNotifySettings.mockImplementation(() => new Promise((resolve) => { resolveSettings = resolve }))
    accounts.getTenantNotifySettings.mockResolvedValue({ data: { options: [], selected: {}, wecom: 0, feishu: 0, telegram: 0 } })
    accounts.updateSystemUser.mockResolvedValue({ data: { id: 18 } })
    translations = createI18n({ legacy: false, locale: 'zh', messages: { zh, en } })
    wrapper = mount(UserList, {
      attachTo: document.body,
      global: { plugins: [createPinia(), ElementPlus, translations], stubs: { ElForm, ElFormItem } }
    })
    await settle(wrapper)
    const edit = wrapper.findAll('button').find(button => button.text().trim() === translations.global.t('systemUser.edit'))
    await edit.trigger('click')
    await settleBody()
    expect(wrapper.get('[data-testid="notify-config-section"]').exists()).toBe(true)
    const disabledConfirm = wrapper.get('.el-dialog__footer .el-button--primary')
    expect(disabledConfirm.attributes('disabled')).toBeDefined()
    await disabledConfirm.trigger('click')
    await settleBody()
    expect(accounts.updateSystemUser).not.toHaveBeenCalled()
    expect(accounts.updateUserNotifySettings).not.toHaveBeenCalled()

    resolveSettings({
      data: {
        configured: true, channels: ['in_app', 'wecom'], event_types: ['lead_discovery'],
        notify_identities: { wecom: 'zhangsan' }, sender_bindings: { wecom: 4, feishu: 0, telegram: 0 }
      }
    })
    await settleBody()
    const enabledConfirm = wrapper.get('.el-dialog__footer .el-button--primary')
    expect(enabledConfirm.attributes('disabled')).toBeUndefined()
    await enabledConfirm.trigger('click')
    await settleBody()
    expect(accounts.updateSystemUser).toHaveBeenCalled()
    expect(accounts.updateUserNotifySettings).toHaveBeenCalledWith(18, expect.objectContaining({
      channels: ['in_app', 'wecom'], notify_identities: expect.objectContaining({ wecom: 'zhangsan' }), sender_bindings: expect.objectContaining({ wecom: 4 })
    }))
  })

  it('重新打开新增弹窗时清空员工通知身份并忽略迟到响应', async () => {
    accounts.listSystemUsers.mockResolvedValue({
      list: [{
        id: 18, username: 'admin', real_name: 'Hivemtk Admin', email: 'admin@example.test',
        phone: '13800138000', role: 'admin', status: 1, notify_identities: { wecom: 'XiaoHuangPei' }
      }],
      total: 1
    })
    accounts.getUserNotifySettings.mockResolvedValue({
      data: {
        configured: true, channels: ['wecom'], event_types: ['lead_discovery'],
        notify_identities: { wecom: 'XiaoHuangPei' }, sender_bindings: { wecom: 0, feishu: 0, telegram: 0 }
      }
    })
    accounts.getTenantNotifySettings.mockResolvedValue({ data: { options: [], selected: {}, wecom: 0, feishu: 0, telegram: 0 } })
    const identityPayload = (value, label) => ({
      data: {
        channels: {
          wecom: { options: [{ value, label }], available: true, reason: '' },
          feishu: { options: [], available: false, reason: '' },
          telegram: { options: [], available: false, reason: '' }
        }
      }
    })
    let resolveStale
    let resolveFresh
    accounts.getNotifyIdentityOptions
      .mockResolvedValueOnce(identityPayload('zhangsan', '张三'))
      .mockImplementationOnce(() => new Promise((resolve) => { resolveStale = resolve }))
      .mockImplementationOnce(() => new Promise((resolve) => { resolveFresh = resolve }))
    translations = createI18n({ legacy: false, locale: 'zh', messages: { zh, en } })
    wrapper = mount(UserList, {
      attachTo: document.body,
      global: { plugins: [createPinia(), ElementPlus, translations], stubs: { ElForm, ElFormItem } }
    })
    await settle(wrapper)
    const edit = wrapper.findAll('button').find(button => button.text().trim() === translations.global.t('systemUser.edit'))
    await edit.trigger('click')
    await settleBody()
    expect(wrapper.get('[data-testid="notify-wecom-select"]').findComponent(EmployeeNotifyIdentitySelect).props('options'))
      .toEqual([{ value: 'zhangsan', label: '张三' }])

    const cancel = wrapper.findAll('.el-dialog__footer button').find(button => button.text().trim() === translations.global.t('systemUser.cancel'))
    await cancel.trigger('click')
    await settleBody()
    await wrapper.get('.header-card button').trigger('click')
    await settleBody()
    const createSelect = wrapper.get('[data-testid="notify-wecom-select"]').findComponent(EmployeeNotifyIdentitySelect)
    expect(createSelect.props('options')).toEqual([])
    expect(createSelect.props('loading')).toBe(true)

    await wrapper.get('.header-card button').trigger('click')
    await settleBody()
    resolveStale(identityPayload('stale_member', '旧员工').data)
    await settleBody()
    expect(wrapper.get('[data-testid="notify-wecom-select"]').findComponent(EmployeeNotifyIdentitySelect).props('options'))
      .toEqual([])
    resolveFresh(identityPayload('fresh_member', '新员工').data)
    await settleBody()
    expect(wrapper.get('[data-testid="notify-wecom-select"]').findComponent(EmployeeNotifyIdentitySelect).props('options'))
      .toEqual([{ value: 'fresh_member', label: '新员工' }])
  })

  it('按渠道合并展示通知开关、发送应用和接收身份', async () => {
    accounts.getTenantNotifySettings.mockResolvedValue({
      data: {
        options: [
          { id: 4, channel: 'wecom', name: 'ww-corp / 应用 1000031', ready: true },
          { id: 7, channel: 'feishu', name: '飞书应用', ready: true },
          { id: 2, channel: 'telegram', name: 'TG 机器人', ready: true }
        ],
        selected: { wecom: 4, feishu: 7, telegram: 2 }, wecom: 4, feishu: 7, telegram: 2
      }
    })
    await openCreate()
    expect(document.body.textContent).toContain('通知接收配置')
    expect(document.body.textContent).not.toContain('线索接收配置')
    for (const channel of ['wecom', 'feishu', 'telegram']) {
      const card = wrapper.get(`[data-testid="notify-channel-${channel}"]`)
      expect(card.find(`[data-testid="notify-sender-${channel}"]`).exists()).toBe(true)
      expect(card.find(`[data-testid="notify-${channel}-select"]`).exists()).toBe(true)
      expect(card.findAllComponents({ name: 'ElSelect' })).toHaveLength(2)
    }
    const inAppCard = wrapper.get('[data-testid="notify-channel-in_app"]')
    expect(inAppCard.findComponent({ name: 'ElCheckbox' }).exists()).toBe(true)
    expect(inAppCard.findComponent({ name: 'ElSelect' }).exists()).toBe(false)
  })

  it('通知详情加载失败且无概览兜底时显示告警，重试成功后恢复保存通知配置', async () => {
    accounts.listSystemUsers.mockResolvedValue({
      list: [{
        id: 18, username: 'admin', real_name: 'Hivemtk Admin', email: 'admin@example.test',
        phone: '13800138000', role: 'admin', status: 1
      }],
      total: 1
    })
    accounts.getEmployeeNotifyOverview.mockResolvedValue({ data: [] })
    accounts.getUserNotifySettings
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({
        data: {
          configured: true, channels: ['in_app', 'wecom'], event_types: ['lead_discovery'],
          notify_identities: { wecom: 'zhangsan' }, sender_bindings: { wecom: 4, feishu: 0, telegram: 0 }
        }
      })
    accounts.getTenantNotifySettings.mockResolvedValue({ data: { options: [], selected: {}, wecom: 0, feishu: 0, telegram: 0 } })
    accounts.updateSystemUser.mockResolvedValue({ data: { id: 18 } })
    translations = createI18n({ legacy: false, locale: 'zh', messages: { zh, en } })
    wrapper = mount(UserList, {
      attachTo: document.body,
      global: { plugins: [createPinia(), ElementPlus, translations], stubs: { ElForm, ElFormItem } }
    })
    await settle(wrapper)
    const edit = wrapper.findAll('button').find(button => button.text().trim() === translations.global.t('systemUser.edit'))
    await edit.trigger('click')
    await settleBody()

    expect(wrapper.get('[data-testid="notify-detail-load-failed"]').text())
      .toContain(translations.global.t('employeeNotify.detailLoadFailed'))
    expect(wrapper.find('[data-testid="notify-channel-wecom"]').exists()).toBe(false)
    await wrapper.get('[data-testid="notify-detail-retry"]').trigger('click')
    await settleBody()
    expect(accounts.getUserNotifySettings).toHaveBeenCalledTimes(2)
    expect(wrapper.find('[data-testid="notify-detail-load-failed"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="notify-channel-wecom"]').exists()).toBe(true)
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settleBody()
    expect(accounts.updateUserNotifySettings).toHaveBeenCalledWith(18, expect.objectContaining({
      channels: ['in_app', 'wecom'], notify_identities: expect.objectContaining({ wecom: 'zhangsan' }), sender_bindings: expect.objectContaining({ wecom: 4 })
    }))
  })

  it('通知详情成功返回空数据且无概览兜底时按失败降级并跳过通知写入', async () => {
    accounts.listSystemUsers.mockResolvedValue({
      list: [{
        id: 18, username: 'admin', real_name: 'Hivemtk Admin', email: 'admin@example.test',
        phone: '13800138000', role: 'admin', status: 1
      }],
      total: 1
    })
    accounts.getEmployeeNotifyOverview.mockResolvedValue({ data: [] })
    accounts.getUserNotifySettings.mockResolvedValue({ code: 0, data: null })
    accounts.getTenantNotifySettings.mockResolvedValue({ data: { options: [], selected: {}, wecom: 0, feishu: 0, telegram: 0 } })
    accounts.updateSystemUser.mockResolvedValue({ data: { id: 18 } })
    const warning = vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
    translations = createI18n({ legacy: false, locale: 'zh', messages: { zh, en } })
    wrapper = mount(UserList, {
      attachTo: document.body,
      global: { plugins: [createPinia(), ElementPlus, translations], stubs: { ElForm, ElFormItem } }
    })
    await settle(wrapper)
    const edit = wrapper.findAll('button').find(button => button.text().trim() === translations.global.t('systemUser.edit'))
    await edit.trigger('click')
    await settleBody()

    expect(wrapper.find('[data-testid="notify-detail-load-failed"]').exists()).toBe(true)
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settleBody()
    expect(accounts.updateSystemUser).toHaveBeenCalledWith(18, expect.any(Object))
    expect(accounts.updateUserNotifySettings).not.toHaveBeenCalled()
    expect(warning).toHaveBeenCalledWith(translations.global.t('employeeNotify.accountSavedNotifySkipped'))
    warning.mockRestore()
  })

  it('通知详情加载失败且无概览兜底时保存跳过通知偏好写入', async () => {
    accounts.listSystemUsers.mockResolvedValue({
      list: [{
        id: 18, username: 'admin', real_name: 'Hivemtk Admin', email: 'admin@example.test',
        phone: '13800138000', role: 'admin', status: 1
      }],
      total: 1
    })
    accounts.getEmployeeNotifyOverview.mockResolvedValue({ data: [] })
    accounts.getUserNotifySettings.mockRejectedValue(new Error('offline'))
    accounts.getTenantNotifySettings.mockResolvedValue({ data: { options: [], selected: {}, wecom: 0, feishu: 0, telegram: 0 } })
    accounts.updateSystemUser.mockResolvedValue({ data: { id: 18 } })
    const warning = vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
    translations = createI18n({ legacy: false, locale: 'zh', messages: { zh, en } })
    wrapper = mount(UserList, {
      attachTo: document.body,
      global: { plugins: [createPinia(), ElementPlus, translations], stubs: { ElForm, ElFormItem } }
    })
    await settle(wrapper)
    const edit = wrapper.findAll('button').find(button => button.text().trim() === translations.global.t('systemUser.edit'))
    await edit.trigger('click')
    await settleBody()
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settleBody()

    expect(accounts.updateSystemUser).toHaveBeenCalledWith(18, expect.any(Object))
    expect(accounts.updateUserNotifySettings).not.toHaveBeenCalled()
    expect(warning).toHaveBeenCalledWith(translations.global.t('employeeNotify.accountSavedNotifySkipped'))
    warning.mockRestore()
  })

  it('通知身份选项加载失败时提示可直接输入 ID', async () => {
    accounts.listSystemUsers.mockResolvedValue({
      list: [{
        id: 18, username: 'admin', real_name: 'Hivemtk Admin', email: 'admin@example.test',
        phone: '13800138000', role: 'admin', status: 1
      }],
      total: 1
    })
    accounts.getUserNotifySettings.mockResolvedValue({
      data: {
        configured: true, channels: ['in_app', 'wecom'], event_types: ['lead_discovery'],
        notify_identities: {}
      }
    })
    accounts.getTenantNotifySettings.mockResolvedValue({ data: { options: [], selected: {}, wecom: 0, feishu: 0, telegram: 0 } })
    accounts.getNotifyIdentityOptions.mockRejectedValueOnce(new Error('offline'))
    translations = createI18n({ legacy: false, locale: 'zh', messages: { zh, en } })
    wrapper = mount(UserList, {
      attachTo: document.body,
      global: { plugins: [createPinia(), ElementPlus, translations], stubs: { ElForm, ElFormItem } }
    })
    await settle(wrapper)
    const edit = wrapper.findAll('button').find(button => button.text().trim() === translations.global.t('systemUser.edit'))
    await edit.trigger('click')
    await settleBody()

    const select = wrapper.get('[data-testid="notify-wecom-select"]').findComponent(EmployeeNotifyIdentitySelect)
    expect(select.props('reason')).toBe(translations.global.t('employeeNotify.identityLoadFailed'))
    expect(select.text()).toContain(translations.global.t('employeeNotify.identityLoadFailed'))
  })

  it('编辑通知偏好后隐藏概览返回的过时配置检查', async () => {
    accounts.listSystemUsers.mockResolvedValue({
      list: [{
        id: 18, username: 'admin', real_name: 'Hivemtk Admin', email: 'admin@example.test',
        phone: '13800138000', role: 'admin', status: 1
      }],
      total: 1
    })
    const gaps = ['尚未配置通知接收身份']
    accounts.getEmployeeNotifyOverview.mockResolvedValue({
      data: [{ user_id: 18, configured: true, channels: ['in_app'], readiness_gaps: gaps }]
    })
    accounts.getUserNotifySettings.mockResolvedValue({
      data: {
        configured: true, channels: ['in_app'], event_types: ['lead_discovery'],
        readiness_gaps: gaps, notify_identities: {}
      }
    })
    accounts.getTenantNotifySettings.mockResolvedValue({ data: { options: [], selected: {}, wecom: 0, feishu: 0, telegram: 0 } })
    translations = createI18n({ legacy: false, locale: 'zh', messages: { zh, en } })
    wrapper = mount(UserList, {
      attachTo: document.body,
      global: { plugins: [createPinia(), ElementPlus, translations], stubs: { ElForm, ElFormItem } }
    })
    await settle(wrapper)
    const edit = wrapper.findAll('button').find(button => button.text().trim() === translations.global.t('systemUser.edit'))
    await edit.trigger('click')
    await settleBody()

    expect(wrapper.text()).toContain('尚未配置通知接收身份')
    await setIdentity('notify-wecom-select', 'zhangsan')
    expect(wrapper.text()).not.toContain('尚未配置通知接收身份')
  })

  it('重置密码对话框使用密码输入并校验密码复杂度', async () => {
    accounts.listSystemUsers.mockResolvedValue({ list: [{ id: 9, username: 'audit-member', status: 1 }], total: 1 })
    const prompt = vi.spyOn(ElMessageBox, 'prompt').mockResolvedValue({ value: 'ValidPass123' })
    translations = createI18n({ legacy: false, locale: 'zh', messages: { zh, en } })
    wrapper = mount(UserList, {
      attachTo: document.body,
      global: { plugins: [createPinia(), ElementPlus, translations], stubs: { ElForm, ElFormItem } }
    })
    await settle(wrapper)
    const resetButton = wrapper.findAll('button').find(button => button.text().trim() === translations.global.t('systemUser.resetPassword'))
    await resetButton.trigger('click')
    await settleBody()

    const config = prompt.mock.calls[0][2]
    expect(config.inputType).toBe('password')
    expect(config.inputPattern.test('password123')).toBe(false)
    expect(config.inputPattern.test('ValidPass123')).toBe(true)
    expect(config.inputPattern.test(`Aa1${'x'.repeat(61)}`)).toBe(true)
    expect(config.inputPattern.test(`Aa1${'x'.repeat(62)}`)).toBe(false)
  })
})

describe('人员管理列表与统计口径', () => {
  it('显示真实姓名与最后登录时间，并使用租户级统计', async () => {
    accounts.listSystemUsers.mockResolvedValue({
      list: [
        { id: 18, username: 'admin', real_name: 'Hivemtk Admin', role: 'admin', status: 1, last_login: '2026-12-15T23:18:30.931997+08:00' },
        { id: 155, username: 'legacy-user', real_name: '历史员工', role: 'user', status: 0 }
      ],
      total: 2
    })
    accounts.getSystemUserStats.mockResolvedValue({ total: 7, admins: 2, customer_service: 3, staff: 2, disabled: 1 })
    translations = createI18n({ legacy: false, locale: 'zh', messages: { zh, en } })
    wrapper = mount(UserList, {
      attachTo: document.body,
      global: { plugins: [createPinia(), ElementPlus, translations], stubs: { ElForm, ElFormItem } }
    })
    await settle(wrapper)

    expect(accounts.getSystemUserStats).toHaveBeenCalled()
    const stats = wrapper.findAll('.stat-value').map(node => node.text().trim())
    expect(stats).toEqual(['7', '2', '3', '2', '1'])
    const tableText = wrapper.get('.el-table').text()
    expect(tableText).toContain('Hivemtk Admin')
    expect(tableText).toContain('历史员工')
    const firstRow = wrapper.findAll('.el-table__body tbody tr')[0].text()
    expect(firstRow).toContain('2026/12/15 23:18:30')
  })

  it('编辑历史 user 角色时保留角色并展示兼容选项', async () => {
    accounts.listSystemUsers.mockResolvedValue({
      list: [{ id: 155, username: 'legacy-user', real_name: '历史员工', role: 'user', status: 1 }],
      total: 1
    })
    translations = createI18n({ legacy: false, locale: 'zh', messages: { zh, en } })
    wrapper = mount(UserList, {
      attachTo: document.body,
      global: { plugins: [createPinia(), ElementPlus, translations], stubs: { ElForm, ElFormItem } }
    })
    await settle(wrapper)
    const edit = wrapper.findAll('button').find(button => button.text().trim() === translations.global.t('systemUser.edit'))
    await edit.trigger('click')
    await settleBody()
    expect(document.body.textContent).toContain(translations.global.t('systemUser.legacyUserRoleOption'))
  })
})
