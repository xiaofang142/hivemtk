import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import { settle } from './settle-helper'

import i18n from '@/i18n'

const api = vi.hoisted(() => ({
  today: vi.fn(),
  pending: vi.fn(),
  overdue: vi.fn(),
  complete: vi.fn(),
  cancel: vi.fn()
}))

const ctx = vi.hoisted(() => ({ me: { id: 7, username: 'admin', email: '', role: 'admin' } }))

vi.mock('@/api/followup.js', () => ({ followupApi: api, default: api }))
vi.mock('@/stores/user', () => ({ useUserStore: () => ({ userInfo: ctx.me }) }))
vi.mock('vue-router', () => ({
  useRoute: () => ({ params: {}, query: {}, path: '/followups/today' }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() })
}))

import Today from '@/views/followups/Today.vue'

const EMPTY = { code: 0, data: { list: [] } }
const originalLocale = i18n.global.locale.value
let page

const mountPage = async () => {
  page = mount(Today, {
    props: {},
    global: { plugins: [createPinia(), ElementPlus] }
  })
  await settle(page)
  return page
}

afterEach(() => {
  page?.unmount()
  i18n.global.locale.value = originalLocale
})

beforeEach(() => {
  i18n.global.locale.value = 'zh'
  vi.clearAllMocks()
  ctx.me = { id: 7, username: 'admin', email: '', role: 'admin' }
  api.today.mockResolvedValue(EMPTY)
  api.pending.mockResolvedValue(EMPTY)
  api.overdue.mockResolvedValue(EMPTY)
})

describe('今日跟进按当前登录人取数', () => {
  it('三条读口都带上 owner_id，且不报"未识别当前登录用户"', async () => {
    const w = await mountPage()
    expect(api.today.mock.calls[0][0]).toBe('7')
    expect(api.pending.mock.calls[0][0]).toBe('7')
    expect(api.overdue.mock.calls[0][0]).toBe('7')
    expect(w.text()).not.toContain('未识别当前登录用户')
  })

  it('身份从 user store 取，而不是页面上原先那两个无人写入的 localStorage 键', async () => {
    localStorage.setItem('user', JSON.stringify({ id: 999 }))
    localStorage.setItem('userInfo', JSON.stringify({ id: 888 }))
    try {
      const w = await mountPage()
      expect(api.today.mock.calls[0][0]).toBe('7')
      expect(w.text()).not.toContain('未识别当前登录用户')
    } finally {
      localStorage.removeItem('user')
      localStorage.removeItem('userInfo')
    }
  })

  it.each([['zh', '未识别当前登录用户'], ['en', 'Cannot load follow-ups without a signed-in user.']])('store 里没有 id 时给出 %s 提示且一条读请求都不发', async (locale, message) => {
    i18n.global.locale.value = locale
    ctx.me = { id: '', username: '', email: '', role: '' }
    const w = await mountPage()
    expect(w.text()).toContain(message)
    expect(api.today).not.toHaveBeenCalled()
    expect(api.pending).not.toHaveBeenCalled()
    expect(api.overdue).not.toHaveBeenCalled()
  })
})
