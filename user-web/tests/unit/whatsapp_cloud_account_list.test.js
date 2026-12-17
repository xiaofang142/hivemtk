import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { useUserStore } from '@/stores/user'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import { markUserReported } from '@/utils/errorReporting'
import { http } from '@/utils/request'
import WhatsappCloudAccount from '@/views/whatsappCloud/WhatsappCloudAccount.vue'
import { settle } from './settle-helper'

vi.mock('@/utils/request', () => ({ http: { get: vi.fn() } }))

let wrapper
const accountsPath = '/api/whatsapp-cloud/accounts'
const emptyArea = () => wrapper.get('.el-table__empty-text')

beforeEach(() => {
  http.get.mockReset()
  i18n.global.locale.value = 'zh'
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
})

afterEach(() => {
  wrapper.unmount()
  vi.restoreAllMocks()
})

async function openAccounts() {
  const pinia = createPinia()
  useUserStore(pinia).setUserInfo({ id: 'alice', tenant_id: 2, role: 'admin' })
  wrapper = mount(WhatsappCloudAccount, {
    global: { plugins: [pinia, ElementPlus, i18n], stubs: { AgentBindingDialog: true } }
  })
  await settle(wrapper)
}

describe('WhatsApp Cloud 账号列表', () => {
  it('请求层已提示的 502 不重复弹窗，重试成功返回空数组才显示暂无数据', async () => {
    const retry = Promise.withResolvers()
    http.get.mockRejectedValueOnce(markUserReported(new Error('502'))).mockReturnValueOnce(retry.promise)
    await openAccounts()
    expect(ElMessage.error).not.toHaveBeenCalled()
    expect(emptyArea().text()).toContain('加载账号失败')
    expect(emptyArea().text()).not.toContain('暂无数据')
    expect(emptyArea().get('button').text()).toBe('重试')
    await emptyArea().get('button').trigger('click')
    await settle(wrapper)
    expect(http.get).toHaveBeenCalledTimes(2)
    expect(http.get).toHaveBeenLastCalledWith(accountsPath, { page: 1, page_size: 10 })
    expect(emptyArea().get('button').element.disabled).toBe(true)
    expect(wrapper.text()).not.toContain('暂无数据')
    retry.resolve([])
    await settle(wrapper)
    expect(emptyArea().text()).toBe('暂无数据')
    expect(emptyArea().find('button').exists()).toBe(false)
  })

  it('翻页失败清除旧行和分页，未提示的错误只提示一次，重试恢复目标页', async () => {
    http.get.mockResolvedValueOnce({ data: [{ id: 1, account_name: '第一页' }], total: 11 })
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({ data: [{ id: 11, account_name: '第二页' }], total: 11 })
    await openAccounts()
    expect(wrapper.get('.el-table__row').text()).toContain('第一页')
    await wrapper.get('.pager .btn-next').trigger('click')
    await settle(wrapper)
    expect(ElMessage.error).toHaveBeenCalledTimes(1)
    expect(wrapper.find('.el-table__row').exists()).toBe(false)
    expect(wrapper.find('.pager').exists()).toBe(false)
    await emptyArea().get('button').trigger('click')
    await settle(wrapper)
    expect(http.get).toHaveBeenCalledTimes(3)
    expect(http.get).toHaveBeenLastCalledWith(accountsPath, { page: 2, page_size: 10 })
    expect(wrapper.get('.el-table__row').text()).toContain('第二页')
    expect(wrapper.text()).not.toContain('加载账号失败')
  })

  it('首次加载期间不提前显示空态，成功空列表没有重试入口', async () => {
    const initial = Promise.withResolvers()
    http.get.mockReturnValueOnce(initial.promise)
    await openAccounts()
    expect(emptyArea().text()).toBe('')
    initial.resolve([])
    await settle(wrapper)
    expect(emptyArea().text()).toBe('暂无数据')
    expect(emptyArea().find('button').exists()).toBe(false)
    expect(ElMessage.error).not.toHaveBeenCalled()
  })

  it('响应缺少列表时显示失败，重试后可显示账号', async () => {
    http.get.mockResolvedValueOnce({}).mockResolvedValueOnce([{ id: 1, account_name: '恢复成功' }])
    await openAccounts()
    expect(emptyArea().text()).toContain('加载账号失败')
    await emptyArea().get('button').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.el-table__row').text()).toContain('恢复成功')
  })
})
