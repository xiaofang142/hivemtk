import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElDatePicker, ElMessage, ElOption, ElPagination, ElSelect } from 'element-plus'
import i18n from '@/i18n'
import { fmtTime } from '@/utils/time'
import CustomerEvents from '@/views/customerEvent/List.vue'
import { settle } from './settle-helper'

const { getGlobalEvents, getEventStats, trackEvent } = vi.hoisted(() => ({
  getGlobalEvents: vi.fn(), getEventStats: vi.fn(), trackEvent: vi.fn()
}))
vi.mock('@/api/customerEvent.js', () => ({ getGlobalEvents, getEventStats, trackEvent }))
vi.mock('@/api/customer360.js', () => ({
  getCustomerList: async () => ({ list: { customer1: { basic_info: { user_name: '测试客户' } } } })
}))

let wrapper
const dateRange = ['2026-11-14', '2026-11-15']
const eventRow = (type, action) => ({ event_type: type, event_data: JSON.stringify({ action }) })

beforeEach(() => {
  i18n.global.locale.value = 'zh'
  getGlobalEvents.mockReset().mockImplementation(async ({ page, event_type }) => ({
    list: [eventRow(event_type || 'login', `${event_type || '全部'}第${page}页`)], total: event_type ? 23 : 53
  }))
  getEventStats.mockReset().mockResolvedValue({ total_events: 30, by_event_type: null, by_event_source: null })
  trackEvent.mockReset().mockResolvedValue(null)
})

afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
})

async function openList() {
  wrapper = mount(CustomerEvents, { attachTo: document.body, global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
}

async function choose(control, value) {
  control.vm.$emit('update:modelValue', value)
  await settle(wrapper)
}

async function nextPage() {
  await wrapper.getComponent(ElPagination).get('button.btn-next').trigger('click')
  await settle(wrapper)
}

it('从第二页筛选、翻页及清空均使用服务端的页码、记录和总数', async () => {
  await openList()
  await nextPage()
  expect(wrapper.text()).toContain('全部第2页')
  const filter = wrapper.getComponent(ElSelect)
  await choose(filter, 'click')
  expect(getGlobalEvents).toHaveBeenLastCalledWith({ page: 1, page_size: 20, event_type: 'click' })
  expect(wrapper.text()).toContain('click第1页')
  expect(wrapper.get('.el-pagination__total').text()).toContain('23')
  await nextPage()
  expect(wrapper.text()).toContain('click第2页')
  await choose(filter, undefined)
  expect(getGlobalEvents).toHaveBeenLastCalledWith({ page: 1, page_size: 20 })
  expect(getGlobalEvents).toHaveBeenCalledTimes(5)
  expect(wrapper.text()).toContain('全部第1页')
  expect(getEventStats).toHaveBeenCalledTimes(1)
})

it('筛选项覆盖标准类型、旧浏览和注册、分享与自定义事件', async () => {
  await openList()
  const options = wrapper.getComponent(ElSelect).findAllComponents(ElOption)
  expect(options.map(option => option.props('value'))).toEqual(expect.arrayContaining([
    'page_view', 'click', 'signup', 'login', 'add_to_cart', 'purchase', 'share', 'custom', 'view', 'register'
  ]))
})

it('迟到的旧类型响应不能覆盖新筛选和分页总数', async () => {
  await openList()
  const pending = Promise.withResolvers()
  getGlobalEvents.mockReturnValueOnce(pending.promise)
  const filter = wrapper.getComponent(ElSelect)
  await choose(filter, 'click')
  await choose(filter, 'signup')
  pending.resolve({ list: [eventRow('click', '旧点击')], total: 88 })
  await settle(wrapper)
  expect(wrapper.text()).toContain('signup第1页')
  expect(wrapper.get('.el-pagination__total').text()).toContain('23')
})

it('日期仅控制统计，清空回到上月首日起的默认窗口，旧统计不回写', async () => {
  await openList()
  const pending = Promise.withResolvers()
  getEventStats.mockReturnValueOnce(pending.promise)
  const picker = wrapper.getComponent(ElDatePicker)
  await choose(picker, dateRange)
  expect(getEventStats).toHaveBeenLastCalledWith({ start: dateRange[0], end: dateRange[1] })
  await choose(picker, null)
  expect(getEventStats).toHaveBeenLastCalledWith({})
  pending.resolve({ total_events: 99 })
  await settle(wrapper)
  expect(wrapper.get('.stat-value').text()).toBe('30')
  expect(getGlobalEvents).toHaveBeenCalledTimes(1)
  expect(wrapper.get('.stats-window-hint').text()).toContain('上月 1 日')
})

it('查询失败后清除旧值并区分加载失败与零条记录', async () => {
  await openList()
  getGlobalEvents.mockRejectedValueOnce(new Error('offline'))
  getEventStats.mockRejectedValueOnce(new Error('offline'))
  await choose(wrapper.getComponent(ElSelect), 'login')
  await choose(wrapper.getComponent(ElDatePicker), dateRange)
  expect(wrapper.text()).not.toContain('全部第1页')
  expect(wrapper.get('.el-table__empty-text').text()).toContain('加载失败')
  expect(wrapper.get('.stats-row').text()).toContain('加载失败')
})

it('空 JSON 和非法 JSON 不影响同页记录，事件时间保留偏移量，事件名不充当客户姓名', async () => {
  const occurredAt = '2026-12-12T23:55:00-05:00'
  getGlobalEvents.mockResolvedValueOnce({ list: [
    { customer_id: 'first', event_data: 'null' },
    { customer_id: 'second', event_data: '{' },
    { customer_id: 'third', event_type: 'custom', occurred_at: occurredAt, event_data: '{"name":"回访登记"}' }
  ], total: 3 })
  await openList()
  expect(wrapper.text()).toContain('first')
  expect(wrapper.text()).toContain('second')
  const row = wrapper.findAll('.el-table__row')[2]
  expect(row.text()).toContain(fmtTime(occurredAt))
  expect(row.findAll('td')[2].text()).toBe('third')
  expect(row.findAll('td')[3].text()).toBe('回访登记')
})

it('创建浏览事件防止重复提交，成功后重查第一页及当前日期的统计', async () => {
  await openList()
  await nextPage()
  await choose(wrapper.getComponent(ElDatePicker), dateRange)
  await wrapper.get('.header-card button').trigger('click')
  await settle(wrapper)
  await choose(wrapper.get('.el-dialog__body').getComponent(ElSelect), 'customer1')
  const pending = Promise.withResolvers()
  trackEvent.mockReturnValueOnce(pending.promise)
  const submit = wrapper.get('.el-dialog__footer .el-button--primary')
  await submit.trigger('click')
  await submit.trigger('click')
  pending.resolve(null)
  await settle(wrapper)
  expect(trackEvent).toHaveBeenCalledTimes(1)
  expect(trackEvent).toHaveBeenCalledWith(expect.objectContaining({ customer_id: 'customer1', event_type: 'page_view' }))
  expect(getGlobalEvents).toHaveBeenLastCalledWith({ page: 1, page_size: 20 })
  expect(getEventStats).toHaveBeenCalledTimes(3)
  expect(getEventStats).toHaveBeenLastCalledWith({ start: dateRange[0], end: dateRange[1] })
})
