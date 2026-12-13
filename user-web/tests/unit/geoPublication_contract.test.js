import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage, ElSelect, ElTable } from 'element-plus'
import { settle } from './settle-helper'
import PlatformPublish from '@/views/geo/PlatformPublish.vue'
import WorkflowEditor from '@/views/geo/WorkflowEditor.vue'

const platform = vi.hoisted(() => ({
  listPlatforms: vi.fn(), listPlatformAccounts: vi.fn(), savePlatformAccount: vi.fn(),
  publishToPlatform: vi.fn(), listPlatformPublishRecords: vi.fn()
}))
const workflow = vi.hoisted(() => ({
  listWorkflows: vi.fn(), saveWorkflow: vi.fn(), updateWorkflow: vi.fn(), deleteWorkflow: vi.fn(),
  runWorkflow: vi.fn(), listWorkflowExecutions: vi.fn()
}))
vi.mock('@/api/geoPlatform.js', () => platform)
vi.mock('@/api/geoEntity.js', () => workflow)
vi.mock('@/api/geo.js', () => ({ geoApi: { getArticleList: async () => ({ list: [
  { id: 'first', title: '第一篇' }, { id: 'chosen', title: '第二篇' }
] }) } }))

let wrapper
const button = label => wrapper.findAll('button').find(candidate => candidate.text() === label)
const open = async component => {
  wrapper = mount(component, { global: { plugins: [ElementPlus] } })
  await settle(wrapper)
}

beforeEach(() => {
  vi.resetAllMocks()
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
})
afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
})

describe('GEO explicit publication', () => {
  beforeEach(async () => {
    platform.listPlatforms.mockResolvedValue([
      { name: 'wordpress', display_name: 'WordPress', capability: 'real_api' },
      { name: 'webhook', display_name: 'Webhook', capability: 'real_api' }
    ])
    platform.listPlatformAccounts.mockResolvedValue([{ platform: 'wordpress', has_credentials: true }])
    platform.listPlatformPublishRecords.mockResolvedValue({ list: [{ id: 'old', platform: 'history', status: 'copied' }] })
    await open(PlatformPublish)
  })

  async function publishSelected(targets) {
    const [article, platforms] = wrapper.findAllComponents(ElSelect)
    article.vm.$emit('update:modelValue', 'chosen')
    platforms.vm.$emit('update:modelValue', targets)
    await wrapper.vm.$nextTick()
    await button('执行发布').trigger('click')
    await settle(wrapper)
  }

  it('never publishes the first article through an account test', async () => {
    await button('测试发布')?.trigger('click')
    expect(platform.publishToPlatform).not.toHaveBeenCalled()
    expect(button('执行发布').element.disabled).toBe(true)
    expect(wrapper.text()).not.toContain('今日发布次数')
    expect(wrapper.text()).not.toContain('待发布文章')
  })

  it('keeps the current links and per-platform errors separate from historical rows', async () => {
    platform.publishToPlatform.mockResolvedValueOnce({ id: 'new', status: 'copied', published_url: 'https://example.org/post' })
      .mockRejectedValueOnce(new Error('接收失败'))
    await publishSelected(['wordpress', 'webhook'])
    expect(platform.publishToPlatform.mock.calls.map(call => call.slice(0, 2))).toEqual([['chosen', 'wordpress'], ['chosen', 'webhook']])
    const [, results, history] = wrapper.findAllComponents(ElTable)
    expect(results.props('data')).toMatchObject([
      { platform: 'wordpress', url: 'https://example.org/post' }, { platform: 'webhook', status: 'failed', message: '接收失败' }
    ])
    expect(history.props('data')[0].id).toBe('old')
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(ElMessage.warning).toHaveBeenCalled()
  })

  it('keeps the selected article history when an earlier response arrives late', async () => {
    let finish
    platform.listPlatformPublishRecords.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
      .mockResolvedValueOnce({ list: [{ id: 'chosen-record', article_id: 'chosen' }] })
    const article = wrapper.getComponent(ElSelect)
    article.vm.$emit('update:modelValue', 'first')
    await wrapper.vm.$nextTick()
    article.vm.$emit('update:modelValue', 'chosen')
    await settle(wrapper)
    expect(platform.listPlatformPublishRecords).toHaveBeenLastCalledWith('chosen')
    finish({ list: [{ id: 'first-record', article_id: 'first' }] })
    await settle(wrapper)
    expect(wrapper.findAllComponents(ElTable).at(-1).props('data')).toEqual([{ id: 'chosen-record', article_id: 'chosen' }])
  })

  it.each([new Error('离线'), { id: 'job', status: 'failed' }, {}, { id: 'job', status: 'pending' }])('does not confirm a failed or unverified publication (%j)', async result => {
    if (result instanceof Error) platform.publishToPlatform.mockRejectedValue(result)
    else platform.publishToPlatform.mockResolvedValue(result)
    await publishSelected(['wordpress'])
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(ElMessage.error.mock.calls.length + ElMessage.warning.mock.calls.length).toBe(1)
  })

  it('locks both selections until all requested publications finish', async () => {
    let finish
    platform.publishToPlatform.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
      .mockResolvedValueOnce({ id: 'two', status: 'copied' })
    await publishSelected(['wordpress', 'webhook'])
    const [article, targets] = wrapper.findAllComponents(ElSelect)
    expect(article.props('disabled')).toBe(true)
    expect(targets.props('disabled')).toBe(true)
    finish({ id: 'one', status: 'copied' })
    await settle(wrapper)
    expect(ElMessage.success).toHaveBeenCalledOnce()
    expect(targets.props('disabled')).toBe(false)
  })
})

describe('GEO saved workflow execution', () => {
  const saved = {
    id: 'flow', name: '质量检查', enabled: true, schedule: '0 9 * * *', conditions: { channel: 'site' },
    steps: [{ name: '入口', type: 'trigger' }]
  }
  beforeEach(() => {
    workflow.listWorkflows.mockResolvedValue({ list: [saved, { ...saved, id: 'other', name: '其他流程' }] })
    workflow.listWorkflowExecutions.mockResolvedValue({ list: [] })
    workflow.updateWorkflow.mockResolvedValue(saved)
    workflow.runWorkflow.mockResolvedValue({ id: 'job', workflow_id: 'flow', status: 'success' })
  })

  it.each([new Error('写入失败'), {}, { id: 'other' }])('blocks running old steps without a matching save (%j)', async response => {
    if (response instanceof Error) workflow.updateWorkflow.mockRejectedValue(response)
    else workflow.updateWorkflow.mockResolvedValue(response)
    await open(WorkflowEditor)
    await wrapper.get('input[placeholder="步骤名称"]').setValue('修改后')
    await button('Run Now').trigger('click')
    await settle(wrapper)
    expect(workflow.runWorkflow).not.toHaveBeenCalled()
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(wrapper.get('input[placeholder="步骤名称"]').element.value).toBe('修改后')
  })

  it('retains the stored schedule, enabled state and conditions when editing', async () => {
    await open(WorkflowEditor)
    await button('保存').trigger('click')
    await settle(wrapper)
    expect(workflow.updateWorkflow).toHaveBeenCalledWith('flow', {
      name: saved.name, steps: saved.steps, enabled: true, schedule: saved.schedule, conditions: saved.conditions
    })
  })

  it('displays and preserves the effective score for a legacy zero threshold', async () => {
    workflow.listWorkflows.mockResolvedValue([{ ...saved, steps: [{ type: 'content_score', min_score: 0 }] }])
    await open(WorkflowEditor)
    expect(wrapper.get('.el-input-number input').element.value).toBe('70')
    await button('保存').trigger('click')
    await settle(wrapper)
    expect(workflow.updateWorkflow.mock.calls[0][1].steps[0].min_score).toBe(70)
  })

  it('reports failed executions even when the HTTP request succeeds', async () => {
    workflow.runWorkflow.mockResolvedValue({ id: 'job', workflow_id: 'flow', status: 'failed', error: '未达到最低分', result: [
      { step_name: '质量评分', status: 'failed', error: '分数为 55' }
    ] })
    await open(WorkflowEditor)
    await button('Run Now').trigger('click')
    await settle(wrapper)
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('未达到最低分'))
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('分数为 55')
  })

  it('locks a save and run pair to one workflow until completion', async () => {
    let finish
    workflow.updateWorkflow.mockReturnValue(new Promise(resolve => { finish = resolve }))
    await open(WorkflowEditor)
    await button('Run Now').trigger('click')
    await button('Run Now').trigger('click')
    await wrapper.findAll('.workflow-item')[1].trigger('click')
    expect(workflow.updateWorkflow).toHaveBeenCalledOnce()
    expect(wrapper.get('input[placeholder="工作流名称"]').element.value).toBe(saved.name)
    finish(saved)
    await settle(wrapper)
    expect(workflow.runWorkflow).toHaveBeenCalledExactlyOnceWith('flow')
    expect(ElMessage.success).toHaveBeenCalledWith(expect.stringContaining('执行成功'))
  })

  it('ignores a delayed execution list after switching to a new draft', async () => {
    let finish
    workflow.listWorkflowExecutions.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await open(WorkflowEditor)
    await button('新建').trigger('click')
    finish({ list: [{ id: 'previous', status: 'success' }] })
    await settle(wrapper)
    expect(wrapper.getComponent(ElTable).props('data')).toEqual([])
  })
})
