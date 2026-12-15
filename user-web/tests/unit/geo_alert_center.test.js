import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElOption, ElSelect } from 'element-plus'
import { http } from '@/utils/request'
import AlertCenter from '@/views/geo/AlertCenter.vue'
import { settle } from './settle-helper'

vi.mock('@/utils/request', () => ({ http: { get: vi.fn() } }))

let wrapper

afterEach(() => {
  wrapper?.unmount()
  vi.resetAllMocks()
})

describe('GEO 告警', () => {
  it.each([
    ['类型', '告警类型', 'type', 'sov_drop'],
    ['级别', '级别', 'level', 'critical']
  ])('第二页更改%s后只查询一次第一页与未读数', async (_, placeholder, field, value) => {
    http.get.mockImplementation(async (url, params) => {
      if (url === '/api/geo/alerts/unread-count') return { count: 33 }
      return { list: [], total: params[field] ? 0 : 33 }
    })
    wrapper = mount(AlertCenter, { global: { plugins: [ElementPlus] } })
    await settle(wrapper)
    await wrapper.get('.el-pagination .btn-next').trigger('click')
    await settle(wrapper)
    expect(http.get).toHaveBeenCalledWith('/api/geo/alerts', expect.objectContaining({ page: 2 }))
    http.get.mockClear()
    const select = wrapper.findAllComponents(ElSelect).find(item => item.props('placeholder') === placeholder)
    const option = select.findAllComponents(ElOption).find(item => item.props('value') === value)
    await option.trigger('click')
    await settle(wrapper)
    expect(http.get).toHaveBeenCalledTimes(2)
    expect(http.get).toHaveBeenNthCalledWith(1, '/api/geo/alerts', expect.objectContaining({
      page: 1, limit: 20, [field]: value
    }))
    expect(http.get).toHaveBeenNthCalledWith(2, '/api/geo/alerts/unread-count', undefined, { _silent: true })
  })
})
