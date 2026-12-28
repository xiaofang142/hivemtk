import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import ChannelAccess from '@/views/channels/ChannelAccess.vue'
import { usePermissionStore } from '@/stores/permission'
import { useUserStore } from '@/stores/user'
import { settle } from './settle-helper'

const push = vi.hoisted(() => vi.fn())
const groupApi = vi.hoisted(() => ({ listChannelGroupOptions: vi.fn() }))
const listApps = vi.hoisted(() => vi.fn())
vi.mock('@/api/adapterAccount', () => ({ default: { list: listApps } }))

vi.mock('vue-router', () => ({ useRouter: () => ({ push }) }))
vi.mock('@/api/channelGroup', () => ({
  listChannelGroupOptions: groupApi.listChannelGroupOptions,
  listChannelGroups: vi.fn(),
  getChannelGroup: vi.fn()
}))

const groups = [
  {
    group_code: 'sagex',
    name: 'SageX 采集与桥接',
    direction: 'both',
    outbound_path: 'bridge_outbox',
    mine_mode: 'bridge',
    transports: ['http'],
    capabilities: { bridge_outbox: true, local_collector: true, disabled: false },
    enabled: true,
    remark: '统一采集与桥接'
  },
  {
    group_code: 'custom',
    name: '通用回调',
    direction: 'inbound',
    outbound_path: 'none',
    mine_mode: 'none',
    transports: ['http', 'websocket'],
    capabilities: { webhook: true },
    experimental: true,
    enabled: false
  }
]

beforeEach(() => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  groupApi.listChannelGroupOptions.mockResolvedValue({ list: groups })
})

describe('渠道接入配置通用分组渲染', () => {
  it('按 /api/channel-groups/options 渲染分组能力与传输方式，不硬编码品牌卡片', async () => {
    const wrapper = mount(ChannelAccess, { global: { plugins: [createPinia(), ElementPlus, i18n] } })
    try {
      await settle(wrapper)
      expect(groupApi.listChannelGroupOptions).toHaveBeenCalledTimes(1)
      expect(wrapper.text()).toContain('SageX 采集与桥接')
      expect(wrapper.text()).toContain('通用回调')
      expect(wrapper.get('[data-testid="channel-access-sagex"]').text()).toContain('bridge_outbox')
      expect(wrapper.get('[data-testid="channel-access-sagex"]').text()).not.toContain('disabled')
      expect(wrapper.get('[data-testid="channel-access-sagex"]').text()).toContain('bridge')
      const technical = wrapper.get('[data-testid="channel-access-sagex"] details.access-technical')
      expect(technical.attributes('open')).toBeUndefined()
      expect(technical.get('summary').text()).toContain('技术详情')
      expect(wrapper.get('[data-testid="channel-access-custom"]').text()).toContain('webhook')
      expect(wrapper.get('[data-testid="channel-access-custom"]').text()).toContain('http / websocket')
      expect(wrapper.get('[data-testid="channel-access-custom"]').text()).toContain('入站')
      expect(wrapper.get('[data-testid="channel-access-custom"]').text()).toContain('停用')
      expect(wrapper.find('[data-testid="channel-access-relay_missing"]').exists()).toBe(false)
    } finally {
      wrapper.unmount()
    }
  })

  it('按所选分组进入渠道账号页，不查询桥接分组的平台应用', async () => {
    const wrapper = mount(ChannelAccess, { global: { plugins: [createPinia(), ElementPlus, i18n] } })
    try {
      await settle(wrapper)
      await wrapper.get('[data-testid="channel-access-configure-sagex"]').trigger('click')
      expect(push).toHaveBeenCalledWith({ path: '/channels/accounts', query: { group_code: 'sagex', source: 'access' } })
      expect(listApps).not.toHaveBeenCalled()
    } finally {
      wrapper.unmount()
    }
  })

  it('平台分组卡片提供平台应用凭据入口', async () => {
    groupApi.listChannelGroupOptions.mockResolvedValueOnce({ list: [
      { group_code: 'feishu', name: '飞书', enabled: true },
      { group_code: 'custom', name: '通用回调', enabled: true }
    ] })
    const wrapper = mount(ChannelAccess, { global: { plugins: [createPinia(), ElementPlus, i18n] } })
    try {
      await settle(wrapper)
      expect(wrapper.find('[data-testid="channel-access-adapters-custom"]').exists()).toBe(false)
      await wrapper.get('[data-testid="channel-access-adapters-feishu"]').trigger('click')
      expect(push).toHaveBeenCalledWith({ path: '/channels/adapters', query: { group_code: 'feishu', source: 'access' } })
    } finally {
      wrapper.unmount()
    }
  })
})

describe('按接入分组继续配置业务账号', () => {
  let wrapper
  const linked = { group_code: 'feishu', id: 22, channel_account_id: 67, account_name: '同名应用', identify_code: 'secret-code' }
  async function openAccess() {
    const pinia = createPinia()
    useUserStore(pinia).setUserInfo({ role: 'admin' })
    const permission = usePermissionStore(pinia)
    permission.menusLoaded = true
    permission.menus = [{ path: '/channels/accounts' }]
    groupApi.listChannelGroupOptions.mockResolvedValueOnce({ list: [{ group_code: 'feishu', name: '飞书', enabled: true }, groups[0]] })
    wrapper = mount(ChannelAccess, { global: { plugins: [pinia, ElementPlus, i18n] } })
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('前往人员管理配置员工通知')
    await wrapper.get('[data-testid="channel-access-configure-feishu"]').trigger('click')
    await settle(wrapper)
  }
  afterEach(() => wrapper?.unmount())

  it('唯一关联只传业务账号 ID、分组与来源', async () => {
    listApps.mockResolvedValueOnce({ list: [linked], total: 1 })
    await openAccess()
    expect(listApps).toHaveBeenCalledWith(expect.objectContaining({ group_code: 'feishu' }))
    expect(push).toHaveBeenCalledWith({ path: '/channels/accounts', query: { group_code: 'feishu', source: 'access', channel_account_id: '67' } })
  })

  it('多页同名候选等待选择，不取首条', async () => {
    listApps.mockResolvedValueOnce({ list: [linked], total: 2, page_size: 1 })
      .mockResolvedValueOnce({ list: [{ ...linked, id: 23, channel_account_id: '99' }], total: 2, page_size: 1 })
    await openAccess()
    expect(listApps).toHaveBeenLastCalledWith(expect.objectContaining({ group_code: 'feishu', page: 2, page_size: 1 }))
    expect(push).not.toHaveBeenCalled()
    expect(wrapper.text()).not.toContain('secret-code')
    await wrapper.get('[data-testid="channel-access-account-99"]').trigger('click')
    expect(push).toHaveBeenCalledWith({ path: '/channels/accounts', query: { group_code: 'feishu', source: 'access', channel_account_id: '99' } })
  })

  it('读取失败或含未确认映射时只允许重查或明确选择，空列表可按组查找', async () => {
    listApps.mockRejectedValueOnce(new Error('secret-code')).mockResolvedValueOnce({ list: [linked, { ...linked, id: 23, channel_account_id: 0 }], total: 2 })
      .mockResolvedValueOnce({ list: [], total: 0 })
    await openAccess()
    expect(push).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('暂时无法检查')
    await wrapper.get('[data-testid="channel-access-retry"]').trigger('click')
    await settle(wrapper)
    expect(push).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('关联尚未确认')
    await wrapper.get('[data-testid="channel-access-retry"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('尚未查到平台应用')
    await wrapper.get('[data-testid="channel-access-browse"]').trigger('click')
    expect(push).toHaveBeenCalledWith({ path: '/channels/accounts', query: { group_code: 'feishu', source: 'access' } })
  })

  it('选择另一分组后过期结果不能迟到跳回原账号', async () => {
    const late = Promise.withResolvers()
    listApps.mockReturnValueOnce(late.promise)
    await openAccess()
    await wrapper.get('[data-testid="channel-access-configure-sagex"]').trigger('click')
    late.resolve({ list: [linked], total: 1 })
    await settle(wrapper)
    expect(push).toHaveBeenCalledTimes(1)
    expect(push).toHaveBeenCalledWith({ path: '/channels/accounts', query: { group_code: 'sagex', source: 'access' } })
  })
})
