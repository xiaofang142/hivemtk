import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { reactive } from 'vue'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import ElementPlus, { ElMessage, ElMessageBox } from 'element-plus'
import Draft from '@/views/orderDraft/Detail.vue'
import Editor from '@/views/sopTemplate/Editor.vue'

const drafts = vi.hoisted(() => ({ stats: vi.fn(), get: vi.fn(), confirm: vi.fn(), cancel: vi.fn(), edit: vi.fn() }))
const templates = vi.hoisted(() => ({ get: vi.fn(), update: vi.fn(), create: vi.fn() }))
const agents = vi.hoisted(() => vi.fn())
const route = reactive({ params: { id: '16' } })
const push = vi.fn()
vi.mock('@/api/orderDraft', () => ({ orderDraftApi: drafts }))
vi.mock('@/api/sopTemplate', () => ({ sopTemplateApi: templates }))
vi.mock('@/api/aiAgent', () => ({ listEnabledAgents: agents }))
vi.mock('@/components/EntityLabel.vue', () => ({ default: { template: '<span />' } }))
vi.mock('@/stores/user', () => ({ useUserStore: () => ({ userInfo: { id: 9 } }) }))
vi.mock('vue-router', () => ({ useRoute: () => route, useRouter: () => ({ push }) }))
vi.mock('@/i18n', () => ({ default: { global: { t: key => key } } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: key => key }) }))

const draft = { id: '16', status: 'pending', product_name: '合成商品', quantity: 2, unit_price: 6, total_amount: 12 }
const template = {
  id: 16, name: '运费说明', agent_id: 7, stage: 'middle', intent: 'shipping', template: '  保留原文  ',
  enabled: false, priority: 0, confidence: 0, vars: '{"name":{"desc":"称呼"}}'
}
enableAutoUnmount(afterEach)
afterEach(() => vi.restoreAllMocks())
beforeEach(() => {
  vi.clearAllMocks()
  vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  route.params.id = '16'
  drafts.stats.mockResolvedValue({ assembled: true })
  drafts.get.mockResolvedValue(draft)
  agents.mockResolvedValue([{ id: 7, name: '合成客服' }])
  templates.get.mockResolvedValue(template)
})

async function render(component) {
  const page = mount(component, { global: { plugins: [ElementPlus] } })
  await flushPromises()
  return page
}

it('草稿修改尚未保存时禁止按旧值成单，保存过程中锁定其它操作', async () => {
  const edit = Promise.withResolvers()
  drafts.edit.mockReturnValueOnce(edit.promise)
  const page = await render(Draft)
  await page.get('textarea').setValue('复核数量')
  expect(page.get('.header-actions button').element.disabled).toBe(true)
  await page.get('.el-card .el-card .card-header button').trigger('click')
  expect(drafts.edit).toHaveBeenCalledWith('16', { note: '复核数量' })
  expect(page.get('.header-actions button:last-child').element.disabled).toBe(true)
  expect(page.get('textarea').element.disabled).toBe(true)
  edit.resolve({ ...draft, note: '复核数量' })
  await flushPromises()
  expect(page.get('.header-actions button').element.disabled).toBe(false)
})

it('草稿产品名只有空白时禁止保存', async () => {
  const page = await render(Draft)
  await page.get('.el-form input').setValue('    ')
  await page.get('.el-card .el-card .card-header button').trigger('click')
  await flushPromises()
  expect(drafts.edit).not.toHaveBeenCalled()
  expect(page.text()).toContain('产品名不能为空')
})

it('草稿确认框打开后换到终态草稿不产生订单', async () => {
  const confirmation = Promise.withResolvers()
  vi.spyOn(ElMessageBox, 'confirm').mockReturnValueOnce(confirmation.promise)
  const page = await render(Draft)
  await page.get('.header-actions button').trigger('click')
  expect(ElMessageBox.confirm).toHaveBeenCalledOnce()
  drafts.get.mockResolvedValueOnce({ ...draft, id: '20', status: 'expired' })
  route.params.id = '20'
  await flushPromises()
  confirmation.resolve('confirm')
  await flushPromises()
  expect(drafts.confirm).not.toHaveBeenCalled()
  expect(page.text()).toContain('已过期')
  expect(page.find('.header-actions').exists()).toBe(false)
})

it('草稿读取迟到不覆盖新页面的服务不可用状态', async () => {
  const first = Promise.withResolvers()
  drafts.get.mockReturnValueOnce(first.promise)
  const page = await render(Draft)
  drafts.stats.mockResolvedValueOnce({ assembled: false })
  route.params.id = '20'
  await flushPromises()
  first.resolve(draft)
  await flushPromises()
  expect(page.text()).toContain('businessCopy.orderDraft.unavailableTitle')
  expect(page.text()).not.toContain('合成商品')
  expect(drafts.get).toHaveBeenCalledTimes(1)
})

it('SOP 编辑器不允许空白名称和数组型变量元数据更新', async () => {
  const page = await render(Editor)
  expect(page.text()).toContain('称呼')
  await page.get('input[placeholder*="发货"]').setValue('   ')
  await page.get('textarea[placeholder*="JSON"]').setValue('[1]')
  await page.get('.footer-actions .el-button--primary').trigger('click')
  await flushPromises()
  expect(templates.update).not.toHaveBeenCalled()
  await vi.waitFor(() => {
    expect(page.text()).toContain('请输入模板名称')
    expect(page.text()).toContain('JSON 对象')
  })
})

it('SOP 一次保存只更新当前模板一次，保留禁用、零值和正文空白', async () => {
  const page = await render(Editor)
  const button = page.get('.footer-actions .el-button--primary')
  await Promise.all([button.trigger('click'), button.trigger('click')])
  await flushPromises()
  expect(templates.update).toHaveBeenCalledTimes(1)
  expect(templates.update).toHaveBeenCalledWith('16', expect.objectContaining({ template: template.template, enabled: false, confidence: 0, priority: 0 }))
  expect(push).toHaveBeenCalledWith('/sop-template/list')
})

it('SOP 切换记录时丢弃旧详情，未绑定的历史模板不自动改绑', async () => {
  const first = Promise.withResolvers()
  const options = Promise.withResolvers()
  templates.get.mockReturnValueOnce(first.promise).mockResolvedValueOnce({ ...template, id: 20, name: '新模板', agent_id: null })
  agents.mockReturnValue(options.promise)
  const page = await render(Editor)
  route.params.id = '20'
  await flushPromises()
  first.resolve(template)
  options.resolve([{ id: 7, name: '合成客服' }])
  await flushPromises()
  expect(page.get('input[placeholder*="发货"]').element.value).toBe('新模板')
  await page.get('.footer-actions .el-button--primary').trigger('click')
  await flushPromises()
  expect(templates.update).not.toHaveBeenCalled()
  await vi.waitFor(() => expect(page.text()).toContain('请选择智能体'))
})
