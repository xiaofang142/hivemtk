import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import { markUserReported } from '@/utils/errorReporting'
import { fmtTime } from '@/utils/time'
import DialogueMemoryList from '@/views/dialogueMemory/List.vue'
import { settle } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))

const list = vi.fn()
const short = vi.fn()
const long = vi.fn()
const context = vi.fn()
const readers = { list, short, long, context }
const customer = 'group:abc/123'
const first = 'chat-A?channel=app&thread=1'
const second = 'chat-B'
const zeroTime = '0001-01-01T08:05:43+08:05'
const sentAt = '2026-11-10T12:04:00+08:00'
const memory = (sessionId = first, fields = {}) => ({
  id: sessionId === first ? 1 : 2, session_id: sessionId, customer_id: customer,
  customer_name: '客户甲', purchase_intent: '', summary: '', key_facts: {},
  message_count: 12, intent_trail: [], objections: [], sop_history: [],
  last_active_at: zeroTime, updated_at: sentAt, ...fields
})
const page = (rows, total = rows.length) => ({ list: rows, total, page: 1, page_size: 20 })
let wrapper

beforeEach(() => {
  vi.resetAllMocks()
  i18n.global.locale.value = 'zh'
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
  http.get.mockImplementation((url, params) => readers[url.split('/').pop()](params))
  list.mockImplementation(async ({ customer_id }) => customer_id ? page([memory(), memory(second)]) : page([]))
  short.mockResolvedValue([])
  long.mockImplementation(async ({ session_id }) => memory(session_id))
  context.mockResolvedValue({ context: '会话上下文' })
})

afterEach(() => {
  wrapper.unmount()
  vi.restoreAllMocks()
})

async function openPage() {
  wrapper = mount(DialogueMemoryList, {
    attachTo: document.body,
    global: {
      plugins: [ElementPlus, i18n],
      stubs: {
        ElDialog: {
          props: ['modelValue'],
          emits: ['close', 'update:modelValue'],
          template: `<section v-if="modelValue" role="dialog"><button class="close" @click="$emit('close'); $emit('update:modelValue', false)">关闭</button><slot /></section>`
        }
      }
    }
  })
  await settle(wrapper)
}

async function query(customerId = customer) {
  await wrapper.get('.header-controls input').setValue(customerId)
  await wrapper.get('.header-controls button').trigger('click')
  await settle(wrapper)
}

async function openRow(index = 1, build = false) {
  await wrapper.get(`.el-table__body tr:nth-child(${index}) button:${build ? 'last' : 'first'}-of-type`).trigger('click')
  await settle(wrapper)
}

async function closeDetail() {
  await wrapper.get('.close').trigger('click')
  await settle(wrapper)
}

const dialog = () => wrapper.get('[role="dialog"]')
const radio = level => dialog().get(`input[type="radio"][value="${level}"]`)

describe('按客户精确查询记忆', () => {
  it('会话客户标识与另一位客户的档案主键同号时，列表和详情只显示记忆中的标识与姓名', async () => {
    const sessionCustomer = memory(first, { customer_id: '1042', customer_name: '会话用户甲' })
    http.get.mockImplementation((url, params) => {
      if (url === '/api/manage/leads/customers') return Promise.resolve({ list: [{ id: 1042, name: '同号档案乙' }] })
      return readers[url.split('/').pop()](params)
    })
    list.mockResolvedValueOnce(page([sessionCustomer]))
    long.mockResolvedValueOnce({ ...sessionCustomer })
    await openPage()
    await query('1042')
    expect(wrapper.get('.customer-id').text()).toBe('1042')
    expect(wrapper.get('.customer-name').text()).toBe('会话用户甲')
    await openRow()
    expect.soft(dialog().get('.el-descriptions__content').text()).toBe('1042')
    expect.soft(dialog().text()).toContain('会话用户甲')
    expect.soft(wrapper.text()).not.toContain('同号档案乙')
    expect(http.get.mock.calls).toEqual(expect.arrayContaining([
      ['/api/memory/list', { customer_id: '1042', page: 1, page_size: 20 }],
      ['/api/memory/short', { session_id: first }],
      ['/api/memory/long', { session_id: first }]
    ]))
    expect(http.get).toHaveBeenCalledTimes(3)
    expect(http.post).not.toHaveBeenCalled()
  })

  it.each([['zh', '会话客户标识'], ['en', 'Session user ID']])('查询提示和列表表头说明会话标识来源（%s）', async (locale, label) => {
    i18n.global.locale.value = locale
    await openPage()
    const input = wrapper.get('.header-controls input')
    expect(input.attributes('placeholder')).toContain(label)
    expect(input.attributes('aria-label')).toBe(label)
    expect(wrapper.get('.subtitle').text()).toMatch(/user_id.*one_id/)
    expect(wrapper.get('.el-table__header').text()).toContain(label)
    expect(http.get).not.toHaveBeenCalled()
  })

  it('不以空值查全库，限制 128 个字符，保留原始业务 ID，并明确总条数和本页统计', async () => {
    await openPage()
    await query('   ')
    await query('客'.repeat(129))
    expect(list).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('128')
    list.mockResolvedValueOnce(page([memory(first, { purchase_intent: 'high', objections: ['价格高'] }), memory(second)], 21))
    await query(`  ${customer}  `)
    expect(list).toHaveBeenCalledExactlyOnceWith({ customer_id: customer, page: 1, page_size: 20 })
    expect(wrapper.get('.stats-row').text()).toContain('21查询记忆总数')
    expect(wrapper.get('.stat-high').text()).toContain('1本页高意向记忆')
    expect(wrapper.get('.stat-objection').text()).toContain('1本页异议记录')
    expect(wrapper.get('.el-table__body').text()).toContain(first)
    expect(wrapper.get('.el-table__body').text()).toContain(second)
    expect(wrapper.get('.el-table__body').text()).not.toContain('1-01-01')
    list.mockResolvedValueOnce({ ...page([memory('page-two')], 21), page: 2 })
    await wrapper.get('.btn-next').trigger('click')
    await settle(wrapper)
    expect(list).toHaveBeenLastCalledWith({ customer_id: customer, page: 2, page_size: 20 })
    expect(wrapper.get('.el-table__body').text()).toContain('page-two')
    expect(wrapper.get('.el-table__body').text()).not.toContain(first)
  })

  it.each([page([], 1), page([memory(), memory()]), { ...page([]), page: 2 }, { ...page([]), list: null }])('拒绝总数、主键、页码或列表异常的响应 %#', async response => {
    await openPage()
    list.mockResolvedValueOnce(response)
    await query()
    expect(wrapper.text()).toContain('加载记忆列表失败')
    expect(wrapper.text()).not.toContain('该客户暂无记忆')
    expect(wrapper.get('.stat-value').text()).toBe('-')
  })

  it('更改客户即清空旧行、统计和翻页，旧响应不能覆盖新客户的空结果', async () => {
    await openPage()
    await query()
    const pending = Promise.withResolvers()
    list.mockReturnValueOnce(pending.promise).mockResolvedValueOnce(page([]))
    await query()
    await wrapper.get('.header-controls input').setValue('new')
    expect(wrapper.text()).not.toContain('客户甲')
    expect(wrapper.find('.el-pagination').exists()).toBe(false)
    await query('new')
    pending.resolve(page([memory()]))
    await settle(wrapper)
    expect(wrapper.text()).toContain('该客户暂无记忆')
    expect(wrapper.text()).not.toContain('客户甲')
  })

  it('读取失败及错客户的响应均不展示为零条，刷新成功才恢复统计', async () => {
    await openPage()
    await query()
    list.mockRejectedValueOnce(markUserReported(new Error('403')))
    await query()
    expect(wrapper.text()).toContain('加载记忆列表失败')
    expect(wrapper.text()).not.toContain('客户甲')
    expect(wrapper.get('.stat-value').text()).toBe('-')
    expect(ElMessage.error).not.toHaveBeenCalled()
    await query('wrong-customer')
    expect(wrapper.text()).toContain('加载记忆列表失败')
    expect(wrapper.text()).not.toContain('客户甲')
    list.mockResolvedValueOnce(page([]))
    await wrapper.get('.header-actions button').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.stat-value').text()).toBe('0')
    expect(wrapper.text()).toContain('该客户暂无记忆')
  })
})

describe('对话记忆的会话归属和内容', () => {
  it('两个账号的渠道用户同号，详情和上下文仅使用选中的客服会话键', async () => {
    const selected = memory('sess_chat_account-b_1042', { customer_id: '1042', summary: '乙账号摘要' })
    const sibling = memory('sess_chat_account-a_1042', { id: 1, customer_id: '1042', summary: '甲账号摘要' })
    list.mockResolvedValueOnce(page([sibling, selected]))
    short.mockResolvedValueOnce([{ role: 'user', content: '乙账号消息', timestamp: sentAt }])
    long.mockResolvedValueOnce(selected)
    context.mockResolvedValueOnce({ context: '乙账号摘要\n乙账号消息' })
    await openPage()
    await query('1042')
    await openRow(2, true)
    const session = { session_id: selected.session_id }
    expect(short).toHaveBeenCalledExactlyOnceWith(session)
    expect(long).toHaveBeenCalledExactlyOnceWith(session)
    expect(context).toHaveBeenCalledExactlyOnceWith(session)
    expect(dialog().get('.msg-content').text()).toBe('乙账号消息')
    expect(dialog().text()).toContain('乙账号摘要')
    expect(dialog().text()).not.toContain('甲账号摘要')
    expect(dialog().get('textarea').element.value).toBe('乙账号摘要\n乙账号消息')
    expect(http.post).not.toHaveBeenCalled()
  })

  it('列表行已失效时，只读返回的空长期记忆不能授权展示短期消息、构建或写入', async () => {
    await openPage()
    await query()
    long.mockResolvedValueOnce(memory(first, { id: 0, customer_id: '', customer_name: '', message_count: 0 }))
    short.mockResolvedValueOnce([{ role: 'user', content: '未核对的消息', timestamp: sentAt }])
    await openRow(1, true)
    expect(dialog().text()).toContain('加载长期记忆失败')
    expect(dialog().text()).not.toContain('未核对的消息')
    expect(dialog().get('.context-bar button').element.disabled).toBe(true)
    expect(dialog().find('input[type="radio"]:enabled').exists()).toBe(false)
    expect(context).not.toHaveBeenCalled()
    expect(http.post).not.toHaveBeenCalled()
  })

  it('列表构建按钮直接展示所选会话的上下文，长短期请求只带 session_id', async () => {
    await openPage()
    await query()
    await openRow(2, true)
    expect(http.get).toHaveBeenCalledWith('/api/memory/context', { session_id: second })
    expect(http.get).toHaveBeenCalledWith('/api/memory/short', { session_id: second })
    expect(http.get).toHaveBeenCalledWith('/api/memory/long', { session_id: second })
    expect(http.get).toHaveBeenCalledTimes(4)
    expect(dialog().get('.el-descriptions__content').text()).toBe(customer)
    expect(dialog().text()).toContain(second)
    expect(dialog().get('textarea').element.value).toBe('会话上下文')
  })

  it('空白或超长会话保留记忆行和原因，禁用详情、构建与写操作', async () => {
    await openPage()
    list.mockResolvedValueOnce(page([memory('  '), memory('会'.repeat(121), { id: 3 }), memory(' chat-A ', { id: 4 })]))
    await query()
    expect(wrapper.get('.el-table__body').text()).toContain('缺少会话 ID')
    expect(wrapper.get('.el-table__body').text()).toContain('120')
    expect(wrapper.get('.el-table__body').text()).toContain('首尾空白')
    expect(wrapper.find('.el-table__body button:not([disabled])').exists()).toBe(false)
    expect(http.get).toHaveBeenCalledTimes(1)
    expect(http.post).not.toHaveBeenCalled()
  })

  it('展示 DTO 消息和最新长期记忆内容，零值时间不冒充实际活跃时间', async () => {
    await openPage()
    await query()
    short.mockResolvedValueOnce([{ role: 'user', content: '请报价', timestamp: sentAt }, { role: 'ai', content: '好的', timestamp: zeroTime }])
    long.mockResolvedValueOnce(memory(first, {
      summary: '新摘要', budget: '三千', demand: '演示', last_action: '报价', next_action_suggestion: '明日回访',
      key_facts: { count: 0, decision: { owner: '采购经理' } }, objections: [{ type: 'price', content: '太贵', time: sentAt }, '周期长'],
      intent_trail: ['price_inquiry', { intent: 'purchase', confidence: 0 }], sop_history: ['报价跟进'], purchase_intent: 'medium'
    }))
    await openRow()
    expect(short).toHaveBeenCalledExactlyOnceWith({ session_id: first })
    expect(dialog().get('.msg-content').text()).toBe('请报价')
    expect(dialog().get('.msg-time').text()).toBe(fmtTime(sentAt))
    expect(dialog().get('.message-item.ai .msg-time').text()).toBe('-')
    expect(dialog().get('.el-descriptions').text()).not.toContain(fmtTime(sentAt))
    expect(dialog().text()).toMatch(/新摘要.*三千.*演示.*报价.*明日回访/)
    expect(dialog().text()).toContain('采购经理')
    expect(dialog().text()).not.toContain('[object Object]')
    expect(dialog().text()).toMatch(/price.*太贵.*周期长.*价格咨询.*购买意向.*0%.*报价跟进/)
    expect(radio('medium').element.checked).toBe(true)
  })

  it('切换会话先清空旧内容，过期消息、摘要、上下文和错误不进入新弹窗', async () => {
    await openPage()
    await query()
    const oldMessages = Promise.withResolvers()
    const oldSummary = Promise.withResolvers()
    const oldContext = Promise.withResolvers()
    short.mockReturnValueOnce(oldMessages.promise).mockResolvedValueOnce([{ role: 'user', content: '第二条' }])
    long.mockReturnValueOnce(oldSummary.promise).mockResolvedValueOnce(memory(second, { summary: '第二份' }))
    await openRow()
    await closeDetail()
    context.mockReturnValueOnce(oldContext.promise)
    await openRow(2)
    await dialog().get('.context-bar button').trigger('click')
    await closeDetail()
    const current = Promise.withResolvers()
    short.mockReturnValueOnce(current.promise)
    await openRow()
    expect(dialog().text()).not.toMatch(/第二条|第二份/)
    oldMessages.resolve([{ role: 'user', content: '旧消息' }])
    oldSummary.reject(new Error('expired'))
    oldContext.resolve({ context: '旧上下文' })
    await settle(wrapper)
    expect(dialog().text()).not.toMatch(/旧消息|加载长期记忆失败|暂无短期记忆消息/)
    expect(dialog().find('textarea').exists()).toBe(false)
    expect(ElMessage.error).not.toHaveBeenCalled()
    expect(ElMessage.success).not.toHaveBeenCalled()
    current.resolve([])
    await settle(wrapper)
    expect(dialog().text()).toContain('暂无短期记忆消息')
  })

  it('短期失败、长期无摘要、上下文空壳和构建失败分别显示，重试清空旧上下文', async () => {
    await openPage()
    await query()
    short.mockRejectedValueOnce(markUserReported(new Error('404')))
    await openRow()
    expect(dialog().text()).toContain('加载短期记忆失败')
    expect(dialog().text()).not.toContain('暂无短期记忆消息')
    expect(dialog().text()).toContain('暂无长期记忆摘要')
    await dialog().get('.context-bar button').trigger('click')
    await settle(wrapper)
    expect(dialog().get('textarea').element.value).toBe('会话上下文')
    context.mockRejectedValueOnce(markUserReported(new Error('404')))
    await dialog().get('.context-bar button').trigger('click')
    await settle(wrapper)
    expect(dialog().find('textarea').exists()).toBe(false)
    expect(dialog().text()).toContain('构建上下文失败')
    context.mockResolvedValueOnce({ context: '【客户长期记忆】\n\n【最近对话】\n' })
    await dialog().get('.context-bar button').trigger('click')
    await settle(wrapper)
    expect(dialog().text()).toContain('暂无上下文内容')
    expect(ElMessage.error).not.toHaveBeenCalled()
  })

  it.each([{ session_id: second }, { customer_id: 'other' }, { id: 99 }])('拒绝不属于该行的长期记忆 %o，阻止后续构建和写入', async fields => {
    await openPage()
    await query()
    const verification = Promise.withResolvers()
    long.mockReturnValueOnce(verification.promise)
    short.mockResolvedValueOnce([{ role: 'user', content: '待核对消息', timestamp: sentAt }])
    await openRow(1, true)
    expect(dialog().text()).not.toContain('待核对消息')
    verification.resolve(memory(first, { ...fields, summary: '其他记录' }))
    await settle(wrapper)
    expect(dialog().text()).toContain('加载长期记忆失败')
    expect(dialog().text()).not.toMatch(/其他记录|暂无长期记忆摘要|待核对消息/)
    expect(dialog().find('input[type="radio"]:enabled').exists()).toBe(false)
    expect(context).not.toHaveBeenCalled()
  })

  it('长期记忆请求失败时保留独立读取成功的短消息，重试后清除错误并继续构建', async () => {
    await openPage()
    await query()
    short.mockResolvedValue([{ role: 'ai', content: '会话回复', timestamp: sentAt }])
    long.mockRejectedValueOnce(markUserReported(new Error('404')))
    await openRow(1, true)
    expect(dialog().text()).toContain('加载长期记忆失败')
    expect(dialog().text()).toContain('会话回复')
    expect(context).not.toHaveBeenCalled()
    await dialog().get('.context-bar .el-alert button').trigger('click')
    await settle(wrapper)
    expect(dialog().text()).not.toContain('加载长期记忆失败')
    expect(dialog().get('textarea').element.value).toBe('会话上下文')
  })

  it('内容格式异常不能作为空消息或空上下文，重试短期读取不重取长期记忆', async () => {
    await openPage()
    await query()
    short.mockResolvedValueOnce({ messages: [] })
    context.mockResolvedValueOnce({ content: '未知格式' })
    await openRow(1, true)
    expect(dialog().text()).toContain('加载短期记忆失败')
    expect(dialog().text()).toContain('构建上下文失败')
    expect(dialog().text()).not.toMatch(/暂无短期记忆消息|暂无上下文内容/)
    await dialog().get('.message-stream .el-alert button').trigger('click')
    await settle(wrapper)
    expect(long).toHaveBeenCalledTimes(1)
    expect(dialog().text()).toContain('暂无短期记忆消息')
    expect(dialog().text()).toContain('构建上下文失败')
  })
})

describe('购买意向写入', () => {
  it('未设置不预选低意向，首次选低可保存，失败保留未设置并允许重试', async () => {
    await openPage()
    await query()
    await openRow()
    expect(dialog().get('.intent-current').text()).toContain('未设置')
    expect(dialog().find('input:checked').exists()).toBe(false)
    http.post.mockRejectedValueOnce(markUserReported(new Error('403'))).mockResolvedValueOnce(undefined)
    await radio('low').setValue()
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/memory/purchase-intent', { session_id: first, level: 'low' })
    expect(dialog().find('input:checked').exists()).toBe(false)
    expect(dialog().text()).toContain('更新失败')
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(ElMessage.error).not.toHaveBeenCalled()
    await radio('low').setValue()
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledTimes(2)
    expect(radio('low').element.checked).toBe(true)
    expect(wrapper.get('.el-table__body tr').text()).toContain('低意向')
  })

  it('已有等级保存失败恢复原单选和标签，提交中阻止重复写入', async () => {
    await openPage()
    await query()
    long.mockResolvedValueOnce(memory(first, { purchase_intent: 'medium' }))
    await openRow()
    const pending = Promise.withResolvers()
    http.post.mockReturnValueOnce(pending.promise)
    await radio('high').setValue()
    await settle(wrapper)
    expect(radio('medium').element.disabled).toBe(true)
    expect(dialog().get('.intent-current').text()).toContain('中意向')
    pending.reject(new Error('rejected'))
    await settle(wrapper)
    expect(radio('medium').element.checked).toBe(true)
    expect(radio('high').element.checked).toBe(false)
    expect(radio('medium').element.disabled).toBe(false)
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(dialog().text()).toContain('更新失败')
  })

  it('关闭后写入完成只更新目标会话，不能覆盖新会话或重复发起同会话写入', async () => {
    await openPage()
    await query()
    await openRow()
    const pending = Promise.withResolvers()
    http.post.mockReturnValueOnce(pending.promise)
    await radio('high').setValue()
    await closeDetail()
    expect(wrapper.get('.el-table__body tr button').element.disabled).toBe(true)
    await openRow(2)
    pending.resolve()
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/memory/purchase-intent', { session_id: first, level: 'high' })
    expect(dialog().get('.intent-current').text()).toContain('未设置')
    expect(wrapper.get('.el-table__body tr').text()).toContain('高意向')
    expect(wrapper.get('.el-table__body tr:nth-child(2)').text()).toContain('未设置')
    expect(ElMessage.success).not.toHaveBeenCalled()
  })

  it('保存完成时已经在重查同一客户，旧查询结果不能覆盖刚保存的意向', async () => {
    await openPage()
    await query()
    await openRow()
    const saving = Promise.withResolvers()
    const reloading = Promise.withResolvers()
    http.post.mockReturnValueOnce(saving.promise)
    await radio('high').setValue()
    await closeDetail()
    list.mockReturnValueOnce(reloading.promise)
    await query()
    saving.resolve()
    await settle(wrapper)
    reloading.resolve(page([memory(), memory(second)]))
    await settle(wrapper)
    expect(wrapper.get('.el-table__body tr').text()).toContain('高意向')
    expect(wrapper.get('.stat-high .stat-value').text()).toBe('1')
    expect(ElMessage.success).not.toHaveBeenCalled()
  })

  it('保存成功清除先前的上下文，阻止同级和非法值再次提交', async () => {
    await openPage()
    await query()
    await openRow(1, true)
    const intent = dialog().get('.intent-block')
    expect(dialog().get('textarea').element.value).toBe('会话上下文')
    await radio('medium').setValue()
    await settle(wrapper)
    expect(dialog().find('textarea').exists()).toBe(false)
    expect(intent.get('.intent-current').text()).toContain('中意向')
    const group = wrapper.getComponent({ name: 'ElRadioGroup' })
    group.vm.$emit('update:modelValue', 'medium')
    group.vm.$emit('update:modelValue', 'invalid')
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledTimes(1)
    expect(ElMessage.success).toHaveBeenCalledTimes(1)
  })
})
