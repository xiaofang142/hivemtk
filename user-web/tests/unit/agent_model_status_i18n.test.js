import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { reactive } from 'vue'
import ElementPlus from 'element-plus'
import ProfileAgents from '@/views/customer360/ProfileAgents.vue'
import AccountManage from '@/views/channels/account-manage.vue'
import { useUserStore } from '@/stores/user'
import i18n from '@/i18n'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({ status: vi.fn(), managedAccounts: vi.fn(), ensureCatalog: vi.fn() }))
vi.mock('@/utils/request', () => ({ http: { get: api.status } }))
vi.mock('@/api/customerProfileAgent', () => ({ customerProfileAgentApi: {
  listAgents: async () => [{ id: 8, name: '画像', llm_model: 'target', agent_type: 'customer_profile' }]
} }))
vi.mock('@/api/channelAccount', () => ({
  channelAccountApi: { listAccounts: async () => [{ id: 23, customer_profile_agent_id: 8, name: '售前' }] },
  default: { listLeadMiningAgents: async () => [] }
}))
vi.mock('@/api/channelCatalog', () => ({ default: { managedAccounts: api.managedAccounts } }))
vi.mock('@/api/aiAgent', () => ({ listAgents: async () => [] }))
vi.mock('@/api/systemUser', () => ({ listSystemUsers: async () => ({ list: [] }) }))
vi.mock('@/api/llmRouting', () => ({ LlmRoutingApi: { getModelList: async () => [] } }))
vi.mock('@/stores/channelCatalog', () => ({ useChannelCatalogStore: () => catalog }))
vi.mock('@/components/ChannelSelect.vue', () => ({ default: { template: '<span />' } }))
vi.mock('@/components/ReplyGroupGrants.vue', () => ({ default: { template: '<span />' } }))

vi.mock('@/api/supplyChain', () => ({
  listSupplyChainAgents: vi.fn().mockResolvedValue([]),
  listSupplyChainBindings: vi.fn().mockResolvedValue([]),
  saveSupplyChainAccountBinding: vi.fn().mockResolvedValue({})
}))


const catalog = reactive({ channelById: { 4: { id: 4, code: 'relay_direct' } }, ensure: api.ensureCatalog, channelLabel: () => 'Channel' })
const status = {
  requested_model: 'target', registered: 3, enabled: 2, loaded: 2, matching: 1,
  instance_id: 'node-test', load_version: 'version-test', reason: 'available',
  last_failure: '', numerator: 1, denominator: 4, rate_pct: 25, unspecified: 2,
  target_numerator: 1, target_denominator: 2, pending: 1, overridden: 1, no_response: 1,
  fallback: 1, attempts: 6, effective: 2, load_consistent: true, global_override: false
}
const reasonCases = [
  ['available', '可用', 'Available'],
  ['unregistered', '未登记', 'Unregistered'],
  ['disabled', '已禁用', 'Disabled'],
  ['unselectable', '不可选择', 'Not selectable'],
  ['not_loaded', '未加载', 'Not loaded'],
  ['no_route', '无路由', 'No route'],
  ['global_override', '全局覆盖', 'Global override'],
  ['rate_limit', '限流', 'Rate limited'],
  ['unspecified', '未指定', 'Unspecified']
]
const failureCases = [
  ...reasonCases.filter(([reason]) => !['available', 'unspecified'].includes(reason)),
  ['timeout', '超时', 'Timeout'],
  ['cancelled', '已取消', 'Cancelled'],
  ['call_failed', '调用失败', 'Call failed'],
  ['invalid_response', '响应无效', 'Invalid response'],
  ['unauthorized_fallback', '备用模型未获授权', 'Fallback model is not authorized'],
  ['requested_model_unavailable', '指定模型不可用', 'Requested model unavailable']
]
let wrapper
let previousLocale

beforeEach(() => {
  previousLocale = i18n.global.locale.value
  vi.clearAllMocks()
  api.status.mockResolvedValue({ ...status })
  api.ensureCatalog.mockResolvedValue()
  api.managedAccounts.mockResolvedValue({ list: [
    { id: 81, channel_id: 4, status: 1, auto_reply_agent_id: 8, private_reply_enabled: true },
    { id: 82, channel_id: 4, status: 1, auto_reply_agent_id: 8, private_reply_enabled: false },
    { id: 83, channel_id: 99, status: 1, auto_reply_agent_id: 8, private_reply_enabled: true },
    { id: 84, channel_id: 4, status: 0, auto_reply_agent_id: 8, private_reply_enabled: true },
    { id: 85, channel_id: 4, status: 1, private_reply_enabled: true }
  ] })
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = null
  i18n.global.locale.value = previousLocale
})

async function openPage(component = ProfileAgents, role = 'admin') {
  const pinia = createPinia()
  useUserStore(pinia).userInfo.role = role
  wrapper = mount(component, { global: { plugins: [pinia, ElementPlus, i18n], stubs: { ProfileTagSuggestions: true } } })
  await settle(wrapper)
}

async function openDiagnostics(overrides = {}) {
  api.status.mockResolvedValue({ ...status, ...overrides })
  await openPage()
  await wrapper.get('[data-model-account="23"]').trigger('click')
  await settle(wrapper)
  return wrapper.get('.model-diagnostics')
}

function diagnosticLine(panel, label) {
  return panel.findAll('.diagnostics-grid > span').find(line => line.text().startsWith(`${label}：`)).text()
}

describe.each(['zh', 'en', 'fr'])('%s 下模型诊断使用全局译文', locale => {
  beforeEach(() => { i18n.global.locale.value = locale })

  it.each(reasonCases)('状态 %s 显示现有译文', async (reason, chinese, english) => {
    const panel = await openDiagnostics({ reason })
    expect(diagnosticLine(panel, locale === 'en' ? 'Status' : '状态')).toBe(`${locale === 'en' ? 'Status' : '状态'}：${locale === 'en' ? english : chinese}`)
  })

  it.each(failureCases)('最近失败 %s 显示现有译文', async (last_failure, chinese, english) => {
    const panel = await openDiagnostics({ last_failure })
    expect(diagnosticLine(panel, locale === 'en' ? 'Latest failure' : '最近失败')).toBe(`${locale === 'en' ? 'Latest failure' : '最近失败'}：${locale === 'en' ? english : chinese}`)
  })

  it('四项诊断的严格布尔值显示是或否', async () => {
    const panel = await openDiagnostics({ registered: true, enabled: false, loaded: false, matching: true })
    const lines = panel.findAll('.diagnostics-grid > span').slice(2, 6).map(line => line.text())
    expect(lines).toEqual(locale === 'en' ? ['Registered Yes', 'Enabled No', 'Loaded No', 'Matching Yes'] : ['登记 是', '启用 否', '加载 否', '匹配 是'])
  })

  it.each([undefined, null, 'false', {}, -1])('缺失或非布尔非计数诊断 %s 显示占位符', async value => {
    const panel = await openDiagnostics({ registered: value, enabled: value, loaded: value, matching: value })
    expect(panel.findAll('.diagnostics-grid > span').slice(2, 6).map(line => line.text())).toEqual(locale === 'en'
      ? ['Registered —', 'Enabled —', 'Loaded —', 'Matching —'] : ['登记 —', '启用 —', '加载 —', '匹配 —'])
  })

  it('真实整数计数包含零并保留数值', async () => {
    const panel = await openDiagnostics({ registered: 3, enabled: 2, loaded: 1, matching: 0 })
    expect(panel.findAll('.diagnostics-grid > span').slice(2, 6).map(line => line.text())).toEqual(locale === 'en'
      ? ['Registered 3', 'Enabled 2', 'Loaded 1', 'Matching 0'] : ['登记 3', '启用 2', '加载 1', '匹配 0'])
  })

  it.each(['future_reason', 'constructor', '__proto__'])('未知分类 %s 不显示不存在的翻译键', async reason => {
    const panel = await openDiagnostics({ reason, last_failure: reason })
    expect(diagnosticLine(panel, locale === 'en' ? 'Status' : '状态')).toBe(`${locale === 'en' ? 'Status' : '状态'}：—`)
    expect(diagnosticLine(panel, locale === 'en' ? 'Latest failure' : '最近失败')).toBe(`${locale === 'en' ? 'Latest failure' : '最近失败'}：—`)
    expect(panel.text()).not.toContain('agentModelStatus.')
  })

  it('空分类保留占位符', async () => {
    const panel = await openDiagnostics({ reason: null, last_failure: '' })
    expect(diagnosticLine(panel, locale === 'en' ? 'Status' : '状态')).toBe(`${locale === 'en' ? 'Status' : '状态'}：—`)
    expect(diagnosticLine(panel, locale === 'en' ? 'Latest failure' : '最近失败')).toBe(`${locale === 'en' ? 'Latest failure' : '最近失败'}：—`)
  })

  it('指定请求分母为零时显示暂无样本译文', async () => {
    const panel = await openDiagnostics({ denominator: 0, numerator: 0, rate_pct: null, target_numerator: 0, target_denominator: 0 })
    expect(panel.get('.diagnostics-metrics > span').text()).toBe(locale === 'en' ? 'All specified-request success rate No samples' : '所有指定请求成功率 暂无样本')
    expect(panel.text()).not.toContain('%')
  })

  it('存在样本但比率缺失时保留未知占位符', async () => {
    const panel = await openDiagnostics({ rate_pct: null })
    expect(panel.get('.diagnostics-metrics > span').text()).toBe(locale === 'en' ? 'All specified-request success rate —' : '所有指定请求成功率 —')
  })

  it('登记与加载不一致时仍显示原提醒', async () => {
    const panel = await openDiagnostics({ load_consistent: false })
    expect(panel.get('.diagnostics-warning').text()).toBe(locale === 'en' ? 'Registry and runtime differ' : '登记与加载不一致')
  })

  it('管理员显式点击后才读取诊断', async () => {
    await openPage()
    expect(api.status).not.toHaveBeenCalled()
    await wrapper.get('[data-model-account="23"]').trigger('click')
    await settle(wrapper)
    expect(api.status).toHaveBeenCalledExactlyOnceWith('/api/agent-quality/accounts/23/model-status', { module: 'profile', agent_id: 8 })
    expect(wrapper.get('.model-diagnostics').text()).toContain('node-test')
  })

  it.each(['staff', 'customer_service'])('%s 只见绑定账号文本，无诊断入口或请求', async role => {
    await openPage(ProfileAgents, role)
    expect(wrapper.get('.el-table').text()).toContain('售前')
    expect(wrapper.find('[data-model-account]').exists()).toBe(false)
    expect(wrapper.find('.model-diagnostics').exists()).toBe(false)
    expect(api.status).not.toHaveBeenCalled()
  })

  it('账号自动回复的启用关闭与目录缺项提示保持原义', async () => {
    await openPage(AccountManage)
    const labels = {
      zh: { enabled: '启用', disabled: '关闭', unknown: '待确认' },
      en: { enabled: 'Enabled', disabled: 'Disabled', unknown: 'Unconfirmed' },
      fr: { enabled: 'Activé', disabled: 'Désactivé', unknown: 'Non confirmé' }
    }[locale]
    expect(wrapper.get('[data-testid="reply-state-81"]').text()).toBe(labels.enabled)
    expect(wrapper.get('[data-testid="reply-state-82"]').text()).toBe(labels.disabled)
    expect(wrapper.get('[data-testid="reply-state-83"]').text()).toBe(labels.unknown)
    expect(wrapper.get('[data-testid="reply-state-84"]').text()).toBe(labels.disabled)
    expect(wrapper.get('[data-testid="reply-state-85"]').text()).toBe(labels.disabled)
  })
})
