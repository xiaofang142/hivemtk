import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { settle, settleBody } from './settle-helper'

const featureFlagApi = vi.hoisted(() => ({
  list: vi.fn(),
  stale: vi.fn(),
  create: vi.fn(),
  update: vi.fn(),
  remove: vi.fn(),
  enable: vi.fn(),
  disable: vi.fn(),
  setRollout: vi.fn(),
  auditLogs: vi.fn(),
  evalLogs: vi.fn()
}))

vi.mock('@/api/featureFlags', () => featureFlagApi)

import FeatureFlags from '@/views/system/FeatureFlags.vue'

enableAutoUnmount(afterEach)

const flags = [
  { id: 1, key: 'billing.alpha', name: 'Alpha billing', description: '', tags: 'billing', enabled: false, rollout_percentage: 0 },
  { id: 2, key: 'support.beta', name: 'Beta support', description: '', tags: 'support', enabled: false, rollout_percentage: 0 }
]

const mountFlags = async () => {
  const wrapper = mount(FeatureFlags, { global: { plugins: [ElementPlus] } })
  await settle(wrapper)
  return wrapper
}

describe('system/FeatureFlags.vue stale filter', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    featureFlagApi.list.mockResolvedValue({ list: flags, total: flags.length })
    featureFlagApi.stale.mockResolvedValue({ list: flags, total: flags.length })
  })

  it('combines the stale state filter with the keyword filter', async () => {
    const wrapper = await mountFlags()
    const stateSelect = wrapper.findComponent({ name: 'ElSelect' })

    stateSelect.vm.$emit('update:modelValue', 'stale')
    await settle(wrapper)
    await wrapper.get('.toolbar input').setValue('alpha')
    await settle(wrapper)
    await settleBody()

    const tableText = wrapper.get('.el-table').text()
    expect(tableText).toContain('billing.alpha')
    expect(tableText).not.toContain('support.beta')
  })

  it('documents the exact context separator used by backend rollout bucketing', async () => {
    const wrapper = await mountFlags()

    expect(wrapper.text()).toContain('hash(key + ":" + context_id) % 100')
  })
})
