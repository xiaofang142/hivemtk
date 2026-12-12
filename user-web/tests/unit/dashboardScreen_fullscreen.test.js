import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import i18n from '@/i18n'
import { settle } from './settle-helper'

vi.mock('@/api/dashboardScreen.js', () => ({
  getDashboardData: vi.fn().mockResolvedValue({}),
  getRealtimeActivities: vi.fn().mockResolvedValue([])
}))
vi.mock('@/utils/echarts', () => ({
  safeInit: () => ({ setOption: vi.fn() })
}))

import DashboardScreen from '@/views/dashboardScreen/List.vue'

let wrapper
let fullscreenElement
let requestFullscreen
let exitFullscreen
let originalFullscreenElement
let originalRequestFullscreen
let originalExitFullscreen

const fullscreenButton = () => wrapper.findAll('button').find(button => button.text().endsWith('全屏'))

beforeEach(() => {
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
  if (originalFullscreenElement) Object.defineProperty(document, 'fullscreenElement', originalFullscreenElement)
  else Reflect.deleteProperty(document, 'fullscreenElement')
  if (originalRequestFullscreen) Object.defineProperty(document.documentElement, 'requestFullscreen', originalRequestFullscreen)
  else Reflect.deleteProperty(document.documentElement, 'requestFullscreen')
  if (originalExitFullscreen) Object.defineProperty(document, 'exitFullscreen', originalExitFullscreen)
  else Reflect.deleteProperty(document, 'exitFullscreen')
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
    requestFullscreen.mockRejectedValue(new Error('Fullscreen denied'))
    await mountScreen()
    await fullscreenButton().trigger('click')
    await settle(wrapper)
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
