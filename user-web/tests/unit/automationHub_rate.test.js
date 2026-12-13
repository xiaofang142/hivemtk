import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage, ElSelect, ElTimeSelect } from 'element-plus'
import { settle } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))

import AutomationHub from '@/views/system/AutomationHub.vue'

let wrapper
let performanceByDays
let officeHours
const performance = automationRate => ({
  total_sessions: 20,
  automation_rate: automationRate,
  llm_calls: 30,
  llm_cost: 0.1234,
  human_handled: 4
})

beforeEach(() => {
  vi.clearAllMocks()
  officeHours = { enabled: true, daily_ranges: [['10:00', '19:00']], away_message: '下班了' }
  performanceByDays = { 7: performance(65.43), 30: performance(82.16) }
  http.get.mockImplementation(async url => {
    if (url.startsWith('/api/analytics/ai-performance?days=')) {
      return performanceByDays[url.split('=')[1]]
    }
    if (url === '/api/office-hours') {
      if (officeHours instanceof Error) throw officeHours
      return structuredClone(officeHours)
    }
    return { list: [] }
  })
})

afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
})

async function mountHub() {
  wrapper = mount(AutomationHub, { global: { plugins: [ElementPlus] } })
  await settle(wrapper)
}

function automationRateText() {
  return wrapper.findAll('.stat').find(stat => stat.find('.l').text() === 'AI 自动化率').find('.v').text()
}

describe('Automation hub office hours and subscriptions', () => {
  const saveButton = () => wrapper.get('.el-form button.el-button--primary')

  it.each([new Error('offline'), {}, { enabled: true, daily_ranges: [['09:00']], away_message: 'later' }])('blocks saving unread hours and allows a retry (%j)', async response => {
    const validHours = officeHours
    officeHours = response
    await mountHub()
    expect(saveButton().element.disabled).toBe(true)
    await saveButton().trigger('click')
    expect(http.put).not.toHaveBeenCalled()
    officeHours = { ...validHours, id: 55 }
    await wrapper.get('.el-alert button').trigger('click')
    await settle(wrapper)
    expect(saveButton().element.disabled).toBe(false)
    await saveButton().trigger('click')
    expect(http.put).toHaveBeenCalledWith('/api/office-hours', validHours)
  })

  it('preserves an unsaved away message when a macro is created', async () => {
    await mountHub()
    await wrapper.get('textarea').setValue('明早回复')
    await wrapper.get('input[placeholder="宏名称"]').setValue('售后')
    await wrapper.findAll('button').find(button => button.text() === '创建宏').trigger('click')
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledWith('/api/macros', expect.objectContaining({ name: '售后' }))
    expect(wrapper.get('textarea').element.value).toBe('明早回复')
  })

  it('blocks empty messages and empty time ranges that would be replaced by defaults', async () => {
    await mountHub()
    await wrapper.get('textarea').setValue('  ')
    await saveButton().trigger('click')
    expect(http.put).not.toHaveBeenCalled()
    await wrapper.get('textarea').setValue('稍后回复')
    await wrapper.get('.el-form .el-button--danger').trigger('click')
    await saveButton().trigger('click')
    expect(http.put).not.toHaveBeenCalled()
  })

  it('keeps reversed periods editable without submitting an always-closed interval', async () => {
    officeHours.daily_ranges = [['20:00', '09:00']]
    await mountHub()
    expect(saveButton().element.disabled).toBe(false)
    await saveButton().trigger('click')
    expect(http.put).not.toHaveBeenCalled()
    wrapper.getComponent(ElTimeSelect).vm.$emit('update:modelValue', '08:30')
    await saveButton().trigger('click')
    expect(http.put).toHaveBeenCalledWith('/api/office-hours', { ...officeHours, daily_ranges: [['08:30', '09:00']] })
  })

  it('confirms the submitted weekly frequency without promising a daily delivery', async () => {
    const success = vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
    await mountHub()
    const subscriptionCard = wrapper.findAll('.el-card').find(card => card.text().includes('定时邮件报表'))
    await subscriptionCard.get('input[placeholder="接收邮箱"]').setValue('test@example.com')
    subscriptionCard.getComponent(ElSelect).vm.$emit('update:modelValue', 'weekly')
    await subscriptionCard.get('button.el-button--primary').trigger('click')
    await settle(wrapper)
    expect(http.post).toHaveBeenCalledWith('/api/report-subscriptions', { email: 'test@example.com', schedule: 'weekly' })
    expect(success).toHaveBeenCalledWith(expect.stringContaining('每周'))
  })
})

describe('Automation hub AI performance', () => {
  it('uses the API percentage with one decimal and leaves other metrics intact', async () => {
    performanceByDays[7].auto_rate = 12
    await mountHub()
    expect(automationRateText()).toBe('65.4%')
    expect(wrapper.findAll('.stat .v').map(value => value.text())).toEqual(['20', '65.4%', '30', '$0.1234', '4'])
  })

  it('shows a real zero percentage', async () => {
    performanceByDays[7] = performance(0)
    await mountHub()
    expect(automationRateText()).toBe('0.0%')
  })

  it.each([
    ['missing', undefined],
    ['null', null],
    ['NaN', NaN],
    ['infinite', Infinity],
    ['negative', -1],
    ['above 100', 100.1],
    ['numeric string', '65.43'],
    ['text', 'invalid']
  ])('shows a placeholder for a %s percentage', async (_label, automationRate) => {
    performanceByDays[7] = performance(automationRate)
    await mountHub()
    expect(automationRateText()).toBe('—')
  })

  it('updates the percentage when switching the performance window', async () => {
    await mountHub()
    expect(http.get).toHaveBeenCalledWith('/api/analytics/ai-performance?days=7')
    expect(automationRateText()).toBe('65.4%')

    await wrapper.get('.el-radio-group input[value="30"]').setValue(true)
    await settle(wrapper)
    expect(http.get).toHaveBeenCalledWith('/api/analytics/ai-performance?days=30')
    expect(automationRateText()).toBe('82.2%')

    await wrapper.get('.el-radio-group input[value="7"]').setValue(true)
    await settle(wrapper)
    expect(http.get.mock.calls.filter(([url]) => url.startsWith('/api/analytics/ai-performance')).map(([url]) => url)).toEqual([
      '/api/analytics/ai-performance?days=7',
      '/api/analytics/ai-performance?days=30',
      '/api/analytics/ai-performance?days=7'
    ])
    expect(automationRateText()).toBe('65.4%')
  })
})
