import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { reactive } from 'vue'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import ElementPlus, { ElMessage, ElMessageBox } from 'element-plus'
import Execution from '@/views/workflowOrchestrator/Execution.vue'
import Today from '@/views/followups/Today.vue'
import { markUserReported } from '@/utils/errorReporting'
import i18n from '@/i18n'

const executions = vi.hoisted(() => ({ getExecution: vi.fn(), getNodeExecutions: vi.fn(), stopExecution: vi.fn() }))
const reminders = vi.hoisted(() => ({ today: vi.fn(), pending: vi.fn(), overdue: vi.fn(), cancel: vi.fn(), complete: vi.fn() }))
const route = reactive({ params: { id: '18' } })
const owner = reactive({ userInfo: { id: 9 } })
vi.mock('@/api/workflowOrchestrator.js', () => ({ workflowOrchestratorApi: executions }))
vi.mock('@/api/followup.js', () => ({ followupApi: reminders }))
vi.mock('@/stores/user', () => ({ useUserStore: () => owner }))
vi.mock('vue-router', () => ({ useRoute: () => route, useRouter: () => ({ push: vi.fn() }) }))

enableAutoUnmount(afterEach)
const originalLocale = i18n.global.locale.value
afterEach(() => {
  i18n.global.locale.value = originalLocale
  vi.restoreAllMocks()
})
beforeEach(() => {
  vi.clearAllMocks()
  vi.spyOn(ElMessage, 'info').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  route.params.id = '18'
  owner.userInfo.id = 9
  executions.getExecution.mockImplementation(async id => ({ id, workflow_id: `flow-${id}`, status: 'running' }))
  executions.getNodeExecutions.mockResolvedValue([])
  const reminder = { id: '18', title: '回访', priority: 3, due_at: '2026-12-15T09:15:00', description: '确认排期' }
  reminders.today.mockResolvedValue({ date: '2026-12-15', list: [reminder] })
  reminders.pending.mockResolvedValue({ list: [reminder] })
  reminders.overdue.mockResolvedValue({ list: [reminder] })
})

async function render(component) {
  const wrapper = mount(component, { global: { plugins: [ElementPlus], mocks: { $t: key => key } } })
  await flushPromises()
  return wrapper
}

it('执行详情按节点数组展示进度、零毫秒耗时、输出和错误', async () => {
  executions.getNodeExecutions.mockResolvedValueOnce([
    { execution_id: 18, node_id: 'a', node_name: '进入', duration_ms: 0, status: 'completed', output_data: { count: 3 } },
    { execution_id: 18, node_id: 'b', status: 'failed', error: '步骤失败' },
    { execution_id: 18, node_id: 'c', status: 'skipped' }
  ])
  const page = await render(Execution)
  expect(page.text()).toContain('3 / 3')
  expect(page.get('.node-name').text()).toContain('进入')
  expect(page.get('.node-duration').text()).toBe('0ms')
  expect(page.get('.node-output').text()).toContain('"count": 3')
  expect(page.get('.node-error').text()).toContain('步骤失败')
  expect(page.text()).toContain('已跳过')
})

it('执行切换后忽略迟到节点且读取失败不再展示上一条的状态', async () => {
  const first = Promise.withResolvers()
  executions.getNodeExecutions.mockReturnValueOnce(first.promise)
  const page = await render(Execution)
  route.params.id = '25'
  await flushPromises()
  first.resolve([{ node_id: '旧节点' }])
  await flushPromises()
  expect(page.text()).toContain('flow-25')
  expect(page.text()).not.toContain('旧节点')
  executions.getNodeExecutions.mockRejectedValueOnce(new Error('读取中断'))
  await page.get('.actions-card button:last-child').trigger('click')
  await flushPromises()
  expect(page.text()).not.toContain('flow-25')
  expect(page.text()).toContain('读取中断')
  expect(page.text()).not.toContain('暂无节点执行记录')
})

it('确认停止时切换记录不会停止新执行', async () => {
  const confirmation = Promise.withResolvers()
  vi.spyOn(ElMessageBox, 'confirm').mockReturnValueOnce(confirmation.promise)
  const page = await render(Execution)
  await page.get('.actions-card button').trigger('click')
  expect(ElMessageBox.confirm).toHaveBeenCalledOnce()
  route.params.id = '25'
  await flushPromises()
  confirmation.resolve('confirm')
  await flushPromises()
  expect(executions.stopExecution).not.toHaveBeenCalled()
})

it('三区读取业务日期、描述和到期时间，重复出现的提醒可深链定位', async () => {
  const page = await render(Today)
  expect(page.findAll('.fu-active')).toHaveLength(3)
  expect(page.get('.zone-date').text()).toBe('2026-12-15')
  expect(page.get('.fu-due').text()).toContain('12-15 09:15')
  expect(page.get('.fu-desc').text()).toBe('确认排期')
  expect(page.findAll('#fu-18').length).toBeLessThanOrEqual(1)
  expect(ElMessage.info).not.toHaveBeenCalled()
  expect(reminders.pending).toHaveBeenCalledWith('9', 500)
})

it.each([
  ['zh', '跟进服务未装配', '暂无提醒'],
  ['en', 'enable the follow-up service', 'No reminders']
])('更换登录人时先撤下旧提醒，服务不可用时不显示空列表 (%s)', async (locale, message, emptyLabel) => {
  i18n.global.locale.value = locale
  const page = await render(Today)
  expect(page.text()).toContain('回访')
  reminders.today.mockRejectedValueOnce({ status: 503 })
  owner.userInfo.id = 10
  await flushPromises()
  expect(page.text()).toContain(message)
  expect(page.text()).not.toContain('回访')
  expect(page.text()).not.toContain(emptyLabel)
})

it('新登录人的待办先返回时，旧请求不能重新显示旧提醒', async () => {
  const previous = Promise.withResolvers()
  reminders.today.mockReturnValueOnce(previous.promise)
  const page = await render(Today)
  reminders.today.mockResolvedValueOnce({ list: [{ id: '18', title: '报价复核' }] })
  reminders.pending.mockResolvedValueOnce({ list: [] })
  reminders.overdue.mockResolvedValueOnce({ list: [] })
  owner.userInfo.id = 10
  await flushPromises()
  expect(page.text()).toContain('报价复核')
  previous.resolve({ list: [{ id: '18', title: '旧客户回访' }] })
  await flushPromises()
  expect(page.text()).toContain('报价复核')
  expect(page.text()).not.toContain('回访')
})

it('原提醒的取消确认不能提交到切换后的登录人', async () => {
  const confirmation = Promise.withResolvers()
  vi.spyOn(ElMessageBox, 'confirm').mockReturnValueOnce(confirmation.promise)
  const page = await render(Today)
  await page.get('.fu-actions button:last-child').trigger('click')
  expect(ElMessageBox.confirm).toHaveBeenCalledOnce()
  owner.userInfo.id = 10
  await flushPromises()
  confirmation.resolve('confirm')
  await flushPromises()
  expect(reminders.cancel).not.toHaveBeenCalled()
})

it('取消碰到已处理的提醒时刷新三区，避免重复报错', async () => {
  vi.spyOn(ElMessageBox, 'confirm').mockResolvedValueOnce('confirm')
  reminders.cancel.mockRejectedValueOnce(markUserReported({ status: 409, message: '已处理' }))
  const page = await render(Today)
  reminders.pending.mockResolvedValueOnce({ list: [] })
  reminders.today.mockResolvedValueOnce({ list: [] })
  reminders.overdue.mockResolvedValueOnce({ list: [] })
  await page.get('.fu-actions button:last-child').trigger('click')
  await flushPromises()
  expect(reminders.cancel).toHaveBeenCalledWith('18')
  expect(ElMessage.error).not.toHaveBeenCalled()
  expect(page.text()).not.toContain('回访')
})
