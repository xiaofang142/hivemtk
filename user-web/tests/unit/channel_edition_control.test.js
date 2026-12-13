import { beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import i18n from '@/i18n'
import ChannelManage from '@/views/channels/channel-manage.vue'
import channelAccountApi from '@/api/channelAccount'
import channelCatalogApi from '@/api/channelCatalog'
import { useUserStore } from '@/stores/user'
import resources from '@/i18n/resources.json'
import { settle } from './settle-helper'

vi.mock('@/api/channelAccount', () => ({ default: {
  listChannels: vi.fn()
} }))
vi.mock('@/api/channelCatalog', () => ({ default: {
  catalog: vi.fn(), getEdition: vi.fn(), setEdition: vi.fn(), setTenantEnabled: vi.fn()
} }))

const mountPage = async (role) => {
  const pinia = createPinia()
  useUserStore(pinia).setUserInfo({ id: 1, username: role, role })
  const wrapper = mount(ChannelManage, { global: { plugins: [pinia, ElementPlus, i18n] } })
  await settle(wrapper)
  return wrapper
}

beforeEach(() => {
  vi.clearAllMocks()
  i18n.global.locale.value = 'zh'
  channelAccountApi.listChannels.mockResolvedValue([{ id: 2, code: 'qq', name: 'QQ', enabled: true }])
  channelCatalogApi.catalog.mockResolvedValue({ channels: [], accounts: [] })
  channelCatalogApi.getEdition.mockResolvedValue({ version_type: 'opensource', source: 'default' })
  channelCatalogApi.setEdition.mockResolvedValue({})
})

describe('渠道控制页版本类型', () => {
  it.each(resources.locales.flatMap(locale => [
    [locale, 'tenant', 'channels.editionSource.tenant'],
    [locale, 'env', 'channels.editionSource.env'],
    [locale, 'default', 'channels.editionSource.default']
  ]))('%s 将 %s 来源显示为已翻译标签', async (locale, source, key) => {
    i18n.global.locale.value = locale
    channelCatalogApi.getEdition.mockResolvedValue({ version_type: 'opensource', source })
    const wrapper = await mountPage('admin')
    try {
      const label = i18n.global.t(key)
      expect(label).not.toBe(key)
      expect(wrapper.get('.edition-source').text()).toContain(label)
    } finally {
      wrapper.unmount()
    }
  })

  it.each(['', null, undefined, 'unknown', 'toString', '__proto__'])('来源为 %s 时显示默认来源', async source => {
    channelCatalogApi.getEdition.mockResolvedValue({ version_type: 'opensource', source })
    const wrapper = await mountPage('admin')
    try {
      expect(wrapper.get('.edition-source').text()).toContain('默认值')
    } finally {
      wrapper.unmount()
    }
  })

  it('切换界面语言后即时更新来源标签', async () => {
    channelCatalogApi.getEdition.mockResolvedValue({ version_type: 'custom', source: 'tenant' })
    const wrapper = await mountPage('admin')
    try {
      expect(wrapper.get('.edition-source').text()).toContain('本租户设置')
      i18n.global.locale.value = 'en'
      await settle(wrapper)
      expect(wrapper.get('.edition-source').text()).toContain('Tenant setting')
    } finally {
      wrapper.unmount()
    }
  })

  it('管理员看到当前版本与来源，并可切换为定制版', async () => {
    const wrapper = await mountPage('admin')
    try {
      const control = wrapper.get('[data-testid="channel-edition-control"]')
      expect(control.text()).toContain('渠道控制')
      expect(control.text()).toContain('开源版')
      expect(control.text()).toContain('默认值')
      expect(control.find('[data-testid="channel-edition-save"]').attributes('disabled')).toBeDefined()

      const radios = wrapper.findAll('[data-testid="channel-edition-radio"] input[type="radio"]')
      await radios[1].setValue()
      await settle(wrapper)
      await wrapper.get('[data-testid="channel-edition-save"]').trigger('click')
      await settle(wrapper)

      expect(channelCatalogApi.setEdition).toHaveBeenCalledWith('custom')
      // 保存后用 PUT 响应直接回显，不再补发 GET：少一次往返，也避免读到旧缓存。
      expect(channelCatalogApi.getEdition).toHaveBeenCalledTimes(1)
    } finally {
      wrapper.unmount()
    }
  })

  it('非管理员只能查看，不能修改版本类型', async () => {
    const wrapper = await mountPage('member')
    try {
      const radios = wrapper.findAll('[data-testid="channel-edition-radio"] input[type="radio"]')
      expect(radios.length).toBeGreaterThan(0)
      radios.forEach(radio => expect(radio.attributes('disabled')).toBeDefined())
      expect(wrapper.get('[data-testid="channel-edition-save"]').attributes('disabled')).toBeDefined()
      expect(wrapper.text()).toContain('仅管理员可以修改版本类型')
    } finally {
      wrapper.unmount()
    }
  })
})
