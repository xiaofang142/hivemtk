import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import ElementPlus, { ElMessage, ElPagination, ElSelect } from 'element-plus'
import { DataAnalysis, Plus, Search } from '@element-plus/icons-vue'
import { http } from '@/utils/request'
import { markUserReported } from '@/utils/errorReporting'
import i18n from '@/i18n'
import XianyuCardList from '@/views/xianyuCard/List.vue'
import { settle } from './settle-helper'

vi.mock('@/utils/request', () => ({ http: { get: vi.fn(), post: vi.fn(), put: vi.fn() } }))
vi.mock('vue-router', () => ({ useRouter: () => ({ push: vi.fn() }) }))

const card = {
  id: 27, title: '已有卡片', description: '已有描述', is_active: false,
  image_url: 'https://example.org/old.png', redirect_url: 'https://example.org/item', short_code: 'old'
}
const images = {
  categories: [{ id: 'covers', name: '封面' }],
  materials: [
    { id: 'a', category_id: 'covers', type: 'image', name: 'Cover.png', url: '/files/materials/a.png?s=abc%2Fdef', size: 2048, created_at: '2026-12-01T00:00:00Z' },
    { id: 'b', category_id: 'other', type: 'image', name: 'Banner.png', url: 'https://example.org/banner.png', size: 1024 },
    { id: 'c', type: 'video', name: 'Video.mp4', url: 'https://example.org/video.mp4' }
  ],
  total: 3
}
const loadImages = vi.fn()
const loadCards = vi.fn()
let wrapper

beforeEach(async () => {
  vi.resetAllMocks()
  loadImages.mockResolvedValue(images)
  loadCards.mockResolvedValue({ list: [card], total: 96 })
  http.get.mockImplementation(async (path, params) => {
    if (path === '/api/xianyu/list') return loadCards(params)
    if (path === '/api/xianyu/27') return { ...card }
    if (path === '/api/domain-pool') return { list: [] }
    if (path === '/api/material/selector') return loadImages(params)
    throw new Error(path)
  })
  wrapper = mount(XianyuCardList, {
    attachTo: document.body,
    global: { plugins: [createPinia(), ElementPlus, i18n], components: { DataAnalysis, Plus, Search } }
  })
  await settle(wrapper)
})

afterEach(() => {
  wrapper.unmount()
  ElMessage.closeAll()
  vi.restoreAllMocks()
})

const editor = () => wrapper.get('.el-dialog:not(.material-library-dialog)')
const picker = () => wrapper.get('.material-library-dialog')
const imageInput = () => editor().get('input[placeholder="请输入图片URL"]')
const confirmImage = () => picker().get('.dialog-footer .el-button--primary')

async function editCard() {
  await wrapper.get('.el-table__body .el-button').trigger('click')
  await settle(wrapper)
}

async function openPicker() {
  await editor().get('.el-input-group__append button').trigger('click')
  await settle(wrapper)
}

describe('闲鱼卡片素材选择', () => {
  it('取消关闭素材层，保留原图和编辑层，不提交卡片', async () => {
    await editCard()
    await openPicker()
    expect(picker().isVisible()).toBe(true)
    await picker().get('.dialog-footer button').trigger('click')
    await settle(wrapper)
    expect(picker().isVisible()).toBe(false)
    expect(editor().isVisible()).toBe(true)
    expect(imageInput().element.value).toBe(card.image_url)
    expect(http.put).not.toHaveBeenCalled()
  })

  it('按需加载图片，按分类和名称筛选，取消重开时清空筛选与选择', async () => {
    await editCard()
    expect(loadImages).not.toHaveBeenCalled()
    await openPicker()
    expect(loadImages).toHaveBeenCalledWith({ type: 'image' })
    expect(picker().text()).toContain('2 KB')
    expect(picker().text()).not.toContain('Video.mp4')
    await picker().get('.material-list + .material-list [role="button"]').trigger('keydown.enter')
    expect(picker().text()).not.toContain('Banner.png')
    await picker().get('input[type="text"]').setValue('cover')
    await picker().get('input[value="a"]').setValue(true)
    expect(confirmImage().element.disabled).toBe(false)
    picker().get('.dialog-footer button').element.click()
    await settle(wrapper)
    expect(picker().isVisible()).toBe(false)
    await openPicker()
    expect(picker().get('input[type="text"]').element.value).toBe('')
    expect(picker().text()).toContain('Banner.png')
    expect(picker().get('input[value="a"]').element.checked).toBe(false)
    expect(confirmImage().element.disabled).toBe(true)
  })

  it('空选不能清掉卡片已有图', async () => {
    await editCard()
    await openPicker()
    await confirmImage().trigger('click')
    expect(imageInput().element.value).toBe(card.image_url)
    expect(confirmImage().element.disabled).toBe(true)
  })

  it('仅回填最后选中的一张图片，将本地路径补为绝对地址并保留查询参数', async () => {
    await editCard()
    await openPicker()
    await picker().get('input[value="b"]').setValue(true)
    await picker().get('input[value="a"]').setValue(true)
    expect(picker().get('input[value="b"]').element.checked).toBe(false)
    await confirmImage().trigger('click')
    await settle(wrapper)
    expect(imageInput().element.value).toBe(`${window.location.origin}/files/materials/a.png?s=abc%2Fdef`)
    expect(picker().isVisible()).toBe(false)
    expect(http.put).not.toHaveBeenCalled()
    await openPicker()
    await picker().get('input[value="b"]').setValue(true)
    await confirmImage().trigger('click')
    expect(imageInput().element.value).toBe('https://example.org/banner.png')
  })

  it('素材 URL 无效时保留原图并提示', async () => {
    loadImages.mockResolvedValueOnce({ categories: [], materials: [{ ...images.materials[0], url: 'not-a-url' }] })
    const warning = vi.spyOn(ElMessage, 'warning')
    await editCard()
    await openPicker()
    await picker().get('input[value="a"]').setValue(true)
    await confirmImage().trigger('click')
    expect(imageInput().element.value).toBe(card.image_url)
    expect(warning).toHaveBeenCalledWith(i18n.global.t('请输入有效的图片URL'))
  })

  it('加载期间可取消，旧请求迟到不覆盖重开后的结果', async () => {
    const first = Promise.withResolvers()
    loadImages.mockReturnValueOnce(first.promise)
    await editCard()
    await openPicker()
    expect(picker().find('.el-loading-mask').exists()).toBe(true)
    expect(confirmImage().element.disabled).toBe(true)
    await picker().get('.dialog-footer button').trigger('click')
    await openPicker()
    first.resolve({ categories: [], materials: [] })
    await settle(wrapper)
    expect(picker().text()).toContain('Cover.png')
  })

  it('加载失败时仅对请求层未提示的错误兜底，重开可重试', async () => {
    const error = vi.spyOn(ElMessage, 'error')
    loadImages.mockRejectedValueOnce(new Error('load')).mockRejectedValueOnce(markUserReported(new Error('reported')))
    await editCard()
    await openPicker()
    expect(error).toHaveBeenCalledWith(i18n.global.t('获取素材列表失败'))
    expect(confirmImage().element.disabled).toBe(true)
    await picker().get('.dialog-footer button').trigger('click')
    await openPicker()
    expect(error).toHaveBeenCalledTimes(1)
    await picker().get('.dialog-footer button').trigger('click')
    await openPicker()
    expect(picker().text()).toContain('Cover.png')
  })
})

describe('闲鱼卡片表单与列表', () => {
  it('首次编辑后再新建不带入旧标题、图片或跳转链接', async () => {
    await editCard()
    expect(imageInput().element.value).toBe(card.image_url)
    await editor().get('.dialog-footer button').trigger('click')
    await wrapper.get('.header-actions button:last-child').trigger('click')
    await settle(wrapper)
    expect(editor().get('input[placeholder="请输入标题"]').element.value).toBe('')
    expect(imageInput().element.value).toBe('')
    expect(editor().get('input[placeholder="请输入跳转链接"]').element.value).not.toBe(card.redirect_url)
  })

  it('迟到的编辑详情不能覆盖随后打开的新建表单', async () => {
    const detail = Promise.withResolvers()
    http.get.mockReturnValueOnce(detail.promise)
    await editCard()
    await wrapper.get('.header-actions button:last-child').trigger('click')
    await settle(wrapper)
    const title = editor().get('input[placeholder="请输入标题"]')
    await title.setValue('新卡片')
    detail.resolve({ ...card })
    await settle(wrapper)
    expect(title.element.value).toBe('新卡片')
    expect(imageInput().element.value).toBe('')
  })

  it('双击确定只发出一次保存请求', async () => {
    const save = Promise.withResolvers()
    http.put.mockReturnValue(save.promise)
    await editCard()
    const confirm = editor().get('.dialog-footer .el-button--primary')
    await confirm.trigger('click')
    await confirm.trigger('click')
    await settle(wrapper)
    expect(http.put).toHaveBeenCalledTimes(1)
    save.resolve({ ...card })
    await settle(wrapper)
    expect(editor().isVisible()).toBe(false)
  })

  it('关键词回车触发搜索，阻止浏览器原生提交', async () => {
    const keyword = wrapper.get('.search-form .el-input__inner')
    await keyword.setValue('已有')
    await keyword.trigger('keydown.enter')
    expect(loadCards).toHaveBeenLastCalledWith(expect.objectContaining({ keyword: '已有', page: 1 }))
    expect(wrapper.get('.search-form').element.dispatchEvent(new Event('submit', { cancelable: true }))).toBe(false)
  })

  it('清除关键词回到首页，旧页迟到的响应不能覆盖结果', async () => {
    const previous = Promise.withResolvers()
    await wrapper.get('.search-form .el-input__inner').setValue('已有')
    loadCards.mockReturnValueOnce(previous.promise)
    wrapper.getComponent(ElPagination).vm.$emit('current-change', 3)
    await settle(wrapper)
    await wrapper.get('.search-form .el-input').trigger('mouseenter')
    await wrapper.get('.search-form .el-input__clear').trigger('click')
    expect(loadCards).toHaveBeenLastCalledWith(expect.objectContaining({ keyword: '', page: 1 }))
    await settle(wrapper)
    previous.resolve({ list: [], total: 0 })
    await settle(wrapper)
    expect(wrapper.get('.el-table__body').text()).toContain(card.title)
  })

  it('状态 false 可以查询，清除状态时回到首页', async () => {
    const status = wrapper.getComponent(ElSelect)
    const pagination = wrapper.getComponent(ElPagination)
    status.vm.$emit('update:modelValue', false)
    await wrapper.get('.search-form .el-button--primary').trigger('click')
    expect(loadCards).toHaveBeenLastCalledWith(expect.objectContaining({ is_active: false }))
    pagination.vm.$emit('current-change', 3)
    status.vm.$emit('update:modelValue', undefined)
    status.vm.$emit('clear')
    expect(loadCards).toHaveBeenLastCalledWith(expect.objectContaining({ page: 1, is_active: null }))
  })

  it('调整每页条数时从首页加载', () => {
    const pagination = wrapper.getComponent(ElPagination)
    pagination.vm.$emit('current-change', 3)
    pagination.vm.$emit('size-change', 20)
    expect(loadCards).toHaveBeenLastCalledWith(expect.objectContaining({ page: 1, page_size: 20 }))
  })
})
