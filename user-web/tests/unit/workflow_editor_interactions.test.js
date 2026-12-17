import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import WorkflowEditor from '@/views/workflowOrchestrator/Editor.vue'
import { settle } from './settle-helper'
import { createRouter, createMemoryHistory } from 'vue-router'

vi.mock('@/api/workflowOrchestrator.js', () => ({
  workflowOrchestratorApi: {
    listVersions: async () => [{
      id: 1, version: 1, status: 'draft',
      definition: {
        nodes: [
          { id: 'start', type: 'trigger', x: 40, y: 40 },
          { id: 'wait', type: 'action', x: 240, y: 40 },
          { id: 'branch', type: 'condition', x: 40, y: 130 }
        ],
        edges: [{ source: 'start', target: 'wait', label: '' }]
      }
    }]
  }
}))

let editor
const preview = () => JSON.parse(editor.get('.properties textarea[readonly]').element.value)
const releasePoint = { pointerId: 7, clientX: 210, clientY: 218 }

beforeEach(async () => {
  document.elementFromPoint = vi.fn()
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:workflow_id', component: WorkflowEditor }] })
  await router.push('/editor-test')
  editor = mount(WorkflowEditor, { global: { plugins: [ElementPlus, router], mocks: { $t: key => key } } })
  await settle(editor)
  vi.spyOn(editor.get('.canvas-body').element, 'getBoundingClientRect').mockReturnValue({
    left: 100, top: 60, width: 800, height: 500
  })
})

afterEach(() => {
  editor.unmount()
  delete document.elementFromPoint
  vi.useRealTimers()
  vi.restoreAllMocks()
})

function dispatchPointer(target, type, options) {
  target.element.dispatchEvent(new PointerEvent(type, { bubbles: true, cancelable: true, ...options }))
  return nextTick()
}

async function startLink(source = '.node-action') {
  const handle = editor.get(`${source} .handle-out`)
  handle.element.setPointerCapture = vi.fn()
  await dispatchPointer(handle, 'pointerdown', { pointerId: 7, clientX: source === '.node-action' ? 480 : 280, clientY: 128 })
  await dispatchPointer(handle, 'pointermove', { pointerId: 7, clientX: 200, clientY: 210 })
  expect(editor.get('.temp-edge').attributes('d')).toContain('100 150')
  return handle
}

describe('工作流编辑器指针交互', () => {
  it.each([
    ['.node-action', '.node-condition', 'wait'],
    ['.node-trigger', '.node-condition .node-label', 'start']
  ])('从 %s 拖到 %s 时，捕获指针的手柄收到抬起事件也能连线', async (source, target, sourceId) => {
    const handle = await startLink(source)
    document.elementFromPoint.mockReturnValue(editor.get(target).element)
    await dispatchPointer(handle, 'pointerup', releasePoint)
    expect(preview().edges).toEqual([
      { source: 'start', target: 'wait', label: '' },
      { source: sourceId, target: 'branch', label: '' }
    ])
    expect(document.elementFromPoint).toHaveBeenCalledWith(210, 218)
    expect(editor.get('.canvas-header').text()).toContain('节点 3 · 连线 2')
    expect(editor.find('.temp-edge').exists()).toBe(false)
    expect(ElMessage.success).toHaveBeenCalledExactlyOnceWith('已添加连线')
  })

  it('重复连线给出提示，自连不写入画布', async () => {
    const trigger = await startLink('.node-trigger')
    document.elementFromPoint.mockReturnValue(editor.get('.node-action').element)
    await dispatchPointer(trigger, 'pointerup', { pointerId: 7, clientX: 400, clientY: 128 })
    expect(ElMessage.warning).toHaveBeenCalledExactlyOnceWith('已存在相同连线')
    const action = await startLink()
    await dispatchPointer(action, 'pointerup', { pointerId: 7, clientX: 400, clientY: 128 })
    expect(preview().edges).toHaveLength(1)
    expect(ElMessage.success).not.toHaveBeenCalled()
  })

  it('经过节点后松在画布空白处不使用过期的悬停目标', async () => {
    const handle = await startLink()
    await editor.get('.node-condition').trigger('pointerenter', { pointerId: 7 })
    document.elementFromPoint.mockReturnValue(editor.get('.canvas-body').element)
    await dispatchPointer(handle, 'pointerup', { pointerId: 7, clientX: 550, clientY: 340 })
    expect(preview().edges).toHaveLength(1)
    expect(editor.find('.temp-edge').exists()).toBe(false)
  })

  it.each(['pointercancel', 'lostpointercapture'])('%s 立即取消连线，之后抬起也不添加边', async event => {
    const handle = await startLink()
    document.elementFromPoint.mockReturnValue(editor.get('.node-condition').element)
    await dispatchPointer(handle, event, releasePoint)
    expect(editor.find('.temp-edge').exists()).toBe(false)
    await dispatchPointer(handle, 'pointerup', releasePoint)
    expect(preview().edges).toHaveLength(1)
  })

  it('其他指针抬起不结束原指针的连线', async () => {
    const handle = await startLink()
    document.elementFromPoint.mockReturnValue(editor.get('.node-condition').element)
    await dispatchPointer(handle, 'pointermove', { ...releasePoint, pointerId: 8 })
    expect(editor.get('.temp-edge').attributes('d')).toContain('100 150')
    await dispatchPointer(handle, 'pointerup', { ...releasePoint, pointerId: 8 })
    expect(editor.find('.temp-edge').exists()).toBe(true)
    await dispatchPointer(handle, 'pointerup', releasePoint)
    expect(preview().edges).toHaveLength(2)
  })

  it.each(['pointerup', 'pointercancel'])('拖节点标签按抓取偏移更新坐标，%s 后停止移动', async event => {
    const label = editor.get('.node-condition .node-label')
    await dispatchPointer(label, 'pointerdown', releasePoint)
    await dispatchPointer(label, 'pointermove', { pointerId: 7, clientX: 469, clientY: 244 })
    await dispatchPointer(label, event, { pointerId: 7, clientX: 469, clientY: 244 })
    await dispatchPointer(label, 'pointermove', releasePoint)
    expect(preview().nodes[2]).toMatchObject({ x: 299, y: 156 })
    expect(preview().edges).toHaveLength(1)
  })
})

describe('工作流编辑器连线操作', () => {
  it('双击的两次 click 不删除连线，属性面板编辑后保留去掉首尾空格的标签', async () => {
    vi.useFakeTimers()
    const edge = editor.get('.edge-path')
    await dispatchPointer(edge, 'click', { detail: 1 })
    await vi.advanceTimersByTimeAsync(180)
    await dispatchPointer(edge, 'click', { detail: 2 })
    await edge.trigger('dblclick')
    await editor.get('.properties input').setValue('  条件成立  ')
    await vi.advanceTimersByTimeAsync(1000)
    await settle(editor)
    expect(preview().edges).toEqual([{ source: 'start', target: 'wait', label: '条件成立' }])
    expect(editor.get('.edge-label').text()).toBe('条件成立')
  })

  it('单击选中后明确删除连线', async () => {
    vi.useFakeTimers()
    await dispatchPointer(editor.get('.edge-path'), 'click', { detail: 1 })
    await vi.advanceTimersByTimeAsync(1000)
    expect(preview().edges).toHaveLength(1)
    await editor.get('.properties button').trigger('click')
    expect(preview().edges).toEqual([])
  })

  it('单击后按键选择同一条边，明确删除不会误删下一条边', async () => {
    const handle = await startLink()
    document.elementFromPoint.mockReturnValue(editor.get('.node-condition').element)
    await dispatchPointer(handle, 'pointerup', releasePoint)
    vi.useFakeTimers()
    const firstEdge = editor.get('.edge-path')
    await dispatchPointer(firstEdge, 'click', { detail: 1 })
    await firstEdge.trigger('keydown', { key: 'Enter' })
    expect(preview().edges).toHaveLength(2)
    await editor.get('.properties button').trigger('click')
    await vi.advanceTimersByTimeAsync(1000)
    expect(preview().edges).toEqual([{ source: 'wait', target: 'branch', label: '' }])
  })

  it.each(['Enter', ' '])('键盘 %s 选中后明确删除连线', async key => {
    await editor.get('.edge-path').trigger('keydown', { key })
    expect(preview().edges).toHaveLength(1)
    await editor.get('.properties button').trigger('click')
    expect(preview().edges).toEqual([])
  })
})
