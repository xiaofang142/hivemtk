import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { settle } from './settle-helper'

const tenantApi = vi.hoisted(() => ({ getInfo: vi.fn(), isMultiTenant: vi.fn() }))
const systemApi = vi.hoisted(() => ({ getConfig: vi.fn(), saveConfig: vi.fn() }))

vi.mock('@/api/tenant', () => ({ TenantApi: tenantApi }))
vi.mock('@/api/system', () => ({ SystemApi: systemApi }))

import Config from '@/views/system/Config.vue'
import i18n from '@/i18n'

enableAutoUnmount(afterEach)

const storedConfig = {
  id: 52,
  tenant_id: 7,
  site_name: 'Example site',
  website_url: 'https://example.test',
  logo_url: 'https://example.test/logo.svg',
  theme_color: '#123456',
  seo_keywords: 'crm, support',
  seo_description: 'Example description',
  service_phone: '+15550001111',
  service_email: 'help@example.test',
  icp_record: 'ICP-123',
  police_record: '公安-456',
  enable_register: true,
  enable_email_marketing: false,
  enable_rag: true,
  maintenance_mode: false,
  max_users: 0,
  max_upload_size_mb: 72
}

const mountConfig = async () => {
  const wrapper = mount(Config, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
  return wrapper
}

describe('system/Config.vue save contract', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    tenantApi.isMultiTenant.mockResolvedValue(false)
    tenantApi.getInfo.mockResolvedValue(null)
    systemApi.getConfig.mockResolvedValue({ ...storedConfig })
    systemApi.saveConfig.mockResolvedValue({ ...storedConfig })
  })

  it('does not allow whole-config save after loading the config failed', async () => {
    systemApi.getConfig.mockRejectedValue(new Error('config unavailable'))
    const wrapper = await mountConfig()

    const saveButton = wrapper.get('.card-header button')
    expect(saveButton.element.disabled).toBe(true)
    await saveButton.trigger('click')
    await settle(wrapper)

    expect(systemApi.saveConfig).not.toHaveBeenCalled()
  })

  it.each([{}, { site_name: 'Partial' }, { ...storedConfig, enable_register: 'false' }, []])('rejects incomplete or invalid settings and allows a retry %#', async (response) => {
    systemApi.getConfig.mockResolvedValueOnce(response)
    const wrapper = await mountConfig()

    const saveButton = wrapper.get('.card-header button')
    expect(saveButton.element.disabled).toBe(true)
    await saveButton.trigger('click')
    await settle(wrapper)

    expect(systemApi.saveConfig).not.toHaveBeenCalled()
    await wrapper.get('.el-alert button').trigger('click')
    await settle(wrapper)
    expect(saveButton.element.disabled).toBe(false)
    expect(wrapper.get('input').element.value).toBe(storedConfig.site_name)
  })

  it('does not expose persisted switches without runtime consumers', async () => {
    const wrapper = await mountConfig()

    expect(wrapper.text()).not.toContain('邮件营销')
    expect(wrapper.text()).not.toContain('RAG 智能体')
    expect(wrapper.text()).not.toContain('维护模式')
  })

  it('submits rendered settings without hidden row and user-limit fields', async () => {
    const wrapper = await mountConfig()

    await wrapper.get('.card-header button').trigger('click')
    await settle(wrapper)

    const [payload] = systemApi.saveConfig.mock.calls[0]
    expect(payload).toEqual({
      site_name: 'Example site',
      website_url: 'https://example.test',
      logo_url: 'https://example.test/logo.svg',
      theme_color: '#123456',
      seo_keywords: 'crm, support',
      seo_description: 'Example description',
      service_phone: '+15550001111',
      service_email: 'help@example.test',
      icp_record: 'ICP-123',
      police_record: '公安-456',
      enable_register: true,
      max_upload_size_mb: 72
    })
  })
})
