import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import { createPinia } from 'pinia'
import { settle } from './settle-helper'
const api = vi.hoisted(() => ({ list: vi.fn(), detail: vi.fn(), events: vi.fn(), messages: vi.fn(), orders: vi.fn(), query: {} }))
vi.mock('@/api/customer360.js', () => ({ getCustomerList: api.list, getCustomerDetail: api.detail, getCustomerEvents: api.events, getCustomerMessages: api.messages, addCustomerTag: vi.fn(), removeCustomerTag: vi.fn() }))
vi.mock('@/api/integration.js', () => ({ getExternalOrdersByCustomer: api.orders }))
vi.mock('@/api/customerSession.js', () => ({ createSession: vi.fn(), sendMessage: vi.fn() }))
vi.mock('@/api/followupRecord.js', () => ({ followupRecordApi: { list: vi.fn().mockResolvedValue({ list: [] }), create: vi.fn() } }))
vi.mock('vue-router', () => ({ useRoute: () => ({ query: api.query }), useRouter: () => ({ push: vi.fn() }) }))

import Customer from '@/views/customer360/List.vue'
import ChannelSelect from '@/components/ChannelSelect.vue'
import ChannelAccountSelect from '@/components/ChannelAccountSelect.vue'
import { createSession, sendMessage } from '@/api/customerSession.js'
import { followupRecordApi } from '@/api/followupRecord.js'
import i18n from '@/i18n'
let wrapper
const customer = (id, name = `客户${id}`) => [String(id), { basic_info: { user_id: String(id), user_name: name, user_phone: '123', user_email: `${id}@example.test` } }]
const response = (entries, total) => ({ list: Object.fromEntries(entries), total })
const searchInput = () => wrapper.get('input[placeholder="搜索客户(姓名/手机/邮箱)"]')
beforeEach(() => {
  vi.clearAllMocks()
  api.query = {}
  api.list.mockImplementation(({ page, keyword }) => Promise.resolve(keyword
    ? response([customer('remote', '数据库命中客户')], 1)
    : response(page === 1 ? Array.from({ length: 20 }, (_, i) => customer(i + 1)) : [customer(21)], 21)))
  api.detail.mockImplementation(id => Promise.resolve({ basic_info: { user_id: id, user_name: `详情${id}`, user_phone: id }, tags: [] }))
  api.events.mockResolvedValue({ events: [] }); api.messages.mockResolvedValue({ message_history: [] }); api.orders.mockResolvedValue({ list: [] })
})
afterEach(() => { wrapper?.unmount(); ElMessage.closeAll() })
async function page() { wrapper = mount(Customer, { global: { plugins: [createPinia(), ElementPlus, i18n] } }); await settle(wrapper) }
describe('客户 360 服务端搜索分页和切换', () => {
  it('使用后端唯一客户总数，翻页请求服务端并直接展示当前页', async () => {
    await page()
    expect(api.list).toHaveBeenLastCalledWith({ page: 1, page_size: 20, keyword: '' })
    expect(wrapper.findAll('.el-table__row')).toHaveLength(20)
    expect(wrapper.get('.el-pagination__total').text()).toContain('21')
    await wrapper.get('.btn-next').trigger('click')
    await settle(wrapper)
    expect(api.list).toHaveBeenLastCalledWith({ page: 2, page_size: 20, keyword: '' })
    expect(wrapper.findAll('.el-table__row')).toHaveLength(1)
    expect(wrapper.text()).toContain('客户21')
    expect(wrapper.text()).not.toContain('客户20')
  })
  it('第二页搜索回首页，跨原始会话页命中仍展示且不进行二次本地过滤', async () => {
    await page()
    await wrapper.get('.btn-next').trigger('click')
    await settle(wrapper)
    await searchInput().setValue('  name@example.test  ')
    await settle(wrapper)
    expect(api.list).toHaveBeenLastCalledWith({ page: 1, page_size: 20, keyword: 'name@example.test' })
    expect(wrapper.findAll('.el-table__row')).toHaveLength(1)
    expect(wrapper.text()).toContain('数据库命中客户')
    expect(wrapper.find('.el-pagination').exists()).toBe(false)
    expect(api.list).toHaveBeenCalledTimes(3)
  })
  it('清空搜索重新获取第一页且恢复服务器总数', async () => {
    await page()
    await searchInput().setValue('13800138')
    await settle(wrapper)
    await searchInput().setValue('')
    await settle(wrapper)
    expect(api.list).toHaveBeenLastCalledWith({ page: 1, page_size: 20, keyword: '' })
    expect(wrapper.findAll('.el-table__row')).toHaveLength(20)
    expect(wrapper.get('.el-pagination__total').text()).toContain('21')
  })
  it('旧搜索迟到不能覆盖新搜索结果与总数', async () => {
    await page()
    let resolveOld
    api.list.mockReturnValueOnce(new Promise(resolve => { resolveOld = resolve }))
      .mockResolvedValueOnce(response([customer('new', '新搜索客户')], 41))
    await searchInput().setValue('旧搜索')
    await searchInput().setValue('新搜索')
    await settle(wrapper)
    resolveOld(response([customer('old', '旧搜索客户')], 99))
    await settle(wrapper)
    expect(wrapper.text()).toContain('新搜索客户')
    expect(wrapper.text()).not.toContain('旧搜索客户')
    expect(wrapper.get('.el-pagination__total').text()).toContain('41')
  })
  it('旧搜索失败不能清空新结果，新搜索失败不能残留上一页', async () => {
    await page()
    let rejectOld
    api.list.mockReturnValueOnce(new Promise((_, reject) => { rejectOld = reject }))
      .mockResolvedValueOnce(response([customer('new', '新搜索客户')], 1))
    await searchInput().setValue('旧搜索')
    await searchInput().setValue('新搜索')
    await settle(wrapper)
    rejectOld(new Error('controlled old failure'))
    await settle(wrapper)
    expect(wrapper.text()).toContain('新搜索客户')
    api.list.mockRejectedValueOnce(new Error('controlled current failure'))
    await searchInput().setValue('失败搜索')
    await settle(wrapper)
    expect(wrapper.findAll('.el-table__row')).toHaveLength(0)
    expect(wrapper.find('.el-pagination').exists()).toBe(false)
  })
  it('零匹配显示空列表和零分页', async () => {
    await page()
    api.list.mockResolvedValueOnce(response([], 0))
    await searchInput().setValue('不存在')
    await settle(wrapper)
    expect(wrapper.findAll('.el-table__row')).toHaveLength(0)
    expect(wrapper.text()).toContain('暂无客户')
    expect(wrapper.find('.el-pagination').exists()).toBe(false)
  })
  it('深链可加载当前列表页外客户，列表失败也不阻断详情', async () => {
    api.query = { id: 'deep-link' }
    api.list.mockRejectedValueOnce(new Error('controlled list failure'))
    await page()
    expect(api.detail).toHaveBeenCalledWith('deep-link')
    expect(wrapper.get('.customer-header').text()).toContain('详情deep-link')
  })
  it('旧客户详情迟到不能覆盖当前客户', async () => {
    await page()
    let resolveOld
    api.detail.mockReturnValueOnce(new Promise(resolve => { resolveOld = resolve }))
    const oldSelection = wrapper.vm.selectCustomer({ id: '1' })
    await wrapper.vm.selectCustomer({ id: '2' })
    resolveOld({ basic_info: { user_id: '1', user_name: '旧详情' } })
    await oldSelection
    await settle(wrapper)
    expect(wrapper.get('.customer-header').text()).toContain('详情2')
    expect(wrapper.text()).not.toContain('旧详情')
  })
  it('旧客户订单迟到不能覆盖当前客户', async () => {
    await page()
    let resolveOld
    api.orders.mockReturnValueOnce(new Promise(r => { resolveOld = r })).mockResolvedValueOnce({ list: [{ order_id: 'current-order', total_amount: 100 }] })
    await wrapper.vm.selectCustomer({ id: '1' })
    await wrapper.vm.selectCustomer({ id: '2' })
    wrapper.vm.activeTab = 'orders'
    resolveOld({ list: [{ order_id: 'old-order' }] })
    await settle(wrapper)
    expect(wrapper.text()).toContain('current-order')
    expect(wrapper.text()).not.toContain('old-order')
  })
  it('等待会话期间换客户不能将新草稿发入旧会话或关闭新窗口', async () => {
    const previous = Promise.withResolvers()
    createSession.mockReturnValueOnce(previous.promise)
    await page()
    await wrapper.vm.selectCustomer({ id: '1' })
    wrapper.vm.contactCustomer()
    wrapper.vm.contactForm.content = '第一份草稿'
    const sending = wrapper.vm.submitContact()
    expect(createSession).toHaveBeenCalledWith(expect.objectContaining({ user_id: '1' }))
    await wrapper.vm.selectCustomer({ id: '2' })
    wrapper.vm.contactCustomer()
    wrapper.vm.contactForm.content = '第二份草稿'
    previous.resolve({ id: 'old' })
    await sending
    expect(sendMessage).not.toHaveBeenCalled()
    expect(wrapper.vm.contactVisible).toBe(true)
  })
  it('会话创建期间取消再打开不会发送新草稿', async () => {
    const previous = Promise.withResolvers()
    createSession.mockReturnValueOnce(previous.promise)
    await page()
    await wrapper.vm.selectCustomer({ id: '1' })
    wrapper.vm.contactCustomer()
    wrapper.vm.contactForm.content = '原稿'
    const sending = wrapper.vm.submitContact()
    wrapper.vm.contactVisible = false
    wrapper.vm.contactCustomer()
    wrapper.vm.contactForm.content = '新草稿'
    previous.resolve({ id: 'first' })
    await sending
    expect(sendMessage).not.toHaveBeenCalled()
    expect(wrapper.vm.contactVisible).toBe(true)
    createSession.mockResolvedValueOnce({ id: 'second' })
    await wrapper.vm.submitContact()
    expect(sendMessage).toHaveBeenCalledExactlyOnceWith({ sessionId: 'second', content: '新草稿', sender_type: 'agent' })
    expect(wrapper.vm.contactVisible).toBe(false)
  })
  it('旧跟进提交迟到不能关闭新客户草稿或重新加载新客户记录', async () => {
    const previous = Promise.withResolvers()
    followupRecordApi.create.mockReturnValueOnce(previous.promise)
    await page()
    await wrapper.vm.selectCustomer({ id: '1' })
    wrapper.vm.openFollowupRecordDialog()
    wrapper.vm.followupRecordForm.content = '旧跟进'
    const creating = wrapper.vm.submitFollowupRecord()
    expect(followupRecordApi.create).toHaveBeenCalledWith(expect.objectContaining({ customer_id: '1' }))
    await wrapper.vm.selectCustomer({ id: '2' })
    wrapper.vm.openFollowupRecordDialog()
    wrapper.vm.followupRecordForm.content = '新跟进'
    previous.resolve({})
    await creating
    expect(wrapper.vm.followupRecordDialogVisible).toBe(true)
    expect(followupRecordApi.list).toHaveBeenCalledTimes(2)
  })
  it('无匹配时撤回旧客户的联系和跟进入口', async () => {
    await page()
    await wrapper.get('.el-table__row').trigger('click')
    await settle(wrapper)
    expect(wrapper.text()).toContain('联系客户')
    api.list.mockResolvedValueOnce(response([], 0))
    await searchInput().setValue('无匹配')
    await settle(wrapper)
    expect(wrapper.text()).toContain('暂无客户')
    expect(wrapper.text()).toContain('请从左侧选择客户')
    expect(wrapper.text()).not.toContain('联系客户')
    expect(wrapper.text()).not.toContain('新增记录')
  })
  it('翻页后迟到的原客户详情不能再触发订单加载', async () => {
    await page()
    const previous = Promise.withResolvers()
    api.detail.mockReturnValueOnce(previous.promise)
    await wrapper.get('.el-table__row').trigger('click')
    await wrapper.get('.btn-next').trigger('click')
    previous.resolve({ basic_info: { user_id: '1', user_name: '第一位客户' } })
    await settle(wrapper)
    expect(wrapper.text()).toContain('客户21')
    expect(wrapper.text()).not.toContain('第一位客户')
    expect(api.orders).not.toHaveBeenCalled()
  })
  it('首页初次加载迟到时不能用深链覆盖手动搜索', async () => {
    api.query = { id: 'old' }
    const initial = Promise.withResolvers()
    api.list.mockReturnValueOnce(initial.promise)
    await page()
    await searchInput().setValue('新查询')
    initial.resolve(response([], 0))
    await settle(wrapper)
    expect(wrapper.text()).toContain('数据库命中客户')
    expect(api.detail).not.toHaveBeenCalled()
  })
  it.each(['feishu', ''])('切换渠道到「%s」时清掉原账号并仅请求一次首页', async channel => {
    await page()
    const source = wrapper.getComponent(ChannelSelect)
    const account = wrapper.getComponent(ChannelAccountSelect)
    source.vm.$emit('update:modelValue', 'qq')
    account.vm.$emit('update:modelValue', 17)
    await wrapper.get('input[placeholder="行业"]').setValue('零售')
    await wrapper.get('input[placeholder="公司ID"]').setValue('8')
    await settle(wrapper)
    await wrapper.get('.btn-next').trigger('click')
    await settle(wrapper)
    expect(api.list).toHaveBeenLastCalledWith(expect.objectContaining({ page: 2, source_account_id: 17 }))
    api.list.mockClear()
    source.vm.$emit('update:modelValue', channel)
    await settle(wrapper)
    expect(api.list.mock.calls).toEqual([[{ page: 1, page_size: 20, keyword: '', source_channel: channel || undefined, industry: '零售', company_id: '8' }]])
    expect(account.props('modelValue')).toBeFalsy()
  })
  it('主资料失败不能显示伪造客户详情', async () => {
    await page()
    api.detail.mockRejectedValue(new Error('controlled failure'))
    await wrapper.vm.selectCustomer({ id: '1' })
    await settle(wrapper)
    expect(wrapper.find('.customer-header').exists()).toBe(false)
    expect(wrapper.text()).toContain('请从左侧选择客户')
  })
  it('按消息发送者和原始渠道展示沟通记录', async () => {
    api.messages.mockResolvedValueOnce({ message_history: [
      { sender_type: 'customer', platform: 'qq', content: '客户发言' },
      { sender_type: 'agent', platform: 'qq', content: '客服回复' }
    ] })
    await page()
    await wrapper.vm.selectCustomer({ id: '1' })
    wrapper.vm.activeTab = 'communications'
    await settle(wrapper)
    const items = wrapper.findAll('.el-timeline-item')
    expect(items).toHaveLength(2)
    expect(items[0].text()).toContain('QQ - 客户')
    expect(items[0].text()).toContain('客户发言')
    expect(items[1].text()).toContain('QQ - 我方')
    expect(items[1].text()).toContain('客服回复')
  })
})
