import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import routes from '@/router/modules/crm'
import { crmApi } from '@/api/crm'
import { customerExportParams } from '@/views/crm/customerFiles'
import CustomerList from '@/views/crm/List.vue'
import Dedupe from '@/views/crm/Dedupe.vue'
import Profile360 from '@/views/crm/Profile360.vue'
import ImportExport from '@/views/crm/ImportExport.vue'
import { settle, settleBody } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/stores/channelCatalog', () => ({
  useChannelCatalogStore: () => ({ ensure: vi.fn(), accountLabel: () => '', channelLabel: () => '', accountOptions: () => [] })
}))

let wrapper
let previousLocale
let router

beforeEach(() => {
  vi.resetAllMocks()
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  vi.spyOn(crmApi, 'businessDictionary').mockResolvedValue({ list: [] })
  http.get.mockResolvedValue({ list: [], total: 0 })
})

afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  ElMessage.closeAll()
  document.body.replaceChildren()
  i18n.global.locale.value = previousLocale
})

async function mountPage(component, path) {
  router = createRouter({ history: createMemoryHistory(), routes })
  await router.push(path)
  wrapper = mount(component, {
    attachTo: document.body,
    global: {
      plugins: [router, ElementPlus, i18n],
      stubs: { WorkflowNavigation: true, ChannelSelect: true, ChannelAccountSelect: true, EntitySelect: true, EntityLabel: true, ElSelect: true, CRMSourceHistory: true }
    }
  })
  await settle(wrapper)
}

describe('客户列表与详情', () => {
  it('新建客户按字符串提交账号，切换渠道清除旧账号，标签必须是数组', async () => {
    await mountPage(CustomerList, '/crm/list')
    await wrapper.get('.page-head button').trigger('click')
    await settleBody()
    await wrapper.get('.el-dialog .el-form-item:first-child input').setValue('合成客户')
    const account = wrapper.get('.el-dialog').getComponent({ name: 'ChannelAccountSelect' })
    account.vm.$emit('update:modelValue', 12)
    const channel = wrapper.getComponent({ name: 'ChannelSelect' })
    channel.vm.$emit('update:modelValue', 'new')
    channel.vm.$emit('change', 'new')
    await settle(wrapper)
    expect(account.props('modelValue')).toBe('')
    account.vm.$emit('update:modelValue', 23)
    await wrapper.get('.el-dialog summary').trigger('click')
    const tags = wrapper.get('.el-dialog input[placeholder^="JSON"]')
    await tags.setValue('{}')
    await tags.trigger('blur')
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settleBody()
    expect(http.post).not.toHaveBeenCalled()
    await vi.waitFor(() => expect(wrapper.get('.el-dialog .el-form-item__error').text()).toBe('请输入 JSON 数组'))
    await tags.setValue('["甲",2]')
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    expect(http.post).not.toHaveBeenCalled()
    await tags.setValue('["甲"]')
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settleBody()
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/manage/crm/customers', expect.objectContaining({ source_account_id: '23', source_channel: 'new', tags: '["甲"]' }))
  })

  it('重置后迟到的查询不覆盖重置结果，失败清除旧行', async () => {
    await mountPage(CustomerList, '/crm/list')
    let finish
    http.get.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
      .mockResolvedValueOnce({ list: [{ name: '新列表' }], total: 1 })
    await wrapper.get('.el-card input').setValue('旧查询')
    await wrapper.get('.el-card form .el-button--primary').trigger('click')
    await wrapper.get('.el-card form button:nth-of-type(2)').trigger('click')
    await settle(wrapper)
    finish({ list: [{ name: '旧列表' }], total: 1 })
    await settle(wrapper)
    expect(wrapper.text()).toContain('新列表')
    http.get.mockRejectedValueOnce(new Error('查询失败'))
    await wrapper.get('.el-card form .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('新列表')
  })

  it('编辑有账号的客户切换渠道时必须重选账号，同时兼容逗号分隔的旧标签', async () => {
    http.get.mockResolvedValueOnce({ list: [{ id: 'A', name: '甲', source_channel: 'before', source_account_id: '18', tags: '老客户,续约' }], total: 1 })
      .mockResolvedValueOnce({ manual_tags: ['老客户', '续约'], tags: ['老客户', '续约', '导入标签'] })
    await mountPage(CustomerList, '/crm/list')
    await wrapper.get('.el-table__body button:nth-of-type(2)').trigger('click')
    await settleBody()
    const channel = wrapper.getComponent({ name: 'ChannelSelect' })
    channel.vm.$emit('update:modelValue', 'after')
    channel.vm.$emit('change', 'after')
    await settleBody()
    const save = wrapper.get('.el-dialog__footer .el-button--primary')
    expect(save.element.disabled).toBe(true)
    expect(wrapper.get('.el-dialog').text()).toContain('导入标签')
    wrapper.get('.el-dialog').getComponent({ name: 'ChannelAccountSelect' }).vm.$emit('update:modelValue', 27)
    await settleBody()
    await save.trigger('click')
    await settleBody()
    expect(http.put).toHaveBeenCalledExactlyOnceWith('/api/manage/crm/customers/A', expect.objectContaining({ source_channel: 'after', source_account_id: '27', tags: '老客户,续约' }))
  })

  it('从客户列表使用独立路由参数进入 360', async () => {
    http.get.mockResolvedValueOnce({ list: [{ id: '客户#甲', name: '客户甲', source_account_id: '17' }], total: 1 })
    await mountPage(CustomerList, '/crm/list')
    await wrapper.get('.el-table__body button').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.params.id).toBe('客户#甲')
    expect(router.currentRoute.value.query.source_account_id).toBe('17')
  })

  it('省略参数不请求，加载后切换客户不保留旧资料或接收旧响应', async () => {
    await mountPage(Profile360, '/crm/profile360')
    const id = wrapper.get('input[placeholder="客户 ID"]')
    await id.setValue('  ')
    await wrapper.get('.el-card button').trigger('click')
    expect(http.get).not.toHaveBeenCalled()
    const profile = { customer_id: 'A', profile: { basic_info: { user_name: '甲用户' } }, sub_states: {} }
    http.get.mockResolvedValueOnce(profile)
    await id.setValue('A')
    await wrapper.get('.el-card button').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('甲用户')
    let finish
    http.get.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await wrapper.get('.el-card button').trigger('click')
    await id.setValue('B')
    finish(profile)
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('甲用户')
  })

  it('360 显示实际总数并标明不可用子项', async () => {
    http.get.mockResolvedValueOnce({ customer_id: 'A', contacts: [{}], suppliers: [], sub_states: {
      contacts: { total: 63, available: true }, suppliers: { available: false }, merge_history: { available: false }
    } })
    await mountPage(Profile360, '/crm/profile360/A')
    expect(wrapper.get('.el-descriptions').text()).toContain('63')
    expect(wrapper.get('.el-descriptions').text()).toContain('加载失败')
    const history = wrapper.get('#crm-sources + .crm-resources .el-card:last-child')
    expect(history.text()).toContain('合并留痕')
    expect(history.text()).toContain('加载失败')
    expect(history.find('.el-table').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('无合并记录')
  })

  it('CRM 360 供应链资料库展示买卖双清单、结构化价格与证据', async () => {
    const profileResponse = { customer_id: 'A', profile: { basic_info: { user_name: '甲用户' } }, sub_states: {} }
    http.get.mockImplementation((url, params) => {
      if (url === '/api/manage/crm/360/A') return Promise.resolve(profileResponse)
      if (url === '/api/supply-chain/customer360') {
        return Promise.resolve({
          status: 'matched',
          task_status: 'completed',
          buyer: {
            page: params?.buyer_page || 1,
            page_size: 20,
            total_items: 21,
            total_customers: 1,
            has_more: true,
            items: [{
              item_id: 'b1', customer_id: 'A', customer_name: '甲用户', role: 'buyer',
              title: '采购需求甲', specification: '规格甲', price: '预算8000',
              price_min: '7000', price_max: '8000', currency: 'CNY', unit: '项目',
              source_account_id: 'acc-1', source_restricted: true, historical: true,
              evidence: [{ excerpt: '原话甲', session_id: 's1', message_id: 'm1', author_id: 'a1' }],
              matches: [{ pair_id: 'p1', counterpart: { customer_id: 'B', customer_name: '卖方乙', title: '服务乙', specification: '规格乙', price: '9000' } }],
              visible_match_count: 1
            }]
          },
          seller: {
            page: params?.seller_page || 1,
            page_size: 20,
            total_items: 1,
            total_customers: 1,
            has_more: false,
            items: [{
              item_id: 's1', customer_id: 'A', customer_name: '甲用户', role: 'seller',
              title: '服务甲', specification: '规格乙', price: '报价9000',
              source_account_id: 'acc-2', source_restricted: false, historical: false,
              evidence: [], matches: [], visible_match_count: 0
            }]
          }
        })
      }
      return Promise.resolve({ list: [], total: 0 })
    })
    await mountPage(Profile360, '/crm/profile360/A')
    await settle(wrapper)
    expect(http.get).toHaveBeenCalledWith('/api/supply-chain/customer360', expect.objectContaining({
      customer_id: 'A', include_historical: false, buyer_page: 1, seller_page: 1
    }))
    const buyerText = wrapper.get('[data-testid="supply-chain-buyer-list"]').text()
    expect(buyerText).toContain('采购需求甲')
    expect(buyerText).toContain('规格甲')
    expect(buyerText).toContain('预算8000 (CNY 7000-8000/项目)')
    expect(buyerText).toContain('历史')
    expect(buyerText).toContain('来源受限')
    expect(buyerText).toContain('原话甲')
    expect(buyerText).toContain('卖方乙')
    expect(buyerText).toContain('可见匹配 1')
    const sellerText = wrapper.get('[data-testid="supply-chain-seller-list"]').text()
    expect(sellerText).toContain('服务甲')
    expect(sellerText).toContain('报价9000')
    expect(wrapper.find('[data-testid="supply-chain-buyer-pagination"]').exists()).toBe(true)
  })

  it('请求只含一个编码后的客户 ID，拒绝展示错配资料和切换前的建议', async () => {
    http.get.mockResolvedValueOnce({ customer_id: 'B', profile: { basic_info: { user_name: '乙用户' } }, sub_states: {} })
    await mountPage(Profile360, '/crm/profile360/A%23a')
    expect(http.get).toHaveBeenCalledExactlyOnceWith('/api/manage/crm/360/A%23a', { page: 1, page_size: 50, source_account_id: undefined })
    expect(wrapper.text()).not.toContain('乙用户')
    expect(wrapper.get('.page-head button').element.disabled).toBe(true)
    http.get.mockResolvedValueOnce({ customer_id: 'A#a', profile: { basic_info: { user_name: '甲用户' } }, sub_states: {} })
    await wrapper.get('.el-card form button').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('甲用户')
    let finish
    http.post.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await wrapper.get('.page-head button').trigger('click')
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/manage/crm/ai/analyze', { customer_id: 'A#a' })
    await wrapper.get('input[placeholder="客户 ID"]').setValue('B')
    finish({ suggestions: [{ title: '甲方建议' }] })
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('甲方建议')
  })

  it('跨账号检索可以翻到第 51 条，改关键词会清除旧结果和统计', async () => {
    const result = { total: 51, per_type: [{ entity_type: 'customer', available: true, total: 51 }], cross_tab: [{ industry: '甲行业', count: 51 }] }
    http.get.mockResolvedValueOnce({ ...result, items: [{ entity_type: 'customer', name: '第一页' }] })
      .mockResolvedValueOnce({ ...result, items: [{ entity_type: 'customer', name: '第二页' }] })
    await mountPage(Profile360, '/crm/profile360?entity_types=customer&keyword=甲&page_size=50')
    const keyword = wrapper.get('.crm-search-filters input')
    expect(keyword.element.value).toBe('甲')
    expect(wrapper.text()).toContain('第一页')
    await wrapper.get('.btn-next').trigger('click')
    await settle(wrapper)
    expect(http.get).toHaveBeenLastCalledWith('/api/manage/crm/cross-industry', expect.objectContaining({ keyword: '甲', page: 2, page_size: 50 }))
    expect(wrapper.text()).toContain('甲行业')
    expect(wrapper.text()).toContain('第二页')
    await keyword.setValue('乙')
    expect(wrapper.text()).not.toContain('甲行业')
    expect(wrapper.text()).not.toContain('第二页')
  })
})

describe('去重候选与审计', () => {
  const candidate = { left_id: 'A', right_id: 'B', left_name: '甲客户', right_name: '乙客户', rule: '匹配', score: 95, action: 'auto', can_merge: true }

  it('重新扫描失败时清空旧候选，旧行不可合并', async () => {
    http.post.mockResolvedValueOnce({ list: [candidate] }).mockRejectedValueOnce(new Error('失败'))
    await mountPage(Dedupe, '/crm/dedupe')
    await wrapper.get('.page-head button').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('甲客户')
    await wrapper.get('.page-head button').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('甲客户')
    expect(wrapper.text()).toContain('扫描失败，请重试')
  })

  it('更改扫描条件废弃在途结果，未知类型禁扫，联系人只可预览且不可合并客户', async () => {
    let finish
    http.post.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await mountPage(Dedupe, '/crm/dedupe')
    await wrapper.get('.page-head button').trigger('click')
    await wrapper.get('input[type="checkbox"]').setValue(false)
    finish({ list: [candidate] })
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('甲客户')
    const scope = wrapper.getComponent({ name: 'ElSelect' })
    scope.vm.$emit('update:modelValue', ['Company'])
    await settle(wrapper)
    expect(wrapper.get('.page-head button').element.disabled).toBe(true)
    await wrapper.get('.page-head button').trigger('click')
    expect(http.post).toHaveBeenCalledTimes(1)
    scope.vm.$emit('update:modelValue', ['Contact'])
    await settle(wrapper)
    expect(wrapper.text()).toContain('关联档案仅供预览')
    http.post.mockResolvedValueOnce({ list: [{ ...candidate, entity_type: 'Contact' }] })
    await wrapper.get('.page-head button').trigger('click')
    await settle(wrapper)
    expect(http.post).toHaveBeenLastCalledWith('/api/manage/crm/dedupe/scan', expect.objectContaining({ entity_types: ['Contact'] }))
    expect(wrapper.get('[data-test="review-pair"]').element.disabled).toBe(true)
  })

  it('合并取消后重开会重置原因和主档选择，清空客户后隐藏旧留痕', async () => {
    http.post.mockResolvedValueOnce({ list: [candidate] })
    http.get.mockResolvedValueOnce({ list: [{ merge_id: '合并流水甲' }] })
    await mountPage(Dedupe, '/crm/dedupe')
    await wrapper.get('.page-head button').trigger('click')
    await settle(wrapper)
    await wrapper.get('.el-table__body button').trigger('click')
    await settleBody()
    await wrapper.get('.el-dialog textarea').setValue('草稿')
    await wrapper.get('[data-test="keep-left"] input').setValue(true)
    expect(wrapper.get('[data-test="confirm-merge"]').element.disabled).toBe(false)
    await wrapper.get('.el-dialog__footer button').trigger('click')
    await settleBody()
    await wrapper.get('.el-table__body button').trigger('click')
    await settleBody()
    expect(wrapper.get('.el-dialog textarea').element.value).toBe('匹配 (95)')
    expect(wrapper.get('[data-test="confirm-merge"]').element.disabled).toBe(true)
    await wrapper.get('.el-dialog__footer button').trigger('click')
    await settleBody()
    const customer = wrapper.get('.audit-id input')
    await customer.setValue('A')
    await wrapper.get('.el-card + .el-card button').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('合并流水甲')
    expect(http.get).toHaveBeenCalledExactlyOnceWith('/api/manage/crm/merge/audit', { customer_id: 'A' })
    await customer.setValue('')
    expect(wrapper.text()).not.toContain('合并流水甲')
    expect(http.post).toHaveBeenCalledTimes(1)
  })
})

describe('CRM 导出', () => {
  it('导出只允许客户 JSON 和 CSV，账号与选列必须传给接口，非法范围阻止下载', async () => {
    await mountPage(ImportExport, '/crm/import-export')
    expect(wrapper.get('.export-actions').text()).not.toMatch(/Excel|XLSX/i)
    expect(() => customerExportParams({}, 'xlsx')).toThrow('customer-format')
    expect(() => customerExportParams({ entity_type: 'company' }, 'json')).toThrow('customer-format')
    const json = wrapper.get('.export-actions button:nth-of-type(2)')
    wrapper.vm.filters.entity_type = 'company'
    await settle(wrapper)
    expect(json.element.disabled).toBe(true)
    await json.trigger('click')
    wrapper.vm.filters.entity_type = 'customer'
    const account = wrapper.getComponent({ name: 'ChannelAccountSelect' })
    account.vm.$emit('update:modelValue', [33])
    await settle(wrapper)
    expect(json.element.disabled).toBe(true)
    expect(wrapper.text()).toContain('导出失败，请检查筛选范围与权限后重试')
    account.vm.$emit('update:modelValue', 33)
    const fields = wrapper.get('.export-columns').getComponent({ name: 'ElSelect' })
    fields.vm.$emit('update:modelValue', ['id', 'invalid_column'])
    await settle(wrapper)
    expect(json.element.disabled).toBe(true)
    await json.trigger('click')
    fields.vm.$emit('update:modelValue', [])
    await settle(wrapper)
    expect(json.element.disabled).toBe(false)
    expect(http.get).not.toHaveBeenCalled()
    fields.vm.$emit('update:modelValue', ['id'])
    await settle(wrapper)
    http.get.mockRejectedValueOnce(new Error('拒绝导出'))
    await json.trigger('click')
    await settle(wrapper)
    expect(http.get).toHaveBeenCalledExactlyOnceWith('/api/manage/crm/export', { entity_type: 'customer', format: 'json', source_account_id: 33, fields: 'id' }, {})
  })

  it('JSON 产生可下载文件，变更条件清除旧数量，非 CSV 响应不可下载', async () => {
    const createObjectURL = vi.fn(() => 'blob:local')
    const download = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    await mountPage(ImportExport, '/crm/import-export')
    vi.stubGlobal('URL', class extends URL {
      static createObjectURL = createObjectURL
      static revokeObjectURL = vi.fn()
    })
    http.get.mockResolvedValueOnce({ rows: [{ name: '用户甲' }], total: 1, sensitive_masked: true })
      .mockResolvedValueOnce(new Blob(['{}'], { type: 'application/json' }))
    await wrapper.get('.export-actions button:nth-of-type(2)').trigger('click')
    await settle(wrapper)
    expect(download).toHaveBeenCalledTimes(1)
    expect(createObjectURL.mock.calls[0][0].type).toMatch(/application\/json/)
    expect(wrapper.get('.result').text()).toContain('共 1 条')
    expect(wrapper.get('.result').text()).toContain('联系方式已脱敏')
    await wrapper.get('.export-filters input').setValue('新查询')
    expect(wrapper.find('.result').exists()).toBe(false)
    await wrapper.get('.export-actions button:first-child').trigger('click')
    await settleBody()
    expect(http.get).toHaveBeenLastCalledWith('/api/manage/crm/export', { entity_type: 'customer', format: 'csv', keyword: '新查询' }, expect.objectContaining({ responseType: 'blob' }))
    expect(download).toHaveBeenCalledTimes(1)
  })
})
