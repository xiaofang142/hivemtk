import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import ElementPlus, { ElMessage } from 'element-plus'
import NotifyRoutes from '@/views/leads/NotifyRoutes.vue'
import { leadsApi } from '@/api/leads'
import { listSystemUsers } from '@/api/systemUser'
import { settle } from './settle-helper'

vi.mock('@/api/leads', () => ({ leadsApi: {
  listNotifyRoutes: vi.fn().mockResolvedValue([]), createNotifyRoute: vi.fn().mockResolvedValue({})
} }))
vi.mock('@/api/systemUser', () => ({ listSystemUsers: vi.fn() }))
vi.mock('@/api/channelAccount', () => {
  const channelAccountApi = {
    listChannels: vi.fn().mockResolvedValue([]),
    listAccounts: vi.fn().mockResolvedValue([{ id: 41, name: '测试账号', channel_id: 7, owner_user_ids: [12] }])
  }
  return { channelAccountApi, default: channelAccountApi }
})
vi.mock('@/api/channelCatalog', () => ({ default: {
  catalog: vi.fn().mockResolvedValue({ channels: [{ id: 7, code: 'douyin', label: '抖音' }], accounts: [] })
} }))

let wrapper
beforeEach(async () => {
  vi.clearAllMocks()
  listSystemUsers.mockResolvedValue({ list: [{ id: 12, username: '测试员工' }] })
  wrapper = mount(NotifyRoutes, { global: { plugins: [createPinia(), ElementPlus] } })
  await settle(wrapper)
  await wrapper.get('.page-actions .el-button--primary').trigger('click')
  await settle(wrapper)
  wrapper.getComponent({ name: 'ChannelSelect' }).vm.$emit('update:modelValue', 7)
  await settle(wrapper)
  wrapper.findAllComponents({ name: 'ElSelect' }).at(-1).vm.$emit('update:modelValue', 41)
  await settle(wrapper)
})
afterEach(() => {
  wrapper.unmount()
  ElMessage.closeAll()
})

describe('线索通知路由', () => {
  it('按渠道编码创建路由并发送字符串负责人编号', async () => {
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(leadsApi.createNotifyRoute).toHaveBeenCalledWith(expect.objectContaining({
      channel: 'douyin', channel_account_id: 41, notify_user_ids: ['12']
    }))
  })

  it('数字负责人缺少外部身份时提示缺口', () => {
    expect(wrapper.get('.el-dialog').text()).toContain('测试员工 缺企微 userid')
  })
})
