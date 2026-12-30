import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import { settle } from './settle-helper'
import i18n from '@/i18n'

const api = vi.hoisted(() => ({
  getBackupList: vi.fn(),
  createBackup: vi.fn(),
  deleteBackup: vi.fn(),
  restoreBackup: vi.fn(),
  getRestoreList: vi.fn()
}))
vi.mock('@/api/backup.js', () => api)

const request = vi.hoisted(() => ({
  http: { get: vi.fn(), put: vi.fn() }
}))
vi.mock('@/utils/request', () => request)

vi.mock('@/stores/user', () => ({
  useUserStore: () => ({ isAdmin: true })
}))

import BackupList from '@/views/backup/List.vue'

const silent = { _silent: true }
let wrapper

const mountPage = async () => {
  wrapper = mount(BackupList, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
}

const switchStates = () =>
  wrapper.findAll('.strategy-form .el-switch input[role="switch"]').map(input => input.element.checked)

const timeValues = () =>
  wrapper.findAll('.strategy-form .el-date-editor input').map(input => input.element.value)

const selectedWeekday = () =>
  wrapper.find('.strategy-form .el-select .el-select__placeholder').text()

const retentionDays = () =>
  wrapper.find('.strategy-form .el-input-number input').element.value

const clickSave = async () => {
  const button = wrapper.findAll('button').find(item => item.text() === i18n.global.t('保存策略'))
  expect(button).toBeTruthy()
  await button.trigger('click')
  await settle(wrapper)
}

beforeEach(() => {
  vi.clearAllMocks()
  api.getBackupList.mockResolvedValue({ list: [], total: 0 })
  api.getRestoreList.mockResolvedValue({ list: [], total: 0 })
  request.http.put.mockResolvedValue({})
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = null
  vi.restoreAllMocks()
  document.body.innerHTML = ''
})

describe('备份策略字段映射', () => {
  it('加载 snake_case 策略后回显表单，保存时提交后端字段契约', async () => {
    request.http.get.mockResolvedValue({
      enabled: false,
      daily_hour: 5,
      daily_minute: 45,
      weekly_day: 1,
      weekly_hour: 6,
      weekly_minute: 30,
      retention_days: 60,
      checksum: false
    })
    await mountPage()
    expect(request.http.get).toHaveBeenCalledWith('/api/backup/strategy', undefined, silent)
    expect(switchStates()).toEqual([false, false])
    expect(timeValues()).toEqual(['05:45', '06:30'])
    expect(selectedWeekday()).toBe(i18n.global.t('周一'))
    expect(retentionDays()).toBe('60')
    await clickSave()
    expect(request.http.put).toHaveBeenCalledWith('/api/backup/strategy', {
      enabled: false,
      daily_hour: 5,
      daily_minute: 45,
      weekly_day: 1,
      weekly_hour: 6,
      weekly_minute: 30,
      retention_days: 60,
      checksum: false
    }, silent)
  })

  it('兼容 camelCase 策略响应并回显表单与保存', async () => {
    request.http.get.mockResolvedValue({
      enabled: true,
      dailyHour: 7,
      dailyMinute: 15,
      weeklyDay: 0,
      weeklyHour: 8,
      weeklyMinute: 45,
      retentionDays: 90,
      checksum: true
    })
    await mountPage()
    expect(switchStates()).toEqual([true, true])
    expect(timeValues()).toEqual(['07:15', '08:45'])
    expect(selectedWeekday()).toBe(i18n.global.t('周日'))
    expect(retentionDays()).toBe('90')
    await clickSave()
    expect(request.http.put).toHaveBeenCalledWith('/api/backup/strategy', {
      enabled: true,
      daily_hour: 7,
      daily_minute: 15,
      weekly_day: 0,
      weekly_hour: 8,
      weekly_minute: 45,
      retention_days: 90,
      checksum: true
    }, silent)
  })
})
