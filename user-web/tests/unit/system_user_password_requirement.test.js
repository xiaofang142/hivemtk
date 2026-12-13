import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createRequire } from 'node:module'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import ElementPlus from 'element-plus'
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
})
