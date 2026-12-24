import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import i18n from '@/i18n'
import ChannelManage from '@/views/channels/channel-manage.vue'
import channelCatalogApi from '@/api/channelCatalog'
import { useUserStore } from '@/stores/user'
import { settle } from './settle-helper'

const groupApi = vi.hoisted(() => ({ listChannelGroups: vi.fn() }))

vi.mock('@/api/channelGroup', () => ({ listChannelGroups: groupApi.listChannelGroups, listChannelGroupOptions: vi.fn() }))
vi.mock('@/api/channelCatalog', () => ({ default: { catalog: vi.fn(), getEdition: vi.fn() } }))

describe('渠道管理', () => {
  it.each(['admin', 'member'])('%s 只管理分组目录，不提供商户版本控制', async role => {
    vi.clearAllMocks()
    i18n.global.locale.value = 'zh'
    groupApi.listChannelGroups.mockResolvedValue([
      { group_code: 'relay_inbound', name: '入站中继', direction: 'both', enabled: false },
      { group_code: 'relay_direct', name: '直连发送', direction: 'both', enabled: true }
    ])
    channelCatalogApi.catalog.mockResolvedValue({ channels: [], accounts: [] })
    channelCatalogApi.getEdition.mockResolvedValue({ version_type: 'custom' })
    const pinia = createPinia()
    useUserStore(pinia).setUserInfo({ id: 1, username: role, role })
    const wrapper = mount(ChannelManage, { global: { plugins: [pinia, ElementPlus, i18n] } })
    try {
      await settle(wrapper)
      expect(wrapper.text()).toContain('入站中继')
      expect(wrapper.text()).toContain('直连发送')
      expect(wrapper.text()).not.toMatch(/开源版|定制版|版本类型|平台默认/)
      expect(wrapper.find('[data-testid="channel-edition-control"]').exists()).toBe(false)
      expect(channelCatalogApi.getEdition).not.toHaveBeenCalled()
    } finally {
      wrapper.unmount()
    }
  })
})
