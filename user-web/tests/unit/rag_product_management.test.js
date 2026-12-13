import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import RagProductManagement from '@/views/RagProductConfig/RagProductManagement.vue'
import i18n from '@/i18n'
import { settle, settleBody } from './settle-helper'

const api = vi.hoisted(() => ({
  getRagProducts: vi.fn(), createRagProduct: vi.fn(), updateRagProduct: vi.fn(), deleteRagProduct: vi.fn()
}))
vi.mock('@/api/ragProductConfig', () => ({ ragProductConfigAPI: api }))

let wrapper
let previousLocale
let previousStoredLocale

beforeEach(() => {
  previousLocale = i18n.global.locale.value
  previousStoredLocale = localStorage.getItem('app_locale')
  i18n.global.locale.value = 'zh'
  localStorage.setItem('app_locale', 'zh')
  api.getRagProducts.mockResolvedValue({ list: [], total: 0 })
  api.createRagProduct.mockResolvedValue({})
  api.updateRagProduct.mockResolvedValue({})
})

afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
  document.body.innerHTML = ''
  i18n.global.locale.value = previousLocale
  if (previousStoredLocale === null) localStorage.removeItem('app_locale')
  else localStorage.setItem('app_locale', previousStoredLocale)
  vi.clearAllMocks()
})

async function mountProducts(products = []) {
  api.getRagProducts.mockResolvedValue({ list: products, total: products.length })
  wrapper = mount(RagProductManagement, { attachTo: document.body, global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
  return wrapper
}

function product(overrides = {}) {
  return { id: 'product-a', name: '测试产品', category: 'knowledge', temperature: 0.7,
    max_tokens: 1000, top_p: 0.9, frequency_penalty: 0.5, presence_penalty: 0.5,
    is_active: true, ...overrides }
}

async function openCreate() {
  await mountProducts()
  await wrapper.findAll('button').find(button => button.text().includes('新增产品')).trigger('click')
  await settleBody()
}

function parameterField(label) {
  return wrapper.findAllComponents({ name: 'ElFormItem' }).find(field => field.props('label') === label)
}

describe('RAG 产品创建时间', () => {
  it.each([
    ['RFC3339 零时间', '0001-01-01T00:00:00Z'],
    ['数据库零时间', '0001-01-01 08:05:43'],
    ['非法时间', 'not-a-date'],
    ['空时间', null]
  ])('%s显示占位符', async (_label, createdAt) => {
    await mountProducts([product({ created_at: createdAt })])
    expect(wrapper.get('.el-table__body tbody tr td:nth-child(9) .cell').text()).toBe('-')
    expect(api.createRagProduct).not.toHaveBeenCalled()
    expect(api.updateRagProduct).not.toHaveBeenCalled()
  })

  it('有效创建时间按当前语言和时区显示', async () => {
    const createdAt = '2026-12-04T10:20:30-05:00'
    await mountProducts([product({ created_at: createdAt })])
    const formatted = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(createdAt))
    expect(wrapper.get('.el-table__body tbody tr td:nth-child(9) .cell').text()).toBe(formatted)
  })
})

describe('RAG 产品参数编辑', () => {
  it('新建产品保留各参数输入和范围并提交输入值', async () => {
    await openCreate()
    await wrapper.find('input[placeholder="请输入产品名称"]').setValue('合成产品')
    await wrapper.find('input[placeholder="请输入产品类别"]').setValue('knowledge')
    const temperature = parameterField('温度值').findComponent({ name: 'ElSlider' })
    const topP = parameterField('Top-P值').findComponent({ name: 'ElSlider' })
    const frequency = parameterField('频率惩罚').findComponent({ name: 'ElSlider' })
    const presence = parameterField('存在惩罚').findComponent({ name: 'ElSlider' })
    expect(temperature.props()).toMatchObject({ min: 0, max: 2, step: 0.01, showInput: true })
    expect(topP.props()).toMatchObject({ min: 0, max: 1, step: 0.01, showInput: true })
    expect(frequency.props()).toMatchObject({ min: -2, max: 2, step: 0.01, showInput: true })
    expect(presence.props()).toMatchObject({ min: -2, max: 2, step: 0.01, showInput: true })
    const tokenCount = parameterField('最大Token数').findComponent({ name: 'ElInputNumber' })
    const dimensions = parameterField('维度').findComponent({ name: 'ElInputNumber' })
    expect(tokenCount.props()).toMatchObject({ min: 1, max: 4096, step: 1 })
    expect(dimensions.props()).toMatchObject({ min: 256, max: 4096, step: 128 })
    await topP.findComponent({ name: 'ElInputNumber' }).find('input').setValue('0.25')
    await topP.find('input').trigger('change')
    await frequency.findComponent({ name: 'ElInputNumber' }).find('input').setValue('-1.25')
    await frequency.find('input').trigger('change')
    await tokenCount.find('input').setValue('2048')
    await tokenCount.find('input').trigger('change')
    await dimensions.find('input').setValue('1536')
    await dimensions.find('input').trigger('change')
    await settleBody()
    await wrapper.findAll('button').find(button => button.text() === '确定').trigger('click')
    await settleBody()
    expect(api.createRagProduct).toHaveBeenCalledWith(expect.objectContaining({
      name: '合成产品', top_p: 0.25, frequency_penalty: -1.25, max_tokens: 2048,
      embedding_provider_config: expect.objectContaining({ dimension: 1536 })
    }))
    expect(api.updateRagProduct).not.toHaveBeenCalled()
  })

  it('编辑保留零值与负值，取消后新建恢复默认值', async () => {
    await mountProducts([product({ top_p: 0, frequency_penalty: -2, temperature: 0, presence_penalty: 0 })])
    await wrapper.findAll('button').find(button => button.text() === '编辑').trigger('click')
    await settleBody()
    expect(parameterField('Top-P值').find('input').element.value).toBe('0.00')
    expect(parameterField('频率惩罚').find('input').element.value).toBe('-2.00')
    await wrapper.findAll('button').find(button => button.text() === '取消').trigger('click')
    await settleBody()
    await wrapper.findAll('button').find(button => button.text().includes('新增产品')).trigger('click')
    await settleBody()
    expect(Number(parameterField('Top-P值').find('input').element.value)).toBe(0.9)
    expect(Number(parameterField('频率惩罚').find('input').element.value)).toBe(0.5)
    expect(api.createRagProduct).not.toHaveBeenCalled()
    expect(api.updateRagProduct).not.toHaveBeenCalled()
  })

  it('编辑通过参数数字输入更新原产品', async () => {
    await mountProducts([product({ top_p: 0, frequency_penalty: -2 })])
    await wrapper.findAll('button').find(button => button.text() === '编辑').trigger('click')
    await settleBody()
    const topP = parameterField('Top-P值').find('input')
    const frequency = parameterField('频率惩罚').find('input')
    await topP.setValue('0.35')
    await topP.trigger('change')
    await frequency.setValue('-0.75')
    await frequency.trigger('change')
    await settleBody()
    await wrapper.findAll('button').find(button => button.text() === '确定').trigger('click')
    await settleBody()
    expect(api.updateRagProduct).toHaveBeenCalledWith('product-a', expect.objectContaining({
      id: 'product-a', top_p: 0.35, frequency_penalty: -0.75
    }))
    expect(api.createRagProduct).not.toHaveBeenCalled()
  })
})
