import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount, enableAutoUnmount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import ChannelManage from '@/views/channels/channel-manage.vue'
import IdentifyCodeManage from '@/views/channels/identify-code-manage.vue'
import channelIdentifyCodeApi from '@/api/channelIdentifyCode'
import channelAccountApi from '@/api/channelAccount'
import channelCatalogApi from '@/api/channelCatalog'
import { settle } from './settle-helper'

const groupApi = vi.hoisted(() => ({ listChannelGroups: vi.fn() }))

vi.mock('@/api/channelGroup', () => ({ listChannelGroups: groupApi.listChannelGroups, listChannelGroupOptions: vi.fn() }))
vi.mock('@/api/channelIdentifyCode', () => ({ default: { list: vi.fn() } }))
vi.mock('@/api/channelAccount', () => ({ default: { listChannels: vi.fn().mockResolvedValue([]) } }))
vi.mock('@/api/channelCatalog', () => ({ default: { catalog: vi.fn(), getEdition: vi.fn() } }))
vi.mock('@/stores/permission', () => ({ usePermissionStore: () => ({ isAdmin: true }) }))

const channels = [{ id: 10, code: 'first', name: '渠道甲' }, { id: 20, code: 'second', name: '渠道乙' }]
const accounts = [
  { id: 11, channel_id: 10, channel_code: 'first', name: '账号甲' },
  { id: 21, channel_id: 20, channel_code: 'second', name: '账号乙' }
]
const groups = [
  { group_code: 'first', name: '分组甲' },
  { group_code: 'second', name: '分组乙' }
]

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  i18n.global.locale.value = 'zh'
  groupApi.listChannelGroups.mockResolvedValue({ list: groups })
  channelAccountApi.listChannels.mockResolvedValue([])
  channelCatalogApi.catalog.mockResolvedValue({ channels, accounts })
  channelCatalogApi.getEdition.mockResolvedValue({ effective: 'opensource', source: 'default' })
})

async function mountPage(view) {
  const wrapper = mount(view, { global: { plugins: [createPinia(), ElementPlus, i18n] } })
  await settle(wrapper)
  return wrapper
}

describe('渠道目录', () => {
  it('账号列表读取失败和重新进入后的空表有不同提示', async () => {
    channelIdentifyCodeApi.list.mockRejectedValueOnce(new Error('暂时不可用')).mockResolvedValueOnce({ list: null, total: 0 })
    const wrapper = await mountPage(IdentifyCodeManage)
    expect(wrapper.get('.el-table').text()).toContain('账号列表加载失败')
    wrapper.unmount()
    const empty = await mountPage(IdentifyCodeManage)
    expect(empty.get('.el-table').text()).not.toContain('账号列表加载失败')
    expect(empty.find('.el-table__empty-block').exists()).toBe(true)
  })

  it('重置后的完整列表不会被迟到的关键词查询覆盖', async () => {
    const previous = Promise.withResolvers()
    const wrapper = await mountPage(ChannelManage)
    groupApi.listChannelGroups.mockReturnValueOnce(previous.promise)
    await wrapper.get('input[placeholder="分组编码/名称"]').setValue('分组甲')
    await wrapper.get('.el-form button:first-child').trigger('click')
    expect(groupApi.listChannelGroups).toHaveBeenLastCalledWith({ keyword: '分组甲' })
    await wrapper.get('.el-form button:nth-child(2)').trigger('click')
    await settle(wrapper)
    previous.resolve({ list: [groups[0]] })
    await settle(wrapper)
    expect(wrapper.text()).toContain('分组乙')
  })

  it('列表空值兼容空数组，失败时不会继续展示旧结果', async () => {
    const wrapper = await mountPage(ChannelManage)
    groupApi.listChannelGroups.mockRejectedValueOnce(new Error('加载失败')).mockResolvedValueOnce({ list: null, total: 0 })
    await wrapper.get('.el-form button:first-child').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('分组甲')
    expect(wrapper.text()).toContain('渠道分组加载失败')
    await wrapper.get('.el-form button:nth-child(2)').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('渠道分组加载失败')
    expect(wrapper.find('.el-table__empty-block').exists()).toBe(true)
  })
})
