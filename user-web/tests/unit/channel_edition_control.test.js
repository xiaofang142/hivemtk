import { beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import ChannelManage from '@/views/channels/channel-manage.vue'
import channelAccountApi from '@/api/channelAccount'
import channelCatalogApi from '@/api/channelCatalog'
import channelEditionApi from '@/api/channelEdition'
import { useUserStore } from '@/stores/user'
import { settle } from './settle-helper'

vi.mock('@/api/channelAccount', () => ({ default: {
  listChannels: vi.fn()
} }))
vi.mock('@/api/channelCatalog', () => ({ default: {
  catalog: vi.fn()
} }))
vi.mock('@/api/channelEdition', () => ({ default: {
  get: vi.fn(),
  update: vi.fn(),
  reset: vi.fn()
} }))

const heartbeatCustom = {
  effective: 'custom', source: 'heartbeat', local: '', has_local: false,
  heartbeat: 'custom', heartbeat_confirmed: true, options: ['opensource', 'custom']
}
const localCustom = {
  effective: 'custom', source: 'local', local: 'custom', has_local: true,
  heartbeat: 'custom', heartbeat_confirmed: true, options: ['opensource', 'custom']
}

function mountPage(role = 'admin') {
  const pinia = createPinia()
  const user = useUserStore(pinia)
  user.setUserInfo({ id: 1, username: role, role })
  return mount(ChannelManage, { global: { plugins: [pinia, ElementPlus, i18n] } })
}

beforeEach(() => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  channelAccountApi.listChannels.mockResolvedValue({ list: [{ id: 1, code: 'telegram', name: 'Telegram', enabled: true }] })
  channelCatalogApi.catalog.mockResolvedValue({ channels: [{ id: 1, code: 'telegram', name: 'Telegram', enabled: true }], accounts: [] })
  channelEditionApi.get.mockResolvedValue(heartbeatCustom)
  channelEditionApi.update.mockResolvedValue(localCustom)
  channelEditionApi.reset.mockResolvedValue(heartbeatCustom)
})

describe('渠道控制版本类型', () => {
  it('展示生效值与来源，并允许管理员切换', async () => {
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      expect(channelEditionApi.get).toHaveBeenCalled()
      expect(wrapper.get('[data-testid="edition-current"]').text()).toContain('定制版')
      expect(wrapper.get('[data-testid="edition-source"]').text()).toContain('平台心跳')

      const opensource = wrapper.findAll('[data-testid="edition-switch"] input[type="radio"]')[0]
      await opensource.setValue()
      await settle(wrapper)
      expect(channelEditionApi.update).toHaveBeenCalledWith('opensource')
      expect(wrapper.get('[data-testid="edition-current"]').text()).toContain('本地设置')
    } finally { wrapper.unmount() }
  })

  it('存在本地设置时可恢复跟随平台默认', async () => {
    channelEditionApi.get.mockResolvedValue(localCustom)
    const wrapper = mountPage()
    try {
      await settle(wrapper)
      const reset = wrapper.get('[data-testid="edition-reset"]')
      await reset.trigger('click')
      await settle(wrapper)
      expect(channelEditionApi.reset).toHaveBeenCalled()
      expect(wrapper.find('[data-testid="edition-reset"]').exists()).toBe(false)
    } finally { wrapper.unmount() }
  })

  it('非管理员只能查看，不能切换', async () => {
    const wrapper = mountPage('agent')
    try {
      await settle(wrapper)
      const radios = wrapper.findAll('[data-testid="edition-switch"] input[type="radio"]')
      expect(radios.length).toBe(2)
      expect(radios.every(radio => radio.attributes('disabled') !== undefined)).toBe(true)
      expect(wrapper.text()).toContain('仅管理员可修改版本类型')
    } finally { wrapper.unmount() }
  })
})
