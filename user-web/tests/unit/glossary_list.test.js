import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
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

describe('术语表管理', () => {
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
})
