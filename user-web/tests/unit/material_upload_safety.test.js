import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage, ElOption, ElSelect } from 'element-plus'
import { createPinia } from 'pinia'
import { useRuntimeConfigStore } from '@/stores/runtimeConfig'
import { settle } from './settle-helper'
const api = vi.hoisted(() => ({ upload: vi.fn(), list: vi.fn(), categories: vi.fn(), create: vi.fn(), update: vi.fn() }))
vi.mock('@/api/material', () => ({ getMaterialList: api.list, getMaterialCategories: api.categories, uploadMaterial: api.upload, deleteMaterial: vi.fn(), createMaterialCategory: api.create, updateMaterialCategory: api.update, deleteMaterialCategory: vi.fn() }))
import Material from '@/views/system/MaterialLibrary.vue'
import i18n from '@/i18n'
let wrapper
beforeEach(() => { vi.clearAllMocks(); api.list.mockResolvedValue({ list: [], total: 0 }); api.categories.mockResolvedValue({ list: [{ id: 1, name: '分类', type: 'file' }], total: 1 }) })
afterEach(() => { wrapper?.unmount(); ElMessage.closeAll() })
async function page() {
  wrapper = mount(Material, { global: { plugins: [createPinia(), ElementPlus, i18n] } })
  await settle(wrapper)
  wrapper.vm.uploadForm.categoryId = 1
}
const file = (name) => ({ uid: name, name, raw: new File(['content'], name) })
describe('素材手工上传', () => {
  it('实际提交前校验文件大小，超限不请求', async () => {
    await page()
    wrapper.vm.fileList = [{ raw: { size: 11 * 1024 * 1024 } }]
    const error = vi.spyOn(ElMessage, 'error')
    await wrapper.vm.handleUploadSubmit()
    expect(api.upload).not.toHaveBeenCalled()
    expect(error).toHaveBeenCalledWith(expect.stringContaining('10MB'))
    error.mockRestore()
  })
  it('部分成功后重试只上传剩余失败文件', async () => {
    await page()
    const first = file('first.pdf'), second = file('second.pdf')
    wrapper.vm.fileList = [first, second]
    api.upload.mockResolvedValueOnce({ id: 1 }).mockRejectedValueOnce(new Error('controlled failure')).mockResolvedValue({ id: 2 })
    await wrapper.vm.handleUploadSubmit()
    expect(api.upload).toHaveBeenCalledTimes(2)
    expect(api.list).toHaveBeenCalledTimes(2)
    await wrapper.vm.handleUploadSubmit()
    expect(api.upload).toHaveBeenCalledTimes(3)
    expect(api.upload.mock.calls[2][0].get('file').name).toBe('second.pdf')
  })
  it('双击上传只提交一次文件', async () => {
    await page()
    let resolve
    api.upload.mockReturnValueOnce(new Promise(r => { resolve = r }))
    wrapper.vm.fileList = [file('only.pdf')]
    const first = wrapper.vm.handleUploadSubmit()
    await wrapper.vm.handleUploadSubmit()
    expect(api.upload).toHaveBeenCalledTimes(1)
    resolve({ id: 1 }); await first
  })
  it('展示实际限制并阻止提交不支持的文件格式', async () => {
    await page()
    useRuntimeConfigStore().values['frontend_ui.material_max_size_mb'] = '24'
    wrapper.vm.handleUpload()
    await settle(wrapper)
    expect(wrapper.get('.el-upload__tip').text()).toContain('24MB')
    wrapper.vm.fileList = [file('graphic.svg')]
    await wrapper.vm.handleUploadSubmit()
    expect(api.upload).not.toHaveBeenCalled()
  })
  it('重复文件沿用原分类时提示用户', async () => {
    await page()
    const warning = vi.spyOn(ElMessage, 'warning')
    wrapper.vm.fileList = [file('copy.pdf')]
    api.upload.mockResolvedValueOnce({ id: 'existing', category_id: 'elsewhere' })
    await wrapper.vm.handleUploadSubmit()
    expect(warning).toHaveBeenCalledWith(expect.stringContaining('原分类'))
    warning.mockRestore()
  })
})

describe('素材分类和列表', () => {
  it('创建要求选择类型，保存时只提交名称与类型', async () => {
    await page()
    wrapper.vm.handleCreateCategory()
    wrapper.vm.handleAddCategory()
    wrapper.vm.categoryForm.name = '  图片资料  '
    await wrapper.vm.handleSaveCategory()
    expect(api.create).not.toHaveBeenCalled()
    await settle(wrapper)
    const type = wrapper.get('.category-form').findComponent(ElSelect)
    type.vm.$emit('update:modelValue', 'image')
    const saving = wrapper.vm.handleSaveCategory()
    await wrapper.vm.handleSaveCategory()
    await saving
    expect(api.create).toHaveBeenCalledExactlyOnceWith({ name: '图片资料', type: 'image' })
  })
  it('改名保留已有分类类型并限制名称长度', async () => {
    await page()
    wrapper.vm.handleEditCategory({ id: 'abc', type: 'video', name: '原分类' })
    wrapper.vm.categoryForm.name = '长'.repeat(101)
    await wrapper.vm.handleSaveCategory()
    expect(api.update).not.toHaveBeenCalled()
    wrapper.vm.categoryForm.name = ' 新分类 '
    await wrapper.vm.handleSaveCategory()
    expect(api.update).toHaveBeenCalledExactlyOnceWith('abc', { name: '新分类' })
  })
  it('分类列表加载到最后一页', async () => {
    api.categories.mockResolvedValueOnce({ list: [{ id: 'a', name: '甲' }], total: 2 })
      .mockResolvedValueOnce({ list: [{ id: 'b', name: '乙' }], total: 2 })
    await page()
    expect(api.categories).toHaveBeenLastCalledWith(expect.objectContaining({ page: 2 }))
    expect(wrapper.vm.categories.map(category => category.name)).toEqual(['甲', '乙'])
  })
  it('文档筛选与使用次数匹配返回字段，卡片只保留实际操作按钮', async () => {
    api.list.mockResolvedValueOnce({ list: [{ id: 'doc', type: 'file', name: '资料.pdf', size: 1024, usage_count: 8 }], total: 1 })
    await page()
    expect(wrapper.findAllComponents(ElOption).find(option => option.props('label') === '文档').props('value')).toBe('file')
    expect(wrapper.get('.material-item').text()).toContain('文档使用8次')
    expect(wrapper.get('.material-item').attributes('role')).not.toBe('button')
  })
  it('刷新失败时清掉旧内容，显示失败而非空列表', async () => {
    api.list.mockResolvedValueOnce({ list: [{ id: 'old', name: '旧数据', type: 'file', size: 3 }], total: 1 })
      .mockRejectedValueOnce(new Error('offline'))
    await page()
    await wrapper.vm.loadMaterialList()
    expect(wrapper.text()).not.toContain('旧数据')
    expect(wrapper.text()).toContain(i18n.global.t('获取素材列表失败'))
    expect(wrapper.find('.material-empty').exists()).toBe(false)
  })
  it('较早查询返回时不覆盖新结果', async () => {
    let finish
    api.list.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await page()
    await wrapper.vm.loadMaterialList()
    finish({ list: [{ id: 'old', name: '旧数据', type: 'file', size: 3 }], total: 1 })
    await settle(wrapper)
    expect(wrapper.text()).not.toContain('旧数据')
  })
})
