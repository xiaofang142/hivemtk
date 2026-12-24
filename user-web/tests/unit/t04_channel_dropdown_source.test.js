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
  { group_code: 'relay_inbound', name: '入站中继', direction: 'both', capabilities: { webhook: true }, enabled: true },
  { group_code: 'relay_direct', name: '直连发送', direction: 'both', capabilities: { managed_identity: true }, enabled: true }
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
    expect(store.options.map(option => option.value)).toEqual(['sagex', 'relay_inbound', 'relay_direct'])
    expect(store.options.map(option => option.label)).toEqual(['SageX 采集与桥接', '入站中继', '直连发送'])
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
        { id: 31, code: 'legacy_a', name: '历史接入 A', label: '历史接入 A' },
        { id: 2, code: 'legacy_b', name: '历史接入 B', label: '历史接入 B' }
      ],
      accounts: [
        { id: 7, channel_id: 31, channel_code: 'legacy_a', group_code: 'relay_inbound', name: '入站客服号' },
        { id: 8, channel_id: 2, channel_code: 'legacy_b', group_code: 'relay_direct', name: '直连客服号' }
      ]
    })
    api.listChannels.mockResolvedValue([])
    const catalog = useChannelCatalogStore()
    await catalog.ensure()

    const inbound = catalog.accountOptions('relay_inbound')
    expect(inbound).toHaveLength(1)
    expect(inbound[0]).toMatchObject({ value: 7, channel_code: 'legacy_a', group_code: 'relay_inbound' })
    expect(catalog.accountOptions(31)[0].value).toBe(7)
    expect(catalog.accountLabel(8)).toBe('直连客服号')
  })
})
