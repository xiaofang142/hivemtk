import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import ShortLinkList from '@/views/shortLink/List.vue'
import i18n from '@/i18n'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({ getList: vi.fn() }))
vi.mock('@/api/shortLink', () => ({ shortLinkApi: api }))

let wrapper
let previousLocale

beforeEach(() => {
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  vi.spyOn(console, 'error').mockImplementation(() => {})
})

afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = previousLocale
  vi.restoreAllMocks()
  vi.resetAllMocks()
})

async function mountShortLinks() {
  wrapper = mount(ShortLinkList, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
}

describe('短链列表请求错误恢复', () => {
  it.each([401, 403, 500, 'network'])('请求失败 %s 显示错误与重试入口', async status => {
    api.getList.mockRejectedValue(Object.assign(new Error('short links unavailable'), { status }))
    await mountShortLinks()
    const alert = wrapper.get('[role="alert"]')
    expect(alert.text()).toContain('获取短链列表失败')
    expect(alert.get('button').text()).toBe('重试')
    expect(wrapper.find('.el-table').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('暂无数据')
  })

  it('搜索失败后重试保留筛选并显示恢复的记录', async () => {
    api.getList.mockResolvedValueOnce({ list: [], total: 0 })
    await mountShortLinks()
    await wrapper.get('input[placeholder="请输入短码"]').setValue('audit42')
    await wrapper.get('input[placeholder="请输入原始URL"]').setValue('https://example.invalid/retry')
    api.getList.mockRejectedValueOnce(new Error('search unavailable'))
    await wrapper.get('.search-form .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[role="alert"]').text()).toContain('获取短链列表失败')

    api.getList.mockResolvedValueOnce({
      list: [{ id: 42, short_code: 'audit42', original_url: 'https://example.invalid/retry', title: '恢复记录', status: 1, status_str: '正常', click_count: 0 }],
      total: 1
    })
    await wrapper.get('.page-state button').trigger('click')
    await settle(wrapper)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(wrapper.get('.el-table__body').text()).toContain('audit42')
    expect(wrapper.get('.el-table__body').text()).toContain('恢复记录')
    expect(api.getList).toHaveBeenLastCalledWith({
      page: 1, page_size: 10, short_code: 'audit42', original_url: 'https://example.invalid/retry', status: undefined
    })
  })

  it('请求失败后可重试恢复为真实空列表', async () => {
    api.getList.mockRejectedValueOnce(new Error('list unavailable')).mockResolvedValueOnce({ list: null, total: 0 })
    await mountShortLinks()
    await wrapper.get('.page-state button').trigger('click')
    await settle(wrapper)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(wrapper.get('.el-table').text()).toContain('暂无数据')
  })

  it.each([{ name: 'null', list: null }, { name: '[]', list: [] }])('成功响应 list=$name 保留空列表状态', async ({ list }) => {
    api.getList.mockResolvedValue({ list, total: 0 })
    await mountShortLinks()
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(wrapper.get('.el-table').text()).toContain('暂无数据')
  })

  it('空响应仍显示既有错误状态', async () => {
    api.getList.mockResolvedValue(null)
    await mountShortLinks()
    expect(wrapper.get('[role="alert"]').text()).toContain('获取短链列表失败')
    expect(wrapper.find('.el-table').exists()).toBe(false)
  })
})
