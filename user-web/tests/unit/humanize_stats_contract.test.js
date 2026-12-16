import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import Panel from '@/views/humanize/Panel.vue'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({
  getHumanizeScores: vi.fn(),
  getHumanizeScoreStats: vi.fn(),
  getChampionBaselines: vi.fn(),
  getLowQualitySamples: vi.fn()
}))
vi.mock('@/api/tuning', () => api)

let wrapper
beforeEach(() => {
  i18n.global.locale.value = 'zh'
  api.getHumanizeScores.mockResolvedValue({ list: [], total: 0 })
  api.getChampionBaselines.mockResolvedValue({ list: [{ id: 'baseline-1', scenario: 'sales', staff_id: 's1', avg_reward: 0.8 }] })
  api.getLowQualitySamples.mockResolvedValue({ list: [], total: 0 })
  api.getHumanizeScoreStats.mockResolvedValue({
    days: 1,
    avg_score: 0.812,
    passed_count: 10,
    failed_count: 3,
    total_count: 13,
    pass_rate: 0.769
  })
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = undefined
  vi.restoreAllMocks()
  vi.resetAllMocks()
})

describe('拟人度评估统计卡片', () => {
  it('按 24 小时窗口读取后端真实字段，统计总数与低质数不再恒为 0', async () => {
    wrapper = mount(Panel, { global: { plugins: [ElementPlus, i18n], stubs: { Refresh: true } } })
    await settle(wrapper)
    expect(api.getHumanizeScoreStats).toHaveBeenCalledWith({ days: 1 })
    expect(wrapper.findAll('.stat-value').slice(0, 4).map(item => item.text())).toEqual(['13', '0.812', '3', '1'])
  })

  it('统计接口失败时告知用户并清空数值，不显示伪零值', async () => {
    api.getHumanizeScoreStats.mockRejectedValue(new Error('stats offline'))
    wrapper = mount(Panel, { global: { plugins: [ElementPlus, i18n], stubs: { Refresh: true } } })
    await settle(wrapper)
    expect(ElMessage.error).toHaveBeenCalledWith('统计加载失败：stats offline')
    expect(wrapper.findAll('.stat-value').slice(0, 3).map(item => item.text())).toEqual(['0', '0.000', '0'])
  })
})
