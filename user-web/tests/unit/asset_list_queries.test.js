import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { settle } from './settle-helper'
import BundleList from '@/views/assetBundle/List.vue'
import Market from '@/views/assetMarket/Market.vue'
import MyAssets from '@/views/assetMarket/MyAssets.vue'
import SyncLog from '@/views/assetMarket/SyncLog.vue'

const bundleApi = vi.hoisted(() => ({ listBundles: vi.fn(), listEnabledBundles: vi.fn() }))
const marketApi = vi.hoisted(() => ({ listAssets: vi.fn(), getAssetCredits: vi.fn(), listLocalAssets: vi.fn(), syncLog: vi.fn() }))
vi.mock('@/api/assetBundle', () => bundleApi)
vi.mock('@/api/assetMarket', () => marketApi)
vi.mock('@/stores/permission', () => ({ usePermissionStore: () => ({ hasGrantedMenuPath: () => true }) }))

let wrapper
const openList = async component => {
  wrapper = mount(component, { global: { plugins: [ElementPlus] } })
  await settle(wrapper)
}
const pageOf = (name, total = 43) => ({
  list: [{ id: 1, asset_id: 'asset', title: name, name, asset_type: 'sales_script', rating_avg: 0, source: 'manual' }],
  total
})

beforeEach(() => {
  vi.resetAllMocks()
  bundleApi.listEnabledBundles.mockResolvedValue({ list: [] })
  marketApi.getAssetCredits.mockResolvedValue({ balance: 0 })
})
afterEach(() => wrapper?.unmount())

describe('资产列表查询一致性', () => {
  it('资产包在第二页筛选后只查询一次首页，下一页保留关键词', async () => {
    const requests = []
    bundleApi.listBundles.mockImplementation(async filter => {
      requests.push({ ...filter })
      return pageOf(`组合-${filter.keyword}-${filter.page}`)
    })
    await openList(BundleList)
    await wrapper.get('.btn-next').trigger('click')
    await settle(wrapper)
    await wrapper.get('input[placeholder="搜索标题 / Asset ID"]').setValue('样例')
    await wrapper.get('.filter-bar .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('组合-样例-1')
    await wrapper.get('.btn-next').trigger('click')
    await settle(wrapper)
    expect(requests.map(({ keyword, page }) => [keyword, page])).toEqual([['', 1], ['', 2], ['样例', 1], ['样例', 2]])
  })

  it('我的资产从后续页搜索返回首页，慢响应不会覆盖已清空的结果', async () => {
    const pending = Promise.withResolvers()
    const requests = []
    marketApi.listLocalAssets.mockImplementation(async filter => {
      requests.push({ ...filter })
      return filter.keyword ? pending.promise : pageOf(`资产-${filter.page}`)
    })
    await openList(MyAssets)
    await wrapper.get('.btn-next').trigger('click')
    await settle(wrapper)
    const keyword = wrapper.get('input[placeholder="搜索名称"]')
    await keyword.setValue('旧查询')
    await keyword.trigger('keyup.enter')
    await settle(wrapper)
    await keyword.setValue('')
    await wrapper.get('.el-form .el-button--primary').trigger('click')
    await settle(wrapper)
    pending.resolve(pageOf('旧资产'))
    await settle(wrapper)
    expect(requests.map(({ keyword, page }) => [keyword, page])).toEqual([['', 1], ['', 2], ['旧查询', 1], ['', 1]])
    expect(wrapper.text()).toContain('资产-1')
    expect(wrapper.text()).not.toContain('旧资产')
  })

  it('市场新查询无结果时不再被较慢的旧列表覆盖', async () => {
    const pending = Promise.withResolvers()
    marketApi.listAssets.mockReturnValueOnce(pending.promise).mockResolvedValue({ list: null, total: 0 })
    await openList(Market)
    await wrapper.get('.filter-bar .el-button--primary').trigger('click')
    await settle(wrapper)
    pending.resolve(pageOf('过时卡片'))
    await settle(wrapper)
    expect(wrapper.text()).toContain('暂无资产')
    expect(wrapper.text()).not.toContain('过时卡片')
  })

  it('同步日志按回车查询，清空恢复全部，旧查询后到不得覆盖', async () => {
    const pending = Promise.withResolvers()
    marketApi.syncLog.mockImplementation(({ asset_id }) => asset_id ? pending.promise : Promise.resolve([{ asset_id: '全量记录' }]))
    await openList(SyncLog)
    const asset = wrapper.get('input[placeholder="可选"]')
    await asset.setValue(' old ')
    await asset.trigger('keyup.enter')
    await settle(wrapper)
    await wrapper.getComponent({ name: 'ElInput' }).trigger('mouseenter')
    await wrapper.get('.el-input__clear').trigger('click')
    await settle(wrapper)
    pending.resolve([{ asset_id: '过时日志' }])
    await settle(wrapper)
    expect(marketApi.syncLog.mock.calls.map(([params]) => params.asset_id)).toEqual(['', 'old', ''])
    expect(wrapper.text()).toContain('全量记录')
    expect(wrapper.text()).not.toContain('过时日志')
  })
})
