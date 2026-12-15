import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import routes from '@/router/modules/crm'
import CustomerList from '@/views/crm/List.vue'
import Dedupe from '@/views/crm/Dedupe.vue'
import Profile360 from '@/views/crm/Profile360.vue'
import ImportExport from '@/views/crm/ImportExport.vue'
import { settle, settleBody } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/stores/channelCatalog', () => ({
  useChannelCatalogStore: () => ({ ensure: vi.fn(), accountLabel: () => '', channelLabel: () => '' })
}))

let wrapper
let previousLocale
let router

beforeEach(() => {
  vi.resetAllMocks()
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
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
      stubs: { WorkflowNavigation: true, ChannelSelect: true, ChannelAccountSelect: true, EntitySelect: true, EntityLabel: true, ElSelect: true }
    }
  })
  await settle(wrapper)
}

describe('客户列表与详情', () => {
  it('新建客户按字符串提交账号，切换渠道清除旧账号，标签必须是数组', async () => {
    await mountPage(CustomerList, '/crm/list')
    await wrapper.get('.page-head button').trigger('click')
    await settleBody()
    const account = wrapper.getComponent({ name: 'ChannelAccountSelect' })
    account.vm.$emit('update:modelValue', 12)
    const channel = wrapper.getComponent({ name: 'ChannelSelect' })
    channel.vm.$emit('update:modelValue', 'new')
    channel.vm.$emit('change', 'new')
    await settle(wrapper)
    expect(account.props('modelValue')).toBe('')
    account.vm.$emit('update:modelValue', 23)
    const tags = wrapper.get('.el-dialog input[placeholder^="JSON"]')
    await tags.setValue('{}')
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    await settleBody()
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
    await mountPage(CustomerList, '/crm/list')
    await wrapper.get('.el-table__body button:nth-of-type(2)').trigger('click')
    await settleBody()
    const channel = wrapper.getComponent({ name: 'ChannelSelect' })
    channel.vm.$emit('update:modelValue', 'after')
    channel.vm.$emit('change', 'after')
    await settleBody()
    const save = wrapper.get('.el-dialog__footer .el-button--primary')
    expect(save.element.disabled).toBe(true)
    wrapper.getComponent({ name: 'ChannelAccountSelect' }).vm.$emit('update:modelValue', 27)
    await settleBody()
    await save.trigger('click')
    await settleBody()
    expect(http.put).toHaveBeenCalledExactlyOnceWith('/api/manage/crm/customers/A', expect.objectContaining({ source_channel: 'after', source_account_id: '27', tags: '老客户,续约' }))
  })

  it('从客户列表使用独立路由参数进入 360', async () => {
    http.get.mockResolvedValueOnce({ list: [{ id: '客户#甲', name: '客户甲' }], total: 1 })
    await mountPage(CustomerList, '/crm/list')
    await wrapper.get('.el-table__body button').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.params.id).toBe('客户#甲')
  })

  it('省略参数不请求，加载后切换客户不保留旧资料或接收旧响应', async () => {
    await mountPage(Profile360, '/crm/profile360')
    const id = wrapper.get('input[placeholder="输入客户 ID"]')
    await id.setValue('  ')
    await wrapper.get('.el-card button').trigger('click')
    expect(http.get).not.toHaveBeenCalled()
    const profile = { customer_id: 'A', profile: { basic_info: { user_name: '甲用户' } } }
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
    expect(wrapper.get('.el-descriptions').text()).toContain('数据暂不可用')
    expect(wrapper.get('.el-table').text()).not.toContain('无合并记录')
  })

  it('请求只含一个编码后的客户 ID，拒绝展示错配资料和切换前的建议', async () => {
    http.get.mockResolvedValueOnce({ customer_id: 'B', profile: { basic_info: { user_name: '乙用户' } } })
    await mountPage(Profile360, '/crm/profile360/A%23a')
    expect(http.get).toHaveBeenCalledExactlyOnceWith('/api/manage/crm/360/A%23a')
    expect(wrapper.text()).not.toContain('乙用户')
    let finish
    http.post.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await wrapper.get('.page-head button').trigger('click')
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/manage/crm/ai/analyze', { customer_id: 'A#a' })
    await wrapper.get('input[placeholder="输入客户 ID"]').setValue('B')
    finish({ suggestions: [{ title: '甲方建议' }] })
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('甲方建议')
  })

  it('跨账号检索可以翻到第 51 条，改关键词会清除旧结果和统计', async () => {
    http.get.mockResolvedValueOnce({ items: [{ name: '第一页' }], total: 51, cross_tab: [{ industry: '甲行业', count: 51 }] })
      .mockResolvedValueOnce({ items: [{ name: '第二页' }], total: 51, cross_tab: [{ industry: '甲行业', count: 51 }] })
    await mountPage(Profile360, '/crm/profile360')
    const keyword = wrapper.get('.el-row + .el-card form input')
    await keyword.setValue('甲')
    await wrapper.get('.el-row + .el-card form button').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('第一页')
    await wrapper.get('.btn-next').trigger('click')
    await settle(wrapper)
    expect(http.get).toHaveBeenLastCalledWith('/api/manage/crm/cross-industry', expect.objectContaining({ keyword: '甲', page: 2 }))
    expect(wrapper.text()).toContain('第二页')
    await keyword.setValue('乙')
    expect(wrapper.text()).not.toContain('甲行业')
    expect(wrapper.text()).not.toContain('第二页')
  })
})

describe('去重候选与审计', () => {
  const candidate = { left_id: 'A', right_id: 'B', left_name: '甲客户', right_name: '乙客户', rule: '匹配', action: 'auto' }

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

  it('更改扫描条件废弃在途结果，未接入的实体范围无法误扫客户', async () => {
    let finish
    http.post.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await mountPage(Dedupe, '/crm/dedupe')
    await wrapper.get('.page-head button').trigger('click')
    await wrapper.get('input[type="checkbox"]').setValue(false)
    finish({ list: [candidate] })
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('甲客户')
    wrapper.getComponent({ name: 'ElSelect' }).vm.$emit('update:modelValue', ['Contact'])
    await settle(wrapper)
    expect(wrapper.get('.page-head button').element.disabled).toBe(true)
    expect(wrapper.text()).toContain('仅支持扫描客户')
  })

  it('合并取消后重开会重置来源，清空客户后隐藏旧留痕', async () => {
    http.post.mockResolvedValueOnce({ list: [candidate] })
    http.get.mockResolvedValueOnce({ list: [{ merge_id: '合并流水甲' }] })
    await mountPage(Dedupe, '/crm/dedupe')
    await wrapper.get('.page-head button').trigger('click')
    await settle(wrapper)
    await wrapper.get('.el-table__body button').trigger('click')
    await settleBody()
    await wrapper.get('.el-dialog input').setValue('草稿')
    await wrapper.get('.el-dialog__footer button').trigger('click')
    await settleBody()
    await wrapper.get('.el-table__body button').trigger('click')
    await settleBody()
    expect(wrapper.get('.el-dialog input').element.value).toBe('crm/manual')
    await wrapper.get('.el-dialog__footer button').trigger('click')
    await settleBody()
    const customer = wrapper.get('input[placeholder*="合并留痕"]')
    await customer.setValue('A')
    await wrapper.get('.el-card + .el-card button').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('合并流水甲')
    await customer.setValue('')
    expect(wrapper.text()).not.toContain('合并流水甲')
    expect(http.post).toHaveBeenCalledTimes(1)
  })
})

describe('CRM 导出', () => {
  it('导出选项与服务端能力不一致时阻止扩大范围和错误的 Excel 文件', async () => {
    await mountPage(ImportExport, '/crm/import-export')
    expect(wrapper.get('.el-col:last-child .el-card__body > button:nth-of-type(3)').element.disabled).toBe(true)
    const account = wrapper.getComponent({ name: 'ChannelAccountSelect' })
    account.vm.$emit('update:modelValue', 33)
    await settle(wrapper)
    const json = wrapper.get('.el-col:last-child .el-card__body > button')
    expect(json.element.disabled).toBe(true)
    expect(wrapper.text()).toContain('仅支持导出客户')
    account.vm.$emit('update:modelValue', '')
    const [entity, fields] = wrapper.findAllComponents({ name: 'ElSelect' })
    entity.vm.$emit('update:modelValue', 'company')
    await settle(wrapper)
    expect(json.element.disabled).toBe(true)
    entity.vm.$emit('update:modelValue', 'customer')
    fields.vm.$emit('update:modelValue', ['id'])
    await settle(wrapper)
    expect(json.element.disabled).toBe(true)
    fields.vm.$emit('update:modelValue', [])
    await settle(wrapper)
    expect(json.element.disabled).toBe(false)
    expect(http.get).not.toHaveBeenCalled()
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
    await wrapper.get('.el-col:last-child .el-card__body > button').trigger('click')
    await settle(wrapper)
    expect(download).toHaveBeenCalledTimes(1)
    expect(createObjectURL.mock.calls[0][0].type).toMatch(/application\/json/)
    expect(wrapper.text()).toContain('导出 1 条')
    await wrapper.get('input').setValue('新查询')
    expect(wrapper.text()).not.toContain('导出 1 条')
    await wrapper.get('.el-col:last-child .el-card__body > button:nth-of-type(2)').trigger('click')
    await settleBody()
    expect(download).toHaveBeenCalledTimes(1)
  })
})
