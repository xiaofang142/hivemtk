import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import { settle } from './settle-helper'

const listAuditLogs = vi.hoisted(() => vi.fn())
const setSystemUserEnabled = vi.hoisted(() => vi.fn())
const resetSystemUserPassword = vi.hoisted(() => vi.fn())

vi.mock('@/api/permission', () => ({
  listAuditLogs
}))
vi.mock('@/api/systemUser.js', () => ({
  setSystemUserEnabled,
  resetSystemUserPassword
}))

import i18n from '@/i18n'
import PermissionPanel from '@/views/system/PermissionPanel.vue'

const mountPanel = async () => {
  const wrapper = mount(PermissionPanel, {
    global: {
      plugins: [ElementPlus, createPinia(), i18n],
      stubs: {
        EntitySelect: true,
        EntityLabel: true
      }
    }
  })
  await settle(wrapper)
  return wrapper
}

const validatePasswordRule = (rules, value) => new Promise((resolve) => {
  rules.validator({}, value, (error) => resolve(error || null))
})

describe('PermissionPanel.vue 重置密码校验', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    listAuditLogs.mockResolvedValue({ list: [], total: 0, page: 1, page_size: 10 })
  })

  it('密码与确认密码输入框默认掩码', async () => {
    const wrapper = await mountPanel()
    try {
      const inputs = wrapper.findAll('input[type="password"]')
      expect(inputs).toHaveLength(2)
      await inputs[0].setValue('Aa123456')
      await inputs[1].setValue('Aa123456')
      expect(wrapper.findAll('.el-input__password')).toHaveLength(2)
    } finally {
      wrapper.unmount()
    }
  })

  it('重置密码拒绝全空格、过短与缺少字符类别的输入', async () => {
    const wrapper = await mountPanel()
    try {
      const rule = wrapper.vm.formRules.password[1]
      expect(await validatePasswordRule(rule, '      ')).toBeTruthy()
      expect(await validatePasswordRule(rule, '123456')).toBeTruthy()
      expect(await validatePasswordRule(rule, 'Aa123456')).toBeNull()
    } finally {
      wrapper.unmount()
    }
  })
})
