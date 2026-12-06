import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import MyAssets from '@/views/assetMarket/MyAssets.vue'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({
  listLocalAssets: vi.fn(), getLocalAsset: vi.fn(), createLocalAsset: vi.fn(),
  deleteLocalAsset: vi.fn(), toggleLocalAsset: vi.fn(), syncAsset: vi.fn(), reportUsage: vi.fn()
}))
vi.mock('@/api/assetMarket', () => api)

let wrapper
let requestedFilters

beforeEach(() => {
  vi.clearAllMocks()
  requestedFilters = []
  api.listLocalAssets.mockImplementation(async (filter) => {
    requestedFilters.push({ ...filter })
    const list = filter.keyword ? [] : [
      { id: 1, name: '已有资产一', asset_type: 'agent_persona', source: 'manual', is_active: true },
      { id: 2, name: '已有资产二', asset_type: 'sales_script', source: 'manual', is_active: true }
    ]
    return { list, total: list.length }
  })
})

afterEach(() => { wrapper?.unmount() })

it('清空资产名称关键词后重新读取并恢复已有资产', async () => {
  wrapper = mount(MyAssets, { global: { plugins: [ElementPlus] } })
  await settle(wrapper)
  expect(wrapper.findAll('.el-table__body tbody tr')).toHaveLength(2)
  const keyword = wrapper.get('input[placeholder="搜索名称"]')
  await keyword.setValue('不存在的资产')
  await wrapper.get('.el-form .el-button--primary').trigger('click')
  await settle(wrapper)
  expect(wrapper.findAll('.el-table__body tbody tr')).toHaveLength(0)
  requestedFilters.length = 0
  await wrapper.findComponent({ name: 'ElInput' }).trigger('mouseenter')
  await wrapper.get('.el-input__clear').trigger('click')
  await settle(wrapper)
  expect(keyword.element.value).toBe('')
  expect(requestedFilters).toEqual([{ asset_type: '', source: '', keyword: '', page: 1, size: 20 }])
  expect(wrapper.findAll('.el-table__body tbody tr')).toHaveLength(2)
  expect(wrapper.text()).toContain('已有资产二')
  expect(api.syncAsset).not.toHaveBeenCalled()
  expect(api.createLocalAsset).not.toHaveBeenCalled()
  expect(api.deleteLocalAsset).not.toHaveBeenCalled()
})
