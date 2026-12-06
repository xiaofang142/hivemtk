import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus, { ElMessage } from 'element-plus'
import WorkflowList from '@/views/workflowOrchestrator/List.vue'
import i18n from '@/i18n'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({ listVersions: vi.fn(), createVersion: vi.fn() }))
vi.mock('@/api/workflowOrchestrator.js', () => ({ workflowOrchestratorApi: api }))

let wrapper
let previousLocale

beforeEach(() => {
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  api.listVersions.mockResolvedValue({ list: [], total: 0 })
  api.createVersion.mockResolvedValue({ id: 1 })
})

afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
  i18n.global.locale.value = previousLocale
  vi.restoreAllMocks()
  vi.clearAllMocks()
})

async function openCreate() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/', component: { render: () => null } }]
  })
  await router.push('/')
  wrapper = mount(WorkflowList, { global: { plugins: [createPinia(), router, ElementPlus, i18n] } })
  await settle(wrapper)
  await wrapper.findAll('button').find(button => button.text() === '新建工作流').trigger('click')
  await settle(wrapper)
}

describe('工作流创建校验', () => {
  it('表单校验拒绝时不请求创建或报告接口失败', async () => {
    const errorMessage = vi.spyOn(ElMessage, 'error')
    await openCreate()
    const validateForm = vi.spyOn(wrapper.vm.formRef, 'validate').mockRejectedValueOnce({
      workflow_id: [{ message: '请输入工作流 ID', field: 'workflow_id' }],
      name: [{ message: '请输入名称', field: 'name' }]
    })
    await wrapper.findAll('button').find(button => button.text() === '创建').trigger('click')
    await settle(wrapper)
    expect(validateForm).toHaveBeenCalledTimes(1)
    expect(api.createVersion).not.toHaveBeenCalled()
    expect(errorMessage).not.toHaveBeenCalled()
  })

  it('真实创建失败保留接口原因并保持表单可修正', async () => {
    const errorMessage = vi.spyOn(ElMessage, 'error')
    api.createVersion.mockRejectedValueOnce(new Error('工作流 ID 已存在'))
    await openCreate()
    await wrapper.get('input[placeholder="唯一标识，例如 order_approval"]').setValue('fixture-workflow')
    await wrapper.get('input[placeholder="工作流名称"]').setValue('验收工作流')
    await wrapper.findAll('button').find(button => button.text() === '创建').trigger('click')
    await settle(wrapper)
    expect(api.createVersion).toHaveBeenCalledTimes(1)
    expect(errorMessage).toHaveBeenCalledWith('创建失败: 工作流 ID 已存在')
    expect(wrapper.get('input[placeholder="工作流名称"]').element.value).toBe('验收工作流')
  })

  it('合法表单只创建一次并重新读取列表', async () => {
    const successMessage = vi.spyOn(ElMessage, 'success')
    await openCreate()
    api.listVersions.mockClear()
    await wrapper.get('input[placeholder="唯一标识，例如 order_approval"]').setValue('fixture-workflow')
    await wrapper.get('input[placeholder="工作流名称"]').setValue('验收工作流')
    await wrapper.findAll('button').find(button => button.text() === '创建').trigger('click')
    await settle(wrapper)
    expect(api.createVersion).toHaveBeenCalledExactlyOnceWith({
      workflow_id: 'fixture-workflow', name: '验收工作流', description: '', definition: { nodes: [], edges: [] }
    })
    expect(successMessage).toHaveBeenCalledWith('创建成功')
    expect(api.listVersions).toHaveBeenCalledTimes(1)
  })
})
