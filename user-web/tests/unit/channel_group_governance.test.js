import { beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import ElementPlus, { ElMessageBox } from 'element-plus'
import i18n from '@/i18n'
import ChannelManage from '@/views/channels/channel-manage.vue'
import { useUserStore } from '@/stores/user'
import { settle } from './settle-helper'

const groupApi = vi.hoisted(() => ({
  listChannelGroups: vi.fn(),
  listChannelGroupOptions: vi.fn(),
  getChannelGroup: vi.fn(),
  setChannelGroupTenantEnabled: vi.fn(),
  createChannelGroup: vi.fn(),
  updateChannelGroup: vi.fn(),
  deleteChannelGroup: vi.fn()
}))
const catalogApi = vi.hoisted(() => ({
  catalog: vi.fn(),
  managedAccounts: vi.fn(),
  updateManagedAccount: vi.fn(),
  setAccountStatus: vi.fn(),
  setTenantEnabled: vi.fn()
}))
const accountApi = vi.hoisted(() => ({ listChannels: vi.fn() }))

vi.mock('@/api/channelGroup.js', () => groupApi)
vi.mock('@/api/channelGroup', () => groupApi)
vi.mock('@/api/channelCatalog.js', () => ({ default: catalogApi }))
vi.mock('@/api/channelAccount.js', () => ({ default: accountApi }))

const rows = [
  {
    id: 1,
    group_code: 'sagex',
    name: 'SageX 采集与桥接',
    direction: 'both',
    outbound_path: 'bridge_outbox',
    mine_mode: 'bridge',
    transports: ['http'],
    capabilities: { bridge_outbox: true },
    enabled: true,
    sort_order: 10,
    remark: ''
  },
  {
    id: 2,
    group_code: 'shop_custom',
    name: '自定义分组',
    direction: 'inbound',
    outbound_path: 'none',
    mine_mode: 'none',
    transports: ['http'],
    capabilities: { custom_cap: true },
    enabled: true,
    sort_order: 20,
    remark: ''
  }
]

function mountManage(role = 'admin') {
  const pinia = createPinia()
  useUserStore(pinia).setUserInfo({ role })
  return mount(ChannelManage, { global: { plugins: [pinia, ElementPlus, i18n] } })
}

beforeEach(() => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  groupApi.listChannelGroups.mockResolvedValue({ list: rows.map(row => ({ ...row, capabilities: { ...row.capabilities } })) })
  groupApi.listChannelGroupOptions.mockResolvedValue({ list: rows })
  groupApi.setChannelGroupTenantEnabled.mockResolvedValue({})
  groupApi.createChannelGroup.mockResolvedValue({})
  groupApi.updateChannelGroup.mockResolvedValue({})
  groupApi.deleteChannelGroup.mockResolvedValue({})
  catalogApi.catalog.mockResolvedValue({ channels: [], accounts: [] })
  accountApi.listChannels.mockResolvedValue({ list: [] })
  vi.spyOn(ElMessageBox, 'confirm').mockResolvedValue('confirm')
})

describe('渠道分组治理页面', () => {
  it('管理员切换租户级启停并刷新分组选项与目录', async () => {
    const wrapper = mountManage('admin')
    try {
      await settle(wrapper)
      const switchControl = wrapper.get('[data-testid="channel-group-enabled-sagex"]')
      await switchControl.trigger('click')
      await settle(wrapper)
      expect(groupApi.setChannelGroupTenantEnabled).toHaveBeenCalledWith('sagex', false)
      expect(groupApi.listChannelGroupOptions).toHaveBeenCalled()
      expect(catalogApi.catalog).toHaveBeenCalled()
    } finally {
      wrapper.unmount()
    }
  })

  it('管理员新增自定义分组', async () => {
    const wrapper = mountManage('admin')
    try {
      await settle(wrapper)
      await wrapper.get('[data-testid="channel-group-create"]').trigger('click')
      await settle(wrapper)
      await wrapper.get('[data-testid="channel-group-code"]').setValue('new_custom')
      await wrapper.get('[data-testid="channel-group-name"]').setValue('新分组')
      await wrapper.get('[data-testid="channel-group-capabilities"]').setValue('{"custom_cap": true}')
      await wrapper.get('[data-testid="channel-group-save"]').trigger('click')
      await settle(wrapper)
      expect(groupApi.createChannelGroup).toHaveBeenCalledTimes(1)
      const createPayload = groupApi.createChannelGroup.mock.calls[0][0]
      expect(createPayload.group_code).toBe('new_custom')
      expect(createPayload.name).toBe('新分组')
      expect(createPayload.capabilities).toEqual({ custom_cap: true })
    } finally {
      wrapper.unmount()
    }
  })

  it('管理员编辑分组', async () => {
    const wrapper = mountManage('admin')
    try {
      await settle(wrapper)
      await wrapper.get('[data-testid="channel-group-edit-sagex"]').trigger('click')
      await settle(wrapper)
      await wrapper.get('[data-testid="channel-group-name"]').setValue('SageX 更新')
      await wrapper.get('[data-testid="channel-group-save"]').trigger('click')
      await settle(wrapper)
      expect(groupApi.updateChannelGroup).toHaveBeenCalledWith('sagex', expect.objectContaining({ name: 'SageX 更新' }))
    } finally {
      wrapper.unmount()
    }
  })

  it('管理员删除分组后刷新列表', async () => {
    const wrapper = mountManage('admin')
    try {
      await settle(wrapper)
      await wrapper.get('[data-testid="channel-group-delete-shop_custom"]').trigger('click')
      await settle(wrapper)
      expect(ElMessageBox.confirm).toHaveBeenCalled()
      expect(groupApi.deleteChannelGroup).toHaveBeenCalledWith('shop_custom')
      expect(groupApi.listChannelGroups.mock.calls.length).toBeGreaterThanOrEqual(2)
    } finally {
      wrapper.unmount()
    }
  })

  it('非管理员只读查看，不渲染管理入口且开关不可操作', async () => {
    const wrapper = mountManage('staff')
    try {
      await settle(wrapper)
      expect(wrapper.find('[data-testid="channel-group-create"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="channel-group-edit-sagex"]').exists()).toBe(false)
      const switchControl = wrapper.get('[data-testid="channel-group-enabled-sagex"]')
      expect(switchControl.classes()).toContain('is-disabled')
      await switchControl.trigger('click')
      await settle(wrapper)
      expect(groupApi.setChannelGroupTenantEnabled).not.toHaveBeenCalled()
    } finally {
      wrapper.unmount()
    }
  })

  it('能力 JSON 非法时阻止保存', async () => {
    const wrapper = mountManage('admin')
    try {
      await settle(wrapper)
      await wrapper.get('[data-testid="channel-group-create"]').trigger('click')
      await settle(wrapper)
      await wrapper.get('[data-testid="channel-group-code"]').setValue('bad_custom')
      await wrapper.get('[data-testid="channel-group-name"]').setValue('非法能力')
      await wrapper.get('[data-testid="channel-group-capabilities"]').setValue('[1,2,3]')
      await wrapper.get('[data-testid="channel-group-save"]').trigger('click')
      await settle(wrapper)
      expect(groupApi.createChannelGroup).not.toHaveBeenCalled()
    } finally {
      wrapper.unmount()
    }
  })
})
