import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { settle } from './settle-helper'

const ltcApi = vi.hoisted(() => ({
  getLTCConfig: vi.fn(),
  saveLTCConfig: vi.fn()
}))

vi.mock('@/api/ltcConfig', () => ({
  getLTCConfig: ltcApi.getLTCConfig,
  saveLTCConfig: ltcApi.saveLTCConfig
}))

import LTCConfig from '@/views/system/LTCConfig.vue'

enableAutoUnmount(afterEach)

const storedConfig = {
  enabled: true,
  stages_enabled: {
    opportunity: true,
    outreach: false,
    quote: true,
    bill: true,
    payment: false,
    collection: true
  },
  thresholds: {
    lead_score: 70,
    confidence: 0.8,
    discount_percent: 15,
    win_probability: 0.5
  },
  reach_rollout: {
    mode: 'whitelist',
    whitelist: ['one:user-1', 'one:user-2'],
    whitelist_entries: 2
  },
  degraded: false,
  threshold_bounds: {
    lead_score: { min: 1, max: 100, zero_legal: false, desc: '1~100' },
    confidence: { min: 0.001, max: 1, zero_legal: false, desc: '0.001~1' },
    discount_percent: { min: 0, max: 100, zero_legal: true, desc: '0~100' },
    win_probability: { min: 0.001, max: 1, zero_legal: false, desc: '0.001~1' }
  }
}

const mountConfig = async () => {
  const wrapper = mount(LTCConfig, {
    global: { plugins: [ElementPlus] }
  })
  await settle(wrapper)
  return wrapper
}

const saveButton = (wrapper) => wrapper.get('.actions button.el-button--primary')

describe('system/LTCConfig.vue whole-document contract', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    ltcApi.getLTCConfig.mockResolvedValue(structuredClone(storedConfig))
    ltcApi.saveLTCConfig.mockResolvedValue({ persisted: true, effective: structuredClone(storedConfig) })
  })

  it.each([
    { mode: 'halt', whitelist: null },
    { mode: 'whitelist', whitelist: ['one:user-1', 'one:user-2'] }
  ])('preserves $mode and submits only writable fields when changing the master switch', async ({ mode, whitelist }) => {
    ltcApi.getLTCConfig.mockResolvedValue({
      ...structuredClone(storedConfig), reach_rollout: { mode, whitelist, whitelist_entries: whitelist?.length ?? 0 }
    })
    const wrapper = await mountConfig()
    await wrapper.get('.master-body .el-switch').trigger('click')
    await saveButton(wrapper).trigger('click')
    await settle(wrapper)
    expect(ltcApi.saveLTCConfig).toHaveBeenCalledWith({
      enabled: false,
      stages_enabled: storedConfig.stages_enabled,
      thresholds: storedConfig.thresholds,
      reach_rollout: { mode, whitelist: whitelist ?? [] }
    })
  })

  it('does not submit a whole-document save after a degraded configuration read', async () => {
    ltcApi.getLTCConfig.mockResolvedValue({
      ...storedConfig,
      degraded: true,
      reach_rollout: { mode: 'shadow', whitelist: [], whitelist_entries: 0 }
    })
    const wrapper = await mountConfig()

    await saveButton(wrapper).trigger('click')
    await settle()

    expect(ltcApi.saveLTCConfig).not.toHaveBeenCalled()
  })

  it('does not submit a whole-document save after the configuration read fails', async () => {
    ltcApi.getLTCConfig.mockRejectedValue(new Error('store unavailable'))
    const wrapper = await mountConfig()

    await saveButton(wrapper).trigger('click')
    await settle()

    expect(ltcApi.saveLTCConfig).not.toHaveBeenCalled()
    ltcApi.getLTCConfig.mockResolvedValue(structuredClone(storedConfig))
    await wrapper.get('.actions button:nth-child(2)').trigger('click')
    await settle(wrapper)
    expect(saveButton(wrapper).element.disabled).toBe(false)
  })

  it('blocks a partial refresh even when a previous read succeeded', async () => {
    const wrapper = await mountConfig()
    ltcApi.getLTCConfig.mockRejectedValue(new Error('store unavailable'))
    await wrapper.get('.actions button:nth-child(2)').trigger('click')
    await settle(wrapper)
    expect(saveButton(wrapper).element.disabled).toBe(true)
    expect(wrapper.text()).toContain('读取失败')
  })
})
