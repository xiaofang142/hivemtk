import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import Integration from '@/views/aiAgent/CustomIntegration.vue'
import { settle } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))
let wrapper

beforeEach(async () => {
  vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  http.get.mockResolvedValue([])
  http.post.mockReset()
  wrapper = mount(Integration, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
})

afterEach(() => {
  wrapper.unmount()
  vi.restoreAllMocks()
})

it('纯空白名称不会导入工具或创建服务', async () => {
  Object.assign(wrapper.vm.openapiForm, { name: '   ', base_url: 'https://fixture.invalid', schema_json: '{}' })
  Object.assign(wrapper.vm.mcpForm, { name: '   ', endpoint: 'https://fixture.invalid/rpc' })
  await wrapper.vm.doImport()
  await wrapper.vm.doCreateMcp()
  expect(http.post).not.toHaveBeenCalled()
  expect(ElMessage.warning).toHaveBeenCalledTimes(2)
})

it('错误 JSON 在提交前提示并保留草稿', async () => {
  Object.assign(wrapper.vm.openapiForm, { name: '校验', base_url: 'https://fixture.invalid', schema_json: '{' })
  await wrapper.vm.doImport()
  expect(http.post).not.toHaveBeenCalled()
  expect(wrapper.vm.openapiForm.schema_json).toBe('{')
})

it('较晚返回的旧服务列表不覆盖最新状态', async () => {
  let finish
  http.get.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
  const first = wrapper.vm.loadMcp()
  http.get.mockResolvedValueOnce([{ id: 2, name: '当前' }])
  await wrapper.vm.loadMcp()
  finish([])
  await first
  expect(wrapper.vm.mcpServers).toEqual([{ id: 2, name: '当前' }])
})
