import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import List from '@/views/batchOperation/List.vue'
import i18n from '@/i18n'
import { settle, settleBody } from './settle-helper'

const getBatchTools = vi.hoisted(() => vi.fn())
vi.mock('@/api/batchOperation.js', () => ({
  getBatchTools,
  getBatchHistories: async () => ({ list: [] }),
}))

let wrapper
async function openTool(name, label) {
  getBatchTools.mockResolvedValue({ list: [{ name, label }] })
  wrapper = mount(List, { attachTo: document.body, global: { plugins: [ElementPlus, i18n] } })
  await settle(wrapper)
  await wrapper.get('.tool-card').trigger('click')
  await settleBody()
  return document.querySelector('.el-dialog')
}

afterEach(() => wrapper?.unmount())

describe('批量操作的数据来源', () => {
  it('导入只允许文件来源', async () => {
    const dialog = await openTool('import', '批量导入')
    expect(dialog.querySelector('.el-upload')).toBeTruthy()
    expect(dialog.querySelector('.el-radio-group').textContent.trim()).toBe('导入')
  })

  it.each([['export', '批量导出'], ['update', '批量更新'], ['delete', '批量删除']])('%s 只允许全部和筛选来源', async (name, label) => {
    const dialog = await openTool(name, label)
    expect(dialog.querySelector('.el-radio-group').textContent).not.toContain('导入')
    expect(dialog.querySelector('.el-radio-group').textContent).toContain('全部')
    expect(dialog.querySelector('.el-radio-group').textContent).toContain('筛选')
  })
})
