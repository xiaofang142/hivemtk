import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { h, reactive } from 'vue'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createI18n } from 'vue-i18n'
import { settle } from './settle-helper'
import zh from '@/i18n/locales/zh.json'

const requests = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }))
const route = vi.hoisted(() => ({ params: { id: '42' } }))
const navigation = vi.hoisted(() => ({ replace: vi.fn() }))
const messages = vi.hoisted(() => ({ error: vi.fn(), success: vi.fn(), warning: vi.fn() }))
const projectPoint = vi.hoisted(() => vi.fn(({ x, y }) => ({ x: x / 2, y: y / 2 })))

vi.mock('@/utils/request', () => ({ http: requests }))
vi.mock('vue-router', () => ({ useRoute: () => reactive(route), useRouter: () => navigation }))
vi.mock('element-plus', async (original) => ({ ...await original(), ElMessage: messages }))
vi.mock('@vue-flow/core', async () => {
  const { h } = await import('vue')
  return {
    Position: { Right: 'right', Left: 'left' },
    VueFlow: {
      name: 'VueFlow',
      props: { nodes: Array, edges: Array },
      emits: ['update:nodes', 'update:edges', 'connect', 'node-click', 'init'],
      setup(props, { slots, expose }) {
        expose({ screenToFlowCoordinate: projectPoint })
        return () => h('div', { class: 'vue-flow' }, [
          ...props.nodes.map((node) => h('div', { class: 'rendered-node', 'data-node-id': node.id }, node.data?.label)),
          ...props.edges.map((edge) => h('div', { class: 'rendered-edge' }, `${edge.source}->${edge.target}`)),
          slots.default?.()
        ])
      }
    }
  }
})
vi.mock('@vue-flow/background', () => ({ Background: { render: () => null } }))
vi.mock('@vue-flow/controls', () => ({ Controls: { render: () => null } }))
vi.mock('@vue-flow/minimap', () => ({ MiniMap: { render: () => null } }))
vi.mock('@/components/ChannelSelect.vue', () => ({
  default: {
    props: { modelValue: String },
    emits: ['update:modelValue'],
    setup(props, { emit }) {
      return () => h('select', { class: 'channel-input', value: props.modelValue, onChange: (event) => emit('update:modelValue', event.target.value) }, [
        h('option', { value: '' }, ''), h('option', { value: 'sms' }, 'sms'), h('option', { value: 'wecom' }, 'wecom')
      ])
    }
  }
}))

import Editor from '@/views/reachPipeline/Editor.vue'
import Canvas from '@/components/VueFlowCanvas.vue'

const pipeline = {
  id: 42, name: 'Existing sequence', description: '', channel: 'sms',
  steps: ['audience', 'content_prepare', 'account_select', 'rate_limit', 'message_gen', 'send', 'track_result', 'retry', 'report', 'send'],
  retry_policy: { max_retries: 0, interval_ms: 1250, backoff: 'fixed', max_interval_ms: 4000, retryable_errors: ['temporary', 'busy'] },
  rate_limit: { qps: 0, burst: 5, daily_quota: 0, per_user_limit: 1, cooldown_secs: 0 }
}
const mounted = []

function mountComponent(component, props = {}, locale = 'zh') {
  const wrapper = mount(component, {
    props,
    global: { plugins: [ElementPlus, createI18n({ legacy: false, locale, messages: { [locale]: zh } })] }
  })
  mounted.push(wrapper)
  return wrapper
}

async function clickButton(wrapper, text) {
  const button = wrapper.findAll('button').find((candidate) => candidate.text() === text)
  expect(button, `缺少按钮 ${text}`).toBeTruthy()
  await button.trigger('click')
  await settle(wrapper)
}

function graphNode(id, type) {
  return { id, type: 'default', position: { x: 0, y: 0 }, data: { label: type, type } }
}

function flow(wrapper) {
  return wrapper.findComponent({ name: 'VueFlow' })
}

beforeEach(() => {
  vi.clearAllMocks()
  route.params = { id: '42' }
  requests.get.mockReset().mockResolvedValue(JSON.parse(JSON.stringify(pipeline)))
  requests.put.mockReset().mockImplementation(async (_url, payload) => ({ ...payload, id: 42 }))
  requests.post.mockReset().mockImplementation(async (_url, payload) => ({ ...payload, id: 88 }))
})

afterEach(() => {
  mounted.splice(0).forEach((wrapper) => wrapper.unmount())
})

describe('reach pipeline mounted canvas interactions', () => {
  const templates = [{ type: 'audience', label: 'Audience' }, { type: 'send', label: 'Send' }]

  it.each([
    ['zh', '请添加并连接至少一个步骤'], ['en', 'Add and connect at least one step'],
    ['ja', '保存する前にステップを追加'], ['de', 'Fügen Sie vor dem Speichern Schritte hinzu'],
    ['ru', 'Добавьте и соедините шаги'], ['pt', 'Adicione e conecte etapas'],
    ['fr', 'Ajoutez et reliez des étapes'], ['es', 'Añada y conecte pasos'], ['ar', 'أضف خطوات واربطها']
  ])('renders component-local validation text in %s', async (locale, expected) => {
    const wrapper = mountComponent(Canvas, {}, locale)
    await clickButton(wrapper, '校验')
    expect(wrapper.get('[role="alert"]').text()).toContain(expected)
    expect(wrapper.text()).not.toContain('pipelineEditor.')
  })

  it('adds through click and keyboard and connects through the VueFlow event', async () => {
    const wrapper = mountComponent(Canvas, { nodeTemplates: templates })
    await wrapper.get('.node-template').trigger('click')
    await wrapper.findAll('.node-template')[1].trigger('keydown', { key: 'Enter' })
    await settle(wrapper)
    expect(wrapper.findAll('.rendered-node')).toHaveLength(2)
    const nodes = flow(wrapper).props('nodes')
    flow(wrapper).vm.$emit('connect', { source: nodes[0].id, target: nodes[1].id })
    await settle(wrapper)
    await clickButton(wrapper, '保存')
    expect(wrapper.emitted('save')[0][0].edges).toEqual([expect.objectContaining({ source: nodes[0].id, target: nodes[1].id })])
    expect(wrapper.emitted('save')[0][0].nodes.map((node) => node.data.type)).toEqual(['audience', 'send'])
  })

  it('accepts Space as the other keyboard activation', async () => {
    const wrapper = mountComponent(Canvas, { nodeTemplates: templates })
    await wrapper.get('.node-template').trigger('keydown', { key: ' ' })
    await settle(wrapper)
    expect(wrapper.findAll('.rendered-node')).toHaveLength(1)
  })

  it('wires dragover/drop and projects coordinates using VueFlow', async () => {
    const wrapper = mountComponent(Canvas, { nodeTemplates: templates })
    const transfer = { getData: vi.fn(() => JSON.stringify(templates[1])), setData: vi.fn(), dropEffect: '' }
    await wrapper.get('.node-template').trigger('dragstart', { dataTransfer: transfer })
    expect(transfer.setData).toHaveBeenCalledWith('application/vueflow', expect.any(String))
    await wrapper.get('.flow-canvas').trigger('dragover', { dataTransfer: transfer })
    expect(transfer.dropEffect).toBe('move')
    await wrapper.get('.flow-canvas').trigger('drop', { dataTransfer: transfer, clientX: 400, clientY: 200 })
    await settle(wrapper)
    expect(wrapper.findAll('.rendered-node')).toHaveLength(1)
    expect(projectPoint).toHaveBeenCalledWith({ x: 400, y: 200 })
    expect(flow(wrapper).props('nodes')[0].position).toEqual({ x: 200, y: 100 })
  })

  it('hydrates late props without mutating them or reusing existing ids', async () => {
    const wrapper = mountComponent(Canvas, { nodeTemplates: templates })
    const nodes = [graphNode('node_1', 'send')]
    await wrapper.setProps({ initialNodes: nodes, initialEdges: [] })
    await wrapper.get('.node-template').trigger('click')
    await settle(wrapper)
    expect(wrapper.findAll('.rendered-node')).toHaveLength(2)
    expect(new Set(flow(wrapper).props('nodes').map((node) => node.id)).size).toBe(2)
    expect(nodes).toHaveLength(1)
  })

  it.each([
    ['empty', [], []],
    ['branch', [graphNode('a', 'audience'), graphNode('b', 'send'), graphNode('c', 'report')], [{ id: 'ab', source: 'a', target: 'b' }, { id: 'ac', source: 'a', target: 'c' }]],
    ['merge', [graphNode('a', 'audience'), graphNode('b', 'send'), graphNode('c', 'report')], [{ id: 'ac', source: 'a', target: 'c' }, { id: 'bc', source: 'b', target: 'c' }]],
    ['cycle', [graphNode('a', 'audience'), graphNode('b', 'send')], [{ id: 'ab', source: 'a', target: 'b' }, { id: 'ba', source: 'b', target: 'a' }]],
    ['dangling edge', [graphNode('a', 'send')], [{ id: 'missing', source: 'a', target: 'missing' }]],
    ['duplicate identity', [graphNode('a', 'send'), graphNode('a', 'report')], []],
    ['disconnected', [graphNode('a', 'audience'), graphNode('b', 'send')], []]
  ])('rejects %s on validate and save', async (_name, nodes, edges) => {
    const wrapper = mountComponent(Canvas, { initialNodes: nodes, initialEdges: edges, nodeTemplates: templates })
    await clickButton(wrapper, '校验')
    expect(wrapper.emitted('validate').at(-1)[0].valid).toBe(false)
    await clickButton(wrapper, '保存')
    expect(wrapper.emitted('save')).toBeUndefined()
    expect(wrapper.find('[role="alert"]').exists()).toBe(true)
  })
})

describe('reach pipeline mounted editor contract', () => {
  it('loads every actual step including duplicates asynchronously and saves every configuration value unchanged', async () => {
    let completeLoad
    requests.get.mockImplementationOnce(() => new Promise((resolve) => { completeLoad = resolve }))
    const wrapper = mountComponent(Editor)
    expect(wrapper.findAll('.rendered-node')).toHaveLength(0)
    completeLoad(JSON.parse(JSON.stringify(pipeline)))
    await settle(wrapper)
    expect(wrapper.findAll('.rendered-node')).toHaveLength(pipeline.steps.length)
    expect(wrapper.findAll('.node-template')).toHaveLength(9)
    await clickButton(wrapper, '保存')
    expect(requests.put).toHaveBeenCalledWith('/api/reach/pipelines/42', {
      name: pipeline.name, description: '', channel: 'sms', steps: pipeline.steps,
      retry_policy: pipeline.retry_policy, rate_limit: pipeline.rate_limit
    })
  })

  it('saves the connected order rather than node array order after editing connections', async () => {
    requests.get.mockResolvedValue({ ...pipeline, steps: ['audience', 'send', 'report'] })
    const wrapper = mountComponent(Editor)
    await settle(wrapper)
    const nodes = flow(wrapper).props('nodes')
    flow(wrapper).vm.$emit('update:edges', [
      { id: 'rs', source: nodes[2].id, target: nodes[1].id },
      { id: 'ar', source: nodes[0].id, target: nodes[2].id }
    ])
    await settle(wrapper)
    await clickButton(wrapper, '保存')
    expect(requests.put.mock.calls[0][1].steps).toEqual(['audience', 'report', 'send'])
  })

  it('edits metadata and adds a connected supported step while retaining all retry and rate parameters', async () => {
    requests.get.mockResolvedValue({ ...pipeline, steps: ['send'] })
    const wrapper = mountComponent(Editor)
    await settle(wrapper)
    await wrapper.get('input[name="pipeline-name"]').setValue('Renamed pipeline')
    await wrapper.get('input[name="pipeline-description"]').setValue('Edited description')
    const report = wrapper.findAll('.node-template').find((node) => node.text().includes('报告'))
    expect(report).toBeTruthy()
    await report.trigger('click')
    await settle(wrapper)
    const nodes = flow(wrapper).props('nodes')
    flow(wrapper).vm.$emit('connect', { source: nodes[0].id, target: nodes[1].id })
    await settle(wrapper)
    await clickButton(wrapper, '保存')
    expect(requests.put).toHaveBeenCalledWith('/api/reach/pipelines/42', {
      name: 'Renamed pipeline', description: 'Edited description', channel: 'sms',
      steps: ['send', 'report'], retry_policy: pipeline.retry_policy, rate_limit: pipeline.rate_limit
    })
  })

  it('blocks branched supported steps before making an update request', async () => {
    requests.get.mockResolvedValue({ ...pipeline, steps: ['audience', 'send', 'report'] })
    const wrapper = mountComponent(Editor)
    await settle(wrapper)
    const nodes = flow(wrapper).props('nodes')
    flow(wrapper).vm.$emit('connect', { source: nodes[0].id, target: nodes[2].id })
    await settle(wrapper)
    await clickButton(wrapper, '保存')
    expect(requests.put).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('分支')
    expect(messages.success).not.toHaveBeenCalled()
  })

  it('creates from the id-less editor using explicit metadata and supported connected steps', async () => {
    route.params = {}
    const wrapper = mountComponent(Editor)
    await settle(wrapper)
    await wrapper.get('input[name="pipeline-name"]').setValue('New linear pipeline')
    await wrapper.get('.channel-input').setValue('sms')
    const sendTemplate = wrapper.findAll('.node-template').find((node) => node.text().includes('发送执行'))
    expect(sendTemplate).toBeTruthy()
    await sendTemplate.trigger('click')
    await settle(wrapper)
    await clickButton(wrapper, '保存')
    expect(requests.post).toHaveBeenCalledWith('/api/reach/pipelines', expect.objectContaining({ name: 'New linear pipeline', channel: 'sms', steps: ['send'] }))
    expect(navigation.replace).toHaveBeenCalledWith('/reachPipeline/editor/88')
    expect(requests.get).not.toHaveBeenCalled()
  })

  it('does not send empty steps from the id-less editor to trigger server defaults', async () => {
    route.params = {}
    const wrapper = mountComponent(Editor)
    await settle(wrapper)
    await wrapper.get('input[name="pipeline-name"]').setValue('Empty pipeline')
    await wrapper.get('.channel-input').setValue('sms')
    await clickButton(wrapper, '保存')
    expect(requests.post).not.toHaveBeenCalled()
    expect(messages.success).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('空画布不能保存')
  })

  it('requires metadata for id-less creation instead of inventing a channel', async () => {
    route.params = {}
    const wrapper = mountComponent(Editor)
    await settle(wrapper)
    const sendTemplate = wrapper.findAll('.node-template').find((node) => node.text().includes('发送执行'))
    await sendTemplate.trigger('click')
    await settle(wrapper)
    await clickButton(wrapper, '保存')
    expect(requests.post).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('请输入名称')
    await wrapper.get('input[name="pipeline-name"]').setValue('Named pipeline')
    await clickButton(wrapper, '保存')
    expect(requests.post).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('请选择渠道')
  })

  it('keeps save disabled while an existing pipeline is still loading', async () => {
    requests.get.mockReturnValue(new Promise(() => {}))
    const wrapper = mountComponent(Editor)
    await settle(wrapper)
    const save = wrapper.findAll('button').find((button) => button.text() === '保存')
    expect(save.attributes('disabled')).toBeDefined()
    expect(requests.put).not.toHaveBeenCalled()
  })

  it('locks graph editing during save so the response cannot discard new unsaved steps', async () => {
    requests.put.mockReturnValue(new Promise(() => {}))
    const wrapper = mountComponent(Editor)
    await settle(wrapper)
    await clickButton(wrapper, '保存')
    expect(requests.put).toHaveBeenCalledTimes(1)
    expect(wrapper.get('.node-template').attributes('disabled')).toBeDefined()
    expect(flow(wrapper).attributes('nodes-draggable')).toBe('false')
  })

  it('creates a separate pipeline when the same editor instance returns to the id-less route', async () => {
    route.params = {}
    const wrapper = mountComponent(Editor)
    await settle(wrapper)
    await wrapper.get('input[name="pipeline-name"]').setValue('First pipeline')
    await wrapper.get('.channel-input').setValue('sms')
    let sendTemplate = wrapper.findAll('.node-template').find((node) => node.text().includes('发送执行'))
    await sendTemplate.trigger('click')
    await settle(wrapper)
    await clickButton(wrapper, '保存')
    reactive(route).params = { id: '88' }
    await settle(wrapper)
    reactive(route).params = {}
    await settle(wrapper)
    await wrapper.get('input[name="pipeline-name"]').setValue('Second pipeline')
    await wrapper.get('.channel-input').setValue('sms')
    sendTemplate = wrapper.findAll('.node-template').find((node) => node.text().includes('发送执行'))
    await sendTemplate.trigger('click')
    await settle(wrapper)
    await clickButton(wrapper, '保存')
    expect(requests.post).toHaveBeenCalledTimes(2)
    expect(requests.put).not.toHaveBeenCalled()
  })

  it('keeps the newly opened pipeline when an earlier pipeline save finishes late', async () => {
    let finishSave
    requests.put.mockImplementationOnce(() => new Promise((resolve) => { finishSave = resolve }))
    requests.get.mockResolvedValueOnce(pipeline).mockResolvedValueOnce({ ...pipeline, id: 43, name: 'Other pipeline', steps: ['send'] })
    const wrapper = mountComponent(Editor)
    await settle(wrapper)
    await clickButton(wrapper, '保存')
    reactive(route).params = { id: '43' }
    await settle(wrapper)
    expect(wrapper.get('input[name="pipeline-name"]').element.value).toBe('Other pipeline')
    finishSave({ ...pipeline, name: 'Earlier pipeline response' })
    await settle(wrapper)
    expect(wrapper.get('input[name="pipeline-name"]').element.value).toBe('Other pipeline')
  })

  it('ignores an earlier save rejection and serializes saves after opening another pipeline', async () => {
    let failEarlierSave
    let finishCurrentSave
    requests.put
      .mockImplementationOnce(() => new Promise((_resolve, reject) => { failEarlierSave = reject }))
      .mockImplementationOnce(() => new Promise((resolve) => { finishCurrentSave = resolve }))
    const currentPipeline = { ...pipeline, id: 43, name: 'Other pipeline', steps: ['send'] }
    requests.get.mockResolvedValueOnce(pipeline).mockResolvedValueOnce(currentPipeline)
    const wrapper = mountComponent(Editor)
    await settle(wrapper)
    await clickButton(wrapper, '保存')
    reactive(route).params = { id: '43' }
    await settle(wrapper)
    expect(wrapper.get('input[name="pipeline-name"]').element.value).toBe('Other pipeline')
    const saveButton = wrapper.findAll('button').find((button) => button.text() === '保存')
    expect(saveButton.attributes('disabled')).toBeDefined()
    await clickButton(wrapper, '保存')
    expect(requests.put).toHaveBeenCalledTimes(1)
    failEarlierSave(new Error('Earlier save failed'))
    await settle(wrapper)
    expect(messages.error).not.toHaveBeenCalled()
    expect(messages.success).not.toHaveBeenCalledWith('已保存')
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(wrapper.get('input[name="pipeline-name"]').element.value).toBe('Other pipeline')
    expect(flow(wrapper).props('nodes').map((node) => node.data.type)).toEqual(['send'])
    expect(saveButton.attributes('disabled')).toBeUndefined()
    await clickButton(wrapper, '保存')
    expect(requests.put).toHaveBeenCalledTimes(2)
    expect(requests.put.mock.calls[1][0]).toBe('/api/reach/pipelines/43')
    expect(saveButton.attributes('disabled')).toBeDefined()
    expect(wrapper.get('.node-template').attributes('disabled')).toBeDefined()
    await clickButton(wrapper, '保存')
    expect(requests.put).toHaveBeenCalledTimes(2)
    expect(saveButton.attributes('disabled')).toBeDefined()
    finishCurrentSave(currentPipeline)
    await settle(wrapper)
    expect(saveButton.attributes('disabled')).toBeUndefined()
    expect(messages.success).toHaveBeenCalledWith('已保存')
    expect(messages.error).not.toHaveBeenCalled()
  })

  it('preserves the newly opened pipeline validation error when an earlier save rejects', async () => {
    let failEarlierSave
    requests.put.mockImplementationOnce(() => new Promise((_resolve, reject) => { failEarlierSave = reject }))
    requests.get.mockResolvedValueOnce(pipeline).mockResolvedValueOnce({ ...pipeline, id: 43, name: 'Unsupported pipeline', steps: ['send', 'future_step'] })
    const wrapper = mountComponent(Editor)
    await settle(wrapper)
    await clickButton(wrapper, '保存')
    reactive(route).params = { id: '43' }
    await settle(wrapper)
    const currentError = wrapper.get('[role="alert"]').text()
    expect(currentError).toContain('future_step')
    failEarlierSave(new Error('Earlier save failed'))
    await settle(wrapper)
    expect(wrapper.get('[role="alert"]').text()).toBe(currentError)
    expect(wrapper.get('input[name="pipeline-name"]').element.value).toBe('Unsupported pipeline')
    expect(flow(wrapper).props('nodes').map((node) => node.data.type)).toEqual(['send', 'future_step'])
    expect(messages.error).not.toHaveBeenCalled()
    expect(messages.success).not.toHaveBeenCalledWith('已保存')
  })

  it('reports the active pipeline save rejection and releases its saving lock', async () => {
    requests.put.mockRejectedValueOnce(new Error('Current save failed'))
    const wrapper = mountComponent(Editor)
    await settle(wrapper)
    await clickButton(wrapper, '保存')
    expect(wrapper.get('[role="alert"]').text()).toBe('保存流水线失败')
    expect(messages.error).toHaveBeenCalledExactlyOnceWith('保存流水线失败')
    expect(messages.success).not.toHaveBeenCalledWith('已保存')
    const saveButton = wrapper.findAll('button').find((button) => button.text() === '保存')
    expect(saveButton.attributes('disabled')).toBeUndefined()
    expect(wrapper.get('.node-template').attributes('disabled')).toBeUndefined()
  })

  it('preserves unknown stored steps visibly and refuses to overwrite them', async () => {
    requests.get.mockResolvedValue({ ...pipeline, steps: ['send', 'future_step'] })
    const wrapper = mountComponent(Editor)
    await settle(wrapper)
    expect(wrapper.text()).toContain('future_step')
    await clickButton(wrapper, '保存')
    expect(requests.put).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('future_step')
    expect(messages.success).not.toHaveBeenCalled()
  })

  it('rejects stored step objects without dropping their parameters', async () => {
    const unknown = { type: 'send', custom: { keep: true } }
    requests.get.mockResolvedValue({ ...pipeline, steps: [unknown] })
    const wrapper = mountComponent(Editor)
    await settle(wrapper)
    expect(wrapper.text()).toContain('custom')
    await clickButton(wrapper, '保存')
    expect(requests.put).not.toHaveBeenCalled()
  })

  it('never replaces a deleted empty graph with the stored steps', async () => {
    const wrapper = mountComponent(Editor)
    await settle(wrapper)
    flow(wrapper).vm.$emit('update:nodes', [])
    flow(wrapper).vm.$emit('update:edges', [])
    await settle(wrapper)
    await clickButton(wrapper, '保存')
    expect(requests.put).not.toHaveBeenCalled()
    expect(messages.success).not.toHaveBeenCalled()
  })

  it('requires the service send step even for a connected nonempty graph', async () => {
    requests.get.mockResolvedValue({ ...pipeline, steps: ['audience', 'report'] })
    const wrapper = mountComponent(Editor)
    await settle(wrapper)
    await clickButton(wrapper, '保存')
    expect(requests.put).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('send')
  })
})
