import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus, { ElMessage } from 'element-plus'
import RagOverview from '@/views/system/RagOverview.vue'
import i18n from '@/i18n'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({ getRagProducts: vi.fn(), getAccountConfig: vi.fn(), listKBs: vi.fn() }))
vi.mock('@/api/ragProductConfig', () => ({ ragProductConfigAPI: api }))
vi.mock('@/api/knowledgeBase', () => ({ knowledgeBaseAPI: api }))

let wrapper
let previousLocale
let previousStoredLocale

beforeEach(() => {
  previousLocale = i18n.global.locale.value
  previousStoredLocale = localStorage.getItem('app_locale')
  i18n.global.locale.value = 'zh'
  localStorage.setItem('app_locale', 'zh')
  api.getAccountConfig.mockResolvedValue({ list: [] })
  api.listKBs.mockResolvedValue({ list: [] })
})

afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
  i18n.global.locale.value = previousLocale
  if (previousStoredLocale === null) localStorage.removeItem('app_locale')
  else localStorage.setItem('app_locale', previousStoredLocale)
  vi.restoreAllMocks()
  vi.clearAllMocks()
})

async function mountOverview() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/', component: { render: () => null } }]
  })
  await router.push('/')
  wrapper = mount(RagOverview, { global: { plugins: [createPinia(), router, ElementPlus, i18n] } })
  await settle(wrapper)
}

async function activityTime(product) {
  api.getRagProducts.mockResolvedValue({ items: [{ name: '时间验收产品', is_active: true, ...product }] })
  await mountOverview()
  const row = wrapper.get('.recent-activity .el-table__body tbody tr')
  expect(row.text()).toContain('时间验收产品')
  return row.get('td:first-child .cell').text()
}

const localizedTime = value => new Intl.DateTimeFormat('zh-CN', {
  dateStyle: 'medium', timeStyle: 'short'
}).format(new Date(value))

describe('RAG 概览产品统计', () => {
  it('使用服务端启用产品总数，仅展示有依据的产品信息', async () => {
    api.getRagProducts.mockResolvedValue({ list: [{ name: '售后问答', is_active: true }], total: 37 })
    await mountOverview()

    expect(wrapper.get('.stat-number').text()).toBe('37')
    expect(wrapper.get('.stat-label').text()).toContain('已启用')
    expect(wrapper.get('.recent-activity').text()).toContain('售后问答')
    expect(wrapper.text()).not.toMatch(/已启用账号|最近活动|system|成功|失败/)
    expect(wrapper.findAll('.action-card')).toHaveLength(3)
    expect(api.getAccountConfig).not.toHaveBeenCalled()
    expect(api.listKBs).not.toHaveBeenCalled()
  })

  it('加载失败不显示零个产品，重试成功后才显示真实零值', async () => {
    api.getRagProducts.mockRejectedValueOnce(new Error('offline')).mockResolvedValue({ list: [], total: 0 })
    await mountOverview()
    expect(wrapper.text()).toContain('加载失败')
    expect(wrapper.find('.stat-number').exists()).toBe(false)
    await wrapper.get('.el-alert button').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.stat-number').text()).toBe('0')
  })
})

describe('RAG 概览产品时间', () => {
  it.each([
    ['RFC3339 零时间', '0001-01-01T00:00:00Z'],
    ['数据库零时间', '0001-01-01 08:05:43'],
    ['非法时间', 'not-a-date'],
    ['空时间', null]
  ])('%s 回退到有效创建时间', async (_label, updatedAt) => {
    const createdAt = '2026-12-04T10:20:30+08:00'
    expect(await activityTime({ updated_at: updatedAt, created_at: createdAt })).toBe(localizedTime(createdAt))
  })

  it.each([
    ['零时间', { updated_at: '0001-01-01T00:00:00Z', created_at: '0001-01-01 08:05:43' }],
    ['非法时间', { updated_at: 'invalid-update', created_at: 'invalid-creation' }],
    ['缺失时间', {}]
  ])('没有有效日期的%s显示占位符', async (_label, product) => {
    expect(await activityTime(product)).toBe('-')
  })

  it('有效更新时间优先并按当前时区显示', async () => {
    const updatedAt = '2026-12-06T10:20:30-05:00'
    expect(await activityTime({ updated_at: updatedAt, created_at: '2026-12-01T00:00:00Z' })).toBe(localizedTime(updatedAt))
  })
})
