import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage, ElOption, ElSelect } from 'element-plus'
import i18n from '@/i18n'
import { http } from '@/utils/request'
import GlossaryList from '@/views/glossary/List.vue'
import { settle } from './settle-helper'

vi.mock('@/utils/request', () => ({ http: { get: vi.fn(), post: vi.fn(), put: vi.fn() } }))

const term = {
  term_id: 'brand_cloud', category: 'brand', translations: { en: 'Cloud' },
  status: 'active', preserve: false, pattern: ''
}
let wrapper

afterEach(() => {
  wrapper?.unmount()
  ElMessage.closeAll()
  vi.resetAllMocks()
})

const openGlossary = async (rows = [term]) => {
  http.get.mockResolvedValue({ list: rows, total: rows.length })
  wrapper = mount(GlossaryList, { global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
}

const clickButton = async selector => {
  await wrapper.get(selector).trigger('click')
  await settle(wrapper)
}

const preview = async result => {
  await openGlossary()
  http.post.mockResolvedValue(result)
  await clickButton('.header-actions .el-button--success')
  await wrapper.get('.el-dialog textarea').setValue('云端 SKU-123456')
  await clickButton('.el-dialog .el-button--primary')
  expect(http.post).toHaveBeenCalledWith('/api/glossaries/validate', { lang: 'en', text: '云端 SKU-123456' })
  return wrapper.get('.el-dialog')
}

describe('术语表管理', () => {
  it('组合筛选保留禁用状态和译文关键词，翻页后重置回无筛选的首页', async () => {
    await openGlossary()
    http.get.mockResolvedValue({ list: [{ ...term, status: 'disabled', translations: { zh: '云端' } }], total: 24 })
    const [category, status] = wrapper.get('.filter-card').findAllComponents(ElSelect)
    await category.getComponent(ElOption).trigger('click')
    await settle(wrapper)
    expect(http.get).toHaveBeenLastCalledWith('/api/glossaries', { category: 'brand', page: 1, page_size: 20 })
    await status.findAllComponents(ElOption).find(option => option.props('value') === 0).trigger('click')
    await settle(wrapper)
    const keyword = wrapper.get('.filter-card .el-input__inner')
    await keyword.setValue('云端')
    await keyword.trigger('keyup.enter')
    await settle(wrapper)
    const filters = { category: 'brand', status: 'disabled', keyword: '云端', page_size: 20 }
    expect(http.get).toHaveBeenLastCalledWith('/api/glossaries', { ...filters, page: 1 })
    await clickButton('.el-pagination .btn-next')
    expect(http.get).toHaveBeenLastCalledWith('/api/glossaries', { ...filters, page: 2 })
    await clickButton('.filter-card .el-button:not(.el-button--primary)')
    expect(http.get).toHaveBeenLastCalledWith('/api/glossaries', { page: 1, page_size: 20 })
  })

  it('较早的分类查询晚返回时保留最新搜索结果和总数', async () => {
    await openGlossary()
    let resolveCategory
    http.get.mockReturnValueOnce(new Promise(resolve => { resolveCategory = resolve }))
    await wrapper.get('.filter-card').getComponent(ElSelect).getComponent(ElOption).trigger('click')
    await settle(wrapper)
    expect(http.get).toHaveBeenLastCalledWith('/api/glossaries', { category: 'brand', page: 1, page_size: 20 })
    http.get.mockResolvedValueOnce({ list: [], total: 0 })
    await wrapper.get('.filter-card .el-input__inner').setValue('没有匹配的译文')
    await clickButton('.filter-card .el-button--primary')
    expect(wrapper.text()).toContain('暂无术语数据')
    resolveCategory({ list: [term], total: 24 })
    await settle(wrapper)
    expect(wrapper.text()).toContain('暂无术语数据')
    expect(wrapper.find('.el-pagination').exists()).toBe(false)
  })

  it('编辑已加载的译法后以原术语 ID 更新一次并刷新列表', async () => {
    await openGlossary()
    await clickButton('.el-table__row .el-button--primary')
    expect(wrapper.get('input[placeholder^="如 brand_"]').element.disabled).toBe(true)
    const translation = wrapper.get('.trans-row .el-input input')
    expect(translation.element.value).toBe('Cloud')
    await translation.setValue('Cloud Services')
    await clickButton('.el-dialog__footer .el-button--primary')
    expect(http.put).toHaveBeenCalledTimes(1)
    expect(http.put).toHaveBeenCalledWith('/api/glossaries/brand_cloud', {
      ...term, translations: { en: 'Cloud Services' }
    })
    expect(http.post).not.toHaveBeenCalled()
    expect(http.get).toHaveBeenCalledTimes(2)
  })

  it('预览区分译法修正、原样保留和脱敏，保留的内容不计违规', async () => {
    const dialog = await preview({
      corrected_text: 'Cloud SKU-123456 [REDACTED]',
      issues: [
        { type: 'glossary_corrected', term: '云端', actual: '云端', expected: 'Cloud' },
        { type: 'pattern_protected', term: 'SKU-123456', actual: 'SKU-123456', expected: 'SKU-123456' },
        { type: 'pattern_redacted', term: 'internal_pattern', actual: '[REDACTED]', expected: '[REDACTED]' }
      ]
    })
    expect(dialog.findAll('.validate-summary .el-descriptions__content').map(cell => cell.text())).toEqual(['2', '2'])
    const [hits, violations] = dialog.findAll('.result-section')
    expect(hits.text()).toContain('云端')
    expect(hits.text()).toContain('Cloud')
    expect(hits.text()).toContain('SKU-123456')
    expect(violations.text()).toContain('云端 → Cloud')
    expect(violations.text()).toContain('[REDACTED]')
    expect(violations.text()).not.toContain('SKU-123456')
    expect(dialog.text()).not.toContain('internal_pattern')
    expect(dialog.text()).toContain('Cloud SKU-123456 [REDACTED]')
  })

  it('兼容旧版 items 的命中统计和 violations 的问题描述', async () => {
    const dialog = await preview({
      items: [{ term_id: 'brand_cloud', match: '云端', translated: 'Cloud' }],
      violations: [{ term_id: 'brand_cloud', reason: '译法不一致', context: '云端' }]
    })
    expect(dialog.findAll('.validate-summary .el-descriptions__content').map(cell => cell.text())).toEqual(['1', '1'])
    expect(dialog.get('.violation-text').text()).toBe('译法不一致')
    expect(dialog.get('.result-section').text()).toContain('brand_cloud')
  })
})
