import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import { settle, settleBody } from './settle-helper'
import { getDashboardData, getRealtimeActivities } from '@/api/dashboardScreen.js'
import { safeInit, safeDispose } from '@/utils/echarts'

vi.mock('@/api/dashboardScreen.js', () => ({
  getDashboardData: vi.fn().mockResolvedValue({}),
  getRealtimeActivities: vi.fn().mockResolvedValue([])
}))
vi.mock('@/utils/echarts', () => ({
  safeInit: vi.fn(() => ({ setOption: vi.fn(), resize: vi.fn() })),
  safeDispose: vi.fn()
}))

import DashboardScreen from '@/views/dashboardScreen/List.vue'

let wrapper
let fullscreenElement
let requestFullscreen
let exitFullscreen
let originalFullscreenElement
let originalRequestFullscreen
let originalExitFullscreen
let originalLocale

const fullscreenButton = () => wrapper.findAll('button').find(button => button.text().endsWith('全屏'))

beforeEach(() => {
  vi.clearAllMocks()
  originalLocale = i18n.global.locale.value
  i18n.global.locale.value = 'zh'
  fullscreenElement = null
  originalFullscreenElement = Object.getOwnPropertyDescriptor(document, 'fullscreenElement')
  originalRequestFullscreen = Object.getOwnPropertyDescriptor(document.documentElement, 'requestFullscreen')
  originalExitFullscreen = Object.getOwnPropertyDescriptor(document, 'exitFullscreen')
  Object.defineProperty(document, 'fullscreenElement', { configurable: true, get: () => fullscreenElement })
  requestFullscreen = vi.fn().mockImplementation(async () => {
    fullscreenElement = document.documentElement
    document.dispatchEvent(new Event('fullscreenchange'))
  })
  exitFullscreen = vi.fn().mockImplementation(async () => {
    fullscreenElement = null
    document.dispatchEvent(new Event('fullscreenchange'))
  })
  Object.defineProperty(document.documentElement, 'requestFullscreen', { configurable: true, value: requestFullscreen })
  Object.defineProperty(document, 'exitFullscreen', { configurable: true, value: exitFullscreen })
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = undefined
  i18n.global.locale.value = originalLocale
  if (originalFullscreenElement) Object.defineProperty(document, 'fullscreenElement', originalFullscreenElement)
  else Reflect.deleteProperty(document, 'fullscreenElement')
  if (originalRequestFullscreen) Object.defineProperty(document.documentElement, 'requestFullscreen', originalRequestFullscreen)
  else Reflect.deleteProperty(document.documentElement, 'requestFullscreen')
  if (originalExitFullscreen) Object.defineProperty(document, 'exitFullscreen', originalExitFullscreen)
  else Reflect.deleteProperty(document, 'exitFullscreen')
  vi.useRealTimers()
  vi.restoreAllMocks()
})

async function mountScreen() {
  wrapper = mount(DashboardScreen, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
}

describe('Dashboard screen fullscreen', () => {
  it('waits for the document to enter fullscreen before changing the button label', async () => {
    let enterFullscreen
    requestFullscreen.mockReturnValue(new Promise(resolve => { enterFullscreen = resolve }))
    await mountScreen()
    await fullscreenButton().trigger('click')
    await settle(wrapper)
    expect(requestFullscreen).toHaveBeenCalledOnce()
    expect(fullscreenButton().text()).toBe('全屏')
    await fullscreenButton().trigger('click')
    expect(requestFullscreen).toHaveBeenCalledOnce()

    fullscreenElement = document.documentElement
    document.dispatchEvent(new Event('fullscreenchange'))
    enterFullscreen()
    await settle(wrapper)
    expect(fullscreenButton().text()).toBe('退出全屏')

    await fullscreenButton().trigger('click')
    await settle(wrapper)
    expect(exitFullscreen).toHaveBeenCalledOnce()
    expect(fullscreenButton().text()).toBe('全屏')
  })

  it('keeps the entry label when the browser rejects fullscreen', async () => {
    requestFullscreen.mockRejectedValueOnce(new Error('Fullscreen denied'))
    await mountScreen()
    await fullscreenButton().trigger('click')
    await settle(wrapper)
    expect(fullscreenButton().text()).toBe('全屏')
    expect(wrapper.get('[role="alert"]').text()).toContain('未能进入全屏')
    await fullscreenButton().trigger('click')
    await settle(wrapper)
    expect(fullscreenButton().text()).toBe('退出全屏')
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })

  it('reports a fulfilled request that left the document in windowed mode', async () => {
    requestFullscreen.mockResolvedValueOnce(undefined)
    await mountScreen()
    await fullscreenButton().trigger('click')
    await settle(wrapper)
    expect(fullscreenButton().text()).toBe('全屏')
    expect(wrapper.get('[role="alert"]').text()).toContain('未能进入全屏')
  })

  it('explains when fullscreen is unavailable', async () => {
    Reflect.deleteProperty(document.documentElement, 'requestFullscreen')
    await mountScreen()
    await fullscreenButton().trigger('click')
    await settle(wrapper)
    expect(fullscreenButton().text()).toBe('全屏')
    expect(wrapper.get('[role="alert"]').text()).toContain('不支持全屏')
  })

  it('handles Enter once per key press without a second native activation', async () => {
    await mountScreen()
    const enter = new KeyboardEvent('keydown', { key: 'Enter', cancelable: true })
    fullscreenButton().element.dispatchEvent(enter)
    await settle(wrapper)
    expect(enter.defaultPrevented).toBe(true)
    expect(requestFullscreen).toHaveBeenCalledOnce()
    expect(fullscreenButton().text()).toBe('退出全屏')
    await fullscreenButton().trigger('keydown', { key: 'Enter', repeat: true })
    expect(exitFullscreen).not.toHaveBeenCalled()
    await fullscreenButton().trigger('keydown', { key: 'Enter' })
    await settle(wrapper)
    expect(exitFullscreen).toHaveBeenCalledOnce()
    expect(fullscreenButton().text()).toBe('全屏')
  })

  it('synchronizes the label after Escape exits fullscreen', async () => {
    await mountScreen()
    await fullscreenButton().trigger('click')
    await settle(wrapper)
    expect(fullscreenButton().text()).toBe('退出全屏')

    fullscreenElement = null
    document.dispatchEvent(new Event('fullscreenchange'))
    await settle(wrapper)
    expect(fullscreenButton().text()).toBe('全屏')
    expect(exitFullscreen).not.toHaveBeenCalled()
  })

  it('reflects an existing fullscreen document and keeps it after a rejected exit', async () => {
    fullscreenElement = document.documentElement
    exitFullscreen.mockRejectedValue(new Error('Exit denied'))
    await mountScreen()
    expect(fullscreenButton().text()).toBe('退出全屏')
    await fullscreenButton().trigger('click')
    await settle(wrapper)
    expect(fullscreenButton().text()).toBe('退出全屏')
    expect(wrapper.get('[role="alert"]').text()).toContain('未能退出全屏')
    fullscreenElement = null
    document.dispatchEvent(new Event('fullscreenchange'))
    await settle(wrapper)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })

  it('releases fullscreen acquired by this dashboard on navigation', async () => {
    await mountScreen()
    await fullscreenButton().trigger('click')
    await settle(wrapper)
    wrapper.unmount()
    wrapper = undefined
    expect(exitFullscreen).toHaveBeenCalledOnce()
  })

  it('leaves pre-existing fullscreen untouched on navigation', async () => {
    fullscreenElement = document.documentElement
    await mountScreen()
    wrapper.unmount()
    wrapper = undefined
    expect(exitFullscreen).not.toHaveBeenCalled()
  })

  it('releases a late fullscreen grant after the screen has unmounted', async () => {
    let grant
    requestFullscreen.mockReturnValueOnce(new Promise(resolve => { grant = resolve }))
    await mountScreen()
    await fullscreenButton().trigger('click')
    wrapper.unmount()
    wrapper = undefined
    fullscreenElement = document.documentElement
    grant()
    await settleBody()
    expect(exitFullscreen).toHaveBeenCalledOnce()
  })

  it('removes its fullscreen listener when unmounted', async () => {
    const addListener = vi.spyOn(document, 'addEventListener')
    const removeListener = vi.spyOn(document, 'removeEventListener')
    await mountScreen()
    const listener = addListener.mock.calls.find(([event]) => event === 'fullscreenchange')?.[1]
    expect(listener).toBeTypeOf('function')
    wrapper.unmount()
    wrapper = undefined
    expect(removeListener).toHaveBeenCalledWith('fullscreenchange', listener)
  })
})

describe('Dashboard screen lifecycle', () => {
  it('resizes on fullscreen changes and disposes every chart once before leaving', async () => {
    await mountScreen()
    const charts = safeInit.mock.results.map(result => result.value)
    expect(charts).toHaveLength(6)
    fullscreenElement = document.documentElement
    document.dispatchEvent(new Event('fullscreenchange'))
    await settle(wrapper)
    expect(charts.every(chart => chart.resize.mock.calls.length === 1)).toBe(true)
    wrapper.unmount()
    wrapper = undefined
    window.dispatchEvent(new Event('resize'))
    expect(charts.every(chart => chart.resize.mock.calls.length === 1)).toBe(true)
    expect(safeDispose.mock.calls.map(([chart]) => chart)).toEqual(charts)
  })

  it('skips overlapping activity requests and stops the interval on navigation', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    let finish
    getRealtimeActivities.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await mountScreen()
    vi.advanceTimersByTime(10000)
    expect(getRealtimeActivities).toHaveBeenCalledOnce()
    finish([{ type: 'clue', title: '新线索：测试' }])
    await settle(wrapper)
    expect(wrapper.get('.activity-item').text()).toContain('新线索：测试')
    vi.advanceTimersByTime(5000)
    expect(getRealtimeActivities).toHaveBeenCalledTimes(2)
    wrapper.unmount()
    wrapper = undefined
    vi.advanceTimersByTime(5000)
    expect(getRealtimeActivities).toHaveBeenCalledTimes(2)
  })

  it('ignores a dashboard response arriving after navigation', async () => {
    let finish
    getDashboardData.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await mountScreen()
    wrapper.unmount()
    wrapper = undefined
    finish({ kpis: [] })
    await settleBody()
    expect(safeInit).not.toHaveBeenCalled()
  })
})
