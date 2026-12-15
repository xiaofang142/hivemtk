import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus from 'element-plus'
import Editor from '@/views/browserAutomation/Editor.vue'
import Detail from '@/views/browserAutomation/Detail.vue'
import Monitor from '@/views/browserAutomation/Monitor.vue'
import i18n from '@/i18n'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({
  getBrowserTask: vi.fn(),
  getBrowserSession: vi.fn(),
  listBrowserCron: vi.fn(),
  updateBrowserTask: vi.fn(),
  listBrowserTasks: async () => ({ list: [] }),
  listPlatforms: async () => [],
  listBrowserTaskSessions: async () => ({ list: [{ id: 91, task_id: 12, status: 'completed' }] }),
  listBrowserTaskReceipts: async () => ({ list: [] }),
  getBrowserSessionSteps: async () => ({ list: [] }),
  getBrowserSessionLogs: async () => ({ list: [] }),
}))
vi.mock('@/api/browserAutomation', () => api)
vi.mock('@/stores/permission', () => ({
  usePermissionStore: () => ({ hasGrantedMenuPath: () => true, getMenuReturnPath: path => path }),
}))

let wrapper
async function openPage(path) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/browser-automation/tasks', component: { template: '<div>列表页</div>' } },
      { path: '/browser-automation/tasks/:id/edit', component: Editor },
      { path: '/browser-automation/tasks/:id', component: Detail },
      { path: '/browser-automation/sessions/:id', component: Monitor },
    ],
  })
  await router.push(path)
  wrapper = mount({ template: '<router-view />' }, { global: { plugins: [router, ElementPlus, i18n] } })
  await settle(wrapper)
  return router
}

beforeEach(() => {
  api.listBrowserCron.mockReset().mockResolvedValue({ list: [] })
  api.updateBrowserTask.mockReset().mockResolvedValue({})
  api.getBrowserTask.mockResolvedValue({ id: 12, name: '样本任务', task_type: 'one_shot', status: 'done' })
  api.getBrowserSession.mockResolvedValue({ id: 91, task_id: 12, status: 'completed' })
})
afterEach(() => wrapper?.unmount())

describe('任务详情与执行历史的返回路径', () => {
  it('从任务历史打开记录，按记录关联的任务返回详情，再回列表', async () => {
    const router = await openPage('/browser-automation/tasks/12')
    await wrapper.get('.el-link').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/browser-automation/sessions/91')
    expect(wrapper.text()).toContain('任务详情')
    await wrapper.get('.header .el-button.is-link').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/browser-automation/tasks/12')
    expect(wrapper.text()).toContain('任务列表')
    await wrapper.get('.header .el-button.is-link').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/browser-automation/tasks')
  })

  it('记录缺少有效任务编号时回列表', async () => {
    api.getBrowserSession.mockResolvedValue({ id: 91, status: 'completed', task_id: 0 })
    const router = await openPage('/browser-automation/sessions/91')
    expect(wrapper.text()).toContain('任务列表')
    await wrapper.get('.header .el-button.is-link').trigger('click')
    await settle(wrapper)
    expect(router.currentRoute.value.path).toBe('/browser-automation/tasks')
  })

  it('编辑读取失败时不能保存默认值', async () => {
    api.getBrowserTask.mockRejectedValueOnce(new Error('读取失败'))
    await openPage('/browser-automation/tasks/12/edit')
    expect(wrapper.text()).toContain('读取失败')
    expect(wrapper.get('.el-form-item:last-child .el-button--primary').element.disabled).toBe(true)
  })

  it('编辑详情为空时给出错误并禁用保存', async () => {
    api.getBrowserTask.mockResolvedValueOnce(null)
    await openPage('/browser-automation/tasks/12/edit')
    expect(wrapper.text()).toContain('这条任务读不到')
    expect(wrapper.get('.el-form-item:last-child .el-button--primary').element.disabled).toBe(true)
  })

  it('定时任务读取触发器失败时阻止保存', async () => {
    api.getBrowserTask.mockResolvedValueOnce({ id: 12, task_type: 'cron', name: '定时', url: 'https://fixture.invalid' })
    api.listBrowserCron.mockRejectedValueOnce(new Error('读取失败'))
    await openPage('/browser-automation/tasks/12/edit')
    expect(wrapper.text()).toContain('定时配置读取失败')
    expect(wrapper.get('.el-form-item:last-child .el-button--primary').element.disabled).toBe(true)
    await wrapper.getComponent(Editor).vm.save()
    expect(api.updateBrowserTask).not.toHaveBeenCalled()
  })

  it('读取成功后保存当前任务并回到列表', async () => {
    api.getBrowserTask.mockResolvedValueOnce({ id: 12, name: '正常编辑', task_type: 'one_shot', url: 'https://fixture.invalid' })
    const router = await openPage('/browser-automation/tasks/12/edit')
    await wrapper.get('.el-form-item:last-child .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(api.updateBrowserTask).toHaveBeenCalledWith('12', expect.objectContaining({ name: '正常编辑' }))
    expect(router.currentRoute.value.path).toBe('/browser-automation/tasks')
  })
})
