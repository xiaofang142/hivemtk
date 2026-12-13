import { beforeEach, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import List from '@/views/aiAgent/List.vue'
import { usePermissionStore } from '@/stores/permission'
import { useUserStore } from '@/stores/user'
import { settle } from './settle-helper'
import { listAgents } from '@/api/aiAgent.js'

vi.mock('@/api/aiAgent.js', () => {
  const agentRows = [
    { id: 41, name: '销售智能体', agent_code: 'sales-41', agent_type: 'sales', status: 1 },
    { id: 42, name: '客服智能体', agent_code: 'service-42', agent_type: 'customer_service', status: 1 },
    { id: 43, name: '混合智能体', agent_code: 'hybrid-43', agent_type: 'hybrid', status: 1 },
    { id: 63, name: 'HiveMtk线索智能体', agent_code: 'lm_63', agent_type: 'lead_mining', status: 1 },
    { id: 67, name: '客户画像专用', agent_code: 'profile-67', agent_type: 'customer_profile', status: 1 },
    { id: 68, name: '未知类型专用', agent_type: 'future_type', status: 1 },
    { id: 69, name: '空类型专用', agent_type: '', status: 1 },
    { id: 70, name: '缺失类型专用', status: 1 },
    { id: 71, name: '营销类型专用', agent_type: 'marketing', status: 1 },
    { id: 72, name: '支持类型专用', agent_type: 'support', status: 1 }
  ]
  return {
    listAgents: vi.fn().mockResolvedValue({ list: agentRows }),
    deleteAgent: vi.fn(),
    toggleAgent: vi.fn(),
    testAgent: vi.fn(),
    listEnabledAgents: vi.fn().mockResolvedValue({ list: [] })
  }
})

beforeEach(() => vi.clearAllMocks())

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

it('回复管理只展示销售客服混合智能体及其操作入口', async () => {
  const wrapper = await mountAdminPage()
  try {
    const rows = wrapper.findAll('tbody tr')
    expect(rows.map(row => row.findAll('td')[2].text())).toEqual(['销售智能体', '客服智能体', '混合智能体'])
    for (const row of rows) {
      expect(row.findAll('button').map(button => button.text())).toEqual(['编辑', '禁用', '测试', '删除'])
    }
  } finally { wrapper.unmount() }
})

it('刷新仍隔离新返回的画像智能体', async () => {
  const wrapper = await mountAdminPage()
  try {
    listAgents.mockResolvedValueOnce({ list: [
      { id: 44, name: '刷新后的销售回复', agent_type: 'sales', status: 1 },
      { id: 77, name: '刷新后的客户画像', agent_type: 'customer_profile', status: 1 }
    ] })
    await wrapper.findAll('button').find(button => button.text() === i18n.global.t('刷新')).trigger('click')
    await settle(wrapper)
    expect(listAgents).toHaveBeenCalledTimes(2)
    expect(wrapper.get('.el-table').text()).toContain('刷新后的销售回复')
    expect(wrapper.get('.el-table').text()).not.toContain('刷新后的客户画像')
  } finally { wrapper.unmount() }
})
