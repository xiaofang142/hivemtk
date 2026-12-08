import { expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import List from '@/views/aiAgent/List.vue'
import { usePermissionStore } from '@/stores/permission'
import { useUserStore } from '@/stores/user'
import { settle } from './settle-helper'

vi.mock('@/api/aiAgent.js', () => {
  const agentRows = [
    { id: 41, name: '销售智能体', agent_code: 'sales-41', agent_type: 'sales', status: 1 },
    { id: 63, name: 'HiveMtk线索智能体', agent_code: 'lm_63', agent_type: 'lead_mining', status: 1 }
  ]
  return {
    listAgents: vi.fn().mockResolvedValue({ list: agentRows }),
    deleteAgent: vi.fn(),
    toggleAgent: vi.fn(),
    testAgent: vi.fn(),
    listEnabledAgents: vi.fn().mockResolvedValue({ list: [] })
  }
})

const mountAdminPage = async () => {
  const pinia = createPinia()
  useUserStore(pinia).setUserInfo({ role: 'admin' })
  const permission = usePermissionStore(pinia)
  permission.menusLoaded = true
  permission.menus = [{ key: 'aiAgentList', path: '/aiAgent/list' }]
  const router = createRouter({
    history: createMemoryHistory(),
    routes: ['/aiAgent/list', '/aiAgent/edit/:id'].map(path => ({ path, component: { render: () => null } }))
  })
  await router.push('/aiAgent/list')
  const wrapper = mount(List, { global: { plugins: [pinia, router, ElementPlus, i18n] } })
  await settle(wrapper)
  return wrapper
}

const deleteButtonsOf = (wrapper, name) => {
  const row = wrapper.findAll('tbody tr').find(tr => tr.text().includes(name))
  return row ? row.findAll('button').filter(button => button.text() === '删除') : []
}

it('销售智能体保留删除入口', async () => {
  const wrapper = await mountAdminPage()
  try {
    expect(deleteButtonsOf(wrapper, '销售智能体')).toHaveLength(1)
  } finally {
    wrapper.unmount()
  }
})

it('线索发现智能体即使回传到通用列表也不给删除入口', async () => {
  const wrapper = await mountAdminPage()
  try {
    expect(deleteButtonsOf(wrapper, 'HiveMtk线索智能体')).toHaveLength(0)
  } finally {
    wrapper.unmount()
  }
})
