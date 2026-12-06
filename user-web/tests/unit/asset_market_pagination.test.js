import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import Market from '@/views/assetMarket/Market.vue'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({ listAssets: vi.fn(), getAssetCredits: vi.fn(), purchaseAsset: vi.fn() }))
vi.mock('@/api/assetMarket', () => api)

let wrapper
let requestedPages

beforeEach(() => {
  vi.clearAllMocks()
  requestedPages = []
  api.getAssetCredits.mockResolvedValue({ balance: 0 })
  api.listAssets.mockImplementation(async (filter) => {
    requestedPages.push({ ...filter })
    const total = filter.asset_type ? 29 : 47
    const start = (filter.page - 1) * filter.size
    return {
      total,
      list: Array.from({ length: Math.max(0, Math.min(filter.size, total - start)) }, (_, offset) => ({
        asset_id: start + offset + 1,
        asset_type: 'agent_persona',
        name: `资产 ${start + offset + 1}`,
        purchased: true,
        rating_avg: 0
      }))
    }
  })
})

afterEach(() => { wrapper?.unmount() })

const mountMarket = async () => {
  wrapper = mount(Market, { global: { plugins: [ElementPlus] } })
  await settle(wrapper)
}

describe('资产市场筛选分页', () => {
  it('在后续页面筛选时仅请求一次首页并展示第一批资产', async () => {
    await mountMarket()
    await wrapper.get('.el-pager li[aria-label="page 3"]').trigger('click')
    await settle(wrapper)
    expect(wrapper.findAll('.asset-card')).toHaveLength(7)
    await wrapper.get('.el-form-item:first-child .el-select').trigger('click')
    await settle(wrapper)
    const personaOption = Array.from(document.querySelectorAll('.el-select-dropdown__item'))
      .find(option => option.textContent === '智能体角色')
    expect(personaOption).toBeTruthy()
    personaOption.click()
    await settle(wrapper)
    requestedPages.length = 0
    await wrapper.get('.filter-bar .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(requestedPages).toEqual([{ asset_type: 'agent_persona', industry: '', page: 1, size: 20 }])
    expect(wrapper.get('.el-pager li.is-active').text()).toBe('1')
    expect(wrapper.findAll('.asset-card')).toHaveLength(20)
    expect(wrapper.findAll('.asset-card')[0].text()).toContain('资产 1')
  })

  it('已在首页时查询仍刷新一次列表', async () => {
    await mountMarket()
    requestedPages.length = 0
    await wrapper.get('.filter-bar .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(requestedPages).toEqual([{ asset_type: '', industry: '', page: 1, size: 20 }])
  })

  it('翻页仅请求目标页一次并保留分页结果', async () => {
    await mountMarket()
    requestedPages.length = 0
    await wrapper.get('.el-pager li[aria-label="page 2"]').trigger('click')
    await settle(wrapper)
    expect(requestedPages).toEqual([{ asset_type: '', industry: '', page: 2, size: 20 }])
    expect(wrapper.get('.el-pager li.is-active').text()).toBe('2')
    expect(wrapper.findAll('.asset-card')[0].text()).toContain('资产 21')
  })
})
