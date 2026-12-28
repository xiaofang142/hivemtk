import { beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import ChannelAccess from '@/views/channels/ChannelAccess.vue'
import { settle } from './settle-helper'

const push = vi.hoisted(() => vi.fn())
const groupApi = vi.hoisted(() => ({ listChannelGroupOptions: vi.fn() }))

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

  it('配置按钮进入通用渠道账号页', async () => {
    const wrapper = mount(ChannelAccess, { global: { plugins: [createPinia(), ElementPlus, i18n] } })
    try {
      await settle(wrapper)
      await wrapper.get('[data-testid="channel-access-configure-sagex"]').trigger('click')
      expect(push).toHaveBeenCalledWith('/channels/accounts')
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
      expect(push).toHaveBeenCalledWith('/channels/adapters')
    } finally {
      wrapper.unmount()
    }
  })
})
