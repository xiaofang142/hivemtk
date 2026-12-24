import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { createRequire } from 'node:module'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import ElementPlus, { ElMessage } from 'element-plus'
import AccountConfig from '@/views/RagProductConfig/AccountConfig.vue'
import i18n from '@/i18n'
import { settle } from './settle-helper'

const api = vi.hoisted(() => ({
  getRagProducts: vi.fn(), getAccountConfig: vi.fn(), updateAccountConfig: vi.fn()
}))
vi.mock('@/api/ragProductConfig', () => ({ ragProductConfigAPI: api }))
vi.mock('@/api/channelGroup', () => ({ listChannelGroupOptions: vi.fn().mockResolvedValue({ list: [
  { group_code: 'sagex', name: 'SageX 采集' },
  { group_code: 'custom', name: '通用回调' }
] }) }))

const { ElForm, ElFormItem } = createRequire(import.meta.url)('element-plus')
let wrapper
const currentForm = () => wrapper.getComponent(ElForm).props('model')
const clickButton = async label => {
  await wrapper.findAll('button').find(button => button.text() === label).trigger('click')
  await settle(wrapper)
}

beforeEach(async () => {
  api.getRagProducts.mockResolvedValue({ list: [{ id: 'kb-a', name: '产品甲' }] })
  wrapper = mount(AccountConfig, { global: { plugins: [createPinia(), ElementPlus, i18n], stubs: { ElForm, ElFormItem } } })
  await settle(wrapper)
})

afterEach(() => {
  wrapper.unmount()
  ElMessage.closeAll()
  vi.restoreAllMocks()
  vi.clearAllMocks()
})

it('空配置只显示两个必填字段错误，不发起保存或提示请求失败', async () => {
  const error = vi.spyOn(ElMessage, 'error')
  await clickButton('保存配置')
  expect(api.updateAccountConfig).not.toHaveBeenCalled()
  expect(error).not.toHaveBeenCalled()
  await vi.waitFor(() => expect(wrapper.findAll('.el-form-item__error')).toHaveLength(2))
})

it('重置未保存配置时清空关联产品和规则并恢复开关和每日限额', async () => {
  Object.assign(currentForm(), { platform: 'sagex', account_id: 'draft-a', rag_product_id: 'kb-a',
    is_auto_reply_enabled: true, is_rag_enabled: true, max_daily_queries: 7 })
  await clickButton('添加规则')
  expect(wrapper.find('.reply-rule-item').exists()).toBe(true)
  await clickButton('重置')
  expect(wrapper.find('.reply-rule-item').exists()).toBe(false)
  expect(currentForm()).toMatchObject({ platform: 'sagex', account_id: '', rag_product_id: '',
    is_auto_reply_enabled: false, is_rag_enabled: false, max_daily_queries: 1000, reply_rules: [] })
  expect(api.updateAccountConfig).not.toHaveBeenCalled()
})

it('保存后能回读关键词，重复重置保留平台并清空账号和规则，切换平台不恢复旧账号', async () => {
  const saved = { platform: 'sagex', account_id: 'mock-a', rag_product_id: 'kb-a',
    is_auto_reply_enabled: true, is_rag_enabled: true, max_daily_queries: 32,
    reply_rules: [{ priority: 1, keywords: ['甲', '乙'], reply_template: '答复', is_active: true }] }
  api.getAccountConfig.mockResolvedValue(saved)
  Object.assign(currentForm(), { platform: 'sagex', account_id: 'mock-a' })
  await clickButton('保存配置')
  expect(api.updateAccountConfig).toHaveBeenCalledOnce()
  expect(wrapper.get('input[placeholder="关键词(逗号分隔)"]').element.value).toBe('甲,乙')
  await wrapper.get('input[placeholder="关键词(逗号分隔)"]').setValue('修改')
  await clickButton('重置')
  expect(currentForm()).toMatchObject({ platform: 'sagex', account_id: '', rag_product_id: '', reply_rules: [] })
  await clickButton('添加规则')
  expect(wrapper.get('input[placeholder="关键词(逗号分隔)"]').element.value).toBe('')
  await clickButton('删除')
  await clickButton('重置')
  expect(wrapper.find('.reply-rule-item').exists()).toBe(false)
  expect(saved.reply_rules[0].keywords).toEqual(['甲', '乙'])
  Object.assign(currentForm(), { account_id: 'mock-a', rag_product_id: 'kb-a' })
  await clickButton('添加规则')
  const platform = wrapper.getComponent({ name: 'ElSelect' })
  platform.vm.$emit('update:modelValue', 'custom')
  platform.vm.$emit('change', 'custom')
  await settle(wrapper)
  expect(currentForm()).toMatchObject({ platform: 'custom', account_id: '', rag_product_id: '', reply_rules: [] })
  await clickButton('重置')
  expect(currentForm()).toMatchObject({ platform: 'custom', account_id: '', rag_product_id: '', reply_rules: [] })
  expect(api.updateAccountConfig).toHaveBeenCalledOnce()
})

it('保存后切换平台，先前账号的迟到结果不能覆盖新草稿', async () => {
  let finishRead
  api.getAccountConfig.mockReturnValueOnce(new Promise(resolve => { finishRead = resolve }))
  Object.assign(currentForm(), { platform: 'sagex', account_id: 'mock-a' })
  await clickButton('保存配置')
  expect(api.getAccountConfig).toHaveBeenCalledWith({ platform: 'sagex', account_id: 'mock-a' })
  const platform = wrapper.getComponent({ name: 'ElSelect' })
  platform.vm.$emit('update:modelValue', 'custom')
  platform.vm.$emit('change', 'custom')
  await wrapper.get('input[placeholder="输入平台账号ID"]').setValue('mock-b')
  finishRead({ platform: 'sagex', account_id: 'mock-a', max_daily_queries: 71 })
  await settle(wrapper)
  expect(currentForm()).toMatchObject({ platform: 'custom', account_id: 'mock-b', max_daily_queries: 1000 })
})
