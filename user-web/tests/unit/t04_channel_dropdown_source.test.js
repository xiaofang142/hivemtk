import { describe, expect, it, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createPinia, setActivePinia } from 'pinia'
import ChannelSelect from '@/components/ChannelSelect.vue'
import { useChannelGroupStore } from '@/stores/channelGroup'
import { useChannelCatalogStore } from '@/stores/channelCatalog'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({
  listChannelGroupOptions: vi.fn(),
  listChannelGroups: vi.fn(),
  catalog: vi.fn(),
  listChannels: vi.fn()
}))

vi.mock('@/api/channelGroup.js', () => ({
  listChannelGroupOptions: api.listChannelGroupOptions,
  listChannelGroups: api.listChannelGroups,
  getChannelGroup: vi.fn()
}))
vi.mock('@/api/channelCatalog.js', () => ({
  default: {
    catalog: api.catalog,
    setTenantEnabled: vi.fn(),
    managedAccounts: vi.fn(),
    updateManagedAccount: vi.fn(),
    setAccountStatus: vi.fn()
  }
}))
vi.mock('@/api/channelAccount.js', () => ({
  default: { listChannels: api.listChannels }
}))

const GROUPS = [
  { group_code: 'sagex', name: 'SageX 采集与桥接', direction: 'both', capabilities: { bridge_outbox: true }, enabled: true },
  { group_code: 'telegram', name: 'Telegram API', direction: 'both', capabilities: { webhook: true }, enabled: true },
  { group_code: 'wecom', name: '企业微信自建应用', direction: 'both', capabilities: { managed_identity: true }, enabled: true }
]

describe('表驱动渠道分组下拉源', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    api.listChannelGroupOptions.mockReset().mockResolvedValue({ list: GROUPS })
    api.listChannelGroups.mockReset().mockResolvedValue({ list: GROUPS })
    api.catalog.mockReset().mockResolvedValue({ channels: [], accounts: [] })
    api.listChannels.mockReset().mockResolvedValue([])
  })

  it('分组下拉完全由 /api/channel-groups/options 驱动，选项值与展示名来自接口', async () => {
    const store = useChannelGroupStore()
    await store.ensure()
    expect(api.listChannelGroupOptions).toHaveBeenCalledTimes(1)
    expect(store.options.map(option => option.value)).toEqual(['sagex', 'telegram', 'wecom'])
    expect(store.options.map(option => option.label)).toEqual(['SageX 采集与桥接', 'Telegram API', '企业微信自建应用'])
    expect(store.hasCapability('sagex', 'bridge_outbox')).toBe(true)
    expect(store.tagType('sagex')).toBe('primary')
  })

  it('ChannelSelect 接受分组编码或分组数字 ID 作为选项值', async () => {
    const wrapper = mount(ChannelSelect, {
      props: { modelValue: 'sagex', valueKey: 'group_code' },
      global: { plugins: [createPinia(), ElementPlus] }
    })
    try {
      await settle(wrapper)
      expect(wrapper.text()).toContain('SageX 采集与桥接')
      expect(api.listChannelGroupOptions).toHaveBeenCalled()
    } finally {
      wrapper.unmount()
    }
  })

  it('账号下拉按账号 group_code 收敛，关联值仍是账号数字 ID', async () => {
    api.catalog.mockResolvedValue({
      channels: [
        { id: 31, code: 'telegram', name: 'Telegram', label: 'Telegram' },
        { id: 2, code: 'wecom', name: '企业微信', label: '企业微信' }
      ],
      accounts: [
        { id: 7, channel_id: 31, channel_code: 'telegram', group_code: 'telegram', name: 'TG 客服号' },
        { id: 8, channel_id: 2, channel_code: 'wecom', group_code: 'wecom', name: '企微客服号' }
      ]
    })
    api.listChannels.mockResolvedValue([])
    const catalog = useChannelCatalogStore()
    await catalog.ensure()

    const tg = catalog.accountOptions('telegram')
    expect(tg).toHaveLength(1)
    expect(tg[0]).toMatchObject({ value: 7, channel_code: 'telegram', group_code: 'telegram' })
    expect(catalog.accountOptions(31)[0].value).toBe(7)
    expect(catalog.accountLabel(8)).toBe('企微客服号')
  })
})
