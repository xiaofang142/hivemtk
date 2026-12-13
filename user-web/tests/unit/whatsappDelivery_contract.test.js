import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { routeLocationKey } from 'vue-router'
import ElementPlus, { ElMessage, ElMessageBox, ElPagination, ElSelect, ElTransfer } from 'element-plus'
import i18n from '@/i18n'
import { useUserStore } from '@/stores/user'
import { usePermissionStore } from '@/stores/permission'
import { stageLeadSelection } from '@/utils/bulkLeadSelection'
import { fmtTime } from '@/utils/time'
import WhatsappJobs from '@/views/whatsapp/WhatsappJobs.vue'
import BulkMatrix from '@/views/whatsapp/BulkMatrix.vue'
import { createPageTours } from '@/config/onboarding/pageTours'
import BulkMessaging from '@/views/whatsappBot/BulkMessaging.vue'
import { settle, settleBody } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))

const originalLocale = i18n.global.locale.value
const completedJob = {
  id: 'job-35', draft_id: 'draft-92', status: 'finished', total: 42, success: 37, failed: 5,
  created_at: '2026-10-01T01:15:00Z', updated_at: '2026-10-02T05:26:00Z'
}
const activeTemplate = {
  id: 'tmpl-5', name: '欢迎通知', content: '你好 {{.name}}，{{.name}}', category: 'notification',
  is_active: true, description: '新客户', tenant_id: 32, updated_at: '2026-10-05T03:00:00Z'
}
const inactiveTemplate = { ...activeTemplate, id: 'tmpl-6', name: '旧版通知', is_active: false }
const sender = { id: '00a00000-0000-4000-8000-000000000002', name: '合成账号', phone_id: '106' }
const record = {
  id: 'queue_892', queue_id: 'queue_892', templateName: '批量消息', totalCount: 24, sentCount: 21,
  failedCount: 3, status: 'completed', createdAt: '2026-10-04 05:00:00', updatedAt: '2026-10-04 05:02:00'
}

let wrapper
let userStore
let leads
let templates
let records
let senders

beforeEach(() => {
  i18n.global.locale.value = 'zh'
  leads = [{ id: 'lead-1', name: '甲', phone: '+15550001001', account: '+15550001002' },
    { id: 'lead-2', name: '乙', phone: '+15550001003', account: 'lead:internal' }]
  templates = [activeTemplate, inactiveTemplate]
  senders = [sender]
  records = { data: [record], total: 31, limit: 20, page: 1 }
  http.get.mockImplementation(async url => {
    if (url === '/api/whatsapp/jobs') return { list: [completedJob, { ...completedJob, id: 'job-36', status: 'running' }], total: 22 }
    if (url === '/api/whatsapp/jobs/job-35') return { ...completedJob, success: 39, failed: 3 }
    if (url === '/api/whatsapp/drafts') return { list: [], total: 0 }
    if (url.startsWith('/api/clues/list?')) return { list: leads, total: leads.length }
    if (url === '/api/whatsapp/templates') return { data: templates }
    if (url === '/api/whatsapp/group-messaging/senders') return senders
    if (url === '/api/whatsapp/accounts') return [{ id: 'account-1', name: '账号一' }, { id: 'account-2', name: '账号二' }]
    if (url === '/api/whatsapp/group-messaging/records') return records
    throw new Error(`Unexpected request ${url}`)
  })
})

async function openPage(component, { role = 'admin', selectedIds = [], menus = [] } = {}) {
  const pinia = createPinia()
  userStore = useUserStore(pinia)
  userStore.setUserInfo({ id: 'operator-1', tenant_id: 32, role })
  const permission = usePermissionStore(pinia)
  permission.menus = menus
  permission.menusLoaded = true
  const query = selectedIds.length ? { leadSelection: stageLeadSelection(selectedIds, userStore.userInfo) } : {}
  wrapper = mount(component, { attachTo: document.body, global: {
    plugins: [pinia, ElementPlus, i18n], provide: { [routeLocationKey]: { query } }
  } })
  await settle(wrapper)
  return permission
}

function button(label, container = wrapper) {
  return container.findAll('button').find(candidate => candidate.text() === label)
}

async function openTab(name) {
  await wrapper.get(`#tab-${name}`).trigger('click')
  await settle(wrapper)
}

async function selectDeliveryOptions() {
  const [template, account] = wrapper.get('#pane-send').findAllComponents(ElSelect)
  expect(account?.exists()).toBe(true)
  template.vm.$emit('update:modelValue', activeTemplate.id)
  account.vm.$emit('update:modelValue', sender.id)
  await settle(wrapper)
}

async function openConfirmation() {
  await openPage(BulkMessaging, { selectedIds: ['lead-1'] })
  await selectDeliveryOptions()
  await button('立即发送').trigger('click')
  await settleBody()
  expect(wrapper.get('[data-testid="bulk-send-confirmation"]').text()).toContain('+15550001002')
  expect(http.post).not.toHaveBeenCalled()
}

afterEach(() => {
  wrapper?.unmount()
  i18n.global.locale.value = originalLocale
  ElMessage.closeAll()
  document.body.innerHTML = ''
  localStorage.clear()
  vi.restoreAllMocks()
  vi.resetAllMocks()
})

describe('WhatsApp 群发矩阵', () => {
  it.each([
    ['/whatsapp/jobs', WhatsappJobs],
    ['/whatsapp/bulk-matrix', BulkMatrix],
    ['/whatsapp/group-messaging', BulkMessaging]
  ])('%s 的两步导览都能定位到初始页面', async (path, component) => {
    await openPage(component)
    const [overview, action] = createPageTours(key => key)[path].steps
    expect(wrapper.get(overview.element).isVisible()).toBe(true)
    expect(wrapper.get(action.element).isVisible()).toBe(true)
  })

  it('仅有模板群发菜单的员工可预览模板，不请求群组发送专属历史', async () => {
    const permission = await openPage(BulkMatrix, { role: 'staff', menus: [{ key: 'whatsappBulkMatrix', path: '/whatsapp/bulk-matrix' }] })
    expect(wrapper.find('#tab-records').exists()).toBe(false)
    expect(http.get.mock.calls.some(([url]) => url === '/api/whatsapp/group-messaging/records')).toBe(false)
    expect(http.get.mock.calls.some(([url]) => url === '/api/whatsapp/templates')).toBe(true)
    permission.menus.push({ key: 'whatsappGroupMessaging', path: '/whatsapp/group-messaging' })
    await settle(wrapper)
    await openTab('records')
    expect(wrapper.get('#pane-records').text()).toContain('queue_892')
    permission.menus.pop()
    await settle(wrapper)
    expect(wrapper.find('#pane-records').exists()).toBe(false)
    expect(wrapper.get('#pane-send').isVisible()).toBe(true)
  })

  it('保留矩阵入口，明确选人并复核后才提交，不能默认推给全库', async () => {
    await openPage(BulkMatrix)
    expect(wrapper.text()).not.toContain('全部 WhatsApp 线索')
    expect(wrapper.text()).not.toContain('已读')
    await selectDeliveryOptions()
    expect(button('立即发送').element.disabled).toBe(true)
    wrapper.getComponent(ElTransfer).vm.$emit('update:modelValue', ['lead-1'])
    await settle(wrapper)
    await button('立即发送').trigger('click')
    await settleBody()
    expect(wrapper.get('[data-testid="bulk-send-confirmation"]').text()).toContain('+15550001002')
    expect(http.post).not.toHaveBeenCalled()
    http.post.mockResolvedValue({ queue_id: 'queue_501', count: 1 })
    await wrapper.get('[data-testid="bulk-confirm-send"]').trigger('click')
    await settleBody()
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(http.post).toHaveBeenCalledWith('/api/whatsapp/group-messaging/send-confirmed', expect.objectContaining({
      account_id: sender.id, recipients: [expect.objectContaining({ lead_id: 'lead-1', phone: '+15550001002' })]
    }))
  })
})

describe('WhatsApp 草稿任务', () => {
  it('管理员也不能把指定号码提交到按线索库群发的接口', async () => {
    await openPage(WhatsappJobs)
    expect(button('新建任务')?.exists()).toBeFalsy()
    expect(wrapper.get('.el-alert').text()).toMatch(/指定.*号码.*线索/)
    expect(http.get).not.toHaveBeenCalledWith('/api/whatsapp/drafts', expect.anything())
    expect(http.post).not.toHaveBeenCalled()
  })

  it('列表和详情读取真实草稿、执行结果与更新时间，详情使用重新查询的计数', async () => {
    await openPage(WhatsappJobs)
    const row = wrapper.get('.el-table__body tbody tr')
    expect(row.text()).toContain('draft-92')
    expect(row.text()).toContain('已完成')
    expect(row.findAll('td').map(cell => cell.text())).toEqual(expect.arrayContaining(['42', '37', '5']))
    await button('详情', row).trigger('click')
    await settleBody()
    const details = wrapper.get('.el-descriptions')
    expect(details.text()).toContain('draft-92')
    expect(details.text()).toContain('已完成')
    expect(details.findAll('td').map(cell => cell.text())).toEqual(expect.arrayContaining(['42', '39', '3']))
    expect(details.text()).toContain('更新时间')
    expect(details.text()).toContain(fmtTime(completedJob.updated_at))
    expect(details.text()).not.toContain('完成时间')
  })

  it('状态筛选明确仅限当前页，翻页只发送服务端支持的分页参数', async () => {
    await openPage(WhatsappJobs)
    wrapper.getComponent(ElSelect).vm.$emit('update:modelValue', 'finished')
    await settle(wrapper)
    expect(wrapper.get('.search-form').text()).toContain('本页')
    expect(wrapper.get('.el-table__body').text()).toContain('job-35')
    expect(wrapper.get('.el-table__body').text()).not.toContain('job-36')
    const pager = wrapper.getComponent(ElPagination)
    expect(pager.props('total')).toBe(22)
    pager.vm.$emit('update:current-page', 2)
    pager.vm.$emit('current-change', 2)
    await settle(wrapper)
    expect(http.get).toHaveBeenLastCalledWith('/api/whatsapp/jobs', { params: { page: 2, page_size: 10 } })
  })

  it('普通用户保留任务详情且不展示管理员删除操作', async () => {
    await openPage(WhatsappJobs, { role: 'user' })
    expect(button('详情')).toBeDefined()
    expect(button('删除')?.exists()).toBeFalsy()
  })

  it('删除执行中的任务记录前说明不会停止发送，取消后不删除', async () => {
    const confirm = vi.spyOn(ElMessageBox, 'confirm').mockRejectedValue('cancel')
    await openPage(WhatsappJobs)
    const runningJob = wrapper.get('.el-table__body tbody tr:nth-child(2)')
    await button('删除', runningJob).trigger('click')
    await settle(wrapper)
    expect(confirm).toHaveBeenCalledWith(expect.stringMatching(/不会停止发送.*job-36/), '确认删除', expect.anything())
    expect(http.delete).not.toHaveBeenCalled()
    expect(http.post).not.toHaveBeenCalled()
  })
})

describe('WhatsApp 批量消息', () => {
  it('交接只核对线索账号，内部标识不可选，须选发件账号与模板且不允许定时', async () => {
    await openPage(BulkMessaging, { selectedIds: ['lead-1'] })
    const recipients = wrapper.get('[data-testid="bulk-recipients"]').text()
    expect(recipients).toContain('+15550001002')
    expect(recipients).not.toContain('+15550001001')
    expect(wrapper.getComponent(ElTransfer).props('data')[1]).toMatchObject({ disabled: true })
    expect(wrapper.findComponent({ name: 'ElDatePicker' }).exists()).toBe(false)
    expect(wrapper.get('#pane-send').findAllComponents(ElSelect)).toHaveLength(2)
    expect(http.get.mock.calls.some(([url]) => url === '/api/whatsapp/accounts')).toBe(false)
    expect(button('立即发送').element.disabled).toBe(true)
    expect(wrapper.find('[data-testid="bulk-confirm-send"]').exists()).toBe(false)
    await button('重置').trigger('click')
    expect(wrapper.find('[data-testid="bulk-recipients"]').exists()).toBe(false)
    expect(http.post).not.toHaveBeenCalled()
  })

  it('普通用户只可查阅，不获取发件账号也不展示提交入口', async () => {
    await openPage(BulkMessaging, { role: 'agent', selectedIds: ['lead-1'] })
    expect(wrapper.get('[data-testid="bulk-recipients"]').text()).toContain('+15550001002')
    expect(http.get.mock.calls.some(([url]) => url.endsWith('/senders'))).toBe(false)
    expect(button('立即发送')).toBeUndefined()
    expect(http.post).not.toHaveBeenCalled()
  })

  it('旧服务器不提供精确发送账号时保留查阅并告知，不能调用旧发送接口', async () => {
    const originalGet = http.get.getMockImplementation()
    http.get.mockImplementation((url, params) => url.endsWith('/senders')
      ? Promise.reject({ response: { status: 404 } }) : originalGet(url, params))
    await openPage(BulkMessaging, { selectedIds: ['lead-1'] })
    expect(wrapper.get('.el-alert').text()).toContain('精确发送')
    expect(wrapper.get('#pane-records').text()).toContain('queue_892')
    expect(button('立即发送')?.element.disabled ?? true).toBe(true)
    expect(http.post).not.toHaveBeenCalled()
  })

  it.each(['账号替换', '模板停用', '模板内容变化', '号码无效', '目标变成群组', '线索已归档'])('%s时撤销旧确认且整批零提交', async change => {
    await openConfirmation()
    if (change === '账号替换') senders = [{ ...sender, phone_id: '111' }]
    if (change === '模板停用') templates = [{ ...activeTemplate, is_active: false }]
    if (change === '模板内容变化') templates = [{ ...activeTemplate, content: '已变更' }]
    if (change === '号码无效') leads[0].account = '123'
    if (change === '目标变成群组') leads[0].is_group = true
    if (change === '线索已归档') leads[0].status = 'archived'
    await wrapper.get('[data-testid="bulk-confirm-send"]').trigger('click')
    await settleBody()
    expect(http.post).not.toHaveBeenCalled()
    expect(wrapper.find('[data-testid="bulk-send-confirmation"]').exists()).toBe(false)
  })

  it('同一号码的不同线索不可重复投递', async () => {
    leads[1].account = '15550001002'
    await openPage(BulkMessaging, { selectedIds: ['lead-1', 'lead-2'] })
    await selectDeliveryOptions()
    expect(button('立即发送').element.disabled).toBe(true)
    expect(wrapper.get('#pane-send').text()).toContain('重复')
    expect(http.post).not.toHaveBeenCalled()
  })

  it('确认的复核请求在切换身份后返回时不能提交或还原旧选择', async () => {
    await openConfirmation()
    let finishCheck
    http.get.mockImplementationOnce(() => new Promise(resolve => { finishCheck = resolve }))
    await wrapper.get('[data-testid="bulk-confirm-send"]').trigger('click')
    userStore.setUserInfo({ id: 'operator-2', tenant_id: 33, role: 'admin' })
    await settle(wrapper)
    finishCheck({ list: leads, total: 2 })
    await settleBody()
    expect(http.post).not.toHaveBeenCalled()
    expect(wrapper.find('[data-testid="bulk-send-confirmation"]').exists()).toBe(false)
    expect(wrapper.getComponent(ElTransfer).props('modelValue')).toEqual([])
  })

  it.each([404, 503])('确认后服务端返回 %i 时不降级、不重试且不能沿用旧确认', async status => {
    await openConfirmation()
    http.post.mockRejectedValueOnce({ response: { status } })
    await wrapper.get('[data-testid="bulk-confirm-send"]').trigger('click')
    await settleBody()
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/whatsapp/group-messaging/send-confirmed', expect.objectContaining({
      account_id: sender.id, sender_phone_id: sender.phone_id, template_id: activeTemplate.id,
      recipients: [{ lead_id: 'lead-1', name: '甲', phone: '+15550001002', company: '' }]
    }))
    expect(wrapper.find('[data-testid="bulk-send-confirmation"]').exists()).toBe(false)
    expect(wrapper.get('.el-alert').text()).toContain(status === 404 ? '精确发送' : '发送记录')
    expect(button('立即发送')?.element.disabled ?? true).toBe(true)
  })

  it('历史模板的无点位变量只供示例预览，不会按 Go 模板已解析提交', async () => {
    templates = [{ ...activeTemplate, content: '你好 {{name}}' }]
    await openPage(BulkMessaging, { selectedIds: ['lead-1'] })
    await selectDeliveryOptions()
    expect(wrapper.get('#pane-send').text()).toContain('{{.name}}')
    expect(button('立即发送').element.disabled).toBe(true)
    expect(http.post).not.toHaveBeenCalled()
  })

  it('正文按实际收件人逐一渲染，模板中的地址、电话和重复变量保留纯文本', async () => {
    leads[0].address = 'A&B'
    leads[1].account = '+15550001006'
    leads[1].address = '公司乙'
    templates = [{ ...activeTemplate, content: '你好 {{.name}} {{ .phone }} {{.company}} {{.name}}' }]
    await openPage(BulkMessaging, { selectedIds: ['lead-2', 'lead-1'] })
    await selectDeliveryOptions()
    await button('立即发送').trigger('click')
    await settleBody()
    expect(wrapper.findAll('.confirmed-recipients li p').map(line => line.text())).toEqual([
      '你好 乙 +15550001006 公司乙 乙', '你好 甲 +15550001002 A&B 甲'
    ])
    expect(http.post).not.toHaveBeenCalled()
    http.post.mockResolvedValueOnce({ queue_id: 'queue_test', count: 2 })
    await wrapper.get('[data-testid="bulk-confirm-send"]').trigger('click')
    await settleBody()
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/whatsapp/group-messaging/send-confirmed', expect.objectContaining({
      confirmation_id: expect.any(String), recipients: [
        { lead_id: 'lead-2', name: '乙', phone: '+15550001006', company: '公司乙' },
        { lead_id: 'lead-1', name: '甲', phone: '+15550001002', company: 'A&B' }
      ]
    }))
  })

  it.each(['{{.email}}', '{{.company}}{{.company}}'])('阻止模板渲染为空或超长时提交整批 %s', async content => {
    templates = [{ ...activeTemplate, content }]
    leads[0].address = '甲'.repeat(2049)
    await openPage(BulkMessaging, { selectedIds: ['lead-1'] })
    await selectDeliveryOptions()
    expect(button('立即发送').element.disabled).toBe(true)
    expect(wrapper.get('#pane-send .el-alert').text()).toContain('正文')
    expect(http.post).not.toHaveBeenCalled()
  })

  it('手动改变核对过的收件人使待确认请求立即失效', async () => {
    await openConfirmation()
    wrapper.getComponent(ElTransfer).vm.$emit('update:modelValue', [])
    await settleBody()
    expect(wrapper.find('[data-testid="bulk-send-confirmation"]').exists()).toBe(false)
    expect(http.post).not.toHaveBeenCalled()
  })

  it('受理数量和确认名单不符时只刷新记录，不宣称成功或自动重发', async () => {
    const success = vi.spyOn(ElMessage, 'success')
    await openConfirmation()
    http.post.mockResolvedValueOnce({ queue_id: 'queue_partial', count: 0 })
    await wrapper.get('[data-testid="bulk-confirm-send"]').trigger('click')
    await settleBody()
    expect(success).not.toHaveBeenCalled()
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(wrapper.get('#pane-send .el-alert').text()).toContain('发送记录')
    expect(wrapper.getComponent(ElTransfer).props('modelValue')).toEqual([])
    expect(http.get).toHaveBeenLastCalledWith('/api/whatsapp/group-messaging/records', { page: 1, limit: 20 })
  })

  it('重新核对更新号码且找不到目标时清空名单，始终不创建任务', async () => {
    await openPage(BulkMessaging, { selectedIds: ['lead-1'] })
    leads = [{ id: 'lead-1', name: '甲', account: '+15550001055' }]
    const review = button('核对收件人')
    expect(review?.exists()).toBe(true)
    await review.trigger('click')
    await settle(wrapper)
    expect(wrapper.get('[data-testid="bulk-recipients"]').text()).toContain('+15550001055')
    leads = []
    await review.trigger('click')
    await settle(wrapper)
    expect(wrapper.getComponent(ElTransfer).props('modelValue')).toEqual([])
    expect(wrapper.find('[data-testid="bulk-recipients"]').exists()).toBe(false)
    expect(http.post).not.toHaveBeenCalled()
  })

  it('禁用模板仅保留在管理列表，示例预览支持重复的服务端变量并随重置清空', async () => {
    await openPage(BulkMessaging)
    const selector = wrapper.getComponent(ElSelect)
    expect(selector.findAllComponents({ name: 'ElOption' }).map(option => option.props('value'))).toEqual(['tmpl-5'])
    selector.vm.$emit('update:modelValue', 'tmpl-5')
    selector.vm.$emit('change', 'tmpl-5')
    await settle(wrapper)
    expect(wrapper.get('.preview-card iframe').attributes('srcdoc')).toContain('你好 张三，张三')
    await button('重置').trigger('click')
    expect(wrapper.get('.preview-card iframe').attributes('srcdoc')).toBeFalsy()
    await openTab('templates')
    const table = wrapper.get('#pane-templates .el-table__body')
    expect(table.text()).toContain('启用')
    expect(table.text()).toContain('禁用')
    expect(table.text()).toContain(fmtTime(activeTemplate.updated_at))
    expect(http.post).not.toHaveBeenCalled()
  })

  it('编辑取消再新建不会把新内容写进旧模板，也不发送旧模板的属性', async () => {
    await openPage(BulkMessaging)
    await openTab('templates')
    await button('编辑').trigger('click')
    await settleBody()
    await button('取消', wrapper.get('.el-dialog')).trigger('click')
    await settleBody()
    await button('新建模板').trigger('click')
    await settleBody()
    const dialog = wrapper.get('.el-dialog')
    const name = dialog.get('input.el-input__inner')
    expect(name.element.value).toBe('')
    expect(dialog.text()).toContain('新建模板')
    expect(dialog.text()).toContain('{{.name}}')
    await name.setValue('新模板')
    await dialog.get('textarea').setValue('新内容')
    await button('确定', dialog).trigger('click')
    await settleBody()
    expect(http.put).not.toHaveBeenCalled()
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/whatsapp/templates', {
      name: '新模板', content: '新内容', category: 'marketing', is_active: true, description: ''
    })
  })

  it('编辑已有模板时开关以 is_active 为准，提交一次且不附带旧值或只读字段', async () => {
    templates = [inactiveTemplate]
    await openPage(BulkMessaging)
    await openTab('templates')
    await button('编辑').trigger('click')
    await settleBody()
    const dialog = wrapper.get('.el-dialog')
    expect(dialog.get('.el-switch').classes()).not.toContain('is-checked')
    await dialog.get('.el-switch').trigger('click')
    await button('确定', dialog).trigger('click')
    await settleBody()
    expect(http.post).not.toHaveBeenCalled()
    expect(http.put).toHaveBeenCalledExactlyOnceWith('/api/whatsapp/templates/tmpl-6', {
      name: '旧版通知', content: inactiveTemplate.content, category: 'notification', is_active: true, description: '新客户'
    })
  })

  it('租户变化时关闭旧模板编辑并重新读取模板与历史', async () => {
    await openPage(BulkMessaging, { selectedIds: ['lead-1'] })
    await openTab('templates')
    await button('编辑').trigger('click')
    await settleBody()
    templates = []
    records = { data: [], total: 0 }
    userStore.setUserInfo({ id: 'operator-2', tenant_id: 44, role: 'admin' })
    await settleBody()
    expect(wrapper.get('#pane-templates').text()).not.toContain('欢迎通知')
    expect(wrapper.get('#pane-records').text()).not.toContain('queue_892')
    expect(wrapper.find('.el-dialog').isVisible()).toBe(false)
    expect(http.put).not.toHaveBeenCalled()
  })

  it('模板按已返回数据本地分页，普通用户只可查阅', async () => {
    templates = Array.from({ length: 21 }, (_, index) => ({ ...activeTemplate, id: `t-${index}`, name: `通知-${index}` }))
    await openPage(BulkMessaging, { role: 'user' })
    await openTab('templates')
    const pane = wrapper.get('#pane-templates')
    expect(pane.findAll('.el-table__body tbody tr')).toHaveLength(20)
    expect(button('新建模板', pane)).toBeUndefined()
    expect(button('编辑', pane)).toBeUndefined()
    expect(button('删除', pane)).toBeUndefined()
    pane.getComponent(ElPagination).vm.$emit('current-change', 2)
    await settle(wrapper)
    expect(pane.findAll('.el-table__body tbody tr')).toHaveLength(1)
    expect(pane.get('.el-table__body').text()).toContain('通知-20')
    expect(http.get.mock.calls.filter(([url]) => url === '/api/whatsapp/templates')).toHaveLength(1)
  })

  it('历史按队列标识区分，读服务端总数并保留后续页和详情', async () => {
    await openPage(BulkMessaging)
    await openTab('records')
    const pane = wrapper.get('#pane-records')
    expect(pane.text()).toContain('queue_892')
    expect(pane.text()).not.toContain('模板名称')
    expect(pane.get('.el-table__body').text()).toContain('已完成')
    const pager = pane.getComponent(ElPagination)
    expect(pager.props('total')).toBe(31)
    records = { data: [{ ...record, id: 'queue_792', queue_id: 'queue_792' }], total: 31, limit: 20, page: 2 }
    pager.vm.$emit('current-change', 2)
    await settle(wrapper)
    expect(http.get).toHaveBeenLastCalledWith('/api/whatsapp/group-messaging/records', { page: 2, limit: 20 })
    expect(pane.text()).not.toContain('queue_892')
    await button('详情', pane).trigger('click')
    await settleBody()
    const details = wrapper.get('.el-dialog')
    expect(details.text()).toContain('queue_792')
    expect(details.text()).toContain(fmtTime(record.updatedAt))
    expect(http.post).not.toHaveBeenCalled()
  })

  it('结果未确认的队列在列表和详情中提示先核实，不能按失败重发', async () => {
    records.data = [{ ...record, sentCount: 20, status: 'uncertain' }]
    await openPage(BulkMessaging)
    await openTab('records')
    const pane = wrapper.get('#pane-records')
    expect(pane.get('.el-table__body').text()).toContain('发送结果待核实')
    await button('详情', pane).trigger('click')
    await settleBody()
    expect(wrapper.get('.el-dialog').text()).toContain('发送结果待核实')
    expect(wrapper.get('.el-dialog').text()).toContain('避免重复发送')
    expect(http.post).not.toHaveBeenCalled()
  })

  it('历史快速翻页时迟到的响应不会替换当前页', async () => {
    records.total = 63
    await openPage(BulkMessaging)
    await openTab('records')
    const pane = wrapper.get('#pane-records')
    const pager = pane.findComponent(ElPagination)
    expect(pager.exists()).toBe(true)
    let finishSecondPage
    http.get.mockImplementationOnce(() => new Promise(resolve => { finishSecondPage = resolve }))
    pager.vm.$emit('current-change', 2)
    await settle(wrapper)
    records = { data: [{ ...record, queue_id: 'queue_313' }], total: 63, limit: 20, page: 3 }
    pager.vm.$emit('current-change', 3)
    await settle(wrapper)
    finishSecondPage({ data: [{ ...record, queue_id: 'queue_222' }], total: 63, limit: 20, page: 2 })
    await settle(wrapper)
    expect(pane.text()).toContain('queue_313')
    expect(pane.text()).not.toContain('queue_222')
  })
})
