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

const forbidden = () => ({ status: 403, response: { status: 403 }, message: '权限不足，该操作仅平台运营方可执行' })
const silent = { _silent: true }
let wrapper
let errorSpy

const mountPage = async () => {
  wrapper = mount(BackupList, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
}

const clickButton = async (text) => {
  const button = wrapper.findAll('button').find(item => item.text() === text)
  expect(button).toBeTruthy()
  await button.trigger('click')
  await settle(wrapper)
}

const switchTab = async (text) => {
  const tab = wrapper.findAll('[role="tab"]').find(item => item.text() === text)
  expect(tab).toBeTruthy()
  await tab.trigger('click')
  await settle(wrapper)
}

beforeEach(() => {
  vi.clearAllMocks()
  api.getBackupList.mockResolvedValue({ list: [], total: 0 })
  api.getRestoreList.mockResolvedValue({ list: [], total: 0 })
  api.createBackup.mockResolvedValue({})
  api.deleteBackup.mockResolvedValue({})
  api.restoreBackup.mockResolvedValue({})
  request.http.get.mockResolvedValue({})
  request.http.put.mockResolvedValue({})
  errorSpy = vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = null
  vi.restoreAllMocks()
})

describe('备份恢复页权限降级', () => {
  it('接口 403 时不重复弹错误提示，显示平台运营方说明并隐藏写入入口', async () => {
    api.getBackupList.mockRejectedValue(forbidden())
    request.http.get.mockRejectedValue(forbidden())
    await mountPage()
    expect(api.getBackupList).toHaveBeenCalledWith({ page: 1, page_size: 20 }, silent)
    expect(request.http.get).toHaveBeenCalledWith('/api/backup/strategy', undefined, silent)
    expect(errorSpy).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain(i18n.global.t('备份恢复仅平台运营方可用'))
    expect(wrapper.text()).toContain(i18n.global.t('当前账号可查看页面说明，备份、恢复与策略操作需使用平台运营方账号'))
    expect(wrapper.findAll('button').some(item => item.text() === i18n.global.t('立即备份'))).toBe(false)
    expect(wrapper.find('.strategy-card').exists()).toBe(false)
  })

  it('非 403 加载失败仍提示错误且不显示权限说明', async () => {
    api.getBackupList.mockRejectedValue(new Error('网络异常'))
    await mountPage()
    expect(errorSpy).toHaveBeenCalledWith(i18n.global.t('加载备份列表失败'))
    expect(wrapper.text()).not.toContain(i18n.global.t('备份恢复仅平台运营方可用'))
    expect(wrapper.findAll('button').some(item => item.text() === i18n.global.t('立即备份'))).toBe(true)
  })

  it('权限被拒后刷新保持静默，切换恢复记录不发起被拒请求', async () => {
    api.getBackupList.mockRejectedValue(forbidden())
    request.http.get.mockRejectedValue(forbidden())
    await mountPage()
    await clickButton(i18n.global.t('刷新'))
    expect(api.getBackupList).toHaveBeenCalledTimes(2)
    expect(api.getBackupList).toHaveBeenLastCalledWith({ page: 1, page_size: 20 }, silent)
    expect(errorSpy).not.toHaveBeenCalled()
    await switchTab(i18n.global.t('恢复记录'))
    expect(api.getRestoreList).not.toHaveBeenCalled()
    expect(errorSpy).not.toHaveBeenCalled()
  })

  it('恢复记录接口 403 时静默降级并显示权限说明', async () => {
    api.getRestoreList.mockRejectedValue(forbidden())
    await mountPage()
    await switchTab(i18n.global.t('恢复记录'))
    expect(api.getRestoreList).toHaveBeenCalledWith({ page: 1, page_size: 20 }, silent)
    expect(errorSpy).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain(i18n.global.t('备份恢复仅平台运营方可用'))
  })

  it('刷新成功后可恢复写入入口与策略卡', async () => {
    api.getBackupList.mockRejectedValueOnce(forbidden())
    request.http.get.mockRejectedValueOnce(forbidden())
    await mountPage()
    expect(wrapper.text()).toContain(i18n.global.t('备份恢复仅平台运营方可用'))
    await clickButton(i18n.global.t('刷新'))
    expect(wrapper.text()).not.toContain(i18n.global.t('备份恢复仅平台运营方可用'))
    expect(wrapper.findAll('button').some(item => item.text() === i18n.global.t('立即备份'))).toBe(true)
    expect(wrapper.find('.strategy-card').exists()).toBe(true)
  })
})
