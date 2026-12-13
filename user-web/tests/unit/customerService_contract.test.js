import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import AISuggestion from '@/views/customerService/AISuggestion.vue'
import QuickReply from '@/views/customerService/QuickReply.vue'
import SessionTag from '@/views/customerService/SessionTag.vue'
import { settle } from './settle-helper'

const service = vi.hoisted(() => ({
  getAISuggestions: vi.fn(), useAISuggestion: vi.fn(),
  getQuickReplies: vi.fn(), getQuickReplyCategories: vi.fn(), createQuickReply: vi.fn(), updateQuickReply: vi.fn(), deleteQuickReply: vi.fn(),
  getSessionTags: vi.fn(), createSessionTag: vi.fn(), updateSessionTag: vi.fn(), deleteSessionTag: vi.fn()
}))
vi.mock('@/api/customerService.js', () => service)
vi.mock('@/stores/channelCatalog', () => ({ useChannelCatalogStore: () => ({ ensure: vi.fn(), channelLabel: code => code }) }))

const suggestion = session => ({ session_id: session, id: session === 'chat-A' ? 17 : 23, suggestion: `reply-${session}`, is_used: false })
let wrapper

beforeEach(() => {
  vi.resetAllMocks()
  vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  service.getAISuggestions.mockImplementation(async session => [suggestion(session)])
  service.getQuickReplyCategories.mockResolvedValue(['售后'])
  service.getQuickReplies.mockResolvedValue([{ id: 7, title: '退货', content: '请提供单号', category: '售后', channel: 'sms', is_public: false, sort_order: 8 }])
  service.getSessionTags.mockResolvedValue([{ id: 9, code: 'delivery', name: '物流', color: '#112233', group: '售后', description: '配送时间', sort_order: 1200 }])
})
afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
})

async function openPage(page) {
  wrapper = mount(page, { attachTo: document.body, global: { plugins: [ElementPlus, i18n], stubs: { ChannelSelect: true } } })
  await settle(wrapper)
}

async function query(session) {
  await wrapper.get('.card-header input').setValue(session)
  await wrapper.get('.card-header button').trigger('click')
  await settle(wrapper)
}

describe('建议的所属会话', () => {
  it.each(['chat-B', ''])('改为「%s」后立即清空，旧按钮不能标记原会话', async session => {
    await openPage(AISuggestion)
    await query('chat-A')
    const previous = wrapper.vm.suggestions[0]
    await wrapper.get('.card-header input').setValue(session)
    await wrapper.vm.handleUse(previous)
    expect(service.useAISuggestion).not.toHaveBeenCalled()
    expect(wrapper.text()).not.toContain('reply-chat-A')
  })

  it.each(['resolve', 'reject'])('旧查询迟到 %s 时保留最新会话和采纳目标', async outcome => {
    const pending = Promise.withResolvers()
    service.getAISuggestions.mockReturnValueOnce(pending.promise)
    await openPage(AISuggestion)
    await query('chat-A')
    await query('chat-B')
    pending[outcome](outcome === 'resolve' ? [suggestion('chat-A')] : new Error('stale'))
    await settle(wrapper)
    expect(wrapper.text()).toContain('reply-chat-B')
    expect(ElMessage.error).not.toHaveBeenCalled()
    await wrapper.get('.el-table__body button').trigger('click')
    await settle(wrapper)
    expect(service.useAISuggestion).toHaveBeenCalledExactlyOnceWith(23)
    expect(wrapper.get('.el-table__body').text()).toContain('已采纳')
  })

  it('空白会话不查询，拒绝会话不符或没有有效 ID 的建议', async () => {
    await openPage(AISuggestion)
    await query('  ')
    expect(service.getAISuggestions).not.toHaveBeenCalled()
    service.getAISuggestions.mockResolvedValueOnce([suggestion('chat-B')])
    await query(' chat-A ')
    expect(service.getAISuggestions).toHaveBeenCalledWith('chat-A')
    expect(wrapper.find('.el-table__body button').exists()).toBe(false)
    service.getAISuggestions.mockResolvedValueOnce([{ ...suggestion('chat-A'), id: 0 }])
    await query('chat-A')
    expect(wrapper.find('.el-table__body button').exists()).toBe(false)
    expect(ElMessage.error).toHaveBeenCalledTimes(2)
  })

  it('采纳中不能重复提交，跨会话完成时不展示该操作的成功提示', async () => {
    const pending = Promise.withResolvers()
    service.useAISuggestion.mockReturnValueOnce(pending.promise)
    await openPage(AISuggestion)
    await query('chat-A')
    const accept = wrapper.get('.el-table__body button')
    await accept.trigger('click')
    await accept.trigger('click')
    await query('chat-B')
    pending.resolve(null)
    await settle(wrapper)
    expect(service.useAISuggestion).toHaveBeenCalledExactlyOnceWith(17)
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(wrapper.get('.el-table__body').text()).toContain('未采纳')
  })

  it('加载时明确显示归属和操作范围，采纳失败后能再次提交', async () => {
    service.useAISuggestion.mockRejectedValueOnce(new Error('failed'))
    await openPage(AISuggestion)
    await query('chat-A')
    expect(wrapper.get('.card-header').text()).toContain('chat-A')
    expect(wrapper.get('.subtitle').text()).toContain('不会发送')
    await wrapper.get('.el-table__body button').trigger('click')
    await settle(wrapper)
    expect(ElMessage.error).toHaveBeenCalledOnce()
    await wrapper.get('.el-table__body button').trigger('click')
    await settle(wrapper)
    expect(wrapper.get('.el-table__body').text()).toContain('已采纳')
  })
})

describe.each([
  ['快捷回复', QuickReply, service.updateQuickReply, 7, 8],
  ['会话标签', SessionTag, service.updateSessionTag, 9, 1200]
])('%s 排序', (name, component, update, id, order) => {
  it('编辑其他字段时保留当前行的排序和原有可见范围', async () => {
    await openPage(component)
    await wrapper.get('.el-table__body .el-button--primary').trigger('click')
    await settle(wrapper)
    const displayedOrder = wrapper.get('.el-dialog .el-input-number input').element.value
    await wrapper.get('.el-dialog textarea').setValue('改后文本')
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    expect(update).toHaveBeenCalledExactlyOnceWith(id, expect.objectContaining({ sort_order: order, [component === QuickReply ? 'content' : 'description']: '改后文本' }))
    expect(displayedOrder).toBe(String(order))
    expect(update.mock.calls[0][1]).not.toHaveProperty('is_public')
  })

  it('清空排序时阻止覆盖，显式输入 0 时按 0 保存', async () => {
    await openPage(component)
    await wrapper.get('.el-table__body .el-button--primary').trigger('click')
    await settle(wrapper)
    const sort = wrapper.get('.el-dialog .el-input-number input')
    await sort.setValue('')
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    expect(update).not.toHaveBeenCalled()
    await sort.setValue('0')
    await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
    expect(update).toHaveBeenCalledExactlyOnceWith(id, expect.objectContaining({ sort_order: 0 }))
  })
})

it('快捷回复分类是必填项，空白分类不提交', async () => {
  await openPage(QuickReply)
  await wrapper.get('.el-table__body .el-button--primary').trigger('click')
  await settle(wrapper)
  await wrapper.get('.el-dialog input[placeholder="如：问候/报价/跟进"]').setValue('  ')
  await wrapper.get('.el-dialog__footer .el-button--primary').trigger('click')
  expect(service.updateQuickReply).not.toHaveBeenCalled()
  expect(ElMessage.warning).toHaveBeenCalledOnce()
})
