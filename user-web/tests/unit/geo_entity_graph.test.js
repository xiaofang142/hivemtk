import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElOption, ElSelect } from 'element-plus'
import i18n from '@/i18n'
import { http } from '@/utils/request'
import EntityGraph from '@/views/geo/EntityGraph.vue'
import { settle } from './settle-helper'

vi.mock('@/utils/request', () => ({ http: { get: vi.fn() } }))

let wrapper

afterEach(() => {
  wrapper?.unmount()
  vi.clearAllMocks()
})

describe('实体图谱', () => {
  it('清空类型时保留关键词并且只查询一次第一页', async () => {
    http.get.mockResolvedValue({ list: [], total: 41 })
    wrapper = mount(EntityGraph, { global: { plugins: [ElementPlus, i18n] } })
    await settle(wrapper)
    const keyword = wrapper.get('input[placeholder="搜索"]')
    await keyword.setValue('杭州')
    await keyword.trigger('keyup.enter')
    await settle(wrapper)
    const typeSelector = wrapper.getComponent(ElSelect)
    const location = typeSelector.findAllComponents(ElOption).find(option => option.props('value') === 'Location')
    await location.trigger('click')
    await settle(wrapper)
    await wrapper.get('.el-pagination .btn-next').trigger('click')
    await settle(wrapper)
    expect(http.get).toHaveBeenLastCalledWith('/api/geo/entity/list', {
      type: 'Location', search: '杭州', page: 2, limit: 20
    })
    http.get.mockClear()
    await typeSelector.trigger('mouseenter')
    await typeSelector.get('.el-select__clear').trigger('click')
    await settle(wrapper)
    expect(http.get).toHaveBeenCalledTimes(1)
    expect(http.get).toHaveBeenCalledWith('/api/geo/entity/list', {
      type: '', search: '杭州', page: 1, limit: 20
    })
  })
})
