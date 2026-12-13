import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { settle } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))

import AutomationHub from '@/views/system/AutomationHub.vue'

let wrapper
let performanceByDays
const performance = automationRate => ({
  total_sessions: 20,
  automation_rate: automationRate,
  llm_calls: 30,
  llm_cost: 0.1234,
  human_handled: 4
})

beforeEach(() => {
  vi.clearAllMocks()
  performanceByDays = { 7: performance(65.43), 30: performance(82.16) }
  http.get.mockImplementation(async url => {
    if (url.startsWith('/api/analytics/ai-performance?days=')) {
      return performanceByDays[url.split('=')[1]]
    }
    return url === '/api/office-hours' ? {} : { list: [] }
  })
})

afterEach(() => {
  wrapper?.unmount()
})

async function mountHub() {
  wrapper = mount(AutomationHub, { global: { plugins: [ElementPlus] } })
  await settle(wrapper)
}

function automationRateText() {
  return wrapper.findAll('.stat').find(stat => stat.find('.l').text() === 'AI 自动化率').find('.v').text()
}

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
