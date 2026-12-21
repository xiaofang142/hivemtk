import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import Notifications from '@/views/Notifications.vue'
import i18n from '@/i18n'
import { settle } from './settle-helper'

const notificationApi = vi.hoisted(() => ({
  list: vi.fn(),
  unreadCount: vi.fn(),
  markRead: vi.fn(),
  markAllRead: vi.fn()
}))

vi.mock('@/api/notification', () => ({ notificationApi }))

const notifications = () => [
  { id: 101, title: '未读信息通知', content: '信息内容', type: 'info', source: 'local', is_read: false },
  { id: 102, title: '未读警告通知', content: '警告内容', type: 'warning', source: 'local', is_read: false },
  { id: 103, title: '已读平台通知', content: '平台内容', type: 'platform_notice', source: 'platform', is_read: true }
]

const listResponse = (list = notifications(), total = 9679) => ({ list, total, page: 1, size: 20 })
let wrapper

async function openNotifications() {
  wrapper = mount(Notifications, {
    attachTo: document.body,
    global: { plugins: [ElementPlus, i18n] }
  })
  await settle(wrapper)
}

const statValues = () => wrapper.findAll('.stats-row .stat-value').map(value => value.text())
const unreadValue = () => wrapper.find('.stat-unread .stat-value').text()
const allReadButton = () => wrapper.find('.header-actions .el-button--primary')
const unreadBadges = () => wrapper.findAll('.el-table__body-wrapper .el-badge')

function deferredResponse() {
  let resolve
  let reject
  const promise = new Promise((resolveResponse, rejectResponse) => {
    resolve = resolveResponse
    reject = rejectResponse
  })
  return { promise, resolve, reject }
}

async function viewNotification(title) {
  const row = wrapper.findAll('.el-table__body-wrapper tbody tr').find(row => row.text().includes(title))
  expect(row, title).toBeTruthy()
  await row.find('button').trigger('click')
  await settle(wrapper)
}

async function selectReadStatus(value) {
  const status = wrapper.findAllComponents({ name: 'ElSelect' })[2]
  status.vm.$emit('update:modelValue', value)
  status.vm.$emit('change', value)
  await settle(wrapper)
}

beforeEach(() => {
  i18n.global.locale.value = 'zh'
  notificationApi.list.mockReset().mockImplementation(async () => listResponse())
  notificationApi.unreadCount.mockReset().mockResolvedValue({ count: 9491 })
  notificationApi.markRead.mockReset().mockResolvedValue(null)
  notificationApi.markAllRead.mockReset().mockResolvedValue({ marked: 9491 })
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = undefined
  i18n.global.locale.value = 'zh'
  vi.restoreAllMocks()
  document.body.replaceChildren()
})

describe('通知中心统计口径', () => {
  it('为筛选总数、全部未读和本页类型数显示明确标签', async () => {
    await openNotifications()
    expect(wrapper.findAll('.stats-row .stat-label').map(label => label.text())).toEqual([
      '筛选结果总数', '全部未读', '本页信息', '本页警告', '本页供应链线索'
    ])
    expect(statValues()).toEqual(['9679', '9491', '1', '1', '0'])
    expect(notificationApi.list).toHaveBeenCalledExactlyOnceWith({ page: 1, page_size: 20 })
    expect(notificationApi.unreadCount).toHaveBeenCalledExactlyOnceWith()
  })

  it('读取一条未读只将跨页全局未读减一，重复查看不再扣减', async () => {
    await openNotifications()
    await viewNotification('未读信息通知')
    expect(notificationApi.markRead).toHaveBeenCalledExactlyOnceWith(101)
    expect(unreadValue()).toBe('9490')
    expect(unreadBadges()).toHaveLength(1)
    expect(statValues()).toEqual(['9679', '9490', '1', '1', '0'])
    await viewNotification('未读信息通知')
    expect(notificationApi.markRead).toHaveBeenCalledTimes(1)
    expect(unreadValue()).toBe('9490')
  })

  it('查看已读通知不写入已读状态也不修改全局未读', async () => {
    await openNotifications()
    await viewNotification('已读平台通知')
    expect(notificationApi.markRead).not.toHaveBeenCalled()
    expect(unreadValue()).toBe('9491')
  })

  it('单条标记失败保留未读状态和全局未读', async () => {
    notificationApi.markRead.mockRejectedValueOnce(new Error('模拟标记失败'))
    await openNotifications()
    await viewNotification('未读信息通知')
    expect(unreadValue()).toBe('9491')
    expect(unreadBadges()).toHaveLength(2)
    expect(document.body.textContent).toContain('信息内容')
  })

  it('已读筛选和分页只改变筛选总数与本页类型统计', async () => {
    await openNotifications()
    notificationApi.list.mockResolvedValueOnce(listResponse([notifications()[2]], 187))
    await selectReadStatus(1)
    expect(notificationApi.list).toHaveBeenLastCalledWith({ page: 1, page_size: 20, is_read: 1 })
    expect(statValues()).toEqual(['187', '9491', '0', '0', '0'])
    notificationApi.list.mockResolvedValueOnce(listResponse([{ ...notifications()[0], is_read: true }], 187))
    await wrapper.find('.btn-next').trigger('click')
    await settle(wrapper)
    expect(notificationApi.list).toHaveBeenLastCalledWith({ page: 2, page_size: 20, is_read: 1 })
    expect(statValues()).toEqual(['187', '9491', '1', '0', '0'])
    expect(notificationApi.unreadCount.mock.calls).toEqual([[], [], []])
  })

  it('第二页改为未读筛选时从第一页开始，读完最后一条后清空筛选结果', async () => {
    await openNotifications()
    await wrapper.find('.btn-next').trigger('click')
    await settle(wrapper)
    notificationApi.list.mockResolvedValueOnce(listResponse([notifications()[0]], 1))
    await selectReadStatus(0)
    expect(notificationApi.list).toHaveBeenLastCalledWith({ page: 1, page_size: 20, is_read: 0 })
    notificationApi.list.mockResolvedValueOnce(listResponse([], 0))
    notificationApi.unreadCount.mockResolvedValueOnce({ count: 0 })
    await viewNotification('未读信息通知')
    expect(wrapper.find('.el-table__body-wrapper').text()).not.toContain('未读信息通知')
    expect(statValues()).toEqual(['0', '0', '0', '0', '0'])
  })

  it('未读筛选下全部已读不保留已读行', async () => {
    await openNotifications()
    notificationApi.list.mockResolvedValueOnce(listResponse([notifications()[0]], 1))
    await selectReadStatus(0)
    notificationApi.list.mockResolvedValueOnce(listResponse([], 0))
    notificationApi.unreadCount.mockResolvedValueOnce({ count: 0 })
    await allReadButton().trigger('click')
    await settle(wrapper)
    expect(statValues()).toEqual(['0', '0', '0', '0', '0'])
    expect(wrapper.find('.el-table__body-wrapper').text()).not.toContain('未读信息通知')
  })

  it('未读统计失败显示不可用，单条读取后仍不以本页统计冒充全局', async () => {
    notificationApi.unreadCount.mockRejectedValueOnce(new Error('模拟未读统计失败'))
    await openNotifications()
    expect(unreadValue()).toBe('—')
    expect(wrapper.find('.stat-unread .stat-value').attributes('title')).toBe('未读总数暂不可用')
    expect(allReadButton().attributes('disabled')).toBeUndefined()
    await viewNotification('未读信息通知')
    expect(unreadValue()).toBe('—')
    expect(unreadBadges()).toHaveLength(1)
  })

  it.each([undefined, null, -1, '9491'])('无效全局未读 %s 显示不可用', async count => {
    notificationApi.unreadCount.mockResolvedValueOnce({ count })
    await openNotifications()
    expect(unreadValue()).toBe('—')
    expect(wrapper.findAll('.el-table__body-wrapper tbody tr')).toHaveLength(3)
  })

  it('刷新未读统计失败不沿用旧全局快照或当前页未读数', async () => {
    await openNotifications()
    notificationApi.unreadCount.mockRejectedValueOnce(new Error('模拟刷新失败'))
    await wrapper.find('.header-actions button').trigger('click')
    await settle(wrapper)
    expect(unreadValue()).toBe('—')
    expect(statValues()[0]).toBe('9679')
  })

  it.each(['resolve', 'reject'])('旧统计请求 %s 不能覆盖新筛选的全局未读', async completion => {
    await openNotifications()
    const olderCount = deferredResponse()
    notificationApi.unreadCount.mockImplementationOnce(() => olderCount.promise)
    await selectReadStatus(0)
    notificationApi.list.mockResolvedValueOnce(listResponse([notifications()[2]], 187))
    notificationApi.unreadCount.mockResolvedValueOnce({ count: 9490 })
    await selectReadStatus(1)
    expect(statValues()).toEqual(['187', '9490', '0', '0', '0'])

    if (completion === 'resolve') olderCount.resolve({ count: 9491 })
    else olderCount.reject(new Error('较早统计失败'))
    await settle(wrapper)
    expect(statValues()).toEqual(['187', '9490', '0', '0', '0'])
  })

  it('旧列表返回不能覆盖较新筛选的列表和总数', async () => {
    await openNotifications()
    const olderList = deferredResponse()
    notificationApi.list.mockImplementationOnce(() => olderList.promise)
    await selectReadStatus(0)
    notificationApi.list.mockResolvedValueOnce(listResponse([notifications()[2]], 187))
    await selectReadStatus(1)
    olderList.resolve(listResponse([notifications()[0]], 9491))
    await settle(wrapper)

    expect(statValues()).toEqual(['187', '9491', '0', '0', '0'])
    expect(wrapper.find('.el-table__body-wrapper').text()).toContain('已读平台通知')
    expect(wrapper.find('.el-table__body-wrapper').text()).not.toContain('未读信息通知')
    expect(notificationApi.unreadCount).toHaveBeenCalledTimes(2)
  })

  it('旧列表失败不结束新请求的加载或显示过期错误', async () => {
    await openNotifications()
    const olderList = deferredResponse()
    const newerList = deferredResponse()
    notificationApi.list.mockImplementationOnce(() => olderList.promise)
    await selectReadStatus(0)
    notificationApi.list.mockImplementationOnce(() => newerList.promise)
    await selectReadStatus(1)
    olderList.reject(new Error('较早列表失败'))
    await settle(wrapper)

    expect(wrapper.find('.header-actions button').classes()).toContain('is-loading')
    expect(ElMessage.error).not.toHaveBeenCalled()
    newerList.resolve(listResponse([notifications()[2]], 187))
    await settle(wrapper)
    expect(statValues()).toEqual(['187', '9491', '0', '0', '0'])
  })

  it('刷新已包含在途已读提交时不再次扣减全局未读', async () => {
    await openNotifications()
    const pendingRead = deferredResponse()
    notificationApi.markRead.mockImplementationOnce(() => pendingRead.promise)
    await viewNotification('未读信息通知')
    notificationApi.list.mockResolvedValueOnce(listResponse([
      { ...notifications()[0], is_read: true }, notifications()[1], notifications()[2]
    ]))
    notificationApi.unreadCount.mockResolvedValue({ count: 9490 })
    await selectReadStatus('')
    expect(unreadValue()).toBe('9490')
    pendingRead.resolve(null)
    await settle(wrapper)

    expect(unreadValue()).toBe('9490')
    expect(unreadBadges()).toHaveLength(1)
    expect(notificationApi.markRead).toHaveBeenCalledExactlyOnceWith(101)
  })

  it('刷新取得新行对象后查看同一在途通知只提交和扣减一次', async () => {
    await openNotifications()
    const pendingRead = deferredResponse()
    notificationApi.markRead.mockImplementation(() => pendingRead.promise)
    await viewNotification('未读信息通知')
    await selectReadStatus('')
    await viewNotification('未读信息通知')
    notificationApi.unreadCount.mockResolvedValue({ count: 9490 })
    pendingRead.resolve(null)
    await settle(wrapper)

    expect(notificationApi.markRead).toHaveBeenCalledExactlyOnceWith(101)
    expect(unreadValue()).toBe('9490')
    expect(unreadBadges()).toHaveLength(1)
    await viewNotification('未读信息通知')
    expect(notificationApi.markRead).toHaveBeenCalledTimes(1)
  })

  it('单条已读完成后忽略尚未返回的旧全局统计', async () => {
    await openNotifications()
    const olderCount = deferredResponse()
    notificationApi.unreadCount.mockImplementationOnce(() => olderCount.promise)
    await selectReadStatus('')
    notificationApi.unreadCount.mockResolvedValue({ count: 9490 })
    await viewNotification('未读信息通知')
    olderCount.resolve({ count: 9491 })
    await settle(wrapper)

    expect(unreadValue()).toBe('9490')
    expect(unreadBadges()).toHaveLength(1)
  })

  it('全部已读完成后旧统计不能恢复未读数', async () => {
    await openNotifications()
    const olderCount = deferredResponse()
    notificationApi.unreadCount.mockImplementationOnce(() => olderCount.promise)
    await selectReadStatus('')
    notificationApi.unreadCount.mockResolvedValue({ count: 0 })
    await allReadButton().trigger('click')
    await settle(wrapper)
    expect(unreadValue()).toBe('0')
    olderCount.resolve({ count: 9491 })
    await settle(wrapper)

    expect(unreadValue()).toBe('0')
    expect(unreadBadges()).toHaveLength(0)
    expect(allReadButton().attributes('disabled')).toBeDefined()
  })

  it('单条标记失败后允许重新查看并重试', async () => {
    await openNotifications()
    notificationApi.markRead.mockRejectedValueOnce(new Error('首次标记失败'))
    await viewNotification('未读信息通知')
    await viewNotification('未读信息通知')

    expect(notificationApi.markRead).toHaveBeenCalledTimes(2)
    expect(unreadValue()).toBe('9490')
    expect(unreadBadges()).toHaveLength(1)
  })

  it('全部已读在已读筛选下仍作用于全部通知，成功后全局未读为零', async () => {
    await openNotifications()
    notificationApi.list.mockResolvedValueOnce(listResponse([notifications()[2]], 187))
    await selectReadStatus(1)
    expect(allReadButton().attributes('disabled')).toBeUndefined()
    notificationApi.list.mockResolvedValueOnce(listResponse([notifications()[2]], 187))
    notificationApi.unreadCount.mockResolvedValueOnce({ count: 0 })
    await allReadButton().trigger('click')
    await settle(wrapper)
    expect(notificationApi.markAllRead).toHaveBeenCalledExactlyOnceWith()
    expect(statValues()).toEqual(['187', '0', '0', '0', '0'])
    expect(allReadButton().attributes('disabled')).toBeDefined()
    expect(ElMessage.success).toHaveBeenCalledWith(i18n.global.t('已全部标记为已读'))
  })

  it('全局统计不可用时仍可将可见未读全部标记成功并显示零', async () => {
    notificationApi.unreadCount.mockRejectedValueOnce(new Error('模拟未读统计失败'))
    await openNotifications()
    notificationApi.unreadCount.mockResolvedValueOnce({ count: 0 })
    await allReadButton().trigger('click')
    await settle(wrapper)
    expect(notificationApi.markAllRead).toHaveBeenCalledExactlyOnceWith()
    expect(unreadBadges()).toHaveLength(0)
    expect(unreadValue()).toBe('0')
  })

  it('全部标记失败保留全局未读和可见未读状态', async () => {
    notificationApi.markAllRead.mockRejectedValueOnce(new Error('模拟全部标记失败'))
    await openNotifications()
    await allReadButton().trigger('click')
    await settle(wrapper)
    expect(unreadValue()).toBe('9491')
    expect(unreadBadges()).toHaveLength(2)
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(ElMessage.error).toHaveBeenCalled()
  })

  it('零未读是有效全局结果且单条读取不产生负数', async () => {
    notificationApi.unreadCount.mockResolvedValueOnce({ count: 0 })
    await openNotifications()
    expect(unreadValue()).toBe('0')
    await viewNotification('未读信息通知')
    expect(unreadValue()).toBe('0')
  })

  it('支持供应链线索类型筛选、标签与统计桶', async () => {
    await openNotifications()
    notificationApi.list.mockResolvedValueOnce(listResponse([
      { id: 201, title: '供需线索通知', content: '线索内容', type: 'supply_chain_lead', source: 'local', is_read: false }
    ], 1))
    const typeFilter = wrapper.findAllComponents({ name: 'ElSelect' })[0]
    typeFilter.vm.$emit('update:modelValue', 'supply_chain_lead')
    typeFilter.vm.$emit('change', 'supply_chain_lead')
    await settle(wrapper)
    expect(notificationApi.list).toHaveBeenLastCalledWith({ page: 1, page_size: 20, type: 'supply_chain_lead' })
    const row = wrapper.find('.el-table__body-wrapper tbody tr')
    expect(row.text()).toContain('供需线索通知')
    expect(row.find('.el-tag').text()).toBe('供应链线索')
    expect(row.find('.el-tag').classes()).toContain('el-tag--primary')
    expect(statValues()).toEqual(['1', '9491', '0', '0', '1'])
  })

  it('切换英文后仍显示五种统计范围，其余已配置语言提供中文兜底', async () => {
    await openNotifications()
    i18n.global.locale.value = 'en'
    await settle(wrapper)
    expect(wrapper.findAll('.stats-row .stat-label').map(label => label.text())).toEqual([
      'Matching notifications', 'All unread', 'Info on this page', 'Warnings on this page', 'Supply chain leads on this page'
    ])
    for (const locale of i18n.global.availableLocales) {
      const labels = i18n.global.getLocaleMessage(locale).notificationCounts
      expect(labels, locale).toBeDefined()
      expect(Object.keys(labels)).toEqual(['filteredTotal', 'globalUnread', 'pageInfo', 'pageWarnings', 'pageSupplyChainLeads', 'unavailable'])
    }
  })
})
