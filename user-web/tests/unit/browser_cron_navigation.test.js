import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus from 'element-plus'
import Cron from '@/views/browserAutomation/Cron.vue'
import Editor from '@/views/browserAutomation/Editor.vue'
import i18n from '@/i18n'
import { settle } from './settle-helper'

vi.mock('@/stores/permission', () => ({
  usePermissionStore: () => ({ hasGrantedMenuPath: () => true, getMenuReturnPath: path => path }),
}))
vi.mock('@/api/browserAutomation', () => ({
  listBrowserCron: async () => ({ list: [] }),
  listBrowserTasks: async () => ({ list: [] }),
  listPlatforms: async () => [],
  getBrowserTask: async () => ({ id: 12, name: '已有单次任务', task_type: 'one_shot' }),
}))

let wrapper
async function openPage(path) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/browser-automation/cron', component: Cron },
      { path: '/browser-automation/tasks/create', component: Editor },
      { path: '/browser-automation/tasks/:id/edit', component: Editor },
    ],
  })
  await router.push(path)
  wrapper = mount({ template: '<router-view />' }, { global: { plugins: [router, ElementPlus, i18n] } })
  await settle(wrapper)
}

afterEach(() => wrapper?.unmount())

describe('定时触发器的任务入口', () => {
  it('从新建 cron 任务进入时直接显示定时表达式', async () => {
    await openPage('/browser-automation/cron')
    const createTask = wrapper.get('.toolbar .el-space__item:last-child button')
    expect(createTask.text()).toBe('新建 cron 任务')
    await createTask.trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('定时 (cron)')
    expect(wrapper.find('input[placeholder*="* * * *"]').exists()).toBe(true)
  })

  it('普通新建仍默认单次任务', async () => {
    await openPage('/browser-automation/tasks/create')
    expect(wrapper.text()).toContain('单次 (one_shot)')
    expect(wrapper.find('input[placeholder*="* * * *"]').exists()).toBe(false)
  })

  it('编辑使用已有任务类型', async () => {
    await openPage('/browser-automation/tasks/12/edit?task_type=cron')
    expect(wrapper.get('input[maxlength="256"]').element.value).toBe('已有单次任务')
    expect(wrapper.text()).toContain('单次 (one_shot)')
  })
})
