import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus, { ElInput, ElMessage, ElPagination, ElSelect } from 'element-plus'
import FaqIndex from '@/views/faq/Index.vue'
import FaqList from '@/views/faq/List.vue'
import ListEditorOutlet from '@/layout/ListEditorOutlet.vue'
import faqRoutes from '@/router/modules/faq'
import i18n from '@/i18n'
import { markUserReported } from '@/utils/errorReporting'
import { settle, settleBody } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), patch: vi.fn(), put: vi.fn(), delete: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))

const original = { id: 123, agent_id: 18, question: '何时发货？', answer: '次日发货', enabled: true, category: '配送', intent: 'shipping', confidence: 0.9, hit_count: 4 }
const active = { id: 59, name: '售后', status: 1, agent_type: 'customer_service' }
const owner = { ...active, id: 18, name: '物流' }
const matchedFaq = { entry: { question: '匹配到的答案' }, score: 0.91, rank: 0, hit_count: 2, match_type: 'keyword' }
let wrapper
let router
let previousLocale
let fetchPage
let fetchAgents
let fetchStats

beforeEach(() => {
  vi.resetAllMocks()
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  fetchPage = vi.fn().mockResolvedValue({ list: [original], total: 30 })
  fetchAgents = vi.fn().mockResolvedValue({ list: [active], total: 1 })
  fetchStats = vi.fn().mockResolvedValue({ total: 30, enabled: 15 })
  http.get.mockImplementation((url, params) => {
    if (url === '/api/faqs') return fetchPage(params)
    if (url === '/api/ai-agents-enabled') return fetchAgents()
    if (url === '/api/faqs/stats') return fetchStats()
    throw new Error(`Unexpected GET ${url}`)
  })
  http.post.mockResolvedValue([])
})

afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
  vi.restoreAllMocks()
  document.body.replaceChildren()
  i18n.global.locale.value = previousLocale
})

async function mountPage(path = '/faq/list') {
  router = createRouter({ history: createMemoryHistory(), routes: faqRoutes })
  await router.push(path)
  wrapper = mount(router.currentRoute.value.name === 'FAQ' ? FaqIndex : FaqList, {
    attachTo: document.body,
    global: { plugins: [ElementPlus, i18n, router], stubs: { transition: false } }
  })
  await settle(wrapper)
}

async function testFirstRow() {
  await wrapper.get('tbody tr:first-child button:nth-of-type(2)').trigger('click')
  await settleBody()
}

async function openCommonMatch() {
  await wrapper.get('.header-actions button:nth-of-type(2)').trigger('click')
  await settleBody()
}

async function runCommonMatch(message = '自定义问题') {
  const dialog = wrapper.get('.el-dialog')
  await dialog.get('textarea').setValue(message)
  await dialog.get('.el-button--primary').trigger('click')
  await vi.waitFor(() => expect(http.post).toHaveBeenCalled())
  await settleBody()
}

async function submitCommonMatch(message) {
  const dialog = wrapper.get('.el-dialog')
  if (message !== undefined) await dialog.get('textarea').setValue(message)
  await dialog.get('.el-button--primary').trigger('click')
  await vi.waitFor(() => expect(http.post).toHaveBeenCalled())
}

async function chooseAgent(agentId) {
  const selectors = wrapper.findAllComponents(ElSelect)
  const selector = selectors[selectors.length - 1]
  selector.vm.$emit('update:modelValue', agentId)
  selector.vm.$emit('change', agentId)
  await settleBody()
}

describe('FAQ 归属和匹配', () => {
  it('归属 18 不可用时说明原因，不把原问题交给唯一可用的 59', async () => {
    await mountPage()
    await testFirstRow()
    expect(http.post).not.toHaveBeenCalled()
    expect(wrapper.get('tbody').text()).toContain('智能体 18 当前未在启用列表中')
    expect(wrapper.get('tbody tr:first-child button:nth-of-type(2)').attributes('disabled')).toBeDefined()
    expect(wrapper.get('thead').text()).toContain('所属智能体')
    expect(wrapper.text()).not.toContain('未挂载')
    expect(http.put).not.toHaveBeenCalled()
    expect(http.patch).not.toHaveBeenCalled()
  })

  it('归属可用时锁定本行智能体，即使另一个智能体排在首位', async () => {
    fetchAgents.mockResolvedValue({ list: [active, owner], total: 2 })
    await mountPage()
    await testFirstRow()
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/faqs/match', { msg: original.question, agent_id: 18, top_k: 5 })
    expect(wrapper.get('.el-dialog').text()).toContain('物流')
    expect(wrapper.get('.el-dialog').text()).toContain('无匹配结果')
  })

  it('核实归属期间修改问题后等待手动提交，仍只使用本行智能体', async () => {
    const pendingAgents = Promise.withResolvers()
    fetchAgents.mockResolvedValueOnce([owner]).mockReturnValueOnce(pendingAgents.promise)
    await mountPage()
    await testFirstRow()
    await wrapper.get('.el-dialog textarea').setValue('尚未提交的问题')
    pendingAgents.resolve([active, owner])
    await settleBody()
    expect(http.post).not.toHaveBeenCalled()
    await submitCommonMatch()
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/faqs/match', { msg: '尚未提交的问题', agent_id: 18, top_k: 5 })
  })

  it('读取失败时显示错误，刷新后能识别没有名称的启用归属', async () => {
    fetchAgents.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce([{ ...owner, name: '' }])
    await mountPage()
    expect(wrapper.get('tbody').text()).toContain('启用智能体读取失败')
    await wrapper.get('.header-actions button:first-child').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('tbody').text()).toContain('智能体 18')
    expect(wrapper.get('tbody').text()).not.toMatch(/读取失败|未在启用列表中/)
    expect(wrapper.get('tbody tr:first-child button:nth-of-type(2)').element.disabled).toBe(false)
  })

  it('匹配入口打开弹窗时只移除一次性参数并保留其余路由状态', async () => {
    router = createRouter({ history: createMemoryHistory(), routes: faqRoutes })
    await router.push('/faq/list?match=1&source=knowledge#context')
    wrapper = mount(ListEditorOutlet, {
      attachTo: document.body,
      global: { plugins: [ElementPlus, createPinia(), i18n, router] }
    })
    await settle(wrapper)
    expect(router.currentRoute.value.fullPath).toBe('/faq/list?source=knowledge#context')
    expect(wrapper.find('.el-dialog').isVisible()).toBe(true)
    expect(fetchAgents).toHaveBeenCalledTimes(1)
    expect(fetchPage).toHaveBeenCalledTimes(1)
    expect(http.post).not.toHaveBeenCalled()
    await router.push('/faq')
    await settle(wrapper)
    await router.push('/faq/list?source=knowledge#context')
    await settle(wrapper)
    expect(wrapper.find('.el-dialog').exists()).toBe(false)
  })

  it('入口说明实际支持的逐条操作和编辑归属入口', async () => {
    await mountPage('/faq')
    expect(wrapper.text()).not.toMatch(/批量启用|知识库绑定|可多选|跳过 LLM/)
    await wrapper.get('.el-col:last-child button').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/faq/list')
  })

  it('匹配测试卡片点击后进入列表并触发匹配入口', async () => {
    await mountPage('/faq')
    await wrapper.get('.el-col:nth-child(2) .entry-card').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/faq/list')
    expect(router.currentRoute.value.redirectedFrom?.query?.match).toBe('1')
  })

  it('通用匹配独立选择智能体并按结果 DTO 展示置信度和空结果', async () => {
    fetchAgents.mockResolvedValue({ list: [active, owner], total: 2 })
    http.post.mockResolvedValueOnce([matchedFaq]).mockResolvedValueOnce([])
    await mountPage()
    await openCommonMatch()
    await chooseAgent(18)
    await runCommonMatch()
    expect(http.post).toHaveBeenNthCalledWith(1, '/api/faqs/match', { msg: '自定义问题', agent_id: 18, top_k: 5 })
    expect(wrapper.get('.el-dialog').text()).toContain('匹配到的答案')
    expect(wrapper.get('.el-dialog').text()).toContain('91%')
    await runCommonMatch('没有命中')
    expect(http.post).toHaveBeenNthCalledWith(2, '/api/faqs/match', { msg: '没有命中', agent_id: 18, top_k: 5 })
    expect(wrapper.get('.el-dialog').text()).toContain('无匹配结果')
    expect(wrapper.get('.el-dialog').text()).not.toContain('匹配到的答案')
  })

  it('输入和智能体切换使旧结果失效，迟到响应不覆盖新的匹配', async () => {
    fetchAgents.mockResolvedValue({ list: [active, owner], total: 2 })
    const previousMatch = Promise.withResolvers()
    const currentMatch = Promise.withResolvers()
    http.post.mockReturnValueOnce(previousMatch.promise).mockReturnValueOnce(currentMatch.promise)
    await mountPage()
    await openCommonMatch()
    await chooseAgent(59)
    const message = wrapper.get('.el-dialog textarea')
    await message.setValue('第一问')
    await submitCommonMatch('第一问')
    await chooseAgent(18)
    await message.setValue('第二问')
    await submitCommonMatch()

    expect(http.post).toHaveBeenNthCalledWith(1, '/api/faqs/match', { msg: '第一问', agent_id: 59, top_k: 5 })
    expect(http.post).toHaveBeenNthCalledWith(2, '/api/faqs/match', { msg: '第二问', agent_id: 18, top_k: 5 })
    previousMatch.resolve([{ ...matchedFaq, entry: { question: '迟到的旧结果' } }])
    await settleBody()
    expect(wrapper.get('.el-dialog').text()).not.toContain('迟到的旧结果')
    currentMatch.resolve([matchedFaq])
    await settleBody()
    expect(wrapper.get('.el-dialog').text()).toContain('匹配到的答案')
  })

  it('关闭弹窗后丢弃迟到结果并清除匹配中状态', async () => {
    const pendingMatch = Promise.withResolvers()
    http.post.mockReturnValueOnce(pendingMatch.promise)
    await mountPage()
    await openCommonMatch()
    await submitCommonMatch('关闭前问题')
    expect(wrapper.get('.el-dialog .el-button--primary').classes()).toContain('is-loading')
    await wrapper.get('.el-dialog__headerbtn').trigger('click')
    await settleBody()
    expect(wrapper.vm.testDialogVisible).toBe(false)
    expect(wrapper.get('.el-dialog .el-button--primary').classes()).not.toContain('is-loading')
    pendingMatch.resolve([matchedFaq])
    await vi.waitFor(() => expect(wrapper.get('.el-dialog').isVisible()).toBe(false))
    expect(wrapper.text()).not.toContain('匹配到的答案')
    await openCommonMatch()
    expect(wrapper.get('.el-dialog').isVisible()).toBe(true)
    expect(wrapper.get('.el-dialog textarea').element.value).toBe('')
  })

  it('智能体列表读取失败时禁止匹配，重试后可以选择当前启用智能体', async () => {
    fetchAgents.mockResolvedValueOnce({ list: [active], total: 1 }).mockRejectedValueOnce(new Error('offline'))
    await mountPage()
    await openCommonMatch()
    await settleBody()
    expect(wrapper.get('.el-dialog [role="alert"]').text()).toContain('启用智能体读取失败')
    expect(wrapper.get('.el-dialog .el-button--primary').element.disabled).toBe(true)
    expect(http.post).not.toHaveBeenCalled()
    fetchAgents.mockResolvedValueOnce({ list: [active], total: 1 })
    await wrapper.get('.el-dialog [role="alert"] button').trigger('click')
    await settleBody()
    expect(wrapper.find('.el-dialog [role="alert"]').exists()).toBe(false)
    await runCommonMatch()
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/faqs/match', { msg: '自定义问题', agent_id: 59, top_k: 5 })
  })

  it('区分匹配失败与无命中，不为已提示的请求错误再弹 toast', async () => {
    const errorMessage = vi.spyOn(ElMessage, 'error')
    http.post.mockRejectedValueOnce(markUserReported(new Error('reported'))).mockResolvedValueOnce([])
    await mountPage()
    await openCommonMatch()
    await runCommonMatch()
    expect(wrapper.get('.el-dialog [role="alert"]').text()).toContain('匹配请求失败')
    expect(wrapper.find('.el-dialog .el-empty').exists()).toBe(false)
    expect(errorMessage).not.toHaveBeenCalled()
    await wrapper.get('.el-dialog [role="alert"] button').trigger('click')
    await settleBody()
    expect(wrapper.get('.el-dialog').text()).toContain('无匹配结果')
    expect(wrapper.find('.el-dialog [role="alert"]').exists()).toBe(false)
    expect(errorMessage).not.toHaveBeenCalled()
  })

  it('筛选使用服务端支持的精确参数，分页与刷新重取当前统计', async () => {
    fetchPage.mockResolvedValue({ list: [{ ...original, updated_at: '2026-12-14T02:00:00Z' }], total: 30 })
    await mountPage()
    fetchPage.mockClear()
    fetchStats.mockClear()
    const filterInputs = wrapper.findAllComponents(ElInput).filter(input => input.element.closest('.filter-card'))
    await filterInputs[0].get('input').setValue('配送')
    await filterInputs[0].get('input').trigger('keyup.enter')
    await settle(wrapper)
    expect(fetchPage).toHaveBeenLastCalledWith({ page: 1, page_size: 20, keyword: '配送' })
    await filterInputs[1].get('input').setValue('配送')
    await filterInputs[2].get('input').setValue('shipping')
    const statusSelector = wrapper.findComponent(ElSelect)
    statusSelector.vm.$emit('update:modelValue', false)
    statusSelector.vm.$emit('change', false)
    await settle(wrapper)
    expect(fetchPage).toHaveBeenLastCalledWith({
      page: 1, page_size: 20, keyword: '配送', category: '配送', intent: 'shipping', enabled: false
    })
    expect(wrapper.text()).toContain('本页分类数1')
    expect(wrapper.get('tbody').text()).toContain('2026')
    const pagination = wrapper.findComponent(ElPagination)
    await pagination.get('button.btn-next').trigger('click')
    await settle(wrapper)
    expect(fetchPage).toHaveBeenLastCalledWith(expect.objectContaining({ page: 2, page_size: 20, category: '配送' }))
    await wrapper.get('.header-actions button:first-child').trigger('click')
    await settle(wrapper)
    expect(fetchPage).toHaveBeenLastCalledWith(expect.objectContaining({ page: 2, page_size: 20 }))
    expect(fetchStats).toHaveBeenCalledTimes(1)
  })

  it('列表失败隐藏旧数据，重试只保留最新筛选结果', async () => {
    await mountPage()
    const pending = Promise.withResolvers()
    fetchPage.mockRejectedValueOnce(new Error('offline')).mockReturnValueOnce(pending.promise)
    await wrapper.get('.header-actions button:first-child').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[role="alert"]').text()).toContain('加载 FAQ 列表失败')
    expect(wrapper.find('tbody').exists()).toBe(false)
    await wrapper.get('[role="alert"] button').trigger('click')
    await settleBody()
    pending.resolve({ list: [original], total: 30 })
    await settle(wrapper)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(wrapper.get('tbody').text()).toContain(original.question)
  })
})
