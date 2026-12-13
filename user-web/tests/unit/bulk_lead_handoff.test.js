import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { defineComponent } from 'vue'
import { createPinia } from 'pinia'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import ElementPlus, { ElTable, ElTransfer } from 'element-plus'
import LeadGroupSelection from '@/views/whatsappBot/LeadGroupSelection.vue'
import BulkMessaging from '@/views/whatsappBot/BulkMessaging.vue'
import { useUserStore } from '@/stores/user'
import i18n from '@/i18n'
import { settle, settleBody } from './settle-helper'

const api = vi.hoisted(() => ({ post: vi.fn(), leads: [] }))
const originalLocale = i18n.global.locale.value
vi.mock('@/utils/request', () => ({ http: {
  get: vi.fn(url => Promise.resolve(url.startsWith('/api/clues/list')
    ? { list: api.leads, total: api.leads.length }
    : url === '/api/whatsapp/templates'
      ? { data: [{ id: 'template', name: '合成模板', content: '你好 {{.name}}', is_active: true }] }
      : url === '/api/whatsapp/group-messaging/senders' ? [
        { id: '00a00000-0000-4000-8000-000000000001', name: '其他账号', phone_id: '105' },
        { id: '00a00000-0000-4000-8000-000000000002', name: '合成账号', phone_id: '106' }
      ] : [])),
  post: api.post,
} }))

let wrapper
let router
let userStore
async function openSelection(leads = [{ id: 'lead-a', name: '测试甲', account: '+15550001001' },
  { id: 'lead-b', name: '测试乙', account: '+15550001002' }]) {
  api.leads = leads
  i18n.global.locale.value = 'zh'
  const pinia = createPinia()
  userStore = useUserStore(pinia)
  userStore.setUserInfo({ id: 41, tenant_id: 32, role: 'admin' })
  router = createRouter({ history: createMemoryHistory(), routes: [
    { path: '/whatsapp/lead-group-selection', component: LeadGroupSelection },
    { path: '/whatsapp/group-messaging', component: BulkMessaging },
  ] })
  await router.push('/whatsapp/lead-group-selection')
  await router.isReady()
  const view = defineComponent({ components: { RouterView }, template: '<RouterView v-slot="{ Component }"><component :is="Component" :key="$route.fullPath" /></RouterView>' })
  wrapper = mount(view, { attachTo: document.body, global: { plugins: [pinia, router, ElementPlus, i18n] } })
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

async function reviewRecipients() {
  const selects = wrapper.get('#pane-send').findAllComponents({ name: 'ElSelect' })
  expect(selects).toHaveLength(2)
  selects[0].vm.$emit('update:modelValue', 'template')
  selects[1].vm.$emit('update:modelValue', '00a00000-0000-4000-8000-000000000002')
  await settle(wrapper)
  await wrapper.findAll('button').find(button => button.text() === '立即发送').trigger('click')
  await settleBody()
  const review = document.body.querySelector('[data-testid="bulk-send-confirmation"]')
  expect(review.textContent).toContain('合成账号')
  expect(review.textContent).toContain('106')
  expect(review.textContent).not.toContain('其他账号')
  expect(review.textContent).toContain('合成模板')
  expect(review.textContent).toContain('你好 测试甲')
  expect(review.textContent).toContain('测试甲')
  expect(review.textContent).not.toContain('测试乙')
  expect(api.post).not.toHaveBeenCalled()
}

afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = originalLocale
  document.body.innerHTML = ''
  localStorage.clear()
  vi.clearAllMocks()
})

describe('NAV04 线索选择到群发页面', () => {
  it('选人前可定位导览页头和筛选表单', async () => {
    const { createPageTours } = await import('@/config/onboarding/pageTours')
    await openSelection()
    const [overview, filter] = createPageTours(key => key)['/whatsapp/lead-group-selection'].steps
    expect(wrapper.get(overview.element).isVisible()).toBe(true)
    expect(wrapper.get(filter.element).isVisible()).toBe(true)
  })

  it('展示完整线索状态，缺少可核对账号的选择明确提醒', async () => {
    await openSelection([
      { id: 'lead-a', name: '甲', status: 'qualified', phone: '+15550001001', account: 'lead:internal' },
      { id: 'lead-b', name: '乙', status: 'negotiating', account: '+15550001002' },
      { id: 'lead-c', name: '丙', status: 'invalid' }
    ])
    const table = wrapper.getComponent(ElTable)
    expect(table.text()).toContain('已认证')
    expect(table.text()).toContain('洽谈中')
    expect(table.text()).toContain('无效')
    table.vm.$emit('selection-change', [table.props('data')[0]])
    await settle(wrapper)
    expect(wrapper.get('.el-alert').text()).toContain('缺少可核对的号码')
    expect(api.post).not.toHaveBeenCalled()
  })

  it.each([
    ['小写账户内部联系键', { id: 'lead-a', name: '内部线索', account: 'lead:15550001001' }],
    ['大写账户内部联系键', { ID: 'lead-a', Name: '内部线索', Account: 'lead:internalkey' }],
    ['缺失号码', { id: 'lead-a', name: '内部线索' }]
  ])('%s显示占位符并保留原始标识', async (_label, lead) => {
    await openSelection([lead])
    const row = wrapper.get('.el-table__body tbody tr')
    expect(row.get('td:nth-child(3) .cell').text()).toBe('-')
    expect(row.text()).not.toContain('lead:')
    const table = wrapper.findComponent(ElTable)
    expect(table.props('data')[0].id).toBe('lead-a')
    table.vm.$emit('selection-change', [table.props('data')[0]])
    await settle(wrapper)
    const selectedRow = wrapper.findAll('.el-table__body tbody tr')[1]
    expect(selectedRow.get('td:nth-child(2) .cell').text()).toBe('-')
    expect(api.post).not.toHaveBeenCalled()
  })

  it('显式手机号覆盖内部联系键并显示真实号码', async () => {
    await openSelection([{ id: 'lead-a', name: '明确号码', phone: '+1 (555) 000-1001', account: 'lead:internalkey' }])
    const row = wrapper.get('.el-table__body tbody tr')
    expect(row.get('td:nth-child(3) .cell').text()).toBe('+1 (555) 000-1001')
    expect(api.post).not.toHaveBeenCalled()
  })

  it('只有内部联系键的线索交接后不预选收件人', async () => {
    await openSelection([{ id: 'lead-a', name: '内部线索', account: 'lead:15550001001' }])
    await handoff()
    expect(router.currentRoute.value.path).toBe('/whatsapp/group-messaging')
    expect(wrapper.findComponent(ElTransfer).props('modelValue')).toEqual([])
    expect(wrapper.find('[data-testid="bulk-recipients"]').exists()).toBe(false)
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

  it('重置清空收件人，不触发发送', async () => {
    await openSelection()
    await handoff()
    await wrapper.findAll('button').find(button => button.text() === '重置').trigger('click')
    await settle(wrapper)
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
    api.post.mockResolvedValueOnce({ queue_id: 'queue_1', count: 1 })
    document.body.querySelector('[data-testid="bulk-confirm-send"]').click()
    document.body.querySelector('[data-testid="bulk-confirm-send"]').click()
    await settleBody()
    expect(api.post).toHaveBeenCalledTimes(1)
    expect(api.post).toHaveBeenCalledWith('/api/whatsapp/group-messaging/send-confirmed', {
      confirmation_id: expect.stringMatching(/^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/),
      tenant_id: '32', user_id: '41', template_id: 'template', template_name: '合成模板', template_content: '你好 {{.name}}',
      account_id: '00a00000-0000-4000-8000-000000000002', sender_name: '合成账号', sender_phone_id: '106',
      recipients: [{ lead_id: 'lead-a', name: '测试甲', phone: '+15550001999', company: '' }]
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
    expect(wrapper.findComponent(ElTransfer).props('modelValue')).toEqual([])
    expect(document.body.querySelector('[data-testid="bulk-send-confirmation"]')).toBeNull()
  })

  it('切换租户清空选择并关闭旧身份的确认框', async () => {
    await openSelection()
    await handoff()
    await reviewRecipients()
    userStore.setUserInfo({ id: 42, tenant_id: 33, role: 'admin' })
    await settle(wrapper)
    expect(wrapper.findComponent(ElTransfer).props('modelValue')).toEqual([])
    expect(document.body.querySelector('[data-testid="bulk-send-confirmation"]')).toBeNull()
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
