import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElSelect } from 'element-plus'
import { createI18n } from 'vue-i18n'
import { VueFlow } from '@vue-flow/core'
import Canvas from '@/components/VueFlowCanvas.vue'
import zh from '@/i18n/locales/zh.json'
import { settle } from './settle-helper'

let wrapper

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', class {
    observe() {}
    unobserve() {}
    disconnect() {}
  })
  vi.spyOn(Element.prototype, 'getBoundingClientRect').mockReturnValue({ x: 0, y: 0, left: 0, top: 0, right: 1000, bottom: 600, width: 1000, height: 600 })
  vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockReturnValue(1000)
  vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockReturnValue(600)
})

afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

function mountCanvas() {
  wrapper = mount(Canvas, {
    props: { nodeTemplates: [{ type: 'audience', label: 'Audience' }, { type: 'send', label: 'Send' }] },
    global: { plugins: [ElementPlus, createI18n({ legacy: false, locale: 'zh', messages: { zh } })] }
  })
  return wrapper
}

describe('reach pipeline canvas with the installed VueFlow renderer', () => {
  it('renders newly added nodes and handles and saves a connection through the real renderer API', async () => {
    mountCanvas()
    await wrapper.get('.node-template').trigger('click')
    await wrapper.findAll('.node-template')[1].trigger('click')
    await settle(wrapper)
    expect(wrapper.findAll('.vue-flow__node')).toHaveLength(2)
    expect(wrapper.findAll('.vue-flow__handle.source')).toHaveLength(2)
    expect(wrapper.findAll('.vue-flow__handle.target')).toHaveLength(2)
    const renderer = wrapper.findComponent(VueFlow)
    const nodes = renderer.props('nodes')
    renderer.vm.$emit('connect', { source: nodes[0].id, target: nodes[1].id, sourceHandle: null, targetHandle: null })
    await settle(wrapper)
    const save = wrapper.findAll('button').find((button) => button.text() === '保存')
    await save.trigger('click')
    await settle(wrapper)
    const saved = wrapper.emitted('save').at(-1)[0]
    expect(saved.nodes.map((node) => node.data.type)).toEqual(['audience', 'send'])
    expect(saved.edges).toHaveLength(1)
  })

  it('drops a supported step through the installed coordinate projection API', async () => {
    mountCanvas()
    await settle(wrapper)
    await wrapper.get('.flow-canvas').trigger('drop', {
      dataTransfer: { getData: () => JSON.stringify({ type: 'send' }) }, clientX: 300, clientY: 200
    })
    await settle(wrapper)
    expect(wrapper.findAll('.vue-flow__node')).toHaveLength(1)
    expect(wrapper.findComponent(VueFlow).props('nodes')[0].position).toEqual({ x: 300, y: 200 })
  })

  it('opens an existing node on click and removes it only through the explicit remove action', async () => {
    mountCanvas()
    await wrapper.setProps({ initialNodes: [{ id: 'stored', type: 'default', position: { x: 60, y: 60 }, data: { type: 'send', label: 'Stored Send' } }] })
    await settle(wrapper)
    expect(wrapper.find('.flow-step-editor').exists()).toBe(false)
    await wrapper.get('.vue-flow__node').trigger('click')
    await settle(wrapper)
    expect(wrapper.find('.flow-step-editor').exists()).toBe(true)
    expect(wrapper.text()).toContain('移除选中步骤')
    const remove = wrapper.findAll('button').find((button) => button.text() === '移除选中步骤')
    await remove.trigger('click')
    await settle(wrapper)
    expect(wrapper.findAll('.vue-flow__node')).toHaveLength(0)
  })

  it('changes the selected node to another supported step without changing its identity', async () => {
    mountCanvas()
    await wrapper.setProps({ initialNodes: [{ id: 'stored', type: 'default', position: { x: 60, y: 60 }, data: { type: 'audience', label: 'Audience' } }] })
    await settle(wrapper)
    await wrapper.get('.vue-flow__node').trigger('click')
    await settle(wrapper)
    wrapper.findComponent(ElSelect).vm.$emit('update:modelValue', 'send')
    await settle(wrapper)
    expect(wrapper.get('.vue-flow__node').text()).toContain('Send')
    const save = wrapper.findAll('button').find((button) => button.text() === '保存')
    await save.trigger('click')
    await settle(wrapper)
    expect(wrapper.emitted('save').at(-1)[0].nodes[0]).toMatchObject({ id: 'stored', data: { type: 'send', label: 'Send' } })
  })
})
