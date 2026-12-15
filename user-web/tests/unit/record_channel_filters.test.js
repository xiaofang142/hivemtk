import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount, enableAutoUnmount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import ElementPlus, { ElSelect } from 'element-plus'
import i18n from '@/i18n'
import ChannelManage from '@/views/channels/channel-manage.vue'
import IdentifyCodeManage from '@/views/channels/identify-code-manage.vue'
import AuthorizationList from '@/views/businessAccountAuth/List.vue'
import ChannelSelect from '@/components/ChannelSelect.vue'
import ChannelAccountSelect from '@/components/ChannelAccountSelect.vue'
import EntitySelect from '@/components/EntitySelect.vue'
import { businessAccountAuthApi } from '@/api/businessAccountAuth'
import channelAccountApi from '@/api/channelAccount'
import channelIdentifyCodeApi from '@/api/channelIdentifyCode'
import channelCatalogApi from '@/api/channelCatalog'
import { settle } from './settle-helper'

vi.mock('@/api/channelAccount', () => ({ default: { listChannels: vi.fn() } }))
vi.mock('@/api/channelIdentifyCode', () => ({ default: { list: vi.fn() } }))
vi.mock('@/api/channelCatalog', () => ({ default: { catalog: vi.fn(), getEdition: vi.fn() } }))
vi.mock('@/api/businessAccountAuth', () => ({ businessAccountAuthApi: { list: vi.fn() } }))
vi.mock('@/api/crm', () => ({ crmApi: { businessDictionary: async () => ({ list: [{ code: 'logistics', name: '物流', enabled: true }] }) } }))
vi.mock('@/api/inbox', () => ({ inboxApi: { listAgents: async () => [{ id: 1, real_name: '甲' }, { id: 2, real_name: '乙' }] } }))
vi.mock('@/stores/permission', () => ({ usePermissionStore: () => ({ isAdmin: true }) }))

const channels = [{ id: 10, code: 'first', name: '渠道甲' }, { id: 20, code: 'second', name: '渠道乙' }]
const accounts = [
  { id: 11, channel_id: 10, channel_code: 'first', name: '账号甲' },
  { id: 21, channel_id: 20, channel_code: 'second', name: '账号乙' }
]
const authorizations = [
  { id: 101, user_id: 1, channel: 'first', account_id: '11', scope: 'read' },
  { id: 102, user_id: 2, channel: 'second', account_id: '21', scope: 'write' }
]

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  i18n.global.locale.value = 'zh'
  channelAccountApi.listChannels.mockResolvedValue({ list: channels })
  channelCatalogApi.catalog.mockResolvedValue({ channels, accounts })
  channelCatalogApi.getEdition.mockResolvedValue({ effective: 'opensource', source: 'default' })
  businessAccountAuthApi.list.mockResolvedValue({ list: authorizations })
})

async function mountPage(view) {
  const wrapper = mount(view, { global: { plugins: [createPinia(), ElementPlus, i18n] } })
  await settle(wrapper)
  return wrapper
}

async function selectOption(wrapper, component, value) {
  wrapper.getComponent(component).getComponent(ElSelect).vm.$emit('update:modelValue', value)
  await settle(wrapper)
}

describe('业务账号授权', () => {
  it('选定渠道前禁用账号，换渠道或清空时不沿用旧账号', async () => {
    const wrapper = await mountPage(AuthorizationList)
    await wrapper.get('.head-actions .el-button--primary').trigger('click')
    await settle(wrapper)
    const account = wrapper.getComponent(ChannelAccountSelect)
    expect(account.props('disabled')).toBe(true)
    await selectOption(wrapper, ChannelSelect, 'first')
    expect(account.props('disabled')).toBe(false)
    await selectOption(wrapper, ChannelAccountSelect, 11)
    expect(account.props('modelValue')).toBe(11)
    await selectOption(wrapper, ChannelSelect, 'second')
    expect(account.props('modelValue')).toBeFalsy()
    expect(account.props('channel')).toBe('second')
    await selectOption(wrapper, ChannelAccountSelect, 21)
    await selectOption(wrapper, ChannelSelect, undefined)
    expect(account.props('modelValue')).toBeFalsy()
    expect(account.props('disabled')).toBe(true)
  })

  it('账号换渠道后不显示旧的外键值', async () => {
    const wrapper = await mountPage(AuthorizationList)
    await wrapper.get('.head-actions .el-button--primary').trigger('click')
    await settle(wrapper)
    await selectOption(wrapper, ChannelSelect, 'first')
    await selectOption(wrapper, ChannelAccountSelect, 11)
    await selectOption(wrapper, ChannelSelect, 'second')
    expect(wrapper.getComponent(ChannelAccountSelect).getComponent(ElSelect).props('modelValue')).toBeNull()
  })

  it('清除用户筛选后不会被迟到结果覆盖', async () => {
    const previous = Promise.withResolvers()
    const wrapper = await mountPage(AuthorizationList)
    businessAccountAuthApi.list.mockReturnValueOnce(previous.promise)
    await selectOption(wrapper, EntitySelect, 1)
    expect(businessAccountAuthApi.list).toHaveBeenLastCalledWith({ user_id: 1, include_channel: true })
    await selectOption(wrapper, EntitySelect, undefined)
    expect(businessAccountAuthApi.list).toHaveBeenLastCalledWith({ include_channel: true })
    previous.resolve({ list: [authorizations[0]] })
    await settle(wrapper)
    expect(wrapper.text()).toContain('账号乙')
  })

  it('筛选读取失败时不保留之前用户的授权记录', async () => {
    const wrapper = await mountPage(AuthorizationList)
    businessAccountAuthApi.list.mockRejectedValueOnce(new Error('加载失败'))
    await selectOption(wrapper, EntitySelect, 2)
    expect(wrapper.text()).not.toContain('账号甲')
    expect(wrapper.text()).toContain('授权记录加载失败')
    await selectOption(wrapper, EntitySelect, undefined)
    expect(wrapper.text()).toContain('账号甲')
  })
})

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
    channelAccountApi.listChannels.mockReturnValueOnce(previous.promise)
    await wrapper.get('input[placeholder="渠道名称/编码"]').setValue('渠道甲')
    await wrapper.get('.el-form button:first-child').trigger('click')
    expect(channelAccountApi.listChannels).toHaveBeenLastCalledWith({ keyword: '渠道甲' })
    await wrapper.get('.el-form button:nth-child(2)').trigger('click')
    await settle(wrapper)
    previous.resolve({ list: [channels[0]] })
    await settle(wrapper)
    expect(wrapper.text()).toContain('渠道乙')
  })

  it('列表空值兼容空数组，失败时不会继续展示旧结果', async () => {
    const wrapper = await mountPage(ChannelManage)
    channelAccountApi.listChannels.mockRejectedValueOnce(new Error('加载失败')).mockResolvedValueOnce({ list: null, total: 0 })
    await wrapper.get('.el-form button:first-child').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('渠道甲')
    expect(wrapper.text()).toContain('渠道加载失败')
    await wrapper.get('.el-form button:nth-child(2)').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('渠道加载失败')
    expect(wrapper.find('.el-table__empty-block').exists()).toBe(true)
  })
})
