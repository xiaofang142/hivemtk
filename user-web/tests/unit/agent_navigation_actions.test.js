import { expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import List from '@/views/aiAgent/List.vue'
import IntentRecognitionList from '@/views/intentRecognition/List.vue'
import { useChannelCatalogStore } from '@/stores/channelCatalog'
import { usePermissionStore } from '@/stores/permission'
import { useUserStore } from '@/stores/user'
import { settle } from './settle-helper'

vi.mock('@/api/aiAgent.js', () => ({
  listAgents: vi.fn().mockResolvedValue({ list: [{ id: 42, name: '测试智能体', agent_type: 'sales' }] }),
  deleteAgent: vi.fn(),
  toggleAgent: vi.fn(),
  testAgent: vi.fn()
}))

vi.mock('@/api/intentRecognition.js', () => ({
  intentApi: {
    getConfig: vi.fn().mockResolvedValue({ enabled: true }),
    getStats: vi.fn().mockResolvedValue({}),
    getRecent: vi.fn().mockResolvedValue({
      list: [{ id: 17, message: '审计测试消息', intent_type: 'consult', confidence: 0.8 }],
      total: 1
    }),
    getDict: vi.fn().mockResolvedValue([]),
    getLogs: vi.fn().mockResolvedValue([])
  }
}))

it.each([
  ['staff', false, false],
  ['admin', true, true],
  ['admin', false, false]
])('只显示实际可达的智能体表单入口（%s，授权=%s）', async (role, granted, expected) => {
  const pinia = createPinia()
  useUserStore(pinia).setUserInfo({ role })
  const permission = usePermissionStore(pinia)
  permission.menusLoaded = true
  permission.menus = role === 'staff' || granted ? [{ key: 'aiAgentList', path: '/aiAgent/list' }] : []
  if (granted) permission.menus.push({ key: 'aiAgentCreate', path: '/aiAgent/create' })
  const router = createRouter({
    history: createMemoryHistory(),
    routes: ['/aiAgent/list', '/aiAgent/edit/:id'].map(path => ({ path, component: { render: () => null } }))
  })
  await router.push('/aiAgent/list')
  const wrapper = mount(List, { global: { plugins: [pinia, router, ElementPlus, i18n] } })
  try {
    await settle(wrapper)
    const buttons = wrapper.findAll('button')
    expect(buttons.some(button => button.text() === i18n.global.t('新建智能体'))).toBe(expected)
    const edit = buttons.find(button => button.text() === '编辑')
    expect(Boolean(edit)).toBe(expected)
    if (edit) {
      await edit.trigger('click')
      await settle(wrapper)
      expect(router.currentRoute.value.path).toBe('/aiAgent/edit/42')
    }
  } finally {
    wrapper.unmount()
  }
})

it.each([
  ['staff', false],
  ['admin', true]
])('意图记录可读，纠错动作只对超管显示（%s）', async (role, expected) => {
  const pinia = createPinia()
  useUserStore(pinia).setUserInfo({ role })
  const ensure = vi.spyOn(useChannelCatalogStore(pinia), 'ensure').mockResolvedValue()
  const wrapper = mount(IntentRecognitionList, {
    global: {
      plugins: [pinia, ElementPlus, i18n],
      stubs: { ChannelSelect: true, EntitySelect: true }
    }
  })
  try {
    await settle(wrapper)
    expect(wrapper.text()).toContain('审计测试消息')
    const corrections = wrapper.findAll('button').filter(button => button.text() === '纠错')
    expect(corrections).toHaveLength(expected ? 1 : 0)
  } finally {
    wrapper.unmount()
    ensure.mockRestore()
  }
})

it.each([
  ['staff', false],
  ['admin', true]
])('启用/测试/删除后端只放超管，只对超管显示（%s）', async (role, expected) => {
  const pinia = createPinia()
  useUserStore(pinia).setUserInfo({ role })
  const permission = usePermissionStore(pinia)
  permission.menusLoaded = true
  permission.menus = [{ key: 'aiAgentList', path: '/aiAgent/list' }]
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/aiAgent/list', component: { render: () => null } }]
  })
  await router.push('/aiAgent/list')
  const wrapper = mount(List, { global: { plugins: [pinia, router, ElementPlus, i18n] } })
  try {
    await settle(wrapper)
    const texts = wrapper.findAll('button').map(button => button.text())
    for (const label of ['启用', '测试', '删除']) {
      expect(texts.includes(label)).toBe(expected)
    }
  } finally {
    wrapper.unmount()
  }
})
