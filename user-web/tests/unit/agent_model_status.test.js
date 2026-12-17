import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import ElementPlus from 'element-plus'
import ProfileAgents from '@/views/customer360/ProfileAgents.vue'
import { useUserStore } from '@/stores/user'
import { http } from '@/utils/request'
import i18n from '@/i18n'
import { settle } from './settle-helper'

vi.mock('@/utils/request', () => ({ http: { get: vi.fn() } }))
vi.mock('@/api/customerProfileAgent', () => ({ customerProfileAgentApi: { listAgents: async () => [{ id: 8, name: '画像', llm_model: 'target' }] } }))
vi.mock('@/api/channelAccount', () => ({ channelAccountApi: { listAccounts: async () => [
  { id: 23, customer_profile_agent_id: 8, name: '售前' },
  { id: 24, customer_profile_agent_id: 8, name: '售后' },
  { id: 25, customer_profile_agent_id: 9, name: '其他账号' }
] } }))
vi.mock('@/api/llmRouting', () => ({ LlmRoutingApi: { getModelList: async () => [] } }))

let wrapper
let pinia
const status = {
  requested_model: 'target', registered: 3, enabled: 2, loaded: 2, matching: 1,
  instance_id: 'node-test', load_version: 'version-test', reason: 'available',
  last_failure: 'timeout', numerator: 1, denominator: 4, rate_pct: 25, unspecified: 2,
  target_numerator: 1, target_denominator: 2, pending: 1, overridden: 1, no_response: 1,
  fallback: 1, attempts: 6, load_consistent: false
}

beforeEach(() => {
  pinia = setActivePinia(createPinia())
  i18n.global.locale.value = 'zh'
  http.get.mockReset().mockResolvedValue(status)
})

afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = 'zh'
})

async function openPage(role = 'admin') {
  useUserStore().userInfo.role = role
  wrapper = mount(ProfileAgents, { global: { plugins: [pinia, ElementPlus, i18n], stubs: { ProfileTagSuggestions: true } } })
  await settle(wrapper)
}

it('按绑定账号只读查询，显示当前实例、精确匹配和指定请求分母', async () => {
  await openPage()
  expect(http.get).not.toHaveBeenCalled()
  expect(wrapper.find('[data-model-account="25"]').exists()).toBe(false)
  await wrapper.get('[data-model-account="23"]').trigger('click')
  await settle(wrapper)
  expect(http.get).toHaveBeenCalledWith('/api/agent-quality/accounts/23/model-status', { module: 'profile', agent_id: 8 })
  const panel = wrapper.get('.model-diagnostics')
  expect(panel.text()).toContain('售前')
  expect(panel.text()).toContain('node-test')
  expect(panel.text()).toContain('version-test')
  expect(panel.text()).toContain('超时')
  expect(panel.text()).toContain('1 / 4')
  expect(panel.text()).toContain('1 / 2')
  expect(panel.text()).toContain('25%')
  expect(panel.text()).toContain('登记 3')
  expect(panel.text()).toContain('启用 2')
  expect(panel.text()).toContain('加载 2')
  expect(panel.text()).toContain('匹配 1')
  expect(panel.text()).toContain('未指定 2')
})

it('切换账号后拒绝旧结果，分母为零不显示通过率，支持英文', async () => {
  const late = Promise.withResolvers()
  http.get.mockReturnValueOnce(late.promise).mockResolvedValueOnce({ ...status, denominator: 0, rate_pct: null, target_denominator: 0, numerator: 0, target_numerator: 0, reason: 'not_loaded' })
  await openPage()
  await wrapper.get('[data-model-account="23"]').trigger('click')
  await wrapper.get('[data-model-account="24"]').trigger('click')
  late.resolve(status)
  await settle(wrapper)
  const panel = wrapper.get('.model-diagnostics')
  expect(panel.text()).toContain('售后')
  expect(panel.text()).toContain('未加载')
  expect(panel.text()).not.toContain('%')
  i18n.global.locale.value = 'en'
  await settle(wrapper)
  expect(panel.text()).toContain('Not loaded')
})

it('非管理员不提供诊断入口', async () => {
  await openPage('staff')
  expect(wrapper.find('[data-model-account]').exists()).toBe(false)
  expect(http.get).not.toHaveBeenCalled()
})
