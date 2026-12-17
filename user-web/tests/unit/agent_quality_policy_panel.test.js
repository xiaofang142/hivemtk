import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createPinia } from 'pinia'
import i18n from '@/i18n'
import AgentQualityPolicyPanel from '@/components/AgentQualityPolicyPanel.vue'
import * as policyApi from '@/api/agentQualityPolicy'
import { settle } from './settle-helper.js'

vi.mock('@/api/agentQualityPolicy', () => ({
  getAgentQualityPolicy: vi.fn(),
  updateAgentQualityPolicy: vi.fn()
}))

function mountPanel() {
  return mount(AgentQualityPolicyPanel, {
    props: { accountId: 18 },
    global: { plugins: [createPinia(), ElementPlus, i18n] }
  })
}

describe('AgentQualityPolicyPanel', () => {
  afterEach(() => vi.clearAllMocks())

  it('loads all modules and walks observe to paused to enforce', async () => {
    policyApi.getAgentQualityPolicy.mockImplementation((_, module) => Promise.resolve({
      module,
      agent_id: 63,
      mode: 'paused',
      version: 2,
      min_score: 50,
      validity_seconds: 86400,
      batch_window_seconds: module === 'lead' ? 180 : 30
    }))
    policyApi.updateAgentQualityPolicy.mockResolvedValue({
      module: 'profile',
      agent_id: 63,
      mode: 'enforce',
      version: 3,
      batch_window_seconds: 30
    })
    const wrapper = mountPanel()
    await settle(wrapper)
    expect(policyApi.getAgentQualityPolicy).toHaveBeenCalledTimes(3)
    await wrapper.get('[data-testid="quality-enforce-profile"]').trigger('click')
    expect(policyApi.updateAgentQualityPolicy).toHaveBeenCalledWith(18, {
      module: 'profile',
      agent_id: 63,
      expected_version: 2,
      mode: 'enforce',
      batch_window_seconds: 30
    })
  })

  it('pauses an observed module with its current version', async () => {
    policyApi.getAgentQualityPolicy.mockImplementation((_, module) => Promise.resolve({
      module,
      agent_id: 63,
      mode: 'observe',
      version: 0,
      min_score: 50,
      validity_seconds: 86400,
      batch_window_seconds: module === 'lead' ? 180 : (module === 'reply' ? 0 : 30)
    }))
    policyApi.updateAgentQualityPolicy.mockResolvedValue({
      module: 'lead',
      agent_id: 63,
      mode: 'paused',
      version: 1,
      min_score: 50,
      validity_seconds: 86400,
      batch_window_seconds: 180
    })
    const wrapper = mountPanel()
    await settle(wrapper)
    await wrapper.get('[data-testid="quality-pause-lead"]').trigger('click')
    expect(policyApi.updateAgentQualityPolicy).toHaveBeenCalledWith(18, {
      module: 'lead',
      agent_id: 63,
      expected_version: 0,
      mode: 'paused',
      min_score: 50,
      validity_seconds: 86400,
      batch_window_seconds: 180
    })
  })
})
