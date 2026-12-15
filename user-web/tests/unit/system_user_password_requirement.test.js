import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createRequire } from 'node:module'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import ElementPlus, { ElMessageBox } from 'element-plus'
import UserList from '@/views/system/UserList.vue'
import zh from '@/i18n/locales/zh.json'
import en from '@/i18n/locales/en.json'
import { settle, settleBody } from './settle-helper'

const { ElForm, ElFormItem } = createRequire(import.meta.url)('element-plus')

const accounts = vi.hoisted(() => ({
  listSystemUsers: vi.fn(),
  createSystemUser: vi.fn(),
  updateSystemUser: vi.fn(),
  deleteSystemUser: vi.fn(),
  resetSystemUserPassword: vi.fn()
}))
vi.mock('@/api/systemUser.js', () => accounts)

let wrapper
let translations

beforeEach(() => {
  vi.clearAllMocks()
  accounts.listSystemUsers.mockResolvedValue({ list: [], total: 0 })
})

afterEach(() => {
  wrapper?.unmount()
  document.body.replaceChildren()
})

async function openCreate(locale = 'zh') {
  translations = createI18n({ legacy: false, locale, messages: { zh, en } })
  wrapper = mount(UserList, {
    attachTo: document.body,
    global: { plugins: [ElementPlus, translations], stubs: { ElForm, ElFormItem } }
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
    await wrapper.get('input[placeholder="Telegram chat_id，如 123456789"]').setValue(telegramChatID)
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
    await wrapper.get('input[placeholder="企业微信通讯录成员 userid，如 zhangsan"]').setValue(' zhangsan ')
    await wrapper.get('input[placeholder="飞书 open_id，如 ou_xxxx"]').setValue(' ou_test ')
    await wrapper.get('input[placeholder="Telegram chat_id，如 123456789"]').setValue(' -10012345678901234 ')
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settleBody()
    expect(accounts.createSystemUser).toHaveBeenCalledWith(expect.objectContaining({
      wecom_user_id: 'zhangsan', feishu_open_id: 'ou_test', telegram_chat_id: '-10012345678901234'
    }))
  })

  it('重置密码对话框使用密码输入并校验密码复杂度', async () => {
    accounts.listSystemUsers.mockResolvedValue({ list: [{ id: 9, username: 'audit-member', status: 1 }], total: 1 })
    const prompt = vi.spyOn(ElMessageBox, 'prompt').mockResolvedValue({ value: 'ValidPass123' })
    translations = createI18n({ legacy: false, locale: 'zh', messages: { zh, en } })
    wrapper = mount(UserList, {
      attachTo: document.body,
      global: { plugins: [ElementPlus, translations], stubs: { ElForm, ElFormItem } }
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
