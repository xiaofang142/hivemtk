import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'

const api = vi.hoisted(() => ({
  myModules: vi.fn(),
  syncModules: vi.fn(),
  moduleSyncLogs: vi.fn(),
  listMarketModules: vi.fn(),
  llmWallet: vi.fn(),
  llmPlans: vi.fn(),
  createLLMOrder: vi.fn()
}))

vi.mock('@/api/moduleMarket', () => ({
  default: {},
  myModules: api.myModules,
  syncModules: api.syncModules,
  moduleSyncLogs: api.moduleSyncLogs,
  listMarketModules: api.listMarketModules,
  llmWallet: api.llmWallet,
  llmPlans: api.llmPlans,
  createLLMOrder: api.createLLMOrder,
  priceLabel: (p) => (p ? `¥${(p / 100).toFixed(2)}` : ''),
  fmtPrice: (p) => (p ? `¥${(p / 100).toFixed(2)}` : ''),
  fmtTokens: (n) => Number(n || 0).toLocaleString(),
  MODULE_CATEGORY_LABEL: {},
  MODULE_SOURCE_LABEL: {},
  MODULE_STATUS_LABEL: {}
}))

vi.mock('@/stores/user', () => ({
  useUserStore: () => ({ userInfo: { id: 1 }, isLoggedIn: true })
}))

vi.mock('@/components/CashierDialog.vue', () => ({
  default: { name: 'CashierDialog', template: '<div />' }
}))

import MyModules from '@/views/moduleMarket/MyModules.vue'
import { settle } from './settle-helper'

const mounted = []

beforeEach(() => {
  api.myModules.mockReset()
  api.myModules.mockResolvedValue({ list: [{ module_key: 'llm-cloud', owned: true }] })
  api.syncModules.mockReset()
  api.moduleSyncLogs.mockReset()
  api.moduleSyncLogs.mockResolvedValue({ list: [], total: 0 })
  api.listMarketModules.mockReset()
  api.listMarketModules.mockResolvedValue({ list: [], platform_enabled: false })
  api.llmPlans.mockReset()
  api.llmPlans.mockResolvedValue([])
  api.createLLMOrder.mockReset()
  api.llmWallet.mockReset()
})

afterEach(() => {
  while (mounted.length) {
    mounted.pop().unmount()
  }
  document.body.innerHTML = ''
})

function mountPage() {
  const w = mount(MyModules, { global: { plugins: [ElementPlus, i18n] } })
  mounted.push(w)
  return w
}

describe('我的模块 · 平台钱包离线镜像展示', () => {
  it('离线档（platform_enabled=false + updated_at）显示同步时间标注与镜像余额', async () => {
    api.llmWallet.mockResolvedValue({
      exists: true,
      platform_enabled: false,
      input_tokens_remaining: 700,
      output_tokens_remaining: 300,
      low: false,
      expired: false,
      updated_at: '2026-11-11T08:30:00+08:00'
    })

    const w = mountPage()
    await settle(w)

    const text = w.text()
    expect(text).toContain('离线展示')
    expect(text).toContain('同步于')
    expect(text).toContain('700')
    expect(text).toContain('300')
  })

  it('在线档（platform_enabled=true）不显示离线标注', async () => {
    api.listMarketModules.mockResolvedValue({ list: [], platform_enabled: true })
    api.llmWallet.mockResolvedValue({
      exists: true,
      platform_enabled: true,
      input_tokens_remaining: 500,
      output_tokens_remaining: 500,
      low: false,
      expired: false
    })

    const w = mountPage()
    await settle(w)

    expect(w.text()).not.toContain('离线展示')
    expect(w.text()).toContain('500')
    expect(w.text()).not.toContain('尚未购买平台模型套餐')
    expect(w.find('.llm-locked').exists()).toBe(false)
  })

  it('在线且已开通但无钱包时提示尚未购买', async () => {
    api.listMarketModules.mockResolvedValue({ list: [], platform_enabled: true })
    api.llmWallet.mockResolvedValue({ exists: false })
    const wrapper = mountPage()
    await settle(wrapper)
    expect(wrapper.text()).toContain('尚未购买平台模型套餐')
    expect(wrapper.find('.bal-value').exists()).toBe(false)
  })

  it('离线无余额时仅显示连接提示', async () => {
    api.llmWallet.mockResolvedValue({ exists: false })
    const wrapper = mountPage()
    await settle(wrapper)
    expect(wrapper.text()).toContain('平台未连接')
    expect(wrapper.text()).not.toContain('尚未购买平台模型套餐')
  })

  it('读取失败时不判断为未购买，未开通时显示订阅入口', async () => {
    api.listMarketModules.mockResolvedValue({ list: [], platform_enabled: true })
    api.llmWallet.mockRejectedValue(new Error('offline'))
    const unavailable = mountPage()
    await settle(unavailable)
    expect(unavailable.get('.el-alert').text()).toContain(i18n.global.t('加载失败'))
    expect(unavailable.text()).not.toContain('尚未购买平台模型套餐')
    api.myModules.mockResolvedValue({ list: [] })
    const unsubscribed = mountPage()
    await settle(unsubscribed)
    expect(unsubscribed.get('.llm-locked').text()).toContain('订阅 llm-cloud')
    expect(unsubscribed.find('.el-alert').exists()).toBe(false)
  })
})

describe('我的模块 · 页面数与市场详情一致', () => {
  const modules = [
    { module_key: 'im-wecom', owned: true, menu_keys: ['old'] },
    { module_key: 'customer', owned: true, menu_keys: ['a', 'b'] }
  ]

  it('按标识关联市场计数，明确的零页优先于历史菜单', async () => {
    api.myModules.mockResolvedValue({ list: modules })
    api.listMarketModules.mockResolvedValue({ list: [
      { module_key: 'customer', menu_count: 3 },
      { module_key: 'im-wecom', menu_count: 0 }
    ] })
    const wrapper = mountPage()
    await settle(wrapper)
    expect(wrapper.findAll('tbody tr td:nth-child(5)').map(cell => cell.text())).toEqual(['0', '3'])
    expect(api.listMarketModules).toHaveBeenCalledOnce()
  })

  it('市场不可用时保留本地菜单数', async () => {
    api.myModules.mockResolvedValue({ list: modules })
    api.listMarketModules.mockRejectedValue(new Error('offline'))
    const wrapper = mountPage()
    await settle(wrapper)
    expect(wrapper.findAll('tbody tr td:nth-child(5)').map(cell => cell.text())).toEqual(['1', '2'])
  })
})
