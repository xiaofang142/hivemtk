import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import ElementPlus, { ElDrawer, ElImage, ElPagination, ElRadioGroup, ElTabs } from 'element-plus'
import { Plus } from '@element-plus/icons-vue'
import Flows from '@/views/browserAutomation/ego/Flows.vue'
import Sessions from '@/views/browserAutomation/ego/Sessions.vue'
import Executions from '@/views/browserAutomation/ego/Executions.vue'
import Runner from '@/views/browserAutomation/ego/Runner.vue'
import Assets from '@/views/browserAutomation/ego/Assets.vue'
import AssetAdmin from '@/views/browserAutomation/ego/AssetAdmin.vue'
import Telemetry from '@/views/browserAutomation/ego/Telemetry.vue'
import * as records from '@/api/egolite'
import { settle } from './settle-helper'

vi.mock('@/api/egolite', () => ({
  listEgoFlows: vi.fn(), getEgoFlowCron: vi.fn(),
  listEgoSessions: vi.fn(), getEgoSession: vi.fn(), listEgoSessionRounds: vi.fn(),
  listEgoExecutions: vi.fn(), listEgoEvents: vi.fn(), streamEgoEvents: vi.fn(),
  getEgoRunnerStatus: vi.fn(), listEgoRunnerTokens: vi.fn(), listEgoAssets: vi.fn(),
  listEgoAdminFlows: vi.fn(), listEgoAdminAssets: vi.fn(), getEgoTelemetrySummary: vi.fn()
}))

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  records.listEgoRunnerTokens.mockResolvedValue({ list: [] })
  records.listEgoAdminAssets.mockResolvedValue({ list: [] })
  records.listEgoAdminFlows.mockResolvedValue({ list: [] })
})

const mountRecords = async (view) => {
  const wrapper = mount(view, {
    global: { plugins: [ElementPlus], components: { Plus }, stubs: { EntityLabel: true } }
  })
  await settle(wrapper)
  return wrapper
}

const changePage = async (wrapper, page, section = wrapper) => {
  section.getComponent(ElPagination).vm.$emit('current-change', page)
  await settle(wrapper)
}

describe('个人流程列表', () => {
  it('可以查看第一百条之后的流程，末页消失后回到有效页', async () => {
    records.listEgoFlows.mockResolvedValueOnce({ list: [{ id: 1, name: '首页' }], total: 101 })
      .mockResolvedValueOnce({ list: [{ id: 101, name: '末页' }], total: 101 })
      .mockResolvedValueOnce({ list: [], total: 100 })
      .mockResolvedValueOnce({ list: [{ id: 1, name: '最新首页' }], total: 100 })
    const wrapper = await mountRecords(Flows)
    await changePage(wrapper, 2)
    expect(records.listEgoFlows).toHaveBeenLastCalledWith({ page: 2, page_size: 100 })
    expect(wrapper.text()).toContain('末页')
    await wrapper.get('.toolbar button:nth-child(2)').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('最新首页')
  })

  it('上一个编辑器的迟到字段不会写进新建草稿', async () => {
    const previous = Promise.withResolvers()
    records.listEgoFlows.mockResolvedValue({ list: [{ id: 7, name: '样本甲' }] })
    records.getEgoFlowCron.mockReturnValue(previous.promise)
    const wrapper = await mountRecords(Flows)
    await wrapper.get('tbody tr').trigger('click')
    await settle(wrapper)
    await wrapper.get('.el-dialog__footer button:first-child').trigger('click')
    await settle(wrapper)
    await wrapper.get('.toolbar .el-button--primary').trigger('click')
    previous.resolve({ cron_expr: '旧记录标记' })
    await settle(wrapper)
    expect(wrapper.get('input[placeholder*="cron"]').element.value).toBe('')
  })
})

describe('会话记录', () => {
  it('取消后再次新建会还原空目标和默认轮次', async () => {
    records.listEgoSessions.mockResolvedValue({ list: [], total: 0 })
    const wrapper = await mountRecords(Sessions)
    await wrapper.get('.head .el-button--primary').trigger('click')
    await settle(wrapper)
    await wrapper.get('input[placeholder*="官网"]').setValue('未提交的草稿')
    await wrapper.get('.el-input-number input').setValue('88')
    await wrapper.get('.el-dialog__footer button:first-child').trigger('click')
    await settle(wrapper)
    await wrapper.get('.head .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('input[placeholder*="官网"]').element.value).toBe('')
    expect(wrapper.get('.el-input-number input').element.value).toBe('30')
  })

  it('快速翻页以最后选择为准', async () => {
    const previous = Promise.withResolvers()
    records.listEgoSessions.mockResolvedValueOnce({ list: [], total: 42 })
      .mockReturnValueOnce(previous.promise)
      .mockResolvedValueOnce({ list: [{ id: 41, goal: '第三页' }], total: 42 })
    const wrapper = await mountRecords(Sessions)
    await changePage(wrapper, 2)
    await changePage(wrapper, 3)
    previous.resolve({ list: [{ id: 21, goal: '第二页' }], total: 42 })
    await settle(wrapper)
    expect(wrapper.text()).toContain('第三页')
    expect(wrapper.text()).not.toContain('第二页')
  })

  it('切换详情后，较早请求不能覆盖新抽屉的轮次', async () => {
    const previous = Promise.withResolvers()
    const first = { id: 1, goal: '样本甲' }
    const second = { id: 2, goal: '样本乙' }
    records.listEgoSessions.mockResolvedValue({ list: [first, second], total: 2 })
    records.getEgoSession.mockResolvedValueOnce(first).mockResolvedValueOnce(second)
    records.listEgoSessionRounds.mockReturnValueOnce(previous.promise)
      .mockResolvedValueOnce({ list: [{ round: 1, title: '乙的轮次' }] })
    const wrapper = await mountRecords(Sessions)
    await wrapper.get('tbody tr:first-child button:first-child').trigger('click')
    await settle(wrapper)
    wrapper.getComponent(ElDrawer).vm.$emit('update:modelValue', false)
    await settle(wrapper)
    await wrapper.get('tbody tr:nth-child(2) button:first-child').trigger('click')
    previous.resolve({ list: [{ round: 1, title: '甲的轮次' }] })
    await settle(wrapper)
    expect(wrapper.get('.el-drawer').text()).toContain('乙的轮次')
    expect(wrapper.get('.el-drawer').text()).not.toContain('甲的轮次')
  })
})

describe('执行监控只读状态', () => {
  it('翻页后刷新保留当前页', async () => {
    records.listEgoExecutions.mockResolvedValue({ list: [], total: 130 })
    const wrapper = await mountRecords(Executions)
    await changePage(wrapper, 2)
    await wrapper.get('.toolbar button').trigger('click')
    await settle(wrapper)
    expect(records.listEgoExecutions).toHaveBeenLastCalledWith({ page: 2, page_size: 100 })
  })

  it('关闭详情后，迟到的历史事件不再开启订阅', async () => {
    const history = Promise.withResolvers()
    records.listEgoExecutions.mockResolvedValue({ list: [{ id: 1, state: 'completed' }] })
    records.listEgoEvents.mockReturnValue(history.promise)
    const wrapper = await mountRecords(Executions)
    await wrapper.get('tbody tr').trigger('click')
    await settle(wrapper)
    wrapper.getComponent(ElDrawer).vm.$emit('update:modelValue', false)
    await settle(wrapper)
    history.resolve({ list: [] })
    await settle(wrapper)
    expect(records.streamEgoEvents).not.toHaveBeenCalled()
  })

  it('事件流无结束帧即断开时显示轮询兜底', async () => {
    records.listEgoExecutions.mockResolvedValue({ list: [{ id: 1, state: 'running' }] })
    records.listEgoEvents.mockResolvedValue({ list: [] })
    records.streamEgoEvents.mockReturnValue({ done: Promise.resolve(), abort: vi.fn() })
    const wrapper = await mountRecords(Executions)
    await wrapper.get('tbody tr').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.el-drawer').text()).toContain('轮询兜底')
  })

  it('图文混排时预览第二张图片从当前图片开始', async () => {
    records.listEgoExecutions.mockResolvedValue({ list: [{ id: 2, state: 'completed' }] })
    records.listEgoEvents.mockResolvedValue({ list: [
      { id: 1, type: 'artifact', payload: { summary: '文字' } },
      { id: 2, type: 'snapshot', payload: { url: '/static/first.png' } },
      { id: 3, type: 'artifact', payload: { summary: '说明' } },
      { id: 4, type: 'snapshot', payload: { url: '/static/second.png' } }
    ] })
    records.streamEgoEvents.mockReturnValue({ done: Promise.resolve(), abort: vi.fn() })
    const wrapper = await mountRecords(Executions)
    await wrapper.get('tbody tr').trigger('click')
    await settle(wrapper)
    const preview = wrapper.get('.artifact:nth-child(4)').getComponent(ElImage)
    expect(preview.props('previewSrcList')[preview.props('initialIndex')]).toBe('/static/second.png')
  })
})

describe('刷新失败和空结果', () => {
  it('状态读取失败与当前没有在线设备分开显示，刷新后可恢复', async () => {
    records.getEgoRunnerStatus.mockRejectedValueOnce(new Error('读取失败')).mockResolvedValueOnce({ runners: [] })
    const wrapper = await mountRecords(Runner)
    expect(wrapper.text()).toContain('状态加载失败')
    expect(wrapper.text()).not.toContain('当前没有 ego-runner')
    await wrapper.get('button:first-child').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('当前没有 ego-runner')
  })

  it('资产刷新失败时不展示失效列表或暂无已上架资产', async () => {
    records.listEgoAssets.mockResolvedValueOnce({ list: [{ id: 1, name: '旧资产' }] })
      .mockRejectedValueOnce(new Error('加载失败')).mockResolvedValueOnce({ list: [] })
    const wrapper = await mountRecords(Assets)
    expect(wrapper.text()).toContain('旧资产')
    await wrapper.get('.toolbar button').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('旧资产')
    expect(wrapper.text()).toContain('资产加载失败')
    await wrapper.get('.toolbar button').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('暂无已上架资产')
  })

  it('发布台的待审页与目录页独立翻页，切回待审刷新原页', async () => {
    records.listEgoAdminFlows.mockResolvedValue({ list: [], total: 202 })
    records.listEgoAdminAssets.mockResolvedValue({ list: [], total: 105 })
    const wrapper = await mountRecords(AssetAdmin)
    await changePage(wrapper, 3, wrapper.get('#pane-review'))
    wrapper.getComponent(ElTabs).vm.$emit('update:modelValue', 'list')
    await settle(wrapper)
    await changePage(wrapper, 2, wrapper.get('#pane-list'))
    wrapper.getComponent(ElTabs).vm.$emit('update:modelValue', 'review')
    await settle(wrapper)
    expect(records.listEgoAdminFlows).toHaveBeenLastCalledWith({ page: 3, page_size: 100, status: 'submitted' })
    expect(records.listEgoAdminAssets).toHaveBeenLastCalledWith({ page: 2, page_size: 100 })
  })
})

describe('遥测窗口', () => {
  const summary = { buckets: [{ kind: 'sync', count: 70, success_pct: 90, p95_ms: 777 }], total: 70, truncated: true }
  const changeWindow = async (wrapper, hours) => {
    const group = wrapper.getComponent(ElRadioGroup)
    group.vm.$emit('update:modelValue', hours)
    group.vm.$emit('change', hours)
    await settle(wrapper)
  }

  it('较慢的七天请求不能替换三十天的读数与截断提示', async () => {
    const previous = Promise.withResolvers()
    records.getEgoTelemetrySummary.mockResolvedValueOnce({ buckets: [] })
      .mockReturnValueOnce(previous.promise).mockResolvedValueOnce(summary)
    const wrapper = await mountRecords(Telemetry)
    await changeWindow(wrapper, 168)
    await changeWindow(wrapper, 720)
    previous.resolve({ buckets: [], total: 0, truncated: false })
    await settle(wrapper)
    expect(wrapper.text()).toContain('777 ms')
    expect(wrapper.text()).toContain('前 70 条')
  })

  it('窗口查询失败清除先前读数，刷新恢复空态', async () => {
    records.getEgoTelemetrySummary.mockResolvedValueOnce(summary)
      .mockRejectedValueOnce(new Error('加载失败')).mockResolvedValueOnce({ buckets: [] })
    const wrapper = await mountRecords(Telemetry)
    await changeWindow(wrapper, 1)
    expect(wrapper.text()).not.toContain('777 ms')
    expect(wrapper.text()).not.toContain('前 70 条')
    expect(wrapper.text()).toContain('遥测加载失败')
    expect(wrapper.text()).not.toContain('窗口内暂无样本')
    await wrapper.get('.toolbar button').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('窗口内暂无样本')
  })
})
