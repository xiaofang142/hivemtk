import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import ElementPlus, { ElMessage, ElMessageBox, ElTable } from 'element-plus'
import i18n from '@/i18n'
import { useUserStore } from '@/stores/user'
import { createPageTours } from '@/config/onboarding/pageTours'
import Cloud from '@/views/whatsappCloud/WhatsappCloudAccount.vue'
import Accounts from '@/views/whatsapp/WhatsappAccount.vue'
import Drafts from '@/views/whatsapp/WhatsappDrafts.vue'
import { settle } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))
const cloudPath = '/api/whatsapp-cloud/accounts'
const draftPath = '/api/whatsapp/drafts'
const account = { id: 1, account_name: '合成账号', phone_number_id: '123', whatsapp_business_id: '456', status: 1, ai_agent_enabled: true }
const draft = { id: '00000000-0000-4000-8000-000000000001', title: '预约', content: '您好' }
let wrapper, user
const locale = i18n.global.locale.value

beforeEach(() => {
  i18n.global.locale.value = 'zh'
  http.get.mockImplementation(async url => {
    if (url === cloudPath) return Array.from({ length: 11 }, (_, index) => ({ ...account, id: index + 1 }))
    if (url === `${cloudPath}/1`) return { ...account, access_token: 'mock', app_secret: 'mock', verify_token: 'mock' }
    if (url === '/api/whatsapp/accounts') return [{ id: 'personal-1', name: '旧账号', status: 'pending' }]
    if (url === draftPath) return { list: [draft], total: 32 }
    throw Error(url)
  })
})

async function open(component, role = 'admin') {
  const pinia = createPinia()
  user = useUserStore(pinia)
  user.setUserInfo({ id: 'alice', tenant_id: 2, role })
  wrapper = mount(component, { attachTo: document.body, global: {
    plugins: [pinia, ElementPlus, i18n], stubs: { AgentBindingDialog: true }
  } })
  await settle(wrapper)
  return wrapper.vm
}

afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
  document.body.innerHTML = ''
  i18n.global.locale.value = locale
  localStorage.clear()
  vi.restoreAllMocks()
  vi.resetAllMocks()
})

describe('WhatsApp 账号管理', () => {
  it.each(['admin', 'staff'])('个人版历史记录只读，Cloud 仅供管理员进入 %s', async role => {
    await open(Accounts, role)
    expect(wrapper.text()).toContain('旧账号')
    expect(wrapper.text()).not.toMatch(/添加账号|绑定AI|刷新状态/)
    expect(wrapper.text().includes('前往 WhatsApp Cloud')).toBe(role === 'admin')
    const tour = createPageTours(i18n.global.t)['/whatsapp/account']
    expect(wrapper.find(tour.steps[1].element).exists()).toBe(true)
  })

  it('无管理权限时不读取 Cloud 账号', async () => {
    await open(Cloud, 'staff')
    expect(http.get).not.toHaveBeenCalled()
    expect(wrapper.text()).not.toContain('新增账号')
  })

  it('整组返回时按当前页切片，重新加载失败时清空总数和行', async () => {
    const page = await open(Cloud)
    expect(wrapper.getComponent(ElTable).props('data')).toHaveLength(10)
    page.handlePage(2)
    await settle(wrapper)
    expect(wrapper.getComponent(ElTable).props('data').map(row => row.id)).toEqual([11])
    expect(http.get).toHaveBeenCalledTimes(1)
    http.get.mockRejectedValueOnce(Error('offline'))
    await page.loadData()
    expect(page.total).toBe(0)
    expect(page.tableData).toEqual([])
  })

  it('编辑只更新可写字段，留空保留三项原凭据', async () => {
    const page = await open(Cloud)
    await page.openEdit(account)
    await settle(wrapper)
    expect(page.form).toMatchObject({ access_token: '', app_secret: '', verify_token: '' })
    expect(document.body.textContent).not.toContain('备注')
    expect(document.body.textContent).toContain('启用接收')
    expect(document.querySelector('input[placeholder="WhatsApp 电话号码 ID"]').readOnly).toBe(true)
    expect(document.querySelector('input[placeholder="WhatsApp Business Account ID"]').readOnly).toBe(true)
    page.form.name = ' 已更新 '
    page.form.webhook_enabled = true
    await page.submit()
    expect(http.put.mock.calls).toEqual([[`${cloudPath}/1`, { account_name: '已更新', ai_agent_enabled: true, webhook_enabled: true }]])
  })

  it('新建验证必要字段且一次只保存一份，回调地址必须有识别码', async () => {
    const page = await open(Cloud)
    page.openCreate()
    Object.assign(page.form, { name: ' 名称 ', phone_number_id: ' 123 ', whatsapp_business_id: ' 456 ' })
    await page.submit()
    expect(http.post).not.toHaveBeenCalled()
    page.form.access_token = ' mock '
    await Promise.all([page.submit(), page.submit()])
    expect(http.post.mock.calls).toEqual([[cloudPath, { account_name: '名称', phone_number_id: '123', whatsapp_business_id: '456', access_token: 'mock', ai_agent_enabled: false, webhook_enabled: false }]])
    expect(page.callbackUrl(1, '')).toBe('')
    expect(page.callbackUrl(1, 'a+b')).toMatch(/\/api\/webhook\/whatsapp\/1\?identify_code=a%2Bb$/)
  })

  it('迟到的账号详情不能覆盖新建表单或把其他账号载入编辑器', async () => {
    const page = await open(Cloud)
    const first = Promise.withResolvers()
    http.get.mockReturnValueOnce(first.promise)
    const loading = page.openEdit(account)
    page.openCreate()
    page.form.name = '当前输入'
    first.resolve(account)
    await loading
    expect(page.form.name).toBe('当前输入')
    page.dialogVisible = false
    http.get.mockResolvedValueOnce({ ...account, id: 2 })
    await page.openEdit(account)
    expect(page.dialogVisible).toBe(false)
  })

  it('测试消息只提交一次，按 to_phone 提交，提示受理', async () => {
    const page = await open(Cloud)
    const success = vi.spyOn(ElMessage, 'success')
    page.openTestSend(account)
    Object.assign(page.testForm, { to: ' 15550001001 ', content: '原文 ' })
    http.post.mockResolvedValue(null)
    await Promise.all([page.submitTestSend(), page.submitTestSend()])
    expect(http.post.mock.calls).toEqual([[`${cloudPath}/1/test-send`, { to_phone: '15550001001', content: '原文 ' }]])
    expect(success).toHaveBeenCalledWith(expect.stringContaining('已受理'))
  })

  it('空白正文不投递，切换身份后失效的发送不能关闭当前对话框', async () => {
    const page = await open(Cloud)
    page.openTestSend(account)
    Object.assign(page.testForm, { to: '15550001001', content: '  ' })
    await page.submitTestSend()
    expect(http.post).not.toHaveBeenCalled()
    const first = Promise.withResolvers()
    http.post.mockReturnValueOnce(first.promise)
    page.testForm.content = '第一条'
    const sending = page.submitTestSend()
    user.setUserInfo({ id: 'bob', tenant_id: 3, role: 'admin' })
    await settle(wrapper)
    expect(page.testVisible).toBe(false)
    page.openTestSend({ ...account, id: 2 })
    first.resolve(null)
    await sending
    expect(page.testVisible).toBe(true)
  })
})

describe('WhatsApp 文本草稿', () => {
  it('员工只读', async () => {
    const page = await open(Drafts, 'staff')
    expect(wrapper.text()).toContain('预约')
    expect(wrapper.text()).not.toMatch(/新建草稿|编辑|删除/)
    page.openEdit(draft)
    expect(page.dialogVisible).toBe(false)
  })

  it('搜索回首页，失败清除旧行和总数', async () => {
    const page = await open(Drafts)
    page.pagination.page = 3
    page.search.title = ' 预约 '
    http.get.mockRejectedValueOnce(Error('offline'))
    await wrapper.get('.search-form button.el-button').trigger('click')
    await settle(wrapper)
    expect(http.get).toHaveBeenLastCalledWith(draftPath, { params: { title: '预约', page: 1, page_size: 10 } })
    expect(page.pagination.total).toBe(0)
    expect(page.drafts).toEqual([])
  })

  it('旧查询完成时不覆盖新结果', async () => {
    const page = await open(Drafts)
    const first = Promise.withResolvers()
    http.get.mockReturnValueOnce(first.promise)
    const pending = page.load()
    await page.load()
    first.resolve({ list: [], total: 0 })
    await pending
    expect(page.drafts).toEqual([draft])
    expect(page.pagination.total).toBe(32)
  })

  it('缺少 ID 的编辑不能降级成创建', async () => {
    const page = await open(Drafts)
    page.openEdit({ ...draft, id: '' })
    expect(page.dialogVisible).toBe(false)
  })

  it('提交锁覆盖表单验证，迟到保存不能关闭另一份草稿', async () => {
    const page = await open(Drafts)
    page.openEdit(draft)
    await settle(wrapper)
    const pending = Promise.withResolvers()
    http.put.mockReturnValue(pending.promise)
    const saved = Promise.all([page.submit(), page.submit()])
    await settle(wrapper)
    expect(http.put.mock.calls).toEqual([[`${draftPath}/${draft.id}`, { title: draft.title, content: draft.content }]])
    page.dialogVisible = false
    await settle(wrapper)
    page.openCreate()
    page.form.title = '新输入'
    pending.resolve(draft)
    await saved
    expect(page.dialogVisible).toBe(true)
    expect(page.form.title).toBe('新输入')
  })

  it('权限撤回后终止删除确认并清空编辑器', async () => {
    const page = await open(Drafts)
    const pending = Promise.withResolvers()
    vi.spyOn(ElMessageBox, 'confirm').mockReturnValue(pending.promise)
    page.openEdit(draft)
    const deletion = page.confirmDelete(draft)
    user.setUserInfo({ id: 'alice', tenant_id: 2, role: 'staff' })
    await settle(wrapper)
    pending.resolve('confirm')
    await deletion
    expect(http.delete).not.toHaveBeenCalled()
    expect(page.dialogVisible).toBe(false)
  })
})
