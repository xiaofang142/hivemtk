import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage, ElPagination, ElSelect } from 'element-plus'
import { settle } from './settle-helper'
import i18n from '@/i18n'
import List from '@/views/inbox/List.vue'
import ChannelSelect from '@/components/ChannelSelect.vue'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))
vi.mock('@/stores/user', () => ({ useUserStore: () => ({ isAdmin: false }) }))
vi.mock('@/stores/channelCatalog', () => ({
  useChannelCatalogStore: () => ({
    ensure: vi.fn(), accountOptions: () => [{ value: 'old', label: '旧平台账号' }],
    channelLabel: value => value, accountLabel: value => value
  })
}))

const listUrl = '/api/inbox/conversations'
const first = { id: 1, customer_name: '客户甲', status: 'open', platform: 'web' }
const second = { id: 2, customer_name: '客户乙', status: 'open', platform: 'web' }
const group = { id: 3, group_key: 'web|acc|group', group_name: '客服群', account_id: 'acc', status: 'open', platform: 'web' }
const delivered = (status = 'delivered') => ({
  conversation_id: 1, delivery: { delivery_status: status },
  message: { id: 20, session_id: 's1', sender_type: 'agent', content: '甲的回复' }
})
const initialList = { list: [first, second, group], total: 45 }
let wrapper
let previousLocale

beforeEach(async () => {
  previousLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  http.get.mockReset().mockImplementation(async url => {
    if (url === listUrl) return initialList
    if (url === `${listUrl}/2/messages`) return { list: [{ id: 8, source: 'hub', content: '乙的提问' }], total: 1 }
    return { list: [], total: 0 }
  })
  http.post.mockReset()
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  wrapper = mount(List, {
    global: { plugins: [ElementPlus, i18n], stubs: { ChannelSelect: true, EntityLabel: true, ConversationSummaryDialog: true } }
  })
  await settle(wrapper)
})

afterEach(() => {
  wrapper.unmount()
  vi.restoreAllMocks()
  i18n.global.locale.value = previousLocale
})

const draft = () => wrapper.get('.thread-reply textarea')
const send = () => draft().trigger('keydown.enter', { ctrlKey: true })
const pagination = () => wrapper.get('.thread-pagination').getComponent(ElPagination)
async function select(index) {
  await wrapper.findAll('.conv-item')[index].trigger('click')
  await settle(wrapper)
}

describe('收件箱回复归属', () => {
  it('单聊和群聊各自保存草稿，切到群聊直接按快捷键不会发出单聊内容', async () => {
    await select(0)
    await draft().setValue('仅甲可见')
    await select(2)
    await send()
    expect(http.post).not.toHaveBeenCalled()
    await draft().setValue('群聊通知')
    await select(0)
    expect(draft().element.value).toBe('仅甲可见')
    await select(2)
    expect(draft().element.value).toBe('群聊通知')
  })

  it('同群代表会话变更后，原目标的草稿不能直接提交给新目标', async () => {
    await select(2)
    await draft().setValue('仅给原会话')
    http.get.mockResolvedValueOnce({ list: [{ ...group, id: 4 }], total: 1 })
    await wrapper.get('.page-header .el-button--primary').trigger('click')
    await settle(wrapper)
    expect(wrapper.find('.thread-reply').exists()).toBe(false)
    await select(0)
    await send()
    expect(http.post).not.toHaveBeenCalled()
    expect(draft().element.value).toBe('')
    await draft().setValue('给新会话')
    await send()
    expect(http.post).toHaveBeenCalledExactlyOnceWith(`${listUrl}/4/reply`, { content: '给新会话' })
  })

  it('甲的回执不能进入乙的线程、改变总数或清空乙的草稿', async () => {
    const pending = Promise.withResolvers()
    http.post.mockReturnValueOnce(pending.promise)
    await select(0)
    await draft().setValue(' 甲的回复 ')
    await send()
    expect(http.post).toHaveBeenCalledExactlyOnceWith(`${listUrl}/1/reply`, { content: '甲的回复' })
    await select(1)
    await draft().setValue('乙的新草稿')
    pending.resolve(delivered())
    await settle(wrapper)
    expect(wrapper.get('.thread-body').text()).not.toContain('甲的回复')
    expect(pagination().props('total')).toBe(1)
    expect(draft().element.value).toBe('乙的新草稿')
    await select(0)
    expect(draft().element.value).toBe('')
  })

  it('甲的发送锁不阻塞乙，发送中修改再改回相同文字仍保留新草稿', async () => {
    const pending = Promise.withResolvers()
    http.post.mockReturnValueOnce(pending.promise).mockResolvedValueOnce({ ...delivered(), conversation_id: 2, message: null })
    await select(0)
    await draft().setValue('甲的回复')
    await send()
    await send()
    expect(http.post).toHaveBeenCalledTimes(1)
    await draft().setValue('手写')
    await draft().setValue('甲的回复')
    await select(1)
    await draft().setValue('乙的回复')
    await send()
    await settle(wrapper)
    expect(http.post).toHaveBeenLastCalledWith(`${listUrl}/2/reply`, { content: '乙的回复' })
    expect(draft().element.value).toBe('')
    pending.resolve(delivered())
    await select(0)
    expect(draft().element.value).toBe('甲的回复')
  })

  it('旧群聊的消息和成员慢响应不覆盖新单聊', async () => {
    const pending = Promise.withResolvers()
    http.get.mockReturnValueOnce(pending.promise)
    await select(2)
    expect(http.get).toHaveBeenLastCalledWith('/api/inbox/group-thread', expect.objectContaining({ group_key: group.group_key }))
    await select(1)
    pending.resolve({ list: [{ id: 9, content: '群聊消息' }], members: [{ sender_id: 'member' }], total: 69 })
    await settle(wrapper)
    expect(wrapper.get('.thread-body').text()).toContain('乙的提问')
    expect(wrapper.text()).not.toContain('群聊消息')
    expect(pagination().props('total')).toBe(1)
  })

  it('旧详情刷新不能重新选中甲，乙的回复只提交给乙', async () => {
    const pending = Promise.withResolvers()
    await select(0)
    http.post.mockResolvedValueOnce({})
    http.get.mockReturnValueOnce(pending.promise)
    await wrapper.get('.thread-actions button.is-circle').trigger('click')
    await settle(wrapper)
    expect(http.get).toHaveBeenLastCalledWith(`${listUrl}/1`)
    await select(1)
    await draft().setValue('乙的回复')
    pending.resolve({ ...first, pinned: true })
    await settle(wrapper)
    await send()
    expect(http.post).toHaveBeenLastCalledWith(`${listUrl}/2/reply`, { content: '乙的回复' })
  })

  it('甲的置顶操作晚返回时不能触发对乙的详情回写', async () => {
    const pending = Promise.withResolvers()
    await select(0)
    http.post.mockReturnValueOnce(pending.promise)
    await wrapper.get('.thread-actions button.is-circle').trigger('click')
    await select(1)
    pending.resolve({})
    await settle(wrapper)
    expect(http.get).not.toHaveBeenCalledWith(`${listUrl}/2`)
  })

  it('翻到第 3 页后收到第 2 页的旧结果和新消息，都不能混入历史页', async () => {
    const oldPage = Promise.withResolvers()
    const pending = Promise.withResolvers()
    http.get.mockResolvedValueOnce({ list: [], total: 120 })
    await select(0)
    http.post.mockReturnValueOnce(pending.promise)
    await draft().setValue('甲的回复')
    await send()
    http.get.mockReturnValueOnce(oldPage.promise).mockResolvedValueOnce({ list: [{ id: 3, content: '第三页' }], total: 120 })
    pagination().vm.$emit('current-change', 2)
    pagination().vm.$emit('current-change', 3)
    await settle(wrapper)
    expect(wrapper.get('.msg-content').text()).toBe('第三页')
    oldPage.resolve({ list: [{ id: 2, content: '第二页' }], total: 120 })
    pending.resolve(delivered())
    await settle(wrapper)
    expect(wrapper.get('.msg-content').text()).toBe('第三页')
    expect(wrapper.findAll('.msg-row')).toHaveLength(1)
    expect(draft().element.value).toBe('')
  })

  it('切换平台同步去掉旧账号，筛选清除选中目标，迟到的旧页不能覆盖第一页', async () => {
    const oldPage = Promise.withResolvers()
    const filters = wrapper.get('.conv-filters')
    filters.getComponent(ElSelect).vm.$emit('update:modelValue', 'old')
    await select(0)
    await draft().setValue('私密草稿')
    http.get.mockReturnValueOnce(oldPage.promise).mockResolvedValueOnce({ list: [second], total: 1 })
    wrapper.get('.conv-pagination').getComponent(ElPagination).vm.$emit('current-change', 2)
    expect(http.get).toHaveBeenLastCalledWith(listUrl, expect.objectContaining({ account_id: 'old', page: 2 }))
    const channel = filters.getComponent(ChannelSelect)
    channel.vm.$emit('update:modelValue', 'new')
    channel.vm.$emit('change', 'new')
    await settle(wrapper)
    expect(http.get.mock.calls.at(-1)[1]).toEqual({ platform: 'new', grouped: 'true', page: 1, page_size: 20, order_by: 'seq_desc' })
    oldPage.resolve(initialList)
    await settle(wrapper)
    expect(wrapper.findAll('.conv-item')).toHaveLength(1)
    expect(wrapper.get('.conv-name').text()).toBe('客户乙')
    expect(wrapper.find('.thread-reply').exists()).toBe(false)
  })
})

describe('收件箱投递结果', () => {
  it.each([
    ['delivered', 'success', '回复已发送'],
    ['accepted', 'warning', '已受理'],
    ['platform_confirmed', 'warning', '平台已受理，等待送达回执'],
    ['delayed', 'warning', '回复已进入延迟队列，将于免打扰结束后发送']
  ])('%s 使用对应文字提示且只展示一次回复', async (status, level, label) => {
    http.post.mockResolvedValueOnce(delivered(status))
    await select(0)
    await draft().setValue('甲的回复')
    await send()
    await settle(wrapper)
    expect(ElMessage[level]).toHaveBeenCalledExactlyOnceWith(label)
    expect(draft().element.value).toBe('')
    expect(wrapper.findAll('.msg-row')).toHaveLength(1)
    expect(wrapper.get('.msg-content').text()).toBe('甲的回复')
    expect(pagination().props('total')).toBe(1)
  })

  it.each(['failed', 'no_route', 'unrecognized'])('%s 不把本地记录当成成功，保留草稿', async status => {
    http.post.mockResolvedValueOnce(delivered(status))
    await select(0)
    await draft().setValue('甲的回复')
    await send()
    await settle(wrapper)
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(ElMessage[status === 'unrecognized' ? 'warning' : 'error']).toHaveBeenCalledWith(expect.any(String))
    if (status === 'no_route') expect(ElMessage.error).toHaveBeenCalledWith('回复已记录，但当前平台无出站发送器')
    expect(wrapper.find('.msg-row').exists()).toBe(false)
    expect(pagination().props('total')).toBe(0)
    expect(draft().element.value).toBe('甲的回复')
  })

  it('未被拦截器提示的请求异常反馈错误，编辑后可重试', async () => {
    http.post.mockRejectedValueOnce(new Error('请求失败')).mockResolvedValueOnce(delivered())
    await select(0)
    await draft().setValue('原始草稿')
    await send()
    await settle(wrapper)
    expect(ElMessage.error).toHaveBeenCalledOnce()
    expect(draft().element.value).toBe('原始草稿')
    await draft().setValue('甲的回复')
    await send()
    await settle(wrapper)
    expect(draft().element.value).toBe('')
  })
})
