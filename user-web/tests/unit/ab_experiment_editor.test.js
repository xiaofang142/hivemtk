import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import i18n from '@/i18n'
import ExperimentList from '@/views/abExperiment/List.vue'
import { settle } from './settle-helper'

const http = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))
const draft = { id: 4, status: 'draft', name: '首页', source_type: 'page', source_id: 'home', traffic_split: 0 }
let wrapper

beforeEach(async () => {
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  http.get.mockReset().mockResolvedValue({ list: [], total: 0 })
  http.put.mockReset()
  http.post.mockReset()
  wrapper = mount(ExperimentList, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
})

afterEach(() => {
  wrapper.unmount()
  vi.restoreAllMocks()
})

it('旧接口没有返回变体时只回显草稿，不允许默认配置覆盖原变体', async () => {
  http.get.mockResolvedValueOnce(draft)
  await wrapper.vm.showEditDialog(draft)
  expect(wrapper.vm.createForm.traffic_split).toBe(0)
  expect(wrapper.vm.createForm.variants).toEqual([])
  await wrapper.vm.submitForm()
  expect(http.put).not.toHaveBeenCalled()
})

it('读取失败不会打开可保存的默认表单', async () => {
  http.get.mockRejectedValueOnce(new Error('加载失败'))
  await wrapper.vm.showEditDialog(draft)
  expect(wrapper.vm.createDialogVisible).toBe(false)
})

it('打开新建后，迟到的旧编辑详情不会覆盖草稿', async () => {
  let complete
  http.get.mockReturnValueOnce(new Promise(resolve => { complete = resolve }))
  const oldRequest = wrapper.vm.showEditDialog(draft)
  wrapper.vm.showCreateDialog()
  wrapper.vm.createForm.name = '新建'
  complete(draft)
  await oldRequest
  expect(wrapper.vm.createForm.name).toBe('新建')
})

it('搜索覆盖后续分页且不会把未知的参与人数和胜者显示为零', async () => {
  const first = Array.from({ length: 100 }, (_, index) => ({ ...draft, id: index + 1 }))
  http.get.mockResolvedValueOnce({ list: first, total: 101, page_size: 100 })
    .mockResolvedValueOnce({ list: [{ ...draft, id: 101, name: '第101项' }], total: 101, page_size: 100 })
  await wrapper.vm.refreshData()
  wrapper.vm.searchKeyword = '101'
  await wrapper.vm.handleSearch()
  expect(wrapper.vm.filteredExperiments.map(row => row.id)).toEqual([101])
  expect(wrapper.findAll('.stat-value').map(node => node.text()).slice(2)).toEqual(['—', '—'])
})

it('空白名称及倒序日期均无法提交', async () => {
  wrapper.vm.showCreateDialog()
  Object.assign(wrapper.vm.createForm, { name: '  ', source_type: 'page', source_id: 'home' })
  await wrapper.vm.submitForm()
  expect(http.post).not.toHaveBeenCalled()
  Object.assign(wrapper.vm.createForm, { name: '测试', start_date: '2026-12-20', end_date: '2026-12-19' })
  await wrapper.vm.submitForm()
  expect(http.post).not.toHaveBeenCalled()
})

it('已创建但日期未落库时显示部分保存提示并避免重复创建', async () => {
  wrapper.vm.showCreateDialog()
  Object.assign(wrapper.vm.createForm, { name: '测试', source_type: 'page', source_id: 'home', start_date: '2026-12-20' })
  http.post.mockResolvedValueOnce({ ...draft, start_date: null, end_date: null })
  await wrapper.vm.submitForm()
  expect(ElMessage.success).not.toHaveBeenCalled()
  expect(ElMessage.warning).toHaveBeenCalledWith(expect.stringContaining('日期'))
  expect(wrapper.vm.createDialogVisible).toBe(false)
  expect(http.post).toHaveBeenCalledOnce()
})

it('服务器以 UTC 返回上海午夜时，编辑和保存沿用上海日期', async () => {
  const record = { ...draft, start_date: '2026-12-19T16:00:00Z', end_date: '2026-12-21T16:00:00Z', variants: [
    { name: 'A', is_control: true, weight: 40 }, { name: 'B', is_control: false, weight: 60 }
  ] }
  http.get.mockResolvedValueOnce(record)
  http.put.mockResolvedValueOnce(record)
  await wrapper.vm.showEditDialog(draft)
  await wrapper.vm.submitForm()
  expect(http.put.mock.calls[0][1]).toMatchObject({ start_date: '2026-12-20', end_date: '2026-12-22' })
  expect(ElMessage.warning).not.toHaveBeenCalled()
})

it('可读取变体的草稿更新时保留配置且不提交历史计数', async () => {
  const variants = [
    { name: '甲', is_control: true, weight: 60, config: '{"mode":"a"}', traffic_count: 8 },
    { name: '乙', is_control: false, weight: 40, config: { mode: 'b' } }
  ]
  http.get.mockResolvedValueOnce({ ...draft, variants })
  http.put.mockResolvedValueOnce(draft)
  await wrapper.vm.showEditDialog(draft)
  await wrapper.vm.submitForm()
  expect(http.put.mock.calls[0][1].variants).toEqual([
    { name: '甲', is_control: true, weight: 60, config: { mode: 'a' } },
    { name: '乙', is_control: false, weight: 40, config: { mode: 'b' } }
  ])
})
