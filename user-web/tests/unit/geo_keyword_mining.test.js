import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({
  getKeywordFunnel: vi.fn(),
  getKeywordList: vi.fn(),
  getConfig: vi.fn()
}))

vi.mock('@/api/geo', () => ({ geoApi: api }))

import KeywordMining from '@/views/geo/KeywordMining.vue'

let wrapper

beforeEach(() => {
  vi.clearAllMocks()
  api.getKeywordFunnel.mockResolvedValue({})
  api.getKeywordList.mockResolvedValue({ list: [], total: 0 })
  api.getConfig.mockResolvedValue({})
})

afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
})

describe('关键词蒸馏页面', () => {
  it('初始化时只读取一次漏斗统计', async () => {
    wrapper = mount(KeywordMining, { global: { plugins: [ElementPlus, i18n] } })
    await settle(wrapper)
    expect(api.getKeywordList).toHaveBeenCalledTimes(1)
    expect(api.getKeywordFunnel).toHaveBeenCalledTimes(1)
    expect(api.getConfig).toHaveBeenCalledTimes(1)
  })
})
