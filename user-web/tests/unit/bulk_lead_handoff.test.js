import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createRequire } from 'node:module'
import { mount } from '@vue/test-utils'
import { defineComponent } from 'vue'
import { createPinia } from 'pinia'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import ElementPlus, { ElMessage, ElTable } from 'element-plus'
import LeadGroupSelection from '@/views/whatsappBot/LeadGroupSelection.vue'
import BulkMessaging from '@/views/whatsappBot/BulkMessaging.vue'
import { useUserStore } from '@/stores/user'
import { stageLeadSelection } from '@/utils/bulkLeadSelection'
import { clueApi } from '@/api/clue'
import i18n from '@/i18n'
import { settle, settleBody } from './settle-helper'

const api = vi.hoisted(() => ({ post: vi.fn(), leads: [] }))
vi.mock('@/utils/request', () => ({ http: {
  get: vi.fn(url => Promise.resolve(url.startsWith('/api/clues/list')
    ? { list: api.leads, total: api.leads.length }
    : url === '/api/whatsapp/templates'
      ? [{ id: 'template', name: '合成模板', content: '你好 {{.name}}', is_active: true }]
      : url.endsWith('/senders') ? [{ id: 'account', name: '合成账号', phone_id: '15550001000' }] : [])),
  post: api.post,
} }))

const { ElForm, ElFormItem, ElTransfer } = createRequire(import.meta.url)('element-plus')
let wrapper
let router
let userStore
async function openSelection(leads = [{ id: 'lead-a', name: '测试甲', account: '+15550001001' },
  { id: 'lead-b', name: '测试乙', account: '+15550001002' }]) {
  api.leads = leads
  const pinia = createPinia()
  userStore = useUserStore(pinia)
  userStore.setUserInfo({ id: 'user-a', tenant_id: 'tenant-a', role: 'admin' })
  router = createRouter({ history: createMemoryHistory(), routes: [
    { path: '/whatsapp/lead-group-selection', component: LeadGroupSelection },
    { path: '/whatsapp/group-messaging', component: BulkMessaging },
  ] })
  await router.push('/whatsapp/lead-group-selection')
  await router.isReady()
  const view = defineComponent({ components: { RouterView }, template: '<RouterView v-slot="{ Component }"><component :is="Component" :key="$route.fullPath" /></RouterView>' })
  wrapper = mount(view, {
    attachTo: document.body,
    global: { plugins: [pinia, router, ElementPlus, i18n], stubs: { ElForm, ElFormItem, ElTransfer } },
  })
  await settle(wrapper)
}

async function handoff() {
  const table = wrapper.findComponent(ElTable)
  const chosen = table.props('data')[0]
  expect(chosen.id, '必须保留当前后端小写 id').toBe('lead-a')
  table.vm.$emit('selection-change', [chosen])
  await settle(wrapper)
  await wrapper.findAll('button').find(button => button.text().includes('下一步')).trigger('click')
  await settle(wrapper)
}

async function selectTemplateAndAccount() {
  const selects = wrapper.findAllComponents({ name: 'ElSelect' })
  selects[0].vm.$emit('update:modelValue', 'template')
  selects[0].vm.$emit('change', 'template')
  selects[1].vm.$emit('update:modelValue', 'account')
  await settle(wrapper)
}

async function reviewRecipients() {
  await selectTemplateAndAccount()
  await wrapper.findAll('button').find(button => button.text() === '立即发送').trigger('click')
  await settleBody()
}

const originalLocale = i18n.global.locale.value
beforeEach(() => {
  i18n.global.locale.value = 'zh'
})

afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
  i18n.global.locale.value = originalLocale
  document.body.innerHTML = ''
  localStorage.clear()
  vi.restoreAllMocks()
  vi.clearAllMocks()
})

describe('NAV04 线索选择到群发页面', () => {
  it.each([
    ['小写账户内部联系键', { id: 'lead-a', name: '内部线索', account: 'lead:15550001001' }],
    ['大写账户内部联系键', { ID: 'lead-a', Name: '内部线索', Account: 'lead:internalkey' }],
    ['缺失号码', { id: 'lead-a', name: '内部线索' }]
  ])('%s显示占位符并保留原始标识，禁选且说明原因', async (_label, lead) => {
    await openSelection([lead])
    const row = wrapper.get('.el-table__body tbody tr')
    expect(row.get('td:nth-child(3) .cell').text()).toBe('-')
    expect(row.text()).not.toContain('lead:')
    expect(row.get('input[type="checkbox"]').element.disabled).toBe(true)
    expect(wrapper.text()).toContain('无可用手机号')
    const table = wrapper.findComponent(ElTable)
    expect(table.props('data')[0].id).toBe('lead-a')
    table.vm.$emit('selection-change', [table.props('data')[0]])
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('下一步')
    expect(router.currentRoute.value.path).toBe('/whatsapp/lead-group-selection')
    expect(api.post).not.toHaveBeenCalled()
  })

  it('显式手机号覆盖内部联系键并显示真实号码', async () => {
    await openSelection([{ id: 'lead-a', name: '明确号码', phone: '+1 (555) 000-1001', account: 'lead:internalkey' }])
    const row = wrapper.get('.el-table__body tbody tr')
    expect(row.get('td:nth-child(3) .cell').text()).toBe('+1 (555) 000-1001')
    expect(api.post).not.toHaveBeenCalled()
  })

  it('交接后号码失效时整批取消预选，仍可重新选择，不误报加载失败', async () => {
    await openSelection()
    const token = stageLeadSelection(['lead-a', 'lead-b'], userStore.userInfo)
    const list = vi.spyOn(clueApi, 'list')
    api.leads[0].account = 'lead:15550001001'
    await router.push({ path: '/whatsapp/group-messaging', query: { leadSelection: token } })
    await settleBody()
    const transfer = wrapper.getComponent(ElTransfer)
    expect(list).toHaveBeenCalledTimes(1)
    expect(document.body.textContent).not.toContain('加载线索失败')
    expect(document.body.textContent).toContain(i18n.global.t('bulkLeadHandoff.unavailable'))
    expect(transfer.props('modelValue')).toEqual([])
    expect(transfer.props('data')).toMatchObject([{ disabled: true }, { disabled: false }])
    expect(wrapper.find('[data-testid="bulk-recipients"]').exists()).toBe(false)
    expect(api.post).not.toHaveBeenCalled()
  })

  it('直接进入禁选空号码，拒绝混合名单，选择有效号码后无残留校验错误', async () => {
    await openSelection([{ id: 'lead-a', name: '内部线索', account: 'lead:15550001001' },
      { id: 'lead-b', name: '测试乙', account: '+15550001002' }, { id: 'lead-c', name: '空号码', phone: '  ' }])
    await router.push('/whatsapp/group-messaging')
    await settle(wrapper)
    const transfer = wrapper.getComponent(ElTransfer)
    expect(transfer.props('data')).toMatchObject([
      { disabled: true, label: expect.stringContaining('无可用手机号') },
      { disabled: false, label: '测试乙 (+15550001002)' },
      { disabled: true, label: expect.stringContaining('无可用手机号') },
    ])
    expect(transfer.text()).not.toContain('lead:')
    expect(wrapper.find('.el-form-item.is-error').exists()).toBe(false)
    await selectTemplateAndAccount()
    transfer.vm.$emit('update:modelValue', ['lead-a', 'lead-b'])
    await settle(wrapper)
    expect(transfer.props('modelValue')).toEqual([])
    const send = wrapper.findAll('button').find(button => button.text() === '立即发送')
    expect(send.element.disabled).toBe(true)
    await transfer.get('.el-transfer-panel__body .el-checkbox:not(.is-disabled) input').setValue(true)
    await transfer.get('.el-transfer__buttons button:last-child').trigger('click')
    await settle(wrapper)
    expect(transfer.props('modelValue')).toEqual(['lead-b'])
    expect(wrapper.get('[data-testid="bulk-recipients"]').text()).toContain('+15550001002')
    expect(wrapper.find('.el-form-item.is-error').exists()).toBe(false)
    expect(send.element.disabled).toBe(false)
    expect(api.post).not.toHaveBeenCalled()
  })

  it('列表请求失败仍显示加载错误', async () => {
    await openSelection()
    vi.spyOn(clueApi, 'list').mockRejectedValueOnce(new Error('offline'))
    await router.push('/whatsapp/group-messaging')
    await settleBody()
    expect(document.body.textContent).toContain('加载线索失败')
    expect(wrapper.getComponent(ElTransfer).props('modelValue')).toEqual([])
    expect(api.post).not.toHaveBeenCalled()
  })

  it('实际路由预选当前联系人并一次性消费，直接重访不复用旧选择', async () => {
    await openSelection()
    await handoff()
    expect(router.currentRoute.value.path).toBe('/whatsapp/group-messaging')
    expect(wrapper.findComponent(ElTransfer).props('modelValue')).toEqual(['lead-a'])
    expect(wrapper.get('[data-testid="bulk-recipients"]').text()).toContain('测试甲')
    expect(wrapper.get('[data-testid="bulk-recipients"]').text()).toContain('+15550001001')
    expect(router.currentRoute.value.query.leadSelection).toEqual(expect.any(String))
    expect(localStorage.getItem('selectedLeads')).toBeNull()
    expect(api.post).not.toHaveBeenCalled()
    await router.push('/whatsapp/lead-group-selection')
    await router.push('/whatsapp/group-messaging')
    await settle(wrapper)
    expect(wrapper.findComponent(ElTransfer).props('modelValue')).toEqual([])
    expect(api.post).not.toHaveBeenCalled()
  })

  it('重置清空收件人、预览与校验提示，不触发发送', async () => {
    await openSelection()
    await handoff()
    await selectTemplateAndAccount()
    expect(wrapper.get('iframe').attributes('srcdoc')).toContain('你好 张三')
    await wrapper.findAll('button').find(button => button.text() === '重置').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('iframe').attributes('srcdoc')).toBe('')
    expect(wrapper.find('.el-form-item.is-error').exists()).toBe(false)
    expect(wrapper.findComponent(ElTransfer).props('modelValue')).toEqual([])
    expect(wrapper.find('[data-testid="bulk-recipients"]').exists()).toBe(false)
    expect(api.post).not.toHaveBeenCalled()
  })

  it('发送前展示真实名单，取消确认保持零 POST', async () => {
    await openSelection()
    await handoff()
    await reviewRecipients()
    expect(document.body.querySelector('[data-testid="bulk-send-confirmation"]').textContent).toContain('+15550001001')
    expect(api.post).not.toHaveBeenCalled()
    const cancel = document.body.querySelector('[data-testid="bulk-cancel-send"]')
    cancel.click()
    await settleBody()
    expect(api.post).not.toHaveBeenCalled()
  })

  it('确认过程中号码变化要求重新核对，第二次明确确认仅创建一次任务', async () => {
    await openSelection()
    await handoff()
    await reviewRecipients()
    api.leads[0].account = '+15550001999'
    document.body.querySelector('[data-testid="bulk-confirm-send"]').click()
    await settleBody()
    expect(api.post).not.toHaveBeenCalled()
    expect(document.body.querySelector('[data-testid="bulk-send-confirmation"]').textContent).toContain('+15550001999')
    api.post.mockResolvedValue({ queue_id: 'synthetic-queue', count: 1 })
    document.body.querySelector('[data-testid="bulk-confirm-send"]').click()
    document.body.querySelector('[data-testid="bulk-confirm-send"]').click()
    await settleBody()
    expect(api.post).toHaveBeenCalledTimes(1)
    expect(api.post).toHaveBeenCalledWith('/api/whatsapp/group-messaging/send-confirmed', {
      confirmation_id: expect.any(String), tenant_id: 'tenant-a', user_id: 'user-a',
      account_id: 'account', sender_name: '合成账号', sender_phone_id: '15550001000',
      template_id: 'template', template_name: '合成模板', template_content: '你好 {{.name}}',
      recipients: [{ lead_id: 'lead-a', name: '测试甲', phone: '+15550001999', company: '' }],
    })
    expect(wrapper.findComponent(ElTransfer).props('modelValue')).toEqual([])
  })

  it('确认前联系人已删除，拒绝创建任务', async () => {
    await openSelection()
    await handoff()
    await reviewRecipients()
    api.leads = []
    document.body.querySelector('[data-testid="bulk-confirm-send"]').click()
    await settleBody()
    expect(api.post).not.toHaveBeenCalled()
  })

  it('确认时号码失效则关闭旧名单并要求重选，未创建任务', async () => {
    await openSelection()
    await handoff()
    await reviewRecipients()
    api.leads[0].account = 'lead:15550001001'
    document.body.querySelector('[data-testid="bulk-confirm-send"]').click()
    await settleBody()
    expect(document.body.textContent).toContain(i18n.global.t('bulkLeadHandoff.unavailable'))
    expect(document.body.querySelector('[data-testid="bulk-send-confirmation"]')).toBeNull()
    expect(wrapper.getComponent(ElTransfer).props('modelValue')).toEqual([])
    expect(api.post).not.toHaveBeenCalled()
  })

  it('切换租户清空选择并关闭旧身份的确认框', async () => {
    await openSelection()
    await handoff()
    await reviewRecipients()
    userStore.setUserInfo({ id: 'user-b', tenant_id: 'tenant-b' })
    await settle(wrapper)
    expect(wrapper.findComponent(ElTransfer).props('modelValue')).toEqual([])
    expect(api.post).not.toHaveBeenCalled()
  })

  it('消费过的路由标识和历史 localStorage 都不恢复收件人', async () => {
    await openSelection()
    await handoff()
    const consumedRoute = router.currentRoute.value.fullPath
    localStorage.setItem('selectedLeads', JSON.stringify(['lead-b']))
    await router.push('/whatsapp/lead-group-selection')
    await router.push(consumedRoute)
    await settle(wrapper)
    expect(wrapper.findComponent(ElTransfer).props('modelValue')).toEqual([])
    expect(api.post).not.toHaveBeenCalled()
  })
})
