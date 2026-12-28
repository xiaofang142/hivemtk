import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessageBox } from 'element-plus'
import { createI18n } from 'vue-i18n'
import modelJourney from '@/i18n/locales/modelJourney.zh.json'

vi.mock('vue-router', () => ({ useRoute: () => ({ query: {} }), useRouter: () => ({ replace: vi.fn() }) }))

const api = vi.hoisted(() => ({
  getModelList: vi.fn(),
  getSceneRouting: vi.fn(),
  getFallbackStrategy: vi.fn(),
  getCostStats: vi.fn(),
  getDailyUsage: vi.fn(),
  getAuditHistory: vi.fn(),
  getModelTypeStats: vi.fn(),
  getHealth: vi.fn(),
  getEgressAlerts: vi.fn(),
  getStats: vi.fn(),
  getUsage: vi.fn(),
  getCostStatsLegacy: vi.fn(),
  getPlatformUsage: vi.fn(),
  getModelDetail: vi.fn(),
  getPlatformLlmProviders: vi.fn(),
  updateModel: vi.fn(),
  createModel: vi.fn()
}))

vi.mock('@/api/llmRouting.js', () => ({
  LlmRoutingApi: {
    getModelList: api.getModelList,
    getSceneRouting: api.getSceneRouting,
    getFallbackStrategy: api.getFallbackStrategy,
    getCostStats: api.getCostStats,
    getDailyUsage: api.getDailyUsage,
    getAuditHistory: api.getAuditHistory,
    getModelTypeStats: api.getModelTypeStats,
    getHealth: api.getHealth,
    getEgressAlerts: api.getEgressAlerts,
    getStats: api.getStats,
    getUsage: api.getUsage,
    getPlatformUsage: api.getPlatformUsage,
    getModelDetail: api.getModelDetail,
    getPlatformLlmProviders: api.getPlatformLlmProviders,
    updateModel: api.updateModel,
    createModel: api.createModel
  }
}))

import List from '@/views/llmRouting/List.vue'
import { settle, settleBody } from './settle-helper'

const mounted = []

beforeEach(() => {
  api.getModelList.mockReset()
  api.getModelList.mockResolvedValue([])
  api.getSceneRouting.mockReset()
  api.getSceneRouting.mockResolvedValue([])
  api.getFallbackStrategy.mockReset()
  api.getFallbackStrategy.mockResolvedValue({})
  api.getCostStats.mockReset()
  api.getCostStats.mockResolvedValue({})
  api.getDailyUsage.mockReset()
  api.getDailyUsage.mockResolvedValue([])
  api.getAuditHistory.mockReset()
  api.getAuditHistory.mockResolvedValue([])
  api.getModelTypeStats.mockReset()
  api.getModelTypeStats.mockResolvedValue({ by_provider_type: [] })
  api.getHealth.mockReset()
  api.getHealth.mockResolvedValue({})
  api.getEgressAlerts.mockReset()
  api.getEgressAlerts.mockResolvedValue([])
  api.getStats.mockReset()
  api.getUsage.mockReset()
  api.getPlatformUsage.mockReset()
  api.getModelDetail.mockReset()
  api.getPlatformLlmProviders.mockReset()
  api.getPlatformLlmProviders.mockResolvedValue([])
  api.updateModel.mockReset().mockResolvedValue('saved')
  api.createModel.mockReset().mockResolvedValue({})
})

afterEach(() => {
  while (mounted.length) mounted.pop().unmount()
  vi.restoreAllMocks()
  document.body.innerHTML = ''
})

function mountPage() {
  const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh: { modelJourney } } })
  const w = mount(List, { global: { plugins: [ElementPlus, i18n] } })
  mounted.push(w)
  return w
}

function selfModelRow() {
  return {
    name: 'merchant-sensenova-t18',
    source: 'self',
    vendor: '其它',
    model: 'sensenova-6.8-flash-lite',
    enabled: true,
    max_rpm: 60,
    cost_per_1k: 0,
    base_url: 'https://llm.example/v1',
    api_key_set: true,
    quality_score: 0.95,
    no_fc: false,
    accounts: [{
      base_url: 'https://llm.example/v1',
      model: 'sensenova-6.8-flash-lite',
      api_key_set: true,
      api_type: 'openai',
      qps: 5,
      burst: 10,
      max_concurrency: 0,
      weight: 1
    }]
  }
}

function findSelfEditButton(w) {
  return w.findAll('.el-table__row')[0].findAll('button').find(b => b.text().trim() === '编辑')
}

async function editModel(row = selfModelRow()) {
  api.getModelList.mockResolvedValue([row])
  api.getModelDetail.mockResolvedValue({ data: row })
  const page = mountPage()
  await settle(page)
  await findSelfEditButton(page).trigger('click')
  await settle(page)
  return page
}

async function clickDialogButton(page, label) {
  await page.findAll('.el-dialog button').find(button => button.text() === label).trigger('click')
  await settle(page)
}

describe('LLM 路由页 · 平台用量 Tab', () => {
  it('挂载即分页拉取明细（page/page_size 透传），行成本按分→元两位小数渲染', async () => {
    api.getPlatformUsage.mockResolvedValue({
      list: [
        {
          id: 1, provider: 'plat-a', model: 'm1', plan_code: 'plan-x',
          scenario: 'sop_reply', prompt_tokens: 1500, completion_tokens: 200,
          input_cost_cents: 10, output_cost_cents: 14, total_cost_cents: 24,
          occurred_at: '2026-11-11T08:00:00Z'
        },
        {
          id: 2, provider: 'plat-b', model: 'm2', plan_code: 'plan-y',
          scenario: 'intent', prompt_tokens: 1000, completion_tokens: 100,
          input_cost_cents: 0, output_cost_cents: 0, total_cost_cents: 0,
          occurred_at: '2026-11-11T09:00:00Z'
        }
      ],
      total: 2
    })

    const w = mountPage()
    await settle(w)

    expect(api.getPlatformUsage).toHaveBeenCalled()
    const [params] = api.getPlatformUsage.mock.calls[0]
    expect(params).toEqual({ page: 1, page_size: 20 })

    const text = w.text()
    expect(text).toContain('平台用量')
    expect(text).toContain('plat-a')
    expect(text).toContain('plan-x')
    // 整数分 → 元：10 分 = ¥0.10、14 分 = ¥0.14、24 分 = ¥0.24
    expect(text).toContain('¥0.10')
    expect(text).toContain('¥0.14')
    expect(text).toContain('¥0.24')
    expect(text).toContain('¥0.00')
  })

  it('空明细渲染空态文案，不白屏', async () => {
    api.getPlatformUsage.mockResolvedValue({ list: [], total: 0 })
    const w = mountPage()
    await settle(w)
    expect(w.text()).toContain('暂无平台用量明细')
  })

  it('仅取脱敏详情，默认收起高级设置，取消更换后不回传密钥或编辑状态', async () => {
    const row = selfModelRow()
    row.api_key = 'unexpected-secret'
    row.accounts[0].api_key = 'unexpected-secret'
    const page = await editModel(row)
    expect(api.getModelDetail.mock.calls).toEqual([[row.name]])
    expect(page.get('.el-dialog').text()).toContain('已配置')
    expect(page.find('.el-dialog input[type=password]').exists()).toBe(false)
    expect(page.get('.el-dialog details').element.open).toBe(false)
    await clickDialogButton(page, '更换密钥')
    const input = page.get('.el-dialog input[type=password]')
    expect(input.element.value).toBe('')
    await input.setValue('unsaved')
    await clickDialogButton(page, '取消更换')
    await clickDialogButton(page, '确定')
    expect(api.updateModel).toHaveBeenCalledTimes(1)
    const payload = api.updateModel.mock.calls[0][1]
    expect(payload.accounts).toEqual([{ base_url: row.base_url, model: row.model, api_type: 'openai', qps: 5, burst: 10, weight: 1, max_concurrency: 0, api_key: '' }])
    expect(payload.api_key).toBe('')
    expect(JSON.stringify(payload)).not.toMatch(/unsaved|unexpected-secret|_original|_key_set/)
  })

  it('旧单账号未换密钥时保留顶层形态，禁止更改端点后沿用旧密钥', async () => {
    const row = selfModelRow()
    delete row.accounts
    const page = await editModel(row)
    await clickDialogButton(page, '确定')
    const payload = api.updateModel.mock.calls[0][1]
    expect(payload).not.toHaveProperty('accounts')
    expect(payload).toMatchObject({ model: row.model, base_url: row.base_url, api_key: '' })
    const second = await editModel(row)
    await second.get('.model-account-card input').setValue('https://replacement.example/v1')
    await clickDialogButton(second, '确定')
    expect(api.updateModel).toHaveBeenCalledTimes(1)
    await clickDialogButton(second, '更换密钥')
    await second.get('input[type=password]').setValue('replacement')
    await clickDialogButton(second, '确定')
    expect(api.updateModel.mock.calls[1][1].api_key).toBe('replacement')
  })

  it('同端点删除首账号后需明确为剩余账号更换密钥', async () => {
    const row = selfModelRow()
    row.accounts.push({ ...row.accounts[0], weight: 3 })
    const page = await editModel(row)
    await clickDialogButton(page, '删除账号')
    await clickDialogButton(page, '确定')
    expect(api.updateModel).not.toHaveBeenCalled()
    expect(page.get('.el-dialog').text()).toContain('无法确认')
    await clickDialogButton(page, '更换密钥')
    await page.get('input[type=password]').setValue('replacement')
    await clickDialogButton(page, '确定')
    expect(api.updateModel.mock.calls[0][1].accounts).toMatchObject([{ api_key: 'replacement', weight: 3 }])
  })

  it('切换平台清除草稿并确认影响，取消不写，确认后仅提交平台配置', async () => {
    const confirm = vi.spyOn(ElMessageBox, 'confirm').mockRejectedValueOnce('cancel').mockResolvedValueOnce('confirm')
    api.getPlatformLlmProviders.mockResolvedValue([{ provider_name: 'shared', model: 'text' }])
    const page = await editModel()
    await clickDialogButton(page, '更换密钥')
    await page.get('input[type=password]').setValue('draft')
    await page.get('.el-dialog input[value=platform]').setValue()
    await clickDialogButton(page, '确定')
    expect(confirm.mock.calls[0][0]).toContain('清除')
    expect(api.updateModel).not.toHaveBeenCalled()
    await clickDialogButton(page, '确定')
    expect(api.updateModel.mock.calls[0][1]).toMatchObject({ source: 'platform', accounts: [], api_key: '', platform_provider_name: 'shared' })
    expect(JSON.stringify(api.updateModel.mock.calls)).not.toContain('draft')
  })

  it('编辑详情返回前保持按钮 loading 且不先打开空白弹窗', async () => {
    const row = selfModelRow()
    api.getModelList.mockResolvedValue([row])
    let resolveDetail
    const detailPromise = new Promise(resolve => { resolveDetail = resolve })
    api.getModelDetail.mockReturnValue(detailPromise)
    const w = mountPage()
    await settle(w)
    const editButton = findSelfEditButton(w)
    expect(editButton).toBeTruthy()
    await editButton.trigger('click')
    await settleBody()
    expect(document.body.querySelector('.el-dialog')).toBeNull()
    expect(w.element.querySelector('.el-dialog')).toBeNull()
    expect(editButton.classes()).toContain('is-loading')

    resolveDetail(row)
    await settle(w)
    expect(w.get('.el-dialog').text()).toContain('更换密钥')
    expect(editButton.classes()).not.toContain('is-loading')
  })

  it('编辑详情读取失败时提示重试且不打开空白弹窗', async () => {
    const row = selfModelRow()
    api.getModelList.mockResolvedValue([row])
    api.getModelDetail.mockRejectedValue(new Error('boom'))
    const w = mountPage()
    await settle(w)
    const editButton = findSelfEditButton(w)
    await editButton.trigger('click')
    await settleBody()
    expect(document.body.querySelector('.el-dialog')).toBeNull()
    expect(w.element.querySelector('.el-dialog')).toBeNull()
    expect(editButton.classes()).not.toContain('is-loading')
    expect(document.body.textContent).toContain('加载模型配置失败')
  })
})
