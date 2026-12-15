import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus from 'element-plus'
import { settle } from './settle-helper'
import Search from '@/views/crossAccountSearch/List.vue'
import Profile from '@/views/crm/Profile360.vue'
import { crmApi } from '@/api/crm'
import { getCustomerEvents } from '@/api/customer360'
import { crossAccountSearchApi } from '@/api/crossAccountSearch'

vi.mock('@/api/crm', () => ({ crmApi: { view360: vi.fn(), crossIndustry: vi.fn(), businessDictionary: vi.fn(async () => ({ list: [] })) } }))
vi.mock('@/api/crossAccountSearch', () => ({ crossAccountSearchApi: { searchCustomers: vi.fn() } }))
vi.mock('@/api/customer360', () => ({ getCustomerEvents: vi.fn(), getCustomerMessages: vi.fn() }))
vi.mock('@/stores/channelCatalog', () => ({ useChannelCatalogStore: () => ({
  ensure: vi.fn(), accountLabel: id => id && `账号${id}`, channelLabel: id => id && `渠道${id}`,
  accountOptions: () => [{ value: 11, label: '账号11' }],
}) }))
vi.mock('@/components/EntityLabel.vue', () => ({ default: { template: '<span />' } }))

let wrapper
let router
const scope = { restricted: true, authorized_account_count: 2 }
beforeEach(() => {
  vi.clearAllMocks()
  router = createRouter({ history: createMemoryHistory(), routes: [
    { name: 'CrossAccountSearchList', path: '/search', component: Search },
    { name: 'CrmProfile360', path: '/profile/:id?', component: Profile },
    { name: 'Customer360List', path: '/timeline', component: { template: '<div />' } },
  ] })
})
afterEach(() => wrapper?.unmount())

async function open(path) {
  await router.push(path)
  const i18n = createI18n({ legacy: false, locale: 'zh', missingWarn: false, fallbackWarn: false })
  wrapper = mount({ template: '<router-view />' }, { global: {
    plugins: [router, i18n, ElementPlus],
    stubs: { CRMSourceHistory: { props: ['customerId'], template: '<div>历史记录{{ customerId }}</div>' } },
  } })
  await settle(wrapper)
}

it('保留客户检索的授权说明、脱敏联系方式、渠道和公司', async () => {
  crossAccountSearchApi.searchCustomers.mockResolvedValue({ scope, total: 1, list: [{ id: 'a1', name: '林某', phone: '131****0123', email: 'a***@mail', source_channel: 'wx', source_account_id: '11', company_id: 137 }] })
  await open('/search')
  expect(wrapper.text()).toContain('131****0123')
  expect(wrapper.text()).toContain('渠道wx')
  expect(wrapper.text()).toContain('137')
  expect(wrapper.text()).toContain('已授权 2')
})

it('按账号和业务查第51条，单类失败仍能看服务商详情、来源及返回原筛选', async () => {
  crmApi.crossIndustry.mockResolvedValue({ scope, total: 51,
    per_type: [{ entity_type: 'company', available: false }, { entity_type: 'service_provider', total: 51, available: true }],
    items: [{ entity_type: 'service_provider', id: '25', customer_id: 'a1', name: '远航', remark: '海外仓服务', source_account_id: '11' }],
    cross_tab: [{ industry: '物流', source_account_id: '11', count: 51 }],
  })
  crmApi.view360.mockResolvedValue({ customer_id: 'a1', profile: { basic_info: { user_name: '林某' } }, sub_states: {} })
  await open('/search?source_account_id=11&industry=物流&business_type=仓储&requirement_category=发货&keyword=海外仓&entity_types=company,service_provider&page=2&page_size=50')
  expect(crmApi.crossIndustry).toHaveBeenCalledWith(expect.objectContaining({ source_account_id: '11', industry: '物流', business_type: '仓储', requirement_category: '发货', keyword: '海外仓', entity_types: 'company,service_provider', page: 2, page_size: 50 }))
  expect(wrapper.text()).toContain('公司加载失败')
  await wrapper.get('.crm-search-detail').trigger('click')
  await settle(wrapper)
  expect(wrapper.get('.el-dialog__body').text()).toContain('海外仓服务')
  await wrapper.get('.crm-search-source').trigger('click')
  await settle(wrapper)
  expect(wrapper.text()).toContain('历史记录a1')
  await wrapper.get('.crm-search-return').trigger('click')
  await settle(wrapper)
  expect(router.currentRoute.value.query).toMatchObject({ source_account_id: '11', page: '2', business_type: '仓储', keyword: '海外仓' })
})

it('360 显示可见总数、独立翻页、末位详情及各子列表状态', async () => {
  crmApi.view360.mockImplementation(async (id, params) => ({ customer_id: id, profile: { basic_info: { user_name: '林某', tags: ['重点'] } },
    contacts: [{ id: 1, name: params?.page === 2 ? '末位联系人' : '首位联系人', remark: '仓储专员' }],
    suppliers: [{ name: '越权供应商' }],
    sub_states: {
      contacts: { available: true, total: 51, page: params?.page || 1, page_size: 50 },
      suppliers: { available: false, status: 'out_of_scope', total: 333 },
      service_providers: { available: false, status: 'failed', total: 444 },
      companies: { available: true, total: 0 },
    },
  }))
  await open('/profile/a1?source_account_id=11')
  expect(wrapper.text()).toContain('51')
  expect(wrapper.text()).toContain('重点')
  expect(wrapper.text()).not.toMatch(/越权供应商|333|444/)
  expect(wrapper.text()).toContain('无访问权限')
  expect(wrapper.text()).toContain('加载失败')
  expect(wrapper.text()).toContain('无记录')
  await wrapper.get('.crm-contacts .btn-next').trigger('click')
  await settle(wrapper)
  expect(crmApi.view360).toHaveBeenLastCalledWith('a1', { section: 'contacts', page: 2, page_size: 50, source_account_id: '11' })
  expect(wrapper.text()).toContain('末位联系人')
  await wrapper.get('.crm-contacts .crm-resource-detail').trigger('click')
  await settle(wrapper)
  expect(wrapper.text()).toContain('仓储专员')
})

it('切换客户后清除旧内容，区分撤权和临时故障', async () => {
  crmApi.view360.mockResolvedValueOnce({ customer_id: 'a1', profile: { basic_info: { user_name: '旧客户' } }, sub_states: {} })
    .mockRejectedValueOnce({ status: 403 }).mockRejectedValueOnce({ status: 503 })
  await open('/profile/a1')
  expect(wrapper.text()).toContain('旧客户')
  await router.push('/profile/a2')
  await settle(wrapper)
  expect(wrapper.text()).not.toContain('旧客户')
  expect(wrapper.text()).toContain('无访问权限')
  await router.push('/profile/a3')
  await settle(wrapper)
  expect(wrapper.text()).toContain('加载失败')
  expect(wrapper.text()).not.toContain('无访问权限')
})

it('内嵌检索更换账号后独立回查，返回客户和检索时分别恢复账号', async () => {
  crmApi.view360.mockImplementation(async id => ({ customer_id: id, profile: { basic_info: { user_name: `客户${id}` } }, sub_states: {} }))
  crmApi.crossIndustry.mockResolvedValue({ scope, total: 1, per_type: [{ entity_type: 'company', available: true, total: 1 }],
    items: [{ entity_type: 'company', id: '51', name: '仓储公司', customer_id: 'b1', source_account_id: '12', domain: 'warehouse.example' }],
  })
  await open('/profile/a1?source_account_id=11&entity_types=company&keyword=仓储')
  await wrapper.get('.crm-search-filters .el-button--primary').trigger('click')
  await settle(wrapper)
  const accountSelect = wrapper.getComponent('.crm-search-filters .el-form-item:nth-child(3) .el-select')
  accountSelect.vm.$emit('update:modelValue', '12')
  await wrapper.get('.crm-search-filters .el-button--primary').trigger('click')
  await settle(wrapper)
  expect(crmApi.view360).toHaveBeenCalledTimes(1)
  expect(crmApi.crossIndustry).toHaveBeenLastCalledWith(expect.objectContaining({ source_account_id: '12', keyword: '仓储' }))
  await wrapper.get('.crm-search-detail').trigger('click')
  await settle(wrapper)
  expect(wrapper.get('.crm-industry-search .el-dialog__body').text()).toContain('warehouse.example')
  await wrapper.get('.crm-search-source').trigger('click')
  await settle(wrapper)
  expect(crmApi.view360).toHaveBeenLastCalledWith('b1', expect.objectContaining({ source_account_id: '12' }))
  await wrapper.get('.crm-search-return').trigger('click')
  await settle(wrapper)
  expect(crmApi.view360).toHaveBeenLastCalledWith('a1', expect.objectContaining({ source_account_id: '11' }))
  expect(crmApi.crossIndustry).toHaveBeenLastCalledWith(expect.objectContaining({ source_account_id: '12', keyword: '仓储', entity_types: 'company' }))
})

it('同一客户翻页时撤权，清除旧资料、历史、子列表和数量', async () => {
  crmApi.view360.mockResolvedValueOnce({ customer_id: 'a1', profile: { basic_info: { user_name: '林某' } },
    contacts: [{ id: 8, name: '首位联系人' }], sub_states: { contacts: { available: true, total: 51, page: 1, page_size: 50 } },
  }).mockRejectedValueOnce({ response: { status: 403 } })
  await open('/profile/a1')
  await wrapper.get('.crm-contacts .btn-next').trigger('click')
  await settle(wrapper)
  expect(wrapper.text()).toContain('无访问权限')
  expect(wrapper.text()).not.toMatch(/林某|首位联系人|51|历史记录a1/)
})

it('业务时间线按需加载，失败后可重试并带客户和账号进入客户 360', async () => {
  crmApi.view360.mockResolvedValue({ customer_id: 'a1', profile: { basic_info: { user_name: '林某' } }, sub_states: {} })
  getCustomerEvents.mockRejectedValueOnce({ status: 503 }).mockResolvedValueOnce({ events: [{ id: 'event1', event_type: 'purchase', event_data: '样品采购' }] })
  await open('/profile/a1?source_account_id=11')
  await wrapper.get('.crm-open-timeline').trigger('click')
  await settle(wrapper)
  expect(wrapper.get('.crm-timeline').text()).toContain('加载失败')
  await wrapper.get('.crm-timeline-retry').trigger('click')
  await settle(wrapper)
  expect(getCustomerEvents).toHaveBeenLastCalledWith('a1', expect.objectContaining({ limit: 50 }))
  expect(wrapper.get('.crm-timeline').text()).toContain('样品采购')
  await wrapper.get('.crm-customer-360').trigger('click')
  await settle(wrapper)
  expect(router.currentRoute.value.name).toBe('Customer360List')
  expect(router.currentRoute.value.query).toMatchObject({ id: 'a1', source_account_id: '11' })
})

it('来源账号已撤权时隐藏旧主档、历史和不可见的检索结果', async () => {
  crmApi.view360.mockResolvedValue({ customer_id: 'a1', profile: { basic_info: { user_name: '不可见主档' } },
    sources: [{ account_id: '12', message_id: 'private' }],
    sub_states: { profile: { available: false, status: 'out_of_scope' }, sources: { available: false, status: 'out_of_scope' } },
  })
  crmApi.crossIndustry.mockResolvedValue({ scope, total: 100, items: [{ entity_type: 'company', name: '不可见公司' }, { entity_type: 'customer', id: 'a2', name: '可见客户' }],
    per_type: [{ entity_type: 'company', available: false, status: 'out_of_scope', total: 99 }, { entity_type: 'customer', total: 1, available: true }],
  })
  await open('/profile/a1?entity_types=company,customer')
  expect(wrapper.text()).toContain('公司无访问权限')
  expect(wrapper.text()).toContain('可见客户')
  expect(wrapper.text()).toContain('合计 1 条可见记录')
  expect(wrapper.text()).not.toMatch(/不可见|private|历史记录a1|合计 100 条/)
})
