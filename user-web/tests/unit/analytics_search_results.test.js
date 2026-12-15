import { createRequire } from 'node:module'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus from 'element-plus'
import { settle, settleBody } from './settle-helper'
import i18n from '@/i18n'
import ClueList from '@/views/clue/List.vue'
import CrossAccountSearch from '@/views/crossAccountSearch/List.vue'
import Community from '@/views/community/List.vue'

const { ElForm, ElFormItem } = createRequire(import.meta.url)('element-plus')
const requests = vi.hoisted(() => ({
  list: vi.fn(), statistics: vi.fn(), searchCustomers: vi.fn(),
  getGroups: vi.fn(), getMembers: vi.fn(), getMessages: vi.fn(), getStats: vi.fn(), createGroup: vi.fn()
}))
vi.mock('@/api/clue', () => ({ clueApi: requests }))
vi.mock('@/api/crossAccountSearch', () => ({ crossAccountSearchApi: requests }))
vi.mock('@/api/community', () => ({ communityApi: requests }))
vi.mock('@/api/crm', () => ({ crmApi: { businessDictionary: async () => ({ list: [] }) } }))
vi.mock('@/stores/channelCatalog', () => ({
  useChannelCatalogStore: () => ({ ensure: vi.fn(), channelLabel: value => value, accountLabel: value => value, accountOptions: () => [] })
}))

let wrapper
let previousLocale
beforeEach(() => {
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
})

async function openPage(component) {
  const stubs = component === Community ? { ElForm, ElFormItem } : {}
  const router = createRouter({ history: createMemoryHistory(), routes: [{ name: 'CrossAccountSearchList', path: '/', component }] })
  await router.push('/')
  wrapper = mount(component, { attachTo: document.body, global: { plugins: [router, ElementPlus, i18n], stubs } })
  await settle(wrapper)
}

function result(name) {
  return { list: [{ id: name, name, type: 3 }], total: 1 }
}

afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = previousLocale
  document.body.replaceChildren()
  vi.resetAllMocks()
})

describe('筛选结果归属', () => {
  it('线索查询未完成时重置仍然取新数据，旧结果不能覆盖重置页', async () => {
    let resolveSearch
    requests.statistics.mockResolvedValue([])
    requests.list.mockImplementation((page, limit, filters) => filters.keyword
      ? new Promise(resolve => { resolveSearch = resolve }) : Promise.resolve(result('全部线索')))
    await openPage(ClueList)
    await wrapper.get('.filter-form input').setValue('旧关键词')
    await wrapper.get('.filter-form .el-button--primary').trigger('click')
    await wrapper.get('.filter-form button:not(.el-button--primary)').trigger('click')
    resolveSearch(result('过时线索'))
    await settle(wrapper)
    expect(wrapper.get('.table-card').text()).toContain('全部线索')
    expect(wrapper.text()).not.toContain('过时线索')
  })

  it('跨账号检索重置后迟到结果和旧授权范围不再回写', async () => {
    let resolveSearch
    requests.searchCustomers.mockImplementation(({ keyword }) => keyword
      ? new Promise(resolve => { resolveSearch = resolve }) : Promise.resolve({ ...result('全部客户'), scope: { authorized_account_count: 2 } }))
    await openPage(CrossAccountSearch)
    expect(wrapper.text()).toContain('已授权 2 个业务账号')
    await wrapper.get('.crm-search-filters .el-input input').setValue('旧名称')
    expect(wrapper.text()).not.toMatch(/全部客户|已授权 2 个业务账号/)
    wrapper.findAllComponents({ name: 'ElSelect' })[2].vm.$emit('update:modelValue', ' 物流 ')
    await wrapper.get('.crm-search-filters .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(requests.searchCustomers).toHaveBeenLastCalledWith({ keyword: '旧名称', industry: '物流', page: 1, page_size: 20 })
    await wrapper.get('.crm-search-filters .el-button--primary + .el-button').trigger('click')
    await settle(wrapper)
    resolveSearch({ ...result('过时客户'), scope: { all_accounts: true } })
    await settle(wrapper)
    expect(wrapper.text()).toContain('全部客户')
    expect(wrapper.text()).toContain('已授权 2 个业务账号')
    expect(wrapper.text()).not.toMatch(/过时客户|全部授权账号/)
  })

  it('跨账号检索失败后不显示上次的授权声明或客户', async () => {
    requests.searchCustomers.mockResolvedValueOnce({ ...result('查询前客户'), scope: { all_accounts: true } }).mockRejectedValueOnce(new Error('检索出错'))
    await openPage(CrossAccountSearch)
    await wrapper.get('.el-form .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('加载失败')
    expect(wrapper.text()).not.toContain('查询前客户')
    expect(wrapper.text()).not.toContain('全部授权账号')
  })

  it('社群先编辑后新增，名称描述均不继承编辑记录', async () => {
    requests.getGroups.mockResolvedValue({ list: [{ id: 'a', name: '原分组', description: '原说明' }], total: 1 })
    await openPage(Community)
    await wrapper.get('.el-table__body .el-button--primary').trigger('click')
    await settleBody()
    expect(wrapper.get('.el-dialog input').element.value).toBe('原分组')
    await wrapper.get('.el-dialog__footer button').trigger('click')
    await settleBody()
    await wrapper.get('.action-buttons .el-button--primary').trigger('click')
    await settleBody()
    expect(wrapper.get('.el-dialog input').element.value).toBe('')
    expect(wrapper.get('.el-dialog textarea').element.value).toBe('')
  })

  it('社群空白名称给出独立必填错误，取消后重开不残留错误和描述', async () => {
    requests.getGroups.mockResolvedValue({ list: [], total: 0 })
    await openPage(Community)
    await wrapper.get('.action-buttons .el-button--primary').trigger('click')
    await settleBody()
    await wrapper.get('.el-dialog input').setValue('   ')
    await wrapper.get('.el-dialog textarea').setValue('草稿说明')
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await vi.waitFor(() => expect(wrapper.get('.el-form-item__error').text()).toBe(i18n.global.t('请输入分组名称')))
    expect(requests.createGroup).not.toHaveBeenCalled()
    await wrapper.get('.el-dialog__footer button').trigger('click')
    await settleBody()
    expect(wrapper.get('.el-dialog').isVisible()).toBe(false)
    await wrapper.get('.action-buttons .el-button--primary').trigger('click')
    await settleBody()
    expect(wrapper.get('.el-dialog textarea').element.value).toBe('')
    await vi.waitFor(() => expect(wrapper.find('.el-form-item__error').exists()).toBe(false))
  })

  it('社群成员按服务端名称和加入日期展示，消息使用发送者、类型和时间', async () => {
    requests.getGroups.mockResolvedValue(result('甲组'))
    requests.getMembers.mockResolvedValue({ list: [{ id: 'm', name: '甲成员', join_date: '2026-10-01T00:00:00Z' }], total: 1 })
    requests.getMessages.mockResolvedValue({ list: [{ id: 'msg', user_name: '甲发言人', message_type: 'notice', timestamp: '2025-03-01T00:00:00Z' }], total: 1 })
    await openPage(Community)
    await wrapper.get('.el-table__body .el-button--info').trigger('click')
    await settleBody()
    expect(wrapper.get('.el-dialog').text()).toContain('甲成员')
    expect(wrapper.get('.el-dialog').text()).toContain('2026')
    await wrapper.get('.el-dialog__headerbtn').trigger('click')
    await settleBody()
    await wrapper.get('.el-table__body .el-button--success').trigger('click')
    await settleBody()
    expect(wrapper.text()).toContain('甲发言人')
    expect(wrapper.text()).toContain('notice')
    expect(wrapper.text()).toContain('2025')
  })

  it('社群筛选请求失败后移除旧列表和旧总数', async () => {
    requests.getGroups.mockResolvedValueOnce(result('原分组')).mockRejectedValueOnce(new Error('失败'))
    await openPage(Community)
    await wrapper.get('.search-form input').setValue('临时筛选')
    await wrapper.get('.search-form .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('原分组')
    expect(wrapper.get('.el-pagination__total').text()).toContain('0')
  })
})
