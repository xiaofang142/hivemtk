import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage, ElOption, ElPagination, ElSelect } from 'element-plus'
import i18n from '@/i18n'
import { http } from '@/utils/request'
import KeywordMining from '@/views/geo/KeywordMining.vue'
import { settle } from './settle-helper'

vi.mock('@/utils/request', () => ({ http: { get: vi.fn() } }))

const listPath = '/api/geo/keywords/list'
let wrapper
let searchInput

beforeEach(async () => {
  i18n.global.locale.value = 'zh'
  http.get.mockImplementation(async (path, params) => {
    if (path !== listPath) return {}
    if (params.search === '无匹配') return { list: [], total: 0 }
    return { list: [{ keyword: `${params.search}第${params.page}页` }], total: 41 }
  })
  wrapper = mount(KeywordMining, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
  searchInput = wrapper.get('.header-actions .el-input__inner')
  http.get.mockClear()
})

afterEach(() => {
  wrapper.unmount()
  vi.restoreAllMocks()
  http.get.mockReset()
})

const goToSecondPage = async (filters = {}) => {
  http.get.mockClear()
  await wrapper.get('.pager .btn-next').trigger('click')
  await settle(wrapper)
  expect(http.get.mock.calls).toEqual([[listPath, { page: 2, limit: 20, search: '', ...filters }]])
  expect(wrapper.get('.pager .is-active').text()).toBe('2')
  http.get.mockClear()
}

const expectFirstPageOnly = async (filters = {}) => {
  await settle(wrapper)
  expect(http.get.mock.calls).toEqual([[listPath, { page: 1, limit: 20, search: '', ...filters }]])
  expect(wrapper.get('.pager .is-active').text()).toBe('1')
}

describe('关键词蒸馏的关键词列表', () => {
  it('中英文搜索框均只提示后端匹配的关键词字段', async () => {
    expect(searchInput.attributes('placeholder')).toBe('关键词')
    i18n.global.locale.value = 'en'
    await settle(wrapper)
    expect(searchInput.attributes('placeholder')).toBe('Keyword')
  })

  it.each(['查询按钮', '回车'])('第二页用%s搜索无匹配内容只请求一次首页', async action => {
    await goToSecondPage()
    await searchInput.setValue('无匹配')
    if (action === '查询按钮') await wrapper.get('.header-actions button').trigger('click')
    else await searchInput.trigger('keyup.enter')
    await expectFirstPageOnly({ search: '无匹配' })
    expect(wrapper.find('.el-table__empty-block').exists()).toBe(true)
  })

  it('切换层级、点击清除搜索和清空层级各取一次首页，翻页保留筛选条件', async () => {
    await searchInput.setValue('客户')
    await searchInput.trigger('keyup.enter')
    await expectFirstPageOnly({ search: '客户' })
    await goToSecondPage({ search: '客户' })
    const layer = wrapper.get('.header-actions').getComponent(ElSelect)
    const seed = layer.findAllComponents(ElOption).find(option => option.props('value') === 'seed')
    await seed.trigger('click')
    await expectFirstPageOnly({ search: '客户', layer: 'seed' })
    await goToSecondPage({ search: '客户', layer: 'seed' })
    await wrapper.get('.header-actions .el-input').trigger('mouseenter')
    await wrapper.get('.header-actions .el-input__clear').trigger('click')
    await expectFirstPageOnly({ layer: 'seed' })
    await goToSecondPage({ layer: 'seed' })
    await layer.trigger('mouseenter')
    await layer.get('.el-select__clear').trigger('click')
    await expectFirstPageOnly()
  })

  it.each([10, 50])('第二页改为每页 %i 条时仅按新大小取一次首页', async limit => {
    await goToSecondPage()
    const sizes = wrapper.getComponent(ElPagination).findAllComponents(ElOption)
    await sizes.find(option => option.props('value') === limit).trigger('click')
    await expectFirstPageOnly({ limit })
  })

  it('跳转到当前页不重复查询，返回上一页只查询一次', async () => {
    await goToSecondPage()
    await wrapper.get('.pager .el-pagination__jump input').trigger('change')
    await settle(wrapper)
    expect(http.get).not.toHaveBeenCalled()
    await wrapper.get('.pager .btn-prev').trigger('click')
    await expectFirstPageOnly()
  })

  it('翻页失败后保留错误提示，清空列表时不再自动发起请求', async () => {
    const reportError = vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
    http.get.mockRejectedValueOnce(new Error('翻页失败'))
    await wrapper.get('.pager .btn-next').trigger('click')
    await settle(wrapper)
    expect(reportError).toHaveBeenCalledWith('翻页失败')
    expect(http.get.mock.calls).toEqual([[listPath, { page: 2, limit: 20, search: '' }]])
    expect(wrapper.find('.el-table__empty-block').exists()).toBe(true)
    expect(wrapper.get('.pager .is-active').text()).toBe('1')
  })

  it('迟到的旧查询结果不能替换新列表或总数', async () => {
    const previous = Promise.withResolvers()
    http.get.mockReturnValueOnce(previous.promise)
    await searchInput.setValue('旧词')
    await searchInput.trigger('keyup.enter')
    await searchInput.setValue('新词')
    await searchInput.trigger('keyup.enter')
    await settle(wrapper)
    previous.resolve({ list: [{ keyword: '旧词' }], total: 1 })
    await settle(wrapper)
    expect(wrapper.get('.el-table').text()).toContain('新词第1页')
    expect(wrapper.get('.pager .el-pagination__total').text()).toContain('41')
    expect(http.get).toHaveBeenCalledTimes(2)
  })

  it('旧翻页失败时不弹错、不清空列表、不提前结束新查询的加载状态', async () => {
    const reportError = vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
    const previous = Promise.withResolvers()
    const current = Promise.withResolvers()
    http.get.mockReturnValueOnce(previous.promise).mockReturnValueOnce(current.promise)
    await wrapper.get('.pager .btn-next').trigger('click')
    await searchInput.setValue('新词')
    await searchInput.trigger('keyup.enter')
    previous.reject(new Error('旧翻页失败'))
    await settle(wrapper)
    expect(reportError).not.toHaveBeenCalled()
    expect(wrapper.get('.el-table').text()).toContain('第1页')
    expect(wrapper.findAll('.el-table .el-loading-mask').some(mask => mask.isVisible())).toBe(true)
    current.resolve({ list: [{ keyword: '新词' }], total: 1 })
    await settle(wrapper)
    expect(wrapper.get('.el-table').text()).toContain('新词')
    expect(http.get).toHaveBeenCalledTimes(2)
  })
})
