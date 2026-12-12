import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createI18n } from 'vue-i18n'
import { settle } from './settle-helper'

const { http } = vi.hoisted(() => ({ http: { get: vi.fn(), post: vi.fn() } }))
vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/i18n', () => ({ default: { global: { t: value => value } } }))

import SecurityAuditList from '@/views/securityAudit/List.vue'

let wrapper
const lastQuery = () => http.get.mock.calls.at(-1)[1]
const picker = () => wrapper.findComponent({ name: 'ElDatePicker' })

async function openAudits() {
  wrapper = mount(SecurityAuditList, {
    attachTo: document.body,
    global: {
      plugins: [ElementPlus, createI18n({ legacy: false, locale: 'zh', messages: { zh: {} }, missingWarn: false, fallbackWarn: false })]
    }
  })
  await settle(wrapper)
}

async function nextPage() {
  await wrapper.get('.btn-next').trigger('click')
  await settle(wrapper)
}

async function changeDates(value) {
  picker().vm.$emit('update:modelValue', value)
  picker().vm.$emit('change', value)
  await settle(wrapper)
}

beforeEach(() => {
  http.get.mockReset().mockResolvedValue({ list: [], total: 41 })
  http.post.mockReset()
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = null
  document.body.replaceChildren()
})

describe('安全审计日期查询', () => {
  it('日期变更回首页，真实 API 请求带日期，翻页继续保留条件', async () => {
    await openAudits()
    await nextPage()
    expect(lastQuery()).toEqual({ page: 2, page_size: 20 })
    await changeDates(['2026-12-01', '2026-12-12'])
    expect(http.get.mock.calls.at(-1)[0]).toBe('/api/security/audit/list')
    expect(lastQuery()).toEqual({ page: 1, page_size: 20, start_date: '2026-12-01', end_date: '2026-12-12' })
    await nextPage()
    expect(lastQuery()).toEqual({ page: 2, page_size: 20, start_date: '2026-12-01', end_date: '2026-12-12' })
    expect(http.post).not.toHaveBeenCalled()
  })

  it('查询按钮从后续页回首页并发送当前日期', async () => {
    await openAudits()
    await changeDates(['2026-12-01', '2026-12-12'])
    await nextPage()
    await wrapper.get('.filter-bar button').trigger('click')
    await settle(wrapper)
    expect(lastQuery()).toEqual({ page: 1, page_size: 20, start_date: '2026-12-01', end_date: '2026-12-12' })
  })

  it.each([{ emptyRange: null, label: 'null' }, { emptyRange: [], label: '[]' }])('清空日期为 $label 时回首页并移除日期参数', async ({ emptyRange }) => {
    await openAudits()
    await changeDates(['2026-12-01', '2026-12-12'])
    await nextPage()
    await changeDates(emptyRange)
    expect(lastQuery()).toEqual({ page: 1, page_size: 20 })
  })

  it('日期查询接受服务端零总数和空列表', async () => {
    await openAudits()
    http.get.mockResolvedValueOnce({ list: [], total: 0 })
    await changeDates(['2026-12-01', '2026-12-12'])
    expect(wrapper.findComponent({ name: 'ElPagination' }).props('total')).toBe(0)
    expect(wrapper.text()).toContain('暂无审计记录')
    expect(lastQuery().start_date).toBe('2026-12-01')
  })
})
