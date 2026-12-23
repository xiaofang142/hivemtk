import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { h } from 'vue'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import ElementPlus, { ElMessage, ElMessageBox, ElOption, ElSelect } from 'element-plus'
import routes from '@/router/modules/workflowOrchestrator'
import { settle } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))

const versionsPath = '/api/workflows/versions'
const executePath = '/api/workflows/execute'
const listPath = '/workflow-orchestrator/list'
const editorPath = '/workflow-orchestrator/editor/orders'
const executionPath = '/workflow-orchestrator/execution/96'
let wrapper, router, draft, published, versions, pageRows, execution, nodes

function workflowVersion(id, version, status, label) {
  return {
    id, workflow_id: 'orders', version, status, revision: 4,
    name: `订单 ${version}`, description: '订单流程', changelog: '保留变更记录',
    definition: { nodes: [{ id: 'start', type: 'trigger', label, config: {} }], edges: [] }
  }
}

beforeEach(() => {
  vi.resetAllMocks()
  vi.spyOn(ElMessageBox, 'confirm').mockResolvedValue('confirm')
  vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  draft = workflowVersion(11, 1, 'draft', '草稿入口')
  published = workflowVersion(22, 2, 'published', '已发布入口')
  versions = [published, draft]
  pageRows = [draft, published]
  execution = { id: 96, workflow_id: 'orders', version: 2, status: 'running' }
  nodes = []
  http.get.mockImplementation(async (url, params) => {
    if (url === versionsPath) return structuredClone(params.workflow_id ? versions : { list: pageRows, total: pageRows.length })
    if (url === '/api/workflows/executions/96') return execution
    if (url === '/api/workflows/executions/96/nodes') return nodes
    const version = versions.find(item => url === `${versionsPath}/${item.id}`)
    if (version) return structuredClone(version)
    throw new Error(`未预期的 GET ${url}`)
  })
  http.put.mockImplementation(async (url, payload) => {
    if (url !== `${versionsPath}/11`) throw new Error(`未预期的 PUT ${url}`)
    if (payload.expected_revision !== draft.revision || draft.status !== 'draft') {
      throw Object.assign(new Error('草稿已变更'), { status: 409, bizCode: 'WORKFLOW_STATE_CONFLICT_8301' })
    }
    const { expected_revision: _expectedRevision, ...changes } = payload
    Object.assign(draft, changes)
    draft.revision++
    return null
  })
  http.post.mockImplementation(async (url, payload) => {
    if (url === `${versionsPath}/11/publish`) {
      if (payload?.expected_revision !== draft.revision || draft.status !== 'draft') {
        throw Object.assign(new Error('草稿已变更'), { status: 409, bizCode: 'WORKFLOW_STATE_CONFLICT_8301' })
      }
      draft.status = 'published'
      draft.revision++
      return null
    }
    if (url === versionsPath) {
      const created = { ...payload, id: 73, version: 3, status: 'draft', revision: 0 }
      versions.unshift(created)
      return structuredClone(created)
    }
    if (url === executePath) return execution
    throw new Error(`未预期的 POST ${url}`)
  })
})

afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
})

async function openPage(path) {
  router = createRouter({ history: createMemoryHistory(), routes })
  await router.push(path)
  wrapper = mount({ render: () => h(RouterView, { key: router.currentRoute.value.fullPath }) }, {
    global: { plugins: [router, ElementPlus], mocks: { $t: key => key } }
  })
  await settle(wrapper)
}

function button(label, scope = wrapper) {
  return scope.findAll('button').find(item => item.text() === label)
}

async function openDraft() {
  versions = [draft]
  await openPage(`${editorPath}?version_id=11`)
  await wrapper.get('.node-box').trigger('click')
}

async function openExecutionDialog() {
  pageRows = [published]
  await openPage(listPath)
  await button('执行', wrapper.get('.el-table__row')).trigger('click')
  await settle(wrapper)
}

describe('工作流版本与画布', () => {
  it('单击和双击连线只打开属性，修改的标签随草稿一起保存', async () => {
    draft.definition.nodes.push({ id: 'review', type: 'action', x: 330, y: 100 })
    draft.definition.edges.push({ source: 'start', target: 'review', label: '继续' })
    await openDraft()
    const edge = wrapper.get('.edge-path')
    await edge.trigger('click')
    expect(wrapper.get('.edge-label').text()).toBe('继续')
    await edge.trigger('click')
    await edge.trigger('dblclick')
    await wrapper.get('.properties input').setValue('确认')
    await button('保存').trigger('click')
    await settle(wrapper)
    expect(draft.definition.edges).toEqual([{ source: 'start', target: 'review', label: '确认' }])
  })

  it('键盘选择后只有明确删除才移除选中连线', async () => {
    draft.definition.nodes.push({ id: 'review', type: 'action' }, { id: 'end', type: 'action' })
    draft.definition.edges.push({ source: 'start', target: 'review', label: '继续' }, { source: 'start', target: 'end', label: '完成' })
    await openDraft()
    await wrapper.get('.edge-path').trigger('keydown.enter')
    expect(wrapper.findAll('.edge-path')).toHaveLength(2)
    await button('删除连线', wrapper.get('.properties')).trigger('click')
    expect(wrapper.findAll('.edge-label').map(label => label.text())).toEqual(['完成'])
    expect(button('删除连线', wrapper.get('.properties'))).toBeUndefined()
  })

  it('指针被起点捕获时按松开位置命中目标节点，取消后不新增连线', async () => {
    draft.definition.nodes.push({ id: 'review', type: 'action', x: 330, y: 100 })
    await openDraft()
    const handle = wrapper.get('.handle-out')
    const targetLabel = wrapper.findAll('.node-label')[1].element
    const hitTest = Object.getOwnPropertyDescriptor(document, 'elementFromPoint')
    Object.defineProperty(document, 'elementFromPoint', { configurable: true, value: (x, y) => x === 344 && y === 132 ? targetLabel : null })
    try {
      await handle.trigger('pointerdown', { pointerId: 3 })
      await handle.trigger('pointercancel', { pointerId: 3 })
      expect(wrapper.find('.temp-edge').exists()).toBe(false)
      await handle.trigger('pointerdown', { pointerId: 4 })
      handle.element.dispatchEvent(new PointerEvent('pointerup', { bubbles: true, pointerId: 4, clientX: 344, clientY: 132 }))
      await button('保存').trigger('click')
      await settle(wrapper)
      expect(draft.definition.edges).toEqual([{ source: 'start', target: 'review', label: '' }])
    } finally {
      if (hitTest) Object.defineProperty(document, 'elementFromPoint', hitTest)
      else delete document.elementFromPoint
    }
  })

  it('列表按版本主键打开指定草稿，保存后仍编辑同一版本并保留变更记录', async () => {
    await openPage(listPath)
    await button('编辑', wrapper.get('.el-table__row')).trigger('click')
    await vi.waitFor(() => expect(router.currentRoute.value.path).toBe(editorPath))
    await settle(wrapper)
    expect(router.currentRoute.value.query.version_id).toBe('11')
    expect(wrapper.get('.node-label').text()).toBe('草稿入口')
    await wrapper.get('.node-box').trigger('click')
    await wrapper.get('.properties input').setValue('更新入口')
    await button('保存').trigger('click')
    await settle(wrapper)
    expect(http.put).toHaveBeenCalledExactlyOnceWith(`${versionsPath}/11`, expect.objectContaining({ changelog: '保留变更记录' }), { _silent: true })
    expect(wrapper.get('.node-label').text()).toBe('更新入口')
  })

  it('显式指定的版本已消失时不代选其他版本', async () => {
    await openPage(`${editorPath}?version_id=404`)
    expect(wrapper.find('.node-box').exists()).toBe(false)
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('版本不存在'))
    expect(button('保存')?.element.disabled ?? true).toBe(true)
  })

  it('确认发布后先保存当前配置，保存完成前不能发布，成功后仍显示该版本', async () => {
    await openDraft()
    await wrapper.get('.properties textarea').setValue('{"source":"manual"}')
    const update = Promise.withResolvers()
    http.put.mockImplementationOnce(async (_url, payload) => {
      await update.promise
      Object.assign(draft, payload)
      draft.revision++
    })
    await button('发布此版本').trigger('click')
    await settle(wrapper)
    expect(http.post).not.toHaveBeenCalled()
    expect(http.put).toHaveBeenCalledExactlyOnceWith(`${versionsPath}/11`, expect.objectContaining({
      definition: { nodes: [expect.objectContaining({ config: { source: 'manual' } })], edges: [] },
      changelog: draft.changelog
    }), { _silent: true })
    versions.unshift(published)
    update.resolve()
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledExactlyOnceWith(`${versionsPath}/11/publish`, { expected_revision: 5 }, { _silent: true })
    expect(wrapper.get('.node-label').text()).toBe('草稿入口')
    expect(button('发布此版本')).toBeUndefined()
  })

  it('配置 JSON 无效时阻止发布，保留原文供修正', async () => {
    await openDraft()
    await wrapper.get('.properties textarea').setValue('{bad')
    await button('发布此版本').trigger('click')
    await settle(wrapper)
    expect(http.post).not.toHaveBeenCalled()
    expect(http.put).not.toHaveBeenCalled()
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('JSON'))
    expect(wrapper.get('.properties textarea').element.value).toBe('{bad')
  })

  it('草稿更新失败时不发布旧定义，也不回读覆盖未保存的输入', async () => {
    await openDraft()
    await wrapper.get('.properties input').setValue('待重试')
    http.put.mockRejectedValueOnce(new Error('写入失败'))
    await button('发布此版本').trigger('click')
    await settle(wrapper)
    expect(http.post).not.toHaveBeenCalled()
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('写入失败'))
    expect(wrapper.get('.node-label').text()).toBe('待重试')
  })

  it('每次保存都携带已读取的修订号，连续保存使用上次成功后的修订号', async () => {
    await openDraft()
    await wrapper.get('.properties input').setValue('第一稿')
    await button('保存').trigger('click')
    await settle(wrapper)
    await wrapper.get('.properties input').setValue('第二稿')
    await button('保存').trigger('click')
    await settle(wrapper)
    expect(http.put.mock.calls.map(([, payload]) => payload.expected_revision)).toEqual([4, 5])
  })

  it('初始修订0合法，空成功响应后以本次保存的1发布', async () => {
    draft.revision = 0
    await openDraft()
    await wrapper.get('.properties input').setValue('初版内容')
    await button('发布此版本').trigger('click')
    await settle(wrapper)
    expect(http.put.mock.calls[0][1].expected_revision).toBe(0)
    expect(http.post).toHaveBeenCalledExactlyOnceWith(`${versionsPath}/11/publish`, { expected_revision: 1 }, { _silent: true })
    expect(draft.revision).toBe(2)
    expect(draft.status).toBe('published')
  })

  it.each([undefined, null, -1, '0', 1.5])('修订号%s无效时不把缺失值当0保存或发布，保留编辑', async revision => {
    draft.revision = revision
    await openDraft()
    await wrapper.get('.properties input').setValue('缺少可信修订号的稿件')
    await button('保存').trigger('click')
    await settle(wrapper)
    await button('发布此版本').trigger('click')
    await settle(wrapper)
    expect(http.put).not.toHaveBeenCalled()
    expect(http.post).not.toHaveBeenCalled()
    expect(wrapper.get('.node-label').text()).toBe('缺少可信修订号的稿件')
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('修订号无效'))
  })

  it('未修改画布直接发布也携带当前修订号，不以预检代替原子比较', async () => {
    await openDraft()
    await button('发布此版本').trigger('click')
    await settle(wrapper)
    expect(http.put).not.toHaveBeenCalled()
    expect(http.post).toHaveBeenCalledExactlyOnceWith(`${versionsPath}/11/publish`, { expected_revision: 4 }, { _silent: true })
  })

  it('保存原子比较返回409时不发布、不重试，保留本地画布与离开保护', async () => {
    await openDraft()
    await wrapper.get('.properties input').setValue('冲突时保留的本地稿')
    http.put.mockImplementationOnce(async (_url, payload) => {
      draft.revision = 5
      if (payload.expected_revision !== draft.revision) {
        throw Object.assign(new Error('草稿已变更'), { status: 409, bizCode: 'WORKFLOW_STATE_CONFLICT_8301' })
      }
      throw new Error('不应覆盖并发稿件')
    })
    await button('发布此版本').trigger('click')
    await settle(wrapper)
    expect(http.put).toHaveBeenCalledTimes(1)
    expect(http.put.mock.calls[0][1]).toEqual(expect.objectContaining({ expected_revision: 4 }))
    expect(http.post).not.toHaveBeenCalled()
    expect(wrapper.get('.node-label').text()).toBe('冲突时保留的本地稿')
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(button('保存为新版本').element.disabled).toBe(false)
    const unload = new Event('beforeunload', { cancelable: true })
    window.dispatchEvent(unload)
    expect(unload.defaultPrevented).toBe(true)
  })

  it('保存后的发布原子比较返回409时不重新保存或重试发布，保留当前画布供另存', async () => {
    await openDraft()
    await wrapper.get('.properties input').setValue('我确认的稿件')
    http.post.mockImplementationOnce(async (_url, payload) => {
      draft.revision = 6
      draft.definition.nodes[0].label = '并发的新稿件'
      if (payload.expected_revision !== draft.revision) {
        throw Object.assign(new Error('草稿已变更'), { status: 409, bizCode: 'WORKFLOW_STATE_CONFLICT_8301' })
      }
      throw new Error('不应发布并发稿件')
    })
    await button('发布此版本').trigger('click')
    await settle(wrapper)
    expect(http.put).toHaveBeenCalledTimes(1)
    expect(http.post).toHaveBeenCalledExactlyOnceWith(`${versionsPath}/11/publish`, { expected_revision: 5 }, { _silent: true })
    expect(wrapper.get('.node-label').text()).toBe('我确认的稿件')
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(button('保存为新版本').element.disabled).toBe(false)
    const unload = new Event('beforeunload', { cancelable: true })
    window.dispatchEvent(unload)
    expect(unload.defaultPrevented).toBe(true)
  })

  it('列表发布也传行修订号，最后预检后的并发修改以409终止发布', async () => {
    await openPage(listPath)
    http.post.mockRejectedValueOnce(Object.assign(new Error('草稿已变更'), { status: 409 }))
    await button('发布', wrapper.get('.el-table__row')).trigger('click')
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledExactlyOnceWith(`${versionsPath}/11/publish`, { expected_revision: 4 }, undefined)
    expect(draft.status).toBe('draft')
    expect(ElMessage.success).not.toHaveBeenCalled()
  })

  it('列表发布初始修订0时保留显式0请求体', async () => {
    draft.revision = 0
    await openPage(listPath)
    await button('发布', wrapper.get('.el-table__row')).trigger('click')
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledExactlyOnceWith(`${versionsPath}/11/publish`, { expected_revision: 0 }, undefined)
    expect(draft.status).toBe('published')
  })

  it('服务端草稿修订已变化时拒绝覆盖或发布，当前画布仍可另存', async () => {
    await openDraft()
    await wrapper.get('.properties input').setValue('本地修改')
    draft.revision++
    await button('发布此版本').trigger('click')
    await settle(wrapper)
    expect(http.put).not.toHaveBeenCalled()
    expect(http.post).not.toHaveBeenCalled()
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('已变更'))
    expect(wrapper.get('.node-label').text()).toBe('本地修改')
    expect(button('保存为新版本').element.disabled).toBe(false)
  })

  it('发布确认取消时不保存也不发布，刷新前提示尚未保存', async () => {
    await openDraft()
    await wrapper.get('.properties input').setValue('保留修改')
    ElMessageBox.confirm.mockRejectedValueOnce('cancel')
    await button('发布此版本').trigger('click')
    await settle(wrapper)
    expect(http.post).not.toHaveBeenCalled()
    expect(http.put).not.toHaveBeenCalled()
    expect(ElMessage.error).not.toHaveBeenCalled()
    const unload = new Event('beforeunload', { cancelable: true })
    window.dispatchEvent(unload)
    expect(unload.defaultPrevented).toBe(true)
  })

  it('保存与发布之间发生并发改稿时终止发布', async () => {
    await openDraft()
    await wrapper.get('.properties input').setValue('本地稿')
    http.put.mockImplementationOnce(async () => { draft.revision += 2 })
    await button('发布此版本').trigger('click')
    await settle(wrapper)
    expect(http.put).toHaveBeenCalledTimes(1)
    expect(http.post).not.toHaveBeenCalled()
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('已变更'))
    expect(wrapper.get('.node-label').text()).toBe('本地稿')
  })

  it('发布失败回读服务端状态时不覆盖当前画布', async () => {
    await openDraft()
    await wrapper.get('.properties input').setValue('我的修改')
    http.post.mockImplementationOnce(async () => {
      draft.status = 'published'
      draft.definition.nodes[0].label = '其他人的稿件'
      throw new Error('响应丢失')
    })
    await button('发布此版本').trigger('click')
    await settle(wrapper)
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('响应丢失'))
    expect(wrapper.get('.node-label').text()).toBe('我的修改')
    expect(button('发布此版本')).toBeUndefined()
  })

  it('列表确认发布前已被改稿时不发布旧行指向的新内容', async () => {
    await openPage(listPath)
    draft.revision++
    await button('发布', wrapper.get('.el-table__row')).trigger('click')
    await settle(wrapper)
    expect(http.post).not.toHaveBeenCalled()
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('已变更'))
  })

  it('取消切换和离开时保留草稿，明确放弃后才加载所选版本', async () => {
    await openPage(`${editorPath}?version_id=22`)
    await wrapper.get('.node-box').trigger('click')
    await wrapper.get('.properties input').setValue('未保存的副本')
    const draftOption = () => wrapper.getComponent(ElSelect).findAllComponents(ElOption).find(option => option.props('label').includes('草稿'))
    ElMessageBox.confirm.mockRejectedValueOnce('cancel').mockRejectedValueOnce('close')
    await draftOption().trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.node-label').text()).toBe('未保存的副本')
    await router.push(listPath)
    expect(router.currentRoute.value.path).toBe(editorPath)
    await draftOption().trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.query.version_id).toBe('11')
    expect(wrapper.get('.node-label').text()).toBe('草稿入口')
  })

  it('已发布版本仅允许另存，使用服务端创建结果选中新草稿', async () => {
    await openPage(`${editorPath}?version_id=22`)
    expect(button('保存')?.element.disabled ?? true).toBe(true)
    await wrapper.get('.node-box').trigger('click')
    await wrapper.get('.properties input').setValue('新入口')
    await button('保存为新版本').trigger('click')
    await settle(wrapper)
    expect(http.put).not.toHaveBeenCalled()
    expect(router.currentRoute.value.query.version_id).toBe('73')
    expect(wrapper.get('.node-label').text()).toBe('新入口')
    expect(button('发布此版本')).toBeDefined()
  })
})

describe('工作流执行目标', () => {
  it('草稿和归档行不提供执行入口', async () => {
    pageRows = [draft, { ...published, status: 'archived' }]
    await openPage(listPath)
    expect(button('执行', wrapper.get('.el-table'))).toBeUndefined()
  })

  it('分页外存在更高已发布版本时明确指出实际目标并阻止从旧行执行', async () => {
    versions.push(workflowVersion(100, 12, 'published', '新版入口'))
    await openExecutionDialog()
    expect(http.get).toHaveBeenCalledWith(versionsPath, { workflow_id: 'orders' })
    expect(ElMessage.warning).toHaveBeenCalledWith(expect.stringMatching(/最新已发布.*12/))
    expect(wrapper.find('.el-dialog__footer button.el-button--primary').exists()).toBe(false)
    expect(http.post).not.toHaveBeenCalled()
  })

  it('明确展示最新已发布目标，只提交工作流和对象参数，按实际返回的执行 ID 跳转', async () => {
    versions.unshift(workflowVersion(99, 8, 'draft', '未发布'))
    await openExecutionDialog()
    expect(wrapper.get('.el-dialog__body').text()).toMatch(/最新已发布.*2/)
    await wrapper.get('.el-dialog textarea').setValue('{"order_id":7}')
    await wrapper.get('.el-dialog__footer button.el-button--primary').trigger('click')
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledExactlyOnceWith(executePath, { workflow_id: 'orders', trigger_payload: { order_id: 7 } })
    await vi.waitFor(() => expect(router.currentRoute.value.path).toBe(executionPath))
  })

  it('提交前最新版本变化时不触发，保留已填写参数并说明新目标', async () => {
    await openExecutionDialog()
    await wrapper.get('.el-dialog textarea').setValue('{"order_id":7}')
    versions.unshift(workflowVersion(33, 3, 'published', '新入口'))
    await wrapper.get('.el-dialog__footer button.el-button--primary').trigger('click')
    await settle(wrapper)
    expect(http.post).not.toHaveBeenCalled()
    expect(ElMessage.warning).toHaveBeenCalledWith(expect.stringMatching(/最新已发布.*3/))
    expect(wrapper.get('.el-dialog textarea').element.value).toBe('{"order_id":7}')
  })

  it('拒绝非对象触发参数', async () => {
    await openExecutionDialog()
    await wrapper.get('.el-dialog textarea').setValue('[]')
    await wrapper.get('.el-dialog__footer button.el-button--primary').trigger('click')
    await settle(wrapper)
    expect(http.post).not.toHaveBeenCalled()
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('JSON 对象'))
  })

  it('服务端受理时版本再次变化，按实际版本告知并进入已创建的执行详情', async () => {
    await openExecutionDialog()
    execution.version = 9
    await wrapper.get('.el-dialog__footer button.el-button--primary').trigger('click')
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(ElMessage.warning).toHaveBeenCalledWith(expect.stringMatching(/实际.*9/))
    await vi.waitFor(() => expect(router.currentRoute.value.path).toBe(executionPath))
  })
})

describe('执行详情的节点记录', () => {
  it('直接读取数组，跳过和失败计入已结束记录，等待中的执行不能停止', async () => {
    execution.status = 'waiting'
    nodes = [
      { id: 1, execution_id: 96, node_id: 'start', status: 'completed', duration_ms: 0 },
      { id: 2, execution_id: 96, node_id: 'choice', status: 'skipped' },
      { id: 3, execution_id: 96, node_id: 'job', status: 'failed', error: '节点失败原因' },
      { id: 4, execution_id: 96, node_id: 'job', status: 'running' }
    ]
    await openPage(executionPath)
    expect(wrapper.get('.overview-row').text()).toContain('3 / 4')
    expect(wrapper.get('.el-progress').attributes('aria-valuenow')).toBe('75')
    expect(wrapper.get('.overview-row').text()).toContain('等待中')
    expect(button('停止执行').element.disabled).toBe(true)
    expect(wrapper.get('.timeline-card').text()).toContain('已跳过')
    expect(wrapper.get('.node-error').text()).toBe('节点失败原因')
    expect(wrapper.get('.node-duration').text()).toBe('0ms')
  })

  it('兼容列表包装和旧错误字段，优先展示节点 error', async () => {
    nodes = { list: [{ id: 1, execution_id: 96, node_id: 'job', status: 'failed', error: '实际错误', error_message: '旧字段' }] }
    await openPage(executionPath)
    expect(wrapper.get('.node-error').text()).toBe('实际错误')
    nodes = { data: [{ id: 1, execution_id: 96, node_id: 'job', status: 'failed', error_message: '旧字段' }] }
    await button('刷新').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.node-error').text()).toBe('旧字段')
  })

  it('节点明确属于另一执行时拒绝显示且禁止停止', async () => {
    nodes = [{ id: 1, execution_id: 97, node_id: '其他执行节点', status: 'running' }]
    await openPage(executionPath)
    expect(wrapper.get('.el-alert').text()).toContain('执行记录与节点不匹配')
    expect(wrapper.find('.timeline-card').exists()).toBe(false)
    expect(button('停止执行').element.disabled).toBe(true)
  })

  it('刷新期间迟到的旧结果不覆盖已刷新的执行记录', async () => {
    await openPage(executionPath)
    const pending = Promise.withResolvers()
    http.get.mockImplementationOnce(() => pending.promise)
    await button('刷新').trigger('click')
    await settle(wrapper)
    execution = { ...execution, status: 'completed' }
    await button('刷新').trigger('click')
    await settle(wrapper)
    pending.resolve({ ...execution, status: 'running' })
    await settle(wrapper)
    expect(wrapper.get('.overview-row').text()).toContain('已完成')
    expect(button('停止执行').element.disabled).toBe(true)
  })

  it('停止确认期间重复点击只发一个停止请求', async () => {
    const confirmation = Promise.withResolvers()
    ElMessageBox.confirm.mockReturnValueOnce(confirmation.promise)
    http.post.mockResolvedValue(null)
    await openPage(executionPath)
    await button('停止执行').trigger('click')
    await button('停止执行').trigger('click')
    expect(http.post).not.toHaveBeenCalled()
    confirmation.resolve('confirm')
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/workflows/executions/96/stop')
  })
})
